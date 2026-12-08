#!/usr/bin/env node
// MeowPet Windows / 跨平台零 Electron 轻桥回环服务（纯 Node 18+，零第三方依赖）

import http from 'node:http';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import crypto from 'node:crypto';
import { spawn, spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const REPO_ROOT = process.env.MEOW_PET_REPO_ROOT
  ? path.resolve(process.env.MEOW_PET_REPO_ROOT)
  : path.resolve(__dirname, '..');
const HOME_DIR = process.env.MEOW_PET_HOME
  ? path.resolve(process.env.MEOW_PET_HOME)
  : path.join(os.homedir(), '.meow-pet');
const PACKS_DIR = path.join(HOME_DIR, 'packs');
const BUNDLES_DIR = path.join(HOME_DIR, 'bundles');
const SESSIONS_DIR = path.join(HOME_DIR, 'cache', 'cartoon-sessions');
const SETTINGS_PATH = path.join(HOME_DIR, 'settings.json');
const WORKSHOP_DIR = path.join(REPO_ROOT, 'workshop');
const TEMPLATES_DIR = path.join(REPO_ROOT, 'assets', 'templates');
const TOOLS_DIR = path.join(REPO_ROOT, 'tools');
const PORT = Math.max(1024, Math.min(65535, Number(process.env.MEOW_PET_PORT || 17920)));
const VERSION = '1.0.0';
const STARTED_AT = Date.now();

const VALID_ID_RE = /^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$/;
const MIME_MAP = {
  '.html': 'text/html; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.js': 'application/javascript; charset=utf-8',
  '.mjs': 'application/javascript; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.png': 'image/png',
  '.webp': 'image/webp',
  '.jpg': 'image/jpeg',
  '.jpeg': 'image/jpeg',
  '.gif': 'image/gif',
  '.svg': 'image/svg+xml',
};

const DEFAULT_SETTINGS = {
  packId: 'dahei',
  variantId: 'dahei',
  petHidden: false,
  trayHidden: false,
  roam: 'free',
  temperament: 'daily',
  mainScale: 1.0,
  subagentScale: 0.75,
  showTelemetryBar: true,
  showSpeechBubble: true,
  showStatusPill: true,
  showSubagentHud: true,
  showSubagentName: true,
  showSubagentProgress: true,
  showSubagentBar: true,
  soundOn: false,
  safetyGateEnabled: true,
  interceptRiskyOnly: true,
  interceptAllCommands: false,
  clickThroughLocked: false,
  clientFilter: 'auto',
};

fs.mkdirSync(PACKS_DIR, { recursive: true });

function sanitizeSettings(raw) {
  const s = { ...DEFAULT_SETTINGS, ...(raw && typeof raw === 'object' ? raw : {}) };
  s.mainScale = Math.max(0.35, Math.min(1.4, Number(s.mainScale) || 1.0));
  s.subagentScale = Math.max(0.3, Math.min(1.35, Number(s.subagentScale) || 0.75));
  if (!['free', 'off'].includes(s.roam)) s.roam = 'free';
  if (!['quiet', 'daily', 'lively'].includes(s.temperament)) s.temperament = 'daily';
  if (!['auto', 'antigravity', 'codex', 'qoder', 'workbuddy', 'doubao', 'standalone'].includes(s.clientFilter)) {
    s.clientFilter = 'auto';
  }
  s.packId = typeof s.packId === 'string' && s.packId.trim() ? s.packId.trim() : 'dahei';
  s.variantId = typeof s.variantId === 'string' && s.variantId.trim() ? s.variantId.trim() : 'dahei';
  for (const k of [
    'petHidden', 'trayHidden', 'showTelemetryBar', 'showSpeechBubble',
    'showStatusPill', 'showSubagentHud', 'showSubagentName', 'showSubagentProgress', 'showSubagentBar',
    'soundOn', 'safetyGateEnabled', 'interceptRiskyOnly', 'interceptAllCommands', 'clickThroughLocked',
  ]) {
    s[k] = Boolean(s[k]);
  }
  return s;
}

function atomicWriteJson(filePath, obj) {
  fs.mkdirSync(path.dirname(filePath), { recursive: true });
  const tmp = `${filePath}.${process.pid}.${crypto.randomBytes(4).toString('hex')}.tmp`;
  fs.writeFileSync(tmp, JSON.stringify(obj, null, 2) + '\n', 'utf8');
  fs.renameSync(tmp, filePath);
}

function loadSettings() {
  try {
    if (fs.existsSync(SETTINGS_PATH)) {
      return sanitizeSettings(JSON.parse(fs.readFileSync(SETTINGS_PATH, 'utf8')));
    }
  } catch { /* fallback to default */ }
  return { ...DEFAULT_SETTINGS };
}

function isValidId(id) {
  return typeof id === 'string' && VALID_ID_RE.test(id);
}

function makeSlug(raw, fallback) {
  const s = String(raw || '').toLowerCase().replace(/[^a-z0-9_-]+/g, '-').replace(/^-+|-+$/g, '');
  if (!s || s === 'dahei') return `${fallback}-${Date.now().toString(36).slice(-5)}`;
  return s.slice(0, 32);
}

function resolveSafeChild(baseDir, relPath) {
  const cleaned = String(relPath || '').trim();
  if (!cleaned || cleaned.includes('\0') || cleaned.startsWith('/') || cleaned.startsWith('\\')) return null;
  const parts = cleaned.replace(/\\/g, '/').split('/').filter(Boolean);
  if (parts.length === 0 || parts.some((p) => p === '.' || p === '..')) return null;
  const absBase = path.resolve(baseDir);
  const absTarget = path.resolve(absBase, ...parts);
  if (absTarget !== absBase && !absTarget.startsWith(absBase + path.sep)) return null;
  try {
    const realBase = fs.realpathSync(absBase);
    const realTarget = fs.realpathSync(absTarget);
    if (realTarget !== realBase && !realTarget.startsWith(realBase + path.sep)) return null;
    if (!fs.statSync(realTarget).isFile()) return null;
    return realTarget;
  } catch {
    return null;
  }
}

function enrichPack(pack, isTemplate) {
  const prefix = isTemplate ? `/templates/${encodeURIComponent(pack.id)}` : `/local-packs/${encodeURIComponent(pack.id)}`;
  return {
    ...pack,
    isTemplate: Boolean(isTemplate),
    variants: (Array.isArray(pack.variants) ? pack.variants : []).map((v) => ({
      ...v,
      thumbUrl: v.thumb ? `${prefix}/${v.thumb.replace(/^\/+/, '')}` : '',
      assetUrl: v.asset ? `${prefix}/${v.asset.replace(/^\/+/, '')}` : '',
    })),
  };
}

function seedDaheiFromTemplate() {
  const srcDir = path.join(TEMPLATES_DIR, 'dahei');
  const dstDir = path.join(PACKS_DIR, 'dahei');
  fs.mkdirSync(path.join(dstDir, 'thumbs'), { recursive: true });
  const srcSprite = path.join(srcDir, 'spritesheet.webp');
  const dstSprite = path.join(dstDir, 'spritesheet.webp');
  if (fs.existsSync(srcSprite) && !fs.existsSync(dstSprite)) fs.copyFileSync(srcSprite, dstSprite);
  const srcThumb = path.join(srcDir, 'thumbs', 'dahei.png');
  const dstThumb = path.join(dstDir, 'thumbs', 'dahei.png');
  if (fs.existsSync(srcThumb) && !fs.existsSync(dstThumb)) fs.copyFileSync(srcThumb, dstThumb);
  const daheiVar = {
    id: 'dahei', name: '大黑', color: '#443736', thumb: 'thumbs/dahei.png', asset: 'spritesheet.webp',
    layout: 'codex-v2-8x11', frameWidth: 192, frameHeight: 208, cols: 8, rows: 11, asymmetric: true,
  };
  const dstJson = path.join(dstDir, 'pack.json');
  let doc = { id: 'dahei', name: '大黑', slotLabel: '大黑', type: 'sprite', defaultVariant: 'dahei', variants: [daheiVar] };
  if (fs.existsSync(dstJson)) {
    try {
      const ex = JSON.parse(fs.readFileSync(dstJson, 'utf8'));
      if (ex && Array.isArray(ex.variants)) {
        if (!ex.variants.some((v) => v.id === 'dahei')) ex.variants.unshift(daheiVar);
        doc = ex;
      }
    } catch { /* fallback clean */ }
  }
  atomicWriteJson(dstJson, stripPackUrls(doc));
}

function ensureInitialDaheiSeeded(force = false) {
  const marker = path.join(HOME_DIR, '.dahei-seeded');
  const dstJson = path.join(PACKS_DIR, 'dahei', 'pack.json');
  if (!force && (fs.existsSync(marker) || fs.existsSync(dstJson))) return;
  seedDaheiFromTemplate();
  try { fs.writeFileSync(marker, '1\n', 'utf8'); } catch { /* ignore */ }
}

function scanPacks() {
  ensureInitialDaheiSeeded(false);
  const readDirPacks = () => {
    const out = [];
    try {
      for (const ent of fs.readdirSync(PACKS_DIR, { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
        if (!ent.isDirectory() || !isValidId(ent.name)) continue;
        const pj = path.join(PACKS_DIR, ent.name, 'pack.json');
        if (!fs.existsSync(pj)) continue;
        try {
          const raw = JSON.parse(fs.readFileSync(pj, 'utf8'));
          if (raw && Array.isArray(raw.variants) && raw.variants.length > 0) {
            out.push(enrichPack({ ...raw, id: ent.name, isTemplate: false }, false));
          }
        } catch { /* skip broken pack */ }
      }
    } catch { /* ignore */ }
    return out;
  };
  let list = readDirPacks();
  if (list.length === 0) {
    ensureInitialDaheiSeeded(true);
    list = readDirPacks();
  }
  list.sort((a, b) => {
    const aInit = a.id === 'dahei';
    const bInit = b.id === 'dahei';
    if (aInit !== bInit) return aInit ? 1 : -1;
    return a.id.localeCompare(b.id);
  });
  return list;
}

function decodeBase64Payload(raw) {
  if (!raw || typeof raw !== 'string') return null;
  const idx = raw.indexOf(',');
  const b64 = idx >= 0 && raw.slice(0, idx).includes('base64') ? raw.slice(idx + 1) : raw;
  const buf = Buffer.from(b64.replace(/\s+/g, ''), 'base64');
  return buf.length > 0 ? buf : null;
}

function detectImageExt(buf) {
  if (!buf || buf.length < 12) return '.png';
  if (buf[0] === 0x52 && buf[1] === 0x49 && buf[2] === 0x46 && buf[3] === 0x46 && buf.subarray(8, 12).toString('ascii') === 'WEBP') return '.webp';
  if (buf[0] === 0x47 && buf[1] === 0x49 && buf[2] === 0x46) return '.gif';
  if (buf[0] === 0xff && buf[1] === 0xd8) return '.jpg';
  return '.png';
}

function stripPackUrls(pack) {
  return {
    id: pack.id,
    name: pack.name,
    slotLabel: pack.slotLabel || pack.name,
    type: pack.type || 'sprite',
    defaultVariant: pack.defaultVariant,
    variants: pack.variants.map(({ thumbUrl, assetUrl, ...rest }) => rest),
  };
}

// Runtime state
let settings = loadSettings();
let packs = scanPacks();
let currentStatus = 'idle';
let clientSource = 'standalone';
let telemetry = {
  contextUsed: 0, contextLimit: 200000, contextPercent: 0,
  overallTokPerSec: 0, streamTokPerSec: 0, ttftSec: 0, outputTokens: 0, compacted: false,
};
let subagents = [];
const pendingApprovals = new Map();
const sseClients = new Set();

function broadcastSSE(type, data) {
  const msg = `event: ${type}\ndata: ${JSON.stringify(data)}\n\n`;
  for (const res of sseClients) {
    try { res.write(msg); } catch { sseClients.delete(res); }
  }
}

function buildState() {
  const activePack = packs.find((p) => p.id === settings.packId) || packs[0] || null;
  return {
    ok: true,
    settings,
    packs,
    activePack,
    status: currentStatus,
    telemetry,
    subagents,
    pendingApprovals: Array.from(pendingApprovals.values()).map((a) => a.request),
    clientSource,
  };
}

function isAllowedOrigin(origin) {
  if (!origin) return true;
  const low = String(origin).trim().toLowerCase();
  return low === `http://127.0.0.1:${PORT}` || low === `http://localhost:${PORT}` || low === 'null';
}

function sendJson(res, status, obj, origin = '') {
  const body = Buffer.from(JSON.stringify(obj), 'utf8');
  const cors = origin && isAllowedOrigin(origin) ? origin : `http://127.0.0.1:${PORT}`;
  res.writeHead(status, {
    'Content-Type': 'application/json; charset=utf-8',
    'Content-Length': body.length,
    'Cache-Control': 'no-store',
    'Access-Control-Allow-Origin': cors,
    'X-Content-Type-Options': 'nosniff',
  });
  res.end(body);
}

function sendFile(res, filePath, cacheControl = 'private, max-age=120') {
  const ext = path.extname(filePath).toLowerCase();
  const body = fs.readFileSync(filePath);
  res.writeHead(200, {
    'Content-Type': MIME_MAP[ext] || 'application/octet-stream',
    'Content-Length': body.length,
    'Cache-Control': cacheControl,
    'X-Content-Type-Options': 'nosniff',
  });
  res.end(body);
}

function readJsonBody(req, maxBytes = 160 * 1024 * 1024) {
  return new Promise((resolve, reject) => {
    const chunks = [];
    let total = 0;
    req.on('data', (c) => {
      total += c.length;
      if (total > maxBytes) {
        req.destroy();
        reject(Object.assign(new Error('请求体过大'), { statusCode: 413 }));
        return;
      }
      chunks.push(c);
    });
    req.on('end', () => {
      const raw = Buffer.concat(chunks).toString('utf8').trim();
      if (!raw) return resolve({});
      try { resolve(JSON.parse(raw)); } catch { reject(Object.assign(new Error('JSON 格式无效'), { statusCode: 400 })); }
    });
    req.on('error', reject);
  });
}

function ensureValidActiveSelection() {
  const pack = packs.find((p) => p.id === settings.packId) || packs[0];
  if (!pack) return;
  settings.packId = pack.id;
  if (!pack.variants.some((v) => v.id === settings.variantId)) {
    settings.variantId = pack.defaultVariant || pack.variants[0]?.id || 'dahei';
  }
}

function assertSafeExternalHttpsUrl(rawUrl) {
  let u;
  try { u = new URL(rawUrl); } catch { throw Object.assign(new Error('接口地址格式无效'), { statusCode: 400 }); }
  const host = (u.hostname || '').toLowerCase();
  if (u.protocol !== 'https:' || !host || host === 'localhost' || host === '127.0.0.1' || host === '::1'
      || host.endsWith('.local') || /^10\./.test(host) || /^192\.168\./.test(host) || /^169\.254\./.test(host) || /^172\.(1[6-9]|2\d|3[01])\./.test(host)) {
    throw Object.assign(new Error('生图接口地址必须为合法公网 HTTPS 地址'), { statusCode: 400 });
  }
  return u.toString();
}

let cachedPyBin;
function findPythonWithImaging() {
  if (cachedPyBin !== undefined) return cachedPyBin;
  const cands = [process.env.MEOW_PYTHON, 'python3', 'python'].filter(Boolean);
  for (const bin of cands) {
    try {
      const r = spawnSync(bin, ['-c', 'import PIL.Image, numpy, scipy; print("OK")'], { timeout: 3500, windowsHide: true });
      if (r.status === 0) { cachedPyBin = bin; return bin; }
    } catch { /* try next */ }
  }
  cachedPyBin = '';
  return '';
}

function resolveToolScript(name) {
  const homeP = path.join(HOME_DIR, 'tools', name);
  if (fs.existsSync(homeP)) return homeP;
  const repoP = path.join(TOOLS_DIR, name);
  return fs.existsSync(repoP) ? repoP : '';
}

function runPythonJsonAsync(scriptPath, args, cfgObj, tmpDir) {
  const pyBin = findPythonWithImaging();
  if (!pyBin) return Promise.reject(Object.assign(new Error('本机 Python 图像环境（Pillow / NumPy / SciPy）暂未就绪'), { statusCode: 400 }));
  if (!scriptPath) return Promise.reject(Object.assign(new Error('缺少本地图像脚本组件'), { statusCode: 500 }));
  const cfgPath = path.join(tmpDir, `cfg-${crypto.randomBytes(3).toString('hex')}.json`);
  fs.writeFileSync(cfgPath, JSON.stringify(cfgObj), 'utf8');
  return new Promise((resolve, reject) => {
    const child = spawn(pyBin, [scriptPath, ...args, '--config', cfgPath], {
      env: { ...process.env, PYTHONDONTWRITEBYTECODE: '1' },
      stdio: ['ignore', 'pipe', 'pipe'],
      windowsHide: true,
    });
    let out = '', err = '';
    child.stdout.on('data', (c) => { out += c.toString('utf8'); });
    child.stderr.on('data', (c) => { err += c.toString('utf8'); });
    child.on('error', (e) => reject(Object.assign(new Error(`调用图像组件失败：${e.message}`), { statusCode: 500 })));
    child.on('close', (code) => {
      const last = out.trim().split('\n').pop() || '';
      try {
        const parsed = JSON.parse(last);
        if (code === 0 && parsed.ok !== false) return resolve(parsed);
        return reject(Object.assign(new Error(parsed.error || '图像处理失败'), { statusCode: 400 }));
      } catch {
        return reject(Object.assign(new Error(err.trim().slice(0, 200) || '图像分析处理失败'), { statusCode: 400 }));
      }
    });
  });
}

function materializeUploadInputs(body, tmpDir) {
  const rawList = Array.isArray(body.files) ? body.files : (Array.isArray(body.inputs) ? body.inputs : []);
  const files = [];
  let idx = 0;
  const pushOne = (item, defRole = '') => {
    if (idx >= 16) throw Object.assign(new Error('一次最多上传 16 张图片'), { statusCode: 400 });
    const raw = typeof item === 'string' ? item : (item?.dataUrl || item?.imageDataUrl || item?.imageBase64 || item?.base64 || '');
    const buf = decodeBase64Payload(raw);
    if (!buf) return null;
    const p = path.join(tmpDir, `in_${idx}${detectImageExt(buf)}`);
    fs.writeFileSync(p, buf);
    idx += 1;
    const picked = (typeof item === 'object' ? (item.manualRole || item.roleHint || item.role || '') : '') || defRole;
    const roleHint = picked === 'auto' ? '' : picked;
    return { path: p, name: (typeof item === 'object' && item?.name) || `img_${idx}.png`, roleHint, manualRole: roleHint };
  };
  if (body.facets && typeof body.facets === 'object') {
    const outFacets = { flipSide: Boolean(body.flipSide || body.facets.flipSide) };
    let any = false;
    for (const r of ['front', 'left_side', 'right_side', 'back', 'top', 'face_closeup', 'action', 'side', 'extras']) {
      if (!body.facets[r]) continue;
      const arr = Array.isArray(body.facets[r]) ? body.facets[r] : [body.facets[r]];
      const built = arr.map((it) => pushOne(it, r === 'extras' ? 'action' : r)).filter(Boolean);
      if (built.length) { outFacets[r] = built; files.push(...built); any = true; }
    }
    if (any) return { files, facets: outFacets };
  }
  for (const it of rawList) {
    const m = pushOne(it, '');
    if (m) files.push(m);
  }
  if (!files.length) throw Object.assign(new Error('请先上传至少一张猫咪照片'), { statusCode: 400 });
  return { files, facets: null };
}

function resolveStyleRefForPipeline(rawStyleRef, tmpDir) {
  const daheiSheet = path.join(TEMPLATES_DIR, 'dahei', 'spritesheet.webp');
  const daheiThumb = path.join(TEMPLATES_DIR, 'dahei', 'thumbs', 'dahei.png');
  const fallback = { type: 'template', name: '大黑', style_text: '', atlas_path: fs.existsSync(daheiSheet) ? daheiSheet : '', path: fs.existsSync(daheiSheet) ? daheiSheet : daheiThumb, thumb_path: fs.existsSync(daheiThumb) ? daheiThumb : '' };
  if (!rawStyleRef || typeof rawStyleRef !== 'object') return fallback;
  const kind = String(rawStyleRef.type || 'template').toLowerCase();
  const styleText = String(rawStyleRef.styleText || rawStyleRef.style_text || '').trim();
  if (kind === 'text-only' || kind === 'none') return { type: 'none', name: styleText || '自定义画风', style_text: styleText, atlas_path: '', path: '', thumb_path: '' };
  if (kind === 'custom') {
    const buf = decodeBase64Payload(rawStyleRef.dataUrl || rawStyleRef.imageBase64);
    if (buf) {
      const p = path.join(tmpDir, `custom_style${detectImageExt(buf)}`);
      fs.writeFileSync(p, buf);
      return { type: 'custom', name: styleText || '自定义画风', style_text: styleText, atlas_path: '', path: p, thumb_path: p };
    }
  }
  if (kind === 'variant' && isValidId(rawStyleRef.packId) && isValidId(rawStyleRef.variantId)) {
    const pObj = packs.find((p) => p.id === rawStyleRef.packId);
    const vObj = pObj?.variants?.find((v) => v.id === rawStyleRef.variantId);
    const assetPath = vObj ? resolveSafeChild(path.join(PACKS_DIR, pObj.id), vObj.asset) : null;
    if (assetPath) return { type: 'variant', name: vObj.name, style_text: styleText, atlas_path: assetPath, path: assetPath, thumb_path: '' };
  }
  return styleText ? { ...fallback, style_text: styleText } : fallback;
}

function saveSynthesizedAtlas(body, outPng, outThumb, recLayout = 'codex-v2-8x11', suggestedColor = '#005B36') {
  const packId = isValidId(body.packId) && body.packId !== '__new__' ? body.packId : makeSlug(body.packName || body.name, 'my-cats');
  const catName = String(body.variantName || body.name || '新猫咪').trim() || '新猫咪';
  const variantId = isValidId(body.variantId) ? body.variantId : makeSlug(catName, 'cat');
  const layout = ['codex-v2-8x11', 'compact-4x3', 'single-image'].includes(recLayout) ? recLayout : 'codex-v2-8x11';
  const cols = layout === 'codex-v2-8x11' ? 8 : (layout === 'compact-4x3' ? 4 : 1);
  const rows = layout === 'codex-v2-8x11' ? 11 : (layout === 'compact-4x3' ? 3 : 1);
  const packDir = path.join(PACKS_DIR, packId);
  const assetRel = `${variantId}/spritesheet.png`;
  const thumbRel = `thumbs/${variantId}.png`;
  fs.mkdirSync(path.join(packDir, variantId), { recursive: true });
  fs.mkdirSync(path.join(packDir, 'thumbs'), { recursive: true });
  fs.copyFileSync(outPng, path.join(packDir, assetRel));
  if (fs.existsSync(outThumb)) fs.copyFileSync(outThumb, path.join(packDir, thumbRel));
  const pj = path.join(packDir, 'pack.json');
  const title = String(body.packName || '我的猫咪').trim() || '我的猫咪';
  let doc = { id: packId, name: title, slotLabel: title, type: 'sprite', defaultVariant: variantId, variants: [] };
  if (fs.existsSync(pj)) { try { doc = JSON.parse(fs.readFileSync(pj, 'utf8')); } catch {} }
  const nextVar = { id: variantId, name: catName, color: String(body.color || suggestedColor || '#005B36'), thumb: thumbRel, asset: assetRel, layout, frameWidth: 192, frameHeight: 208, cols, rows, asymmetric: body.asymmetric ?? true };
  doc.variants = [...(doc.variants || []).filter((v) => v.id !== variantId), nextVar];
  if (!doc.defaultVariant) doc.defaultVariant = variantId;
  atomicWriteJson(pj, stripPackUrls(doc));
  packs = scanPacks();
  if (body.activate !== false) {
    settings.packId = packId; settings.variantId = variantId; settings.petHidden = false;
    atomicWriteJson(SETTINGS_PATH, settings);
  }
  broadcastSSE('state', buildState());
  const outPack = packs.find((p) => p.id === packId);
  return { pack: outPack, variant: outPack?.variants.find((v) => v.id === variantId) };
}

async function handleAiGenerate(body) {
  const provider = String(body.provider || 'gemini').toLowerCase();
  const apiKey = String(body.apiKey || '').trim();
  if (!apiKey) throw Object.assign(new Error('请先填写生图接口密钥'), { statusCode: 400 });
  const layout = body.layout === 'codex-v2-8x11' ? 'codex-v2-8x11' : 'compact-4x3';
  const basePrompt = String(body.prompt || `Generate a clean transparent-background pixel/2D sprite sheet (${layout}) of this cat.`);
  const prompt = body.row !== undefined && body.row !== null ? `${basePrompt}（仅重绘第 ${body.row} 行动作）` : basePrompt;

  if (provider === 'gemini') {
    const model = String(body.model || 'gemini-2.5-flash-image').trim();
    const base = String(body.baseUrl || 'https://generativelanguage.googleapis.com').replace(/\/+$/, '');
    const targetUrl = assertSafeExternalHttpsUrl(`${base}/v1beta/models/${encodeURIComponent(model)}:generateContent`);
    const parts = [{ text: prompt }];
    const refRaw = body.referenceImageBase64 || body.imageBase64;
    const refBuf = decodeBase64Payload(refRaw);
    if (refBuf) parts.push({ inlineData: { mimeType: 'image/png', data: refBuf.toString('base64') } });
    const resp = await fetch(targetUrl, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'x-goog-api-key': apiKey },
      body: JSON.stringify({ contents: [{ parts }], generationConfig: { responseModalities: ['TEXT', 'IMAGE'] } }),
    });
    const data = await resp.json();
    if (!resp.ok) throw Object.assign(new Error(data?.error?.message || `生图接口返回 ${resp.status}`), { statusCode: 502 });
    const candParts = data?.candidates?.[0]?.content?.parts || [];
    const imgPart = candParts.find((p) => p?.inlineData?.data);
    if (!imgPart) throw Object.assign(new Error('模型未返回图片数据'), { statusCode: 502 });
    const b64 = imgPart.inlineData.data;
    return { ok: true, pngBase64: b64, imageBase64: b64, mimeType: imgPart.inlineData.mimeType || 'image/png', layout };
  }

  const base = String(body.baseUrl || 'https://api.openai.com/v1').replace(/\/+$/, '');
  const model = String(body.model || 'gpt-image-1').trim();
  const targetUrl = assertSafeExternalHttpsUrl(`${base}/images/generations`);
  const resp = await fetch(targetUrl, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${apiKey}` },
    body: JSON.stringify({ model, prompt, size: '1024x1024', response_format: 'b64_json' }),
  });
  const data = await resp.json();
  if (!resp.ok) throw Object.assign(new Error(data?.error?.message || `生图接口返回 ${resp.status}`), { statusCode: 502 });
  const item = data?.data?.[0];
  if (item?.b64_json) return { ok: true, pngBase64: item.b64_json, imageBase64: item.b64_json, mimeType: 'image/png', layout };
  if (item?.url) {
    const imgUrl = assertSafeExternalHttpsUrl(item.url);
    const imgResp = await fetch(imgUrl);
    const arr = Buffer.from(await imgResp.arrayBuffer());
    const b64 = arr.toString('base64');
    return { ok: true, pngBase64: b64, imageBase64: b64, mimeType: 'image/png', layout };
  }
  throw Object.assign(new Error('接口未返回有效图片'), { statusCode: 502 });
}

const server = http.createServer(async (req, res) => {
  const reqOrigin = String(req.headers.origin || '');
  if (!isAllowedOrigin(reqOrigin)) {
    return sendJson(res, 403, { ok: false, error: '禁止跨站来源访问本地回环服务' });
  }
  if (req.method === 'OPTIONS') {
    const cors = reqOrigin && isAllowedOrigin(reqOrigin) ? reqOrigin : `http://127.0.0.1:${PORT}`;
    res.writeHead(204, {
      'Access-Control-Allow-Origin': cors,
      'Access-Control-Allow-Methods': 'GET, POST, OPTIONS',
      'Access-Control-Allow-Headers': 'Content-Type',
    });
    res.end();
    return;
  }

  const rawUrl = req.url || '/';
  let pathname = '/';
  let searchParams = new URLSearchParams();
  try {
    const parsed = new URL(rawUrl, `http://127.0.0.1:${PORT}`);
    pathname = decodeURIComponent(parsed.pathname);
    searchParams = parsed.searchParams;
  } catch {
    sendJson(res, 400, { ok: false, error: '非法请求路径' });
    return;
  }

  // Raw path traversal pre-check (catches encoded ..%2f before URL normalization too)
  if (/(?:^|[\\/])\.\.(?:[\\/]|$)/i.test(rawUrl) || /%2e%2e/i.test(rawUrl)) {
    sendJson(res, 403, { ok: false, error: '禁止越界路径访问' });
    return;
  }

  try {
    if (req.method === 'GET' && pathname === '/health') {
      return sendJson(res, 200, {
        ok: true,
        engine: 'windows-node',
        version: VERSION,
        pid: process.pid,
        port: PORT,
        clientSource,
        petHidden: settings.petHidden,
        uptimeSec: Math.floor((Date.now() - STARTED_AT) / 1000),
      });
    }

    if (req.method === 'GET' && pathname === '/api/state') {
      return sendJson(res, 200, buildState());
    }

    if (req.method === 'GET' && pathname === '/api/stream') {
      res.writeHead(200, {
        'Content-Type': 'text/event-stream; charset=utf-8',
        'Cache-Control': 'no-cache',
        Connection: 'keep-alive',
        'Access-Control-Allow-Origin': '*',
      });
      res.write(`event: state\ndata: ${JSON.stringify(buildState())}\n\n`);
      sseClients.add(res);
      req.on('close', () => sseClients.delete(res));
      return;
    }

    if (req.method === 'GET' && pathname === '/api/packs') {
      return sendJson(res, 200, { ok: true, packs });
    }

    if (req.method === 'POST' && pathname === '/api/packs/reload') {
      packs = scanPacks();
      ensureValidActiveSelection();
      broadcastSSE('state', buildState());
      return sendJson(res, 200, { ok: true, packs });
    }

    if (req.method === 'POST' && pathname === '/api/packs/open-dir') {
      fs.mkdirSync(PACKS_DIR, { recursive: true });
      const cmd = process.platform === 'win32' ? 'explorer.exe' : (process.platform === 'darwin' ? 'open' : 'xdg-open');
      try { spawn(cmd, [PACKS_DIR], { detached: true, stdio: 'ignore' }).unref(); } catch {}
      return sendJson(res, 200, { ok: true });
    }

    if (req.method === 'POST' && pathname === '/api/settings') {
      const patch = await readJsonBody(req);
      settings = sanitizeSettings({ ...settings, ...patch });
      ensureValidActiveSelection();
      atomicWriteJson(SETTINGS_PATH, settings);
      broadcastSSE('state', buildState());
      return sendJson(res, 200, { ok: true, settings });
    }

    if (req.method === 'POST' && pathname === '/api/event') {
      const ev = await readJsonBody(req);
      if (ev.source && settings.clientFilter !== 'auto' && settings.clientFilter !== 'standalone' && settings.clientFilter !== ev.source) {
        return sendJson(res, 200, { ok: true, ignored: true });
      }
      if (ev.source) clientSource = String(ev.source);
      if (ev.telemetry && typeof ev.telemetry === 'object') {
        telemetry = { ...telemetry, ...ev.telemetry };
        if (telemetry.contextLimit > 0 && ev.telemetry.contextUsed != null && ev.telemetry.contextPercent == null) {
          telemetry.contextPercent = Math.min(100, Number(((telemetry.contextUsed / telemetry.contextLimit) * 100).toFixed(1)));
        }
      }
      const evName = String(ev.event || '').toLowerCase();
      if ((evName === 'subagentstart' || evName === 'subagentupdate') && ev.subagent?.id) {
        subagents = [...subagents.filter((s) => s.id !== ev.subagent.id), { ...ev.subagent, updatedAt: Date.now() }];
      } else if (evName === 'subagentend' && ev.subagent?.id) {
        subagents = subagents.filter((s) => s.id !== ev.subagent.id);
      } else if (ev.status) {
        currentStatus = String(ev.status);
      } else if (evName === 'preinvocation' || evName === 'sessionstart') {
        currentStatus = 'thinking';
      } else if (evName === 'pretooluse') {
        currentStatus = 'working';
      } else if (evName === 'posttooluse') {
        currentStatus = 'reading';
      } else if (evName === 'postinvocation' || evName === 'stop') {
        currentStatus = 'idle';
      }
      broadcastSSE('event', { ...ev, state: buildState() });
      return sendJson(res, 200, { ok: true });
    }

    if (req.method === 'POST' && pathname === '/api/approval/request') {
      const input = await readJsonBody(req);
      if (!settings.safetyGateEnabled) {
        return sendJson(res, 200, { ok: true, decision: 'allow', allowed: true, auto: true });
      }
      const id = String(input.id || `apr-${Date.now()}-${crypto.randomBytes(2).toString('hex')}`);
      const timeoutMs = Number(input.timeoutMs) > 0
        ? Math.min(120000, Math.max(500, Number(input.timeoutMs)))
        : (Number(input.timeoutSec) > 0 ? Math.min(120000, Math.max(500, Number(input.timeoutSec) * 1000)) : 30000);
      const request = {
        id,
        command: String(input.command || ''),
        title: input.title || '高危命令确认',
        summary: input.summary || '',
        toolName: input.toolName || 'run_command',
        source: input.source || clientSource,
        riskReason: input.riskReason || '',
        createdAt: Date.now(),
        timeoutSec: timeoutMs / 1000,
      };
      const decision = await new Promise((resolve) => {
        const timer = setTimeout(() => {
          pendingApprovals.delete(id);
          broadcastSSE('state', buildState());
          resolve({ decision: 'deny', auto: true });
        }, timeoutMs);
        pendingApprovals.set(id, {
          request,
          resolve: (dec) => {
            clearTimeout(timer);
            pendingApprovals.delete(id);
            broadcastSSE('state', buildState());
            resolve({ decision: dec, auto: false });
          },
        });
        broadcastSSE('approval', request);
      });
      return sendJson(res, 200, { ok: true, id, decision: decision.decision, allowed: decision.decision === 'allow', auto: decision.auto });
    }

    if (req.method === 'POST' && pathname === '/api/approval/respond') {
      const body = await readJsonBody(req);
      const entry = pendingApprovals.get(String(body.id || ''));
      if (!entry) return sendJson(res, 404, { ok: false, error: '审批请求不存在或已超时' });
      const dec = ['allow', 'approved'].includes(String(body.decision || '').toLowerCase()) ? 'allow' : 'deny';
      entry.resolve(dec);
      return sendJson(res, 200, { ok: true, id: body.id, decision: dec });
    }

    if (req.method === 'POST' && pathname === '/api/subagents/test') {
      subagents = [
        { id: 'demo-1', role: '代码探索猫', status: 'working', progressText: '检索目录中', startedAt: Date.now() },
        { id: 'demo-2', role: '休眠待命猫', status: 'waiting', progressText: '待命小憩', startedAt: Date.now() },
      ];
      broadcastSSE('state', buildState());
      return sendJson(res, 200, { ok: true, subagents });
    }

    if (req.method === 'POST' && pathname === '/api/subagents/clear') {
      subagents = [];
      broadcastSSE('state', buildState());
      return sendJson(res, 200, { ok: true, subagents });
    }

    if (req.method === 'POST' && pathname === '/api/reset-position') {
      return sendJson(res, 200, { ok: true });
    }

    if (req.method === 'POST' && pathname === '/api/quit') {
      sendJson(res, 200, { ok: true });
      setTimeout(() => process.exit(0), 60);
      return;
    }

    if (req.method === 'POST' && pathname === '/api/workshop/cutout') {
      const body = await readJsonBody(req);
      const buf = decodeBase64Payload(body.imageBase64);
      if (!buf) return sendJson(res, 400, { ok: false, error: '缺少有效图片数据' });
      return sendJson(res, 200, {
        ok: true,
        pngBase64: buf.toString('base64'),
        usedVision: false,
        fallbackClientCanvas: true,
      });
    }

    if (req.method === 'POST' && pathname === '/api/workshop/import') {
      const body = await readJsonBody(req);
      const packId = isValidId(body.packId) ? body.packId : makeSlug(body.packName, 'my-cats');
      const catName = String(body.variantName || body.name || '新猫咪').trim() || '新猫咪';
      const variantId = isValidId(body.variantId) ? body.variantId : makeSlug(catName, 'cat');
      const imgBuf = decodeBase64Payload(body.spritesheetBase64 || body.pngBase64 || body.imageBase64);
      if (!imgBuf) return sendJson(res, 400, { ok: false, error: '缺少精灵图或照片数据' });
      const thumbBuf = decodeBase64Payload(body.thumbBase64) || imgBuf;
      const layout = ['codex-v2-8x11', 'compact-4x3', 'single-image'].includes(body.layout) ? body.layout : 'single-image';
      const cols = Number(body.cols) || (layout === 'codex-v2-8x11' ? 8 : layout === 'compact-4x3' ? 4 : 1);
      const rows = Number(body.rows) || (layout === 'codex-v2-8x11' ? 11 : layout === 'compact-4x3' ? 3 : 1);
      const frameWidth = Number(body.frameWidth) || 192;
      const frameHeight = Number(body.frameHeight) || 208;

      const ext = detectImageExt(imgBuf);
      const packDir = path.join(PACKS_DIR, packId);
      const assetRel = `${variantId}/spritesheet${ext}`;
      const thumbRel = `thumbs/${variantId}${detectImageExt(thumbBuf)}`;
      fs.mkdirSync(path.join(packDir, variantId), { recursive: true });
      fs.mkdirSync(path.join(packDir, 'thumbs'), { recursive: true });
      fs.writeFileSync(path.join(packDir, assetRel), imgBuf);
      fs.writeFileSync(path.join(packDir, thumbRel), thumbBuf);

      const pj = path.join(packDir, 'pack.json');
      let doc = { id: packId, name: String(body.packName || packId), slotLabel: String(body.packName || packId), type: 'sprite', defaultVariant: variantId, variants: [] };
      if (fs.existsSync(pj)) {
        try { doc = JSON.parse(fs.readFileSync(pj, 'utf8')); } catch { /* overwrite clean */ }
      }
      const nextVar = {
        id: variantId, name: catName, color: String(body.color || '#F59E0B'),
        thumb: thumbRel, asset: assetRel, layout, frameWidth, frameHeight, cols, rows,
        asymmetric: body.asymmetric ?? (layout === 'codex-v2-8x11'),
      };
      doc.variants = [...(Array.isArray(doc.variants) ? doc.variants.filter((v) => v.id !== variantId) : []), nextVar];
      if (!doc.defaultVariant) doc.defaultVariant = variantId;
      atomicWriteJson(pj, stripPackUrls(doc));
      packs = scanPacks();
      if (body.activate !== false) {
        settings.packId = packId;
        settings.variantId = variantId;
        atomicWriteJson(SETTINGS_PATH, settings);
      }
      broadcastSSE('state', buildState());
      const outPack = packs.find((p) => p.id === packId);
      return sendJson(res, 200, { ok: true, pack: outPack, variant: outPack?.variants.find((v) => v.id === variantId) });
    }

    if (req.method === 'POST' && pathname === '/api/workshop/pack/rename') {
      const body = await readJsonBody(req);
      if (!isValidId(body.packId)) return sendJson(res, 400, { ok: false, error: '分组标识无效' });
      const pj = path.join(PACKS_DIR, body.packId, 'pack.json');
      if (!fs.existsSync(pj)) return sendJson(res, 404, { ok: false, error: '猫包不存在' });
      const doc = JSON.parse(fs.readFileSync(pj, 'utf8'));
      const newName = String(body.variantName || body.name || '').trim();
      if (!newName) return sendJson(res, 400, { ok: false, error: '名称不能为空' });
      if (body.variantId) {
        const v = (doc.variants || []).find((x) => x.id === body.variantId);
        if (!v) return sendJson(res, 404, { ok: false, error: '猫咪不存在' });
        v.name = newName;
      } else {
        doc.name = newName;
        doc.slotLabel = newName;
      }
      atomicWriteJson(pj, stripPackUrls(doc));
      packs = scanPacks();
      broadcastSSE('state', buildState());
      return sendJson(res, 200, { ok: true, packs });
    }

    if (req.method === 'POST' && pathname === '/api/workshop/pack/delete') {
      const body = await readJsonBody(req);
      if (!isValidId(body.packId)) return sendJson(res, 400, { ok: false, error: '分组标识无效' });
      const totalVariants = packs.reduce((acc, p) => acc + (p.variants?.length || 0), 0);
      const targetPack = packs.find((p) => p.id === body.packId);
      if (!targetPack) return sendJson(res, 404, { ok: false, error: '猫包不存在' });
      const removingCount = body.variantId
        ? (targetPack.variants.some((v) => v.id === body.variantId) ? 1 : 0)
        : targetPack.variants.length;
      if (totalVariants - removingCount < 1) {
        return sendJson(res, 400, { ok: false, error: '桌面至少需保留 1 只猫咪，请先添加其他猫咪后再删除最后一只' });
      }
      const packDir = path.join(PACKS_DIR, body.packId);
      const pj = path.join(packDir, 'pack.json');
      if (!fs.existsSync(pj)) return sendJson(res, 404, { ok: false, error: '猫包不存在' });
      if (body.variantId) {
        if (!isValidId(body.variantId)) return sendJson(res, 403, { ok: false, error: '非法角色标识' });
        const doc = JSON.parse(fs.readFileSync(pj, 'utf8'));
        const rem = (doc.variants || []).find((v) => v.id === body.variantId);
        doc.variants = (doc.variants || []).filter((v) => v.id !== body.variantId);
        const varSubDir = path.resolve(packDir, body.variantId);
        if (varSubDir.startsWith(path.resolve(packDir) + path.sep) && fs.existsSync(varSubDir)) {
          fs.rmSync(varSubDir, { recursive: true, force: true });
        } else if (rem?.asset) {
          const a = resolveSafeChild(packDir, rem.asset);
          if (a) fs.rmSync(a, { force: true });
        }
        if (rem?.thumb) {
          const t = resolveSafeChild(packDir, rem.thumb);
          if (t) fs.rmSync(t, { force: true });
        }
        if (doc.variants.length === 0) {
          fs.rmSync(packDir, { recursive: true, force: true });
        } else {
          if (!doc.variants.some((v) => v.id === doc.defaultVariant)) doc.defaultVariant = doc.variants[0].id;
          atomicWriteJson(pj, stripPackUrls(doc));
        }
      } else {
        fs.rmSync(packDir, { recursive: true, force: true });
      }
      packs = scanPacks();
      ensureValidActiveSelection();
      atomicWriteJson(SETTINGS_PATH, settings);
      broadcastSSE('state', buildState());
      return sendJson(res, 200, { ok: true, packs });
    }

    if (req.method === 'POST' && pathname === '/api/workshop/pack/restore-dahei') {
      seedDaheiFromTemplate();
      packs = scanPacks();
      broadcastSSE('state', buildState());
      return sendJson(res, 200, { ok: true, packs });
    }

    if (req.method === 'POST' && pathname === '/api/workshop/pack/move') {
      const body = await readJsonBody(req);
      if (!isValidId(body.packId) || !isValidId(body.variantId)) {
        return sendJson(res, 400, { ok: false, error: '源分组或角色标识无效' });
      }
      const rawTargetId = typeof body.targetPackId === 'string' ? body.targetPackId.trim() : '';
      let targetPackId = '';
      if (rawTargetId) {
        if (!isValidId(rawTargetId)) return sendJson(res, 400, { ok: false, error: '目标分组标识无效' });
        targetPackId = rawTargetId;
      } else {
        targetPackId = makeSlug(body.targetPackName, 'group');
      }
      if (!isValidId(targetPackId)) return sendJson(res, 400, { ok: false, error: '目标分组标识无效' });
      if (body.packId === targetPackId) {
        return sendJson(res, 200, { ok: true, packs, moved: { fromPackId: body.packId, fromVariantId: body.variantId, toPackId: targetPackId, toVariantId: body.variantId } });
      }
      const srcDir = path.join(PACKS_DIR, body.packId);
      const srcJson = path.join(srcDir, 'pack.json');
      if (!fs.existsSync(srcJson)) return sendJson(res, 404, { ok: false, error: '源猫包不存在' });
      const srcDoc = JSON.parse(fs.readFileSync(srcJson, 'utf8'));
      const v = (srcDoc.variants || []).find((x) => x.id === body.variantId);
      if (!v) return sendJson(res, 404, { ok: false, error: '源猫咪不存在' });
      const dstDir = path.resolve(PACKS_DIR, targetPackId);
      const dstJson = path.join(dstDir, 'pack.json');
      const title = String(body.targetPackName || '').trim() || targetPackId;
      const dstDoc = fs.existsSync(dstJson)
        ? JSON.parse(fs.readFileSync(dstJson, 'utf8'))
        : { id: targetPackId, name: title, slotLabel: title, type: 'sprite', defaultVariant: v.id, variants: [] };

      const existingIds = new Set((dstDoc.variants || []).map((x) => x.id));
      let nextVarId = v.id;
      if (existingIds.has(nextVarId)) {
        let n = 2;
        while (true) {
          const suffix = `-${n}`;
          const cand = `${v.id.slice(0, Math.max(1, 64 - suffix.length))}${suffix}`;
          if (!existingIds.has(cand) && isValidId(cand)) {
            nextVarId = cand;
            break;
          }
          n++;
        }
      }

      const rawBase = path.posix.basename(String(v.asset || 'spritesheet.webp').replace(/\\/g, '/'));
      const assetBase = (!rawBase || rawBase === '.' || rawBase === '..') ? 'spritesheet.webp' : rawBase;
      const normAssetRel = `${nextVarId}/${assetBase}`;
      const dstAsset = path.resolve(dstDir, nextVarId, assetBase);
      if (!dstAsset.startsWith(dstDir + path.sep)) {
        return sendJson(res, 400, { ok: false, error: '目标精灵图路径越界' });
      }

      // 两阶段落盘：先复制资产并记录回滚列表，两份清单写完后再清理源文件
      const copiedDst = [];
      let srcAssetToRemove = null;
      let srcThumbToRemove = null;
      let normThumbRel = null;
      try {
        const srcAsset = resolveSafeChild(srcDir, v.asset);
        if (srcAsset && fs.existsSync(srcAsset)) {
          fs.mkdirSync(path.dirname(dstAsset), { recursive: true });
          fs.copyFileSync(srcAsset, dstAsset);
          copiedDst.push(dstAsset);
          srcAssetToRemove = srcAsset;
        }

        const srcThumb = v.thumb ? resolveSafeChild(srcDir, v.thumb) : null;
        if (srcThumb && fs.existsSync(srcThumb)) {
          const ext = path.posix.extname(String(v.thumb).replace(/\\/g, '/')) || '.png';
          const thumbName = `${nextVarId}${ext}`;
          const dstThumb = path.resolve(dstDir, 'thumbs', thumbName);
          if (!dstThumb.startsWith(dstDir + path.sep)) {
            throw Object.assign(new Error('目标缩略图路径越界'), { statusCode: 400 });
          }
          fs.mkdirSync(path.dirname(dstThumb), { recursive: true });
          fs.copyFileSync(srcThumb, dstThumb);
          copiedDst.push(dstThumb);
          srcThumbToRemove = srcThumb;
          normThumbRel = `thumbs/${thumbName}`;
        }

        const movedVariant = { ...v, id: nextVarId, asset: normAssetRel };
        if (normThumbRel) movedVariant.thumb = normThumbRel;
        else delete movedVariant.thumb;

        dstDoc.variants = [...(dstDoc.variants || []), movedVariant];
        if (!dstDoc.defaultVariant || !dstDoc.variants.some((x) => x.id === dstDoc.defaultVariant)) {
          dstDoc.defaultVariant = dstDoc.variants[0].id;
        }
        atomicWriteJson(dstJson, stripPackUrls(dstDoc));

        srcDoc.variants = srcDoc.variants.filter((x) => x.id !== v.id);
        if (srcDoc.variants.length > 0) {
          if (!srcDoc.variants.some((x) => x.id === srcDoc.defaultVariant)) {
            srcDoc.defaultVariant = srcDoc.variants[0].id;
          }
          atomicWriteJson(srcJson, stripPackUrls(srcDoc));
        }
      } catch (moveErr) {
        for (const f of copiedDst) { try { fs.rmSync(f, { force: true }); } catch {} }
        throw moveErr;
      }

      if (srcDoc.variants.length === 0) {
        fs.rmSync(srcDir, { recursive: true, force: true });
      } else {
        if (srcAssetToRemove) {
          fs.rmSync(srcAssetToRemove, { force: true });
          const srcAssetParent = path.dirname(srcAssetToRemove);
          if (srcAssetParent !== srcDir && srcAssetParent.startsWith(srcDir + path.sep)) {
            try { if (fs.readdirSync(srcAssetParent).length === 0) fs.rmdirSync(srcAssetParent); } catch {}
          }
        }
        if (srcThumbToRemove) fs.rmSync(srcThumbToRemove, { force: true });
      }

      if (settings.packId === body.packId && settings.variantId === v.id) {
        settings.packId = targetPackId;
        settings.variantId = nextVarId;
        atomicWriteJson(SETTINGS_PATH, settings);
      }
      packs = scanPacks();
      ensureValidActiveSelection();
      broadcastSSE('state', buildState());
      return sendJson(res, 200, {
        ok: true,
        packs,
        moved: { fromPackId: body.packId, fromVariantId: v.id, toPackId: targetPackId, toVariantId: nextVarId },
      });
    }

    if (req.method === 'POST' && pathname === '/api/workshop/frame/edit') {
      const body = await readJsonBody(req);
      if (!isValidId(body.packId)) return sendJson(res, 400, { ok: false, error: '分组标识无效' });
      const fullBuf = decodeBase64Payload(body.spritesheetBase64);
      if (!fullBuf) return sendJson(res, 400, { ok: false, error: '跨平台轻桥单帧编辑需要传入完整精灵图 spritesheetBase64' });
      const packDir = path.join(PACKS_DIR, body.packId);
      const doc = JSON.parse(fs.readFileSync(path.join(packDir, 'pack.json'), 'utf8'));
      const v = (doc.variants || []).find((x) => x.id === body.variantId);
      if (!v) return sendJson(res, 404, { ok: false, error: '猫咪不存在' });
      const target = resolveSafeChild(packDir, v.asset);
      if (!target) return sendJson(res, 403, { ok: false, error: '目标素材路径越界' });
      fs.writeFileSync(target, fullBuf);
      packs = scanPacks();
      broadcastSSE('state', buildState());
      return sendJson(res, 200, { ok: true, packs });
    }

    if (req.method === 'POST' && pathname === '/api/workshop/analyze') {
      const body = await readJsonBody(req);
      const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'meow-win-ana-'));
      try {
        const { files, facets } = materializeUploadInputs(body, tmpDir);
        const cfg = { layout: facets ? 'faceted' : (body.layout || 'auto'), flipSide: Boolean(body.flipSide), ...(facets ? { facets } : { inputs: files }) };
        const result = await runPythonJsonAsync(resolveToolScript('photo-synthesizer.py'), ['--analyze'], cfg, tmpDir);
        return sendJson(res, 200, result);
      } finally { fs.rmSync(tmpDir, { recursive: true, force: true }); }
    }

    if (req.method === 'POST' && pathname === '/api/workshop/synthesize') {
      const body = await readJsonBody(req);
      const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'meow-win-syn-'));
      try {
        const { files, facets } = materializeUploadInputs(body, tmpDir);
        const outPng = path.join(tmpDir, 'spritesheet.png'), outThumb = path.join(tmpDir, 'thumb.png');
        const cfg = { layout: facets ? 'faceted' : (body.layout || 'auto'), flipSide: Boolean(body.flipSide), asymmetric: body.asymmetric ?? true, atlas_png: outPng, thumb: outThumb, ...(facets ? { facets } : { inputs: files }) };
        const result = await runPythonJsonAsync(resolveToolScript('photo-synthesizer.py'), ['--build'], cfg, tmpDir);
        const saved = saveSynthesizedAtlas(body, outPng, outThumb, result.recommendedLayout, result.suggestedColor);
        return sendJson(res, 200, { ok: true, ...saved, mode: result.mode, modeLabel: result.modeLabel, warnings: result.warnings || [] });
      } finally { fs.rmSync(tmpDir, { recursive: true, force: true }); }
    }

    if (req.method === 'POST' && pathname === '/api/workshop/cartoon/prepare-bundle') {
      const body = await readJsonBody(req);
      const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'meow-win-bun-'));
      try {
        const { files } = materializeUploadInputs(body, tmpDir);
        const slug = makeSlug(body.catName || body.variantName, 'cat');
        const bundleDir = path.join(BUNDLES_DIR, `${slug}-${Date.now().toString(36).slice(-5)}`);
        fs.mkdirSync(bundleDir, { recursive: true });
        const cfg = { synthesizer_path: resolveToolScript('photo-synthesizer.py'), bundle_dir: bundleDir, client_id: body.clientId || 'workbuddy', cat_name: body.catName || '新猫咪', trait: body.trait || '', custom_prompt: body.customPrompt || '', asymmetric: body.asymmetric ?? true, files, inputs: files, style_ref: resolveStyleRefForPipeline(body.styleRef, tmpDir) };
        const result = await runPythonJsonAsync(resolveToolScript('cartoon_pipeline.py'), ['--action', 'prepare-bundle'], cfg, tmpDir);
        return sendJson(res, 200, { ...result, revealed: false });
      } finally { fs.rmSync(tmpDir, { recursive: true, force: true }); }
    }

    if (req.method === 'POST' && pathname === '/api/workshop/cartoon/generate') {
      const body = await readJsonBody(req);
      const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'meow-win-gen-'));
      try {
        const { files } = materializeUploadInputs(body, tmpDir);
        const sessionId = `cs-${crypto.randomBytes(6).toString('hex')}`;
        const sessionDir = path.join(SESSIONS_DIR, sessionId);
        fs.mkdirSync(sessionDir, { recursive: true });
        const cfg = { synthesizer_path: resolveToolScript('photo-synthesizer.py'), session_id: sessionId, session_dir: sessionDir, provider: String(body.provider || 'agy').toLowerCase(), mode: body.mode === 'full' ? 'full' : 'fast', cat_name: body.catName || '新猫咪', trait: body.trait || '', custom_prompt: body.customPrompt || '', asymmetric: body.asymmetric ?? true, api_key: body.apiKey || '', base_url: body.baseUrl || '', model: body.model || '', files, inputs: files, style_ref: resolveStyleRefForPipeline(body.styleRef, tmpDir) };
        const result = await runPythonJsonAsync(resolveToolScript('cartoon_pipeline.py'), ['--action', 'generate-cartoon'], cfg, tmpDir);
        return sendJson(res, 200, result);
      } finally { fs.rmSync(tmpDir, { recursive: true, force: true }); }
    }

    if (req.method === 'POST' && pathname === '/api/workshop/cartoon/import-result') {
      const body = await readJsonBody(req);
      const buf = decodeBase64Payload(body.imageDataUrl || body.dataUrl || body.imageBase64);
      if (!buf) return sendJson(res, 400, { ok: false, error: '请先拖入或粘贴模型画好的卡通图片' });
      const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'meow-win-imp-'));
      try {
        const sessionId = `cs-${crypto.randomBytes(6).toString('hex')}`;
        const sessionDir = path.join(SESSIONS_DIR, sessionId);
        fs.mkdirSync(sessionDir, { recursive: true });
        const inPath = path.join(sessionDir, `raw_result${detectImageExt(buf)}`);
        fs.writeFileSync(inPath, buf);
        const cfg = { synthesizer_path: resolveToolScript('photo-synthesizer.py'), session_id: sessionId, session_dir: sessionDir, image_path: inPath, name: body.name || 'cartoon.png', cat_name: body.catName || '新猫咪' };
        const result = await runPythonJsonAsync(resolveToolScript('cartoon_pipeline.py'), ['--action', 'import-result'], cfg, tmpDir);
        return sendJson(res, 200, result);
      } finally { fs.rmSync(tmpDir, { recursive: true, force: true }); }
    }

    if (req.method === 'POST' && pathname === '/api/workshop/cartoon/commit') {
      const body = await readJsonBody(req);
      if (!isValidId(body.sessionId)) return sendJson(res, 400, { ok: false, error: '缺少有效的预览会话编号' });
      const metaPath = path.join(SESSIONS_DIR, body.sessionId, 'session.json');
      if (!fs.existsSync(metaPath)) return sendJson(res, 400, { ok: false, error: '该次卡通预览已过期，请重新生成' });
      const meta = JSON.parse(fs.readFileSync(metaPath, 'utf8'));
      const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'meow-win-com-'));
      try {
        if ((meta.detectedKind === 'sheet-8x11' || meta.detectedKind === 'sheet-4x3') && meta.sheetPath && fs.existsSync(meta.sheetPath)) {
          const saved = saveSynthesizedAtlas(body, meta.sheetPath, meta.sheetPath, meta.detectedKind === 'sheet-8x11' ? 'codex-v2-8x11' : 'compact-4x3');
          return sendJson(res, 200, { ok: true, ...saved });
        }
        const outPng = path.join(tmpDir, 'spritesheet.png'), outThumb = path.join(tmpDir, 'thumb.png');
        const cfg = { layout: 'auto', inputs: meta.primaryFiles || [], aiSheets: meta.aiSheets || {}, atlas_png: outPng, thumb: outThumb, asymmetric: body.asymmetric ?? true };
        const result = await runPythonJsonAsync(resolveToolScript('photo-synthesizer.py'), ['--build'], cfg, tmpDir);
        const saved = saveSynthesizedAtlas(body, outPng, outThumb, 'codex-v2-8x11', result.suggestedColor);
        return sendJson(res, 200, { ok: true, ...saved });
      } finally { fs.rmSync(tmpDir, { recursive: true, force: true }); }
    }

    if (req.method === 'POST' && (pathname === '/api/workshop/row-redraw/prepare-bundle' || pathname === '/api/workshop/row-redraw/generate' || pathname === '/api/workshop/row-redraw/apply')) {
      const body = await readJsonBody(req);
      if (!isValidId(body.packId) || !isValidId(body.variantId)) return sendJson(res, 400, { ok: false, error: '目标猫咪标识无效' });
      const pObj = packs.find((p) => p.id === body.packId);
      const vObj = pObj?.variants?.find((v) => v.id === body.variantId);
      const assetPath = vObj ? resolveSafeChild(path.join(PACKS_DIR, pObj.id), vObj.asset) : null;
      if (!assetPath) return sendJson(res, 404, { ok: false, error: '未找到目标猫咪素材文件' });
      const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'meow-win-row-'));
      try {
        const row = Number(body.row || 0);
        const rowCode = String(body.rowCode || `R${String(row).padStart(2, '0')}`);
        let refPath = '';
        if (body.refImageDataUrl) {
          const rb = decodeBase64Payload(body.refImageDataUrl);
          if (rb) { refPath = path.join(tmpDir, `ref${detectImageExt(rb)}`); fs.writeFileSync(refPath, rb); }
        }
        if (pathname.endsWith('/prepare-bundle')) {
          const bundleDir = path.join(BUNDLES_DIR, `row-${vObj.id}-${rowCode.toLowerCase()}-${Date.now().toString(36).slice(-5)}`);
          fs.mkdirSync(bundleDir, { recursive: true });
          const cfg = { synthesizer_path: resolveToolScript('photo-synthesizer.py'), bundle_dir: bundleDir, atlas_path: assetPath, cat_name: vObj.name, row, row_code: rowCode, client_id: body.clientId || 'workbuddy', instruction: body.instruction || '', ref_image_path: refPath, asymmetric: vObj.asymmetric ?? true };
          const result = await runPythonJsonAsync(resolveToolScript('cartoon_pipeline.py'), ['--action', 'prepare-row-bundle'], cfg, tmpDir);
          return sendJson(res, 200, { ...result, revealed: false });
        }
        if (pathname.endsWith('/generate')) {
          const rowSessionId = `rs-${crypto.randomBytes(6).toString('hex')}`;
          const sessionDir = path.join(SESSIONS_DIR, rowSessionId);
          fs.mkdirSync(sessionDir, { recursive: true });
          const cfg = { synthesizer_path: resolveToolScript('photo-synthesizer.py'), row_session_id: rowSessionId, row_session_dir: sessionDir, atlas_path: assetPath, cat_name: vObj.name, row, row_code: rowCode, provider: String(body.provider || 'agy').toLowerCase(), instruction: body.instruction || '', ref_image_path: refPath, asymmetric: body.asymmetric ?? true, api_key: body.apiKey || '', base_url: body.baseUrl || '', model: body.model || '' };
          const result = await runPythonJsonAsync(resolveToolScript('cartoon_pipeline.py'), ['--action', 'generate-row'], cfg, tmpDir);
          return sendJson(res, 200, result);
        }
        let imagePath = '';
        if (!body.rowSessionId && (body.imageDataUrl || body.dataUrl || body.imageBase64)) {
          const ib = decodeBase64Payload(body.imageDataUrl || body.dataUrl || body.imageBase64);
          if (ib) { imagePath = path.join(tmpDir, `row_in${detectImageExt(ib)}`); fs.writeFileSync(imagePath, ib); }
        }
        const outPng = path.join(tmpDir, 'updated.png');
        const cfg = { synthesizer_path: resolveToolScript('photo-synthesizer.py'), atlas_path: assetPath, row, row_code: rowCode, row_session_dir: isValidId(body.rowSessionId) ? path.join(SESSIONS_DIR, body.rowSessionId) : '', image_path: imagePath, out_png: outPng };
        const result = await runPythonJsonAsync(resolveToolScript('cartoon_pipeline.py'), ['--action', 'apply-row'], cfg, tmpDir);
        fs.copyFileSync(outPng, assetPath);
        packs = scanPacks();
        broadcastSSE('state', buildState());
        return sendJson(res, 200, result);
      } finally { fs.rmSync(tmpDir, { recursive: true, force: true }); }
    }

    if (req.method === 'POST' && pathname === '/api/workshop/ai-generate') {
      const body = await readJsonBody(req);
      const result = await handleAiGenerate(body);
      return sendJson(res, 200, result);
    }

    if (req.method === 'GET' && pathname === '/api/workshop/capabilities') {
      const pyBin = ['python3', 'python'].find((b) => {
        try { return spawnSync(b, ['-c', 'import PIL.Image, numpy, scipy'], { timeout: 3000 }).status === 0; } catch { return false; }
      }) || '';
      const agyBin = (process.env.AGY_BIN ? [process.env.AGY_BIN] : []).concat(
        process.platform === 'win32'
          ? [path.join(os.homedir(), '.local', 'bin', 'agy.exe'), 'agy.exe', 'agy']
          : [path.join(os.homedir(), '.local', 'bin', 'agy'), '/opt/homebrew/bin/agy', '/usr/local/bin/agy', 'agy']
      ).find((b) => {
        try { return spawnSync(b, ['--version'], { timeout: 2500 }).status === 0; } catch { return false; }
      }) || '';
      const agyReady = Boolean(agyBin);
      return sendJson(res, 200, {
        ok: true,
        platform: process.platform,
        pythonReady: Boolean(pyBin),
        agyAvailable: agyReady,
        agyPath: agyBin,
        clients: [
          { id: 'antigravity', name: 'Antigravity', mode: agyReady ? 'direct' : 'guided', installed: agyReady, ready: agyReady, canOpenApp: false },
          { id: 'workbuddy', name: 'WorkBuddy', mode: 'guided', installed: fs.existsSync(path.join(os.homedir(), '.workbuddy')), ready: true, canOpenApp: false },
          { id: 'qoder', name: 'Qoder', mode: 'guided', installed: fs.existsSync(path.join(os.homedir(), '.qoder')), ready: true, canOpenApp: false },
          { id: 'codex', name: 'Codex', mode: 'guided', installed: fs.existsSync(path.join(os.homedir(), '.codex')), ready: true, canOpenApp: false },
          { id: 'doubao', name: '豆包', mode: 'guided', installed: fs.existsSync(path.join(os.homedir(), '.doubao')), ready: true, canOpenApp: false },
          { id: 'web', name: '其他画图', mode: 'guided', installed: true, ready: true, canOpenApp: false },
          { id: 'api', name: '自填接口', mode: 'direct', installed: true, ready: true, canOpenApp: false },
        ],
      });
    }

    if (req.method === 'POST' && pathname === '/api/workshop/open-app') {
      return sendJson(res, 200, { ok: true, opened: false, appName: '' });
    }

    if (req.method === 'GET' && pathname === '/api/workshop/template-guide') {
      const layout = searchParams.get('layout') === 'codex-v2-8x11' ? 'codex-v2-8x11' : 'compact-4x3';
      return sendJson(res, 200, {
        ok: true,
        layout,
        templateId: 'dahei',
        templateName: '大黑（模板）',
        templateAssetUrl: '/templates/dahei/spritesheet.webp',
        templateThumbUrl: '/templates/dahei/thumbs/dahei.png',
        cols: layout === 'codex-v2-8x11' ? 8 : 4,
        rows: layout === 'codex-v2-8x11' ? 11 : 3,
        frameWidth: 192,
        frameHeight: 208,
        prompt: layout === 'codex-v2-8x11'
          ? '请参考内置模板「大黑」的 8列×11行 (1536×2288, 单格192×208) 透明底 2D 猫咪精灵表排版，按我上传的猫咪照片五官、眼色和花纹绘制全套动作（含独立左右跑不镜像与 16 方向眼神），保持纯白或透明背景、脚底基线统一。'
          : '请绘制一张 4列×3行 (768×624, 单格192×208) 极速轻量 2D 猫咪精灵表，严格还原我上传猫咪的五官与花纹：第1行[待机睁眼, 眨眼, 挥手开心, 好奇审阅]，第2行[向右小跑4帧]，第3行[专注干活2帧, 蜷缩睡觉2帧]。纯白或透明底、零文字。',
      });
    }

    if (req.method === 'GET' && pathname === '/player') {
      return sendFile(res, path.join(__dirname, 'player.html'), 'no-store');
    }

    if (req.method === 'GET' && (pathname === '/workshop' || pathname === '/workshop/')) {
      return sendFile(res, path.join(WORKSHOP_DIR, 'index.html'), 'no-store');
    }

    if (req.method === 'GET' && pathname.startsWith('/workshop/')) {
      const file = resolveSafeChild(WORKSHOP_DIR, pathname.slice('/workshop/'.length));
      if (!file) return sendJson(res, 404, { ok: false, error: '工坊静态资源不存在' });
      return sendFile(res, file, 'no-store');
    }

    if (req.method === 'GET' && pathname.startsWith('/templates/')) {
      const rest = pathname.slice('/templates/'.length);
      const slash = rest.indexOf('/');
      if (slash <= 0) return sendJson(res, 400, { ok: false, error: '非法模板路径' });
      const packId = rest.slice(0, slash);
      const rel = rest.slice(slash + 1);
      if (!isValidId(packId)) return sendJson(res, 403, { ok: false, error: '非法模板标识' });
      const file = resolveSafeChild(path.join(TEMPLATES_DIR, packId), rel);
      if (!file) return sendJson(res, 404, { ok: false, error: '模板文件不存在' });
      return sendFile(res, file);
    }

    if (req.method === 'GET' && pathname.startsWith('/local-packs/')) {
      const rest = pathname.slice('/local-packs/'.length);
      const slash = rest.indexOf('/');
      if (slash <= 0) return sendJson(res, 400, { ok: false, error: '非法猫包路径' });
      const packId = rest.slice(0, slash);
      const rel = rest.slice(slash + 1);
      if (!isValidId(packId)) return sendJson(res, 403, { ok: false, error: '非法猫包标识' });
      const file = resolveSafeChild(path.join(PACKS_DIR, packId), rel);
      if (!file) return sendJson(res, 404, { ok: false, error: '猫包文件不存在' });
      return sendFile(res, file);
    }

    sendJson(res, 404, { ok: false, error: '接口不存在' });
  } catch (err) {
    sendJson(res, err?.statusCode || 500, { ok: false, error: err?.message || '服务处理异常' });
  }
});

server.on('error', (err) => {
  if (err && err.code === 'EADDRINUSE') {
    console.log(`[meow-pet] bridge already listening on http://127.0.0.1:${PORT}, exiting duplicate instance`);
    process.exit(0);
  }
  console.error(`[meow-pet] bridge error: ${err?.message || err}`);
  process.exit(1);
});

server.listen(PORT, '127.0.0.1', () => {
  console.log(`[meow-pet] windows-node bridge listening on http://127.0.0.1:${PORT}`);
});
