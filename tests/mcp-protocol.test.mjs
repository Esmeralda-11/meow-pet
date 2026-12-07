// 通用 stdio MCP 服务端 (cli/meow-mcp.mjs) JSON-RPC 2.0 协议往返自动化测试

import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import http from 'node:http';
import { spawn } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const REPO_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const MCP_SCRIPT = path.join(REPO_ROOT, 'cli', 'meow-mcp.mjs');

function startMockBridgeServer() {
  return new Promise((resolve, reject) => {
    const srv = http.createServer((req, res) => {
      const chunks = [];
      req.on('data', (c) => chunks.push(c));
      req.on('end', () => {
        res.setHeader('Content-Type', 'application/json');
        if (req.url === '/health') {
          res.end(JSON.stringify({ ok: true, engine: 'windows-node', version: '1.0.0', pid: process.pid, petHidden: false, uptimeSec: 5 }));
        } else if (req.url === '/api/state') {
          res.end(JSON.stringify({ ok: true, settings: { packId: 'dahei', variantId: 'dahei', petHidden: false }, packs: [{ id: 'dahei', name: '大黑（模板）', variants: [{ id: 'dahei', name: '大黑' }] }], status: 'idle', subagents: [], pendingApprovals: [] }));
        } else if (req.url === '/api/packs') {
          res.end(JSON.stringify({ ok: true, packs: [{ id: 'dahei', name: '大黑（模板）', variants: [{ id: 'dahei', name: '大黑' }] }] }));
        } else {
          res.end(JSON.stringify({ ok: true }));
        }
      });
    });
    srv.listen(0, '127.0.0.1', () => {
      const addr = srv.address();
      resolve({ server: srv, port: typeof addr === 'object' && addr ? addr.port : 0 });
    });
    srv.on('error', reject);
  });
}

class StdioMcpClient {
  constructor(child) {
    this.child = child;
    this.buf = Buffer.alloc(0);
    this.pending = new Map();
    this.useContentLength = false;
    child.stdout.on('data', (chunk) => {
      this.buf = Buffer.concat([this.buf, chunk]);
      this._drain();
    });
  }

  _drain() {
    while (this.buf.length > 0) {
      const head = this.buf.slice(0, 32).toString('ascii');
      if (head.startsWith('Content-Length:')) {
        this.useContentLength = true;
        const sepIdx = this.buf.indexOf('\r\n\r\n');
        if (sepIdx < 0) return;
        const m = this.buf.slice(0, sepIdx).toString('ascii').match(/Content-Length:\s*(\d+)/i);
        const len = m ? Number(m[1]) : 0;
        if (this.buf.length < sepIdx + 4 + len) return;
        const body = this.buf.slice(sepIdx + 4, sepIdx + 4 + len).toString('utf8');
        this.buf = this.buf.slice(sepIdx + 4 + len);
        this._dispatch(body);
      } else {
        const nl = this.buf.indexOf('\n');
        if (nl < 0) return;
        const line = this.buf.slice(0, nl).toString('utf8').trim();
        this.buf = this.buf.slice(nl + 1);
        if (line) this._dispatch(line);
      }
    }
  }

  _dispatch(raw) {
    try {
      const msg = JSON.parse(raw);
      if (msg && msg.id !== undefined && this.pending.has(msg.id)) {
        const { resolve, timer } = this.pending.get(msg.id);
        clearTimeout(timer);
        this.pending.delete(msg.id);
        resolve(msg);
      }
    } catch { /* ignore non-json debug lines */ }
  }

  sendNotification(method, params = {}) {
    const raw = JSON.stringify({ jsonrpc: '2.0', method, params });
    const wire = this.useContentLength ? `Content-Length: ${Buffer.byteLength(raw)}\r\n\r\n${raw}` : `${raw}\n`;
    this.child.stdin.write(wire);
  }

  request(id, method, params = {}, timeoutMs = 4000) {
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        this.pending.delete(id);
        reject(new Error(`MCP 请求超时: ${method} (id=${id})`));
      }, timeoutMs);
      this.pending.set(id, { resolve, timer });
      const raw = JSON.stringify({ jsonrpc: '2.0', id, method, params });
      const wire = this.useContentLength ? `Content-Length: ${Buffer.byteLength(raw)}\r\n\r\n${raw}` : `${raw}\n`;
      this.child.stdin.write(wire);
    });
  }
}

test('MCP stdio 协议测试：initialize、tools/list 与 tools/call 全流程', async (t) => {
  if (!fs.existsSync(MCP_SCRIPT)) {
    if (process.env.MEOW_STRICT_INTEGRATION === '1') assert.fail('缺少 cli/meow-mcp.mjs');
    t.skip('cli/meow-mcp.mjs 尚未合流到当前分支，跳过 MCP stdio 测试');
    return;
  }

  const tempHome = fs.mkdtempSync(path.join(os.tmpdir(), 'meow-mcp-test-'));
  const mock = await startMockBridgeServer();
  const child = spawn(process.execPath, [MCP_SCRIPT], {
    cwd: REPO_ROOT,
    env: { ...process.env, MEOW_PET_HOME: tempHome, MEOW_PET_PORT: String(mock.port) },
    stdio: ['pipe', 'pipe', 'pipe']
  });
  const mcp = new StdioMcpClient(child);

  t.after(() => {
    try { child.stdin.end(); child.kill('SIGTERM'); } catch { /* ignore */ }
    mock.server.close();
    fs.rmSync(tempHome, { recursive: true, force: true });
  });

  const initRes = await mcp.request(1, 'initialize', {
    protocolVersion: '2024-11-05',
    capabilities: {},
    clientInfo: { name: 'meow-test-suite', version: '1.0.0' }
  });
  assert.equal(initRes.jsonrpc, '2.0');
  assert.ok(initRes.result?.protocolVersion, 'initialize 必须返回 protocolVersion');
  assert.ok(initRes.result?.serverInfo?.name, 'initialize 必须返回 serverInfo.name');
  mcp.sendNotification('notifications/initialized', {});

  const listRes = await mcp.request(2, 'tools/list', {});
  const tools = listRes.result?.tools;
  assert.ok(Array.isArray(tools) && tools.length > 0, 'tools/list 必须返回非空工具数组');
  for (const tool of tools) {
    assert.equal(typeof tool.name, 'string');
    assert.equal(typeof tool.description, 'string');
    assert.equal(typeof tool.inputSchema, 'object');
  }

  const readOnlyTool = tools.find((x) => /status|state|pack|health|guide/i.test(x.name)) || tools[0];
  const callArgs = {};
  const reqFields = readOnlyTool.inputSchema?.required || [];
  if (reqFields.includes('event')) callArgs.event = 'Notify';
  if (reqFields.includes('text')) callArgs.text = 'MCP 测试问候';
  if (reqFields.includes('layout')) callArgs.layout = 'compact-4x3';

  const callRes = await mcp.request(3, 'tools/call', { name: readOnlyTool.name, arguments: callArgs });
  assert.ok(!callRes.error, `tools/call (${readOnlyTool.name}) 返回协议错误: ${JSON.stringify(callRes.error)}`);
  assert.ok(Array.isArray(callRes.result?.content), 'tools/call 必须返回 content 数组');
  assert.ok(callRes.result.content.length > 0);
});
