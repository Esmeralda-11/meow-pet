// 仓库隐私防泄露门禁、内置「大黑」模板字节校验、8 客户端适配器收敛与双平台打包模板单测（零外部依赖）

import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import {
  decodePngRgba,
  measureAlphaBoundingBox,
  buildTightWindowsIconPng,
} from '../scripts/prepare-desktop-embed.mjs';
import {
  renderPackageReadme,
  buildWindowsPackageReadme,
} from '../scripts/stage-windows-package.mjs';

const REPO_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const DAHEI_DIR = path.join(REPO_ROOT, 'assets', 'templates', 'dahei');

function parseImageHeader(filePath) {
  const stat = fs.statSync(filePath);
  assert.equal(stat.isFile() && stat.size > 0, true, `图像为空或不存在: ${filePath}`);
  const fd = fs.openSync(filePath, 'r');
  let buf;
  try {
    buf = Buffer.alloc(Math.min(64, stat.size));
    fs.readSync(fd, buf, 0, buf.length, 0);
  } finally {
    fs.closeSync(fd);
  }

  if (buf.length >= 24 && buf[0] === 0x89 && buf.toString('ascii', 1, 4) === 'PNG' && buf.toString('ascii', 12, 16) === 'IHDR') {
    return { format: 'png', width: buf.readUInt32BE(16), height: buf.readUInt32BE(20) };
  }
  if (buf.length >= 25 && buf.toString('ascii', 0, 4) === 'RIFF' && buf.toString('ascii', 8, 12) === 'WEBP') {
    const chunk = buf.toString('ascii', 12, 16);
    if (chunk === 'VP8 ' && buf.length >= 30 && buf[23] === 0x9d && buf[24] === 0x01 && buf[25] === 0x2a) {
      return { format: 'webp', width: buf.readUInt16LE(26) & 0x3fff, height: buf.readUInt16LE(28) & 0x3fff };
    }
    if (chunk === 'VP8L' && buf[20] === 0x2f) {
      const [b0, b1, b2, b3] = [buf[21], buf[22], buf[23], buf[24]];
      return { format: 'webp', width: (b0 | ((b1 & 0x3f) << 8)) + 1, height: ((b1 >> 6) | (b2 << 2) | ((b3 & 0x0f) << 10)) + 1 };
    }
    if (chunk === 'VP8X' && buf.length >= 30) {
      return {
        format: 'webp',
        width: (buf[24] | (buf[25] << 8) | (buf[26] << 16)) + 1,
        height: (buf[27] | (buf[28] << 8) | (buf[29] << 16)) + 1,
      };
    }
  }
  throw new Error(`不支持或已损坏的 PNG/WebP 文件头: ${filePath}`);
}

function listRepoFiles() {
  const tracked = execFileSync('git', ['-c', 'core.quotepath=false', 'ls-files'], { cwd: REPO_ROOT, encoding: 'utf8' }).split('\n').filter(Boolean);
  const extra = execFileSync('git', ['-c', 'core.quotepath=false', 'ls-files', '--others', '--exclude-standard'], { cwd: REPO_ROOT, encoding: 'utf8' }).split('\n').filter(Boolean);
  return [...new Set([...tracked, ...extra])].filter((f) => fs.existsSync(path.join(REPO_ROOT, f)));
}

test('仓库隐私防泄露门禁：仅含内置 dahei 模板，零私有猫包、零历史衍生残留与已淘汰旧壳', () => {
  const allFiles = listRepoFiles();
  const assetFiles = allFiles.filter((f) => f.startsWith('assets/')).sort();
  assert.deepEqual(assetFiles, [
    'assets/brand/app-icon.png',
    'assets/brand/app-icon.svg',
    'assets/templates/dahei/pack.json',
    'assets/templates/dahei/spritesheet.webp',
    'assets/templates/dahei/thumbs/dahei.png',
  ]);

  const packJsonFiles = allFiles.filter((f) => path.basename(f) === 'pack.json');
  assert.deepEqual(packJsonFiles, ['assets/templates/dahei/pack.json']);

  assert.equal(allFiles.some((f) => f.startsWith('cli/') || f.startsWith('tools/')), false, '已淘汰的 cli/ 与 tools/ 目录必须彻底清理');
  assert.equal(allFiles.includes('scripts/install.sh'), false, 'scripts/install.sh 必须彻底清理');
  assert.equal(allFiles.includes('scripts/install.ps1'), false, 'scripts/install.ps1 必须彻底清理');
  assert.equal(allFiles.includes('adapters/antigravity/assets/logo.png'), false, '独立维护的 adapters/antigravity/assets/logo.png 必须清理');

  const forbiddenPathRe = /(?:^|\/)(?:local-packs|six-cats|my-cats|pet-0[1-9]|_backup_)(?:\/|$)/i;
  for (const rel of allFiles) {
    assert.equal(forbiddenPathRe.test(rel), false, `发现禁止跟踪的私有目录或资产路径: ${rel}`);
  }

  // 使用 Base64 解码构造禁用词表，确保测试文件自身也不出现任何历史衍生或猫娘明文词
  const inspirationTokens = ['aGFjaGltaQ==', 'Y29vcGFuaW9u'].map((b64) => Buffer.from(b64, 'base64').toString('utf8'));
  const strictForbiddenTokens = [
    'YWdwbC0z', 'YWdwbHYz', 'Z251IGFmZmVybw==', '54yr5aiY', 'Y2F0Z2lybA==', 'bmVrb21pbWk=',
  ].map((b64) => Buffer.from(b64, 'base64').toString('utf8'));
  const allForbiddenTokens = [...inspirationTokens, ...strictForbiddenTokens];
  const allowedReadmeInspirationRefs = [
    'aHd0Njc1MjE3L2hhY2hpbWktcGV0',
    'cGFsLWFpLWxhYi9jb29wYW5pb24=',
  ].map((b64) => Buffer.from(b64, 'base64').toString('utf8'));
  const readmeCreditsHeadings = {
    'README.md': '## 致谢与灵感来源',
    'README.en.md': '## Credits & Inspiration',
  };
  const textExtRe = /\.(?:mjs|js|cjs|ts|swift|go|m|h|json|jsonc|md|html|css|sh|ps1|yml|yaml|txt|tmpl|toml)$/i;

  for (const rel of allFiles) {
    if (!textExtRe.test(rel) || rel === 'tests/privacy-and-packs.test.mjs') continue;
    const content = fs.readFileSync(path.join(REPO_ROOT, rel), 'utf8');
    const normalized = content.replace(/\r\n/g, '\n');
    const lower = normalized.toLowerCase();

    for (const token of strictForbiddenTokens) {
      assert.equal(lower.includes(token), false, `文件 ${rel} 含有违禁残留标识 "${token}"`);
    }
    assert.equal(/\bpet-0[1-9]\b/i.test(normalized), false, `文件 ${rel} 含有私有角色槽位编号`);
    assert.equal(/\/Users\/[a-zA-Z0-9_.-]+/.test(normalized), false, `文件 ${rel} 含有本机个人用户目录路径`);
    assert.equal(/[A-Za-z]:\\Users\\[a-zA-Z0-9_.-]+/.test(normalized), false, `文件 ${rel} 含有 Windows 本机用户目录路径`);
    assert.equal(/\/home\/[a-zA-Z0-9_.-]+/.test(normalized), false, `文件 ${rel} 含有 Linux 本机用户目录路径`);

    if (Object.hasOwn(readmeCreditsHeadings, rel)) {
      const heading = readmeCreditsHeadings[rel];
      const headingMarker = `\n${heading}\n`;
      const idx = normalized.lastIndexOf(headingMarker);
      assert.equal(idx > 0, true, `${rel} 缺少末尾「${heading}」小节`);
      const beforeCredits = normalized.slice(0, idx).toLowerCase();
      const creditsSection = normalized.slice(idx + headingMarker.length);
      assert.equal(/\n##\s+/.test(creditsSection), false, `${rel}「${heading}」必须位于文档末尾`);

      for (const token of inspirationTokens) {
        assert.equal(beforeCredits.includes(token), false, `${rel} 正文（非致谢小节）含有违禁标识 "${token}"`);
      }
      let scrubbedCredits = creditsSection.toLowerCase();
      for (const ref of allowedReadmeInspirationRefs) {
        assert.equal(scrubbedCredits.includes(ref), true, `${rel} 致谢小节未提及灵感项目 "${ref}"`);
        scrubbedCredits = scrubbedCredits.split(ref).join('');
      }
      for (const token of inspirationTokens) {
        assert.equal(scrubbedCredits.includes(token), false, `${rel} 致谢小节含有超范围标识 "${token}"`);
      }
    } else {
      for (const token of allForbiddenTokens) {
        assert.equal(lower.includes(token), false, `文件 ${rel} 含有违禁残留标识 "${token}"`);
      }
    }
  }
});

test('内置模板 dahei 校验：pack.json 结构与 WebP/PNG 真实头字节尺寸精确匹配', () => {
  const packJsonPath = path.join(DAHEI_DIR, 'pack.json');
  const pack = JSON.parse(fs.readFileSync(packJsonPath, 'utf8'));
  assert.equal(pack.id, 'dahei');
  assert.equal(pack.type, 'sprite');
  assert.equal(pack.defaultVariant, 'dahei');
  assert.equal(Array.isArray(pack.variants) && pack.variants.length === 1, true);

  const v = pack.variants[0];
  assert.equal(v.id, 'dahei');
  assert.equal(v.layout, 'codex-v2-8x11');
  assert.equal(v.cols, 8);
  assert.equal(v.rows, 11);
  assert.equal(v.frameWidth, 192);
  assert.equal(v.frameHeight, 208);
  assert.equal(typeof v.poseSchema === 'number' && v.poseSchema >= 2, true, 'dahei 模板必须声明 poseSchema >= 2');
  assert.equal(Array.isArray(v.providedPoses) && v.providedPoses.length === 40, true, 'dahei 模板 providedPoses 必须为长度 40 的数组');
  assert.equal(new Set(v.providedPoses).size, 40, 'dahei 模板 providedPoses 不得包含重复动作键');
  for (const requiredPose of ['idle_open', 'idle_blink', 'walk_right_7', 'walk_left_7', 'jump_land', 'gaze_ul', 'yarn_3']) {
    assert.equal(v.providedPoses.includes(requiredPose), true, `dahei 模板 providedPoses 缺少关键动作键: ${requiredPose}`);
  }

  const spriteHdr = parseImageHeader(path.join(DAHEI_DIR, v.asset));
  assert.equal(spriteHdr.format, 'webp');
  assert.equal(spriteHdr.width, v.cols * v.frameWidth);
  assert.equal(spriteHdr.height, v.rows * v.frameHeight);
  assert.equal(spriteHdr.width, 1536);
  assert.equal(spriteHdr.height, 2288);

  const thumbHdr = parseImageHeader(path.join(DAHEI_DIR, v.thumb));
  assert.equal(thumbHdr.format, 'png');
  assert.equal(thumbHdr.width, 256);
  assert.equal(thumbHdr.height, 256);
});

test('Antigravity 插件清单统一与独立 logo.png 彻底清理校验', () => {
  const logoPath = path.join(REPO_ROOT, 'adapters', 'antigravity', 'assets', 'logo.png');
  const assetsDir = path.join(REPO_ROOT, 'adapters', 'antigravity', 'assets');
  assert.equal(fs.existsSync(logoPath), false, 'adapters/antigravity/assets/logo.png 必须已删除');
  assert.equal(fs.existsSync(assetsDir), false, '空的 adapters/antigravity/assets/ 目录应一并清理');

  const pluginPath = path.join(REPO_ROOT, 'adapters', 'antigravity', 'plugin.json');
  const plugin = JSON.parse(fs.readFileSync(pluginPath, 'utf8'));
  assert.equal('logo' in plugin, false, 'plugin.json 必须移除 logo 字段');
  assert.equal(plugin.name, 'meow-pet');
  assert.equal(plugin.displayName, 'MeowPet');
  const modelsGo = fs.readFileSync(path.join(REPO_ROOT, 'desktop', 'models.go'), 'utf8');
  const appVerMatch = modelsGo.match(/var\s+AppVersion\s*=\s*"([^"]+)"/);
  assert.ok(appVerMatch, 'desktop/models.go 必须声明 AppVersion');
  const expectedVersion = appVerMatch[1];
  assert.equal(plugin.version, expectedVersion, `plugin.json 版本号 (${plugin.version}) 必须与 desktop/models.go AppVersion (${expectedVersion}) 一致`);
  assert.equal(
    plugin.description,
    '在电脑桌角养一只陪你办公的小猫：支持传自家猫咪照片做成桌面伙伴，也能按需联动 AI 工作状态。'
  );
  assert.equal(plugin.mcpServers, './mcp_config.json');
  assert.equal(plugin.hooks, './hooks.json');
  assert.equal(Array.isArray(plugin.suggestedPrompts) && plugin.suggestedPrompts.length >= 3, true);
});

test('8 大 AI 客户端生态文档与 4 份宿主 SKILL.md 收敛及多猫编排 mode 参数校验', () => {
  const expectedClients = [
    'antigravity',
    'claude-code',
    'cursor',
    'opencode',
    'codex',
    'qoder',
    'workbuddy',
    'doubao',
  ];
  for (const cid of expectedClients) {
    const dir = path.join(REPO_ROOT, 'adapters', cid);
    assert.equal(fs.existsSync(dir) && fs.statSync(dir).isDirectory(), true, `缺少客户端目录 adapters/${cid}`);
    assert.equal(fs.existsSync(path.join(dir, 'README.md')), true, `缺少客户端说明文档 adapters/${cid}/README.md`);
  }
  assert.equal(fs.existsSync(path.join(REPO_ROOT, 'adapters', 'SHARED-SKILL.md')), true);
  assert.equal(fs.existsSync(path.join(REPO_ROOT, 'adapters', 'README.md')), true);
  assert.equal(fs.existsSync(path.join(REPO_ROOT, 'adapters', 'claude-code', 'settings-hooks.json')), true);
  assert.equal(fs.existsSync(path.join(REPO_ROOT, 'adapters', 'cursor', 'hooks.json')), true);
  assert.equal(fs.existsSync(path.join(REPO_ROOT, 'adapters', 'opencode', 'opencode.jsonc')), true);
  assert.equal(fs.existsSync(path.join(REPO_ROOT, 'adapters', 'opencode', 'AGENTS.md')), true);

  const hostSkillPaths = [
    'adapters/codex/SKILL.md',
    'adapters/doubao/SKILL.md',
    'adapters/qoder/SKILL.md',
    'adapters/workbuddy/SKILL.md',
  ];
  const allSkillPaths = [
    ...hostSkillPaths,
    'adapters/antigravity/skills/meow-pet/SKILL.md',
    'adapters/SHARED-SKILL.md',
  ];

  for (const rel of allSkillPaths) {
    const txt = fs.readFileSync(path.join(REPO_ROOT, rel), 'utf8');
    assert.equal(txt.includes('meow_pet_switch_cat'), true, `${rel} 必须说明多猫编排工具 meow_pet_switch_cat`);
    for (const modeVal of ['primary', 'add', 'replace']) {
      assert.equal(txt.includes(modeVal), true, `${rel} 必须涵盖多猫编排 mode 参数 "${modeVal}"`);
    }
    assert.equal(txt.includes('logo.png'), false, `${rel} 不得残留 logo.png 引用`);
  }

  const lineSets = hostSkillPaths.map((rel) => {
    const txt = fs.readFileSync(path.join(REPO_ROOT, rel), 'utf8');
    assert.equal(txt.includes('../SHARED-SKILL.md'), true, `${rel} 必须指向公共核心规范 ../SHARED-SKILL.md`);
    const meaningfulLines = txt
      .split(/\r?\n/)
      .map((s) => s.trim())
      .filter((s) => s.length >= 12 && s !== 'name: meow-pet');
    return { rel, set: new Set(meaningfulLines) };
  });

  for (let i = 0; i < lineSets.length; i++) {
    for (let j = i + 1; j < lineSets.length; j++) {
      const a = lineSets[i];
      const b = lineSets[j];
      let shared = 0;
      for (const ln of a.set) {
        if (b.set.has(ln)) shared++;
      }
      const jaccard = shared / Math.max(1, a.set.size + b.set.size - shared);
      assert.equal(
        jaccard < 0.25,
        true,
        `${a.rel} 与 ${b.rel} 重复行占比过高 (${(jaccard * 100).toFixed(1)}%)，未完成去重收敛`
      );
    }
  }

  for (const readmeRel of ['README.md', 'README.en.md']) {
    const doc = fs.readFileSync(path.join(REPO_ROOT, readmeRel), 'utf8');
    for (const kw of [
      'Antigravity',
      'Claude Code',
      'Cursor',
      'OpenCode',
      'Codex',
      'Qoder',
      'WorkBuddy',
      'scripts/package-windows.ps1',
      'go-winres',
      'Per-Monitor DPI v2',
    ]) {
      assert.equal(doc.includes(kw), true, `${readmeRel} 缺少关键说明项: ${kw}`);
    }
  }
  assert.equal(fs.readFileSync(path.join(REPO_ROOT, 'README.md'), 'utf8').includes('豆包'), true);
  assert.equal(fs.readFileSync(path.join(REPO_ROOT, 'README.en.md'), 'utf8').includes('Doubao'), true);
});

test('Windows 紧裁切图标有效占空比 (>= 90%) 与单一 README-CN.txt.tmpl 模板渲染校验', () => {
  const srcIconBuf = fs.readFileSync(path.join(REPO_ROOT, 'assets', 'brand', 'app-icon.png'));
  const tight = buildTightWindowsIconPng(srcIconBuf);
  assert.equal(tight.width, tight.height, '紧裁切 Windows 图标必须为正方形');
  assert.equal(tight.beforeRatio < 0.85, true, `原 macOS 图标有效主体占空比预期约 80%，实际 ${tight.beforeRatio}`);
  assert.equal(tight.afterRatio >= 0.90 && tight.afterRatio <= 0.96, true, `紧裁切后有效占空比须 >= 90% 且保留 3%~4% 留白，实际 ${tight.afterRatio}`);

  const winDecoded = decodePngRgba(tight.buffer);
  const bodyBox = measureAlphaBoundingBox(winDecoded.width, winDecoded.height, winDecoded.rgba, 64);
  const anyBox = measureAlphaBoundingBox(winDecoded.width, winDecoded.height, winDecoded.rgba, 1);
  assert.ok(bodyBox && bodyBox.dutyRatio >= 0.90, '紧裁切 PNG 实体像素占空比必须 >= 90%');
  assert.ok(anyBox && anyBox.dutyRatio >= 0.90, '紧裁切 PNG 非透明像素占空比必须 >= 90%');

  const winSrcOnDisk = path.join(REPO_ROOT, 'desktop', 'winres', 'app-icon-src.png');
  if (fs.existsSync(winSrcOnDisk)) {
    const diskDecoded = decodePngRgba(fs.readFileSync(winSrcOnDisk));
    assert.equal(diskDecoded.width, diskDecoded.height);
    const diskBox = measureAlphaBoundingBox(diskDecoded.width, diskDecoded.height, diskDecoded.rgba, 64);
    assert.ok(diskBox && diskBox.dutyRatio >= 0.90, '磁盘 desktop/winres/app-icon-src.png 有效占空比必须 >= 90%');
  }

  const tmplPath = path.join(REPO_ROOT, 'scripts', 'README-CN.txt.tmpl');
  const tmplRaw = fs.readFileSync(tmplPath, 'utf8');
  for (const ph of ['{{PLATFORM_HEADER}}', '{{INSTALL_STEPS}}', '{{UNLOCK_HOTKEY}}', '{{DATA_DIR}}', '{{APP_VERSION}}']) {
    assert.equal(tmplRaw.includes(ph), true, `scripts/README-CN.txt.tmpl 缺少占位符 ${ph}`);
  }
  assert.equal(tmplRaw.includes('.meow-pet/packs') || tmplRaw.includes('.meow-pet\\packs'), false);

  const winTxt = buildWindowsPackageReadme('2.0.0');
  assert.equal(winTxt.includes('Alt+Shift+W'), true);
  assert.equal(winTxt.includes('%USERPROFILE%\\.meow-pet\\'), true);
  assert.equal(/\{\{[A-Z0-9_]+\}\}/.test(winTxt), false);

  const macTxt = renderPackageReadme({
    templatePath: tmplPath,
    appVersion: '2.0.0',
    platformHeader: 'macOS 通用原生版 · 支持 Apple Silicon 与 Intel Mac',
    installSteps: '1. 拖入应用程序文件夹双击打开。',
    unlockHotkey: 'Option+Shift+W（⌥⇧W）',
    dataDir: '~/.meow-pet/',
    eol: '\n',
  });
  assert.equal(macTxt.includes('Option+Shift+W（⌥⇧W）'), true);
  assert.equal(macTxt.includes('~/.meow-pet/'), true);
  assert.equal(/\{\{[A-Z0-9_]+\}\}/.test(macTxt), false);

  const ps1Path = path.join(REPO_ROOT, 'scripts', 'package-windows.ps1');
  const releaseYml = fs.readFileSync(path.join(REPO_ROOT, '.github', 'workflows', 'release.yml'), 'utf8');
  assert.equal(fs.existsSync(ps1Path), true, '缺少独立 Windows 打包脚本 scripts/package-windows.ps1');
  assert.equal(releaseYml.includes('scripts/package-windows.ps1'), true, 'release.yml 必须改为调用 scripts/package-windows.ps1');
});
