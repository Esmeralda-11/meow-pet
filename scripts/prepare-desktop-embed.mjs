#!/usr/bin/env node
// 为双端统一 Go 引擎 (desktop/) 准备嵌入式静态资产（内置大黑模板、2.0 极简工坊网页、抽象黑猫图标）与 Windows winres 资源配置

import fs from 'node:fs';
import path from 'node:path';
import zlib from 'node:zlib';
import { fileURLToPath } from 'node:url';

const SCRIPT_PATH = fileURLToPath(import.meta.url);
const REPO_ROOT = path.resolve(path.dirname(SCRIPT_PATH), '..');
const DESKTOP_DIR = path.join(REPO_ROOT, 'desktop');
const EMBED_DIR = path.join(DESKTOP_DIR, 'embedded');
const WINRES_DIR = path.join(DESKTOP_DIR, 'winres');
const PNG_SIGNATURE = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);

function cleanDirExceptGitkeep(dir) {
  fs.mkdirSync(dir, { recursive: true });
  for (const name of fs.readdirSync(dir)) {
    if (name === '.gitkeep') continue;
    fs.rmSync(path.join(dir, name), { recursive: true, force: true });
  }
}

function shouldExcludeEmbedEntry(name) {
  if (name === '.DS_Store' || name === 'test-workshop.mjs') return true;
  const lower = String(name || '').toLowerCase();
  return lower.includes('test') || lower.includes('.spec.') || lower.endsWith('.md');
}

function copyTree(src, dst) {
  fs.mkdirSync(dst, { recursive: true });
  for (const ent of fs.readdirSync(src, { withFileTypes: true })) {
    if (shouldExcludeEmbedEntry(ent.name)) continue;
    const s = path.join(src, ent.name);
    const d = path.join(dst, ent.name);
    if (ent.isDirectory()) {
      copyTree(s, d);
    } else if (ent.isFile()) {
      fs.copyFileSync(s, d);
    }
  }
}

function resolveWinresVersions(rawEnv) {
  const cleaned = String(rawEnv || '2.1.1').trim().replace(/^[vV]/, '').replace(/\+.*$/, '');
  const match = cleaned.match(/^(\d+)\.(\d+)\.(\d+)(?:-[0-9A-Za-z.-]+)?$/);
  if (!match) {
    return { displayVersion: '2.1.1', quadVersion: '2.1.1.0' };
  }
  return {
    displayVersion: cleaned,
    quadVersion: `${match[1]}.${match[2]}.${match[3]}.0`,
  };
}

function paethPredictor(a, b, c) {
  const p = a + b - c;
  const pa = Math.abs(p - a);
  const pb = Math.abs(p - b);
  const pc = Math.abs(p - c);
  if (pa <= pb && pa <= pc) return a;
  if (pb <= pc) return b;
  return c;
}

function crc32(buf) {
  let crc = 0xffffffff;
  for (let i = 0; i < buf.length; i++) {
    crc ^= buf[i];
    for (let k = 0; k < 8; k++) {
      crc = (crc >>> 1) ^ (crc & 1 ? 0xedb88320 : 0);
    }
  }
  return (crc ^ 0xffffffff) >>> 0;
}

function makePngChunk(type, data) {
  const typeBuf = Buffer.from(type, 'ascii');
  const lenBuf = Buffer.alloc(4);
  const crcBuf = Buffer.alloc(4);
  lenBuf.writeUInt32BE(data.length, 0);
  crcBuf.writeUInt32BE(crc32(Buffer.concat([typeBuf, data])), 0);
  return Buffer.concat([lenBuf, typeBuf, data, crcBuf]);
}

export function decodePngRgba(buf) {
  if (!Buffer.isBuffer(buf) || buf.length < 33 || !buf.subarray(0, 8).equals(PNG_SIGNATURE)) {
    throw new Error('无效的 PNG 文件头');
  }
  let pos = 8;
  let width = 0;
  let height = 0;
  let bitDepth = 0;
  let colorType = 0;
  let interlace = 0;
  let palette = null;
  let trns = null;
  const idats = [];

  while (pos + 8 <= buf.length) {
    const len = buf.readUInt32BE(pos);
    const type = buf.toString('ascii', pos + 4, pos + 8);
    const chunkEnd = pos + 8 + len;
    if (chunkEnd + 4 > buf.length) {
      throw new Error(`PNG 数据块长度越界: ${type}`);
    }
    const data = buf.subarray(pos + 8, chunkEnd);
    if (type === 'IHDR') {
      width = data.readUInt32BE(0);
      height = data.readUInt32BE(4);
      bitDepth = data[8];
      colorType = data[9];
      interlace = data[12];
    } else if (type === 'PLTE') {
      palette = data;
    } else if (type === 'tRNS') {
      trns = data;
    } else if (type === 'IDAT') {
      idats.push(data);
    } else if (type === 'IEND') {
      break;
    }
    pos = chunkEnd + 4;
  }

  if (width <= 0 || height <= 0 || bitDepth !== 8 || interlace !== 0) {
    throw new Error(`仅支持 8-bit 非隔行扫描 PNG（当前 bitDepth=${bitDepth}, interlace=${interlace}）`);
  }
  const channelsByType = { 0: 1, 2: 3, 3: 1, 4: 2, 6: 4 };
  const bpp = channelsByType[colorType];
  if (!bpp) {
    throw new Error(`不支持的 PNG colorType=${colorType}`);
  }

  const raw = zlib.inflateSync(Buffer.concat(idats));
  const stride = width * bpp;
  if (raw.length < height * (1 + stride)) {
    throw new Error('PNG 解压像素长度不足');
  }

  const rgba = Buffer.alloc(width * height * 4);
  const prev = Buffer.alloc(stride);
  const curr = Buffer.alloc(stride);

  for (let y = 0; y < height; y++) {
    const rowOffset = y * (1 + stride);
    const filter = raw[rowOffset];
    for (let i = 0; i < stride; i++) {
      const xByte = raw[rowOffset + 1 + i];
      const a = i >= bpp ? curr[i - bpp] : 0;
      const b = prev[i];
      const c = i >= bpp ? prev[i - bpp] : 0;
      if (filter === 0) curr[i] = xByte;
      else if (filter === 1) curr[i] = (xByte + a) & 0xff;
      else if (filter === 2) curr[i] = (xByte + b) & 0xff;
      else if (filter === 3) curr[i] = (xByte + ((a + b) >> 1)) & 0xff;
      else if (filter === 4) curr[i] = (xByte + paethPredictor(a, b, c)) & 0xff;
      else throw new Error(`未知 PNG 行滤波器类型: ${filter}`);
    }
    curr.copy(prev);

    for (let x = 0; x < width; x++) {
      const dst = (y * width + x) * 4;
      if (colorType === 6) {
        const s = x * 4;
        rgba[dst] = curr[s];
        rgba[dst + 1] = curr[s + 1];
        rgba[dst + 2] = curr[s + 2];
        rgba[dst + 3] = curr[s + 3];
      } else if (colorType === 2) {
        const s = x * 3;
        rgba[dst] = curr[s];
        rgba[dst + 1] = curr[s + 1];
        rgba[dst + 2] = curr[s + 2];
        rgba[dst + 3] = 255;
      } else if (colorType === 4) {
        const s = x * 2;
        rgba[dst] = curr[s];
        rgba[dst + 1] = curr[s];
        rgba[dst + 2] = curr[s];
        rgba[dst + 3] = curr[s + 1];
      } else if (colorType === 0) {
        const g = curr[x];
        rgba[dst] = g;
        rgba[dst + 1] = g;
        rgba[dst + 2] = g;
        rgba[dst + 3] = 255;
      } else if (colorType === 3) {
        const idx = curr[x];
        if (!palette || idx * 3 + 2 >= palette.length) {
          throw new Error('PNG 索引色缺少有效 PLTE 调色板');
        }
        rgba[dst] = palette[idx * 3];
        rgba[dst + 1] = palette[idx * 3 + 1];
        rgba[dst + 2] = palette[idx * 3 + 2];
        rgba[dst + 3] = trns && idx < trns.length ? trns[idx] : 255;
      }
    }
  }

  return { width, height, rgba };
}

export function encodePngRgba(width, height, rgba) {
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(width, 0);
  ihdr.writeUInt32BE(height, 4);
  ihdr[8] = 8; // bit depth
  ihdr[9] = 6; // RGBA
  ihdr[10] = 0;
  ihdr[11] = 0;
  ihdr[12] = 0;

  const stride = width * 4;
  const raw = Buffer.alloc(height * (1 + stride));
  for (let y = 0; y < height; y++) {
    const rowOut = y * (1 + stride);
    raw[rowOut] = 1; // Sub filter keeps icon gradients compact and fast
    const rowIn = y * stride;
    for (let i = 0; i < stride; i++) {
      const prev = i >= 4 ? rgba[rowIn + i - 4] : 0;
      raw[rowOut + 1 + i] = (rgba[rowIn + i] - prev) & 0xff;
    }
  }

  const compressed = zlib.deflateSync(raw, { level: 9 });
  return Buffer.concat([
    PNG_SIGNATURE,
    makePngChunk('IHDR', ihdr),
    makePngChunk('IDAT', compressed),
    makePngChunk('IEND', Buffer.alloc(0)),
  ]);
}

export function measureAlphaBoundingBox(width, height, rgba, minAlpha = 1) {
  let minX = width;
  let minY = height;
  let maxX = -1;
  let maxY = -1;
  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width; x++) {
      const a = rgba[(y * width + x) * 4 + 3];
      if (a >= minAlpha) {
        if (x < minX) minX = x;
        if (x > maxX) maxX = x;
        if (y < minY) minY = y;
        if (y > maxY) maxY = y;
      }
    }
  }
  if (maxX < minX || maxY < minY) return null;
  const bboxWidth = maxX - minX + 1;
  const bboxHeight = maxY - minY + 1;
  const span = Math.max(bboxWidth, bboxHeight);
  const canvasSpan = Math.max(width, height);
  return {
    minX,
    minY,
    maxX,
    maxY,
    bboxWidth,
    bboxHeight,
    span,
    dutyRatio: span / canvasSpan,
  };
}

// 紧裁切 macOS 图标透明外圈，保留约 3.5% 视觉安全留白并输出居中正方形 Windows 源图标 PNG
export function buildTightWindowsIconPng(pngBuf, { safetyMarginRatio = 0.035, bodyAlphaThreshold = 64 } = {}) {
  const { width, height, rgba } = decodePngRgba(pngBuf);
  const bodyBox =
    measureAlphaBoundingBox(width, height, rgba, bodyAlphaThreshold) ||
    measureAlphaBoundingBox(width, height, rgba, 1);
  if (!bodyBox) {
    return { buffer: pngBuf, width, height, beforeRatio: 0, afterRatio: 0 };
  }

  const outSize = Math.max(16, Math.round(bodyBox.span / (1 - 2 * safetyMarginRatio)));
  const cx = (bodyBox.minX + bodyBox.maxX + 1) / 2;
  const cy = (bodyBox.minY + bodyBox.maxY + 1) / 2;
  const srcX0 = Math.round(cx - outSize / 2);
  const srcY0 = Math.round(cy - outSize / 2);

  const marginPx = Math.max(1, Math.round(outSize * safetyMarginRatio));
  const clearOuterPx = Math.max(1, Math.floor(marginPx * 0.6));
  const outRgba = Buffer.alloc(outSize * outSize * 4);

  for (let oy = 0; oy < outSize; oy++) {
    const sy = srcY0 + oy;
    if (sy < 0 || sy >= height) continue;
    for (let ox = 0; ox < outSize; ox++) {
      const sx = srcX0 + ox;
      if (sx < 0 || sx >= width) continue;
      const srcIdx = (sy * width + sx) * 4;
      let a = rgba[srcIdx + 3];
      if (a === 0) continue;

      const distToEdge = Math.min(ox, oy, outSize - 1 - ox, outSize - 1 - oy);
      if (a < bodyAlphaThreshold && distToEdge < marginPx) {
        if (distToEdge <= clearOuterPx) {
          continue;
        }
        const fade = (distToEdge - clearOuterPx) / Math.max(1, marginPx - clearOuterPx);
        a = Math.round(a * fade);
        if (a === 0) continue;
      }

      const dstIdx = (oy * outSize + ox) * 4;
      outRgba[dstIdx] = rgba[srcIdx];
      outRgba[dstIdx + 1] = rgba[srcIdx + 1];
      outRgba[dstIdx + 2] = rgba[srcIdx + 2];
      outRgba[dstIdx + 3] = a;
    }
  }

  const afterBox =
    measureAlphaBoundingBox(outSize, outSize, outRgba, bodyAlphaThreshold) ||
    measureAlphaBoundingBox(outSize, outSize, outRgba, 1);
  return {
    buffer: encodePngRgba(outSize, outSize, outRgba),
    width: outSize,
    height: outSize,
    beforeRatio: bodyBox.dutyRatio,
    afterRatio: afterBox ? afterBox.dutyRatio : 0,
  };
}

export function main() {
  cleanDirExceptGitkeep(EMBED_DIR);

  // 1. 仅复制公开模板大黑（绝不触碰任何本机私有猫包目录）
  copyTree(
    path.join(REPO_ROOT, 'assets', 'templates', 'dahei'),
    path.join(EMBED_DIR, 'templates', 'dahei')
  );

  // 2. 复制 2.0 极简工坊静态资源
  copyTree(
    path.join(REPO_ROOT, 'workshop'),
    path.join(EMBED_DIR, 'workshop')
  );

  // 3. 复制抽象黑猫品牌图标（供 macOS 原生圆角边距与嵌入式品牌资源使用）
  const iconSrc = path.join(REPO_ROOT, 'assets', 'brand', 'app-icon.png');
  if (!fs.existsSync(iconSrc)) {
    throw new Error(`缺少应用图标: ${iconSrc}`);
  }
  const brandDst = path.join(EMBED_DIR, 'brand');
  fs.mkdirSync(brandDst, { recursive: true });
  fs.copyFileSync(iconSrc, path.join(brandDst, 'app-icon.png'));

  // 4. 生成紧裁切 Windows 图标源图 + go-winres 配置（多分辨率 PE 图标 + Per-Monitor DPI v2 清单 + 动态版本元数据）
  const { displayVersion, quadVersion } = resolveWinresVersions(process.env.MEOW_APP_VERSION);
  fs.rmSync(WINRES_DIR, { recursive: true, force: true });
  fs.mkdirSync(WINRES_DIR, { recursive: true });
  const rawIconBuf = fs.readFileSync(iconSrc);
  const winIcon = buildTightWindowsIconPng(rawIconBuf);
  fs.writeFileSync(path.join(WINRES_DIR, 'app-icon-src.png'), winIcon.buffer);

  const winresCfg = {
    RT_GROUP_ICON: {
      APP: {
        '0000': ['icon-256.png', 'icon-64.png', 'icon-48.png', 'icon-32.png', 'icon-16.png']
      }
    },
    RT_MANIFEST: {
      '#1': {
        '0409': {
          identity: {
            name: 'MeowPet',
            version: quadVersion
          },
          description: 'MeowPet Native Desktop Cat Companion',
          'minimum-os': 'win10',
          'execution-level': 'as invoker',
          'dpi-awareness': 'per monitor v2'
        }
      }
    },
    RT_VERSION: {
      '#1': {
        '0000': {
          fixed: {
            file_version: quadVersion,
            product_version: quadVersion
          },
          info: {
            '0409': {
              ProductName: 'MeowPet',
              FileDescription: 'MeowPet Native Desktop Cat Companion',
              FileVersion: displayVersion,
              ProductVersion: displayVersion,
              OriginalFilename: 'MeowPet.exe',
              LegalCopyright: 'MIT License'
            }
          }
        }
      }
    }
  };
  fs.writeFileSync(path.join(WINRES_DIR, 'winres.json'), JSON.stringify(winresCfg, null, 2) + '\n', 'utf8');

  const beforePct = (winIcon.beforeRatio * 100).toFixed(1);
  const afterPct = (winIcon.afterRatio * 100).toFixed(1);
  console.log(
    `[prepare-desktop-embed] 已就绪：dahei 模板、2.0 工坊、Windows 紧裁切图标 (${winIcon.width}x${winIcon.height}, 有效占空比 ${beforePct}% -> ${afterPct}%) 与 winres.json (v${displayVersion})`
  );
}

if (process.argv[1] && path.resolve(process.argv[1]) === SCRIPT_PATH) {
  main();
}
