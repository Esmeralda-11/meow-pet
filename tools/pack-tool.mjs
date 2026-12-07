#!/usr/bin/env node
// MeowPet 猫包结构/图像头校验、离线视觉验收单生成与精灵图导入工具（零第三方依赖）

import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

export const FRAME_WIDTH = 192;
export const FRAME_HEIGHT = 208;

const seq = (r, durs, c0 = 0, mirror = false) =>
  durs.map((d, i) => ({ r, c: c0 + i, d, ...(mirror ? { m: 1 } : {}) }));

export const LAYOUT_DEFS = {
  'codex-v2-8x11': {
    cols: 8, rows: 11, frameWidth: FRAME_WIDTH, frameHeight: FRAME_HEIGHT, asymmetric: true,
    rowTitles: ['待机眨眼(6帧)', '向右跑(8帧)', '向左跑(8帧)', '挥手开心(4帧)', '跳跃(0..4)+拎起(5..7)', '报错困惑(8帧)', '蜷缩睡觉(6帧)', '干活玩毛线(6帧)', '阅读审阅(6帧)', '眼神0°..157.5°', '眼神180°..337.5°'],
    clips: [
      { id: 'idle', label: '待机眨眼', frames: seq(0, [280, 110, 110, 140, 140, 320]) },
      { id: 'run-r', label: '向右跑', frames: seq(1, Array(8).fill(120)) },
      { id: 'run-l', label: '向左跑', frames: seq(2, Array(8).fill(120)) },
      { id: 'wave', label: '挥手', frames: seq(3, [140, 140, 140, 280]) },
      { id: 'jump', label: '跳跃', frames: seq(4, [140, 140, 140, 140, 280]) },
      { id: 'hold', label: '拎起', frames: [{ r: 4, c: 5, d: 220 }, { r: 4, c: 6, d: 180 }, { r: 4, c: 5, d: 180 }, { r: 4, c: 7, d: 180 }] },
      { id: 'error', label: '报错', frames: seq(5, [220, 170, 170, 170, 170, 170, 170, 360]) },
      { id: 'sleep', label: '睡觉', frames: seq(6, [260, 220, 220, 220, 220, 420]) },
      { id: 'work', label: '干活', frames: seq(7, [190, 165, 160, 175, 165, 245]) },
      { id: 'read', label: '审阅', frames: seq(8, [440, 210, 210, 240, 210, 520]) },
      { id: 'gaze', label: '16向眼神', frames: [...seq(9, Array(8).fill(200)), ...seq(10, Array(8).fill(200))] }
    ]
  },
  'compact-4x3': {
    cols: 4, rows: 3, frameWidth: FRAME_WIDTH, frameHeight: FRAME_HEIGHT, asymmetric: false,
    rowTitles: ['日常表情(睁眼/眨眼/挥手/审阅)', '向右跑(4帧,左向镜像)', '干活(0..1)+睡觉(2..3)'],
    clips: [
      { id: 'idle', label: '待机眨眼', frames: [{ r: 0, c: 0, d: 600 }, { r: 0, c: 1, d: 150 }] },
      { id: 'wave', label: '挥手', frames: [{ r: 0, c: 0, d: 240 }, { r: 0, c: 2, d: 340 }] },
      { id: 'read', label: '审阅', frames: [{ r: 0, c: 0, d: 300 }, { r: 0, c: 3, d: 420 }] },
      { id: 'run-r', label: '向右跑', frames: seq(1, [120, 120, 120, 120]) },
      { id: 'run-l', label: '向左跑(镜像)', frames: seq(1, [120, 120, 120, 120], 0, true) },
      { id: 'work', label: '干活', frames: seq(2, [195, 195], 0) },
      { id: 'sleep', label: '睡觉', frames: seq(2, [420, 420], 2) }
    ]
  },
  'single-image': {
    cols: 1, rows: 1, frameWidth: FRAME_WIDTH, frameHeight: FRAME_HEIGHT, asymmetric: false,
    rowTitles: ['单张主形象立绘'],
    clips: [{ id: 'idle', label: '轻柔呼吸', single: 'breathe', frames: [{ r: 0, c: 0, d: 1000 }] }]
  }
};

export function parseImageHeader(input) {
  let buf;
  if (Buffer.isBuffer(input)) {
    buf = input;
  } else {
    const stat = fs.statSync(input);
    if (!stat.isFile() || stat.size === 0) throw new Error(`图像为空或不存在: ${input}`);
    const fd = fs.openSync(input, 'r');
    try { buf = Buffer.alloc(Math.min(64, stat.size)); fs.readSync(fd, buf, 0, buf.length, 0); }
    finally { fs.closeSync(fd); }
  }
  if (buf.length >= 24 && buf[0] === 0x89 && buf.toString('ascii', 1, 4) === 'PNG' && buf.toString('ascii', 12, 16) === 'IHDR') {
    const width = buf.readUInt32BE(16), height = buf.readUInt32BE(20);
    if (width > 0 && height > 0) return { format: 'png', mime: 'image/png', width, height };
  }
  if (buf.length >= 25 && buf.toString('ascii', 0, 4) === 'RIFF' && buf.toString('ascii', 8, 12) === 'WEBP') {
    const chunk = buf.toString('ascii', 12, 16);
    if (chunk === 'VP8 ' && buf.length >= 30 && buf[23] === 0x9d && buf[24] === 0x01 && buf[25] === 0x2a) {
      return { format: 'webp', mime: 'image/webp', width: buf.readUInt16LE(26) & 0x3fff, height: buf.readUInt16LE(28) & 0x3fff };
    }
    if (chunk === 'VP8L' && buf[20] === 0x2f) {
      const [b0, b1, b2, b3] = [buf[21], buf[22], buf[23], buf[24]];
      return { format: 'webp', mime: 'image/webp', width: (b0 | ((b1 & 0x3f) << 8)) + 1, height: ((b1 >> 6) | (b2 << 2) | ((b3 & 0x0f) << 10)) + 1 };
    }
    if (chunk === 'VP8X' && buf.length >= 30) {
      return { format: 'webp', mime: 'image/webp', width: (buf[24] | (buf[25] << 8) | (buf[26] << 16)) + 1, height: (buf[27] | (buf[28] << 8) | (buf[29] << 16)) + 1 };
    }
  }
  if (buf.length >= 10 && (buf.toString('ascii', 0, 6) === 'GIF89a' || buf.toString('ascii', 0, 6) === 'GIF87a')) {
    return { format: 'gif', mime: 'image/gif', width: buf.readUInt16LE(6), height: buf.readUInt16LE(8) };
  }
  throw new Error('不支持或已损坏的图像文件头（支持 PNG / WebP / GIF）');
}

const isSafeRel = (rel) => typeof rel === 'string' && Boolean(rel.trim()) && !path.isAbsolute(rel) && !rel.includes('\\') && !path.posix.normalize(rel).startsWith('../') && path.posix.normalize(rel) !== '..';

export function validatePackDir(packDir) {
  const root = path.resolve(packDir), errors = [], results = [];
  const packJsonPath = path.join(root, 'pack.json');
  if (!fs.existsSync(packJsonPath)) return { ok: false, packDir: root, errors: [`缺少 pack.json: ${packJsonPath}`], results };
  let pack;
  try { pack = JSON.parse(fs.readFileSync(packJsonPath, 'utf8')); }
  catch (err) { return { ok: false, packDir: root, errors: [`pack.json 解析失败: ${err.message}`], results }; }

  if (!pack?.id || !/^[a-z0-9][a-z0-9_-]*$/i.test(pack.id)) errors.push(`非法猫包 id: ${pack?.id}`);
  if (!pack?.name || typeof pack.name !== 'string') errors.push('缺少猫包名称 name');
  if (pack?.type !== 'sprite') errors.push(`type 必须为 "sprite"，实际为: ${pack?.type}`);
  if (!Array.isArray(pack?.variants) || !pack.variants.length) return { ok: false, packDir: root, packId: pack?.id, errors: [...errors, 'variants 必须为非空数组'], results };
  if (!pack.variants.some((v) => v?.id === pack.defaultVariant)) errors.push(`defaultVariant "${pack?.defaultVariant}" 不在 variants 中`);

  const seen = new Set();
  for (const v of pack.variants) {
    const id = v?.id || '(unnamed)';
    if (!v?.id || seen.has(v.id)) errors.push(`重复或缺失角色 id: ${id}`);
    seen.add(v?.id);
    if (!v?.name) errors.push(`[${id}] 缺少名称`);
    const def = LAYOUT_DEFS[v?.layout];
    if (!def) { errors.push(`[${id}] 非法布局 layout: ${v?.layout}`); continue; }
    if (!isSafeRel(v.asset)) {
      errors.push(`[${id}] 非法 asset 路径: ${v?.asset}`);
    } else {
      try {
        const assetAbs = path.join(root, v.asset), stat = fs.statSync(assetAbs);
        if (stat.size <= 0) throw new Error('文件为空');
        const hdr = parseImageHeader(assetAbs);
        const cols = Number(v.cols ?? def.cols), rows = Number(v.rows ?? def.rows);
        const fw = Number(v.frameWidth ?? def.frameWidth), fh = Number(v.frameHeight ?? def.frameHeight);
        if (v.layout !== 'single-image') {
          if (cols !== def.cols || rows !== def.rows) errors.push(`[${id}] ${v.layout} 须为 ${def.cols}x${def.rows}，实际声明 ${cols}x${rows}`);
          if (hdr.width !== cols * fw || hdr.height !== rows * fh) errors.push(`[${id}] 精灵图真实宽高 ${hdr.width}x${hdr.height} 与期望 ${cols * fw}x${rows * fh} 不匹配`);
        }
        results.push({ id: v.id, name: v.name, layout: v.layout, format: hdr.format, width: hdr.width, height: hdr.height, bytes: stat.size });
      } catch (err) { errors.push(`[${id}] 精灵图异常 (${v.asset}): ${err.message}`); }
    }
    if (!isSafeRel(v.thumb)) errors.push(`[${id}] 非法 thumb 路径: ${v?.thumb}`);
    else {
      try {
        const thumbAbs = path.join(root, v.thumb);
        if (fs.statSync(thumbAbs).size <= 0) throw new Error('缩略图为空');
        parseImageHeader(thumbAbs);
      } catch (err) { errors.push(`[${id}] 缩略图异常 (${v.thumb}): ${err.message}`); }
    }
  }
  return { ok: errors.length === 0, packDir: root, packId: pack.id, variantCount: pack.variants.length, results, errors };
}

export function generateQaSheetHtml(packDir, outPath) {
  const root = path.resolve(packDir), check = validatePackDir(root);
  const pack = JSON.parse(fs.readFileSync(path.join(root, 'pack.json'), 'utf8'));
  const targetHtml = path.resolve(outPath || path.join(os.tmpdir(), `meow-pet-qa-${pack.id}.html`));
  const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  const cats = pack.variants.map((v) => {
    const aAbs = path.join(root, v.asset), tAbs = path.join(root, v.thumb);
    const aHdr = parseImageHeader(aAbs), tHdr = parseImageHeader(tAbs), def = LAYOUT_DEFS[v.layout] || LAYOUT_DEFS['single-image'];
    return {
      id: v.id, name: v.name, layout: v.layout, cols: Number(v.cols || def.cols), rows: Number(v.rows || def.rows),
      fw: Number(v.frameWidth || (v.layout === 'single-image' ? aHdr.width : def.frameWidth)),
      fh: Number(v.frameHeight || (v.layout === 'single-image' ? aHdr.height : def.frameHeight)),
      realW: aHdr.width, realH: aHdr.height, rowTitles: def.rowTitles, clips: def.clips,
      assetUrl: `data:${aHdr.mime};base64,${fs.readFileSync(aAbs).toString('base64')}`,
      thumbUrl: `data:${tHdr.mime};base64,${fs.readFileSync(tAbs).toString('base64')}`
    };
  });
  const html = `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>MeowPet 验收单 · ${esc(pack.name)}</title>
<style>body{margin:0;padding:24px;background:#111318;color:#f3f5f8;font:14px/1.5 -apple-system,sans-serif}header{display:flex;justify-content:space-between;align-items:center;border-bottom:1px solid #2a2f3d;padding-bottom:12px;margin-bottom:18px}button{background:#232836;color:#f3f5f8;border:1px solid #2a2f3d;border-radius:7px;padding:5px 10px;cursor:pointer;font-size:12px}button.on{background:#4f5bd5}.sec{background:#191c24;border:1px solid #2a2f3d;border-radius:12px;padding:16px;margin-bottom:18px;display:grid;grid-template-columns:260px 1fr;gap:16px}.pills,.cells{display:flex;flex-wrap:wrap;gap:6px;margin-top:8px}.row{border-top:1px solid #2a2f3d;margin-top:10px;padding-top:8px}.cell{border:1px solid #2a2f3d;border-radius:6px;padding:3px;text-align:center;font-size:10px;color:#9aa3b2}.bg-dark{background:#14161d}.bg-light{background:#f4f5f7}.bg-checker{background:repeating-conic-gradient(#cfd3dc 0% 25%,#e8ebf0 0% 50%) 50%/16px 16px}</style></head><body>
<header><div><strong>MeowPet 离线视觉验收单 · ${esc(pack.name)} (${esc(pack.id)})</strong> · ${cats.length} 只角色 · ${check.ok ? '校验通过' : '存在告警'}</div><div id="tb"><button data-bg="bg-dark" class="on">深色</button> <button data-bg="bg-checker">棋盘格</button> <button data-bg="bg-light">浅色</button></div></header><div id="root"></div>
<script>const CATS=${JSON.stringify(cats).replace(/</g, '\\u003c')};let bg='bg-dark';const root=document.getElementById('root');
CATS.forEach(cat=>{const s=document.createElement('section');s.className='sec';s.innerHTML='<div><div class="hd" style="display:flex;align-items:center;gap:8px;margin-bottom:8px"><img width="32" height="32"><b class="nm"></b> <small class="ly"></small></div><canvas class="st '+bg+'" width="210" height="226"></canvas><div class="rd" style="font-size:12px;color:#9aa3b2"></div><div class="pills"></div></div><div class="rows"></div>';s.querySelector('img').src=cat.thumbUrl;s.querySelector('.nm').textContent=cat.name;s.querySelector('.ly').textContent=cat.layout;root.appendChild(s);
const st=s.querySelector('.st'),ctx=st.getContext('2d'),rd=s.querySelector('.rd'),pl=s.querySelector('.pills'),rw=s.querySelector('.rows'),im=new Image();let cl=cat.clips[0],fi=0,el=0,lt=performance.now();
cat.clips.forEach((c,i)=>{const b=document.createElement('button');b.textContent=c.label;if(!i)b.className='on';b.onclick=()=>{cl=c;fi=0;el=0;pl.querySelectorAll('button').forEach(x=>x.classList.toggle('on',x===b));};pl.appendChild(b);});
im.onload=()=>{for(let r=0;r<cat.rows;r++){const rb=document.createElement('div');rb.className='row';rb.innerHTML='<div style="font-size:12px;color:#9aa3b2">Row '+r+' · '+(cat.rowTitles[r]||'')+'</div><div class="cells"></div>';const cw=rb.querySelector('.cells');for(let c=0;c<cat.cols;c++){const bx=document.createElement('div');bx.className='cell';const cv=document.createElement('canvas');cv.width=68;cv.height=74;cv.className='cv '+bg;const k=Math.min(68/cat.fw,74/cat.fh);cv.getContext('2d').drawImage(im,c*cat.fw,r*cat.fh,cat.fw,cat.fh,(68-cat.fw*k)/2,(74-cat.fh*k)/2,cat.fw*k,cat.fh*k);bx.append(cv,document.createTextNode((r+1)+'-'+(c+1)));cw.appendChild(bx);}rw.appendChild(rb);}
const tk=now=>{el+=Math.min(100,now-lt);lt=now;const fr=cl.frames[fi%cl.frames.length];if(!cl.single&&el>=fr.d){el=0;fi=(fi+1)%cl.frames.length;}ctx.clearRect(0,0,st.width,st.height);const k=Math.min(192/cat.fw,208/cat.fh),dw=cat.fw*k,dh=cat.fh*k,br=cl.single?Math.sin(now/500)*0.02:0;ctx.save();ctx.translate(st.width/2,st.height/2+dh/2);ctx.scale((fr.m?-1:1)*(1+br),1-br);ctx.drawImage(im,fr.c*cat.fw,fr.r*cat.fh,cat.fw,cat.fh,-dw/2,-dh,dw,dh);ctx.restore();rd.textContent=cl.label+' · R'+(fr.r+1)+'C'+(fr.c+1);requestAnimationFrame(tk);};requestAnimationFrame(tk);};im.src=cat.assetUrl;});
document.querySelectorAll('#tb button').forEach(b=>b.onclick=()=>{bg=b.dataset.bg;document.querySelectorAll('#tb button').forEach(x=>x.classList.toggle('on',x===b));document.querySelectorAll('.st,.cv').forEach(c=>c.className=c.className.replace(/bg-\\w+/g,bg));});</script></body></html>`;
  fs.mkdirSync(path.dirname(targetHtml), { recursive: true });
  fs.writeFileSync(targetHtml, html, 'utf8');
  return { outPath: targetHtml, variantCount: cats.length, validation: check };
}

export function importSpriteToPack(opts) {
  const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
  const homeDir = path.resolve(opts.home || process.env.MEOW_PET_HOME || path.join(os.homedir(), '.meow-pet'));
  const packId = String(opts.pack || 'my-cats').trim();
  if (packId === 'dahei' || !/^[a-z0-9][a-z0-9_-]*$/i.test(packId)) throw new Error(`非法或只读保护的猫包 ID: ${packId}`);
  const srcPath = path.resolve(opts.image || '');
  if (!opts.image || !fs.existsSync(srcPath)) throw new Error(`找不到图片: ${opts.image}`);
  const catName = String(opts.name || '').trim();
  if (!catName) throw new Error('必须通过 --name 指定猫咪名称');

  let workImg = srcPath, tempCut = null, cutoutEngine = 'none';
  if (opts.cutout) {
    const bin = [process.env.MEOW_PET_BIN, path.join(homeDir, 'bin', 'meow-pet'), path.join(repoRoot, 'macos-native', '.build', 'release', 'meow-pet'), path.join(repoRoot, 'bin', 'meow-pet')]
      .filter(Boolean).find((p) => { try { return fs.statSync(p).isFile(); } catch { return false; } });
    if (bin) {
      tempCut = path.join(os.tmpdir(), `meow-cut-${process.pid}-${Date.now()}.png`);
      for (const args of [['cutout', srcPath, tempCut]]) {
        try { execFileSync(bin, args, { stdio: 'pipe' }); if (fs.existsSync(tempCut) && fs.statSync(tempCut).size > 0) { workImg = tempCut; cutoutEngine = 'native-vision'; break; } }
        catch { cutoutEngine = 'passthrough-fallback'; }
      }
    } else cutoutEngine = 'passthrough-fallback';
  }

  try {
    const hdr = parseImageHeader(workImg);
    let layout = opts.layout || 'auto';
    if (layout === 'auto') {
      if (hdr.width % 8 === 0 && hdr.height % 11 === 0 && Math.abs(hdr.width / hdr.height - (8 * FRAME_WIDTH) / (11 * FRAME_HEIGHT)) < 0.04) layout = 'codex-v2-8x11';
      else if (hdr.width % 4 === 0 && hdr.height % 3 === 0 && Math.abs(hdr.width / hdr.height - (4 * FRAME_WIDTH) / (3 * FRAME_HEIGHT)) < 0.05) layout = 'compact-4x3';
      else layout = 'single-image';
    }
    const def = LAYOUT_DEFS[layout];
    if (!def) throw new Error(`不支持的布局: ${layout}`);

    const slug = catName.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '');
    const variantId = opts.variantId || (slug && slug !== 'dahei' ? slug : `cat-${Date.now().toString(36).slice(-5)}`);
    const packDir = path.join(homeDir, 'packs', packId), assetRel = `${variantId}/spritesheet.${hdr.format}`;
    fs.mkdirSync(path.join(packDir, variantId), { recursive: true });
    fs.mkdirSync(path.join(packDir, 'thumbs'), { recursive: true });
    fs.copyFileSync(workImg, path.join(packDir, assetRel));

    let thumbRel = `thumbs/${variantId}.png`;
    let thumbOk = false;
    if (process.platform === 'darwin' && layout === 'single-image') {
      try { execFileSync('sips', ['-s', 'format', 'png', '-Z', '256', path.join(packDir, assetRel), '--out', path.join(packDir, thumbRel)], { stdio: 'pipe' }); thumbOk = fs.existsSync(path.join(packDir, thumbRel)); }
      catch { thumbOk = false; }
    }
    if (!thumbOk) { thumbRel = `thumbs/${variantId}.${hdr.format}`; fs.copyFileSync(path.join(packDir, assetRel), path.join(packDir, thumbRel)); }

    const packJsonPath = path.join(packDir, 'pack.json');
    const packObj = fs.existsSync(packJsonPath)
      ? JSON.parse(fs.readFileSync(packJsonPath, 'utf8'))
      : { id: packId, name: opts.packName || '我的猫', slotLabel: opts.packName || '我的猫', type: 'sprite', defaultVariant: variantId, variants: [] };
    const entry = {
      id: variantId, name: catName, color: opts.color || '#F59E0B', thumb: thumbRel, asset: assetRel, layout,
      frameWidth: layout === 'single-image' ? hdr.width : Math.round(hdr.width / def.cols),
      frameHeight: layout === 'single-image' ? hdr.height : Math.round(hdr.height / def.rows),
      cols: def.cols, rows: def.rows, asymmetric: opts.asymmetric !== undefined ? Boolean(opts.asymmetric) : def.asymmetric
    };
    const idx = packObj.variants.findIndex((v) => v.id === variantId);
    if (idx >= 0) packObj.variants[idx] = entry; else packObj.variants.push(entry);
    if (!packObj.defaultVariant) packObj.defaultVariant = variantId;

    const tmp = `${packJsonPath}.${process.pid}.tmp`;
    fs.writeFileSync(tmp, `${JSON.stringify(packObj, null, 2)}\n`, 'utf8');
    fs.renameSync(tmp, packJsonPath);
    const check = validatePackDir(packDir);
    if (!check.ok) throw new Error(`导入后校验失败: ${check.errors.join('; ')}`);
    return { ok: true, packDir, packId, variantId, layout, cutoutEngine, width: hdr.width, height: hdr.height };
  } finally {
    if (tempCut && fs.existsSync(tempCut)) fs.rmSync(tempCut, { force: true });
  }
}

function parseFlags(argv) {
  const f = { _: [] };
  for (let i = 0; i < argv.length; i++) {
    if (argv[i].startsWith('--')) {
      const k = argv[i].slice(2), nx = argv[i + 1];
      if (!nx || nx.startsWith('--')) f[k] = true; else { f[k] = nx; i++; }
    } else f._.push(argv[i]);
  }
  return f;
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const f = parseFlags(process.argv.slice(2)), sub = f._[0];
  try {
    if (sub === 'validate' && f._[1]) {
      const r = validatePackDir(f._[1]);
      if (f.json) console.log(JSON.stringify(r, null, 2));
      else if (r.ok) console.log(`[PASS] 猫包 ${r.packId} 校验通过（${r.variantCount} 只角色）`);
      else console.error(`[FAIL] 校验失败:\n- ${r.errors.join('\n- ')}`);
      process.exit(r.ok ? 0 : 1);
    } else if (sub === 'qa-sheet' && f._[1]) {
      const out = generateQaSheetHtml(f._[1], f.out);
      console.log(`[OK] 视觉验收单已生成: ${out.outPath} (${out.variantCount} 只角色)`);
    } else if (sub === 'import') {
      const out = importSpriteToPack({ image: f.image, name: f.name, layout: f.layout, pack: f.pack, packName: f['pack-name'], variantId: f['variant-id'], color: f.color, cutout: Boolean(f.cutout), home: f.home, asymmetric: f.asymmetric });
      console.log(`[OK] 已导入 "${f.name}" -> ${out.packDir} (id=${out.variantId}, layout=${out.layout}, cutout=${out.cutoutEngine})`);
    } else {
      console.error('用法: pack-tool.mjs <validate <dir> | qa-sheet <dir> [--out <htmlPath>] | import --image <path> --name <name> [--layout ...] [--pack my-cats] [--cutout]>');
      process.exit(1);
    }
  } catch (err) { console.error(`[ERROR] ${err.message}`); process.exit(1); }
}
