# syntax=docker/dockerfile:1.7
FROM node:22.16.0-bookworm-slim AS frontend-build
WORKDIR /build/frontend
RUN corepack enable && corepack prepare pnpm@10.11.0 --activate
COPY frontend/package.json frontend/pnpm-lock.yaml frontend/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY frontend/ ./
RUN pnpm run build

FROM python:3.12.11-slim-bookworm AS runtime
ARG DEBIAN_FRONTEND=noninteractive
ENV PYTHONUNBUFFERED=1 \
    PYTHONDONTWRITEBYTECODE=1 \
    PIP_INDEX_URL=https://mirrors.nju.edu.cn/pypi/web/simple \
    PIP_DEFAULT_TIMEOUT=120 \
    PIP_RESUME_RETRIES=10 \
    HF_HOME=/data/models/huggingface \
    MODELSCOPE_CACHE=/data/models/modelscope \
    PATH=/opt/venv/bin:$PATH

RUN sed -i 's|http://deb.debian.org/debian-security|https://mirrors.nju.edu.cn/debian-security|g; s|http://deb.debian.org/debian|https://mirrors.nju.edu.cn/debian|g' /etc/apt/sources.list.d/debian.sources \
    && apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates curl ffmpeg libsndfile1 sox tini \
    && rm -rf /var/lib/apt/lists/* \
    && python -m venv /opt/venv

WORKDIR /app
COPY pyproject.toml ./
COPY backend/src/shengye/__init__.py ./backend/src/shengye/__init__.py

RUN --mount=type=cache,target=/root/.cache/pip \
    pip install --upgrade pip==25.1.1 wheel==0.45.1 \
    && pip install filelock fsspec jinja2 networkx setuptools sympy typing-extensions
RUN --mount=type=cache,target=/root/.cache/pip \
    pip install torch==2.8.0 torchaudio==2.8.0 --index-url https://mirrors.nju.edu.cn/pytorch/whl/cu128
RUN --mount=type=cache,target=/root/.cache/pip pip install -e '.[tts,quality]'

COPY backend ./backend
COPY --from=frontend-build /build/frontend/dist ./frontend/dist

RUN getent group 1000 >/dev/null || groupadd --gid 1000 app \
    && useradd --uid 1000 --gid 1000 --create-home --shell /usr/sbin/nologin app \
    && mkdir -p /data/shengye /data/models \
    && chown -R app:app /app /data/shengye /data/models

USER app
EXPOSE 8787
ENTRYPOINT ["/usr/bin/tini", "--"]
CMD ["python", "-m", "shengye.main"]
