// 仓库隐私防泄露门禁、内置「大黑」模板校验、pack-tool 与无损迁移脚本自动化测试

import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import zlib from 'node:zlib';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

import { parseImageHeader, validatePackDir, generateQaSheetHtml, importSpriteToPack } from '../tools/pack-tool.mjs';
import { migrateLocalPacks } from '../tools/migrate-local-packs.mjs';

const REPO_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const DAHEI_DIR = path.join(REPO_ROOT, 'assets', 'templates', 'dahei');

function crc32(buf) {
  let c = 0xffffffff;
  for (let i = 0; i < buf.length; i++) {
    c ^= buf[i];
    for (let k = 0; k < 8; k++) c = (c >>> 1) ^ (c & 1 ? 0xedb88320 : 0);
  }
  return (c ^ 0xffffffff) >>> 0;
}

function makeSolidPng(width, height, rgba = [90, 120, 220, 255]) {
  const pngChunk = (type, data) => {
    const t = Buffer.from(type, 'ascii');
    const len = Buffer.alloc(4); len.writeUInt32BE(data.length, 0);
    const crc = Buffer.alloc(4); crc.writeUInt32BE(crc32(Buffer.concat([t, data])), 0);
    return Buffer.concat([len, t, data, crc]);
  };
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(width, 0); ihdr.writeUInt32BE(height, 4);
  ihdr[8] = 8; ihdr[9] = 6;
  const rowLen = 1 + width * 4;
  const raw = Buffer.alloc(rowLen * height);
  for (let y = 0; y < height; y++) {
    const base = y * rowLen;
    raw[base] = 0;
    for (let x = 0; x < width; x++) {
      const o = base + 1 + x * 4;
      raw[o] = rgba[0]; raw[o + 1] = rgba[1]; raw[o + 2] = rgba[2]; raw[o + 3] = rgba[3];
    }
  }
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    pngChunk('IHDR', ihdr),
    pngChunk('IDAT', zlib.deflateSync(raw)),
    pngChunk('IEND', Buffer.alloc(0))
  ]);
}

function listRepoFiles() {
  const tracked = execFileSync('git', ['ls-files'], { cwd: REPO_ROOT, encoding: 'utf8' }).split('\n').filter(Boolean);
  const extra = execFileSync('git', ['ls-files', '--others', '--exclude-standard'], { cwd: REPO_ROOT, encoding: 'utf8' }).split('\n').filter(Boolean);
  return [...new Set([...tracked, ...extra])].filter((f) => fs.existsSync(path.join(REPO_ROOT, f)));
}

test('仓库隐私防泄露门禁：仅含内置 dahei 模板，零私有猫包与历史衍生残留', () => {
  const allFiles = listRepoFiles();
  const assetFiles = allFiles.filter((f) => f.startsWith('assets/')).sort();
  assert.deepEqual(assetFiles, [
    'assets/brand/app-icon.png',
    'assets/templates/dahei/pack.json',
    'assets/templates/dahei/spritesheet.webp',
    'assets/templates/dahei/thumbs/dahei.png'
  ]);

  const packJsonFiles = allFiles.filter((f) => path.basename(f) === 'pack.json');
  assert.deepEqual(packJsonFiles, ['assets/templates/dahei/pack.json']);

  const forbiddenPathRe = /(?:^|\/)(?:local-packs|six-cats|my-cats|pet-0[1-9]|_backup_)(?:\/|$)/i;
  for (const rel of allFiles) {
    assert.equal(forbiddenPathRe.test(rel), false, `发现禁止跟踪的私有目录或资产路径: ${rel}`);
  }

  // 使用 Base64 解码构造禁用词表，确保测试文件自身也不出现任何历史衍生或猫娘明文词
  const inspirationTokens = ['aGFjaGltaQ==', 'Y29vcGFuaW9u'].map((b64) => Buffer.from(b64, 'base64').toString('utf8'));
  const strictForbiddenTokens = [
    'YWdwbC0z', 'YWdwbHYz', 'Z251IGFmZmVybw==', '54yr5aiY', 'Y2F0Z2lybA==', 'bmVrb21pbWk='
  ].map((b64) => Buffer.from(b64, 'base64').toString('utf8'));
  const allForbiddenTokens = [...inspirationTokens, ...strictForbiddenTokens];
  const allowedReadmeInspirationRefs = [
    'aHd0Njc1MjE3L2hhY2hpbWktcGV0',
    'cGFsLWFpLWxhYi9jb29wYW5pb24='
  ].map((b64) => Buffer.from(b64, 'base64').toString('utf8'));
  const readmeCreditsHeading = '## 致谢与灵感来源';
  const textExtRe = /\.(?:mjs|js|cjs|ts|swift|go|json|md|html|css|sh|ps1|yml|yaml|txt)$/i;

  for (const rel of allFiles) {
    if (!textExtRe.test(rel) || rel === 'tests/privacy-and-packs.test.mjs') continue;
    const content = fs.readFileSync(path.join(REPO_ROOT, rel), 'utf8');
    const normalized = content.replace(/\r\n/g, '\n');
    const lower = normalized.toLowerCase();

    // 全局红线（含 README.md 在内零豁免）：协议污染词、猫娘相关词、私有角色槽位与个人目录路径
    for (const token of strictForbiddenTokens) {
      assert.equal(lower.includes(token), false, `文件 ${rel} 含有违禁残留标识 "${token}"`);
    }
    assert.equal(/\bpet-0[1-9]\b/i.test(normalized), false, `文件 ${rel} 含有私有角色槽位编号`);
    assert.equal(/\/Users\/[a-zA-Z0-9_.-]+/.test(normalized), false, `文件 ${rel} 含有本机个人用户目录路径`);

    if (rel === 'README.md') {
      const headingMarker = `\n${readmeCreditsHeading}\n`;
      const idx = normalized.lastIndexOf(headingMarker);
      assert.equal(idx > 0, true, 'README.md 缺少末尾「## 致谢与灵感来源」小节');
      const beforeCredits = normalized.slice(0, idx).toLowerCase();
      const creditsSection = normalized.slice(idx + headingMarker.length);
      assert.equal(/\n##\s+/.test(creditsSection), false, 'README.md「## 致谢与灵感来源」必须位于文档末尾');

      for (const token of inspirationTokens) {
        assert.equal(beforeCredits.includes(token), false, `README.md 正文（非致谢小节）含有违禁标识 "${token}"`);
      }
      let scrubbedCredits = creditsSection.toLowerCase();
      for (const ref of allowedReadmeInspirationRefs) {
        assert.equal(scrubbedCredits.includes(ref), true, `README.md 致谢小节未提及灵感项目 "${ref}"`);
        scrubbedCredits = scrubbedCredits.split(ref).join('');
      }
      for (const token of inspirationTokens) {
        assert.equal(scrubbedCredits.includes(token), false, `README.md 致谢小节含有超范围标识 "${token}"`);
      }
    } else {
      for (const token of allForbiddenTokens) {
        assert.equal(lower.includes(token), false, `文件 ${rel} 含有违禁残留标识 "${token}"`);
      }
    }
  }
});

test('内置模板 dahei 校验：pack.json 结构与 WebP/PNG 真实头字节尺寸精确匹配', () => {
  const res = validatePackDir(DAHEI_DIR);
  assert.equal(res.ok, true, `dahei 校验报错: ${res.errors.join('; ')}`);
  assert.equal(res.packId, 'dahei');
  assert.equal(res.variantCount, 1);

  const spriteHdr = parseImageHeader(path.join(DAHEI_DIR, 'spritesheet.webp'));
  assert.equal(spriteHdr.format, 'webp');
  assert.equal(spriteHdr.width, 1536);
  assert.equal(spriteHdr.height, 2288);

  const thumbHdr = parseImageHeader(path.join(DAHEI_DIR, 'thumbs', 'dahei.png'));
  assert.equal(thumbHdr.format, 'png');
  assert.equal(thumbHdr.width, 256);
  assert.equal(thumbHdr.height, 256);
});

test('pack-tool 功能自检：离线 QA 验收单生成、CLI 导入与错误尺寸拦截', () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'meow-packtool-test-'));
  try {
    const qaHtmlPath = path.join(tmpDir, 'dahei-qa.html');
    const qaOut = generateQaSheetHtml(DAHEI_DIR, qaHtmlPath);
    assert.equal(qaOut.validation.ok, true);
    const html = fs.readFileSync(qaHtmlPath, 'utf8');
    assert.match(html, /data:image\/webp;base64,/);
    assert.match(html, /data:image\/png;base64,/);

    const cliOut = execFileSync(process.execPath, [path.join(REPO_ROOT, 'tools', 'pack-tool.mjs'), 'validate', DAHEI_DIR, '--json'], { encoding: 'utf8' });
    assert.equal(JSON.parse(cliOut).ok, true);

    const sheet4x3 = path.join(tmpDir, 'sample-4x3.png');
    fs.writeFileSync(sheet4x3, makeSolidPng(768, 624));
    const fakeHome = path.join(tmpDir, 'home');
    const imp = importSpriteToPack({ image: sheet4x3, name: '测试样板猫', layout: 'auto', pack: 'demo-pack', cutout: true, home: fakeHome });
    assert.equal(imp.ok, true);
    assert.equal(imp.layout, 'compact-4x3');
    assert.equal(validatePackDir(imp.packDir).ok, true);

    assert.throws(() => importSpriteToPack({ image: sheet4x3, name: '禁止覆盖', pack: 'dahei', home: fakeHome }), /dahei/);

    fs.writeFileSync(path.join(imp.packDir, imp.variantId, 'spritesheet.png'), makeSolidPng(200, 200));
    const broken = validatePackDir(imp.packDir);
    assert.equal(broken.ok, false);
    assert.match(broken.errors.join(' '), /不匹配/);
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

test('migrate-local-packs 无损迁移：跳过冗余备份与 pet-10，逐文件字节校验且源目录零改动', () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'meow-migrate-test-'));
  try {
    const srcDir = path.join(tmpDir, 'source-pack');
    const dstDir = path.join(tmpDir, 'dest-home', 'packs', 'my-cats');
    fs.mkdirSync(path.join(srcDir, 'slot-a'), { recursive: true });
    fs.mkdirSync(path.join(srcDir, 'pet-10'), { recursive: true });
    fs.mkdirSync(path.join(srcDir, 'thumbs'), { recursive: true });
    fs.mkdirSync(path.join(srcDir, '_tools'), { recursive: true });
    fs.mkdirSync(path.join(srcDir, '_backup_old'), { recursive: true });

    const spriteBuf = makeSolidPng(768, 624, [240, 160, 60, 255]);
    const thumbBuf = makeSolidPng(128, 128, [240, 160, 60, 255]);
    fs.writeFileSync(path.join(srcDir, 'slot-a', 'spritesheet.png'), spriteBuf);
    fs.writeFileSync(path.join(srcDir, 'thumbs', 'slot-a.png'), thumbBuf);
    fs.writeFileSync(path.join(srcDir, 'pet-10', 'spritesheet.png'), spriteBuf);
    fs.writeFileSync(path.join(srcDir, 'thumbs', 'pet-10.png'), thumbBuf);
    fs.writeFileSync(path.join(srcDir, '_tools', 'legacy.txt'), Buffer.alloc(4096, 0x41));
    fs.writeFileSync(path.join(srcDir, '_backup_old', 'bak.png'), Buffer.alloc(8192, 0x42));
    fs.writeFileSync(path.join(srcDir, 'root-qa.png'), Buffer.alloc(2048, 0x43));

    fs.writeFileSync(path.join(srcDir, 'pack.json'), JSON.stringify({
      id: 'legacy-pack', name: '旧猫包', type: 'sprite', defaultVariant: 'pet-10',
      variants: [
        { id: 'pet-10', name: '大黑', color: '#443736', thumb: 'thumbs/pet-10.png', asset: 'pet-10/spritesheet.png', layout: 'compact-4x3', frameWidth: 192, frameHeight: 208, cols: 4, rows: 3, asymmetric: true },
        { id: 'slot-a', name: '示例猫A', color: '#F59E0B', thumb: 'thumbs/slot-a.png', asset: 'slot-a/spritesheet.png', layout: 'compact-4x3', frameWidth: 192, frameHeight: 208, cols: 4, rows: 3, asymmetric: true }
      ]
    }, null, 2));

    const dry = migrateLocalPacks({ from: srcDir, to: dstDir, dryRun: true });
    assert.equal(dry.migratedCount, 1);
    assert.equal(fs.existsSync(dstDir), false);

    const real = migrateLocalPacks({ from: srcDir, to: dstDir });
    assert.equal(real.ok, true);
    assert.equal(real.migratedCount, 1);
    assert.equal(real.verifiedFiles, 2);
    assert.ok(real.savedBytes >= 4096 + 8192 + 2048);
    assert.equal(fs.existsSync(path.join(dstDir, 'pet-10')), false);
    assert.equal(fs.existsSync(path.join(srcDir, '_tools', 'legacy.txt')), true);
    assert.equal(validatePackDir(dstDir).ok, true);

    const dstWithDahei = path.join(tmpDir, 'dest-with-dahei');
    const inc = migrateLocalPacks({ from: srcDir, to: dstWithDahei, includeDahei: true });
    assert.equal(inc.migratedCount, 2);
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});
