#!/usr/bin/env bash
# MeowPet 防劣化门禁 2.0（支持 --stage W1|W2|W3|W4 与 --strict，默认 W4 严格模式；兼容旧 M0..M5 参数）
set -euo pipefail

export PATH="$PATH:/opt/homebrew/bin:/usr/local/go/bin:/usr/local/bin"

STAGE="W4"
STRICT=1
while [[ $# -gt 0 ]]; do
  case "$1" in
    --stage) STAGE="${2:-}"; shift 2 ;;
    --stage=*) STAGE="${1#*=}"; shift ;;
    --strict) STRICT=1; shift ;;
    *)
      echo "[check-antislop] 未知参数: $1（用法: bash scripts/check-antislop.sh [--stage W1|W2|W3|W4] [--strict]）" >&2
      exit 2
      ;;
  esac
done

case "$STAGE" in
  W1|M0|M1|M2|M3) WAVE="W1" ;;
  W2|M4) WAVE="W2" ;;
  W3|M5) WAVE="W3" ;;
  W4) WAVE="W4" ;;
  *)
    echo "[check-antislop] 非法阶段 '$STAGE'，仅支持 W1|W2|W3|W4（或兼容 M0..M5）" >&2
    exit 2
    ;;
esac

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

FAILURES=0
WARNINGS=0
fail() { echo "❌ [Gate] $1" >&2; FAILURES=$((FAILURES + 1)); }
warn() { echo "⚠️ [Gate] $1" >&2; WARNINGS=$((WARNINGS + 1)); }
pass() { echo "✅ [Gate] $1"; }
line_count() { wc -l < "$1" | tr -d ' '; }

HEAD_SHA="$(git rev-parse HEAD 2>/dev/null || true)"
BASE_REF=""
if git rev-parse --verify main >/dev/null 2>&1; then
  BASE_REF="$(git merge-base HEAD main 2>/dev/null || true)"
fi
if [[ -z "$BASE_REF" || "$BASE_REF" == "$HEAD_SHA" ]]; then
  if git rev-parse --verify HEAD~1 >/dev/null 2>&1; then
    BASE_REF="$(git rev-parse HEAD~1)"
  fi
fi

# 1/8 格式规范与反压行门禁
GATE1_BAD=0
if command -v gofmt >/dev/null 2>&1; then
  UNFORMATTED="$(gofmt -l desktop 2>/dev/null | tr -d '\r' | grep -vE '^desktop/(embedded|winres)/' || true)"
  if [[ -n "$UNFORMATTED" ]]; then
    fail "1/8 gofmt -l desktop 非空（请先格式化）: $(echo "$UNFORMATTED" | tr '\n' ' ')"
    GATE1_BAD=1
  fi
else
  fail "1/8 未找到 gofmt，无法校验 Go 代码格式规范"
  GATE1_BAD=1
fi

while IFS= read -r hit; do
  [[ -z "$hit" ]] && continue
  fail "1/8 desktop/ 严禁出现泛型三元伪函数 iff: $hit"
  GATE1_BAD=1
done < <(grep -rnE 'func[[:space:]]+iff\[|\biff\(' desktop --exclude-dir=embedded --exclude-dir=winres || true)

CRAM_OUT="$(node - << 'EOF'
const fs = require('node:fs');
const path = require('node:path');

function stripStringsAndComments(files, { checkMultiSemi = false, maxCols = 180 } = {}) {
  const issues = [];
  for (const file of files) {
    const raw = fs.readFileSync(file, 'utf8').replace(/\r\n/g, '\n');
    const lines = raw.split('\n');
    let inBlockComment = false;
    let inRawBacktick = false;

    for (let li = 0; li < lines.length; li++) {
      const line = lines[li];
      let codeOnly = '';
      let semiCount = 0;
      let parenDepth = 0;
      let i = 0;

      while (i < line.length) {
        const ch = line[i];
        const next = line[i + 1] || '';
        if (inBlockComment) {
          if (ch === '*' && next === '/') {
            inBlockComment = false;
            i += 2;
          } else {
            i += 1;
          }
          continue;
        }
        if (inRawBacktick) {
          if (ch === '`') inRawBacktick = false;
          i += 1;
          continue;
        }
        if (ch === '/' && next === '*') {
          inBlockComment = true;
          i += 2;
          continue;
        }
        if (ch === '/' && next === '/') {
          break;
        }
        if (ch === '`' && file.endsWith('.go')) {
          inRawBacktick = true;
          codeOnly += '""';
          i += 1;
          continue;
        }
        if (ch === '"' || ch === "'") {
          const quote = ch;
          codeOnly += quote + quote;
          i += 1;
          while (i < line.length) {
            if (line[i] === '\\') {
              i += 2;
              continue;
            }
            if (line[i] === quote) {
              i += 1;
              break;
            }
            i += 1;
          }
          continue;
        }
        if (ch === '(') parenDepth += 1;
        else if (ch === ')' && parenDepth > 0) parenDepth -= 1;
        else if (ch === ';' && parenDepth === 0) semiCount += 1;
        codeOnly += ch;
        i += 1;
      }

      const trimmedCode = codeOnly.trim();
      if (!trimmedCode) continue;

      if (checkMultiSemi && semiCount >= 2 && !/\bfor\s*\(/.test(trimmedCode)) {
        issues.push(`SEMI:${file}:${li + 1}:${line.trim().slice(0, 120)}`);
      }

      const expandedCols = codeOnly.replace(/\t/g, '    ').trimEnd().length;
      if (expandedCols > maxCols) {
        issues.push(`COLS:${file}:${li + 1}:${expandedCols} 列 (> ${maxCols})`);
      }
    }
  }
  return issues;
}

const deskEntries = fs.existsSync('desktop') ? fs.readdirSync('desktop') : [];
const mFiles = deskEntries.filter((f) => f.endsWith('.m')).sort().map((f) => path.join('desktop', f));
const goProdFiles = deskEntries
  .filter((f) => f.endsWith('.go') && !f.endsWith('_test.go'))
  .sort()
  .map((f) => path.join('desktop', f));

const out = [
  ...stripStringsAndComments(mFiles, { checkMultiSemi: true, maxCols: 180 }),
  ...stripStringsAndComments(goProdFiles, { checkMultiSemi: false, maxCols: 180 }),
];
if (out.length > 0) console.log(out.join('\n'));
EOF
)"
if [[ -n "$CRAM_OUT" ]]; then
  while IFS= read -r item; do
    [[ -z "$item" ]] && continue
    if [[ "$item" == SEMI:* ]]; then
      fail "1/8 Objective-C 严禁同行分号压多语句: ${item#SEMI:}"
    else
      fail "1/8 非字符串/非注释代码行超过 180 列: ${item#COLS:}"
    fi
    GATE1_BAD=1
  done <<< "$CRAM_OUT"
fi
(( GATE1_BAD == 0 )) && pass "1/8 格式规范与反压行门禁通过（gofmt 洁净、零 iff、零 .m 同行多语句、零 >180 列压行）"

# 2/8 生产总代码量预算红线、测试三域拆分与 W4 架构收口不变量门禁
GATE2_BAD=0
shopt -s nullglob
DESK_PROD_LINES=0
DESK_PROD_BYTES=0
for f in desktop/*.go desktop/*.m desktop/*.h; do
  [[ "$f" == *_test.go ]] && continue
  DESK_PROD_LINES=$((DESK_PROD_LINES + $(line_count "$f")))
  DESK_PROD_BYTES=$((DESK_PROD_BYTES + $(tr -d '\r' < "$f" | wc -c | tr -d ' ')))
done
WS_PROD_LINES=0
for f in workshop/*.js workshop/*.html workshop/*.css; do
  base="$(basename "$f")"
  [[ "$base" == *test* || "$base" == *.spec.* ]] && continue
  WS_PROD_LINES=$((WS_PROD_LINES + $(line_count "$f")))
done
shopt -u nullglob

case "$WAVE" in
  W1) DESK_LINE_MAX=23650; DESK_BYTE_MAX=705000; WS_LINE_MAX=5800 ;;
  W2) DESK_LINE_MAX=23800; DESK_BYTE_MAX=712000; WS_LINE_MAX=5200 ;;
  W3) DESK_LINE_MAX=21000; DESK_BYTE_MAX=635000; WS_LINE_MAX=5200 ;;
  W4) DESK_LINE_MAX=20000; DESK_BYTE_MAX=600000; WS_LINE_MAX=5000 ;;
esac

if (( DESK_PROD_LINES > DESK_LINE_MAX )); then
  fail "2/8 桌面端生产代码超出预算红线 ($WAVE): ${DESK_PROD_LINES} > ${DESK_LINE_MAX} 行"
  GATE2_BAD=1
fi
if (( DESK_PROD_BYTES > DESK_BYTE_MAX )); then
  fail "2/8 桌面端生产代码体积超出预算红线 ($WAVE): ${DESK_PROD_BYTES} > ${DESK_BYTE_MAX} 字节"
  GATE2_BAD=1
fi
if (( WS_PROD_LINES > WS_LINE_MAX )); then
  fail "2/8 工坊前端生产代码超出预算红线 ($WAVE): ${WS_PROD_LINES} > ${WS_LINE_MAX} 行"
  GATE2_BAD=1
fi

SPLIT_TEST_MAX=2800
SPLIT_TEST_FILES=(
  "desktop/pack_compiler_test.go"
  "desktop/stage_physics_test.go"
  "desktop/companion_bus_test.go"
)
DT_SUMMARY=""

check_split_test_domains() {
  local parts=()
  local tf tf_base tf_lines
  for tf in "${SPLIT_TEST_FILES[@]}"; do
    tf_base="$(basename "$tf")"
    if [[ ! -f "$tf" ]]; then
      fail "2/8 缺少三域拆分测试文件 ($WAVE): ${tf}"
      GATE2_BAD=1
      parts+=("${tf_base}=缺失")
    else
      tf_lines="$(line_count "$tf")"
      parts+=("${tf_base}=${tf_lines}/${SPLIT_TEST_MAX}行")
      if (( tf_lines > SPLIT_TEST_MAX )); then
        fail "2/8 三域测试文件 ${tf} 超出单文件上限: ${tf_lines} > ${SPLIT_TEST_MAX} 行"
        GATE2_BAD=1
      fi
    fi
  done
  local IFS=','
  DT_SUMMARY="三域单测(${parts[*]})"
}

if [[ "$WAVE" == "W4" ]]; then
  if [[ -e "desktop/desktop_test.go" ]]; then
    fail "2/8 W4 必须完成 desktop/desktop_test.go 三域拆分并删除原巨石文件"
    GATE2_BAD=1
  fi
  check_split_test_domains

  DAHEI_PACK_ERR="$(node - << 'EOF'
const fs = require('node:fs');
const p = 'assets/templates/dahei/pack.json';
if (!fs.existsSync(p)) {
  console.log('缺少 assets/templates/dahei/pack.json');
  process.exit(0);
}
let pack;
try {
  pack = JSON.parse(fs.readFileSync(p, 'utf8'));
} catch (err) {
  console.log(`assets/templates/dahei/pack.json JSON 解析失败: ${err.message}`);
  process.exit(0);
}
const variants = Array.isArray(pack.variants) ? pack.variants : [];
const v = variants.find((item) => item && item.id === 'dahei') || variants[0];
if (!v) {
  console.log('assets/templates/dahei/pack.json 缺少 dahei 角色变体定义');
  process.exit(0);
}
const errs = [];
if (typeof v.poseSchema !== 'number' || v.poseSchema < 2) {
  errs.push(`poseSchema 必须 >= 2（当前为 ${JSON.stringify(v.poseSchema)}）`);
}
if (!Array.isArray(v.providedPoses) || v.providedPoses.length < 40) {
  const len = Array.isArray(v.providedPoses) ? v.providedPoses.length : '非数组';
  errs.push(`providedPoses 必须为长度 >= 40 的数组（当前长度: ${len}）`);
}
if (errs.length > 0) console.log(errs.join('；'));
EOF
)"
  if [[ -n "$DAHEI_PACK_ERR" ]]; then
    fail "2/8 W4 内置模板契约不满足 (assets/templates/dahei/pack.json): ${DAHEI_PACK_ERR}"
    GATE2_BAD=1
  fi

  while IFS= read -r hit; do
    [[ -z "$hit" ]] && continue
    fail "2/8 W4 desktop/ 生产源码严禁残留已淘汰符号 (composeCodex8x11Sheet/cellsHaveVisualDiff): $hit"
    GATE2_BAD=1
  done < <(grep -rnIE '\b(composeCodex8x11Sheet|cellsHaveVisualDiff)\b' desktop \
    --exclude-dir=embedded --exclude-dir=winres --exclude='*_test.go' || true)
else
  if [[ -f "desktop/desktop_test.go" ]]; then
    DT_LINES="$(line_count "desktop/desktop_test.go")"
    DT_SUMMARY="desktop_test=${DT_LINES}/5806行"
    if (( DT_LINES > 5806 )); then
      fail "2/8 desktop/desktop_test.go 超出冻结上限: ${DT_LINES} > 5806 行"
      GATE2_BAD=1
    fi
  else
    check_split_test_domains
  fi
fi

if (( GATE2_BAD == 0 )); then
  pass "2/8 生产总代码量预算通过 ($WAVE: desktop=${DESK_PROD_LINES}/${DESK_LINE_MAX}行·${DESK_PROD_BYTES}/${DESK_BYTE_MAX}B，workshop=${WS_PROD_LINES}/${WS_LINE_MAX}行，${DT_SUMMARY})"
else
  echo "ℹ️ [Gate] 2/8 当前代码量明细：desktop=${DESK_PROD_LINES}/${DESK_LINE_MAX}行(${DESK_PROD_BYTES}/${DESK_BYTE_MAX}B)，workshop=${WS_PROD_LINES}/${WS_LINE_MAX}行，${DT_SUMMARY}" >&2
fi

# 3/8 孤儿 HTTP 路由门禁
GATE3_BAD=0
ORPHAN_ROUTES="$(node - << 'EOF'
const fs = require('node:fs');
const path = require('node:path');

const routeFiles = ['desktop/bridge.go', 'desktop/workshop_api.go'].filter((f) => fs.existsSync(f));
// 外部契约白名单：健康检查、外部钩子事件上报、整表导入接口、外部优雅退出与伴读提醒关闭控制
const whitelist = new Set(['/api/health', '/api/event', '/api/workshop/import', '/api/quit', '/api/companion/dismiss']);
const routes = new Set();

for (const rf of routeFiles) {
  const txt = fs.readFileSync(rf, 'utf8');
  const re = /"(\/api\/[A-Za-z0-9_/-]+)"/g;
  let m;
  while ((m = re.exec(txt)) !== null) {
    const route = m[1];
    if (route.endsWith('/')) continue;
    routes.add(route);
  }
}

const callerSources = [];
if (fs.existsSync('desktop/mcp_server.go')) {
  callerSources.push(fs.readFileSync('desktop/mcp_server.go', 'utf8'));
}
if (fs.existsSync('workshop')) {
  for (const name of fs.readdirSync('workshop')) {
    if (!name.endsWith('.js') || name.includes('test') || name.includes('.spec.')) continue;
    callerSources.push(fs.readFileSync(path.join('workshop', name), 'utf8'));
  }
}
const combinedCallers = callerSources.join('\n');

const orphans = [];
for (const route of [...routes].sort()) {
  if (whitelist.has(route)) continue;
  const escaped = route.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  const callRe = new RegExp(`['"\`]${escaped}(?:['"\`?]|$)`);
  if (!callRe.test(combinedCallers)) {
    orphans.push(route);
  }
}
if (orphans.length > 0) console.log(orphans.join('\n'));
EOF
)"
if [[ -n "$ORPHAN_ROUTES" ]]; then
  while IFS= read -r r; do
    [[ -z "$r" ]] && continue
    fail "3/8 发现零调用孤儿 HTTP 路由: ${r}（未在 workshop/*.js 或 desktop/mcp_server.go 中使用）"
    GATE3_BAD=1
  done <<< "$ORPHAN_ROUTES"
fi
(( GATE3_BAD == 0 )) && pass "3/8 孤儿 HTTP 路由门禁通过（所有非白名单 /api/* 路由均有真实调用）"

# 4/8 客户端注册表唯一源门禁
GATE4_BAD=0
while IFS= read -r hit; do
  [[ -z "$hit" ]] && continue
  fail "4/8 发现绕过唯一客户端注册表的已废弃符号: $hit"
  GATE4_BAD=1
done < <(grep -rnE 'AGENT_DEFAULTS|ClientFilter|isAllowedWorkshopAppID|findInstalledClientAppPath' desktop workshop \
  --exclude-dir=embedded --exclude-dir=winres --exclude='*_test.go' --exclude='*test*' || true)

PRIVATE_HOST_RE='com\.google\.antigravity|com\.todesktop\.230313mzl4w4u92|com\.cursor\.Cursor|com\.anthropic\.claudefordesktop|com\.openai\.codex|com\.microsoft\.VSCode|Antigravity\.exe|Cursor\.exe|Claude\.exe|Codex\.exe|Windsurf\.exe'
while IFS= read -r hit; do
  [[ -z "$hit" ]] && continue
  if [[ "$WAVE" == "W3" || "$WAVE" == "W4" || "$STRICT" -eq 1 ]]; then
    fail "4/8 除 desktop/agent_registry.go 外严禁私建宿主包名/进程名映射表 ($WAVE/strict): $hit"
    GATE4_BAD=1
  else
    warn "4/8 检测到 desktop/agent_registry.go 之外的宿主包名/进程名私表（$WAVE 告警，W3/--strict 将硬阻断）: $hit"
  fi
done < <(grep -rnE "$PRIVATE_HOST_RE" desktop workshop \
  --exclude-dir=embedded --exclude-dir=winres --exclude='agent_registry.go' --exclude='*_test.go' --exclude='*test*' || true)
(( GATE4_BAD == 0 )) && pass "4/8 客户端注册表唯一源门禁通过（stage=${WAVE}, strict=${STRICT}）"

# 5/8 macOS CGO 命名与构建标签门禁
GATE5_BAD=0
shopt -s nullglob
for mf in desktop/*.m; do
  if [[ "$mf" != *_darwin.m ]]; then
    fail "5/8 Objective-C 源文件必须以 _darwin.m 结尾: $mf"
    GATE5_BAD=1
  fi
  first_ln="$(head -n 1 "$mf" | tr -d '\r')"
  if [[ "$first_ln" != "//go:build darwin" ]]; then
    fail "5/8 $mf 首行必须为 '//go:build darwin'，当前为 '$first_ln'"
    GATE5_BAD=1
  fi
done
shopt -u nullglob
(( GATE5_BAD == 0 )) && pass "5/8 macOS CGO 命名 (*_darwin.m) 与首行构建标签门禁通过"

# 6/8 零无限呼吸动画 + 升级版工坊零紫色门禁
GATE6_BAD=0
shopt -s nullglob
for mf in desktop/*.m desktop/*.go; do
  if grep -q 'CABasicAnimation' "$mf" && grep -qE 'HUGE_VALF|INFINITY' "$mf"; then
    fail "6/8 $mf 含有耗电无限呼吸动画 (CABasicAnimation + HUGE_VALF/INFINITY)"
    GATE6_BAD=1
  fi
done
shopt -u nullglob

PURPLE_HITS="$(node - << 'EOF'
const fs = require('node:fs');
const path = require('node:path');

const uiFiles = fs.existsSync('workshop')
  ? fs.readdirSync('workshop', { withFileTypes: true })
      .filter((ent) => {
        if (!ent.isFile()) return false;
        const f = ent.name;
        const low = f.toLowerCase();
        if (f === 'prompt-kit.js' || low.includes('test') || low.includes('.spec.')) return false;
        return f === 'styles.css' || f === 'index.html' || f.endsWith('.js');
      })
      .map((ent) => path.join('workshop', ent.name))
      .sort()
  : [];

const hexOrWordRe = /#(?:ff00ff|8b5cf6|a855f7|7c3aed|6366f1|9333ea|c026d3|d946ef)\b|\b(?:purple|violet|magenta)\b/i;
const hits = [];

for (const file of uiFiles) {
  let content = fs.readFileSync(file, 'utf8');
  if (file.endsWith('.html')) {
    content = content.replace(/<!--[\s\S]*?-->/g, (m) => m.replace(/[^\n]/g, ' '));
  } else {
    content = content.replace(/\/\*[\s\S]*?\*\//g, (m) => m.replace(/[^\n]/g, ' '));
    content = content.replace(/\/\/[^\n]*/g, '');
  }
  const lines = content.split(/\r?\n/);
  lines.forEach((ln, idx) => {
    const m = ln.match(hexOrWordRe);
    if (m) hits.push(`${file}:${idx + 1}:${m[0]}`);
  });
}
if (hits.length > 0) console.log(hits.join('\n'));
EOF
)"
if [[ -n "$PURPLE_HITS" ]]; then
  while IFS= read -r hit; do
    [[ -z "$hit" ]] && continue
    fail "6/8 工坊界面违反升级版零紫色门禁（含紫色十六进制或 purple/violet/magenta）: $hit"
    GATE6_BAD=1
  done <<< "$PURPLE_HITS"
fi
(( GATE6_BAD == 0 )) && pass "6/8 零无限呼吸动画与升级版工坊零紫色门禁通过"

# 7/8 嵌入包纯净度门禁
GATE7_BAD=0
if [[ ! -f "scripts/prepare-desktop-embed.mjs" ]] || ! grep -q 'test-workshop\.mjs' scripts/prepare-desktop-embed.mjs; then
  fail "7/8 scripts/prepare-desktop-embed.mjs 必须显式排除 test-workshop.mjs"
  GATE7_BAD=1
fi
if [[ -d "desktop/embedded" ]]; then
  POLLUTED_EMBED="$(node - << 'EOF'
const fs = require('node:fs');
const path = require('node:path');

const bad = [];
function walk(dir) {
  for (const ent of fs.readdirSync(dir, { withFileTypes: true })) {
    if (ent.name === '.gitkeep') continue;
    const full = path.join(dir, ent.name);
    const low = ent.name.toLowerCase();
    if (low.includes('test') || low.includes('.spec.') || low.endsWith('.md')) {
      bad.push(full);
    }
    if (ent.isDirectory()) walk(full);
  }
}
walk('desktop/embedded');
if (bad.length > 0) console.log(bad.join('\n'));
EOF
)"
  if [[ -n "$POLLUTED_EMBED" ]]; then
    while IFS= read -r bf; do
      [[ -z "$bf" ]] && continue
      fail "7/8 desktop/embedded/ 内嵌目录混入测试或文档文件: $bf"
      GATE7_BAD=1
    done <<< "$POLLUTED_EMBED"
  fi
fi
(( GATE7_BAD == 0 )) && pass "7/8 嵌入包纯净度门禁通过（零 *test* / *.spec.* / *.md 混入）"

# 8/8 隐私与宿主安全底线门禁（覆盖 desktop scripts workshop adapters tests）
GATE8_BAD=0
SAFETY_HITS="$(node - << 'EOF'
const fs = require('node:fs');
const path = require('node:path');

const roots = ['desktop', 'scripts', 'workshop', 'adapters', 'tests', '.github'];
const skipDirs = new Set(['embedded', 'winres', 'node_modules', '.git']);
const textExtRe = /\.(go|m|h|js|mjs|cjs|ts|html|css|sh|ps1|json|md|yml|yaml|toml|txt)$/i;

const macHomeRe = new RegExp('/' + 'Users/[A-Za-z0-9_.-]+');
const linHomeRe = new RegExp('/' + 'home/[A-Za-z0-9_.-]+');
const winHomeRe = new RegExp('[A-Za-z]:\\\\' + 'Users\\\\[A-Za-z0-9_.-]+');
const killRe = /\b(?:killall|pkill)\b/;
const packsTouchCodeRe = /(?:~|\$HOME|%USERPROFILE%)[/\\]\.meow-pet[/\\]packs\b/;
const packsMutateScriptRe = /\b(?:rm|mv|cp|mkdir|touch|rsync|ln)\b[^\n]*(?:~|\$HOME|%USERPROFILE%)[/\\]\.meow-pet[/\\]packs\b|>\s*(?:~|\$HOME|%USERPROFILE%)[/\\]\.meow-pet[/\\]packs\b/;

const violations = [];

function walk(dir) {
  if (!fs.existsSync(dir)) return;
  for (const ent of fs.readdirSync(dir, { withFileTypes: true })) {
    if (skipDirs.has(ent.name)) continue;
    const rel = path.join(dir, ent.name).replace(/\\/g, '/');
    if (ent.isDirectory()) {
      walk(rel);
      continue;
    }
    if (!ent.isFile() || !textExtRe.test(ent.name)) continue;
    if (rel === 'scripts/check-antislop.sh') continue;

    const lines = fs.readFileSync(rel, 'utf8').split(/\r?\n/);
    const isPrivacyRegexTest = rel === 'tests/privacy-and-packs.test.mjs';
    const isDocMarkdown = rel.endsWith('.md');
    const isPackagerReadmeLine = rel === 'scripts/package-macos.sh';

    lines.forEach((ln, idx) => {
      const lineNo = idx + 1;
      if (!isPrivacyRegexTest && (macHomeRe.test(ln) || linHomeRe.test(ln) || winHomeRe.test(ln))) {
        violations.push(`硬编码个人用户目录路径 -> ${rel}:${lineNo}`);
      }
      if (!isDocMarkdown && killRe.test(ln)) {
        violations.push(`禁止使用 killall/pkill 强杀宿主或应用进程 -> ${rel}:${lineNo}`);
      }
      if (!isDocMarkdown) {
        if (isPackagerReadmeLine) {
          if (packsMutateScriptRe.test(ln)) {
            violations.push(`脚本严禁直触或改写用户真实猫包目录 ~/.meow-pet/packs -> ${rel}:${lineNo}`);
          }
        } else if (packsTouchCodeRe.test(ln)) {
          violations.push(`源码/脚本/测试严禁直触 ~/.meow-pet/packs -> ${rel}:${lineNo}`);
        }
      }
    });
  }
}

for (const r of roots) walk(r);
if (violations.length > 0) console.log(violations.join('\n'));
EOF
)"
if [[ -n "$SAFETY_HITS" ]]; then
  while IFS= read -r v; do
    [[ -z "$v" ]] && continue
    fail "8/8 $v"
    GATE8_BAD=1
  done <<< "$SAFETY_HITS"
fi
(( GATE8_BAD == 0 )) && pass "8/8 隐私与宿主安全底线门禁通过（覆盖 desktop/scripts/workshop/adapters/tests）"

if (( FAILURES > 0 )); then
  echo "[check-antislop] 门禁 2.0 ($WAVE, strict=$STRICT) 未通过：${FAILURES} 项阻断，${WARNINGS} 项告警" >&2
  exit 1
fi
echo "[check-antislop] 门禁 2.0 ($WAVE, strict=$STRICT) 全部 8 项防劣化门禁通过（${WARNINGS} 项阶段告警）"
