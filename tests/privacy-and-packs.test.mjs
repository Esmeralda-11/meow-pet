// 仓库隐私防泄露门禁与内置「大黑」模板结构/图像头真实字节校验（零外部与 tools/ 依赖）

import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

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
  const textExtRe = /\.(?:mjs|js|cjs|ts|swift|go|json|md|html|css|sh|ps1|yml|yaml|txt|toml)$/i;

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
