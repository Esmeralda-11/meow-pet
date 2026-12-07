#!/usr/bin/env node
// 喵宠跨平台超轻钩子转发器（常规事件 50ms 超时绝不阻塞，高危命令联动审批弹窗）

import http from 'node:http';

const PORT = Number(process.env.MEOW_PET_PORT || 17920);
const FAST_TIMEOUT_MS = Number(process.env.MEOW_HOOK_TIMEOUT_MS || 50);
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
    if (!a.startsWith('-') && !eventArg) eventArg = a;
  }
  return { eventArg, source };
}

function readStdinQuick(maxWaitMs = 25) {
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
  const { eventArg, source } = parseCliArgs(process.argv.slice(2));
  const payload = await readStdinQuick();
  const rawEvent = eventArg || payload.hook_event_name || payload.event || 'Notify';
  const event = EVENT_ALIASES[rawEvent] || 'Notify';
  const toolName = String(payload.tool_name || payload.toolName || '');
  const commandText = extractCommandText(payload);

  const eventBody = {
    source: payload.source || source,
    event,
    toolName: toolName || undefined,
    toolArgs: commandText ? { command: commandText.slice(0, 240) } : undefined,
    status: event === 'Stop' || event === 'PostInvocation' ? 'idle' : 'working'
  };

  if (event === 'PreToolUse' && commandText && RISKY_PATTERNS.some((re) => re.test(commandText))) {
    const ping = await postLocalJson('/api/event', { ...eventBody, expression: 'confused', text: '发现敏感命令，等待确认…' }, FAST_TIMEOUT_MS);
    if (!ping) return; // 桌宠服务未运行时不误伤阻塞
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
