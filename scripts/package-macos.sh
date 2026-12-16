#!/usr/bin/env bash
# 构建完全自包含的 macOS MeowPet.app（统一 Go 单核 + 极薄 Cocoa 原生壳，M 系列 + Intel 通用二进制，零 Python/零 Node）
set -euo pipefail

export PATH="/opt/homebrew/bin:/usr/local/go/bin:/usr/local/bin:${PATH}"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
RAW_OUT_DIR="${1:-${REPO_ROOT}/dist/macos}"
ARCH_MODE="${MEOW_MAC_ARCH:-universal}" # universal | arm64 | amd64
RAW_APP_VERSION="${MEOW_APP_VERSION:-2.0.0}"
APP_VERSION="${RAW_APP_VERSION#v}"
APP_VERSION="${APP_VERSION#V}"
if [ -z "${APP_VERSION}" ]; then APP_VERSION="2.0.0"; fi
if [[ ! "${APP_VERSION}" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]]; then
  echo "[MeowPet] 错误：非法版本号 MEOW_APP_VERSION=${RAW_APP_VERSION}（须形如 2.0.0 或 2.1.0-beta.1）" >&2
  exit 1
fi
BUNDLE_BUILD_VERSION="${APP_VERSION%%-*}"
GO_LDFLAGS="-s -w -X main.AppVersion=${APP_VERSION}"

mkdir -p "${RAW_OUT_DIR}"
OUT_DIR="$(cd "${RAW_OUT_DIR}" && pwd)"
STAGE_DIR="$(mktemp -d)"
trap 'rm -rf "${STAGE_DIR}"' EXIT

APP_DIR="${STAGE_DIR}/MeowPet.app"
CONTENTS="${APP_DIR}/Contents"
MACOS_DIR="${CONTENTS}/MacOS"
RES_DIR="${CONTENTS}/Resources"
mkdir -p "${MACOS_DIR}" "${RES_DIR}"

echo "[MeowPet] 同步嵌入式大黑模板、2.0 极简工坊与图标..."
MEOW_APP_VERSION="${APP_VERSION}" node "${REPO_ROOT}/scripts/prepare-desktop-embed.mjs"

echo "[MeowPet] 编译 macOS 统一原生引擎 (${ARCH_MODE}, v${APP_VERSION})..."
pushd "${REPO_ROOT}/desktop" >/dev/null
if [ "${ARCH_MODE}" = "universal" ]; then
  CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags="${GO_LDFLAGS}" -o "${STAGE_DIR}/MeowPet-arm64" .
  CGO_ENABLED=1 GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags="${GO_LDFLAGS}" -o "${STAGE_DIR}/MeowPet-amd64" .
  lipo -create "${STAGE_DIR}/MeowPet-arm64" "${STAGE_DIR}/MeowPet-amd64" -output "${MACOS_DIR}/MeowPet"
else
  GO_ARCH="${ARCH_MODE}"
  if [ "${GO_ARCH}" = "x86_64" ]; then GO_ARCH="amd64"; fi
  CGO_ENABLED=1 GOOS=darwin GOARCH="${GO_ARCH}" go build -trimpath -ldflags="${GO_LDFLAGS}" -o "${MACOS_DIR}/MeowPet" .
fi
popd >/dev/null
chmod 755 "${MACOS_DIR}/MeowPet"

# 1. Info.plist（纯英文 MeowPet + 托盘驻留模式）
cat > "${CONTENTS}/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key><string>en</string>
  <key>CFBundleDisplayName</key><string>MeowPet</string>
  <key>CFBundleExecutable</key><string>MeowPet</string>
  <key>CFBundleIconFile</key><string>AppIcon</string>
  <key>CFBundleIdentifier</key><string>com.meowpet.desktop</string>
  <key>CFBundleInfoDictionaryVersion</key><string>6.0</string>
  <key>CFBundleName</key><string>MeowPet</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>${APP_VERSION}</string>
  <key>CFBundleVersion</key><string>${BUNDLE_BUILD_VERSION}</string>
  <key>LSMinimumSystemVersion</key><string>13.0</string>
  <key>LSUIElement</key><true/>
  <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
PLIST

# 2. 生成高清 macOS AppIcon.icns
ICON_SRC="${REPO_ROOT}/assets/brand/app-icon.png"
ICONSET="${STAGE_DIR}/AppIcon.iconset"
mkdir -p "${ICONSET}"
for pair in "16:icon_16x16.png" "32:icon_16x16@2x.png" "32:icon_32x32.png" "64:icon_32x32@2x.png" \
            "128:icon_128x128.png" "256:icon_128x128@2x.png" "256:icon_256x256.png" \
            "512:icon_256x256@2x.png" "512:icon_512x512.png" "1024:icon_512x512@2x.png"; do
  sz="${pair%%:*}"
  name="${pair#*:}"
  sips -z "${sz}" "${sz}" "${ICON_SRC}" --out "${ICONSET}/${name}" >/dev/null
done
iconutil -c icns "${ICONSET}" -o "${RES_DIR}/AppIcon.icns"

# 3. 本地 Ad-hoc 签名确保 Apple Silicon 校验通过
codesign --force --deep --sign - "${APP_DIR}" >/dev/null 2>&1 || true

# 4. 随包中文说明（统一从 scripts/README-CN.txt.tmpl 渲染，ASCII 文件名确保跨平台解压零乱码）
PKG_ROOT="${STAGE_DIR}/pkg"
mkdir -p "${PKG_ROOT}"
mv "${APP_DIR}" "${PKG_ROOT}/MeowPet.app"
MEOW_REPO_ROOT="${REPO_ROOT}" MEOW_APP_VERSION="${APP_VERSION}" MEOW_README_OUT="${PKG_ROOT}/README-CN.txt" node --input-type=module - <<'EOF'
import fs from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';

const repoRoot = process.env.MEOW_REPO_ROOT;
const { renderPackageReadme } = await import(
  pathToFileURL(path.join(repoRoot, 'scripts', 'stage-windows-package.mjs')).href
);

const installSteps = [
  '1. 把 MeowPet.app 拖进「应用程序」文件夹，双击打开即可在桌面看到猫宠（零 Python / 零 Node.js）。',
  '2. 首次打开若 macOS 提示“无法验证开发者”：',
  '   - 在访达中按住 Control 键（或右键）点击 MeowPet.app → 选择「打开」→ 再次点「打开」；',
  '   - 若仍提示，前往「系统设置 → 隐私与安全性」底部点一次「仍要打开」。',
].join('\n');

const content = renderPackageReadme({
  templatePath: path.join(repoRoot, 'scripts', 'README-CN.txt.tmpl'),
  appVersion: process.env.MEOW_APP_VERSION,
  platformHeader: 'macOS 通用原生版 · 支持 Apple Silicon 与 Intel Mac',
  installSteps,
  unlockHotkey: 'Option+Shift+W（⌥⇧W）',
  dataDir: '~/.meow-pet/',
  eol: '\n',
});
fs.writeFileSync(process.env.MEOW_README_OUT, content, 'utf8');
EOF

ZIP_NAME="MeowPet-macOS-${ARCH_MODE}.zip"
rm -rf "${OUT_DIR}/MeowPet.app" "${OUT_DIR}/${ZIP_NAME}"
cp -R "${PKG_ROOT}/MeowPet.app" "${OUT_DIR}/MeowPet.app"
ditto -c -k --sequesterRsrc "${PKG_ROOT}" "${OUT_DIR}/${ZIP_NAME}"

# 5. 自检压缩包完整性（防止空包）
ZIP_SIZE="$(stat -f%z "${OUT_DIR}/${ZIP_NAME}")"
if [ "${ZIP_SIZE}" -lt 2000000 ]; then
  echo "[MeowPet] 错误：压缩包体积异常偏小 (${ZIP_SIZE} bytes)" >&2
  exit 1
fi
ZIP_LIST="$(unzip -l "${OUT_DIR}/${ZIP_NAME}")"
grep -q "MeowPet.app/Contents/MacOS/MeowPet" <<< "${ZIP_LIST}"
grep -q "MeowPet.app/Contents/Resources/AppIcon.icns" <<< "${ZIP_LIST}"
grep -q "README-CN.txt" <<< "${ZIP_LIST}"

echo "[MeowPet] 打包完成："
file "${OUT_DIR}/MeowPet.app/Contents/MacOS/MeowPet"
ls -lh "${OUT_DIR}/${ZIP_NAME}"
