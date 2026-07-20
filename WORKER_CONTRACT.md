# 模型推理服务契约

> ⚠️ **历史文档**：本项目不再有"Controller ↔ Driver"任务协议。
> TTS / ASR / Assembler 全部作为 Go 控制器内的协程运行；
> Python 仅保留两个独立的模型推理 HTTP 服务（`audiobook-tts-server`、`audiobook-asr-server`）。

## 1. 旧协议已废弃

`/api/internal/*` 端点、`claim/complete/fail/heartbeat` 任务协议、Python Driver 进程及其 Supervisor 配置**全部已删除**：

- 旧的 4 个 `audiobook-driver-*` program（tts / asr_small / asr_medium / assembler）已合并为 Go 控制器内的协程，由 `tts.Worker` / `asr.Worker` / `assembler.Worker` 自行从任务队列领取任务。
- `api.New` 不再注册 `registerInternal`，`/api/internal/tasks/*`、`/api/internal/heartbeat` 等端点已不存在。
- 不再需要 `WORKER_URL` / `AUDIOBOOK_CONTROLLER_URL` 这类"Driver 回连 Controller"的环境变量。

如需查阅历史实现，可参考本仓库早期 tag。

## 2. 当前边界

新架构只有两个跨进程边界，都是无状态的 HTTP 推理请求：

| 调用方                  | 目标服务                  | 端口  | 协议                                | 目的                       |
| -------------------- | --------------------- | --- | --------------------------------- | ------------------------ |
| Go `tts.LocalDispatcher` | `audiobook-tts-server`     | 8791 | `POST /synthesize`                | Qwen3-TTS 单段合成             |
| Go `tts.LocalDispatcher` | `audiobook-tts-server`     | 8791 | `POST /prepare_voice`             | 构造 clone / design prompt  |
| Go `asr.HTTPClient`      | `audiobook-asr-server`     | 8792 | `POST /transcribe`                | faster-whisper 回读           |
| Go `tts.OnlineDispatcher` | DashScope / OpenAI HTTP   | —   | `POST /api/v1/services/aigc/multimodal-generation/speech-synth` / `POST /v1/audio/speech` | 在线 TTS            |

服务代码在 `inference/src/audiobook_inference/`：

- `tts_server.py`：FastAPI，端口 8791，提供 `/health` `/voices` `/load` `/prepare_voice` `/synthesize`。
- `asr_server.py`：FastAPI，端口 8792，提供 `/health` `/transcribe`。

## 3. 推理服务约束

为了让 Go 控制器可以无歧义地调用推理服务，Python 侧必须遵守：

- **单进程单模型**：`tts_server` 同一时刻只在显存里保留一个 Qwen3-TTS 子模型（preset / clone / design），切换时显式 `evict` 并 `torch.cuda.empty_cache()`。
- **串行推理**：`synthesize` 端点放在模块级 `threading.Lock` 之后，避免长任务被抢占。
- **voice_token 缓存**：`prepare_voice` 端点按 `(voice_mode, job_id, voice_id)` 缓存 `voice_clone_prompt`；Go 端通过 `LocalDispatcher.tokenCache` 复用 token；任务结束 / 删声时由 Go 端调用 `/release_voice`（如已实现）或下次 `prepare` 自然失效。
- **超时**：所有 Go 端请求都使用 `tts.local_timeout_seconds` / `asr.local_timeout_seconds` 控制；Python 端不主动设置硬超时，但要把异常冒泡到 HTTP 层。
- **错误响应**：4xx 携带可读 `detail`；5xx 携带异常类型与堆栈前 2KB，便于 Go 端写入 `events` 表。

## 4. 部署边界

- `ops/supervisor/audiobook.conf.in` 只声明三个 program：`audiobook-api` / `audiobook-tts-server` / `audiobook-asr-server`。
- `ops/install-supervisor.sh` 接管原本 `run-process.sh` 的 env 加载；不再有 `driver <kind>` 入口。
- 推理服务崩溃由 supervisor 自动重启；Go 控制器在 `/synthesize` / `/transcribe` 返回 5xx 时把任务标记为可重试。

## 5. 进一步阅读

- 顶层架构、配置项、运维命令详见 [README.md](README.md)。
- Go Worker 的具体协程实现见 `backend/internal/tts/worker.go` / `asr/worker.go` / `assembler/worker.go`。
- 推理服务实现见 `inference/src/audiobook_inference/tts_server.py` / `asr_server.py`。
