#!/usr/bin/env node
// 喵宠通用标准输入输出协议服务端（零第三方依赖，兼容五大客户端）

import fs from 'node:fs';
import http from 'node:http';
import os from 'node:os';
import path from 'node:path';
import { execFile, spawn } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const PORT = Number(process.env.MEOW_PET_PORT || 17920);
const CLIENT_SOURCE = process.env.MEOW_PET_CLIENT || 'custom';
const MEOW_HOME = process.env.MEOW_PET_HOME || path.join(os.homedir(), '.meow-pet');
const REPO_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');

const LAYOUT_MAP = {
  'compact-4x3': { cols: 4, rows: 3, asymmetric: false },
  'codex-v2-8x11': { cols: 8, rows: 11, asymmetric: true },
  'single-image': { cols: 1, rows: 1, asymmetric: false }
};

function loopbackRequest(pathname, { method = 'GET', body, timeoutMs = 4000 } = {}) {
  return new Promise((resolve, reject) => {
    const payload = body ? Buffer.from(JSON.stringify(body)) : null;
    const headers = { Accept: 'application/json' };
    if (payload) {
      headers['Content-Type'] = 'application/json';
      headers['Content-Length'] = payload.length;
    }
    const req = http.request({ hostname: '127.0.0.1', port: PORT, path: pathname, method, headers }, (res) => {
      const chunks = [];
      res.on('data', (c) => chunks.push(c));
      res.on('end', () => {
        let data = {};
        try { data = JSON.parse(Buffer.concat(chunks).toString('utf8')); } catch { data = {}; }
        if (res.statusCode >= 400 || data?.ok === false) {
          reject(new Error(data?.error || data?.message || `本地回环服务异常 (${res.statusCode})`));
        } else {
          resolve(data);
        }
      });
    });
    req.setTimeout(timeoutMs, () => req.destroy(new Error('本地回环服务响应超时')));
    req.on('error', reject);
    if (payload) req.write(payload);
    req.end();
  });
}

function readOfflinePacks() {
  const packs = [];
  const tplFile = path.join(REPO_ROOT, 'assets', 'templates', 'dahei', 'pack.json');
  if (fs.existsSync(tplFile)) packs.push(JSON.parse(fs.readFileSync(tplFile, 'utf8')));
  try {
    const packsDir = path.join(MEOW_HOME, 'packs');
    if (fs.existsSync(packsDir)) {
      for (const entry of fs.readdirSync(packsDir, { withFileTypes: true })) {
        const pFile = path.join(packsDir, entry.name, 'pack.json');
        if (entry.isDirectory() && fs.existsSync(pFile)) {
          try { packs.push(JSON.parse(fs.readFileSync(pFile, 'utf8'))); } catch { /* 忽略异常包 */ }
        }
      }
    }
  } catch { /* 受限沙盒忽略主目录私有扫描异常 */ }
  return packs;
}

function makeSlug(text, fallback = 'cat') {
  const slug = String(text || '').toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '');
  return slug && slug !== 'dahei' ? slug.slice(0, 28) : `${fallback}-${Date.now().toString(36).slice(-6)}`;
}

function launchEngineDetached() {
  const candidates = process.platform === 'win32'
    ? [
        path.join(MEOW_HOME, 'bin', 'MeowPet.exe'),
        path.join(REPO_ROOT, 'dist', 'windows', 'MeowPet.exe'),
        path.join(REPO_ROOT, 'desktop', 'MeowPet.exe')
      ]
    : [
        path.join(MEOW_HOME, 'bin', 'meow-pet'),
        '/Applications/MeowPet.app/Contents/MacOS/MeowPet',
        path.join(os.homedir(), 'Applications', 'MeowPet.app', 'Contents', 'MacOS', 'MeowPet'),
        path.join(REPO_ROOT, 'dist', 'macos', 'MeowPet.app', 'Contents', 'MacOS', 'MeowPet'),
        path.join(REPO_ROOT, 'desktop', 'meow-pet')
      ];
  for (const bin of candidates) {
    if (fs.existsSync(bin)) {
      const child = spawn(bin, ['run'], {
        detached: true,
        stdio: 'ignore',
        env: { ...process.env, MEOW_PET_HOME: MEOW_HOME, MEOW_PET_PORT: String(PORT) }
      });
      child.unref();
      return bin;
    }
  }
  return null;
}

async function ensureEngineRunning({ wake = false } = {}) {
  const alreadyUp = await loopbackRequest('/health', { timeoutMs: 400 }).then((r) => Boolean(r?.ok)).catch(() => false);
  if (alreadyUp) {
    if (wake) await loopbackRequest('/api/settings', { method: 'POST', body: { petHidden: false }, timeoutMs: 1200 }).catch(() => null);
    return { online: true, started: false };
  }
  if (process.env.MEOW_MCP_NO_AUTOSTART === '1') {
    return { online: false, started: false };
  }
  const launched = launchEngineDetached();
  if (!launched) return { online: false, started: false };
  const deadline = Date.now() + 4000;
  while (Date.now() < deadline) {
    const up = await loopbackRequest('/health', { timeoutMs: 350 }).then((r) => Boolean(r?.ok)).catch(() => false);
    if (up) {
      if (wake) await loopbackRequest('/api/settings', { method: 'POST', body: { petHidden: false }, timeoutMs: 1200 }).catch(() => null);
      return { online: true, started: true, launched };
    }
    await new Promise((r) => setTimeout(r, 150));
  }
  return { online: false, started: false };
}

const TOOLS = [
  {
    name: 'meow_pet_start',
    description: '启动或唤醒桌面猫宠（若已退出则自动拉起，若已隐藏则立即现身）',
    inputSchema: { type: 'object', properties: {} }
  },
  {
    name: 'meow_pet_notify',
    description: '向桌面猫宠发送状态气泡、动作或表情通知',
    inputSchema: {
      type: 'object',
      properties: {
        text: { type: 'string', description: '气泡提示短句' },
        status: { type: 'string', description: '运行状态（working、idle、done、error）' },
        expression: { type: 'string', description: '表情标识（happy、curious、confused、sleepy）' },
        motion: { type: 'string', description: '动作标识（wave、work、read、jump、sleep）' },
        source: { type: 'string', description: '事件来源客户端标识' }
      }
    }
  },
  {
    name: 'meow_pet_state',
    description: '读取桌面猫宠在线状态、当前陪伴猫咪、设置参数与活跃子代理列表',
    inputSchema: { type: 'object', properties: {} }
  },
  {
    name: 'meow_pet_list_cats',
    description: '列出全部可用猫咪（含内置示范模板大黑与本机私有猫包）',
    inputSchema: { type: 'object', properties: {} }
  },
  {
    name: 'meow_pet_switch_cat',
    description: '切换当前桌面陪伴猫咪或控制桌宠显示与隐藏',
    inputSchema: {
      type: 'object',
      properties: {
        packId: { type: 'string', description: '目标猫包标识（如 dahei 或 my-cats）' },
        variantId: { type: 'string', description: '目标猫咪角色标识' },
        name: { type: 'string', description: '按猫咪中文昵称匹配切换' },
        petHidden: { type: 'boolean', description: '是否隐藏桌宠进入零耗电休眠' }
      }
    }
  },
  {
    name: 'meow_pet_import_sheet',
    description: '导入猫咪动作精灵图到喵宠工坊并热加载上桌',
    inputSchema: {
      type: 'object',
      required: ['imagePath', 'name'],
      properties: {
        imagePath: { type: 'string', description: '猫咪图片路径（PNG/JPG/WebP/GIF）' },
        name: { type: 'string', description: '猫咪中文昵称' },
        layout: { type: 'string', enum: ['compact-4x3', 'codex-v2-8x11', 'single-image'], default: 'compact-4x3' },
        cutout: { type: 'boolean', default: true },
        packId: { type: 'string', default: 'my-cats' },
        packName: { type: 'string', default: '我的猫咪' },
        color: { type: 'string', default: '#5E6AD2' }
      }
    }
  },
  {
    name: 'meow_pet_open_workshop',
    description: '按需打开喵宠浏览器工坊网页（关闭网页即零常驻内存）',
    inputSchema: {
      type: 'object',
      properties: {
        tab: { type: 'string', enum: ['gallery', 'create', 'workbench', 'settings'] },
        openBrowser: { type: 'boolean', default: true }
      }
    }
  }
];

async function executeTool(name, args = {}) {
  if (name === 'meow_pet_start') {
    const res = await ensureEngineRunning({ wake: true });
    if (!res.online) throw new Error('桌面猫宠启动失败，请确认本机已完成安装');
    return { ok: true, ...res, port: PORT };
  }

  if (name === 'meow_pet_notify') {
    const payload = {
      source: args.source || CLIENT_SOURCE,
      event: 'Notify',
      text: args.text || '喵～已完成当前步骤',
      status: args.status,
      expression: args.expression,
      motion: args.motion
    };
    const data = await loopbackRequest('/api/event', { method: 'POST', body: payload }).catch((err) => ({ ok: false, offline: true, message: err.message }));
    return { ok: data.ok !== false, delivered: !data.offline, event: payload, detail: data };
  }

  if (name === 'meow_pet_state') {
    try {
      const [health, state] = await Promise.all([loopbackRequest('/health').catch(() => null), loopbackRequest('/api/state')]);
      return { ok: true, online: true, health, ...state };
    } catch {
      return { ok: true, online: false, port: PORT, packs: readOfflinePacks(), hint: '桌面猫宠后台尚未启动，仅返回本地猫包摘要' };
    }
  }

  if (name === 'meow_pet_list_cats') {
    const packs = await loopbackRequest('/api/packs').then((r) => r.packs || []).catch(() => readOfflinePacks());
    const cats = packs.flatMap((p) => (p.variants || []).map((v) => ({
      packId: p.id, packName: p.name, variantId: v.id, name: v.name, layout: v.layout, isTemplate: p.id === 'dahei' || Boolean(p.isTemplate)
    })));
    return { ok: true, count: cats.length, cats };
  }

  if (name === 'meow_pet_switch_cat') {
    if (args.petHidden !== true) await ensureEngineRunning({ wake: false });
    let { packId, variantId, name: targetName, petHidden } = args;
    if (targetName && (!packId || !variantId)) {
      const { cats } = await executeTool('meow_pet_list_cats');
      const hit = cats.find((c) => c.name === targetName || c.variantId === targetName);
      if (!hit) throw new Error(`未找到名为「${targetName}」的猫咪`);
      packId = hit.packId;
      variantId = hit.variantId;
    }
    const patch = { ...(packId ? { packId } : {}), ...(variantId ? { variantId } : {}), petHidden: petHidden ?? false };
    const res = await loopbackRequest('/api/settings', { method: 'POST', body: patch });
    return { ok: true, applied: patch, settings: res.settings || patch };
  }

  if (name === 'meow_pet_import_sheet') {
    await ensureEngineRunning({ wake: false });
    const rawPath = args.imagePath || args.filePath || args.path;
    const catName = String(args.name || args.catName || '').trim();
    if (!rawPath || !catName) throw new Error('必须提供本地图片路径 imagePath 与猫咪昵称 name');
    const resolved = path.resolve(String(rawPath));
    if (!/\.(png|jpg|jpeg|webp|gif)$/i.test(resolved)) throw new Error('仅支持导入 PNG、JPG、WebP 或 GIF 图片');
    if (!fs.existsSync(resolved)) throw new Error(`找不到本地图片文件：${resolved}`);

    const layout = LAYOUT_MAP[args.layout] ? args.layout : 'compact-4x3';
    const spec = LAYOUT_MAP[layout];
    const packId = args.packId ? makeSlug(args.packId, 'my-cats') : 'my-cats';
    const variantId = makeSlug(catName, 'cat');
    let pngBase64 = fs.readFileSync(resolved).toString('base64');
    let cutoutApplied = false;

    if (args.cutout !== false) {
      const cut = await loopbackRequest('/api/workshop/cutout', { method: 'POST', body: { imageBase64: pngBase64, format: 'png' }, timeoutMs: 20000 }).catch(() => null);
      if (cut?.pngBase64 && !cut.fallbackClientCanvas) { pngBase64 = cut.pngBase64; cutoutApplied = true; }
    }

    const imported = await loopbackRequest('/api/workshop/import', {
      method: 'POST',
      timeoutMs: 20000,
      body: {
        packId, packName: args.packName || '我的猫咪', variantId, name: catName, variantName: catName,
        color: args.color || '#5E6AD2', layout, frameWidth: 192, frameHeight: 208,
        cols: spec.cols, rows: spec.rows, asymmetric: spec.asymmetric,
        pngBase64, activate: true
      }
    });
    await loopbackRequest('/api/settings', { method: 'POST', body: { packId, variantId, petHidden: false } }).catch(() => null);
    return { ok: true, packId, variantId, name: catName, layout, cutoutApplied, imported };
  }

  if (name === 'meow_pet_open_workshop') {
    const ens = await ensureEngineRunning({ wake: false });
    const suffix = ['gallery', 'create', 'workbench', 'settings'].includes(args.tab) ? `#${args.tab}` : '';
    const host = '127.0.0.1';
    const url = `http://${host}:${PORT}/workshop${suffix}`;
    let opened = false;
    if (args.openBrowser !== false && process.env.MEOW_PET_NO_OPEN !== '1') {
      const opener = process.platform === 'darwin' ? 'open' : process.platform === 'win32' ? 'explorer' : 'xdg-open';
      execFile(opener, [url], () => {});
      opened = true;
    }
    return { ok: true, online: ens.online, started: ens.started, url, opened };
  }

  throw new Error(`未知工具名称：${name}`);
}

let useContentLength = process.env.MEOW_MCP_FRAMING === 'content-length';
function writeRpc(payload) {
  const json = JSON.stringify(payload);
  if (useContentLength) process.stdout.write(`Content-Length: ${Buffer.byteLength(json, 'utf8')}\r\n\r\n${json}`);
  else process.stdout.write(`${json}\n`);
}

async function handleRpc(msg) {
  if (!msg || typeof msg !== 'object') return;
  const { id, method, params } = msg;
  if (id === undefined || id === null) return;
  if (method === 'initialize') {
    return writeRpc({
      jsonrpc: '2.0', id,
      result: { protocolVersion: params?.protocolVersion || '2024-11-05', capabilities: { tools: {} }, serverInfo: { name: 'meow-pet', version: '1.0.0' } }
    });
  }
  if (method === 'ping') return writeRpc({ jsonrpc: '2.0', id, result: {} });
  if (method === 'tools/list') return writeRpc({ jsonrpc: '2.0', id, result: { tools: TOOLS } });
  if (method === 'tools/call') {
    try {
      const data = await executeTool(params?.name, params?.arguments || {});
      return writeRpc({ jsonrpc: '2.0', id, result: { content: [{ type: 'text', text: JSON.stringify(data, null, 2) }], structuredContent: data } });
    } catch (err) {
      return writeRpc({ jsonrpc: '2.0', id, result: { isError: true, content: [{ type: 'text', text: err.message || String(err) }] } });
    }
  }
  writeRpc({ jsonrpc: '2.0', id, error: { code: -32601, message: `不支持的方法: ${method}` } });
}

let rpcQueue = Promise.resolve();
function enqueueRpc(rawText) {
  let parsed;
  try { parsed = JSON.parse(rawText); } catch { return; }
  rpcQueue = rpcQueue.then(() => handleRpc(parsed)).catch(() => {});
}

let buffer = Buffer.alloc(0);
function drainFrames(flushRemainder = false) {
  while (buffer.length > 0) {
    const head = buffer.subarray(0, Math.min(buffer.length, 32)).toString('ascii');
    if (/^\s*Content-Length:/i.test(head)) {
      const crlfEnd = buffer.indexOf('\r\n\r\n');
      const lfEnd = buffer.indexOf('\n\n');
      const sepIdx = crlfEnd !== -1 && (lfEnd === -1 || crlfEnd < lfEnd) ? crlfEnd : lfEnd;
      const sepLen = sepIdx === crlfEnd ? 4 : 2;
      if (sepIdx === -1) break;
      const match = buffer.subarray(0, sepIdx).toString('ascii').match(/Content-Length:\s*(\d+)/i);
      if (!match) { buffer = buffer.subarray(sepIdx + sepLen); continue; }
      const bodyLen = Number(match[1]);
      if (buffer.length < sepIdx + sepLen + bodyLen) break;
      const raw = buffer.subarray(sepIdx + sepLen, sepIdx + sepLen + bodyLen).toString('utf8');
      buffer = buffer.subarray(sepIdx + sepLen + bodyLen);
      useContentLength = true;
      enqueueRpc(raw);
      continue;
    }
    const nl = buffer.indexOf(0x0a);
    if (nl === -1) {
      if (flushRemainder) {
        const tail = buffer.toString('utf8').trim();
        buffer = Buffer.alloc(0);
        if (tail.startsWith('{')) enqueueRpc(tail);
      }
      break;
    }
    const line = buffer.subarray(0, nl).toString('utf8').trim();
    buffer = buffer.subarray(nl + 1);
    if (!line) continue;
    if (process.env.MEOW_MCP_FRAMING !== 'content-length') useContentLength = false;
    enqueueRpc(line);
  }
}

process.stdin.on('data', (chunk) => { buffer = Buffer.concat([buffer, chunk]); drainFrames(false); });
process.stdin.on('end', () => drainFrames(true));

