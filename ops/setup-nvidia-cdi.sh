#!/usr/bin/env bash
set -euo pipefail

if [[ ${EUID} -ne 0 ]]; then
  echo "请使用 sudo 运行：sudo $0" >&2
  exit 1
fi

for command in nvidia-ctk docker systemctl; do
  command -v "$command" >/dev/null || {
    echo "缺少命令：$command" >&2
    exit 1
  }
done

systemctl enable --now nvidia-cdi-refresh.path
systemctl restart nvidia-cdi-refresh.service

if ! nvidia-ctk cdi list | grep -Fxq 'nvidia.com/gpu=all'; then
  echo "CDI 规范中未发现 nvidia.com/gpu=all" >&2
  exit 1
fi

test_image=${GPU_TEST_IMAGE:-shengye-audiobook:0.1.0}
docker run --rm --device nvidia.com/gpu=all "$test_image" nvidia-smi -L
echo "NVIDIA CDI 已生成并通过独立容器测试。"
