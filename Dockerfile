# syntax=docker/dockerfile:1.7
FROM node:22.16.0-bookworm-slim AS frontend-build
WORKDIR /build/frontend
RUN corepack enable && corepack prepare pnpm@10.11.0 --activate
COPY frontend/package.json frontend/pnpm-lock.yaml frontend/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY frontend/ ./
RUN pnpm run build

FROM nvidia/cuda:12.8.1-cudnn-runtime-ubuntu24.04 AS runtime
ARG DEBIAN_FRONTEND=noninteractive
ENV PYTHONUNBUFFERED=1 \
    PYTHONDONTWRITEBYTECODE=1 \
    PIP_NO_CACHE_DIR=1 \
    HF_HOME=/data/models/huggingface \
    MODELSCOPE_CACHE=/data/models/modelscope \
    PATH=/opt/venv/bin:$PATH

RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates curl ffmpeg git libsndfile1 python3 python3-pip python3-venv sox tini \
    && rm -rf /var/lib/apt/lists/* \
    && python3 -m venv /opt/venv

WORKDIR /app
COPY pyproject.toml ./
COPY backend ./backend
COPY --from=frontend-build /build/frontend/dist ./frontend/dist

RUN pip install --upgrade pip==25.1.1 setuptools==80.9.0 wheel==0.45.1 \
    && pip install torch==2.8.0 torchaudio==2.8.0 --index-url https://download.pytorch.org/whl/cu128 \
    && pip install -e '.[tts,quality]'

RUN getent group 1000 >/dev/null || groupadd --gid 1000 app \
    && useradd --uid 1000 --gid 1000 --create-home --shell /usr/sbin/nologin app \
    && mkdir -p /data/shengye /data/models \
    && chown -R app:app /app /data/shengye /data/models

USER app
EXPOSE 8787
ENTRYPOINT ["/usr/bin/tini", "--"]
CMD ["python", "-m", "shengye.main"]
