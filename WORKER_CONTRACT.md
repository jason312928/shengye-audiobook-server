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

新架构只有两类调用边界：

### 2.1 进程内协程（Go 内部）

TTS / ASR / Assembler 全部在 `audiobook-api` 进程内通过 goroutine 自行从 SQLite 任务队列领任务，**没有跨进程任务协议**。

### 2.2 无状态 HTTP（推理服务 + 第三方 API）

| 调用方                       | 目标服务                  | 端口  | 协议                                | 目的                       |
| ------------------------- | --------------------- | --- | --------------------------------- | ------------------------ |
| Go `tts.LocalDispatcher`  | `audiobook-tts-server` | 8791 | `POST /synthesize`                | Qwen3-TTS 单段合成             |
| Go `tts.LocalDispatcher`  | `audiobook-tts-server` | 8791 | `POST /prepare_voice`             | 构造 clone / design prompt  |
| Go `asr.LocalDispatcher`  | `audiobook-asr-server` | 8792 | `POST /transcribe`                | faster-whisper 回读           |
| Go `tts.OnlineDispatcher` | 内置 DashScope client       | —   | `POST /api/v1/services/aigc/multimodal-generation/generation` | 在线 TTS（阿里百炼）|
| Go `tts.OnlineDispatcher` | 内置 OpenAI client          | —   | `POST /v1/audio/speech`           | OpenAI 兼容在线 TTS        |
| Go `asr.OnlineDispatcher` | 内置 DashScope client       | —   | `POST /api/v1/services/aigc/multimodal-generation/generation` | Qwen3-ASR-Flash 在线转写 |
| Go `asr.OnlineDispatcher` | 内置 OpenAI client          | —   | `POST /v1/audio/transcriptions` | OpenAI 兼容在线转写 |
| Go `gateway.TemplateClient` + TTS adapter | **任意第三方 TTS HTTP 服务** | — | `POST <api_url>` | JSON 模板 + JSONPath 抽取音频 |
| Go `gateway.TemplateClient` + ASR adapter | **任意第三方 ASR HTTP 服务** | — | `POST <api_url>` | JSON 模板 + JSONPath 抽取文本 |

> TTS 与 ASR 共享同一个第三方推理网关（`backend/internal/gateway`）。`api_request_template` 是 JSON 字符串，支持 `${...}` 占位符；`api_response_path` 是 JSONPath，定位响应中含音频 base64 / 音频 URL / 转写文本的字段。`api_key` 留空时回退到 `AUDIOBOOK_TTS_API_KEY` / `AUDIOBOOK_ASR_API_KEY` 环境变量。

服务代码在 `inference/src/audiobook_inference/`：

- `tts_server.py`：FastAPI，端口 8791，提供 `/health` `/voices` `/load` `/prepare_voice` `/synthesize`。
- `asr_server.py`：FastAPI，端口 8792，提供 `/health` `/transcribe`。

本地推理请求的具体模型由 Go Controller 指派，而不是由 Python 自行决定：TTS
请求携带 `model`（design 准备阶段还携带 `clone_model`），ASR 请求携带具体
`model` 与解码策略 `model_kind=small|medium`。Python 环境变量中的模型配置仅作为
旧客户端未传模型字段时的兼容默认值。

## 3. TTS / ASR 同等化（Dispatcher 模式）

TTS 与 ASR 共享同一个 **Dispatcher 模式**，三者均通过 `Config.Backend` ∈ {`local`, `online`, `auto`} 切换：

| 后端    | TTS                                                   | ASR                                       |
| ----- | ----------------------------------------------------- | ----------------------------------------- |
| local | `tts.LocalDispatcher` → `audiobook-tts-server` (8791) | `asr.LocalDispatcher` → `audiobook-asr-server` (8792) |
| online | `tts.OnlineDispatcher` → 内置 DashScope / OpenAI / generic | `asr.OnlineDispatcher` → 内置 DashScope / OpenAI / generic |
| auto  | 优先 online，失败回落 local（保留 `Result` 字段以便审计）  | 优先 online，失败回落 local                |

ASR 的 `asr.LocalDispatcher` / `asr.OnlineDispatcher` 与 TTS 的同名组件保持对称；
`auto` 是 Worker 层的组合策略，不再额外制造一个只做转发的 `AutoDispatcher` 类型：

- 同名 `Kind() string` 返回实际执行的 `"local"` / `"online"`，便于审计 auto 回落后最终使用的后端；
- 同名 `Transcribe / Render` 方法签名均返回 `(Result, error)`，Worker 协程不感知具体后端；
- 同名配置项命名规范：`*.local_*`、`*.api_*`、`*.api_request_template` / `*.api_response_path` / `*.api_extra_headers`。

### generic 模板 / 第三方 API 入口

两侧均通过 `online_backend` = `generic` 进入通用 HTTP 模板分支：

- **TTS generic** 占位符：`${text} ${speaker} ${voice_mode} ${language} ${seed} ${temperature} ${top_p} ${top_k} ${repetition_penalty} ${api_key} ${api_model}`；响应字段既支持 base64 字符串，也支持下载 URL。
- **ASR generic** 占位符：`${audio_b64} ${audio_size} ${language} ${model} ${api_key} ${api_model}`；响应字段为转写文本字符串。

请求渲染、鉴权头、HTTP 调用、错误处理与 JSONPath 提取统一封装在 `backend/internal/gateway.TemplateClient`。

## 4. 推理服务约束

为了让 Go 控制器可以无歧义地调用推理服务，Python 侧必须遵守：

- **单进程单模型**：`tts_server` 同一时刻只在显存里保留一个 Qwen3-TTS 子模型（preset / clone / design），切换时显式 `evict` 并 `torch.cuda.empty_cache()`。
- **串行推理**：`synthesize` 端点放在模块级 `threading.Lock` 之后，避免长任务被抢占。
- **voice_token 缓存**：`prepare_voice` 端点按 `(voice_mode, job_id, voice_id, model)` 缓存 `voice_clone_prompt`；Go 端通过 `LocalDispatcher.tokenCache` 复用 token，禁止跨模型复用 prompt；任务结束 / 删声时由 Go 端调用 `/release_voice`（如已实现）或下次 `prepare` 自然失效。
- **超时**：所有 Go 端请求都使用 `tts.local_timeout_seconds` / `asr.local_timeout_seconds` 控制；Python 端不主动设置硬超时，但要把异常冒泡到 HTTP 层。
- **错误响应**：4xx 携带可读 `detail`；5xx 携带异常类型与堆栈前 2KB，便于 Go 端写入 `events` 表。

## 5. 部署边界

- `ops/supervisor/audiobook.conf.in` 只声明三个 program：`audiobook-api` / `audiobook-tts-server` / `audiobook-asr-server`。
- `ops/install-supervisor.sh` 接管原本 `run-process.sh` 的 env 加载；不再有 `driver <kind>` 入口。
- 推理服务崩溃由 supervisor 自动重启；Go 控制器在 `/synthesize` / `/transcribe` 返回 5xx 时把任务标记为可重试。
- `task.max_retries` 是首次执行之外的重试预算；每次 claim 都写入租约，长任务由 Worker 定期续租，Controller 定期回收崩溃遗留的过期 claim。
- 流水线由 SQLite `depends_on` 显式连接：生成完成后才释放 ASR，最后一个校验完成后才释放 Assembler。
- 暂停或取消后不再领取新任务；在途任务结束后由 `controller.Controller.SettleControl` 把 `pausing/cancelling` 收敛到稳定状态。

## 6. 进一步阅读

- 顶层架构、配置项、运维命令详见 [README.md](README.md)。
- Go Worker 的具体协程实现见 `backend/internal/tts/worker.go` / `asr/worker.go` / `assembler/worker.go`。
- 推理服务实现见 `inference/src/audiobook_inference/tts_server.py` / `asr_server.py`。
- 通用第三方 HTTP 接入见 `backend/internal/gateway/client.go`。
