#!/usr/bin/env bash
# 喵宠 (MeowPet) macOS / POSIX 一键安装脚本
set -euo pipefail
export PATH="/opt/homebrew/bin:/usr/local/bin:${PATH}"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"

if ! command -v node >/dev/null 2>&1; then
  echo "[喵宠安装提示] 未检测到 Node.js 运行环境，请先安装 Node.js 18 或更高版本。" >&2
  exit 1
fi

NODE_MAJOR="$(node -p "process.versions.node.split('.')[0]")"
if [ "${NODE_MAJOR}" -lt 18 ]; then
  echo "[喵宠安装提示] 当前 Node.js 主版本为 ${NODE_MAJOR}，请升级至 18 或更高版本。" >&2
  exit 1
fi

if [ "$#" -eq 0 ]; then
  node "${REPO_ROOT}/cli/install.mjs" --client auto
else
  node "${REPO_ROOT}/cli/install.mjs" "$@"
fi

MEOW_HOME_DIR="${MEOW_PET_HOME:-${HOME}/.meow-pet}"
echo ""
echo "喵宠安装已完成："
echo "  1. 私有猫包目录：${MEOW_HOME_DIR}/packs/（内置示范模板「大黑」已就绪，已有私人猫包受保护）"
if [ -d "${HOME}/Applications/喵宠 MeowPet.app" ]; then
  echo "  2. 启动桌面应用：在聚焦搜索（Spotlight）输入「喵宠」或双击 ${HOME}/Applications/喵宠 MeowPet.app"
elif [ -x "${MEOW_HOME_DIR}/bin/meow-pet" ]; then
  echo "  2. 启动原生桌宠：${MEOW_HOME_DIR}/bin/meow-pet run"
fi
echo "  3. 按需浏览器工坊：启动后访问本地工坊页面 /workshop（关闭网页即零内存）"
