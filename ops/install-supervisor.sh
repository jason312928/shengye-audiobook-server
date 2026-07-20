#!/usr/bin/env bash
# 简化版 supervisor 安装器。
# 用法：sudo ./ops/install-supervisor.sh [项目目录] [运行用户]
# 默认项目目录为 /data/projects/audiobook；运行用户取 SUDO_USER 或 jason。

set -euo pipefail

if [[ ${EUID} -ne 0 ]]; then
  echo "请使用 sudo 运行：sudo $0 [项目目录] [运行用户]" >&2
  exit 1
fi

project_dir=${1:-/data/projects/audiobook}
app_user=${2:-${SUDO_USER:-jason}}
template="$project_dir/ops/supervisor/audiobook.conf.in"
target=/etc/supervisor/conf.d/audiobook.conf

[[ $project_dir == /* && -d $project_dir ]] || { echo "项目目录必须是存在的绝对路径：$project_dir" >&2; exit 1; }
[[ -f $template ]] || { echo "缺少 Supervisor 模板：$template" >&2; exit 1; }
id "$app_user" >/dev/null 2>&1 || { echo "运行用户不存在：$app_user" >&2; exit 1; }
[[ -x $project_dir/bin/audiobook-api ]] || { echo "API 尚未构建。请先运行 ./ops/build-native.sh" >&2; exit 1; }
[[ -f $project_dir/inference/pyproject.toml ]] || { echo "Python 推理服务尚未初始化。请先运行 ./ops/build-native.sh" >&2; exit 1; }
[[ -f $project_dir/frontend/dist/index.html ]] || { echo "前端尚未构建。" >&2; exit 1; }
[[ -f $project_dir/config.yaml || -f $project_dir/.env ]] || { echo "缺少 $project_dir/config.yaml 或 $project_dir/.env。" >&2; exit 1; }

app_home=$(getent passwd "$app_user" | cut -d: -f6)
install -d -o "$app_user" -g "$app_user" -m 0750 /data/audiobook/logs

temporary=$(mktemp)
trap 'rm -f "$temporary"' EXIT
sed \
  -e "s|__PROJECT_DIR__|$project_dir|g" \
  -e "s|__APP_USER__|$app_user|g" \
  -e "s|__APP_HOME__|$app_home|g" \
  "$template" > "$temporary"
install -o root -g root -m 0644 "$temporary" "$target"

supervisorctl reread
supervisorctl update
supervisorctl status 'audiobook:*'
echo "Supervisor 配置已安装：$target"
