#!/usr/bin/env bash
set -euo pipefail

if [[ ${EUID} -ne 0 ]]; then
  echo "请使用 sudo 运行：sudo $0" >&2
  exit 1
fi

apt-get update
apt-get install -y --no-install-recommends \
  ca-certificates curl ffmpeg golang-go libsndfile1 python3 python3-venv \
  supervisor sox

for command in go python3 node corepack ffmpeg supervisorctl; do
  command -v "$command" >/dev/null 2>&1 || {
    echo "安装后仍缺少命令：$command。Node.js 需使用 22.x。" >&2
    exit 1
  }
done

go_version=$(go env GOVERSION | sed 's/^go//')
if ! dpkg --compare-versions "$go_version" ge 1.24; then
  echo "Go $go_version 过旧，需要 Go >= 1.24。" >&2
  exit 1
fi

node_major=$(node --version | sed -E 's/^v([0-9]+).*/\1/')
if (( node_major < 22 )); then
  echo "Node.js $(node --version) 过旧，需要 Node.js >= 22。" >&2
  exit 1
fi

systemctl enable --now supervisor.service
echo "宿主机依赖已安装。"
