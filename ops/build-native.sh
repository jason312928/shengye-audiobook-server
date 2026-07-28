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

for command in go python3 dotnet ffmpeg ffprobe; do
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

echo "[1/4] 构建 Avalonia WASM 前端"
rm -rf "$project_dir/.artifacts/browser" "$project_dir/frontend/dist"
dotnet publish "$project_dir/desktop/src/Audiobook.Browser/Audiobook.Browser.csproj" \
  -c Release -o "$project_dir/.artifacts/browser" -p:SkipBundledBackendBuild=true
cp -r "$project_dir/.artifacts/browser/wwwroot" "$project_dir/frontend/dist"

echo "[2/4] 复制前端构建产物到 embed 目录"
rm -rf "$project_dir/backend/internal/webui/dist"
cp -r "$project_dir/frontend/dist" "$project_dir/backend/internal/webui/dist"

echo "[3/4] 构建 Go API"
(
  cd "$project_dir/backend"
  GOPROXY=${GOPROXY:-https://goproxy.cn,direct} go mod download
  CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$project_dir/bin/audiobook-api" .
)

echo "[4/4] 创建 Python 3.12 环境并安装模型服务"
if [[ ! -x "$project_dir/.venv/bin/python" ]]; then
  "$uv_bin" python install 3.12
  "$uv_bin" venv --python 3.12 "$project_dir/.venv"
fi
python_bin="$project_dir/.venv/bin/python"
"$uv_bin" pip install --python "$python_bin" pip==25.1.1 wheel==0.45.1
# 共享依赖（Qwen3-TTS + faster-whisper 都需要的 torch/ffmpeg 桥接）
"$uv_bin" pip install --python "$python_bin" \
  filelock fsspec jinja2 networkx setuptools sympy typing-extensions
extras="tts"
if [[ $install_whisper == 1 ]]; then
  extras="tts,asr"
fi
"$uv_bin" pip install --python "$python_bin" \
  -e "$project_dir/inference[$extras]" \
  --index-url "${PYTORCH_INDEX_URL:-https://mirrors.nju.edu.cn/pytorch/whl/cu128}"

echo "原生构建完成。"
