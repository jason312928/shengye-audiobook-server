#!/usr/bin/env bash
# run-process.sh — supervisor 启动包装
#   用法：run-process.sh api
#         run-process.sh driver <kind>
#   其中 <kind> ∈ { tts, asr_small, asr_medium, assembler }
# Driver 进程由 Python 入口点 python -m audiobook.drivers <kind> 启动。

set -euo pipefail

project_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
process=${1:-}
kind=${2:-}

if [[ ! -f "$project_dir/.env" ]]; then
  echo "缺少 $project_dir/.env，请先复制 .env.example 并检查配置。" >&2
  exit 1
fi

set -a
# .env 是管理员维护的 shell 兼容配置文件。
# shellcheck disable=SC1091
source "$project_dir/.env"
set +a

export AUDIOBOOK_STATIC_DIR=${AUDIOBOOK_STATIC_DIR:-$project_dir/frontend/dist}
if [[ $AUDIOBOOK_STATIC_DIR == /app/frontend/dist ]]; then
  export AUDIOBOOK_STATIC_DIR="$project_dir/frontend/dist"
fi
export AUDIOBOOK_DATA_DIR=${AUDIOBOOK_DATA_DIR:-/data/audiobook}
export AUDIOBOOK_MODEL_CACHE=${AUDIOBOOK_MODEL_CACHE:-/data/models}
export HF_HOME=${HF_HOME:-$AUDIOBOOK_MODEL_CACHE/huggingface}
export MODELSCOPE_CACHE=${MODELSCOPE_CACHE:-$AUDIOBOOK_MODEL_CACHE/modelscope}
export PYTHONUNBUFFERED=1
export PYTHONDONTWRITEBYTECODE=1

cd "$project_dir"
case "$process" in
  api)
    exec "$project_dir/bin/audiobook-api"
    ;;
  driver)
    case "$kind" in
      tts|asr_small|asr_medium|assembler)
        exec "$project_dir/.venv/bin/python" -m audiobook.drivers "$kind"
        ;;
      *)
        echo "未知 driver 种类：$kind（应为 tts / asr_small / asr_medium / assembler）" >&2
        exit 2
        ;;
    esac
    ;;
  *)
    echo "用法：$0 api | driver <tts|asr_small|asr_medium|assembler>" >&2
    exit 2
    ;;
esac
