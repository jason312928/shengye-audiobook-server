# 开发说明

## 本地后端

需要 Go 1.24、Python 3.12、SQLite、FFmpeg/ffprobe 和 libsndfile。Go Controller 与 Python Driver 共享同一套 SQLite schema；测试为每个用例创建临时数据库和数据目录。

```bash
cd backend
go test ./...
go build -o audiobook-api ./cmd/audiobook-api
cd ..
python3.12 -m venv .venv
. .venv/bin/activate
pip install -e '.[tts,quality]' pytest ruff mypy pip-audit
PYTHONPATH=worker/src pytest -q
ruff check worker
mypy worker/src/audiobook
pip-audit --skip-editable
```

启动 Controller 和单个 Driver 进程：

```bash
# Controller
./backend/audiobook-api

# 任意 Driver 进程（按需启动 1~N 个）
PYTHONPATH=worker/src python -m audiobook.drivers tts
PYTHONPATH=worker/src python -m audiobook.drivers asr_small
PYTHONPATH=worker/src python -m audiobook.drivers asr_medium
PYTHONPATH=worker/src python -m audiobook.drivers assembler

# 或一次只处理一个任务再退出（用于烟囱测试或调试）
PYTHONPATH=worker/src python -m audiobook.drivers tts --once
```

Driver 通过 `AUDIOBOOK_CONTROLLER_URL`（或 `AUDIOBOOK_CONTROLLER_HOST` / `AUDIOBOOK_CONTROLLER_PORT`）定位 Controller，默认 `http://127.0.0.1:8787`。

本地无 GPU 时可通过测试中的 `FakeTTS` 验证任务流程。不要静默把正式 Driver 回退到假模型或极慢 CPU 模式。

## 前端

```bash
cd frontend
corepack enable
pnpm install --frozen-lockfile
pnpm run dev
pnpm run build
pnpm run typecheck
pnpm run lint
pnpm audit --prod
```

Vite 将 `/api` 代理到 `127.0.0.1:8787`。

## supervisor 部署

生产环境由 `supervisord.conf` 集中管理 Controller 和 4 个 Driver 进程。配置文件头部写明了完整目录结构、安装步骤和日常命令，复制到 `/etc/supervisor/conf.d/audiobook.conf` 后执行 `supervisorctl reread && supervisorctl update` 即可生效。

新增 program 时直接在同一个 `supervisord.conf` 里追加 `[program:audiobook-<kind>]` 段并 reload；`autostart=false` 可标记按需启停（如 `audiobook-asr-medium`）。所有 program 共享 `/etc/audiobook/audiobook.env` 风格的 environment 注入，敏感字段（API key 等）放在该文件中，权限 0640 owner=root:app。

## 测试重点

- 编码检测、EPUB spine 与隐藏内容过滤。
- Zip Slip、压缩炸弹、路径边界和伪装内容。
- 中英日规范化以及 URL、小数、缩写、引号边界。
- 状态转换（任务/片段/任务队列）、重启恢复、内容哈希和缓存。
- 参考音频变化导致严格缓存失效、可下载任务清单。
- 汉字/拼音相似度、同音字、Small→Medium 分级路径。
- 三种 seed 的有限重试、异常片段隔离、人工修改/接受。
- FLAC 拼接、双遍响度、M4A/M4B 元数据和真实章节时间。
- 任务队列协议：`claim` 成功/失败、状态机拒绝非法转换、心跳超时、4 类 Driver 端到端流程（用 `FakeClient`）。

音频集成测试必须在服务器 FFmpeg 版本上运行，并使用 `ffprobe -show_streams -show_format -show_chapters` 验证。

前端必须同时通过 TypeScript/Vite 生产构建和生产依赖审计。升级 Gin、EPUB 解析库或 Qwen
依赖后，还必须在服务器重新执行一次真实 multipart 上传、TTS/ASR 推理和虚拟环境依赖检查。

## 添加 TTS 适配器

在 `worker/src/audiobook/tts/` 实现 `TTSAdapter`：

1. 延迟加载且保持模型常驻。
2. 实现任务级 `prepare_job`，需要固定音色时缓存 Prompt，而不是逐片段重建。
3. 明确模型 ID、Revision、软件版本、设备、精度和加载耗时。
4. 原子写入 FLAC/WAV，返回采样率与推理耗时。
5. 不在适配器里修改任务状态（Driver 层负责上报 Controller）。
6. 把所有影响输出的参数加入片段哈希。
7. 添加假适配器单测与目标硬件真实推理测试。

## 添加 Driver 类型

在 `worker/src/audiobook/drivers/` 实现新的 `BaseDriver` 子类：

1. 注册到 `audiobook/drivers/__init__.py` 的 `DRIVERS` 字典中。
2. 在 `__main__.py` 的 `choices` 列表中加入新 `kind`。
3. 通过 `ControllerClient` 访问任务和段数据；不要直接读写 SQLite。
4. `process_task` 返回 `TaskResult.ok(...)` 或 `TaskResult.failed(...)`；不要自己调用 `complete_task` / `fail_task`。
5. 添加 `FakeClient` 单测覆盖成功、跳过和失败三种路径。
6. 任何会改变音频的输入都必须出现在 `input_hash`（由 Controller 侧计算）。

## 代码结构原则

Controller 路由只做验证、状态机校验和 HTTP 协议映射；Driver 通过 Controller 的任务队列和任务目录工作，不包含任何 HTTP 框架。Controller 与 4 个 Driver 分别由 `audiobook-api` 和 `python -m audiobook.drivers <kind>` 启动，具体边界见 [WORKER_CONTRACT.md](WORKER_CONTRACT.md)。解析、分段、推理、质量、音频和数据库互不混写。Go 和公共 Python 接口使用类型标注；前端启用 TypeScript strict，避免 `any`。较大的依赖或重构必须有可复现的前后测试证据。
