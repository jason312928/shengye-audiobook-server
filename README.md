# Audiobook

Audiobook 是面向个人 Linux 服务器的本地有声书生成系统。浏览器上传 TXT 或 EPUB，可选 Qwen3‑TTS 官方预设、自然语言声音设计或本地克隆声音；任务在后台持久运行，完成后下载带元数据和章节的 M4A/M4B。

系统由 **Controller + Drivers** 组成：Go 编写的 Controller 负责 HTTP、状态机、任务队列和持久化；Python 端按职责拆成 4 个独立驱动进程（TTS、ASR Small、ASR Medium、Assembler），通过 HTTP 任务队列协议领取任务。浏览器、API、推理、校验、合并各进程互不依赖、可独立扩缩。

进程由 **supervisor** 直接管理：Controller 暴露 HTTP，4 个 Driver 通过 loopback 与 Controller 通信。supervisor 负责拉起、崩溃重启、优雅停止和日志轮转。

## 功能

- TXT：UTF‑8/BOM、UTF‑16 与常见中文编码检测，规范异常换行、空白和不可见字符。
- EPUB：先检查 Zip Slip/压缩炸弹，再按 OPF spine 保持阅读顺序，并按 TOC 锚点把同一 HTML 内的多个真实章节拆开；过滤脚本、样式、导航及隐藏元素。
- 中文、英文、日文的独立规范化和基于段落/句子/标点的分段，保护 URL、小数、缩写和引号。
- 官方 Qwen3‑TTS 预设声音、参考音频克隆，以及"VoiceDesign 只设计一次、整本书锁定同一 Clone Prompt"的稳定音色模式。
- Go Controller 提供 HTTP、状态机和持久任务队列；4 个 Python 驱动进程通过 HTTP 领取任务、上报进度和结果。
- 严格指纹缓存；参考音频 SHA‑256、参考文本、Prompt 版本、模型 Revision、qwen-tts 版本或任一生成参数变化都会自动失效。
- FLAC 无损中间文件；标准模式抽样 ASR、高质量模式全量 ASR；汉字与带声调拼音双重比较，同音字不误判。
- Whisper Small 快速初检，疑难片段才延迟加载 Medium 复检；GPU TTS 与单路 CPU ASR 有界流水运行。
- 排版下划线不会送入 TTS；纯标点或空白片段自动转为停顿并跳过 ASR。阿拉伯数字、英文数字词、中文数字、繁简和近音拼音使用等价比较。
- 异常片段按页自动刷新，可查看待处理/已人工接受记录、直接撤销误接受，并允许空文本保存为停顿。
- 真实漏读、重复或推理异常最多自动生成三次，每次切换随机种子；单段最终失败不阻塞其余书稿。
- FFmpeg 双遍 EBU R128 响度处理，最终只进行一次 AAC 编码；M4A/M4B 写入书名、作者、语言、封面和真实章节时间。
- 系统健康接口 `/api/health`；任务可暂停、继续、取消、重试，整本书可重置到 pending。

## 架构速览

```text
┌──────────┐   HTTP    ┌──────────────────┐
│ 浏览器   │ ────────► │ Go Controller    │ ◄─── SQLite WAL ─── 数据库
└──────────┘           │  Gin + FSM +     │
                       │  Task Queue      │
                       └────────┬─────────┘
                                │  HTTP 任务协议
        ┌───────────────────────┼───────────────────────┐
        ▼                       ▼                       ▼
  ┌───────────┐           ┌───────────┐           ┌───────────┐
  │  TTS 驱动  │           │ ASR Small │           │ Assembler │
  │ (Python)   │           │   驱动    │           │   驱动    │
  └───────────┘           └───────────┘           └───────────┘
                                ▼
                          ┌───────────┐
                          │ ASR Medium│
                          │   驱动    │
                          └───────────┘
```

- **Controller**（Go，`backend/cmd/audiobook-api`）是唯一的状态持有者；负责 HTTP、状态机、任务队列、文件存储、缓存指纹、安全检查。
- **TTS 驱动**（Python，`audiobook-driver tts`）领取 `generate` 任务，运行 Qwen3-TTS，写出 FLAC。
- **ASR Small 驱动**（Python，`audiobook-driver asr_small`）领取 `validate_small` 任务，用 Whisper Small 回读校验。
- **ASR Medium 驱动**（Python，`audiobook-driver asr_medium`）领取 `validate_medium` 任务，按需加载 Whisper Medium 复检。
- **Assembler 驱动**（Python，`audiobook-driver assembler`）领取 `assemble` 任务，做章节拼接、双遍响度、最终 AAC 编码。

每个驱动是独立进程，可水平扩缩（TTS 驱动受 GPU 显存约束）。详见 [ARCHITECTURE.md](ARCHITECTURE.md) 和 [WORKER_CONTRACT.md](WORKER_CONTRACT.md)。

## 已验证服务器基线

- Ubuntu 26.04 LTS
- AMD Ryzen 5 5600X，15 GiB 内存
- NVIDIA RTX 2080 Ti 22 GiB（SM 7.5），驱动 595.71.05
- Supervisor 4.x，Go 1.24+，Python 3.12，Node.js 22
- FFmpeg 8.0.1
- `/data` 独立持久盘

Turing GPU 默认使用 FP16 + PyTorch SDPA，不启用不适配该架构的 FlashAttention 2，也不使用低效的 BF16 默认值。

## 安装与启动

Controller 把任务数据写入 `/data/audiobook/db/audiobook.sqlite3`，驱动进程读取任务、推理并回写状态。SQLite 使用 WAL、外键约束、30 秒忙等待和 `NORMAL` 同步模式；部署保持单个 Controller，不需要额外数据库服务。

```bash
# 一次性安装宿主机依赖
sudo ./ops/install-host-dependencies.sh

# 编译前端、Go 二进制、Python 虚拟环境
./ops/build-native.sh

# 安装 supervisor 配置
sudo cp .env.example .env
editor .env
sudo ./ops/install-supervisor.sh "$(pwd)" "$(whoami)"
```

`ops/install-host-dependencies.sh` 使用 `apt-get` 拉取 Go、Python 3、Node.js 22、FFmpeg、libsndfile1、supervisor；`ops/build-native.sh` 用 `uv` 构建 3.12 虚拟环境并装入 `[tts,quality]` 可选依赖；`ops/install-supervisor.sh` 通过 `sed` 把 `__PROJECT_DIR__/__APP_USER__/__APP_HOME__` 替换为实际值，写入 `/etc/supervisor/conf.d/audiobook.conf` 并执行 `supervisorctl reread/update`。

进程全部以非 root 用户运行（默认与 `sudo -E` 调用者同名），supervisor 拉起 5 个 program：

| Program | 二进制入口 | autostart | 用途 |
| --- | --- | --- | --- |
| `audiobook-api` | `bin/audiobook-api` | true | Go Controller |
| `audiobook-driver-tts` | `.venv/bin/python -m audiobook.drivers tts` | true | TTS 驱动 |
| `audiobook-driver-asr-small` | `.venv/bin/python -m audiobook.drivers asr_small` | true | ASR Small |
| `audiobook-driver-asr-medium` | `.venv/bin/python -m audiobook.drivers asr_medium` | false | ASR Medium（按需） |
| `audiobook-driver-assembler` | `.venv/bin/python -m audiobook.drivers assembler` | true | Assembler |

局域网访问：`http://192.168.31.118:8787`。

中国大陆服务器推荐从阿里 ModelScope 预下载三个官方模型：

```bash
for model in CustomVoice Base VoiceDesign; do
  uvx --from modelscope==1.38.1 modelscope download \
    --model "Qwen/Qwen3-TTS-12Hz-1.7B-${model}" \
    --revision master \
    --local_dir "/data/models/modelscope/Qwen3-TTS-12Hz-1.7B-${model}"
done
sudo chown -R app:app /data/models
```

示例环境已配置南京大学 PyPI/PyTorch镜像；模型下载完成后，实际生成不依赖云端 API。生产环境固定使用官方 `qwen-tts==0.1.1`，三种能力分别路由到 CustomVoice、Base 和 VoiceDesign，不能互相替代。

常用运维：

```bash
sudo supervisorctl status 'audiobook:*'
tail -F /data/audiobook/logs/api.log \
         /data/audiobook/logs/driver-tts.log \
         /data/audiobook/logs/driver-assembler.log
sudo supervisorctl restart 'audiobook:*'
curl -fsS http://127.0.0.1:8787/api/health
sudo supervisorctl stop 'audiobook:*'
sudo supervisorctl start 'audiobook:*'
sudo supervisorctl start  audiobook-driver-asr-medium
```

按需启停单个 driver：

```bash
sudo supervisorctl start  audiobook-driver-asr-medium
sudo supervisorctl stop   audiobook-driver-asr-medium
```

Supervisor 同时管理 Controller 和 4 个 Driver；配置文件通过 `.env` 共享 SQLite 路径。`.env` 若是从 PostgreSQL 版本遗留文件，建议删除 `AUDIOBOOK_DATABASE_URL` 让其走默认 SQLite 路径，切换不会自动复制原 PostgreSQL 数据。

## 配置

复制 `.env.example` 为 `.env`。常用项：

- `AUDIOBOOK_PORT`：Controller 端口，默认 8787。
- `AUDIOBOOK_DATABASE_URL`：SQLAlchemy SQLite URL，默认
  `sqlite:////data/audiobook/db/audiobook.sqlite3`。
- `AUDIOBOOK_MAX_UPLOAD_MB`：上传限制。
- `AUDIOBOOK_DEFAULT_QUALITY`：`fast`、`standard` 或 `high`。
- `AUDIOBOOK_MAX_RETRIES`：片段自动重试次数。
- `AUDIOBOOK_TTS_BACKEND`：`local` 使用本机 GPU，`openai` 使用 OpenAI 兼容接口，
  `dashscope` 使用阿里云百炼 Qwen3-TTS HTTP 接口；也可在网页设置中切换。
- `AUDIOBOOK_TTS_MODEL_PRESET` / `AUDIOBOOK_TTS_MODEL_CLONE` / `AUDIOBOOK_TTS_MODEL_DESIGN`：三个官方模型路径或标识。
- `AUDIOBOOK_TTS_DEVICE` / `AUDIOBOOK_TTS_DTYPE` / `AUDIOBOOK_TTS_ATTENTION`：设备和推理精度。
- `AUDIOBOOK_TTS_API_URL` / `AUDIOBOOK_TTS_API_KEY` / `AUDIOBOOK_TTS_API_MODEL`：远程后端
  地址、密钥和模型。地址可填写服务根地址、`/v1` 地址或完整端点；DashScope 模式会自动
  转换到官方 Qwen3-TTS HTTP 路径。远程后端当前支持预设音色。
- `AUDIOBOOK_AAC_BITRATE`、`AUDIOBOOK_LOUDNESS_LUFS`、`AUDIOBOOK_TRUE_PEAK_DB`：最终音频参数。
- `AUDIOBOOK_ASR_MODEL` / `AUDIOBOOK_ASR_MODEL_MEDIUM`：Small 初检和 Medium 复检模型。
- `AUDIOBOOK_ASR_ENABLED`：是否启用 Whisper 回读校验；设为 `false` 后所有质量档位只做音频结构校验，且无需安装 `quality` 可选依赖。
- `AUDIOBOOK_ASR_CPU_THREADS`、`AUDIOBOOK_ASR_SMALL_BEAM_SIZE`、`AUDIOBOOK_ASR_MEDIUM_BEAM_SIZE`：CPU 校验并发资源和搜索宽度。
- `AUDIOBOOK_ASR_ACCEPT_SIMILARITY` / `AUDIOBOOK_ASR_SHORT_PHONETIC_SIMILARITY`：字符/拼音通过阈值。
- `AUDIOBOOK_PIPELINE_DEPTH`：TTS→ASR 有界队列深度；15 GiB 服务器保持为 2。
- `AUDIOBOOK_CONTROLLER_URL`：驱动进程连接 Controller 的根地址；默认 `http://127.0.0.1:8787`。
- `AUDIOBOOK_CONTROLLER_HOST` / `AUDIOBOOK_CONTROLLER_PORT` / `AUDIOBOOK_CONTROLLER_TIMEOUT`：驱动连接 Controller 的备用配置（当 `AUDIOBOOK_CONTROLLER_URL` 未设置时生效）。
- `AUDIOBOOK_WORKER_POLL_SECONDS`：驱动空轮询间隔，默认 1.0。

构建不含 Whisper 的轻量环境时，跳过 quality 可选依赖并关闭运行时 ASR：

```bash
INSTALL_WHISPER=0 ./ops/build-native.sh
# .env 中设置 AUDIOBOOK_ASR_ENABLED=false
```

不要把 `.env`、数据库、书籍、参考声音、模型或生成音频提交到 Git。

## 数据目录

```text
/data/audiobook/
├── db/audiobook.sqlite3  SQLite 主数据库（运行时还会产生 `-wal`/`-shm` 文件）
├── jobs/<job-id>/
│   ├── source/          原始电子书与封面
│   ├── text/            原始/规范化章节文本
│   ├── segments/        无损片段及添加停顿后的片段
│   ├── validation/      片段校验 JSON
│   ├── chapters/        章节级 FLAC
│   ├── output/          M4A、M4B、无损母版和报告
│   └── manifest.json
├── voices/<voice-id>/
├── cache/segments/
└── logs/                Controller 与各 Driver 的运行日志（API / driver-*.log）
```

模型在 `/data/models`，与应用数据分开备份。运行时日志由 supervisor 写入 `/data/audiobook/logs/`，单文件 20–50 MiB、保留 5 份。

## 上线验收记录

2026-07-16 在目标服务器完成以下真实验收：

- CustomVoice 两章任务：36.96 秒音频，M4A/M4B、章节、元数据、AAC-LC、24 kHz 单声道均通过 ffprobe；成品为 -18.0 LUFS、-2.0 dBFS true peak。
- 规范双章 EPUB 在生产接口解析为 2 章/4 片段，真实推理生成 15.28 秒 M4A/M4B，两个章节时间均通过 ffprobe。
- 驱动进程在第二片段推理时被强制终止，重启后从 1/3 检查点自动恢复并完成，没有残留 partial 文件。
- Base 模型用 17.52 秒参考音频完成真实声音克隆。
- VoiceDesign 独立模型完成中文描述声音生成；网页已提供"描述声音"入口。
- 高质量模式用本地 faster-whisper-small 全量回读，简繁归一后相似度 0.90，无人工接受自动完成。
- 安全升级后重新验证 multipart 上传、缓存命中、组装和下载；Python 与前端生产依赖审计均为 0 个已知漏洞。

当前局域网入口为 `http://192.168.31.118:8787`；防火墙只允许 `192.168.31.0/24` 访问 SSH 和 8787。系统没有账号认证，不得直接暴露到互联网。

## 备份与恢复

先停止 Controller 和所有驱动进程，再备份整个应用目录；必须同时保留 SQLite 主文件及可能存在的 WAL/SHM 文件：

```bash
mkdir -p /data/backups/audiobook
sudo supervisorctl stop 'audiobook:*'
rsync -a --delete /data/audiobook/ /data/backups/audiobook/current/
```

恢复时保持服务停止，恢复 `/data/audiobook` 后再启动：

```bash
sudo supervisorctl stop 'audiobook:*'
rsync -a --delete /data/backups/audiobook/current/ /data/audiobook/
sudo supervisorctl start 'audiobook:*'
```

Driver 启动时把遗留 `processing` 片段恢复为 `pending`，把 `running/assembling` 任务恢复为 `queued`。已验证 FLAC 与数据库记录共同构成检查点。

旧数据目录改名时，先停止所有进程并使用迁移工具。工具默认只检查；确认输出后再加
`--apply`，它会 checkpoint WAL、备份数据库、移动目录并更新数据库中的绝对路径：

```bash
sudo supervisorctl stop 'audiobook:*'
./bin/audiobook-migrate --from /path/to/old-data --to /data/audiobook
./bin/audiobook-migrate --from /path/to/old-data --to /data/audiobook --apply
```

## 更新

```bash
git pull --ff-only
./ops/build-native.sh
sudo supervisorctl restart 'audiobook:*'
```

更新前备份数据。

## 卸载

```bash
sudo supervisorctl stop 'audiobook:*'
sudo rm /etc/supervisor/conf.d/audiobook.conf
sudo supervisorctl reread
sudo supervisorctl update
```

上述命令不会删除 `/data/audiobook` 或 `/data/models`。只有在确认不再需要数据后才手动删除。

## 常见问题

- **GPU 不可用**：Driver 进程会检查本地 GPU；先运行 `nvidia-smi`，再运行 `.venv/bin/python -c 'import torch; print(torch.cuda.is_available())'`，确认系统级 NVIDIA 驱动和 PyTorch CUDA 版本齐全。
- **模型下载失败**：检查 DNS/镜像；可重启 Driver 进程继续下载。已完成的片段不会丢失。
- **磁盘不足**：健康页会降级，TTS 驱动在少于 2 GiB 时停止领取新片段。清理已确认不需要的任务或扩容，不要直接删除运行中任务目录。
- **驱动不停重启**：`supervisorctl status` 查看状态；`tail /data/audiobook/logs/api.log` 确认 Controller 的 `/api/internal/tasks/claim` 仍可访问。驱动崩溃会回退到指数退避。
- **EPUB 无章节**：确认文件无 DRM 且 OPF/spine 有效；系统不会处理 DRM。
- **任务失败**：任务详情显示整理后的错误和异常片段。修改文本或声音后只重新生成受影响片段。
- **状态卡住**：通过 `POST /api/jobs/{id}/retry` 或 `cancel` 让任务重新进入队列；不要直接改数据库。

## 许可证与第三方组件

本项目代码使用 MIT 许可证。核心模型与代码来自 [QwenLM/Qwen3-TTS](https://github.com/QwenLM/Qwen3-TTS)（Apache‑2.0）。设计与算法评估参考 `tts-audiobook-tool`（MIT）、`ebook2audiobook`（Apache‑2.0）和 `awaaz`（MIT）；当前未直接复制它们的源文件。详见 `TECHNICAL_EVALUATION.md`。
