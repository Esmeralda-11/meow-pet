#!/usr/bin/env bash
# MeowPet 分阶段防劣化硬门禁（支持 --stage M0|M1|M2|M3|M4|M5，默认 M0）
set -euo pipefail

STAGE="M0"
while [[ $# -gt 0 ]]; do
  case "$1" in
    --stage) STAGE="${2:-}"; shift 2 ;;
    --stage=*) STAGE="${1#*=}"; shift ;;
    *) echo "[check-antislop] 未知参数: $1（用法: bash scripts/check-antislop.sh --stage M0..M5）" >&2; exit 2 ;;
  esac
done

case "$STAGE" in
  M0) STAGE_NUM=0 ;; M1) STAGE_NUM=1 ;; M2) STAGE_NUM=2 ;;
  M3) STAGE_NUM=3 ;; M4) STAGE_NUM=4 ;; M5) STAGE_NUM=5 ;;
  *) echo "[check-antislop] 非法阶段 '$STAGE'，仅支持 M0|M1|M2|M3|M4|M5" >&2; exit 2 ;;
esac

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

FAILURES=0
fail() { echo "❌ [Gate] $1" >&2; FAILURES=$((FAILURES + 1)); }
pass() { echo "✅ [Gate] $1"; }
line_count() { wc -l < "$1" | tr -d ' '; }

BASE_REF=""
if git rev-parse --verify main >/dev/null 2>&1; then
  BASE_REF="$(git merge-base HEAD main 2>/dev/null || true)"
fi
if [[ -z "$BASE_REF" ]] && git rev-parse --verify HEAD~1 >/dev/null 2>&1; then
  BASE_REF="$(git rev-parse HEAD~1)"
fi

# 1. 新增文件 <= 450 行硬上限
KNOWN_NEW_FILES=(
  "desktop/agent_registry.go" "desktop/agent_registry_test.go"
  "desktop/agent_writers.go" "desktop/agent_writers_test.go"
  "desktop/companion.go" "desktop/companion_test.go" "desktop/sound_asset.go"
  "desktop/fleet.go" "desktop/fleet_test.go" "desktop/atlas_cache.go" "desktop/atlas_bounds.go"
  "desktop/darwin_internal.h" "desktop/atlas_darwin.m" "desktop/canvas_darwin.m"
  "desktop/window_pool_darwin.m" "desktop/screen_menu_darwin.m"
  "desktop/window_pool_darwin.go" "desktop/events_darwin.go" "desktop/window_pool_darwin_test.go"
  "desktop/hud_darwin.m" "desktop/sound_darwin.m"
  "desktop/win32_api_windows.go" "desktop/display_windows.go" "desktop/render_windows.go"
  "desktop/window_pool_windows.go" "desktop/window_pool_windows_test.go"
  "desktop/hud_windows.go" "desktop/hud_test.go"
  "desktop/menu.go" "desktop/menu_test.go"
  "workshop/gallery-panel.js" "workshop/agents-panel.js"
  "workshop/stage-panel.js" "workshop/settings-panel.js"
  "workshop/stage-probe.js" "workshop/ref-photo-panel.js" "workshop/studio-panel.js"
)
NEW_CANDIDATES=()
for f in "${KNOWN_NEW_FILES[@]}"; do [[ -f "$f" ]] && NEW_CANDIDATES+=("$f"); done
if [[ -n "$BASE_REF" ]]; then
  while IFS= read -r f; do [[ -n "$f" && -f "$f" ]] && NEW_CANDIDATES+=("$f"); done \
    < <(git diff --name-only --diff-filter=A "$BASE_REF" || true)
fi
while IFS= read -r f; do [[ -n "$f" && -f "$f" ]] && NEW_CANDIDATES+=("$f"); done \
  < <(git ls-files --others --exclude-standard || true)

GATE1_BAD=0
CHECKED_NEW="|"
for f in "${NEW_CANDIDATES[@]:-}"; do
  [[ -z "$f" || "$f" == desktop/embedded/* || "$CHECKED_NEW" == *"|$f|"* ]] && continue
  CHECKED_NEW="${CHECKED_NEW}${f}|"
  case "$f" in
    *.go|*.m|*.h|*.js)
      lc="$(line_count "$f")"
      if (( lc > 450 )); then
        fail "新增文件超出 450 行硬上限: $f ($lc 行)"
        GATE1_BAD=1
      fi
      ;;
  esac
done
(( GATE1_BAD == 0 )) && pass "1/8 新增源码与测试文件全部 <= 450 行"

# 2. 历史总测试冻结与分阶段存量瘦身门禁
GATE2_BAD=0
DT_LINES="$(line_count "desktop/desktop_test.go")"
if (( DT_LINES > 5806 )); then
  fail "desktop/desktop_test.go 已冻结上限 5806 行，当前 $DT_LINES 行"
  GATE2_BAD=1
fi
if (( STAGE_NUM >= 4 )); then
  if [[ -e "desktop/overlay_darwin.m" ]]; then
    fail "M4 起必须彻底拆空并删除旧 desktop/overlay_darwin.m"
    GATE2_BAD=1
  fi
  for pair in "desktop/overlay_darwin.go:550" "desktop/overlay_windows.go:950"; do
    fp="${pair%%:*}"; lim="${pair##*:}"; lc="$(line_count "$fp")"
    if (( lc > lim )); then fail "M4 瘦身预算超标: $fp ($lc > $lim)"; GATE2_BAD=1; fi
  done
fi
if (( STAGE_NUM >= 5 )); then
  for pair in "desktop/physics.go:2750" "desktop/overlay_windows.go:950" "workshop/app.js:1350"; do
    fp="${pair%%:*}"; lim="${pair##*:}"; lc="$(line_count "$fp")"
    if (( lc > lim )); then fail "M5 瘦身预算超标: $fp ($lc > $lim)"; GATE2_BAD=1; fi
  done
fi
(( GATE2_BAD == 0 )) && pass "2/8 历史总测试冻结 ($DT_LINES/5806) 与阶段体量门禁通过"

# 3. 唯一客户端注册表门禁
GATE3_BAD=0
while IFS= read -r hit; do
  [[ -z "$hit" ]] && continue
  fail "发现绕过唯一客户端注册表的旧硬编码符号: $hit"
  GATE3_BAD=1
done < <(grep -rnE 'AGENT_DEFAULTS|ClientFilter|isAllowedWorkshopAppID|findInstalledClientAppPath' desktop workshop \
  --exclude-dir=embedded --exclude-dir=winres --exclude='*_test.go' --exclude='test-*.mjs' || true)
(( GATE3_BAD == 0 )) && pass "3/8 唯一客户端注册表门禁通过（零旧白名单/兜底表残留）"

# 4. 分阶段死符号禁回流门禁
GATE4_BAD=0
DEAD_PAT='gpuPremul|ClientFilter|AGENT_DEFAULTS'
(( STAGE_NUM >= 2 )) && DEAD_PAT="${DEAD_PAT}|speechClearAt"
while IFS= read -r hit; do
  [[ -z "$hit" ]] && continue
  fail "检测到已清理死符号回流 ($STAGE): $hit"
  GATE4_BAD=1
done < <(grep -rnE "$DEAD_PAT" desktop workshop --exclude-dir=winres --exclude='*_test.go' --exclude='test-*.mjs' || true)
if (( STAGE_NUM >= 4 )); then
  while IFS= read -r hit; do
    [[ -z "$hit" ]] && continue
    fail "M4 起除 desktop/darwin_internal.h 外禁止重复定义 typedef struct: $hit"
    GATE4_BAD=1
  done < <(grep -rn 'typedef struct' desktop/*.go desktop/*.m 2>/dev/null || true)
  while IFS= read -r hit; do
    [[ -z "$hit" ]] && continue
    fail "M4 起 Windows 控制宿主严禁使用 HWND_MESSAGE: $hit"
    GATE4_BAD=1
  done < <(grep -rn 'HWND_MESSAGE' desktop/*.go 2>/dev/null || true)
fi
if (( STAGE_NUM >= 5 )); then
  while IFS= read -r hit; do
    [[ -z "$hit" ]] && continue
    fail "M5 起禁止旧单选托盘标题 '切换猫咪' 回流至非测试源码: $hit"
    GATE4_BAD=1
  done < <(grep -rn '切换猫咪' desktop --include='*.go' --exclude='*_test.go' 2>/dev/null || true)
fi
(( GATE4_BAD == 0 )) && pass "4/8 分阶段死符号禁回流门禁通过 ($STAGE)"

# 5. macOS CGO .m 命名与首行 //go:build darwin 门禁
GATE5_BAD=0
shopt -s nullglob
for mf in desktop/*.m; do
  if [[ "$mf" != *_darwin.m ]]; then
    fail "Objective-C 源文件必须以 _darwin.m 结尾: $mf"; GATE5_BAD=1
  fi
  first_ln="$(head -n 1 "$mf" | tr -d '\r')"
  if [[ "$first_ln" != "//go:build darwin" ]]; then
    fail "$mf 首行必须为 '//go:build darwin'，当前为 '$first_ln'"; GATE5_BAD=1
  fi
done
shopt -u nullglob
(( GATE5_BAD == 0 )) && pass "5/8 macOS CGO 命名 (*_darwin.m) 与首行构建标签通过"

# 6. 单向非阻塞与零紫色视觉红线门禁
GATE6_BAD=0
shopt -s nullglob
for mf in desktop/*.m desktop/*.go; do
  if grep -q 'CABasicAnimation' "$mf" && grep -qE 'HUGE_VALF|INFINITY' "$mf"; then
    fail "$mf 含有耗电循环呼吸动画 (CABasicAnimation + HUGE_VALF/INFINITY)"; GATE6_BAD=1
  fi
done
shopt -u nullglob
if grep -rniE '#ff00ff|#8b5cf6|#a855f7|#7c3aed|#6366f1|#9333ea|#c026d3|#d946ef' \
  workshop/index.html workshop/styles.css workshop/app.js workshop/*-panel.js workshop/stage-probe.js >/dev/null 2>&1; then
  fail "工坊界面源码违反零紫色视觉红线"; GATE6_BAD=1
fi
(( GATE6_BAD == 0 )) && pass "6/8 零循环呼吸动画与零紫色视觉红线通过"

# 7. 禁止本次新增连续 > 8 行大段注释死代码
GATE7_BAD=0
if [[ -n "$BASE_REF" ]]; then
  COMMENT_STREAK_OUT="$(git diff -U0 "$BASE_REF" -- '*.go' '*.m' '*.h' '*.js' ':(exclude)desktop/embedded/*' | awk '
    /^\+\+\+ b\// { file = substr($0, 7); run = 0; next }
    /^@@/ { run = 0; next }
    /^\+[[:space:]]*\/\// { run++; if (run == 9) print file; next }
    /^\+/ { run = 0 }
  ')"
  if [[ -n "$COMMENT_STREAK_OUT" ]]; then
    fail "检测到新增连续 > 8 行大段注释块: $(echo "$COMMENT_STREAK_OUT" | tr '\n' ' ')"; GATE7_BAD=1
  fi
fi
(( GATE7_BAD == 0 )) && pass "7/8 新增变更无连续 > 8 行注释死代码块"

# 8. 安全边界门禁（零个人目录硬编码、零触碰真实猫包目录、零强杀进程）
GATE8_BAD=0
PAT_MAC_HOME="/""Users/[A-Za-z0-9_.-]+"
PAT_LIN_HOME="/""home/[A-Za-z0-9_.-]+"
PAT_WIN_HOME="[A-Za-z]:\\\\""Users\\\\[A-Za-z0-9_.-]+"
if grep -rnE "${PAT_MAC_HOME}|${PAT_LIN_HOME}|${PAT_WIN_HOME}" desktop scripts workshop \
  --exclude-dir=embedded --exclude-dir=winres >/dev/null 2>&1; then
  fail "发现本机个人用户目录硬编码路径"; GATE8_BAD=1
fi
if grep -rnE '(pkill|killall)[[:space:]].*(MeowPet|meow-pet)' desktop scripts --exclude=check-antislop.sh >/dev/null 2>&1; then
  fail "禁止在脚本或源码中强杀运行中的 MeowPet 进程"; GATE8_BAD=1
fi
if grep -rnE '(rm|mv|cp|mkdir|touch|>)[[:space:]].*(\~|\$HOME)/\.meow-pet/packs' scripts --exclude=check-antislop.sh >/dev/null 2>&1; then
  fail "脚本严禁直接修改或删除用户真实猫包目录"; GATE8_BAD=1
fi
(( GATE8_BAD == 0 )) && pass "8/8 安全边界门禁通过"

if (( FAILURES > 0 )); then
  echo "[check-antislop] 阶段 $STAGE 检查未通过（共 $FAILURES 项失败）" >&2
  exit 1
fi
echo "[check-antislop] 阶段 $STAGE 全部 8 条防劣化硬门禁 100% 通过"
