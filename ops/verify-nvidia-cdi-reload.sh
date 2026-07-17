#!/usr/bin/env bash
set -euo pipefail

if [[ ${EUID} -ne 0 ]]; then
  echo "请使用 sudo 运行：sudo $0 [项目目录]" >&2
  exit 1
fi

project_dir=${1:-/data/projects/audiobook-server}
iterations=${CDI_RELOAD_ITERATIONS:-3}
cd "$project_dir"

worker_id=$(docker compose ps -q worker)
if [[ -z $worker_id ]]; then
  echo "未找到运行中的 worker 容器" >&2
  exit 1
fi

check_gpu() {
  local expected_id=$1
  local current_id
  current_id=$(docker compose ps -q worker)
  [[ $current_id == "$expected_id" ]] || {
    echo "测试期间 worker 容器发生了意外重建" >&2
    exit 1
  }
  docker exec "$current_id" nvidia-smi --query-gpu=name,uuid --format=csv,noheader
  docker exec "$current_id" python -c \
    'import torch; assert torch.cuda.is_available(); x=torch.ones(1024, device="cuda"); assert float(x.sum()) == 1024.0; print(torch.cuda.get_device_name(0))'
}

check_gpu "$worker_id"
for ((round=1; round<=iterations; round++)); do
  systemctl daemon-reload
  check_gpu "$worker_id"
  echo "daemon-reload 第 ${round}/${iterations} 轮通过"
done

echo "CDI 复发测试通过：worker 未重建，NVML 与 CUDA 均持续可用。"
