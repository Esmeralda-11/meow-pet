// 五大 AI 客户端适配层 (adapters/*) 结构校验与一键安装器 (cli/install.mjs --dry-run) 测试

import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const REPO_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const ADAPTERS_DIR = path.join(REPO_ROOT, 'adapters');
const INSTALL_SCRIPT = path.join(REPO_ROOT, 'cli', 'install.mjs');

const ADAPTER_CLIENTS = ['antigravity', 'codex', 'qoder', 'workbuddy', 'doubao'];
const INSTALL_TARGETS = ['antigravity', 'codex', 'qoder', 'workbuddy', 'doubao', 'standalone'];

function walkFiles(dir) {
  const out = [];
  for (const ent of fs.readdirSync(dir, { withFileTypes: true })) {
    const abs = path.join(dir, ent.name);
    if (ent.isDirectory()) out.push(...walkFiles(abs));
    else if (ent.isFile()) out.push(abs);
  }
  return out;
}

test('五大客户端适配器目录、JSON 配置与 SKILL.md 完整性校验', (t) => {
  if (!fs.existsSync(ADAPTERS_DIR)) {
    if (process.env.MEOW_STRICT_INTEGRATION === '1') assert.fail('缺少 adapters/ 目录');
    t.skip('adapters/ 尚未合流到当前分支，跳过适配器目录结构测试');
    return;
  }

  for (const client of ADAPTER_CLIENTS) {
    const clientDir = path.join(ADAPTERS_DIR, client);
    assert.equal(fs.existsSync(clientDir) && fs.statSync(clientDir).isDirectory(), true, `缺少客户端适配目录: adapters/${client}`);

    const files = walkFiles(clientDir);
    assert.ok(files.length > 0, `adapters/${client} 目录为空`);

    const jsonFiles = files.filter((f) => f.endsWith('.json'));
    const tomlFiles = files.filter((f) => f.endsWith('.toml'));
    if (client === 'codex') {
      assert.ok(jsonFiles.length + tomlFiles.length > 0, `adapters/${client} 应至少包含一份 TOML 或 JSON 配置文件`);
    } else if (client !== 'doubao') {
      assert.ok(jsonFiles.length > 0, `adapters/${client} 应至少包含一份 JSON 配置文件`);
    }
    for (const jf of jsonFiles) {
      const parsed = JSON.parse(fs.readFileSync(jf, 'utf8'));
      assert.equal(typeof parsed, 'object', `JSON 配置根节点须为对象: ${jf}`);
      assert.notEqual(parsed, null);
    }

    const skillFiles = files.filter((f) => path.basename(f) === 'SKILL.md');
    assert.ok(skillFiles.length >= 1, `adapters/${client} 缺少 SKILL.md 技能说明文件`);

    for (const sf of skillFiles) {
      const text = fs.readFileSync(sf, 'utf8');
      assert.ok(text.trim().length >= 80, `SKILL.md 内容过短: ${sf}`);
      assert.ok(/dahei|大黑|4x3|8x11|meow/i.test(text), `SKILL.md 未包含大黑模板或精灵图制作指引: ${sf}`);
    }
  }
});

test('安装器 cli/install.mjs 对 6 种 --client 执行 --dry-run 零副作用校验', (t) => {
  if (!fs.existsSync(INSTALL_SCRIPT)) {
    if (process.env.MEOW_STRICT_INTEGRATION === '1') assert.fail('缺少 cli/install.mjs');
    t.skip('cli/install.mjs 尚未合流到当前分支，跳过 dry-run 安装测试');
    return;
  }

  const fakeHome = fs.mkdtempSync(path.join(os.tmpdir(), 'meow-install-dry-'));
  try {
    const fakeMeowHome = path.join(fakeHome, '.meow-pet');
    for (const target of INSTALL_TARGETS) {
      const stdout = execFileSync(
        process.execPath,
        [INSTALL_SCRIPT, '--client', target, '--dry-run'],
        {
          cwd: REPO_ROOT,
          encoding: 'utf8',
          env: { ...process.env, HOME: fakeHome, USERPROFILE: fakeHome, MEOW_PET_HOME: fakeMeowHome }
        }
      );
      assert.ok(stdout.trim().length > 0, `install.mjs --client ${target} --dry-run 未输出执行计划`);
    }

    const createdEntries = fs.readdirSync(fakeHome);
    assert.deepEqual(createdEntries, [], `--dry-run 不应在临时 HOME 目录实际落盘文件，实际发现: ${createdEntries.join(', ')}`);
  } finally {
    fs.rmSync(fakeHome, { recursive: true, force: true });
  }
});

test('安装器在检测到 Magpie 时不向 Codex/Qoder/WorkBuddy 分散写入', () => {
  const fakeHome = fs.mkdtempSync(path.join(os.tmpdir(), 'meow-install-magpie-'));
  try {
    fs.mkdirSync(path.join(fakeHome, '.config', 'magpie'), { recursive: true });
    fs.writeFileSync(path.join(fakeHome, '.config', 'magpie', 'library.json'), '{"skills":[],"mcp":[]}\n');
    for (const dir of ['.gemini', '.codex', '.qoder', '.workbuddy']) {
      fs.mkdirSync(path.join(fakeHome, dir), { recursive: true });
    }
    const stdout = execFileSync(
      process.execPath,
      [INSTALL_SCRIPT, '--client', 'auto', '--skip-build', '--home', fakeHome],
      { cwd: REPO_ROOT, encoding: 'utf8', env: { ...process.env, HOME: fakeHome, USERPROFILE: fakeHome } }
    );
    const parsed = JSON.parse(stdout);
    assert.equal(parsed.magpieManaged, true);
    assert.deepEqual(parsed.installedClients, ['antigravity']);
    assert.equal(fs.existsSync(path.join(fakeHome, '.codex', 'skills', 'meow-pet')), false);
    assert.equal(fs.existsSync(path.join(fakeHome, '.codex', 'config.toml')), false);
    assert.equal(fs.existsSync(path.join(fakeHome, '.qoder', 'skills', 'meow-pet')), false);
    assert.equal(fs.existsSync(path.join(fakeHome, '.workbuddy', 'skills', 'meow-pet')), false);
    assert.equal(fs.existsSync(path.join(fakeHome, '.gemini', 'config', 'plugins', 'meow-pet', 'plugin.json')), true);
    if (process.platform === 'darwin') {
      assert.equal(fs.existsSync(path.join(fakeHome, 'Applications', 'MeowPet.app', 'Contents', 'Info.plist')), true);
      assert.equal(fs.existsSync(path.join(fakeHome, 'Applications', 'MeowPet.app', 'Contents', 'MacOS', 'MeowPet')), true);
    }
  } finally {
    fs.rmSync(fakeHome, { recursive: true, force: true });
  }
});

test('Antigravity 侧栏兼容 SafeContentFrame、自适应宿主深浅色且携带鉴权令牌', () => {
  const sidecarDir = path.join(ADAPTERS_DIR, 'antigravity', 'sidecars', 'meow-pet');
  const html = fs.readFileSync(path.join(sidecarDir, 'index.html'), 'utf8');
  const css = fs.readFileSync(path.join(sidecarDir, 'styles.css'), 'utf8');
  const appJs = fs.readFileSync(path.join(sidecarDir, 'app.js'), 'utf8');
  const entryJs = fs.readFileSync(path.join(sidecarDir, 'entry.mjs'), 'utf8');
  assert.match(html, /<script\s+src="\/preload\.js"><\/script>/, '侧栏 index.html 必须引入 /preload.js');
  assert.match(html, /<script\s+src="\/app\.js"><\/script>/, '侧栏 app.js 必须使用经典脚本（禁止 type="module" 以防 SafeContentFrame 拦截）');
  assert.doesNotMatch(html, /type="module"/, '侧栏不得使用 type="module"');
  assert.match(css, /--mp-muted-fg:\s*var\(--muted-foreground/, '侧栏样式必须使用 --mp-* 命名空间并绑定宿主 --muted-foreground');
  assert.doesNotMatch(css, /^\s*--muted:/m, '不得声明裸 --muted 变量与宿主背景变量冲突');
  assert.match(appJs, /window\.sidecar\.fetch/, '侧栏 app.js 必须优先使用 window.sidecar.fetch 携带鉴权令牌');
  assert.match(entryJs, /\/api\/open-workshop/, '侧栏 entry.mjs 必须提供 /api/open-workshop 后端打开工坊通道');
  assert.match(entryJs, /\/api\/asset/, '侧栏 entry.mjs 必须提供 /api/asset 同源头像代理');
  assert.match(entryJs, /ensurePetRunning/, '侧栏 entry.mjs 必须在启动或开店时自动拉起离线桌宠');
});
