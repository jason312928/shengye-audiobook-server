<p align="center">
  <img src="audiobook.svg" alt="Audiobook logo" width="96" height="96">
</p>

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

[✨ 核心能力](#features) · [🏗️ 架构](#architecture) · [🚀 快速开始](#quick-start) · [⚙️ 配置](#configuration) · [🔌 第三方 API](#third-party-api) · [🛠️ 运维](#operations) · [❓ FAQ](#faq)

## 🧭 架构

**单 Go 进程 + 轻量 Python 推理服务**：Go 负责 API、状态机、任务队列和三个 Worker 协程（TTS / ASR / Assembler），Python 只管模型推理。

```text
┌──────────┐   HTTP    ┌──────────────────────────────────────────────┐
│ Desktop  │ ────────► │ Go Controller                                │
│ / WASM   │           │  ├─ HTTP / 状态机 / 任务队列 / 静态文件          │
└──────────┘           │  ├─ TTS Worker (goroutine)                   │ ◄── SQLite WAL
                       │  │     ├─ online → DashScope / OpenAI / 通用  │
                       │  │     │          （generic HTTP 模板 = 第三方）│
                       │  │     └─ local  → Python TTS 服务            │
                       │  ├─ ASR Worker (goroutine)                   │
                       │  │     ├─ online → 通用 HTTP 模板（第三方）     │
                       │  │     └─ local  → Python ASR 服务            │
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
| 🛰️ | **TTS 双模** | `online`（DashScope / OpenAI / **generic 第三方 API**）、`local`（Qwen3-TTS）、`auto` 回落 |
| 🧠 | **ASR 同等化** | `online`（generic HTTP 模板 = 任意第三方 ASR）、`local`（faster-whisper）、`auto` 回落 |
| 🔌 | **通用 HTTP 模板** | JSON 请求体占位符 + JSONPath 响应抽取，接入任意第三方 API 无需改代码 |
| 🧠 | **分级校验** | `fast` 跳过 ASR；其余质量执行 Small 初检，未通过时自动升级 Medium 复检 |
| 🔁 | **自动重试** | 按 `task.max_retries` 严格限制，耗尽后片段和任务状态同步失败 |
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

### Go 内部分层

```text
main（唯一装配根）
  ├─ api          HTTP 参数、响应与健康检查
  ├─ controller   书籍导入与任务编排的统一应用入口
  ├─ domain       领域数据与 Job / Segment 状态机
  ├─ queue        SQLite 任务领取、依赖、重试预算与租约
  ├─ tts/asr/assembler  只实现各阶段处理
  ├─ taskruntime  三类 Worker 共用的轮询、停止与租约续期
  ├─ gateway      第三方 TTS / ASR 共用的 JSON HTTP 网关
  ├─ media        共用 FFprobe 基础能力
  └─ database     持久化与面向用例的查询投影
```

`main` 只创建一套 `DB / Queue / Controller`，HTTP 与后台 Worker
共享这些实例。任务状态转换只由 `controller + domain` 定义；数据库层
会再次校验片段状态转换，避免 Worker 绕过状态机。

流水线任务通过 `depends_on` 构成
`generate → validate_small → validate_medium（仅初检失败）→ assemble`。
长时间 TTS/ASR/FFmpeg 操作会续租，进程崩溃遗留的过期租约由 Controller
定期回收。`task.max_retries` 表示首次尝试之外允许的重试次数；预算耗尽后
任务、片段和整书状态会一起落为失败，不会停留在“处理中”。

Go Controller 不依赖 CGO：SQLite 使用 `glebarez/sqlite`（底层
`modernc.org/sqlite`，纯 Go），Linux 与 Windows 构建均显式使用
`CGO_ENABLED=0`。TTS/ASR 模型及其原生依赖全部留在独立 Python 推理服务中。

### 本地推理服务的两种托管方式

Go Controller 启动时根据 `inference.manage_locally`（默认 `true`）决定
本地 Python 模型服务的生命周期归属：

| 模式 | 触发条件 | 谁拉起 Python 服务 | 退出 / 崩溃行为 |
|------|----------|--------------------|-----------------|
| **进程内托管（默认）** | `inference.manage_locally: true` 或省略 | Go Controller 启动时自己拉起 `python -m audiobook_inference tts\|asr` | 崩溃时自动指数退避重启；Controller 退出时 SIGTERM 子进程 |
| **外部托管** | `inference.manage_locally: false`（生产环境 `ops/supervisor/audiobook.conf.in` 已设） | supervisord / systemd / k8s 负责 | Controller 只通过 `tts.local_url` / `asr.local_url` 调用，不再拉子进程 |

进程内托管模式下，启动日志会从 Controller 内部输出：

```
正在启动 TTS 模型服务（Qwen3-TTS）           command=python3 args=[-m audiobook_inference tts]  health_url=http://127.0.0.1:8791/health
正在启动 ASR 模型服务（faster-whisper）        ...
本地推理服务已就绪                              kind=tts  url=http://127.0.0.1:8791/health
本地推理服务已就绪                              kind=asr  url=http://127.0.0.1:8792/health
```

`/api/health` 也会在 `inference` 组件下报告每个 Python 服务的
`state / pid / uptime / restarts / last_error`。外部托管模式仍会实际请求
配置地址的 `/health`；“由 supervisor 管理”不等于自动判定服务健康。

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

### Avalonia 客户端

桌面端按 Avalonia 官方 MVVM + Browser 模板组织：`Audiobook` 是共享 App，
`Audiobook.Desktop` 和 `Audiobook.Browser` 是薄平台入口。两端共用全部 View、
ViewModel 和 API 客户端，不依赖通用 Host、DI 容器或额外日志框架。

```powershell
cd desktop
dotnet build Audiobook.slnx -p:SkipBundledBackendBuild=true
dotnet run --project src/Audiobook.Desktop/Audiobook.Desktop.csproj
dotnet run --project src/Audiobook.Browser/Audiobook.Browser.csproj
```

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

配置分成两层：

- `config.yaml` 仅用于启动前定位 SQLite、设置监听地址和静态文件目录；也可完全改用 `AUDIOBOOK_SERVER_*` 环境变量。
- 模型、Provider、API Key、Fallback、任务参数和推理运行参数均保存在现有 SQLite 数据库，通过“模型”和“设置”页面管理。

旧版 `tts` / `asr` / `task` / `inference` YAML 与环境变量会在首次启动时一次性迁移。迁移完成后，Controller 不再回写 `config.yaml`，后续启动以数据库为准。

### 🪶 关闭 Whisper

```bash
INSTALL_WHISPER=0 ./ops/build-native.sh
```

```yaml
asr:
  enabled: false
```

***

<a id="third-party-api"></a>

## 🔌 通用 HTTP 模板 / 第三方 API

TTS 与 ASR 共享同一套**通用 HTTP 模板**机制：填写 `api_url` / `api_key` / `api_model`，再加上一段 JSON 请求模板和一条 JSONPath 响应路径，就能把任意第三方 HTTP 服务接进来，**无需改 Go 代码**。

```text
┌─────────────┐    POST (JSON 模板渲染)     ┌──────────────────────┐
│ Go 控制器   │ ─────────────────────────► │  第三方 TTS / ASR API │
│  generic    │ ◄───────────────────────── │  返回 JSON 响应        │
│ dispatcher  │   JSONPath 抽取音频 / 文本   └──────────────────────┘
└─────────────┘
```

### TTS generic 示例（对接 OpenAI 兼容 TTS）

在“模型 → 添加模型”中选择 `TTS` 与 `通用 HTTP`，填写 API 地址、模型 ID、请求模板和响应 JSONPath。

可用占位符：`${text}` `${speaker}` `${voice_mode}` `${language}` `${seed}` `${temperature}` `${top_p}` `${top_k}` `${repetition_penalty}` `${api_key}` `${api_model}`。

### ASR OpenAI 示例

在“模型 → 添加模型”中选择 `ASR` 与 `OpenAI 兼容`，模型填写 `gpt-4o-transcribe`。

内置 OpenAI provider 使用 multipart 文件上传协议；`api_url` 也可填写兼容服务的 `/v1` 基址。

### ASR DashScope 示例

在“模型 → 添加模型”中选择 `ASR` 与 `DashScope`，模型填写 `qwen3-asr-flash`。

内置 DashScope provider 使用 Qwen3-ASR-Flash 同步接口和 Base64 data URL。其他 JSON HTTP 服务仍可使用 generic：

其他 JSON HTTP 服务选择 `通用 HTTP`，请求模板仍支持下列占位符。

可用占位符：`${audio_b64}` `${audio_size}` `${language}` `${model}` `${api_key}` `${api_model}`。

> 模型连接保存在 SQLite 的 `model_profiles` 表。API Key 留空时仍可通过 `AUDIOBOOK_TTS_API_KEY` / `AUDIOBOOK_ASR_API_KEY` 注入；通用第三方接口由 `internal/gateway` 统一处理。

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
