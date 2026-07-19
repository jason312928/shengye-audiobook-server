# 🎧

# Audiobook

### 📚 将 TXT / EPUB 稳定转换为带章节、封面与元数据的 M4A / M4B

面向个人 Linux 服务器的本地有声书生成系统。支持 🎙️ Qwen3‑TTS 官方预设音色、🧬 参考音频克隆与 ✨ 自然语言声音设计，并通过 📋 持久任务队列、🔍 ASR 回读校验和 💾 断点恢复完成长篇书稿生成。

**📄 TXT / EPUB　→　🧹 解析清洗　→　🗣️ 语音生成　→　🧠 回读校验　→　🎚️ 音频处理　→　🎵 M4A / M4B**

[![License: MIT](https://img.shields.io/badge/License-MIT-2ea44f.svg)](LICENSE)
![Linux](https://img.shields.io/badge/Platform-Linux-FCC624?logo=linux\&logoColor=111)
![Go](https://img.shields.io/badge/Go-1.24%2B-00ADD8?logo=go\&logoColor=white)
![Python](https://img.shields.io/badge/Python-3.12-3776AB?logo=python\&logoColor=white)
![Node.js](https://img.shields.io/badge/Node.js-22-339933?logo=nodedotjs\&logoColor=white)
![Qwen3-TTS](https://img.shields.io/badge/Qwen3--TTS-1.7B-7C3AED)
![FFmpeg](https://img.shields.io/badge/FFmpeg-8.0-007808?logo=ffmpeg\&logoColor=white)

[✨ 核心能力](#features) · [🏗️ 系统架构](#architecture) · [🚀 快速开始](#quick-start) · [⚙️ 配置说明](#configuration) · [🛠️ 运维指南](#operations) · [❓ 常见问题](#faq)

## 🧭 项目简介

Audiobook  采用 **Controller + Drivers** 架构：

- **Go Controller**：负责 HTTP API、状态机、持久任务队列、文件存储与缓存指纹。
- **Python Drivers**：按职责拆分为 TTS、ASR Small、ASR Medium 和 Assembler 四个独立进程。
- **Supervisor**：统一负责进程拉起、崩溃重启、优雅停止与日志轮转。
- **SQLite WAL**：保存任务与状态，不需要额外部署数据库服务。

浏览器、API、推理、校验与音频合并彼此解耦；Driver 可按资源情况独立启停或水平扩缩。

### 🔄 一条完整的生成链路

```text
TXT / EPUB
    ↓
解析、清洗与分段
    ↓
Qwen3-TTS 生成 FLAC
    ↓
Whisper Small 初检 ──疑难片段──► Whisper Medium 复检
    ↓
FFmpeg 双遍响度 + 章节拼接
    ↓
M4A / M4B + 封面 + 元数据 + 章节时间
```

***

<a id="features"></a>

## 🌟 核心能力

| <br /> | 能力          | 说明                                                                                             |
| ------ | ----------- | ---------------------------------------------------------------------------------------------- |
| 📚     | **书稿解析**    | 支持 TXT 与 EPUB；自动检测常见中文编码，处理异常换行、空白与不可见字符。EPUB 会校验 Zip Slip / 压缩炸弹，并按 OPF spine 与 TOC 锚点恢复真实章节。 |
| 🌏     | **多语言规范化**  | 中文、英文、日文分别规范化和分段；保护 URL、小数、缩写、引号，并兼容繁简、数字表达与近音拼音。                                              |
| 🎙️    | **三种声音模式**  | 官方预设音色、参考音频克隆、自然语言 VoiceDesign；声音设计只执行一次，整本书锁定同一 Clone Prompt。                                 |
| 🧠     | **分级质量校验**  | 标准模式抽样 ASR，高质量模式全量 ASR；Whisper Small 快速初检，疑难片段再加载 Medium 复检。                                   |
| 🔁     | **自动纠错与重试** | 漏读、重复或推理异常最多自动生成三次，每次切换随机种子；单段失败不会阻塞整本书。                                                       |
| 🧬     | **严格指纹缓存**  | 参考音频 SHA‑256、参考文本、Prompt 版本、模型 Revision、qwen-tts 版本或生成参数变化都会触发缓存失效。                            |
| 💾     | **断点恢复**    | Driver 崩溃或服务器重启后，可从已完成的 FLAC 检查点继续，不重复生成已成功片段。                                                 |
| 🎚️    | **专业音频输出**  | FLAC 无损中间文件；FFmpeg 双遍 EBU R128 响度处理；最终仅进行一次 AAC 编码。                                            |
| 🏷️    | **完整书籍元数据** | M4A / M4B 写入书名、作者、语言、封面和真实章节时间。                                                                |
| 🖥️    | **可视化任务管理** | 支持暂停、继续、取消、重试、整书重置；异常片段可人工接受、撤销接受或保存为空白停顿。                                                     |
| 🩺     | **健康检查**    | 提供 `/api/health`，并在磁盘空间不足等情况下主动降级。                                                             |

### 🔍 质量校验细节

- 汉字与带声调拼音双重比较，降低同音字误判。
- 排版下划线不送入 TTS；纯标点或空白片段自动转换为停顿并跳过 ASR。
- 阿拉伯数字、英文数字词、中文数字、繁简与近音拼音使用等价比较。
- GPU TTS 与单路 CPU ASR 通过有界流水线并行运行，避免内存无限增长。

***

<a id="architecture"></a>

## 🏗️ 系统架构

```text
┌──────────┐   HTTP    ┌──────────────────┐
│ 浏览器   │ ────────► │ Go Controller    │ ◄── SQLite WAL ── 数据库
└──────────┘           │ Gin + FSM +      │
                       │ Task Queue        │
                       └────────┬─────────┘
                                │ HTTP 任务协议
        ┌───────────────────────┼───────────────────────┐
        ▼                       ▼                       ▼
  ┌───────────┐           ┌───────────┐           ┌───────────┐
  │ TTS Driver│           │ ASR Small │           │ Assembler │
  │  Python   │           │  Driver   │           │  Driver   │
  └───────────┘           └─────┬─────┘           └───────────┘
                                │ 疑难片段
                                ▼
                          ┌───────────┐
                          │ ASR Medium│
                          │  Driver   │
                          └───────────┘
```

| 组件                    | 入口                            | 职责                                              |
| --------------------- | ----------------------------- | ----------------------------------------------- |
| **Controller**        | `backend/cmd/audiobook-api`   | 唯一状态持有者；负责 HTTP、状态机、任务队列、文件存储、缓存指纹与安全检查。        |
| **TTS Driver**        | `audiobook-driver tts`        | 领取 `generate` 任务，运行 Qwen3‑TTS 并写出 FLAC。         |
| **ASR Small Driver**  | `audiobook-driver asr_small`  | 领取 `validate_small` 任务，用 Whisper Small 回读初检。    |
| **ASR Medium Driver** | `audiobook-driver asr_medium` | 领取 `validate_medium` 任务，按需加载 Whisper Medium 复检。 |
| **Assembler Driver**  | `audiobook-driver assembler`  | 领取 `assemble` 任务，完成章节拼接、双遍响度和最终 AAC 编码。         |

每个 Driver 都是独立进程，可水平扩缩；TTS Driver 的扩缩数量主要受 GPU 显存约束。

进一步阅读：[ARCHITECTURE.md](ARCHITECTURE.md) · [WORKER\_CONTRACT.md](WORKER_CONTRACT.md)

***

## 🧰 已验证服务器基线

| 项目       | 已验证配置                                          |
| -------- | ---------------------------------------------- |
| 操作系统     | Ubuntu 26.04 LTS                               |
| CPU / 内存 | AMD Ryzen 5 5600X / 15 GiB                     |
| GPU      | NVIDIA RTX 2080 Ti 22 GiB（SM 7.5），驱动 595.71.05 |
| 运行环境     | Supervisor 4.x、Go 1.24+、Python 3.12、Node.js 22 |
| 音频工具     | FFmpeg 8.0.1                                   |
| 数据盘      | `/data` 独立持久盘                                  |

> \[!NOTE]
> Turing GPU 默认使用 **FP16 + PyTorch SDPA**。不启用不适配该架构的 FlashAttention 2，也不使用效率较低的 BF16 默认值。

***

## 🚀 快速开始

### 1. 📦 安装宿主机依赖

```bash
sudo ./ops/install-host-dependencies.sh
```

### 2. 🏗️ 构建应用

```bash
./ops/build-native.sh
```

### 3. ⚙️ 配置环境变量

```bash
sudo cp .env.example .env
editor .env
```

### 4. 🚦 安装并启动 Supervisor 服务

```bash
sudo ./ops/install-supervisor.sh "$(pwd)" "$(whoami)"
```

### 5. ✅ 检查服务

```bash
sudo supervisorctl status 'audiobook:*'
curl -fsS http://127.0.0.1:8787/api/health
```

浏览器访问：`http://<server-ip>:8787`

<details>
<summary><strong>📦 安装脚本做了什么</strong></summary>

- `ops/install-host-dependencies.sh`：通过 `apt-get` 安装 Go、Python 3、Node.js 22、FFmpeg、libsndfile1 和 Supervisor。
- `ops/build-native.sh`：使用 `uv` 创建 Python 3.12 虚拟环境，并安装 `[tts,quality]` 可选依赖，同时构建前端与 Go 二进制。
- `ops/install-supervisor.sh`：将模板中的 `__PROJECT_DIR__`、`__APP_USER__`、`__APP_HOME__` 替换为实际值，写入 `/etc/supervisor/conf.d/audiobook.conf`，随后执行 `supervisorctl reread/update`。

所有进程均以非 root 用户运行，默认与 `sudo -E` 调用者同名。

</details>

### 🧩 Supervisor 进程

| Program                       | 二进制入口                                              | 自动启动 | 用途              |
| ----------------------------- | -------------------------------------------------- | :--: | --------------- |
| `audiobook-api`               | `bin/audiobook-api`                                |   ✅  | Go Controller   |
| `audiobook-driver-tts`        | `.venv/bin/python -m audiobook.drivers tts`        |   ✅  | TTS Driver      |
| `audiobook-driver-asr-small`  | `.venv/bin/python -m audiobook.drivers asr_small`  |   ✅  | ASR Small       |
| `audiobook-driver-asr-medium` | `.venv/bin/python -m audiobook.drivers asr_medium` |  ⏸️  | ASR Medium，按需启动 |
| `audiobook-driver-assembler`  | `.venv/bin/python -m audiobook.drivers assembler`  |   ✅  | Assembler       |

### 🇨🇳 中国大陆模型下载

推荐从 ModelScope 预下载三个官方模型：

```bash
for model in CustomVoice Base VoiceDesign; do
  uvx --from modelscope==1.38.1 modelscope download \
    --model "Qwen/Qwen3-TTS-12Hz-1.7B-${model}" \
    --revision master \
    --local_dir "/data/models/modelscope/Qwen3-TTS-12Hz-1.7B-${model}"
done

sudo chown -R app:app /data/models
```

示例环境使用南京大学 PyPI / PyTorch 镜像。模型下载完成后，本地生成不依赖云端 API。生产环境固定使用官方 `qwen-tts==0.1.1`；CustomVoice、Base 与 VoiceDesign 分别承担不同能力，不能互相替代。

***

<a id="configuration"></a>

## ⚙️ 配置说明

Controller 默认将任务数据写入：

```text
/data/audiobook/db/audiobook.sqlite3
```

SQLite 使用 WAL、外键约束、30 秒忙等待与 `NORMAL` 同步模式。部署应保持单个 Controller，不需要额外数据库服务。

<details open>
<summary><strong>🎛️ 常用配置项</strong></summary>

| 配置项                                       | 说明                                                                              |
| ----------------------------------------- | ------------------------------------------------------------------------------- |
| `AUDIOBOOK_PORT`                          | Controller 端口，默认 `8787`。                                                        |
| `AUDIOBOOK_DATABASE_URL`                  | SQLAlchemy SQLite URL，默认 `sqlite:////data/audiobook/db/audiobook.sqlite3`。      |
| `AUDIOBOOK_MAX_UPLOAD_MB`                 | 上传文件大小限制。                                                                       |
| `AUDIOBOOK_DEFAULT_QUALITY`               | 默认质量档位：`fast`、`standard` 或 `high`。                                              |
| `AUDIOBOOK_MAX_RETRIES`                   | 单片段自动重试次数。                                                                      |
| `AUDIOBOOK_TTS_BACKEND`                   | `local` 使用本机 GPU；`openai` 使用 OpenAI 兼容接口；`dashscope` 使用阿里云百炼 Qwen3‑TTS HTTP 接口。 |
| `AUDIOBOOK_TTS_MODEL_PRESET`              | 官方预设音色模型路径或标识。                                                                  |
| `AUDIOBOOK_TTS_MODEL_CLONE`               | 参考音频克隆模型路径或标识。                                                                  |
| `AUDIOBOOK_TTS_MODEL_DESIGN`              | VoiceDesign 模型路径或标识。                                                            |
| `AUDIOBOOK_TTS_DEVICE`                    | TTS 推理设备。                                                                       |
| `AUDIOBOOK_TTS_DTYPE`                     | TTS 推理精度。                                                                       |
| `AUDIOBOOK_TTS_ATTENTION`                 | Attention 实现。                                                                   |
| `AUDIOBOOK_TTS_API_URL`                   | 远程 TTS 服务根地址、`/v1` 地址或完整端点。                                                     |
| `AUDIOBOOK_TTS_API_KEY`                   | 远程 TTS 服务密钥。                                                                    |
| `AUDIOBOOK_TTS_API_MODEL`                 | 远程 TTS 模型名。                                                                     |
| `AUDIOBOOK_AAC_BITRATE`                   | 最终 AAC 比特率。                                                                     |
| `AUDIOBOOK_LOUDNESS_LUFS`                 | 成品目标响度。                                                                         |
| `AUDIOBOOK_TRUE_PEAK_DB`                  | 成品 true peak 上限。                                                                |
| `AUDIOBOOK_ASR_MODEL`                     | Whisper Small 初检模型。                                                             |
| `AUDIOBOOK_ASR_MODEL_MEDIUM`              | Whisper Medium 复检模型。                                                            |
| `AUDIOBOOK_ASR_ENABLED`                   | 是否启用 Whisper 回读校验。                                                              |
| `AUDIOBOOK_ASR_CPU_THREADS`               | ASR CPU 线程数。                                                                    |
| `AUDIOBOOK_ASR_SMALL_BEAM_SIZE`           | Small 模型搜索宽度。                                                                   |
| `AUDIOBOOK_ASR_MEDIUM_BEAM_SIZE`          | Medium 模型搜索宽度。                                                                  |
| `AUDIOBOOK_ASR_ACCEPT_SIMILARITY`         | 字符相似度通过阈值。                                                                      |
| `AUDIOBOOK_ASR_SHORT_PHONETIC_SIMILARITY` | 短文本拼音相似度阈值。                                                                     |
| `AUDIOBOOK_PIPELINE_DEPTH`                | TTS → ASR 有界队列深度；15 GiB 服务器建议保持为 `2`。                                           |
| `AUDIOBOOK_CONTROLLER_URL`                | Driver 连接 Controller 的根地址，默认 `http://127.0.0.1:8787`。                           |
| `AUDIOBOOK_CONTROLLER_HOST`               | `AUDIOBOOK_CONTROLLER_URL` 未设置时使用的备用主机。                                         |
| `AUDIOBOOK_CONTROLLER_PORT`               | 备用 Controller 端口。                                                               |
| `AUDIOBOOK_CONTROLLER_TIMEOUT`            | Driver 请求 Controller 的超时时间。                                                     |
| `AUDIOBOOK_WORKER_POLL_SECONDS`           | Driver 空轮询间隔，默认 `1.0` 秒。                                                        |

DashScope 模式会自动转换为官方 Qwen3‑TTS HTTP 路径。远程后端当前支持预设音色。

</details>

### 🪶 轻量构建：关闭 Whisper

```bash
INSTALL_WHISPER=0 ./ops/build-native.sh
```

并在 `.env` 中设置：

```dotenv
AUDIOBOOK_ASR_ENABLED=false
```

关闭后，所有质量档位仅执行音频结构校验，也不需要安装 `quality` 可选依赖。

> \[!CAUTION]
> 不要将 `.env`、数据库、书籍、参考声音、模型或生成音频提交到 Git。

***

<a id="operations"></a>

## 🛠️ 运维指南

### ⌨️ 常用命令

```bash
# 查看全部进程
sudo supervisorctl status 'audiobook:*'

# 跟踪主要日志
tail -F /data/audiobook/logs/api.log \
        /data/audiobook/logs/driver-tts.log \
        /data/audiobook/logs/driver-assembler.log

# 重启全部进程
sudo supervisorctl restart 'audiobook:*'

# 健康检查
curl -fsS http://127.0.0.1:8787/api/health

# 停止 / 启动全部进程
sudo supervisorctl stop 'audiobook:*'
sudo supervisorctl start 'audiobook:*'

# 按需启动 / 停止 Medium 复检
sudo supervisorctl start audiobook-driver-asr-medium
sudo supervisorctl stop  audiobook-driver-asr-medium
```

> \[!NOTE]
> 如果 `.env` 来自旧 PostgreSQL 版本，建议删除 `AUDIOBOOK_DATABASE_URL`，使用默认 SQLite 路径。切换数据库不会自动迁移原 PostgreSQL 数据。

### 🗂️ 数据目录

```text
/data/audiobook/
├── db/
│   └── audiobook.sqlite3  # 运行时还会生成 -wal / -shm
├── jobs/<job-id>/
│   ├── source/            # 原始电子书与封面
│   ├── text/              # 原始 / 规范化章节文本
│   ├── segments/          # 无损片段与添加停顿后的片段
│   ├── validation/        # 片段校验 JSON
│   ├── chapters/          # 章节级 FLAC
│   ├── output/            # M4A、M4B、无损母版与报告
│   └── manifest.json
├── voices/<voice-id>/
├── cache/segments/
└── logs/                  # Controller 与 Driver 日志
```

模型保存在 `/data/models`，与应用数据分开备份。Supervisor 将运行时日志写入 `/data/audiobook/logs/`；单文件约 20–50 MiB，保留 5 份。

<details>
<summary><strong>💾 备份与恢复</strong></summary>

备份前停止 Controller 与所有 Driver，并同时保留 SQLite 主文件及可能存在的 WAL / SHM 文件：

```bash
mkdir -p /data/backups/audiobook
sudo supervisorctl stop 'audiobook:*'
rsync -a --delete /data/audiobook/ /data/backups/audiobook/current/
```

恢复时保持服务停止：

```bash
sudo supervisorctl stop 'audiobook:*'
rsync -a --delete /data/backups/audiobook/current/ /data/audiobook/
sudo supervisorctl start 'audiobook:*'
```

Driver 启动时会将遗留 `processing` 片段恢复为 `pending`，并将 `running` / `assembling` 任务恢复为 `queued`。已验证 FLAC 与数据库记录可以共同构成检查点。

</details>

<details>
<summary><strong>📁 迁移数据目录</strong></summary>

迁移工具默认仅检查。确认输出后添加 `--apply`；工具会 checkpoint WAL、备份数据库、移动目录并更新数据库中的绝对路径。

```bash
sudo supervisorctl stop 'audiobook:*'
./bin/audiobook-migrate --from /path/to/old-data --to /data/audiobook
./bin/audiobook-migrate --from /path/to/old-data --to /data/audiobook --apply
```

</details>

<details>
<summary><strong>⬆️ 更新</strong></summary>

更新前先备份数据：

```bash
git pull --ff-only
./ops/build-native.sh
sudo supervisorctl restart 'audiobook:*'
```

</details>

<details>
<summary><strong>🗑️ 卸载</strong></summary>

```bash
sudo supervisorctl stop 'audiobook:*'
sudo rm /etc/supervisor/conf.d/audiobook.conf
sudo supervisorctl reread
sudo supervisorctl update
```

上述命令不会删除 `/data/audiobook` 或 `/data/models`。只有确认不再需要数据后，才应手动删除。

</details>

***

<a id="validation"></a>

## ✅ 上线验收记录

目标服务器于 **2026-07-16** 完成真实验收：

- 🎙️ **CustomVoice**：两章任务生成 36.96 秒音频；M4A / M4B、章节、元数据、AAC-LC、24 kHz 单声道均通过 `ffprobe`；成品达到 -18.0 LUFS、-2.0 dBFS true peak。
- 📚 **EPUB 解析**：规范双章 EPUB 被解析为 2 章 / 4 片段，真实推理生成 15.28 秒 M4A / M4B，两个章节时间均通过 `ffprobe`。
- 💾 **断点恢复**：在第二片段推理时强制终止 Driver，重启后从 1 / 3 检查点继续并完成，无残留 partial 文件。
- 🧬 **声音克隆**：Base 模型使用 17.52 秒参考音频完成真实声音克隆。
- ✨ **VoiceDesign**：独立模型完成中文描述声音生成，网页已提供“描述声音”入口。
- 🧠 **高质量校验**：本地 faster-whisper-small 全量回读，简繁归一后相似度 0.90，无需人工接受即可完成。
- 🛡️ **安全与依赖**：重新验证 multipart 上传、缓存命中、组装与下载；Python 和前端生产依赖审计均为 0 个已知漏洞。

目标部署通过防火墙限制 SSH 与应用端口仅在可信局域网内访问。

***

<a id="faq"></a>

## ❓ 常见问题

<details open>
<summary><strong>🖥️ GPU 不可用</strong></summary>

先检查系统驱动，再确认 PyTorch CUDA：

```bash
nvidia-smi
.venv/bin/python -c 'import torch; print(torch.cuda.is_available())'
```

确保系统级 NVIDIA 驱动与 PyTorch CUDA 版本匹配。

</details>

<details>
<summary><strong>📥 模型下载失败</strong></summary>

检查 DNS 与镜像配置。Driver 可在模型下载恢复后重新启动；已完成的音频片段不会丢失。

</details>

<details>
<summary><strong>💽 磁盘空间不足</strong></summary>

健康页会进入降级状态；可用空间少于 2 GiB 时，TTS Driver 停止领取新片段。清理已确认不需要的任务或扩容，不要直接删除运行中任务目录。

</details>

<details>
<summary><strong>🔄 Driver 不停重启</strong></summary>

```bash
sudo supervisorctl status 'audiobook:*'
tail /data/audiobook/logs/api.log
```

确认 Controller 的 `/api/internal/tasks/claim` 仍可访问。Driver 崩溃后会使用指数退避重试。

</details>

<details>
<summary><strong>📖 EPUB 没有章节</strong></summary>

确认文件无 DRM，且 OPF / spine 结构有效。系统不会处理 DRM 内容。

</details>

<details>
<summary><strong>🚧 任务失败或状态卡住</strong></summary>

任务详情页会显示整理后的错误和异常片段。修改文本或声音后，仅重新生成受影响片段。

状态卡住时，使用：

```text
POST /api/jobs/{id}/retry
POST /api/jobs/{id}/cancel
```

不要直接修改数据库。

</details>

***

## 📜 许可证与致谢

本项目代码使用 [MIT License](LICENSE)。
