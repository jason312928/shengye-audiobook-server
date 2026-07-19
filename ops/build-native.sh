#!/usr/bin/env bash
set -euo pipefail

project_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
install_whisper=${INSTALL_WHISPER:-1}

require_command() {
  command -v "$1" >/dev/null 2>&1 || {
    echo "缺少命令：$1。请先运行 sudo $project_dir/ops/install-host-dependencies.sh" >&2
    exit 1
  }
}

for command in go python3 node corepack ffmpeg ffprobe; do
  require_command "$command"
done

uv_bin="$project_dir/.tools/uv/bin/uv"
if [[ ! -x $uv_bin ]]; then
  echo "安装项目专用 uv"
  python3 -m venv "$project_dir/.tools/uv"
  "$project_dir/.tools/uv/bin/python" -m pip install \
    --index-url "${PYPI_INDEX_URL:-https://mirrors.nju.edu.cn/pypi/web/simple}" \
    "uv==0.7.13"
fi
export UV_PYTHON_INSTALL_DIR="$project_dir/.tools/python"
export UV_DEFAULT_INDEX="${PYPI_INDEX_URL:-https://mirrors.nju.edu.cn/pypi/web/simple}"

mkdir -p "$project_dir/bin"

echo "[1/3] 构建前端"
(
  cd "$project_dir/frontend"
  corepack pnpm install --frozen-lockfile
  corepack pnpm run build
)

echo "[2/3] 构建 Go API 与迁移工具"
(
  cd "$project_dir/backend"
  GOPROXY=${GOPROXY:-https://goproxy.cn,direct} go mod download
  CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$project_dir/bin/audiobook-api" ./cmd/audiobook-api
  CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$project_dir/bin/audiobook-migrate" ./cmd/audiobook-migrate
)

echo "[3/3] 创建 Python 3.12 环境"
if [[ ! -x "$project_dir/.venv/bin/python" ]]; then
  "$uv_bin" python install 3.12
  "$uv_bin" venv --python 3.12 "$project_dir/.venv"
fi
python_bin="$project_dir/.venv/bin/python"
"$uv_bin" pip install --python "$python_bin" pip==25.1.1 wheel==0.45.1
"$uv_bin" pip install --python "$python_bin" filelock fsspec jinja2 networkx setuptools sympy typing-extensions
"$uv_bin" pip install --python "$python_bin" torch==2.8.0 torchaudio==2.8.0 \
  --index-url "${PYTORCH_INDEX_URL:-https://mirrors.nju.edu.cn/pytorch/whl/cu128}"
extras=tts
if [[ $install_whisper == 1 ]]; then
  extras=tts,quality
fi
"$uv_bin" pip install --python "$python_bin" -e "$project_dir[$extras]"

echo "原生构建完成。"
