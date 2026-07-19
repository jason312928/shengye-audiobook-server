# Worker 边界契约

本文定义 Go Controller 与 Python Driver 之间唯一允许的集成面。Controller 是状态机、任务队列和 HTTP 入口；Driver 是无状态的计算进程，通过本文规定的 HTTP 协议领取任务、上报进度和结果。

## 进程与依赖

- Controller 入口：`audiobook-api`，实现位于 `backend/cmd/audiobook-api`。
- Driver 入口：`audiobook.drivers.__main__`，4 个独立进程（tts / asr_small / asr_medium / assembler），通过 `python -m audiobook.drivers <kind>` 启动。
- Controller 负责 HTTP、上传、响应模型、状态机、任务队列、前端静态文件和设置持久化。
- Driver 负责 TTS、ASR、章节合并、最终编码；不引入 HTTP 框架。
- 进程之间不互相导入、不通过进程内调用模拟协议；只共享数据库、任务目录和 HTTP 任务协议。
- 替换 Controller 或 Driver 实现时，只要遵守本文的 HTTP 协议，进程可以独立替换或扩缩。

## 任务队列协议（v1）

数据库是控制面，任务目录是数据面。schema 由 Go Controller 初始化，Python Driver 不直接写库，只通过 Controller 的 `/api/internal/*` 端点改变状态。

### 端点

| 方法 | 路径 | 作用 |
| --- | --- | --- |
| `POST` | `/api/internal/tasks/claim` | 领取一个 `ready` 任务；返回任务详情或 `204 No Content` |
| `POST` | `/api/internal/tasks/{id}/complete` | 标记任务完成 |
| `POST` | `/api/internal/tasks/{id}/fail` | 标记任务失败，可重试或放弃 |
| `POST` | `/api/internal/heartbeat` | 定期上报 Driver 存活 |
| `GET`  | `/api/internal/jobs/{id}` | 读取任务详情 |
| `GET`  | `/api/internal/jobs/{id}/segments` | 列出任务所有片段 |
| `PATCH`| `/api/internal/segments/{id}` | 写回片段状态和指标 |
| `POST` | `/api/internal/jobs/{id}/outputs` | 追加最终输出条目 |
| `POST` | `/api/internal/jobs/{id}/chapters` | 提交章节时长等元数据 |
| `PATCH`| `/api/internal/jobs/{id}` | 推进任务状态（assembling/completed） |
| `GET`  | `/api/internal/voices/{id}` | 读取参考声音元数据 |

所有 Driver 调用必须能容忍 Controller 临时不可用：`claim` 失败做指数退避，`patch`/`complete` 失败做有限重试；超过重试次数后把任务交还给 Controller（`fail(retry=True)`），由后续 Driver 重试。

### 状态机（任务和片段）

详见 [ARCHITECTURE.md](ARCHITECTURE.md)。Driver 只能通过规定的端点请求状态变更；Controller 用 `internal/fsm` 拒绝非法转换并返回 `409 Conflict`。

### 数据面与控制面

1. Controller 在创建任务时，先完整写入源文件、`manifest.json` 和可选封面，再在一个数据库事务中写入 job、chapter、segment。任务初始状态为 `queued`。
2. 每个 segment 必须有稳定的 `position`、`global_position`、`source_text`、`model_text`、`pause_after_ms` 和 `input_hash`。任何会改变音频的输入都必须改变 `input_hash`。
3. Controller 只读取数据库中的真实进度。不得从 HTTP 请求存活时间推断任务状态。
4. 音频、manifest、封面和输出下载路径必须先约束在该任务的 `work_dir` 内。
5. 删除任务前必须由 Controller 拒绝活动状态；数据库记录删除成功后再删除对应任务目录。
6. `heartbeat.json` 只是健康观测，不是队列或一致性协议的一部分。
7. Driver 不直接修改数据库，只通过 Controller 写回结果。

### 不变量

- Driver 只能认领 `kind` 等于自身类型的 `ready` 任务；Controller 拒绝 `kind` 不匹配的 `claim`。
- 一旦 `claim` 成功，Driver 必须以 `complete` 或 `fail` 收尾；长时间无结果会被 Controller 重置为 `ready`。
- Driver 写回的 segment 状态必须与 `internal/fsm` 一致；非法状态转换返回 `409 Conflict`。
- Driver 在写回 segment 时不能同时写 job 状态（job 状态由 Controller 的业务层推进）；Assembler 写回 `assembling` 完成后必须再写 `completed`。

### 进程与共享资源

- 多 TTS Driver 受 GPU 显存约束；同机建议保持 1 个，多机部署时每个节点 1 个。
- 多 ASR Driver 可并行；CPU 线程数 (`AUDIOBOOK_ASR_CPU_THREADS`) 由 Driver 自己限制。
- Assembler Driver 始终单实例（默认 1 个），避免章节输出文件竞争。

数据库结构发生不兼容变化时，必须提升本协议版本并提供迁移；替代实现不应依赖未在本契约中说明的私有调用。

Go Controller 已完整覆盖上传安全、EPUB/TXT 解析、规范化、分段、缓存指纹、状态机和原子落库；Python 只保留 TTS 适配、ASR 校验、音频合并和 Driver 状态边界动作。
