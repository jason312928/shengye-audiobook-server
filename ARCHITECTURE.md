# 架构

Audiobook 由 **Controller**（Go）与 **Drivers**（Python）两类进程组成。Controller 是唯一的状态持有者和 HTTP 入口；Driver 是无状态的计算进程，通过 HTTP 任务队列协议领取任务、上报进度和结果。所有持久状态保存在共享的 SQLite 数据库中。

## 进程拓扑

```text
┌──────────┐   HTTP    ┌──────────────────────────────────────┐
│ 浏览器   │ ────────► │ Controller (Go + Gin)               │
└──────────┘           │  ├─ public/  HTTP API & 静态站点     │
                       │  ├─ internal/ 任务领取 + 段写入     │
                       │  ├─ controller/ 任务生成 & 业务动作  │
                       │  ├─ fsm/      状态机校验            │
                       │  ├─ queue/    任务领取 SQL           │
                       │  ├─ database/ SQLite 仓库 + 模式    │
                       │  └─ service/  manifest & 缓存指纹   │
                       └────────┬─────────────────────────────┘
                                │  HTTP 任务协议 (v1)
        ┌───────────────────────┼───────────────────────┐
        ▼                       ▼                       ▼
  ┌───────────┐           ┌───────────┐           ┌───────────┐
  │ TTS 驱动  │           │ ASR Small │           │ Assembler │
  │ generate  │           │  validate │           │ assemble  │
  │           │           │  _small   │           │           │
  └───────────┘           └───────────┘           └───────────┘
                                ▲
                                │
                          ┌───────────┐
                          │ ASR Medium│
                          │  validate │
                          │  _medium  │
                          └───────────┘
```

每个 Driver 是独立进程：

| Driver | 命令 | 任务类型 | 资源 |
| --- | --- | --- | --- |
| TTS | `python -m audiobook.drivers tts` | `generate` | GPU + Qwen3-TTS |
| ASR Small | `python -m audiobook.drivers asr_small` | `validate_small` | CPU + Whisper Small (INT8) |
| ASR Medium | `python -m audiobook.drivers asr_medium` | `validate_medium` | CPU + Whisper Medium |
| Assembler | `python -m audiobook.drivers assembler` | `assemble` | CPU + FFmpeg |

任意 Driver 数量均可独立启停；TTS 数量受 GPU 显存约束，ASR 数量受 CPU 线程约束，Assembler 默认 1 个。

## 数据流

```text
浏览器 ──► Controller.public ──► 安全暂存 ──► 解析 + 规范化 + 分段
                                       │
                                       ▼
                              Controller.database
                              (job + chapter + segment)
                                       │
                                       ▼
                  ┌───── Controller.queue ─────┐
                  │  SELECT ... ready AND kind  │
                  └─────────────────────────────┘
                                       │
                  ┌──────────┬─────────┼─────────┬──────────┐
                  ▼          ▼         ▼         ▼
             TTS Driver  ASR Small  ASR Med   Assembler
                  │          │         │         │
                  └──── HTTP 任务协议 ◄────────┘
                          (claim/patch/complete/fail)
                                       │
                                       ▼
                       Controller.database
                          (segments + outputs)
                                       │
                                       ▼
                            浏览器下载 M4A / M4B
```

## 状态机

任务和片段的状态转换由 `internal/fsm` 显式定义并由 Controller 强制校验。Driver 只能通过规定的 HTTP 端点请求状态变更，状态机拒绝非法转换并返回 `409 Conflict`。

### 任务（Job）

```text
queued ──► running ──► assembling ──► completed
   │          │              │
   │          ├──► pausing ──┴──► paused ──► queued (resume)
   │          ├──► cancelling ──► cancelled
   │          └──► failed ──► queued (retry)
   └──► cancelled
```

- `pause` / `resume` / `cancel` / `retry` 通过 `POST /api/jobs/{id}/<action>` 触发，由 Controller 在事务内推进状态。
- `running` 状态由 `request_action` 在数据库里做状态机校验，避免驱动进程直接写状态。
- 任何失败的转换返回 `409 Conflict` 并附当前状态。

### 片段（Segment）

```text
pending ──► processing ──► completed
   ▲            │              │
   │            ├──► failed ──► pending (retry, attempts<max)
   │            ├──► needs_review (max retries exceeded)
   │            └──► accepted (人工接受)
   │
   └──────────── (任何状态可由人工重新生成回到 pending)
```

- Driver 通过 `PATCH /api/internal/segments/{id}` 报告 `status`、`audio_path`、`duration_seconds`、`generation_seconds`、`validation`、`asr_text`、`similarity`、`error`。
- Controller 用 `internal/fsm` 校验状态转换，拒绝把 `completed` 片段错误地拉回 `pending`（除非通过 `retry` 任务动作）。
- `accepted` 片段是人工裁决结果；TTS 驱动不会自动覆盖；只能通过撤销接受或重新生成回到 `pending`。

### 任务队列任务（Task）

```text
ready ──► claimed ──► done
   ▲         │
   │         ├──► ready (retry)
   │         └──► failed (no retry / give up)
```

任务队列是 Controller 暴露给 Driver 的独立概念，和 Job/Segment 状态相互独立。`claim` 成功后 Driver 必须以 `complete` 或 `fail` 收尾；同一任务被认领但长期没有结果时，Controller 通过超时机制把任务重置为 `ready`。

## 任务队列协议（v1）

Controller 暴露的内部端点（仅供 Driver 访问）：

| 方法 | 路径 | 作用 |
| --- | --- | --- |
| `POST` | `/api/internal/tasks/claim` | 领取一个 `ready` 任务；返回任务详情或 `204 No Content` |
| `POST` | `/api/internal/tasks/{id}/complete` | 标记任务完成 |
| `POST` | `/api/internal/tasks/{id}/fail` | 标记任务失败，可重试或放弃 |
| `POST` | `/api/internal/heartbeat` | 定期上报驱动存活 |
| `GET`  | `/api/internal/jobs/{id}` | 读取任务详情 |
| `GET`  | `/api/internal/jobs/{id}/segments` | 列出任务所有片段 |
| `PATCH`| `/api/internal/segments/{id}` | 写回片段状态和指标 |
| `POST` | `/api/internal/jobs/{id}/outputs` | 追加最终输出条目 |
| `POST` | `/api/internal/jobs/{id}/chapters` | 提交章节时长等元数据 |
| `PATCH`| `/api/internal/jobs/{id}` | 推进任务状态（assembling/completed） |
| `GET`  | `/api/internal/voices/{id}` | 读取参考声音元数据 |

所有 Driver 调用必须能容忍 Controller 临时不可用：`claim` 失败做指数退避，`patch`/`complete` 失败做有限重试；超过重试次数后把任务交还给 Controller（`fail(retry=True)`），由后续 Driver 重试。

## 模块边界

### Controller（Go）

- `backend/cmd/audiobook-api/`：HTTP 进程入口。
- `backend/internal/httpapi/public.go`：浏览器侧 API（jobs/chapters/segments/voices/settings/uploads/downloads）。
- `backend/internal/httpapi/internal.go`：Driver 侧 API（task queue + heartbeat + segment writes）。
- `backend/internal/httpapi/settings.go`：运行时配置读写，验证后写回 `.env`。
- `backend/internal/httpapi/health.go`：健康接口。
- `backend/internal/httpapi/static.go`：前端静态站点托管。
- `backend/internal/controller/jobs.go`：任务创建、动作（pause/resume/cancel/retry）、删除、组装。
- `backend/internal/fsm/fsm.go`：任务和片段状态机定义及校验。
- `backend/internal/queue/queue.go`：任务领取的 SQL 与状态推进。
- `backend/internal/database/`：SQLite schema、WAL 事务、仓库方法（job/segment/task/output/event）。
- `backend/internal/books/`：基于 `github.com/simp-lee/epub` 的 EPUB2/3 与 TXT 读取。
- `backend/internal/textproc/`：确定性规范化、模型文本准备和语义分段。
- `backend/internal/security/`：文件名、路径、ZIP bomb 和内容结构检查。
- `backend/internal/service/`：manifest 写入与严格缓存指纹。
- `backend/internal/domain/`：领域类型。

### Drivers（Python）

- `worker/src/audiobook/drivers/__init__.py`：Driver 注册表和工厂 `build_driver(kind, settings)`。
- `worker/src/audiobook/drivers/__main__.py`：CLI 入口 `python -m audiobook.drivers <kind>`。
- `worker/src/audiobook/drivers/base.py`：通用 `BaseDriver`（claim → process → finalize 循环、心跳、信号、磁盘守卫、生命周期钩子）。
- `worker/src/audiobook/drivers/http_client.py`：Controller 通信客户端，含 404/409 错误映射与重试。
- `worker/src/audiobook/drivers/tts.py`：TTS Driver，处理 `generate` 任务，写出 FLAC、触发 ASR。
- `worker/src/audiobook/drivers/asr.py`：ASR Small/Medium Driver，处理 `validate_small`/`validate_medium` 任务。
- `worker/src/audiobook/drivers/assembler.py`：Assembler Driver，处理 `assemble` 任务，输出 M4A/M4B。
- `worker/src/audiobook/tts/`：官方 Qwen3-TTS 适配器与 HTTP/OpenAI/DashScope 远程后端；上层不依赖 Qwen 私有内部结构。
- `worker/src/audiobook/quality.py`：音频有效性、ASR 和归一化相似度。
- `worker/src/audiobook/audio.py`：只用参数数组调用 FFmpeg；无 `shell=True`。

依赖方向固定为：浏览器 → Controller（HTTP） → SQLite/任务目录 ← Drivers（HTTP）。Driver 不引入 HTTP 框架；Controller 不导入或启动 Driver。生产环境将 Controller 与各 Driver 作为独立进程部署。

## 缓存

片段 SHA‑256 包含规范化模型文本、参考音频文件 SHA‑256、精确参考文本、声音/Clone Prompt 版本、模型目录 Revision、`qwen-tts` 版本、完整生成参数、规范化版本和缓存 schema。只有状态为 `completed/accepted` 且文件存在的片段可命中；缓存同时恢复 ASR 文本与相似度。网页可下载每个任务的 `manifest.json` 追溯这些输入。

缓存由 Controller 的 `service/jobs.go` 计算并写入 `segments.input_hash`；TTS Driver 读取 `input_hash` 后通过 Controller 校验是否命中（命中时 Controller 直接把 `audio_path` 拷贝并跳回 TTS Driver 的状态写入流程）。

## 模型常驻

每个 TTS Driver 只持有一个活动 TTS 模型实例。预设使用 CustomVoice；用户参考音频使用 Base；声音设计先由 VoiceDesign 生成一次任务级参考音频，再切换 Base 并创建一次 Clone Prompt，后续所有片段复用该 Prompt。类型切换时释放旧实例和 CUDA 缓存。默认只运行一个 TTS Driver（受显存约束），避免争抢。

高质量模式使用一条有限流水线：TTS Driver 完成片段后立即让 ASR Small 领取 `validate_small`，对未通过的片段 Controller 再投放 `validate_medium` 任务，由 ASR Medium Driver 领取复检。Small 使用 INT8、6 个物理核和 beam 1；仅 Small 不通过时才加载 Medium，以 beam 3 复检。多个 ASR Driver 可并行处理；Assembler Driver 始终是单实例（避免文件覆盖）。

## 质量判定与故障隔离

ASR 同时计算简繁归一后的字符相似度、带声调拼音 token 相似度和拼音串近似度，取较高值作为有效分数。阿拉伯数字、中文数字和英文数字词会生成等价比较形式；长度门限阻止"正确前缀 + 英文乱码"误通过。短文本若读音一致，即使 Whisper 输出同音异字也直接通过。真正疑似漏读/重复时以基础 seed、seed+1、seed+2 最多生成三次；三次仍失败进入 `needs_review`，worker 继续生成其他片段，最后统一提示人工复核。

EPUB 的 spine 决定文档顺序，TOC 的 `href#fragment` 决定真实章节边界。同一个 HTML 文件可以拆成多个有声书章节；仅含目录链接的生成式导航页不会成为音轨章节。文本分段会合并相邻短段并保留双换行，减少模型在短标题/表单项之间反复重置造成的音色漂移。

原文、规范化文本和模型文本相互独立。模型文本仅清除连续下划线等视觉填写线，句内标点保持不变。没有文字或数字的片段生成短静音，由 `pause_after_ms` 表达停顿，完全不调用 TTS/ASR。

## 恢复与局部重建

每个片段和章节具有稳定顺序与独立路径。片段修改后只清空该片段结果；重新合并相关章节和最终文件，不重新推理其他片段。人工接受记录可直接撤销；撤销或重新生成会隐藏旧输出记录，避免下载到过期成品。合并过程可重复执行，最终输出用临时/覆盖式生成避免暴露部分文件。

Driver 崩溃或被强制终止时：
- TTS Driver：Controller 在心跳超时后把任务重置为 `ready`，新 TTS Driver 重新领取；已写出的 FLAC 保留。
- ASR Driver：同上；已生成的 ASR 文本保留。
- Assembler Driver：把任务 `fail(retry=True)`，新 Assembler 重新执行合并。

Controller 启动时把遗留 `processing` 片段恢复为 `pending`，把 `running/assembling` 任务恢复为 `queued`。

## 安全边界

上传同时检查扩展名、大小和真实结构。EPUB 检查条目路径、数量、单文件/总展开大小和压缩比。下载路径必须位于对应任务目录。外部进程全部使用参数数组且禁用 shell。服务只通过防火墙暴露给局域网，不提供账户系统，因此不应直接暴露到互联网。

Controller 与各 Driver 进程由 Supervisor 直接管理，组成 `audiobook` 进程组，不依赖 Docker / 容器。Driver 直接使用宿主机 NVIDIA 驱动和 CUDA，无容器设备注入层；部署验收同时检查 `nvidia-smi`、虚拟环境中的 `torch.cuda.is_available()` 和真实 CUDA 张量运算。Supervisor 负责拉起、崩溃重启、优雅停止（SIGTERM → SIGKILL）和日志轮转。Turing GPU 默认 FP16 + SDPA，不启用 FlashAttention 2。
