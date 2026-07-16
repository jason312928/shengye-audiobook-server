# 声页

声页是面向个人 Linux 服务器的本地有声书生成系统。通过局域网页面上传 TXT 或 EPUB，选择 Qwen3‑TTS 官方声音或本地克隆声音；任务在后台持久运行，完成后下载带元数据和章节的 M4A/M4B。

## 功能

- TXT：UTF‑8/BOM、UTF‑16 与常见中文编码检测，规范异常换行、空白和不可见字符。
- EPUB：先检查 Zip Slip/压缩炸弹，再按 OPF spine 读取标题、作者、语言、封面和章节；过滤脚本、样式、导航及隐藏元素。
- 中文、英文、日文的独立规范化和基于段落/句子/标点的分段，保护 URL、小数、缩写和引号。
- 官方 Qwen3‑TTS 预设声音、VoiceDesign 适配能力和参考音频克隆。
- SQLite WAL 持久任务，支持排队、暂停、继续、取消、失败重试、重启恢复和片段级人工修复。
- 内容哈希缓存；相同文本、声音、模型版本和参数不重复推理。
- FLAC 无损中间文件；基本音频校验、标准模式抽样 ASR、高质量模式全量 ASR。
- FFmpeg 双遍 EBU R128 响度处理，最终只进行一次 AAC 编码；M4A/M4B 写入书名、作者、语言、封面和真实章节时间。
- 系统健康接口 `/api/health` 和 OpenAPI 文档 `/docs`。

## 已验证服务器基线

- Ubuntu 26.04 LTS
- AMD Ryzen 5 5600X，15 GiB 内存
- NVIDIA RTX 2080 Ti 22 GiB（SM 7.5），驱动 595.71.05
- Docker 29.1.3、NVIDIA Container Toolkit 1.19.1
- FFmpeg 8.0.1
- `/data` 独立持久盘

Turing GPU 默认使用 FP16 + PyTorch SDPA，不启用不适配该架构的 FlashAttention 2，也不使用低效的 BF16 默认值。

## 安装与启动

```bash
cd /data/projects/audiobook-server
cp .env.example .env
docker compose build
docker compose up -d
```

局域网访问：`http://192.168.31.118:8787`。

首次任务会下载 Qwen3‑TTS 模型到 `/data/models`。中国大陆网络可事先用 ModelScope 下载到该目录，或设置 Hugging Face/ModelScope 的镜像环境变量。下载完成后，实际生成不依赖云端 API。

常用运维：

```bash
docker compose ps
docker compose logs -f --tail=200 api worker
docker compose restart
docker compose stop
docker compose up -d
```

## 配置

复制 `.env.example` 为 `.env`。常用项：

- `SHENGYE_PORT`：服务端口，默认 8787。
- `SHENGYE_MAX_UPLOAD_MB`：上传限制。
- `SHENGYE_DEFAULT_QUALITY`：`fast`、`standard` 或 `high`。
- `SHENGYE_MAX_RETRIES`：片段自动重试次数。
- `SHENGYE_TTS_MODEL_PRESET` / `SHENGYE_TTS_MODEL_CLONE`：官方模型标识。
- `SHENGYE_TTS_DEVICE` / `SHENGYE_TTS_DTYPE` / `SHENGYE_TTS_ATTENTION`：设备和推理精度。
- `SHENGYE_AAC_BITRATE`、`SHENGYE_LOUDNESS_LUFS`、`SHENGYE_TRUE_PEAK_DB`：最终音频参数。

不要把 `.env`、数据库、书籍、参考声音、模型或生成音频提交到 Git。

## 数据目录

```text
/data/shengye/
├── db/shengye.sqlite3
├── jobs/<job-id>/
│   ├── source/          原始电子书与封面
│   ├── text/            原始/规范化章节文本
│   ├── segments/        无损片段及添加停顿后的片段
│   ├── validation/      片段校验 JSON
│   ├── chapters/        章节级 FLAC
│   ├── output/          M4A、M4B、无损母版和报告
│   ├── logs/
│   └── manifest.json
├── voices/<voice-id>/
└── cache/segments/
```

模型在 `/data/models`，与应用数据分开备份。

## 备份与恢复

先暂停新任务，使用 SQLite 在线备份后再归档文件：

```bash
mkdir -p /data/backups/shengye
docker compose exec -T api python -c "import sqlite3; s=sqlite3.connect('/data/shengye/db/shengye.sqlite3'); d=sqlite3.connect('/data/shengye/db/shengye.backup.sqlite3'); s.backup(d); d.close(); s.close()"
rsync -a --delete /data/shengye/ /data/backups/shengye/current/
```

恢复时停止 Compose，把备份同步回 `/data/shengye`，再 `docker compose up -d`。worker 会把遗留 `processing` 片段恢复为 `pending`。

## 更新

```bash
git pull --ff-only
docker compose build --pull
docker compose up -d
```

更新前备份数据。不要使用未审查的 `latest` 镜像替换已验证基础镜像。

## 卸载

```bash
docker compose down
```

上述命令不会删除 `/data/shengye` 或 `/data/models`。只有在确认不再需要数据后才手动删除。

## 常见问题

- **GPU 不可用**：运行 `nvidia-smi`、`docker run --rm --gpus all ubuntu:24.04 nvidia-smi`，并检查 NVIDIA Container Toolkit。
- **模型下载失败**：检查 DNS/镜像；可重启 worker 继续下载。已完成的片段不会丢失。
- **磁盘不足**：健康页会降级，worker 在少于 2 GiB 时停止领取新片段。清理已确认不需要的任务或扩容，不要直接删除运行中任务目录。
- **EPUB 无章节**：确认文件无 DRM 且 OPF/spine 有效；系统不会处理 DRM。
- **任务失败**：任务详情显示整理后的错误和异常片段。修改文本或声音后只重新生成受影响片段。

## 许可证与第三方组件

本项目代码使用 MIT 许可证。核心模型与代码来自 [QwenLM/Qwen3-TTS](https://github.com/QwenLM/Qwen3-TTS)（Apache‑2.0）。设计与算法评估参考 `tts-audiobook-tool`（MIT）、`ebook2audiobook`（Apache‑2.0）和 `awaaz`（MIT）；当前未直接复制它们的源文件。详见 `TECHNICAL_EVALUATION.md`。

