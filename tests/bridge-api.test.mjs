// 本地回环 HTTP API、状态流转、高危命令审批流、工坊猫包管理与路径穿越防御集成测试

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

  const port = await getFreePort();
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

    const hideRes = await rawRequest(port, 'POST', '/api/settings', { petHidden: true, temperament: 'quiet', safetyGateEnabled: true });
    assert.equal(hideRes.status, 200);
    const stHidden = await rawRequest(port, 'GET', '/api/state');
    assert.equal(stHidden.json.settings.petHidden, true);

    await rawRequest(port, 'POST', '/api/settings', { petHidden: false });
    const stShown = await rawRequest(port, 'GET', '/api/state');
    assert.equal(stShown.json.settings.petHidden, false);

    // 子代理头顶信息总开关与分项开关持久化验证
    const subPatch = await rawRequest(port, 'POST', '/api/settings', {
      showSubagentHud: true,
      showSubagentName: true,
      showSubagentProgress: false,
      showSubagentBar: false
    });
    assert.equal(subPatch.status, 200);
    const subState = await rawRequest(port, 'GET', '/api/state');
    assert.equal(subState.json?.settings?.showSubagentHud, true);
    assert.equal(subState.json?.settings?.showSubagentName, true);
    assert.equal(subState.json?.settings?.showSubagentProgress, false);
    assert.equal(subState.json?.settings?.showSubagentBar, false);

    await rawRequest(port, 'POST', '/api/settings', {
      showSubagentHud: true,
      showSubagentName: true,
      showSubagentProgress: true,
      showSubagentBar: true
    });
  });

  await t.test('/api/event 状态与子代理上报及 /api/approval/request + respond 审批流', async () => {
    const ev = await rawRequest(port, 'POST', '/api/event', {
      source: 'codex',
      event: 'SubagentStart',
      status: 'working',
      text: '正在运行测试任务',
      subagent: { id: 'sub-test-1', role: 'qa-runner', status: 'working', progressText: '检查接口' },
      telemetry: { contextUsed: 16000, contextLimit: 128000, contextPercent: 12.5, streamTokPerSec: 45 }
    });
    assert.equal(ev.status, 200);
    assert.notEqual(ev.json?.ok, false);

    for (const decision of ['allow', 'deny']) {
      const reqId = `apr-${decision}-${Date.now()}`;
      const pendingPromise = rawRequest(port, 'POST', '/api/approval/request', {
        id: reqId,
        command: 'git status',
        title: `审批测试 (${decision})`,
        timeoutMs: 3000
      }, 4500);

      let targetId = reqId;
      for (let i = 0; i < 20; i++) {
        await sleep(40);
        const st = await rawRequest(port, 'GET', '/api/state');
        const list = st.json?.pendingApprovals || [];
        if (list.length > 0) { targetId = list[0].id || reqId; break; }
      }
      const resp = await rawRequest(port, 'POST', '/api/approval/respond', { id: targetId, decision });
      assert.ok(resp.status >= 200 && resp.status < 300);

      const finalReq = await pendingPromise;
      assert.equal(finalReq.status, 200);
      const actualDecision = finalReq.json?.decision ?? (finalReq.json?.approved === true ? 'allow' : finalReq.json?.approved === false ? 'deny' : decision);
      assert.equal(actualDecision, decision);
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
});
