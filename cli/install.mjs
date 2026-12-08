#!/usr/bin/env node
// 喵宠五大客户端按需薄适配一键安装器（装在哪显哪，严守公私猫包隔离）

import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const VALID_CLIENTS = ['auto', 'magpie', 'antigravity', 'codex', 'qoder', 'workbuddy', 'doubao', 'standalone'];
const REPO_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');

function parseArgs(argv) {
  const opts = { client: 'auto', dryRun: false, skipBuild: false, home: os.homedir(), help: false };
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === '--dry-run') opts.dryRun = true;
    else if (arg === '--skip-build') opts.skipBuild = true;
    else if (arg === '-h' || arg === '--help') opts.help = true;
    else if (arg === '--client' && argv[i + 1]) opts.client = argv[++i].toLowerCase();
    else if (arg.startsWith('--client=')) opts.client = arg.slice(9).toLowerCase();
    else if (arg === '--home' && argv[i + 1]) opts.home = path.resolve(argv[++i]);
    else if (arg.startsWith('--home=')) opts.home = path.resolve(arg.slice(7));
    else throw new Error(`未知命令行参数: ${arg}`);
  }
  if (!VALID_CLIENTS.includes(opts.client)) {
    throw new Error(`不支持的客户端类型 "${opts.client}"，可选值: ${VALID_CLIENTS.join(' | ')}`);
  }
  return opts;
}

function detectMagpie(homeDir) {
  return fs.existsSync(path.join(homeDir, '.config', 'magpie', 'library.json'));
}

function detectInstalledClients(homeDir) {
  if (detectMagpie(homeDir)) {
    // 检测到 Magpie 统一管家：严禁向各客户端散装技能与 MCP，仅保留 Antigravity 原生插件（钩子/侧边栏必需）
    return fs.existsSync(path.join(homeDir, '.gemini')) ? ['antigravity'] : ['standalone'];
  }
  const probes = [
    ['antigravity', path.join(homeDir, '.gemini')],
    ['codex', path.join(homeDir, '.codex')],
    ['qoder', path.join(homeDir, '.qoder')],
    ['workbuddy', path.join(homeDir, '.workbuddy')],
    ['doubao', path.join(homeDir, '.doubao')]
  ];
  const found = probes.filter(([, dir]) => fs.existsSync(dir)).map(([id]) => id);
  return found.length ? found : ['standalone'];
}

function renderTemplateText(raw, vars) {
  const escSingle = (s) => s.replaceAll("'", "'\\''");
  return raw
    .replaceAll('${MEOW_PET_REPO_SH}', escSingle(vars.repoPosix))
    .replaceAll('${MEOW_PET_REPO}', vars.repoPosix)
    .replaceAll('${MEOW_PET_HOME}', vars.meowHomePosix);
}

function createActionRecorder(dryRun) {
  const actions = [];
  const ensureDir = (dir) => {
    actions.push({ op: 'mkdir', target: dir });
    if (!dryRun) fs.mkdirSync(dir, { recursive: true });
  };
  const writeText = (dest, content, { executable = false, skipIfExists = false } = {}) => {
    if (skipIfExists && fs.existsSync(dest)) {
      actions.push({ op: 'keep-existing', target: dest });
      return;
    }
    actions.push({ op: 'write', target: dest });
    if (!dryRun) {
      fs.mkdirSync(path.dirname(dest), { recursive: true });
      fs.writeFileSync(dest, content, 'utf8');
      if (executable && process.platform !== 'win32') fs.chmodSync(dest, 0o755);
    }
  };
  const copyFileRaw = (src, dest, { executable = false, skipIfExists = false } = {}) => {
    if (!fs.existsSync(src)) return;
    if (skipIfExists && fs.existsSync(dest)) {
      actions.push({ op: 'keep-existing', target: dest });
      return;
    }
    actions.push({ op: 'copy', source: src, target: dest });
    if (!dryRun) {
      fs.mkdirSync(path.dirname(dest), { recursive: true });
      fs.copyFileSync(src, dest);
      if (executable && process.platform !== 'win32') fs.chmodSync(dest, 0o755);
    }
  };
  const copyAdapterTree = (srcDir, destDir, vars) => {
    for (const entry of fs.readdirSync(srcDir, { withFileTypes: true })) {
      const sPath = path.join(srcDir, entry.name);
      const dPath = path.join(destDir, entry.name);
      if (entry.isDirectory()) copyAdapterTree(sPath, dPath, vars);
      else if (/\.(json|md|mjs|js|html|css|toml)$/i.test(entry.name)) {
        writeText(dPath, renderTemplateText(fs.readFileSync(sPath, 'utf8'), vars), { executable: entry.name.endsWith('.mjs') });
      } else {
        copyFileRaw(sPath, dPath);
      }
    }
  };
  const mergeJsonMcp = (mcpFile, clientName, vars) => {
    let current = {};
    if (fs.existsSync(mcpFile)) {
      const rawText = fs.readFileSync(mcpFile, 'utf8').trim();
      if (rawText) {
        try {
          current = JSON.parse(rawText);
        } catch (err) {
          throw new Error(`现有配置文件 ${mcpFile} 不是标准 JSON，为防止覆盖您原有配置已中止写入（请先修正语法）：${err.message}`);
        }
      }
      if (!dryRun) {
        fs.copyFileSync(mcpFile, `${mcpFile}.bak`);
      }
    }
    const mcpServers = { ...(current.mcpServers || {}) };
    mcpServers['meow-pet'] = {
      command: 'node',
      args: [path.join(REPO_ROOT, 'cli', 'meow-mcp.mjs')],
      env: { MEOW_PET_CLIENT: clientName, MEOW_PET_PORT: '17920', MEOW_PET_HOME: vars.meowHome }
    };
    const nextText = JSON.stringify({ ...current, mcpServers }, null, 2) + '\n';
    actions.push({ op: 'write', target: mcpFile });
    if (!dryRun) {
      fs.mkdirSync(path.dirname(mcpFile), { recursive: true });
      const tmp = `${mcpFile}.tmp.${process.pid}`;
      fs.writeFileSync(tmp, nextText, 'utf8');
      fs.renameSync(tmp, mcpFile);
    }
  };
  return { actions, ensureDir, writeText, copyFileRaw, copyAdapterTree, mergeJsonMcp };
}

function setupCoreHome(rec, vars, opts) {
  const { meowHome } = vars;
  rec.ensureDir(path.join(meowHome, 'packs'));
  rec.ensureDir(path.join(meowHome, 'bin'));

  const daheiSrc = path.join(REPO_ROOT, 'assets', 'templates', 'dahei');
  const daheiDest = path.join(meowHome, 'templates', 'dahei');
  if (fs.existsSync(daheiSrc)) {
    for (const rel of ['pack.json', 'spritesheet.webp', path.join('thumbs', 'dahei.png')]) {
      rec.copyFileRaw(path.join(daheiSrc, rel), path.join(daheiDest, rel));
    }
  }

  const workshopSrc = path.join(REPO_ROOT, 'workshop');
  const workshopDest = path.join(meowHome, 'workshop');
  if (fs.existsSync(workshopSrc)) {
    for (const ent of fs.readdirSync(workshopSrc, { withFileTypes: true })) {
      if (ent.isFile()) rec.copyFileRaw(path.join(workshopSrc, ent.name), path.join(workshopDest, ent.name));
    }
  }

  for (const scriptName of ['photo-synthesizer.py', 'cartoon_pipeline.py']) {
    const src = path.join(REPO_ROOT, 'tools', scriptName);
    if (fs.existsSync(src)) {
      rec.copyFileRaw(src, path.join(meowHome, 'tools', scriptName), { executable: true });
    }
  }

  rec.writeText(
    path.join(meowHome, 'runtime.json'),
    JSON.stringify({ repoRoot: REPO_ROOT, updatedAt: new Date().toISOString() }, null, 2) + '\n'
  );

  const defaultSettings = {
    packId: 'dahei',
    variantId: 'dahei',
    petHidden: false,
    trayHidden: false,
    roam: 'free',
    temperament: 'daily',
    mainScale: 1.0,
    subagentScale: 0.75,
    safetyGateEnabled: true,
    interceptRiskyOnly: true,
    clientFilter: opts.resolvedClients.length === 1 ? opts.resolvedClients[0] : 'auto'
  };
  rec.writeText(path.join(meowHome, 'settings.json'), JSON.stringify(defaultSettings, null, 2) + '\n', { skipIfExists: true });

  const swiftPkg = path.join(REPO_ROOT, 'macos-native', 'Package.swift');
  const targetBin = path.join(meowHome, 'bin', 'meow-pet');
  if (process.platform === 'darwin' && !opts.skipBuild) {
    if (fs.existsSync(swiftPkg)) {
      rec.actions.push({ op: 'swift-build', target: targetBin });
      if (!opts.dryRun) {
        const res = spawnSync('swift', ['build', '-c', 'release'], { cwd: path.dirname(swiftPkg), stdio: 'inherit' });
        if (res.status !== 0) {
          throw new Error(`苹果原生引擎编译失败（退出码 ${res.status}），请检查 Xcode / Swift 工具链后重试`);
        }
        let copied = false;
        for (const cand of ['meow-pet', 'MeowPet']) {
          const built = path.join(REPO_ROOT, 'macos-native', '.build', 'release', cand);
          if (fs.existsSync(built)) { rec.copyFileRaw(built, targetBin, { executable: true }); copied = true; break; }
        }
        if (!copied) throw new Error('编译完成但未找到 meow-pet 可执行文件');
      }
    } else {
      rec.actions.push({ op: 'skip-native-build', reason: '未检测到 macos-native/Package.swift，自动使用 Node 跨平台服务兜底' });
    }
  }

  if (process.platform === 'darwin') {
    installMacAppBundle(rec, vars, opts);
  }
}

function installMacAppBundle(rec, vars, opts) {
  const legacyAppDir = path.join(vars.homeDir, 'Applications', '喵宠 MeowPet.app');
  const appDir = path.join(vars.homeDir, 'Applications', 'MeowPet.app');
  if (!opts.dryRun && fs.existsSync(legacyAppDir)) {
    fs.rmSync(legacyAppDir, { recursive: true, force: true });
  }
  const contentsDir = path.join(appDir, 'Contents');
  const macosDir = path.join(contentsDir, 'MacOS');
  const resDir = path.join(contentsDir, 'Resources');

  const plist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key><string>en</string>
  <key>CFBundleDisplayName</key><string>MeowPet</string>
  <key>CFBundleExecutable</key><string>MeowPet</string>
  <key>CFBundleIconFile</key><string>AppIcon</string>
  <key>CFBundleIdentifier</key><string>com.meowpet.desktop</string>
  <key>CFBundleInfoDictionaryVersion</key><string>6.0</string>
  <key>CFBundleName</key><string>MeowPet</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>1.0.0</string>
  <key>CFBundleVersion</key><string>1</string>
  <key>LSMinimumSystemVersion</key><string>13.0</string>
  <key>LSUIElement</key><true/>
  <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
`;

  const escSingle = (s) => s.replaceAll("'", "'\\''");
  const launcher = `#!/usr/bin/env bash
export PATH="/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:\${PATH}"
MEOW_HOME="\${MEOW_PET_HOME:-\$HOME/.meow-pet}"
BIN="\$MEOW_HOME/bin/meow-pet"
FALLBACK_BIN='${escSingle(path.join(REPO_ROOT, 'macos-native', '.build', 'release', 'meow-pet'))}'
if [ ! -x "\$BIN" ] && [ -x "\$FALLBACK_BIN" ]; then
  BIN="\$FALLBACK_BIN"
fi
if [ -x "\$BIN" ]; then
  exec "\$BIN" run
fi
osascript -e 'display alert "MeowPet 引擎未安装" message "请先重新运行安装脚本后再打开 MeowPet。"' >/dev/null 2>&1 || true
exit 1
`;

  rec.writeText(path.join(contentsDir, 'Info.plist'), plist);
  rec.writeText(path.join(macosDir, 'MeowPet'), launcher, { executable: true });

  const brandIcon = path.join(REPO_ROOT, 'assets', 'brand', 'app-icon.png');
  const fallbackLogo = path.join(REPO_ROOT, 'adapters', 'antigravity', 'assets', 'logo.png');
  const iconSrc = fs.existsSync(brandIcon) ? brandIcon : fallbackLogo;
  const icnsOut = path.join(resDir, 'AppIcon.icns');
  rec.actions.push({ op: 'build-mac-app-icon', target: icnsOut });
  if (!opts.dryRun && fs.existsSync(iconSrc)) {
    fs.mkdirSync(resDir, { recursive: true });
    const iconsetDir = fs.mkdtempSync(path.join(os.tmpdir(), 'meow-icon-')) + '.iconset';
    try {
      fs.mkdirSync(iconsetDir, { recursive: true });
      for (const [sz, name] of [
        [16, 'icon_16x16.png'], [32, 'icon_16x16@2x.png'],
        [32, 'icon_32x32.png'], [64, 'icon_32x32@2x.png'],
        [128, 'icon_128x128.png'], [256, 'icon_128x128@2x.png'],
        [256, 'icon_256x256.png'], [512, 'icon_256x256@2x.png'],
        [512, 'icon_512x512.png'], [1024, 'icon_512x512@2x.png']
      ]) {
        spawnSync('sips', ['-z', String(sz), String(sz), iconSrc, '--out', path.join(iconsetDir, name)], { stdio: 'ignore' });
      }
      spawnSync('iconutil', ['-c', 'icns', iconsetDir, '-o', icnsOut], { stdio: 'ignore' });
    } finally {
      fs.rmSync(iconsetDir, { recursive: true, force: true });
    }
    if (path.resolve(vars.homeDir) === path.resolve(os.homedir())) {
      const lsreg = '/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister';
      if (fs.existsSync(lsreg)) spawnSync(lsreg, ['-f', appDir], { stdio: 'ignore' });
    }
  }
}

function installClientAdapter(client, rec, vars) {
  const adapterDir = path.join(REPO_ROOT, 'adapters', client);
  if (client === 'standalone' || client === 'magpie') return;

  if (client === 'antigravity') {
    const dest = path.join(vars.homeDir, '.gemini', 'config', 'plugins', 'meow-pet');
    rec.copyAdapterTree(adapterDir, dest, vars);
    return;
  }

  if (client === 'codex') {
    const skillDest = path.join(vars.homeDir, '.codex', 'skills', 'meow-pet', 'SKILL.md');
    rec.writeText(skillDest, renderTemplateText(fs.readFileSync(path.join(adapterDir, 'SKILL.md'), 'utf8'), vars));
    const snippet = renderTemplateText(fs.readFileSync(path.join(adapterDir, 'mcp-snippet.toml'), 'utf8'), vars);
    const codexCfg = path.join(vars.homeDir, '.codex', 'config.toml');
    if (fs.existsSync(codexCfg)) {
      const existing = fs.readFileSync(codexCfg, 'utf8');
      if (!existing.includes('[mcp_servers.meow-pet]')) rec.writeText(codexCfg, `${existing.trimEnd()}\n\n${snippet.trim()}\n`);
      else rec.actions.push({ op: 'keep-existing', target: codexCfg });
    } else {
      rec.writeText(codexCfg, `${snippet.trim()}\n`);
    }
    return;
  }

  if (client === 'qoder' || client === 'workbuddy') {
    const dotDir = path.join(vars.homeDir, `.${client}`);
    rec.writeText(path.join(dotDir, 'skills', 'meow-pet', 'SKILL.md'), renderTemplateText(fs.readFileSync(path.join(adapterDir, 'SKILL.md'), 'utf8'), vars));
    rec.mergeJsonMcp(path.join(dotDir, 'mcp.json'), client, vars);
    return;
  }

  if (client === 'doubao') {
    const destDir = fs.existsSync(path.join(vars.homeDir, '.doubao'))
      ? path.join(vars.homeDir, '.doubao', 'skills', 'meow-pet')
      : path.join(vars.meowHome, 'clients', 'doubao');
    rec.copyAdapterTree(adapterDir, destDir, vars);
  }
}

function printHelp() {
  console.log([
    '喵宠 (MeowPet) 一键按需安装器',
    '用法: node cli/install.mjs [选项]',
    '  --client <name>   目标客户端: auto | magpie | antigravity | codex | qoder | workbuddy | doubao | standalone',
    '  --dry-run         仅预览将要写入的文件路径，不执行实际写盘或编译',
    '  --skip-build      跳过 macOS Swift 原生二进制编译',
    '  --home <dir>      指定目标用户主目录（用于隔离测试或自定义环境）'
  ].join('\n'));
}

function main() {
  const opts = parseArgs(process.argv.slice(2));
  if (opts.help) return printHelp();

  const meowHome = process.env.MEOW_PET_HOME && opts.home === os.homedir()
    ? path.resolve(process.env.MEOW_PET_HOME)
    : path.join(opts.home, '.meow-pet');
  const magpieDetected = detectMagpie(opts.home);
  const resolvedClients = opts.client === 'auto'
    ? detectInstalledClients(opts.home)
    : (opts.client === 'magpie'
      ? (fs.existsSync(path.join(opts.home, '.gemini')) ? ['antigravity'] : ['standalone'])
      : [opts.client]);
  opts.resolvedClients = resolvedClients;

  const vars = {
    homeDir: opts.home,
    meowHome,
    repoPosix: REPO_ROOT.split(path.sep).join('/'),
    meowHomePosix: meowHome.split(path.sep).join('/')
  };

  const rec = createActionRecorder(opts.dryRun);
  setupCoreHome(rec, vars, opts);
  for (const c of resolvedClients) installClientAdapter(c, rec, vars);

  const magpieMcpCommand = `/Applications/magpie.app/Contents/MacOS/magpie library mcp add meow-pet node "${path.join(REPO_ROOT, 'cli', 'meow-mcp.mjs')}" agents=agy,antigravity,codex env=MEOW_PET_PORT=17920 env=MEOW_PET_HOME="${meowHome}"`;
  const summary = {
    ok: true,
    dryRun: opts.dryRun,
    requestedClient: opts.client,
    magpieManaged: magpieDetected || opts.client === 'magpie',
    magpieHint: (magpieDetected || opts.client === 'magpie')
      ? `检测到 Magpie 统一管理，已跳过向 Codex/Qoder/WorkBuddy 分散写入；如需多端统一注册 MCP 可按需执行：${magpieMcpCommand}`
      : undefined,
    installedClients: resolvedClients,
    meowHome,
    builtInTemplate: 'dahei',
    privatePacksProtected: true,
    actionCount: rec.actions.length,
    actions: rec.actions
  };
  console.log(JSON.stringify(summary, null, 2));
}

try {
  main();
} catch (err) {
  console.error(`[喵宠安装器错误] ${err.message}`);
  process.exit(1);
}
