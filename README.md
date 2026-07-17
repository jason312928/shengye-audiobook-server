# 声页

声页是面向个人 Linux 服务器的本地有声书生成系统。通过局域网页面上传 TXT 或 EPUB，可选 Qwen3‑TTS 官方预设、自然语言声音设计或本地克隆声音；任务在后台持久运行，完成后下载带元数据和章节的 M4A/M4B。

## 功能

- TXT：UTF‑8/BOM、UTF‑16 与常见中文编码检测，规范异常换行、空白和不可见字符。
- EPUB：先检查 Zip Slip/压缩炸弹，再按 OPF spine 保持阅读顺序，并按 TOC 锚点把同一 HTML 内的多个真实章节拆开；过滤脚本、样式、导航及隐藏元素。
- 中文、英文、日文的独立规范化和基于段落/句子/标点的分段，保护 URL、小数、缩写和引号。
- 官方 Qwen3‑TTS 预设声音、参考音频克隆，以及“VoiceDesign 只设计一次、整本书锁定同一 Clone Prompt”的稳定音色模式。
- SQLite WAL 持久任务，支持排队、暂停、继续、取消、失败重试、重启恢复和片段级人工修复。
- 严格指纹缓存；参考音频 SHA‑256、参考文本、Prompt 版本、模型 Revision、qwen-tts 版本或任一生成参数变化都会自动失效。
- FLAC 无损中间文件；标准模式抽样 ASR、高质量模式全量 ASR；汉字与带声调拼音双重比较，同音字不误判。
- Whisper Small 快速初检，疑难片段才延迟加载 Medium 复检；GPU TTS 与单路 CPU ASR 有界流水运行。
- 排版下划线不会送入 TTS；纯标点或空白片段自动转为停顿并跳过 ASR。阿拉伯数字、英文数字词、中文数字、繁简和近音拼音使用等价比较。
- 异常片段按页自动刷新，可查看待处理/已人工接受记录、直接撤销误接受，并允许空文本保存为停顿。
- 真实漏读、重复或推理异常最多自动生成三次，每次切换随机种子；单段最终失败不阻塞其余书稿。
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
cp ops/server-china.env.example .env
docker compose build
docker compose up -d
```

局域网访问：`http://192.168.31.118:8787`。

中国大陆服务器推荐从阿里 ModelScope 预下载三个官方模型。先构建镜像，再执行：

```bash
for model in CustomVoice Base VoiceDesign; do
  docker run --rm --user root \
    -v /data/models:/data/models \
    -v "$PWD/scripts/download_model_modelscope.sh:/download.sh:ro" \
    --entrypoint bash shengye-audiobook:0.1.0 \
    /download.sh "Qwen/Qwen3-TTS-12Hz-1.7B-${model}" "Qwen3-TTS-12Hz-1.7B-${model}"
done
```

示例环境已配置南京大学 PyPI/PyTorch、DaoCloud Docker 与 `hf-mirror.com` 镜像；模型下载完成后，实际生成不依赖云端 API。生产环境固定使用官方 `qwen-tts==0.1.1`，三种能力分别路由到 CustomVoice、Base 和 VoiceDesign，不能互相替代。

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
- `SHENGYE_TTS_MODEL_PRESET` / `SHENGYE_TTS_MODEL_CLONE` / `SHENGYE_TTS_MODEL_DESIGN`：三个官方模型路径或标识。
- `SHENGYE_TTS_DEVICE` / `SHENGYE_TTS_DTYPE` / `SHENGYE_TTS_ATTENTION`：设备和推理精度。
- `SHENGYE_AAC_BITRATE`、`SHENGYE_LOUDNESS_LUFS`、`SHENGYE_TRUE_PEAK_DB`：最终音频参数。
- `SHENGYE_ASR_MODEL` / `SHENGYE_ASR_MODEL_MEDIUM`：Small 初检和 Medium 复检模型。
- `SHENGYE_ASR_CPU_THREADS`、`SHENGYE_ASR_SMALL_BEAM_SIZE`、`SHENGYE_ASR_MEDIUM_BEAM_SIZE`：CPU 校验并发资源和搜索宽度。
- `SHENGYE_ASR_ACCEPT_SIMILARITY` / `SHENGYE_ASR_SHORT_PHONETIC_SIMILARITY`：字符/拼音通过阈值。
- `SHENGYE_PIPELINE_DEPTH`：TTS→ASR 有界队列深度；15 GiB 服务器保持为 2。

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

Docker 29 启用 containerd 镜像存储时，仅设置 Docker `data-root` 不会移动 `/var/lib/containerd`。新服务器应在首次构建前安装仓库中的配置；已有镜像的服务器必须先停机并迁移数据，不能直接切换空目录：

```bash
sudo install -d -m 0755 /data/containers/containerd
sudo install -m 0644 ops/containerd/config.toml /etc/containerd/config.toml
sudo systemctl restart containerd docker
```

本机已将 Docker/containerd 数据放在 `/data`，并用 `docker builder prune --keep-storage 20GB` 控制构建缓存。

## 上线验收记录

2026-07-16 在目标服务器完成以下真实验收：

- CustomVoice 两章任务：36.96 秒音频，M4A/M4B、章节、元数据、AAC-LC、24 kHz 单声道均通过 ffprobe；成品为 -18.0 LUFS、-2.0 dBFS true peak。
- 规范双章 EPUB 在生产接口解析为 2 章/4 片段，真实推理生成 15.28 秒 M4A/M4B，两个章节时间均通过 ffprobe。
- worker 在第二片段推理时被强制终止，重启后从 1/3 检查点自动恢复并完成，没有残留 partial 文件。
- Base 模型用 17.52 秒参考音频完成真实声音克隆。
- VoiceDesign 独立模型完成中文描述声音生成；网页已提供“描述声音”入口。
- 高质量模式用本地 faster-whisper-small 全量回读，简繁归一化后相似度 0.90，无人工接受自动完成。
- 安全升级后重新验证 multipart 上传、缓存命中、组装和下载；Python 与前端生产依赖审计均为 0 个已知漏洞。

当前局域网入口为 `http://192.168.31.118:8787`；防火墙只允许 `192.168.31.0/24` 访问 SSH 和 8787。系统没有账号认证，不得直接暴露到互联网。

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

- **GPU 不可用**：本项目使用原生 CDI `nvidia.com/gpu=all`，避免 systemd cgroup v2 下执行 `daemon-reload` 后旧式 hook 丢失 GPU 权限。先运行 `nvidia-smi` 和 `nvidia-ctk cdi list`，再执行 `sudo ops/setup-nvidia-cdi.sh`；部署后可用 `sudo ops/verify-nvidia-cdi-reload.sh` 连续验证 NVML 与 CUDA。
- **模型下载失败**：检查 DNS/镜像；可重启 worker 继续下载。已完成的片段不会丢失。
- **磁盘不足**：健康页会降级，worker 在少于 2 GiB 时停止领取新片段。清理已确认不需要的任务或扩容，不要直接删除运行中任务目录。
- **EPUB 无章节**：确认文件无 DRM 且 OPF/spine 有效；系统不会处理 DRM。
- **任务失败**：任务详情显示整理后的错误和异常片段。修改文本或声音后只重新生成受影响片段。

## 许可证与第三方组件

本项目代码使用 MIT 许可证。核心模型与代码来自 [QwenLM/Qwen3-TTS](https://github.com/QwenLM/Qwen3-TTS)（Apache‑2.0）。设计与算法评估参考 `tts-audiobook-tool`（MIT）、`ebook2audiobook`（Apache‑2.0）和 `awaaz`（MIT）；当前未直接复制它们的源文件。详见 `TECHNICAL_EVALUATION.md`。
