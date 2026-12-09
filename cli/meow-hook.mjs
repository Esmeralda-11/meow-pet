#!/usr/bin/env node
// 喵宠跨平台超轻钩子转发器（stdin + 末尾 4KB 日志遥测严控 30ms 内，常规事件 50ms 超时绝不阻塞，高危命令联动审批弹窗）

import fs from 'node:fs';
import http from 'node:http';

const PORT = Number(process.env.MEOW_PET_PORT || 17920);
const FAST_TIMEOUT_MS = Number(process.env.MEOW_HOOK_TIMEOUT_MS || 50);
const STDIN_BUDGET_MS = 22;
const APPROVAL_TIMEOUT_MS = Number(process.env.MEOW_APPROVAL_TIMEOUT_MS || 32000);

const EVENT_ALIASES = {
  SessionStart: 'SessionStart',
  PreInvocation: 'PreInvocation',
  UserPromptSubmit: 'PreInvocation',
  PreToolUse: 'PreToolUse',
  BeforeTool: 'PreToolUse',
  PostToolUse: 'PostToolUse',
  AfterTool: 'PostToolUse',
  PostInvocation: 'PostInvocation',
  Stop: 'Stop',
  SubagentStart: 'SubagentStart',
  SubagentUpdate: 'SubagentUpdate',
  SubagentEnd: 'SubagentEnd',
  SubagentStop: 'SubagentEnd'
};

const RISKY_PATTERNS = [
  /(?:^|[;&|]\s*)(?:sudo\s+)?rm\s+-(?:[a-zA-Z]*[rf][a-zA-Z]*)\b/,
  /\bgit\s+(?:reset\s+--hard|push\s+(?:--force|-f)\b|clean\s+-[a-zA-Z]*f|branch\s+-D\b)/,
  /\b(?:mkfs|fdisk|diskutil\s+erase|dd\s+if=|chmod\s+-R\s+777)\b/,
  /\b(?:DROP\s+(?:TABLE|DATABASE)|TRUNCATE\s+TABLE)\b/i,
  /\b(?:curl|wget)\b[^|\n]*\|\s*(?:sudo\s+)?(?:ba)?sh\b/
];

function parseCliArgs(argv) {
  let eventArg = '';
  let source = process.env.MEOW_PET_CLIENT || 'antigravity';
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    if (a === '--source' && argv[i + 1]) { source = argv[++i]; continue; }
    if (a.startsWith('--source=')) { source = a.slice(9); continue; }
    if (a === '--event' && argv[i + 1]) { eventArg = argv[++i]; continue; }
    if (a.startsWith('--event=')) { eventArg = a.slice(8); continue; }
    if (!a.startsWith('-') && !eventArg) eventArg = a;
  }
  return { eventArg, source };
}

function readStdinQuick(maxWaitMs = STDIN_BUDGET_MS) {
  if (process.stdin.isTTY) return Promise.resolve({});
  return new Promise((resolve) => {
    const chunks = [];
    let settled = false;
    const done = () => {
      if (settled) return;
      settled = true;
      process.stdin.destroy();
      const raw = Buffer.concat(chunks).toString('utf8').trim();
      try { resolve(raw ? JSON.parse(raw) : {}); } catch { resolve({}); }
    };
    const timer = setTimeout(done, maxWaitMs);
    process.stdin.on('data', (c) => chunks.push(c));
    process.stdin.on('end', () => { clearTimeout(timer); done(); });
    process.stdin.on('error', () => { clearTimeout(timer); done(); });
  });
}

function pickPosNum(objs, keys) {
  for (const obj of objs) {
    if (!obj || typeof obj !== 'object') continue;
    for (const k of keys) {
      const n = Number(obj[k]);
      if (Number.isFinite(n) && n > 0) return n;
    }
  }
  return 0;
}

function parseTranscriptTail4KB(filePath, deadlineMs) {
  if (!filePath || typeof filePath !== 'string' || Date.now() >= deadlineMs) return null;
  let fd = -1;
  try {
    fd = fs.openSync(filePath, 'r');
    const st = fs.fstatSync(fd);
    if (!st.isFile() || st.size <= 0) return null;
    const len = Math.min(4096, st.size);
    const buf = Buffer.allocUnsafe(len);
    const readBytes = fs.readSync(fd, buf, 0, len, st.size - len);
    if (readBytes <= 0) return null;
    const lines = buf.subarray(0, readBytes).toString('utf8').trim().split('\n');
    for (let i = lines.length - 1; i >= 0 && Date.now() < deadlineMs; i--) {
      const ln = lines[i].trim();
      if (!ln.startsWith('{')) continue;
      let obj;
      try { obj = JSON.parse(ln); } catch { continue; }
      const out = {};
      const info = obj?.payload?.info;
      if (info && typeof info === 'object') {
        const cw = pickPosNum([info], ['model_context_window', 'context_limit', 'max_context_tokens']);
        if (cw > 0) out.contextLimit = Math.round(cw);
        const u = info.last_token_usage || info.total_token_usage;
        if (u && typeof u === 'object') {
          const inT = pickPosNum([u], ['input_tokens']);
          const outT = pickPosNum([u], ['output_tokens']);
          const cacheT = pickPosNum([u], ['cached_input_tokens', 'cache_read_input_tokens']);
          const totT = pickPosNum([u], ['total_tokens']);
          if (inT > 0) out.inputTokens = Math.round(inT);
          if (outT > 0) out.outputTokens = Math.round(outT);
          if (cacheT > 0) out.cacheReadTokens = Math.round(cacheT);
          if (totT > 0) out.contextUsed = Math.round(totT);
        }
      }
      const usage = obj?.usage || obj?.message?.usage;
      if (usage && typeof usage === 'object') {
        const inT = pickPosNum([usage], ['input_tokens', 'inputTokens', 'prompt_tokens']);
        const outT = pickPosNum([usage], ['output_tokens', 'outputTokens', 'completion_tokens']);
        const cacheT = pickPosNum([usage], ['cache_read_input_tokens', 'cache_read_tokens', 'cacheReadTokens']);
        const cu = pickPosNum([usage], ['context_used', 'contextUsed', 'total_tokens']);
        const cl = pickPosNum([usage], ['context_limit', 'contextLimit', 'max_context_tokens']);
        const spd = pickPosNum([usage], ['overallTokPerSec', 'tok_per_sec', 'tokens_per_second']);
        if (inT > 0) out.inputTokens = Math.round(inT);
        if (outT > 0) out.outputTokens = Math.round(outT);
        if (cacheT > 0) out.cacheReadTokens = Math.round(cacheT);
        if (cu > 0) out.contextUsed = Math.round(cu);
        else if (inT + outT > 0) out.contextUsed = Math.round(inT + outT);
        if (cl > 0) out.contextLimit = Math.round(cl);
        if (spd > 0) out.overallTokPerSec = spd;
      }
      if (Object.keys(out).length > 0) return out;
    }
  } catch {
    return null;
  } finally {
    if (fd >= 0) { try { fs.closeSync(fd); } catch { /* ignore */ } }
  }
  return null;
}

function extractTelemetryPatch(payload, source, deadlineMs) {
  if (!payload || typeof payload !== 'object') return undefined;
  const out = (payload.telemetry && typeof payload.telemetry === 'object') ? { ...payload.telemetry } : {};
  const candidates = [payload.usage, payload.token_usage, payload];

  const setInt = (dst, keys) => {
    if (out[dst] !== undefined) return;
    const v = pickPosNum(candidates, keys);
    if (v > 0) out[dst] = Math.round(v);
  };
  const setFloat = (dst, keys) => {
    if (out[dst] !== undefined) return;
    const v = pickPosNum(candidates, keys);
    if (v > 0) out[dst] = v;
  };

  setInt('inputTokens', ['input_tokens', 'inputTokens', 'prompt_tokens']);
  setInt('outputTokens', ['output_tokens', 'outputTokens', 'completion_tokens']);
  setInt('cacheReadTokens', ['cache_read_input_tokens', 'cache_read_tokens', 'cacheReadTokens', 'cached_input_tokens']);
  setInt('contextUsed', ['context_used', 'contextUsed', 'total_tokens']);
  setInt('contextLimit', ['context_limit', 'contextLimit', 'max_context_tokens', 'model_context_window']);
  setFloat('overallTokPerSec', ['overallTokPerSec', 'tok_per_sec', 'tokens_per_second']);
  setFloat('streamTokPerSec', ['streamTokPerSec', 'stream_tok_per_sec']);

  const transcriptPath = payload.transcript_path || payload.transcriptPath || payload.rollout_path || '';
  if (transcriptPath && Date.now() < deadlineMs) {
    const tail = parseTranscriptTail4KB(String(transcriptPath).trim(), deadlineMs);
    if (tail) {
      for (const [k, v] of Object.entries(tail)) {
        if (out[k] === undefined) out[k] = v;
      }
    }
  }
  if (Object.keys(out).length === 0) return undefined;
  if (!out.sourceLabel && source) out.sourceLabel = source;
  return out;
}

function postLocalJson(pathname, body, totalTimeoutMs, connectTimeoutMs = FAST_TIMEOUT_MS) {
  return new Promise((resolve) => {
    const payload = Buffer.from(JSON.stringify(body));
    let finished = false;
    const finish = (val) => { if (!finished) { finished = true; resolve(val); } };
    const req = http.request(
      { hostname: '127.0.0.1', port: PORT, path: pathname, method: 'POST', headers: { 'Content-Type': 'application/json', 'Content-Length': payload.length } },
      (res) => {
        const parts = [];
        res.on('data', (d) => parts.push(d));
        res.on('end', () => {
          try { finish(JSON.parse(Buffer.concat(parts).toString('utf8'))); } catch { finish({ ok: res.statusCode < 400 }); }
        });
      }
    );
    const connTimer = setTimeout(() => { req.destroy(); finish(null); }, connectTimeoutMs);
    req.on('socket', (sock) => sock.on('connect', () => clearTimeout(connTimer)));
    req.setTimeout(totalTimeoutMs, () => { req.destroy(); finish(null); });
    req.on('error', () => { clearTimeout(connTimer); finish(null); });
    req.end(payload);
  });
}

function extractCommandText(input) {
  const args = input.tool_input || input.toolArgs || input.arguments || input.input || {};
  return String(args.command || args.CommandLine || args.cmd || input.command || '').trim();
}

async function main() {
  const parseDeadline = Date.now() + 29;
  const { eventArg, source } = parseCliArgs(process.argv.slice(2));
  const payload = await readStdinQuick(STDIN_BUDGET_MS);
  const rawEvent = eventArg || payload.hook_event_name || payload.event || 'Notify';
  const event = EVENT_ALIASES[rawEvent] || 'Notify';
  const toolName = String(payload.tool_name || payload.toolName || '');
  const commandText = extractCommandText(payload);
  const effSource = payload.source || source;
  const telemetry = extractTelemetryPatch(payload, effSource, parseDeadline);

  const eventBody = {
    source: effSource,
    event,
    toolName: toolName || undefined,
    toolArgs: commandText ? { command: commandText.slice(0, 240) } : undefined,
    telemetry,
    status: event === 'Stop' || event === 'PostInvocation' ? 'idle' : 'working'
  };

  if (event === 'PreToolUse' && commandText && RISKY_PATTERNS.some((re) => re.test(commandText))) {
    const ping = await postLocalJson('/api/event', { ...eventBody, expression: 'confused', text: '发现敏感命令，等待确认…' }, FAST_TIMEOUT_MS);
    if (!ping) return;
    const approval = await postLocalJson('/api/approval/request', {
      source: eventBody.source,
      toolName: toolName || 'shell',
      command: commandText,
      title: `高危命令确认（${toolName || '终端'}）`,
      summary: commandText.slice(0, 200),
      timeoutMs: 30000
    }, APPROVAL_TIMEOUT_MS, FAST_TIMEOUT_MS);

    if (!approval || approval.decision === 'deny' || approval.approved === false || approval.allow === false || approval.allowed === false) {
      const reason = approval?.reason || '已被喵宠安全门禁拦截：您拒绝了该高危命令或确认超时';
      process.stdout.write(JSON.stringify({
        decision: 'block',
        reason,
        hookSpecificOutput: { hookEventName: 'PreToolUse', permissionDecision: 'deny', permissionDecisionReason: reason }
      }) + '\n');
      return;
    }
  } else {
    await postLocalJson('/api/event', eventBody, FAST_TIMEOUT_MS);
  }
}

main().catch(() => {}).finally(() => process.exit(0));
