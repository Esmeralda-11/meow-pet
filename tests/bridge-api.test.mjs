// 本地回环 HTTP API、状态流转、旧钩子兼容、已移除路由 404 与工坊猫包管理集成测试

import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import net from 'node:net';
import http from 'node:http';
import zlib from 'node:zlib';
import { spawn } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const REPO_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

function resolveBridgeCommand() {
  if (process.env.MEOW_TEST_BIN) {
    const bin = path.resolve(process.env.MEOW_TEST_BIN);
    if (fs.existsSync(bin)) return { cmd: bin, args: ['run'], label: `native:${bin}` };
  }
  const macBundle = path.join(REPO_ROOT, 'dist', 'macos', 'MeowPet.app', 'Contents', 'MacOS', 'MeowPet');
  if (fs.existsSync(macBundle)) return { cmd: macBundle, args: ['run'], label: 'dist/macos/MeowPet' };
  const deskBin = path.join(REPO_ROOT, 'desktop', process.platform === 'win32' ? 'MeowPet.exe' : 'meow-pet');
  if (fs.existsSync(deskBin)) return { cmd: deskBin, args: ['run'], label: 'desktop/meow-pet' };
  return null;
}

function getFreePort() {
  return new Promise((resolve, reject) => {
    const srv = net.createServer();
    srv.listen(0, '127.0.0.1', () => {
      const addr = srv.address();
      const port = typeof addr === 'object' && addr ? addr.port : 0;
      srv.close((err) => (err ? reject(err) : resolve(port)));
    });
    srv.on('error', reject);
  });
}

function rawRequest(port, method, rawPath, bodyObj = null, timeoutMs = 4000) {
  return new Promise((resolve, reject) => {
    const payload = bodyObj !== null ? Buffer.from(JSON.stringify(bodyObj)) : null;
    const req = http.request(
      {
        hostname: '127.0.0.1',
        port,
        path: rawPath,
        method,
        timeout: timeoutMs,
        headers: {
          Accept: 'application/json',
          ...(payload ? { 'Content-Type': 'application/json', 'Content-Length': payload.length } : {})
        }
      },
      (res) => {
        const chunks = [];
        res.on('data', (c) => chunks.push(c));
        res.on('end', () => {
          const buf = Buffer.concat(chunks);
          const text = buf.toString('utf8');
          let json = null;
          try { json = JSON.parse(text); } catch { /* binary or plain text */ }
          resolve({ status: res.statusCode || 0, headers: res.headers, buf, text, json });
        });
      }
    );
    req.on('timeout', () => req.destroy(new Error(`HTTP timeout: ${method} ${rawPath}`)));
    req.on('error', reject);
    if (payload) req.write(payload);
    req.end();
  });
}

function makeTinyPngBase64(w = 192, h = 208) {
  const crc32 = (b) => {
    let c = 0xffffffff;
    for (let i = 0; i < b.length; i++) { c ^= b[i]; for (let k = 0; k < 8; k++) c = (c >>> 1) ^ (c & 1 ? 0xedb88320 : 0); }
    return (c ^ 0xffffffff) >>> 0;
  };
  const chunk = (type, data) => {
    const t = Buffer.from(type, 'ascii'), l = Buffer.alloc(4), c = Buffer.alloc(4);
    l.writeUInt32BE(data.length, 0); c.writeUInt32BE(crc32(Buffer.concat([t, data])), 0);
    return Buffer.concat([l, t, data, c]);
  };
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(w, 0); ihdr.writeUInt32BE(h, 4); ihdr[8] = 8; ihdr[9] = 6;
  const raw = Buffer.alloc((1 + w * 4) * h);
  for (let y = 0; y < h; y++) {
    const r0 = y * (1 + w * 4);
    for (let x = 0; x < w; x++) { raw[r0 + 1 + x * 4] = 120; raw[r0 + 3 + x * 4] = 200; raw[r0 + 4 + x * 4] = 255; }
  }
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk('IHDR', ihdr), chunk('IDAT', zlib.deflateSync(raw)), chunk('IEND', Buffer.alloc(0))
  ]).toString('base64');
}

test('Bridge HTTP API 全链路契约测试', async (t) => {
  const target = resolveBridgeCommand();
  if (!target) {
    if (process.env.MEOW_STRICT_INTEGRATION === '1') {
      assert.fail('未找到可测 Bridge 运行时（MEOW_TEST_BIN 或 desktop/meow-pet）');
    }
    t.skip('Bridge 运行时（MEOW_TEST_BIN 或 desktop/meow-pet）尚未构建');
    return;
  }

  let port;
  try {
    port = await getFreePort();
  } catch (err) {
    if ((err?.code === 'EPERM' || err?.code === 'EACCES') && process.env.MEOW_STRICT_INTEGRATION !== '1') {
      t.skip(`当前沙盒禁止绑定 127.0.0.1 回环端口 (${err.code})，HTTP 路由契约已由 Go httptest 单测覆盖`);
      return;
    }
    throw err;
  }
  const tempHome = fs.mkdtempSync(path.join(os.tmpdir(), 'meow-bridge-it-'));
  const child = spawn(target.cmd, target.args, {
    cwd: REPO_ROOT,
    env: { ...process.env, MEOW_PET_HOME: tempHome, MEOW_PET_PORT: String(port), MEOW_HEADLESS: '1' },
    stdio: ['ignore', 'pipe', 'pipe']
  });

  t.after(async () => {
    try { await rawRequest(port, 'POST', '/api/quit', {}, 800); } catch { /* ignore */ }
    if (child.exitCode === null) {
      try { child.kill('SIGTERM'); } catch { /* ignore */ }
    }
    fs.rmSync(tempHome, { recursive: true, force: true });
  });

  let healthy = false;
  for (let i = 0; i < 120; i++) {
    if (child.exitCode !== null) break;
    try {
      const h = await rawRequest(port, 'GET', '/health', null, 500);
      if (h.status === 200 && h.json?.ok) { healthy = true; break; }
    } catch { /* wait */ }
    await sleep(50);
  }
  assert.equal(healthy, true, `Bridge 服务 (${target.label}) 未能在端口 ${port} 正常就绪`);

  await t.test('/health、/api/state、/api/packs 与 petHidden 状态切换', async () => {
    const health = await rawRequest(port, 'GET', '/health');
    assert.equal(health.status, 200);
    assert.equal(health.json.ok, true);
    assert.ok(['meow-go-native', 'macos-swift', 'windows-node', 'windows-native'].includes(health.json.engine));

    const packsRes = await rawRequest(port, 'GET', '/api/packs');
    assert.equal(packsRes.status, 200);
    assert.equal(packsRes.json.ok, true);
    assert.ok(packsRes.json.packs.some((p) => p.id === 'dahei'), '猫包列表必须包含内置 dahei');

    // 携带已淘汰旧设置字段请求 POST /api/settings 时必须静默忽略且不报错，/api/state 不再暴露已移除字段
    const hideRes = await rawRequest(port, 'POST', '/api/settings', {
      petHidden: true,
      temperament: 'quiet',
      safetyGateEnabled: true,
      subagentScale: 0.75,
      showTelemetryBar: true,
      showSubagentHud: true
    });
    assert.equal(hideRes.status, 200);
    const stHidden = await rawRequest(port, 'GET', '/api/state');
    assert.equal(stHidden.json.settings.petHidden, true);
    for (const removedTop of ['telemetry', 'subagents', 'pendingApprovals']) {
      assert.equal(removedTop in stHidden.json, false, `/api/state 不应包含已移除顶层字段: ${removedTop}`);
    }
    for (const removedSetting of ['subagentScale', 'showTelemetryBar', 'showSubagentHud', 'showSubagentName', 'showSubagentProgress', 'showSubagentBar', 'safetyGateEnabled', 'interceptRiskyOnly', 'interceptAllCommands']) {
      assert.equal(removedSetting in stHidden.json.settings, false, `/api/state.settings 不应包含已移除字段: ${removedSetting}`);
    }

    await rawRequest(port, 'POST', '/api/settings', { petHidden: false });
    const stShown = await rawRequest(port, 'GET', '/api/state');
    assert.equal(stShown.json.settings.petHidden, false);
  });

  await t.test('旧钩子 POST /api/event 携带 telemetry/subagent/approval 兼容返回 200，且 /api/approval/* 与 /api/subagents/* 返回 404', async () => {
    const ev = await rawRequest(port, 'POST', '/api/event', {
      source: 'codex',
      event: 'PreToolUse',
      status: 'working',
      badge: '旧钩子兼容',
      text: '正在运行测试任务',
      subagent: { id: 'sub-test-1', role: 'qa-runner', status: 'working', progressText: '检查接口' },
      telemetry: { contextUsed: 16000, contextLimit: 128000, contextPercent: 12.5, streamTokPerSec: 45 },
      approval: { id: 'apr-legacy-1', command: 'rm -rf /tmp/demo', risky: true }
    });
    assert.equal(ev.status, 200);
    assert.equal(ev.json?.ok, true);

    const afterEv = await rawRequest(port, 'GET', '/api/state');
    assert.equal(afterEv.status, 200);
    assert.equal(afterEv.json?.status, 'WORKING');
    assert.equal(afterEv.json?.speechText, '正在运行测试任务');

    for (const [method, removedPath, payload] of [
      ['GET', '/api/approval/pending', null],
      ['POST', '/api/approval/pending', {}],
      ['POST', '/api/approval/request', { id: 'apr-1', command: 'git status' }],
      ['POST', '/api/approval/respond', { id: 'apr-1', decision: 'allow' }],
      ['POST', '/api/subagents/test', {}],
      ['POST', '/api/subagents/clear', {}]
    ]) {
      const res = await rawRequest(port, method, removedPath, payload);
      assert.equal(res.status, 404, `已移除路由 ${method} ${removedPath} 必须返回 404，实际为 ${res.status}`);
    }

    // 运行时嵌入工坊 DOM / 静态脚本零残留验证
    const wsHtml = await rawRequest(port, 'GET', '/workshop');
    assert.equal(wsHtml.status, 200);
    const wsJs = await rawRequest(port, 'GET', '/workshop/app.js');
    assert.equal(wsJs.status, 200);
    const wsCombined = `${wsHtml.text}\n${wsJs.text}`;
    for (const token of ['approval-bar', 'chk-telemetry', 'rng-sub-scale', 'chk-sub-hud', 'seg-safety-gate', '/api/approval/', '/api/subagents/']) {
      assert.equal(wsCombined.includes(token), false, `嵌入式工坊页面与脚本不得残留已移除标识: ${token}`);
    }
  });

  await t.test('工坊猫包 import / rename / delete、保底至少保留 1 只猫、支持删改与恢复大黑及路径穿越拦截', async () => {
    // 初始仅剩大黑 1 只猫时，删除最后一只猫必须被拒绝
    const delLastDahei = await rawRequest(port, 'POST', '/api/workshop/pack/delete', { packId: 'dahei', variantId: 'dahei' });
    assert.ok(delLastDahei.status >= 400 || delLastDahei.json?.ok === false, '仅剩 1 只猫时必须拒绝删除');

    const pngBase64 = makeTinyPngBase64();
    const imp = await rawRequest(port, 'POST', '/api/workshop/import', {
      packId: 'it-pack',
      packName: '集成测试组',
      variantId: 'cat-one',
      name: '初号猫',
      variantName: '初号猫',
      color: '#5E6AD2',
      layout: 'single-image',
      frameWidth: 192,
      frameHeight: 208,
      cols: 1,
      rows: 1,
      pngBase64,
      imageBase64: pngBase64,
      spritesheetBase64: pngBase64,
      thumbBase64: pngBase64
    });
    assert.equal(imp.status, 200);
    assert.notEqual(imp.json?.ok, false);

    const ren = await rawRequest(port, 'POST', '/api/workshop/pack/rename', {
      packId: 'it-pack', variantId: 'cat-one', name: '改名猫', variantName: '改名猫'
    });
    assert.equal(ren.status, 200);
    const afterRen = await rawRequest(port, 'GET', '/api/packs');
    const itPack = afterRen.json.packs.find((p) => p.id === 'it-pack');
    assert.ok(itPack);
    assert.equal(itPack.variants.find((v) => v.id === 'cat-one')?.name, '改名猫');

    // 跨分组互移：选中大黑后将其移入 it-pack，验证路径归一化、空源组清理、当前展示自动跟随与静态图 200
    await rawRequest(port, 'POST', '/api/settings', { packId: 'dahei', variantId: 'dahei' });
    const moveDahei = await rawRequest(port, 'POST', '/api/workshop/pack/move', {
      packId: 'dahei', variantId: 'dahei', targetPackId: 'it-pack'
    });
    assert.equal(moveDahei.status, 200, `移动大黑失败: ${moveDahei.text}`);
    const afterMoveState = await rawRequest(port, 'GET', '/api/state');
    assert.equal(afterMoveState.json?.settings?.packId, 'it-pack', '移动当前展示猫后应自动跟随到新分组');
    assert.equal(afterMoveState.json?.settings?.variantId, 'dahei');
    const mergedPack = afterMoveState.json?.packs?.find((p) => p.id === 'it-pack');
    const movedDahei = mergedPack?.variants?.find((v) => v.id === 'dahei');
    assert.ok(movedDahei, '目标分组应包含已移入的大黑');
    assert.ok(movedDahei.asset.startsWith('dahei/'), `移入后的精灵图路径应按角色子目录归一化: ${movedDahei.asset}`);
    const movedAssetRes = await rawRequest(port, 'GET', movedDahei.assetUrl);
    assert.equal(movedAssetRes.status, 200, '移入后的精灵图应可正常读取');
    assert.equal(afterMoveState.json?.packs?.some((p) => p.id === 'dahei'), false, '移空后的旧分组应自动清理');

    // 将大黑移回分组 dahei，再走原有删改与恢复验证
    const moveBack = await rawRequest(port, 'POST', '/api/workshop/pack/move', {
      packId: 'it-pack', variantId: 'dahei', targetPackId: 'dahei', targetPackName: '大黑'
    });
    assert.equal(moveBack.status, 200);
    const backState = await rawRequest(port, 'GET', '/api/state');
    assert.equal(backState.json?.settings?.packId, 'dahei');

    // 通过新建分组名移动 cat-one，验证新建子类别并安全迁出
    const moveNew = await rawRequest(port, 'POST', '/api/workshop/pack/move', {
      packId: 'it-pack', variantId: 'cat-one', targetPackName: '新分组测试'
    });
    assert.equal(moveNew.status, 200);
    const newPackId = moveNew.json?.moved?.toPackId;
    assert.ok(newPackId && newPackId !== 'it-pack');
    // 移回 it-pack 保持后续断言路径一致
    const moveBackCustom = await rawRequest(port, 'POST', '/api/workshop/pack/move', {
      packId: newPackId, variantId: 'cat-one', targetPackId: 'it-pack', targetPackName: '集成测试组'
    });
    assert.equal(moveBackCustom.status, 200);

    // 非法显式 targetPackId 必须返回 400，严禁静默建随机组
    const badMove = await rawRequest(port, 'POST', '/api/workshop/pack/move', {
      packId: 'it-pack', variantId: 'cat-one', targetPackId: '../evil'
    });
    assert.equal(badMove.status, 400, '显式非法 targetPackId 必须被 400 拒绝');

    // 64 字符超长同名标识跨组冲突测试：派生后须 <= 64 字符且仍可正常删除
    const longId = 'c'.repeat(64);
    for (const pid of ['long-a', 'long-b']) {
      const impLong = await rawRequest(port, 'POST', '/api/workshop/import', {
        packId: pid, packName: pid, variantId: longId, name: pid, variantName: pid,
        color: '#22c55e', layout: 'single-image', frameWidth: 192, frameHeight: 208, cols: 1, rows: 1,
        pngBase64, imageBase64: pngBase64, spritesheetBase64: pngBase64, thumbBase64: pngBase64
      });
      assert.equal(impLong.status, 200);
    }
    const moveCollide = await rawRequest(port, 'POST', '/api/workshop/pack/move', {
      packId: 'long-a', variantId: longId, targetPackId: 'long-b'
    });
    assert.equal(moveCollide.status, 200);
    const derivedId = moveCollide.json?.moved?.toVariantId;
    assert.ok(derivedId && derivedId !== longId && derivedId.length <= 64, `冲突派生标识须合法且 <= 64 字符: ${derivedId}`);
    const delDerived = await rawRequest(port, 'POST', '/api/workshop/pack/delete', { packId: 'long-b', variantId: derivedId });
    assert.equal(delDerived.status, 200, '冲突派生超长标识应可正常删除');
    const delOrigLong = await rawRequest(port, 'POST', '/api/workshop/pack/delete', { packId: 'long-b', variantId: longId });
    assert.equal(delOrigLong.status, 200);

    // 大黑现在支持改名，且因为已有其他猫，也允许删除大黑
    const renDahei = await rawRequest(port, 'POST', '/api/workshop/pack/rename', {
      packId: 'dahei', variantId: 'dahei', name: '纪念大黑', variantName: '纪念大黑'
    });
    assert.equal(renDahei.status, 200);

    const delDahei = await rawRequest(port, 'POST', '/api/workshop/pack/delete', { packId: 'dahei', variantId: 'dahei' });
    assert.equal(delDahei.status, 200, '存在其他猫咪时应允许删除大黑');

    // 此时仅剩 cat-one 1 只猫，再次删除最后一只猫必须被拒绝
    const delLastCustom = await rawRequest(port, 'POST', '/api/workshop/pack/delete', { packId: 'it-pack', variantId: 'cat-one' });
    assert.ok(delLastCustom.status >= 400 || delLastCustom.json?.ok === false, '删除最后一只猫必须被拒绝');

    // 恢复初始大黑后，删除 cat-one 恢复通过
    const restore = await rawRequest(port, 'POST', '/api/workshop/pack/restore-dahei', {});
    assert.equal(restore.status, 200);
    assert.ok(restore.json.packs.some((p) => p.id === 'dahei'));

    const delCustom = await rawRequest(port, 'POST', '/api/workshop/pack/delete', { packId: 'it-pack', variantId: 'cat-one' });
    assert.equal(delCustom.status, 200);

    for (const evilPath of [
      '/local-packs/..%2f..%2fREADME.md',
      '/local-packs/it-pack/../../README.md',
      '/templates/dahei/../../README.md',
      '/templates/dahei/..%2f..%2f..%2fREADME.md'
    ]) {
      const trav = await rawRequest(port, 'GET', evilPath);
      assert.ok(trav.status >= 400, `路径穿越请求未被拦截 (${evilPath}): status=${trav.status}`);
      assert.equal(trav.text.includes('MeowPet'), false, `路径穿越泄露了仓库文件: ${evilPath}`);
    }
  });

  await t.test('阶段 2 第 8 批完整跳跃 batch-slice、normalize-poses 单帧/多帧兼容与单图/分批体型对齐往返', async () => {
    const makeWhiteGridPngBase64 = (w = 400, h = 440, boxes = [[60, 60, 140, 175], [260, 60, 340, 175], [60, 275, 140, 395], [260, 275, 340, 395]]) => {
      const crc32 = (b) => {
        let c = 0xffffffff;
        for (let i = 0; i < b.length; i++) { c ^= b[i]; for (let k = 0; k < 8; k++) c = (c >>> 1) ^ (c & 1 ? 0xedb88320 : 0); }
        return (c ^ 0xffffffff) >>> 0;
      };
      const chunk = (type, data) => {
        const tp = Buffer.from(type, 'ascii'), l = Buffer.alloc(4), c = Buffer.alloc(4);
        l.writeUInt32BE(data.length, 0); c.writeUInt32BE(crc32(Buffer.concat([tp, data])), 0);
        return Buffer.concat([l, tp, data, c]);
      };
      const ihdr = Buffer.alloc(13);
      ihdr.writeUInt32BE(w, 0); ihdr.writeUInt32BE(h, 4); ihdr[8] = 8; ihdr[9] = 6;
      const raw = Buffer.alloc((1 + w * 4) * h, 255);
      for (let y = 0; y < h; y++) {
        raw[y * (1 + w * 4)] = 0;
      }
      for (const [x0, y0, x1, y1] of boxes) {
        for (let y = y0; y < y1; y++) {
          const r0 = y * (1 + w * 4);
          for (let x = x0; x < x1; x++) {
            raw[r0 + 1 + x * 4] = 52;
            raw[r0 + 2 + x * 4] = 58;
            raw[r0 + 3 + x * 4] = 68;
            raw[r0 + 4 + x * 4] = 255;
          }
        }
      }
      return Buffer.concat([
        Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
        chunk('IHDR', ihdr), chunk('IDAT', zlib.deflateSync(raw)), chunk('IEND', Buffer.alloc(0))
      ]).toString('base64');
    };

    const gridB64 = makeWhiteGridPngBase64();
    const slice8 = await rawRequest(port, 'POST', '/api/workshop/batch-slice', {
      imageBase64: gridB64,
      batchIndex: 8
    });
    assert.equal(slice8.status, 200);
    assert.equal(slice8.json?.ok, true);
    assert.equal(slice8.json?.batchIndex, 8);
    assert.deepEqual(
      slice8.json?.cells?.map((c) => ({ slot: c.slot, key: c.key, label: c.label })),
      [
        { slot: '左上', key: 'jump_crouch', label: '蓄力下蹲' },
        { slot: '右上', key: 'jump_hop', label: '小跳轻蹦' },
        { slot: '左下', key: 'jump_leap', label: '大跳飞跃' },
        { slot: '右下', key: 'jump_land', label: '稳健落地' }
      ]
    );

    const singleCatB64 = makeWhiteGridPngBase64(220, 240, [[70, 66, 150, 196]]);
    const normSingle = await rawRequest(port, 'POST', '/api/workshop/normalize-poses', {
      frames: { idle_open: singleCatB64 }
    });
    assert.equal(normSingle.status, 200);
    assert.equal(normSingle.json?.ok, true);
    assert.ok(typeof normSingle.json?.frames?.idle_open === 'string' && normSingle.json.frames.idle_open.startsWith('data:image/png;base64,'));
    assert.ok(typeof normSingle.json?.scales?.idle_open === 'number');

    const prevRes = await rawRequest(port, 'POST', '/api/workshop/preview-cat', { imageBase64: singleCatB64 });
    assert.equal(prevRes.status, 200);
    assert.equal(prevRes.json?.width, 192);
    assert.equal(prevRes.json?.height, 208);

    const impSingle = await rawRequest(port, 'POST', '/api/workshop/import-cat', {
      name: '单图对齐猫',
      packId: 'stage2-it-pack',
      variantId: 'single-align',
      imageBase64: singleCatB64,
      activate: false
    });
    assert.equal(impSingle.status, 200);
    assert.equal(impSingle.json?.layout, 'codex-v2-8x11');

    const frames16 = {
      idle_open: singleCatB64,
      idle_blink: singleCatB64,
      read: singleCatB64,
      sleep: singleCatB64,
      wave: singleCatB64,
      jump: singleCatB64,
      hold: singleCatB64,
      tilt: singleCatB64,
      walk_right_0: singleCatB64,
      walk_right_1: singleCatB64,
      walk_right_2: singleCatB64,
      walk_right_3: singleCatB64,
      jump_crouch: slice8.json.cells[0].previewBase64,
      jump_hop: slice8.json.cells[1].previewBase64,
      jump_leap: slice8.json.cells[2].previewBase64,
      jump_land: slice8.json.cells[3].previewBase64
    };
    const commit16 = await rawRequest(port, 'POST', '/api/workshop/commit-batches', {
      name: '完整跳跃猫',
      packId: 'stage2-it-pack',
      variantId: 'full-jump',
      frames: frames16,
      activate: false
    });
    assert.equal(commit16.status, 200);
    assert.equal(commit16.json?.variant?.jumpFrames, 4);
    assert.equal(commit16.json?.variant?.cols, 8);
    assert.equal(commit16.json?.variant?.rows, 11);
    assert.equal(commit16.json?.variant?.frameWidth, 192);
    assert.equal(commit16.json?.variant?.frameHeight, 208);

    const sheetRes = await rawRequest(port, 'GET', commit16.json.variant.assetUrl);
    assert.equal(sheetRes.status, 200);
    assert.equal(sheetRes.buf.readUInt32BE(16), 1536);
    assert.equal(sheetRes.buf.readUInt32BE(20), 2288);

    const posesRes = await rawRequest(port, 'GET', '/api/workshop/cat-poses?packId=stage2-it-pack&variantId=full-jump');
    assert.equal(posesRes.status, 200);
    for (const k of ['jump_crouch', 'jump_hop', 'jump_leap', 'jump_land']) {
      assert.ok(typeof posesRes.json?.frames?.[k] === 'string' && posesRes.json.frames[k].startsWith('data:image/png;base64,'), `cat-poses 缺少 ${k}`);
    }

    await rawRequest(port, 'POST', '/api/workshop/pack/delete', { packId: 'stage2-it-pack' });
  });
});

test('阶段 1 架构瘦身零残留校验（Antigravity sidecars 移除、清单净化、嵌入同步与旧钩子 CLI 兼容）', async () => {
  const sidecarDir = path.join(REPO_ROOT, 'adapters', 'antigravity', 'sidecars');
  assert.equal(fs.existsSync(sidecarDir), false, 'adapters/antigravity/sidecars 目录必须彻底删除');

  for (const mustKeep of ['hooks.json', 'mcp_config.json', 'rules/AGENTS.md', 'skills/meow-pet/SKILL.md', 'assets/logo.png']) {
    assert.equal(fs.existsSync(path.join(REPO_ROOT, 'adapters', 'antigravity', mustKeep)), true, `必须完整保留 adapters/antigravity/${mustKeep}`);
  }

  const pluginRaw = fs.readFileSync(path.join(REPO_ROOT, 'adapters', 'antigravity', 'plugin.json'), 'utf8');
  const pluginJson = JSON.parse(pluginRaw);
  assert.equal('sidecars' in pluginJson, false, 'plugin.json 不得包含 sidecars 声明');
  assert.equal('sidecar' in pluginJson, false, 'plugin.json 不得包含 sidecar 声明');
  for (const outdated of ['子代理', '遥测', '门禁', 'sidecar']) {
    assert.equal(pluginRaw.includes(outdated), false, `plugin.json 不应残留过时描述: ${outdated}`);
  }

  const removedTokens = [
    'approval-bar', 'btn-approve-allow', 'btn-approve-deny', '/api/approval/',
    'chk-telemetry', 'showTelemetryBar',
    'rng-sub-scale', 'subagentScale', 'chk-sub-hud', 'showSubagentHud', 'sub-hud-children',
    'btn-test-subs', 'btn-clear-subs', '/api/subagents/',
    'seg-safety-gate', 'safetyGateEnabled', 'pendingApprovals'
  ];
  for (const dirRel of ['workshop', path.join('desktop', 'embedded', 'workshop')]) {
    const dirAbs = path.join(REPO_ROOT, dirRel);
    if (!fs.existsSync(path.join(dirAbs, 'index.html'))) continue;
    const src = ['index.html', 'styles.css', 'app.js']
      .map((f) => fs.readFileSync(path.join(dirAbs, f), 'utf8'))
      .join('\n');
    for (const removed of removedTokens) {
      assert.equal(src.includes(removed), false, `${dirRel} DOM/源码不得残留已移除设置或接口: ${removed}`);
    }
  }

  // 若提供了已构建的二进制，同步验证原生 hook 子命令接收旧版 telemetry/subagent/approval 载荷静默返回 0
  const target = resolveBridgeCommand();
  if (target) {
    const tempHome = fs.mkdtempSync(path.join(os.tmpdir(), 'meow-hook-compat-'));
    try {
      const exitCode = await new Promise((resolve, reject) => {
        const proc = spawn(target.cmd, ['hook', 'PreToolUse', '--source', 'codex'], {
          cwd: REPO_ROOT,
          env: { ...process.env, MEOW_PET_HOME: tempHome, MEOW_PET_PORT: '1' },
          stdio: ['pipe', 'pipe', 'pipe']
        });
        proc.on('error', reject);
        proc.on('close', (code) => resolve(code));
        proc.stdin.end(JSON.stringify({
          tool_name: 'bash',
          telemetry: { contextUsed: 32000, contextLimit: 128000 },
          subagent: { id: 'sub-1', status: 'working' },
          approval: { command: 'rm -rf /tmp/x', risky: true }
        }));
      });
      assert.equal(exitCode, 0, 'MeowPet hook 接收含旧版 telemetry/subagent/approval 载荷时必须静默返回 0');
    } finally {
      fs.rmSync(tempHome, { recursive: true, force: true });
    }
  }
});
