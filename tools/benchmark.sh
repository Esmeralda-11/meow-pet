#!/usr/bin/env bash
# MeowPet macOS 原生性能实测脚本（体积、冷启动耗时、显示待机与隐藏休眠 CPU%/RSS MB）
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
BIN_PATH="${REPO_ROOT}/macos-native/.build/release/meow-pet"
PORT="17929"
OUT_JSON=""

while [[ $# -gt 0 ]]; do
  case "$1" in
    --bin) BIN_PATH="$2"; shift 2 ;;
    --port) PORT="$2"; shift 2 ;;
    --out) OUT_JSON="$2"; shift 2 ;;
    -h|--help)
      echo "用法: bash tools/benchmark.sh [--bin <path>] [--port 17929] [--out <jsonPath>]"
      exit 0 ;;
    *) echo "[ERROR] 未知参数: $1" >&2; exit 1 ;;
  esac
done

export PATH="${HOMEBREW_PREFIX:-/opt/homebrew}/bin:/usr/local/bin:${PATH}"

node --input-type=module - "${BIN_PATH}" "${PORT}" "${OUT_JSON}" <<'EOF'
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import http from 'node:http';
import { spawn, execFileSync } from 'node:child_process';

const [binArg, portArg, outJsonArg] = process.argv.slice(2);
const binPath = path.resolve(binArg);
const port = Number(portArg || 17929);

try {
  fs.accessSync(binPath, fs.constants.X_OK);
} catch {
  console.error(`[ERROR] 未找到可执行原生二进制: ${binPath}`);
  console.error('请先编译 macOS Release 版本: (cd macos-native && swift build -c release)');
  process.exit(2);
}

const reqLoopback = (method, reqPath, bodyObj = null, timeoutMs = 1200) =>
  new Promise((resolve, reject) => {
    const payload = bodyObj ? Buffer.from(JSON.stringify(bodyObj)) : null;
    const req = http.request(
      {
        hostname: '127.0.0.1',
        port,
        path: reqPath,
        method,
        timeout: timeoutMs,
        headers: payload ? { 'Content-Type': 'application/json', 'Content-Length': payload.length } : {}
      },
      (res) => {
        const chunks = [];
        res.on('data', (c) => chunks.push(c));
        res.on('end', () => resolve({ status: res.statusCode || 0, text: Buffer.concat(chunks).toString('utf8') }));
      }
    );
    req.on('timeout', () => req.destroy(new Error('timeout')));
    req.on('error', reject);
    if (payload) req.write(payload);
    req.end();
  });

const tempHome = fs.mkdtempSync(path.join(os.tmpdir(), 'meow-pet-bench-'));
const binarySizeMb = Number((fs.statSync(binPath).size / 1048576).toFixed(2));
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

function parseCpuTimeSec(pid) {
  try {
    const out = execFileSync('ps', ['-o', 'time=', '-p', String(pid)], {
      encoding: 'utf8',
      env: { ...process.env, LC_ALL: 'C' }
    }).trim();
    if (!out) return 0;
    const parts = out.split(':');
    if (parts.length === 2) return Number(parts[0]) * 60 + Number(parts[1]);
    if (parts.length === 3) return Number(parts[0]) * 3600 + Number(parts[1]) * 60 + Number(parts[2]);
    return Number(out) || 0;
  } catch {
    return 0;
  }
}

async function sample5Seconds(pid) {
  const t0 = performance.now();
  const c0 = parseCpuTimeSec(pid);
  let cpuSum = 0, rssMbSum = 0, count = 0;
  for (let i = 0; i < 5; i++) {
    await sleep(1000);
    try {
      const out = execFileSync('ps', ['-o', '%cpu=,rss=', '-p', String(pid)], {
        encoding: 'utf8',
        env: { ...process.env, LC_ALL: 'C' }
      }).trim();
      if (!out) break;
      const [cpu, rssKb] = out.split(/\s+/);
      cpuSum += Number(cpu || 0);
      rssMbSum += Number(rssKb || 0) / 1024;
      count++;
    } catch {
      break;
    }
  }
  const wallSec = Math.max(0.1, (performance.now() - t0) / 1000);
  const c1 = parseCpuTimeSec(pid);
  const steadyCpuPct = Number((Math.max(0, c1 - c0) / wallSec * 100).toFixed(2));
  return count
    ? { steadyCpuPct, psEwmaCpuPct: Number((cpuSum / count).toFixed(2)), avgRssMb: Number((rssMbSum / count).toFixed(2)) }
    : { steadyCpuPct: 0, psEwmaCpuPct: 0, avgRssMb: 0 };
}

let child = null;
const cleanup = () => {
  if (child && child.exitCode === null) {
    try { child.kill('SIGTERM'); } catch { /* ignore */ }
  }
  fs.rmSync(tempHome, { recursive: true, force: true });
};
process.on('SIGINT', () => { cleanup(); process.exit(130); });
process.on('SIGTERM', () => { cleanup(); process.exit(143); });

try {
  const t0 = performance.now();
  child = spawn(binPath, ['run'], {
    env: { ...process.env, MEOW_PET_HOME: tempHome, MEOW_PET_PORT: String(port) },
    stdio: 'ignore'
  });

  let ready = false;
  for (let i = 0; i < 250; i++) {
    if (child.exitCode !== null) break;
    try {
      const res = await reqLoopback('GET', '/health', null, 400);
      if (res.status === 200) { ready = true; break; }
    } catch { /* retry */ }
    await sleep(20);
  }
  if (!ready) {
    console.error(`[ERROR] 服务未能在预期时间内响应 200 (127.0.0.1:${port}/health)`);
    process.exit(3);
  }
  const coldStartMs = Math.round(performance.now() - t0);

  await reqLoopback('POST', '/api/settings', { petHidden: false, roam: 'off' });
  await sleep(1500);
  const visibleIdle5s = await sample5Seconds(child.pid);

  await reqLoopback('POST', '/api/settings', { petHidden: true });
  await sleep(500);
  const hidden5s = await sample5Seconds(child.pid);

  let gracefulQuit = false;
  try {
    await reqLoopback('POST', '/api/quit', {});
    for (let i = 0; i < 25; i++) {
      if (child.exitCode !== null) { gracefulQuit = true; break; }
      await sleep(100);
    }
  } catch {
    if (child.exitCode !== null) gracefulQuit = true;
  }

  const report = { binaryPath: binPath, port, binarySizeMb, coldStartMs, visibleIdle5s, hidden5s, gracefulQuit };
  const jsonText = JSON.stringify(report, null, 2);
  if (outJsonArg) fs.writeFileSync(path.resolve(outJsonArg), `${jsonText}\n`, 'utf8');

  console.log(jsonText);
  console.log('\n| 指标维度 | 实测数值 | SPEC 目标红线 |\n|---|---|---|');
  console.log(`| 二进制体积 | ${binarySizeMb} MB | ~2–5 MB |`);
  console.log(`| 冷启动到 /health 200 | ${coldStartMs} ms | 极速就绪 |`);
  console.log(`| 显示待机 (5s 稳态增量) | 稳态 CPU ${visibleIdle5s.steadyCpuPct}% (EWMA ${visibleIdle5s.psEwmaCpuPct}%) / RSS ${visibleIdle5s.avgRssMb} MB | CPU < 0.3% / 极低内存 |`);
  console.log(`| 隐藏休眠 petHidden=true (5s 稳态增量) | 稳态 CPU ${hidden5s.steadyCpuPct}% (EWMA ${hidden5s.psEwmaCpuPct}%) / RSS ${hidden5s.avgRssMb} MB | CPU 0.0% |`);
  console.log(`| 优雅退出 (/api/quit) | ${gracefulQuit} | true |`);
} finally {
  cleanup();
}
EOF
