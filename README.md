# 🎧 Audiobook

### 📚 TXT / EPUB → M4A / M4B 有声书生成

本地自托管，支持 🎙️ 预设音色、🧬 声音克隆、✨ VoiceDesign，带 🔍 ASR 回读校验和 💾 断点恢复。

**📄 TXT / EPUB　→　🧹 解析清洗　→　🗣️ 语音生成　→　🧠 回读校验　→　🎚️ 音频处理　→　🎵 M4A / M4B**

[![License: MIT](https://img.shields.io/badge/License-MIT-2ea44f.svg)](LICENSE)
![Linux](https://img.shields.io/badge/Platform-Linux-FCC624?logo=linux&logoColor=111)
![Go](https://img.shields.io/badge/Go-1.25-00ADD8?logo=go&logoColor=white)
![Python](https://img.shields.io/badge/Python-3.12-3776AB?logo=python&logoColor=white)
![Node.js](https://img.shields.io/badge/Node.js-22-339933?logo=nodedotjs&logoColor=white)
![Qwen3-TTS](https://img.shields.io/badge/Qwen3--TTS-1.7B-7C3AED)
![FFmpeg](https://img.shields.io/badge/FFmpeg-8.0-007808?logo=ffmpeg&logoColor=white)

[✨ 核心能力](#features) · [🏗️ 架构](#architecture) · [🚀 快速开始](#quick-start) · [⚙️ 配置](#configuration) · [🛠️ 运维](#operations) · [❓ FAQ](#faq)

## 🧭 架构

**单 Go 进程 + 轻量 Python 推理服务**：Go 负责 API、状态机、任务队列和三个 Worker 协程（TTS / ASR / Assembler），Python 只管模型推理。

```text
┌──────────┐   HTTP    ┌──────────────────────────────────────────────┐
│ 浏览器   │ ────────► │ Go Controller                                │
└──────────┘           │  ├─ HTTP / 状态机 / 任务队列 / 静态文件          │
                       │  ├─ TTS Worker (goroutine)                   │ ◄── SQLite WAL
                       │  │     ├─ online → DashScope / OpenAI        │
                       │  │     └─ local  → Python TTS 服务            │
                       │  ├─ ASR Worker (goroutine) → Python ASR 服务   │
                       │  └─ Assembler Worker (goroutine) → FFmpeg     │
                       └──────────────────────────────────────────────┘
```

### 数据流

```text
TXT / EPUB → 解析清洗 → Qwen3-TTS → faster-whisper 校验 → FFmpeg 响度处理 → M4A / M4B
```

***

<a id="features"></a>

## 🌟 核心能力

|   | 能力 | 说明 |
|---|------|------|
| 📚 | **书稿解析** | TXT / EPUB，自动检测编码，校验 Zip Slip / 压缩炸弹 |
| 🌏 | **多语言** | 中/英/日分别规范化分段，保护 URL、小数、缩写 |
| 🎙️ | **三种声音** | 预设音色、参考音频克隆、自然语言 VoiceDesign |
| 🛰️ | **TTS 双模** | `online`（DashScope/OpenAI）、`local`（Qwen3-TTS）、`auto` 回落 |
| 🧠 | **分级校验** | 标准模式抽样 ASR，高质量全量；Small 初检 → Medium 复检 |
| 🔁 | **自动重试** | 最多 3 次，每次切换种子，单段失败不阻塞整书 |
| 🧬 | **指纹缓存** | SHA-256 哈希，参数变化自动失效 |
| 💾 | **断点恢复** | 崩溃重启后从未完成检查点继续 |
| 🎚️ | **专业音频** | FLAC 中间格式，EBU R128 双遍响度，一次 AAC 编码 |
| 🏷️ | **完整元数据** | M4A/M4B 写入书名、作者、封面、章节时间 |
| 🖥️ | **可视化管理** | 暂停/继续/取消/重试，异常片段人工审核 |
| 🩺 | **健康检查** | `/api/health`，磁盘不足自动降级 |

***

<a id="architecture"></a>

## 🏗️ 组件

| 组件 | 入口 | 职责 |
|------|------|------|
| **Controller** | `bin/audiobook-api` | HTTP API、状态机、任务队列、Worker 协程 |
| **TTS Worker** | Controller 内 goroutine | 领取 `generate` 任务，路由到 online/local |
| **TTS 服务** | `python -m audiobook_inference tts` | Qwen3-TTS 推理，端口 8791 |
| **ASR Worker** | Controller 内 goroutine | 领取 `validate_small/medium` 任务 |
| **ASR 服务** | `python -m audiobook_inference asr` | faster-whisper 推理，端口 8792 |
| **Assembler** | Controller 内 goroutine | FFmpeg 拼接、响度、编码 |

> 旧 Driver 协议（`/api/internal/*`、`claim`/`heartbeat`）已删除。详见 [WORKER_CONTRACT.md](WORKER_CONTRACT.md)。

### 环境基线

| 项目 | 配置 |
|------|------|
| OS | Ubuntu 26.04 LTS |
| CPU | AMD Ryzen 5 5600X / 15 GiB |
| GPU | RTX 2080 Ti 22 GiB（SM 7.5），FP16 + SDPA |
| 运行时 | Supervisor 4.x、Go 1.25+、Python 3.12、Node.js 22 |
| 音频 | FFmpeg 8.0.1 |

***

<a id="quick-start"></a>

## 🚀 快速开始

```bash
# 1. 安装依赖
sudo ./ops/install-host-dependencies.sh

# 2. 构建
./ops/build-native.sh

# 3. 配置
sudo cp config.yaml.example config.yaml
editor config.yaml

# 4. 安装 Supervisor 服务
sudo ./ops/install-supervisor.sh "$(pwd)" "$(whoami)"

# 5. 检查
sudo supervisorctl status 'audiobook:*'
curl -fsS http://127.0.0.1:8787/api/health
curl -fsS http://127.0.0.1:8791/health
curl -fsS http://127.0.0.1:8792/health
```

浏览器访问 `http://<ip>:8787`

### Supervisor 进程

| Program | 入口 | 用途 |
|---------|------|------|
| `audiobook-api` | `bin/audiobook-api` | Go Controller |
| `audiobook-tts-server` | `.venv/bin/python -m audiobook_inference tts` | TTS 推理 |
| `audiobook-asr-server` | `.venv/bin/python -m audiobook_inference asr` | ASR 推理 |

### 🇨🇳 从 ModelScope 下载模型

```bash
for model in CustomVoice Base VoiceDesign; do
  uvx --from modelscope==1.38.1 modelscope download \
    --model "Qwen/Qwen3-TTS-12Hz-1.7B-${model}" \
    --local_dir "/data/models/modelscope/Qwen3-TTS-12Hz-1.7B-${model}"
done
sudo chown -R app:app /data/models
```

***

<a id="configuration"></a>

## ⚙️ 配置

所有字段均可通过 `AUDIOBOOK_<SECTION>_<KEY>` 环境变量覆盖，详见 `config.yaml.example`。

<details>
<summary><strong>📋 常用配置项</strong></summary>

### `server`

| 键 | 说明 | 默认值 |
|----|------|--------|
| `host` / `port` | 监听地址 | `0.0.0.0:8787` |
| `data_dir` | 数据根目录 | `/data/audiobook` |
| `database_url` | SQLite 路径 | `sqlite:////data/audiobook/db/audiobook.sqlite3` |
| `static_dir` | 前端 dist | `frontend/dist` |
| `model_cache` | 模型缓存 | `/data/models` |

### `task`

| 键 | 说明 | 默认值 |
|----|------|--------|
| `default_quality` | `fast` / `standard` / `high` | `standard` |
| `max_retries` | 单段重试次数 | `2` |
| `aac_bitrate` | 输出码率 | `96k` |
| `loudness_lufs` | 目标响度 | `-18` |
| `true_peak_db` | 峰值上限 | `-2.0` |

### `tts`

| 键 | 说明 | 默认值 |
|----|------|--------|
| `backend` | `online` / `local` / `auto` | `local` |
| `online_backend` | `dashscope` / `openai` | `dashscope` |
| `api_url` / `api_key` / `api_model` | 在线 TTS 配置 | — |
| `local_url` | 本地 Python TTS 服务 | `http://127.0.0.1:8791` |
| `worker_count` | TTS 并发数 | `2` |

### `asr`

| 键 | 说明 | 默认值 |
|----|------|--------|
| `enabled` | 是否启用 ASR | `true` |
| `local_url` | 本地 Python ASR 服务 | `http://127.0.0.1:8792` |
| `accept_similarity` | 相似度阈值 | `0.78` |

</details>

### 🪶 关闭 Whisper

```bash
INSTALL_WHISPER=0 ./ops/build-native.sh
```

```yaml
asr:
  enabled: false
```

***

<a id="operations"></a>

## 🛠️ 运维

### 常用命令

```bash
sudo supervisorctl status 'audiobook:*'          # 查看进程
sudo supervisorctl restart 'audiobook:*'          # 重启全部
tail -F /data/audiobook/logs/*.log                # 日志
curl -fsS http://127.0.0.1:8787/api/health        # 健康检查
```

### 数据目录

```text
/data/audiobook/
├── db/audiobook.sqlite3
├── jobs/<id>/{source,text,segments,chapters,output}/
├── voices/<id>/
├── cache/segments/
└── logs/
```

### 备份

```bash
sudo supervisorctl stop 'audiobook:*'
rsync -a /data/audiobook/ /data/backups/audiobook/
sudo supervisorctl start 'audiobook:*'
```

### 更新

```bash
git pull --ff-only
./ops/build-native.sh
sudo supervisorctl restart 'audiobook:*'
```

***

<a id="faq"></a>

## ❓ FAQ

<details>
<summary><strong>🖥️ GPU 不可用</strong></summary>

```bash
nvidia-smi
.venv/bin/python -c 'import torch; print(torch.cuda.is_available())'
```

Online 模式不受本地 GPU 影响。

</details>

<details>
<summary><strong>📥 模型下载失败</strong></summary>

检查 DNS 与镜像。TTS 服务重启后自动重载模型。

</details>

<details>
<summary><strong>💽 磁盘不足</strong></summary>

可用空间 < 2 GiB 时 Worker 自动暂停领取新任务。

</details>

<details>
<summary><strong>🔄 TTS 服务重启</strong></summary>

`startsecs=15` 给模型加载留时间；Go 侧会自动重试失败任务。

</details>

<details>
<summary><strong>🌐 在线 TTS 全部失败</strong></summary>

`auto` 模式自动回落 local。检查 `api_url` / `api_key` / 网络。

</details>

<details>
<summary><strong>📖 EPUB 无章节</strong></summary>

确认无 DRM，OPF/spine 结构有效。

</details>

<details>
<summary><strong>🚧 任务卡住</strong></summary>

任务详情页可重试/取消。**不要手动改数据库。**

</details>

***

## 📜 许可证

[MIT License](LICENSE)
