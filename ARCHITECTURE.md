# 架构

## 数据流

```text
浏览器 -> FastAPI -> 安全暂存 -> TXT/EPUB 解析 -> 规范化 -> 语义分段
                    |                                 |
                    +---------- SQLite WAL <----------+
                                      |
                               单实例后台 worker
                                      |
                 内容哈希缓存 -> Qwen3-TTS -> FLAC -> 校验/ASR/重试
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

片段 SHA‑256 包含规范化模型文本、声音配置/参考声音标识、模型 ID、完整生成参数和规范化版本。只有状态为 `completed/accepted` 且文件存在的片段可命中。模型或参数变化自然产生新哈希，避免错误复用。

## 模型常驻

worker 只持有一个活动模型实例。预设、克隆、声音设计分别使用 CustomVoice、Base、VoiceDesign；类型切换时释放旧实例和 CUDA 缓存。相同类型任务不重复加载。默认只运行一个 worker，避免 22 GiB 显存争抢。未来只有基准证明并发收益时才增加 worker。

## 恢复与局部重建

每个片段和章节具有稳定顺序与独立路径。片段修改后只清空该片段结果；重新合并相关章节和最终文件，不重新推理其他片段。合并过程可重复执行，最终输出用临时/覆盖式生成避免暴露部分文件。

## 安全边界

上传同时检查扩展名、大小和真实结构。EPUB 检查条目路径、数量、单文件/总展开大小和压缩比。下载路径必须位于对应任务目录。外部进程全部使用参数数组且禁用 shell。服务只通过防火墙暴露给局域网，不提供账户系统，因此不应直接暴露到互联网。
