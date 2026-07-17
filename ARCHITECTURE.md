# 架构

## 数据流

```text
浏览器 -> FastAPI -> 安全暂存 -> TXT/EPUB 解析 -> 规范化 -> 语义分段
                    |                                 |
                    +---------- SQLite WAL <----------+
                                      |
                               单实例后台 worker
                                      |
            严格指纹缓存 -> GPU Qwen3-TTS -> FLAC -> CPU Small/Medium ASR
                                      |                    |
                                      +---- 有界队列(2) ----+
                                      |
                     章节无损合并 -> 全书双遍响度 -> 一次 AAC 编码
                                      |
                            M4A / M4B + 元数据 + 章节
```

API 不执行推理。浏览器断开不会影响 worker；所有真实状态来自数据库和任务目录。

## 状态机

任务：`queued -> running -> assembling -> completed`。运行中可进入 `pausing -> paused -> queued` 或 `cancelling -> cancelled`；失败进入 `failed`，重试回到 `queued`。暂停/取消在当前单次模型推理完成后生效。

片段：`pending -> processing -> completed`；校验失败在有限次数内回到 `pending`，超限为 `needs_review`。用户可修改文本后回到 `pending`，或人工接受已有音频为 `accepted`。

worker 启动时把遗留 `processing` 恢复为 `pending`，把 `running/assembling` 任务恢复为 `queued`。已验证 FLAC 与数据库记录共同构成检查点。

## 模块边界

- `parsers/`：格式识别后的 TXT/EPUB 读取，不负责队列。
- `text/`：按语言组织的确定性规范化和语义分段。
- `security.py`：文件名、路径约束、ZIP 安全和内容结构检查。
- `jobs.py`：把书籍解析结果写入稳定任务目录与数据库。
- `db.py`：SQLite schema、事务、原子领取和状态转换。
- `tts/`：官方模型适配器；上层不依赖 Qwen 私有内部结构。
- `quality.py`：音频有效性、ASR 和归一化相似度。
- `audio.py`：只用参数数组调用 FFmpeg；无 `shell=True`。
- `worker.py`：编排流程和片段边界动作。
- `api.py`：HTTP 映射，不承载核心业务逻辑。

## 缓存

片段 SHA‑256 包含规范化模型文本、参考音频文件 SHA‑256、精确参考文本、声音/Clone Prompt 版本、模型目录 Revision、`qwen-tts` 版本、完整生成参数、规范化版本和缓存 schema。只有状态为 `completed/accepted` 且文件存在的片段可命中；缓存同时恢复 ASR 文本与相似度。网页可下载每个任务的 `manifest.json` 追溯这些输入。

## 模型常驻

worker 只持有一个活动 TTS 模型实例。预设使用 CustomVoice；用户参考音频使用 Base；声音设计先由 VoiceDesign 生成一次任务级参考音频，再切换 Base 并创建一次 Clone Prompt，后续所有片段复用该 Prompt。类型切换时释放旧实例和 CUDA 缓存。默认只运行一个 GPU worker，避免显存争抢。

高质量模式使用一条有限流水线：GPU 在主线程生成片段 N+1，CPU 单线程执行器校验片段 N，等待队列最多 2 个。Small 使用 INT8、6 个物理核和 beam 1；仅 Small 不通过时加载 Medium，以 beam 3 复检。队列满时 GPU 自动等待，不会随书籍长度增加内存占用。

## 质量判定与故障隔离

ASR 同时计算简繁归一后的字符相似度、带声调拼音 token 相似度和拼音串近似度，取较高值作为有效分数。阿拉伯数字、中文数字和英文数字词会生成等价比较形式；长度门限阻止“正确前缀 + 英文乱码”误通过。短文本若读音一致，即使 Whisper 输出同音异字也直接通过。真正疑似漏读/重复时以基础 seed、seed+1、seed+2 最多生成三次；三次仍失败进入 `needs_review`，worker 继续生成其他片段，最后统一提示人工复核。

EPUB 的 spine 决定文档顺序，TOC 的 `href#fragment` 决定真实章节边界。同一个 HTML 文件可以拆成多个有声书章节；仅含目录链接的生成式导航页不会成为音轨章节。文本分段会合并相邻短段并保留双换行，减少模型在短标题/表单项之间反复重置造成的音色漂移。

原文、规范化文本和模型文本相互独立。模型文本仅清除连续下划线等视觉填写线，句内标点保持不变。没有文字或数字的片段生成短静音，由 `pause_after_ms` 表达停顿，完全不调用 TTS/ASR。

## 恢复与局部重建

每个片段和章节具有稳定顺序与独立路径。片段修改后只清空该片段结果；重新合并相关章节和最终文件，不重新推理其他片段。人工接受记录可直接撤销；撤销或重新生成会隐藏旧输出记录，避免下载到过期成品。合并过程可重复执行，最终输出用临时/覆盖式生成避免暴露部分文件。

## 安全边界

上传同时检查扩展名、大小和真实结构。EPUB 检查条目路径、数量、单文件/总展开大小和压缩比。下载路径必须位于对应任务目录。外部进程全部使用参数数组且禁用 shell。服务只通过防火墙暴露给局域网，不提供账户系统，因此不应直接暴露到互联网。

GPU 通过 Compose `devices: ["nvidia.com/gpu=all"]` 使用原生 CDI 注入，不依赖旧式 `gpus: all`/OCI prestart hook。`nvidia-cdi-refresh.path` 在驱动、Toolkit 更新或重启后刷新 `/var/run/cdi/nvidia.yaml`。`ops/verify-nvidia-cdi-reload.sh` 在不重建 worker 的前提下反复执行 `systemctl daemon-reload`，并同时检查 NVML 与真实 CUDA 张量运算。
