#!/usr/bin/env bash
set -euo pipefail

model_id="${1:-Qwen/Qwen3-TTS-12Hz-1.7B-CustomVoice}"
local_name="${2:-Qwen3-TTS-12Hz-1.7B-CustomVoice}"
destination="/data/models/modelscope/${local_name}"

python -m pip install --no-cache-dir "modelscope==1.38.1"
modelscope download \
  --model "${model_id}" \
  --revision master \
  --local_dir "${destination}"
chown -R 1000:1000 "${destination}"
printf '%s\n' "${destination}"
