# 开发说明

## 本地后端

需要 Python 3.12、FFmpeg/ffprobe 和 libsndfile。

```bash
python3.12 -m venv .venv
. .venv/bin/activate
pip install -e . pytest pytest-asyncio httpx ruff mypy pip-audit
pytest -q
ruff check backend
mypy backend/src
pip-audit --skip-editable
uvicorn shengye.api:app --reload --port 8787
```

本地无 GPU 时可通过测试中的 `FakeTTS` 验证任务流程。不要静默把正式 worker 回退到假模型或极慢 CPU 模式。

## 前端

```bash
cd frontend
corepack enable
pnpm install --frozen-lockfile
pnpm run dev
pnpm run build
pnpm run lint
pnpm audit --prod
```

Vite 将 `/api` 代理到 `127.0.0.1:8787`。

## 测试重点

- 编码检测、EPUB spine 与隐藏内容过滤。
- Zip Slip、压缩炸弹、路径边界和伪装内容。
- 中英日规范化以及 URL、小数、缩写、引号边界。
- 状态转换、重启恢复、内容哈希和缓存。
- 参考音频变化导致严格缓存失效、可下载任务清单。
- 汉字/拼音相似度、同音字、Small→Medium 分级路径。
- 三种 seed 的有限重试、异常片段隔离、人工修改/接受。
- FLAC 拼接、双遍响度、M4A/M4B 元数据和真实章节时间。

音频集成测试必须在服务器 FFmpeg 版本上运行，并使用 `ffprobe -show_streams -show_format -show_chapters` 验证。

当前基线为 32 项后端测试（其中 FFmpeg 条件测试可跳过）；前端必须同时通过 TypeScript/Vite 生产构建和生产依赖审计。升级 Web 框架、multipart 解析器或 Qwen 依赖后，还必须在服务器重新执行一次真实 multipart 上传、TTS/ASR 推理和容器内 `pip check`。

## 添加模型适配器

在 `backend/src/shengye/tts/` 实现 `TTSAdapter`：

1. 延迟加载且保持模型常驻。
2. 实现任务级 `prepare_job`，需要固定音色时缓存 Prompt，而不是逐片段重建。
3. 明确模型 ID、Revision、软件版本、设备、精度和加载耗时。
4. 原子写入 FLAC/WAV，返回采样率与推理耗时。
5. 不在适配器里修改任务状态。
6. 把所有影响输出的参数加入片段哈希。
7. 添加假适配器单测与目标硬件真实推理测试。

## 代码结构原则

API 路由只做验证和协议映射；解析、分段、推理、质量、音频和数据库互不混写。所有公共 Python 接口使用类型标注；前端启用 TypeScript strict，避免 `any`。较大的依赖或重构必须有可复现的前后测试证据。
