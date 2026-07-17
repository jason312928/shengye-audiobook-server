# 声页生成链路改进报告（2026-07-17）

## 结论

本次升级已直接部署到 `192.168.31.118` 的 `/data/projects/audiobook-server`，没有推送或修改 GitHub。核心结果是：声音设计任务不再逐片段独立“重新设计声音”，而是先生成一次任务级声音锚点，再把它转换成固定 Clone Prompt，整本书所有片段复用同一个 Prompt；高质量校验改为 Small 快速初检、Medium 疑难复检、汉字与拼音双重判定；GPU 生成和 CPU 校验可以重叠执行；单段最多生成三次，最终失败也不会立即拖停整本书。

部署后已用真实 Qwen3-TTS、真实 faster-whisper-small/medium、真实 FFmpeg 完成多片段端到端验收。

## 1. 同一 Chapter 音色变化的根因与修复

### 原因

旧实现的 `VoiceDesign` 对每个片段分别调用 `generate_voice_design`。即使声音描述和 seed 相同，每段仍是一次独立的声音设计采样；模型没有共享同一参考说话人表示，因此跨片段可能出现音色、年龄感、口腔共鸣或语气基线变化。这正是“同一个 chapter 里像换了声音”的主要结构性原因。

### 新流程

1. 每个任务从最长的正文片段选取最多 120 字、优先在完整句号处截断的锚点文本。
2. VoiceDesign 只运行一次，生成 `voice/design-anchor.flac`。
3. 保存 `voice/design-anchor.json`，记录声音描述、锚点文本、seed、模型 Revision、qwen-tts 版本和音频 SHA-256。
4. 释放 VoiceDesign 模型，加载 Base 模型。
5. 使用锚点音频和精确锚点文本创建一次 `voice_clone_prompt`。
6. 后续所有章节、所有片段都复用该任务级 Prompt，只改变需要朗读的正文。

用户上传的克隆声音也改为每个任务只创建一次 Prompt；有参考文本时使用 ICL Prompt，没有文本时才退化为仅 x-vector 模式。

### 实际验收证据

- 验收任务：`14956188-0611-4d79-899f-265b7f913973`
- VoiceDesign 锚点只生成一次，耗时 29.562 秒。
- 锚点音频 SHA-256：`72e828f0dac5ed7aadf63cd715ebd641f35c5ce2f952020185a8b5cbfa76fb3b`
- 锚点文本 SHA-256：`8a52017a647e370b25e8027a6d41ee14993963308a9ea90d210d5922c64a0eea`
- Prompt 版本：`voice-prompt-v1`
- 设计转克隆流程版本：`design-clone-v1`
- 5 个正文片段全部通过同一个 Clone Prompt 生成，没有重新执行逐段 VoiceDesign。

## 2. 严格缓存指纹和完整可追溯信息

旧缓存主要依赖文本、模型标识和生成选项，无法可靠区分“同一个 voice_id 下面的参考音频内容已经被替换”等情况。新缓存 schema 为 `segment-v2`，片段哈希现在包含：

- 规范化后、实际送入模型的完整文本；
- 参考音频绝对路径和文件内容 SHA-256；
- 精确参考文本及其 SHA-256；
- 预设说话人、声音设计描述或克隆声音 ID；
- Clone Prompt 版本与声音设计转克隆流程版本；
- 实际 TTS 模型路径/ID；
- 本地模型 Revision 指纹；
- VoiceDesign 任务同时记录 Base 模型 Revision；
- `qwen-tts` 实际安装版本；
- temperature、top_p、top_k、repetition_penalty、seed、语言、质量模式、分段长度、停顿、码率等全部生成参数；
- 文本规范化版本和缓存 schema 版本。

参考音频、参考文本、模型文件、qwen-tts 版本或任意生成参数变化时，旧音频不会被错误复用。缓存命中时同时恢复 ASR 文本、相似度和校验 JSON。

只有第一次尝试（基础 seed）生成并通过的片段可以成为跨任务缓存来源。seed+1/seed+2 的补救结果不会伪装成基础 seed 被下一本书复用；它们仍完整保留在原任务的校验记录中。

每个任务页面新增“生成追溯清单”下载入口，对应接口：

```text
/api/jobs/<job-id>/manifest
```

真实验收记录到了 `qwen-tts==0.1.1`，并记录 VoiceDesign/Base 两个本地模型的实际 Revision 哈希。

## 3. 汉字与拼音双重 ASR 判定

旧逻辑只比较规范化汉字，Whisper 把“声与字之间”写成“生与自之间”时会错误触发重试。音频本身只有读音，ASR 不可能从完全相同的发音恢复作者原字。

新判定会同时计算：

- 简繁转换、去标点后的字符相似度；
- 使用带声调拼音 token 的读音相似度；
- 识别文本长度与原文长度比例。

有效相似度取字符和拼音两者的较高值。短文本的拼音相似度达到阈值时，同音异字直接通过。默认阈值：

- 普通有效相似度：`0.78`
- 短文本拼音相似度：`0.88`

真实 5 段验收的字符相似度为 92.13%–98.86%，拼音相似度为 97.75%–100%，有效相似度全部首次通过。

## 4. Whisper Small → Medium 分级校验

### 执行策略

1. 默认由 `faster-whisper-small` 在 CPU INT8 上检查。
2. Small 通过则立即结束，不加载 Medium。
3. Small 不通过才延迟加载 `faster-whisper-medium`，进行第二次识别。
4. Medium 通过则接受；Medium 仍不通过才触发 TTS 重试。

### 服务器配置

- Small：`/data/models/modelscope/faster-whisper-small`
- Medium：`/data/models/modelscope/faster-whisper-medium`，约 1.5 GB
- CPU 线程：6（对应 Ryzen 5 5600X 的 6 个物理核）
- Small beam：1，针对干净 TTS 音频优先速度
- Medium beam：3，仅疑难片段使用更宽搜索
- ASR worker：1 个，避免多个模型实例争抢 CPU 和内存带宽

### 实测

- Small 检查 16.96–20.24 秒的干净 TTS 音频，每段耗时 2.231–4.323 秒。
- 5 段 Small 总耗时约 14.08 秒。
- Medium 已单独真实加载并识别第一段：首次加载加 20.24 秒音频识别共 13.013 秒，有效拼音相似度 98.97%，通过。
- Medium 仅在疑难时加载，因此正常书籍不会长期承担其计算成本。

## 5. 最多三次自动尝试与随机种子变化

默认 `SHENGYE_MAX_RETRIES=2`，含首次生成在内总共最多三次：

```text
第一次：base seed
第二次：base seed + 1
第三次：base seed + 2
```

重试适用于真实疑似漏读、重复、严重错读、无效音频以及可恢复的推理/ASR 异常。每次校验 JSON 都记录 attempt、effective_seed、全部参数、模型和耗时，避免“重试了但不知道用了什么”的情况。

## 6. 单片段失败不再立即停止整本书

旧实现中单段超过重试次数会马上把 job 设为 failed，后面正常内容不再生成。新流程会：

1. 把最终失败片段标为 `needs_review`；
2. 保留最后一次音频、ASR 文本、字符/拼音分数、错误和全部验证数据；
3. 继续领取并生成后续片段；
4. 所有其他片段处理完后，任务统一提示“有 N 个片段需要人工复核”；
5. 用户可试听并接受现有音频，或修改文本后单独重新生成。

这让超长书籍不会因为一个局部难句在无人值守时整夜停住。

## 7. 生成速度优化

### GPU/CPU 有界流水线

生产 worker 现在使用：

```text
GPU：生成片段 N+1
CPU：Small/Medium 校验片段 N
队列：最多 2 个等待校验的片段
```

GPU TTS 保持在主线程，ASR 使用单独的单线程执行器。队列满时 GPU 自动等待；书籍再长也不会无限积压音频或内存。

真实高质量验收中，Small 总计约 14.08 秒的 CPU 校验与后续 GPU 生成重叠，避免把这些时间全部串行加在总时长后面。

### 分段开销优化

- 新任务默认目标长度从 220 字提高到 280 字。
- 默认最大长度从 360 字提高到 420 字。
- 较少的模型调用、Prompt 准备、FLAC 打开关闭和数据库事务可降低长书固定开销。
- 实际仍优先按完整句子和段落切分；高级设置可以按特殊书稿调回更短片段。

### ASR 搜索优化

Small 从 beam 3 调整为 beam 1，利用“输入是无背景噪声的本机 TTS”这一条件优先速度；只有 Small 判定不稳时，Medium 才使用 beam 3 补充准确率。

### 缓存速度

同一 5 段、97.461 秒音频的第二个任务全部命中严格指纹缓存：

- 5 个片段在约 0.20 秒内完成缓存链接和数据库落盘；
- 包含章节合并、双遍响度和 M4A/M4B 编码的任务总耗时约 5.14 秒；
- TTS 推理耗时为 0。

缓存验收任务：`4902054d-f6d2-4692-8ba2-d41d4f6bbfad`。

### 未启用的高风险优化

RTX 2080 Ti 属于 Turing（SM 7.5），继续使用 FP16 + PyTorch SDPA。没有强行安装或启用对该架构收益/兼容性不确定的 FlashAttention 2，也没有启动第二个 GPU worker；这两项在 22 GiB 显存上更可能造成模型争用、构建失败或稳定性下降，而不是可靠提速。

## 8. 任务级校验记录

每段 `validation/<position>.json` 现在保存：

- 基本音频信息：时长、采样率、声道、peak、RMS、削波比例、字/秒；
- 第几次尝试、实际 seed；
- 全部生成参数；
- 实际 TTS 模型、模型 Revision、qwen-tts 版本、Prompt 版本；
- Small 模型、识别文本、耗时、字符/拼音/有效相似度、长度比例；
- 如果升级复检，则额外保存 Medium 的同类信息；
- Medium 加载/运行错误（如有）；
- 是否缓存命中。

worker 心跳还会公开当前 TTS 模型、流水线深度、Small/Medium 路径及两级 beam 参数，便于健康检查。

## 9. 真实端到端验收结果

测试任务使用独立的非用户书稿，不读取或修改用户现有书籍。

- 模式：VoiceDesign → 固定 Base Clone Prompt
- 质量：high，全量 Small ASR
- 片段：5/5 首次通过，0 次重试，0 个待复核
- 片段合计原始音频：94.72 秒
- 最终成品：97.461 秒
- 输出：M4A 和 M4B
- 编码：AAC，24 kHz，单声道，约 97.7 kbps
- 章节：1 个真实章节
- TTS 片段生成 RTF：1.362
- 锚点生成：29.562 秒（每本 VoiceDesign 书仅一次）
- Small ASR：每段 2.231–4.323 秒
- 最终状态：completed
- `/api/health`：ok；数据库、FFmpeg、worker、GPU、磁盘全部正常

## 10. 自动化测试与构建验证

- 后端：24 passed，1 skipped（FFmpeg 条件测试）
- Ruff：通过
- mypy strict：22 个源码文件通过
- TypeScript + Vite 生产构建：通过
- 服务器容器：`pip check` 通过（收尾检查）
- 真实 Qwen3-TTS：通过
- 真实 Small ASR：通过
- 真实 Medium ASR：通过
- 真实 M4A/M4B 组装与 ffprobe：通过
- 严格缓存二次任务：通过

## 11. 新增/修改的主要配置

```dotenv
SHENGYE_ASR_MODEL_MEDIUM=/data/models/modelscope/faster-whisper-medium
SHENGYE_ASR_CPU_THREADS=6
SHENGYE_ASR_SMALL_BEAM_SIZE=1
SHENGYE_ASR_MEDIUM_BEAM_SIZE=3
SHENGYE_ASR_ACCEPT_SIMILARITY=0.78
SHENGYE_ASR_SHORT_PHONETIC_SIMILARITY=0.88
SHENGYE_PIPELINE_DEPTH=2
```

依赖新增：`pypinyin==0.54.0`。

## 12. 备份、部署与回滚

部署前已创建：

- 源码快照：`/data/projects/backups/audiobook-server-pre-generation-upgrade-20260717.tar.gz`
- SQLite 在线一致性备份：`/data/shengye/db/shengye.pre-generation-upgrade-20260716T183432Z.sqlite3`

本次文件直接更新在服务器项目目录；GitHub 仓库没有被修改或推送。若需要回滚，应先停止新任务，再恢复源码快照和对应 SQLite 备份，随后重新构建容器。

## 13. 已知边界

- 固定 Clone Prompt 显著消除了“每段重新设计一个人”的结构性漂移，但任何生成式 TTS 仍可能在极端文本、特殊符号、强情绪指令下出现韵律变化；这不等同于换说话人。
- ASR 能检查漏读、重复和严重错读，不能从完全相同的发音判断作者原本写的是哪个同音汉字，因此必须保留拼音判定和人工复核入口。
- Medium 不是每段必跑；若强制所有片段都跑 Medium，会明显增加 CPU 总时间，没有必要。
- 超长书的内存占用由“单个 TTS 模型 + 单个 ASR 模型 + 最多 2 段队列”决定，而不是由全书长度决定；书更长主要增加总运行时间。

## 14. 《注意力曲线》整书复盘后的第二轮改进

### 实际数据

- 完成任务：1,997 个片段，6 小时 49 分 41 秒成品，28 个片段人工接受。
- 其中 20 个异常片段只含下划线或冒号；下划线最长诱发 20.88 秒中英文乱码。
- `成功1/成功一` 被误判为 66.7%；`井井有条/僅僅有條` 被误判为 77.8%。
- EPUB 只有 4 个 spine HTML，但 TOC 包含 22 个真实章节；旧版因此只写入 4 个音轨章节。

### 修复

- 新增模型文本准备层：原文完整保留，连续下划线/全角填写线只从模型文本移除，正常标点不删除。
- 纯标点、纯符号和空文本不再调用 Qwen 或 Whisper，生成确定的短静音并沿用片段停顿参数。
- ASR 排除下划线，加入阿拉伯数字、中文数字、英文数字词等价形式，以及拼音串模糊比较。
- ASR 增加长度门限，阻止“正确中文前缀 + 大段英文乱码”因局部相似而通过。
- EPUB 按 TOC fragment 拆分同一 spine 文档中的章节，并跳过仅含目录链接的导航文档。
- 相邻短段合并后保留双换行。用原书重跑解析得到 22 章、521 片段，相比 1,997 段减少 73.9%，且没有不足 20 字的孤立片段或残留填写线。
- 异常审核 API/页面增加每页 10 条、待处理/已接受筛选、3 秒自动刷新、误接受直接撤销、原文对照和空文本“保存为停顿”。
- 轮询由固定 `setInterval` 改为上一次请求完成后再计时，避免慢请求叠加。

### 自动验证

- 后端：31 passed，1 skipped。
- Ruff：通过。
- mypy：22 个源码文件通过。
- TypeScript + Vite 生产构建：通过。
- 原始《注意力曲线》EPUB 离线回归：22 个真实章节、521 个片段、0 个残留下划线片段、0 个不足 20 字短片段。

## 15. NVIDIA CDI 根治与部署验收

### 根因与改法

- 服务器使用 systemd cgroup v2。旧 Compose `gpus: all` 通过 NVIDIA legacy hook 注入设备，执行 `systemctl daemon-reload` 后可能令运行中容器失去 GPU 设备权限。
- Compose 改为原生 CDI `devices: ["nvidia.com/gpu=all"]`，设备节点成为 OCI 容器配置的一部分，不再依赖容易丢失权限的旧式 prestart hook。
- 服务器现有 NVIDIA Container Toolkit 1.19.1 已提供 `nvidia-cdi-refresh.path`，CDI 规范位于 `/var/run/cdi/nvidia.yaml`；不需要更换驱动或安装额外软件包。
- 新增 `ops/setup-nvidia-cdi.sh` 和 `ops/verify-nvidia-cdi-reload.sh`，分别负责生成/验证 CDI 规范与复发测试。

### 真实验收

- CDI 独立容器：`nvidia.com/gpu=all` 成功解析为 RTX 2080 Ti。
- API、Worker 使用 CDI 受控重建成功；数据库中 13 个任务均为 completed，重建时没有运行中任务。
- 保持同一个 Worker 容器 ID，连续执行 3 次 `systemctl daemon-reload`；每轮 `nvidia-smi` 与 CUDA 张量运算全部成功。
- 新 Worker 实际加载 Qwen3-TTS，以 SDPA/FP16 在 GPU 上生成 1.2 秒、24 kHz 测试音频，模型推理约 3.0 秒；FFprobe 通过，测试文件随后删除。
- 重建释放了旧 Worker 常驻模型占用，空闲显存从约 8.4 GiB 降至约 0.6 GiB；模型会在下一次真实任务首片段按需加载。

### 提交边界

- 应用质量、章节解析与审核体验为独立提交 `f247caf`。
- CDI Compose、脚本与文档为独立提交 `afc2644`，只在上述复发测试通过后部署到稳定服务器。
