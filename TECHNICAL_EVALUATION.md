# 技术评估与选型

评估日期：2026-07-16。目标硬件为 Ubuntu 26.04、Ryzen 5 5600X、15 GiB 内存、NVIDIA RTX 2080 Ti 22 GiB（计算能力 7.5）、驱动 595.71.05、CUDA 13.2 驱动兼容层；数据盘 `/data` 可用约 228 GiB。结论基于实际服务器检测与下列仓库的当日默认分支。

## 候选项目

| 项目 | 许可证与活跃度 | 优点 | 不采用为整体底座的原因 | 复用策略 |
| --- | --- | --- | --- | --- |
| [QwenLM/Qwen3-TTS](https://github.com/QwenLM/Qwen3-TTS) | Apache-2.0；评估提交 `022e286`，部署锁定官方 PyPI `qwen-tts==0.1.1` wheel | 官方 0.6B/1.7B、预设声音、VoiceDesign、3 秒克隆；Python API 清晰 | 只提供模型与演示，不含有声书任务、恢复、EPUB、M4B | 使用官方发布 wheel 并锁定版本；自建薄适配层 |
| [zeropointnine/tts-audiobook-tool](https://github.com/zeropointnine/tts-audiobook-tool) | MIT；2026-07-15 仍有提交，提交 `2c49c9e` | Qwen3-TTS 支持成熟；语义分段、ASR 校验、重试、静音、EBU R128、M4B 模块完善，测试覆盖较好 | 以控制台和项目文件为中心；多模型依赖和状态耦合较重；没有所需持久 Web 任务层 | 吸收其边界与算法经验；在本项目中以独立、可测模块重写。若后续直接移植代码，保留 MIT 版权声明 |
| [DrewThomasson/ebook2audiobook](https://github.com/DrewThomasson/ebook2audiobook) | Apache-2.0；2026-07-16 仍有提交，提交 `79cb03e` | 格式覆盖、元数据、章节和 Docker 经验丰富；社区大 | `lib/core.py` 约 3900 行，Gradio、会话内存、多模型和转换流程高度耦合；重启恢复与片段级状态不符合要求 | 不复制核心代码；参考兼容性测试与元数据字段 |
| [sharadcodes/awaaz](https://github.com/sharadcodes/awaaz) | MIT；版本 1.0.2，提交 `af6a5d5` | API/worker 分离、WAV 检查点、worker 启动恢复、持久队列思路清晰 | 项目很新；默认 PostgreSQL、外部 REST TTS 和 MP3 输出；分段只覆盖基础英文标点 | 复用状态机和“原子片段检查点”设计思想，在 SQLite 单机架构中重写 |

## 最终架构

采用单仓库、模块化单体，而非微服务：

- FastAPI 提供上传、任务、声音、异常片段、日志、下载、设置和健康检查 API；同时托管已构建的 React 前端。
- SQLite WAL 持久化任务、章节、片段、声音、事件和输出。单独 worker 进程以数据库租约领取任务；启动时把遗留 `processing` 片段恢复为 `pending`。
- 每个任务拥有独立目录，保留原始文件、原文、规范化文本、模型输入、manifest、无损片段、校验结果、章节文件、日志和最终输出。
- Qwen 适配层保持模型常驻并按模型类型切换。预设声音用 1.7B CustomVoice，克隆用 1.7B Base，自然语言设计声音用独立的 1.7B VoiceDesign；目标服务器上的三条路径都已完成真实推理，不采用错误的模型间替代调用。
- EPUB 使用 EbookLib 按 OPF spine 顺序读取，并用 BeautifulSoup 去除脚本、样式、导航、隐藏元素和脚注返回链接。解压前先执行 Zip Slip、文件数、单文件和总展开体积检查。
- 文本规范化与分段独立按中文、英文、日文组织。分段优先章节、段落、句子和标点边界，保护 URL、小数、缩写、日期、单位与成对引号。
- 中间文件只使用 FLAC/WAV。片段校验后才进入缓存；章节和全书保持无损，最终双遍 EBU R128 后只编码一次 AAC，写入书名、作者、封面和真实章节时间。

## 硬件决策

RTX 2080 Ti 是 Turing（SM 7.5）：使用 FP16 和 PyTorch SDPA。FlashAttention 2 的主流 CUDA 内核面向 Ampere/Ada/Hopper，不能为了套用官方示例而强装；BF16 在该卡上也不是合理默认。首版只允许一个 TTS worker，ASR 默认 CPU int8，避免争抢显存。Docker 运行时固定 CUDA 12.8 用户态，595 驱动提供向后兼容。

## 范围控制

首版不实现账户、支付、云 API、实时流式播放、同步高亮、在线书店、DRM、Kafka、Redis、Celery 或 Kubernetes。优先保证本地音质、检查点恢复、安全上传、单机吞吐和运维简单。
