#!/usr/bin/env node
// 喵宠 Antigravity 超轻侧栏守护进程：标准 sidecar_sdk 接入 + MEOW_SIDECAR_STANDALONE_PORT 独立自测

import fs from 'node:fs';
import http from 'node:http';
import os from 'node:os';
import path from 'node:path';
import { spawn } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const SIDECAR_DIR = path.dirname(fileURLToPath(import.meta.url));
const LOOPBACK_HOST = '127.0.0.1';
const BRIDGE_PORT = Number(process.env.MEOW_PET_PORT || 17920);
const MEOW_HOME = process.env.MEOW_PET_HOME
  ? path.resolve(process.env.MEOW_PET_HOME)
  : path.join(os.homedir(), '.meow-pet');
const MAX_BODY_BYTES = 1024 * 1024;

const FALLBACK_PACK = {
  id: 'dahei',
  name: '大黑（模板）',
  isTemplate: true,
  variants: [{ id: 'dahei', name: '大黑', layout: 'codex-v2-8x11', color: '#443736' }]
};

const fallbackSettings = {
  packId: 'dahei', variantId: 'dahei', petHidden: false, roam: 'free', mainScale: 1.0, safetyGateEnabled: true
};

const MIME_TYPES = {
  '.html': 'text/html; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.js': 'application/javascript; charset=utf-8',
  '.json': 'application/json; charset=utf-8'
};

let SdkResponse = null;

function makeResponse(body, { contentType = 'text/plain; charset=utf-8', status = 200, headers = {} } = {}) {
  if (SdkResponse) return new SdkResponse(body, { contentType, status, headers });
  return { body, contentType, status, headers };
}

function makeJsonResponse(payload, status = 200) {
  return makeResponse(JSON.stringify(payload), {
    contentType: MIME_TYPES['.json'],
    status,
    headers: { 'Cache-Control': 'no-store' }
  });
}

function callBridge(pathname, method = 'GET', rawBody = null) {
  return new Promise((resolve, reject) => {
    const bodyBuf = rawBody ? (Buffer.isBuffer(rawBody) ? rawBody : Buffer.from(JSON.stringify(rawBody))) : null;
    const headers = { Accept: 'application/json' };
    if (bodyBuf) { headers['Content-Type'] = 'application/json'; headers['Content-Length'] = bodyBuf.length; }
    const req = http.request({ hostname: LOOPBACK_HOST, port: BRIDGE_PORT, path: pathname, method, headers }, (res) => {
      const parts = [];
      res.on('data', (d) => parts.push(d));
      res.on('end', () => {
        try { resolve({ status: res.statusCode || 200, json: JSON.parse(Buffer.concat(parts).toString('utf8')) }); }
        catch { resolve({ status: res.statusCode || 200, json: { ok: true } }); }
      });
    });
    req.setTimeout(1500, () => req.destroy(new Error('timeout')));
    req.on('error', reject);
    if (bodyBuf) req.write(bodyBuf);
    req.end();
  });
}

function launchPetBinary() {
  const nativeBin = path.join(MEOW_HOME, 'bin', 'meow-pet');
  if (process.platform === 'darwin' && fs.existsSync(nativeBin)) {
    const child = spawn(nativeBin, ['run'], {
      detached: true,
      stdio: 'ignore',
      env: { ...process.env, MEOW_PET_HOME: MEOW_HOME, MEOW_PET_PORT: String(BRIDGE_PORT) }
    });
    child.unref();
    return { ok: true, launched: nativeBin };
  }
  return { ok: false, error: '未找到已安装的喵宠原生程序，请先运行安装器' };
}

async function waitForHealth(maxMs = 3000) {
  const start = Date.now();
  while (Date.now() - start < maxMs) {
    try {
      const h = await callBridge('/health', 'GET');
      if (h.status === 200 && h.json?.ok) return true;
    } catch { /* wait */ }
    await new Promise((r) => setTimeout(r, 150));
  }
  return false;
}

async function resolveApiRequest(pathname, method, bodyObj) {
  if (pathname === '/api/power' && method === 'POST') {
    const action = String(bodyObj?.action || 'start');
    if (action === 'stop' || action === 'restart') {
      await callBridge('/api/quit', 'POST', {}).catch(() => null);
      await new Promise((r) => setTimeout(r, 250));
    }
    if (action === 'start' || action === 'restart') {
      const r = launchPetBinary();
      if (!r.ok) return { status: 400, json: r };
      const up = await waitForHealth(3500);
      return { status: 200, json: { ok: up, online: up, bridgePort: BRIDGE_PORT } };
    }
    return { status: 200, json: { ok: true, online: false, bridgePort: BRIDGE_PORT } };
  }

  try {
    const res = await callBridge(pathname, method, bodyObj);
    return { status: res.status, json: { online: true, bridgePort: BRIDGE_PORT, ...res.json } };
  } catch {
    if (pathname === '/api/settings' && method === 'POST' && bodyObj) Object.assign(fallbackSettings, bodyObj);
    return {
      status: 200,
      json: { ok: true, online: false, bridgePort: BRIDGE_PORT, settings: fallbackSettings, packs: [FALLBACK_PACK], subagents: [], pendingApprovals: [] }
    };
  }
}

function readStaticFile(name) {
  const target = path.resolve(SIDECAR_DIR, name);
  if (!target.startsWith(SIDECAR_DIR + path.sep) || !fs.existsSync(target) || fs.statSync(target).isDirectory()) {
    return null;
  }
  return { bytes: fs.readFileSync(target), mime: MIME_TYPES[path.extname(target)] || 'application/octet-stream' };
}

function registerRoutes(registrar) {
  for (const [route, file] of [['/', 'index.html'], ['/styles.css', 'styles.css'], ['/app.js', 'app.js']]) {
    registrar.page(route, () => {
      const f = readStaticFile(file);
      if (!f) return makeResponse('Not Found', { status: 404 });
      return makeResponse(f.bytes, { contentType: f.mime, status: 200, headers: { 'Cache-Control': 'no-store' } });
    });
  }
  const apiSpecs = [
    ['/api/state', 'GET'],
    ['/api/packs', 'GET'],
    ['/api/settings', 'POST'],
    ['/api/packs/reload', 'POST'],
    ['/api/approval/respond', 'POST'],
    ['/api/power', 'POST']
  ];
  for (const [route, method] of apiSpecs) {
    registrar.api(route, async (data) => {
      const out = await resolveApiRequest(route, method, method === 'POST' ? data : null);
      return makeJsonResponse(out.json, out.status);
    }, method);
  }
}

export function startStandaloneServer(port) {
  const server = http.createServer((req, res) => {
    const urlObj = new URL(req.url || '/', 'http://localhost');
    if (urlObj.pathname === '/sidecar/health' || urlObj.pathname === '/health') {
      res.writeHead(200, { 'Content-Type': MIME_TYPES['.json'] });
      return res.end(JSON.stringify({ ok: true, mode: 'standalone', bridgePort: BRIDGE_PORT }));
    }
    if (urlObj.pathname.startsWith('/api/')) {
      const chunks = [];
      let total = 0;
      req.on('data', (c) => {
        total += c.length;
        if (total <= MAX_BODY_BYTES) chunks.push(c);
      });
      req.on('end', async () => {
        if (total > MAX_BODY_BYTES) {
          res.writeHead(413, { 'Content-Type': MIME_TYPES['.json'] });
          return res.end(JSON.stringify({ ok: false, error: '请求体超出上限' }));
        }
        let bodyObj = null;
        if (chunks.length) { try { bodyObj = JSON.parse(Buffer.concat(chunks).toString('utf8')); } catch { bodyObj = {}; } }
        const out = await resolveApiRequest(urlObj.pathname, req.method || 'GET', bodyObj);
        res.writeHead(out.status, { 'Content-Type': MIME_TYPES['.json'] });
        res.end(JSON.stringify(out.json));
      });
      return;
    }
    const rel = urlObj.pathname === '/' ? 'index.html' : urlObj.pathname.replace(/^\/+/, '');
    const f = readStaticFile(rel);
    if (!f) {
      res.writeHead(404, { 'Content-Type': 'text/plain; charset=utf-8' });
      return res.end('Not Found');
    }
    res.writeHead(200, { 'Content-Type': f.mime, 'X-Content-Type-Options': 'nosniff' });
    res.end(f.bytes);
  });
  return new Promise((resolve, reject) => {
    server.once('error', reject);
    server.listen(port, LOOPBACK_HOST, () => {
      const actualPort = server.address()?.port || port;
      console.log(`MeowPet sidecar standalone server ready on port ${actualPort}`);
      resolve({ server, port: actualPort });
    });
  });
}

const standalonePort = process.env.MEOW_SIDECAR_STANDALONE_PORT;
if (standalonePort !== undefined && standalonePort !== '') {
  await startStandaloneServer(Number(standalonePort));
} else {
  const sdk = await import('sidecar_sdk').catch(() => null);
  if (sdk && typeof sdk.SidecarApp === 'function') {
    SdkResponse = sdk.Response;
    const app = new sdk.SidecarApp();
    registerRoutes(app);
    await app.run();
  }
}
