#!/usr/bin/env node
// 组装 Windows 免安装绿色发布目录（单文件 MeowPet.exe + 基于单一模板渲染的 UTF-8 BOM 中文说明 README-CN.txt）

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const SCRIPT_PATH = fileURLToPath(import.meta.url);
const REPO_ROOT = path.resolve(path.dirname(SCRIPT_PATH), '..');
const DIST_ROOT = path.join(REPO_ROOT, 'dist');
const README_TEMPLATE_PATH = path.join(REPO_ROOT, 'scripts', 'README-CN.txt.tmpl');

export function normalizeAppVersion(rawEnv) {
  const cleaned = String(rawEnv || '2.1.0').trim().replace(/^[vV]/, '');
  if (!/^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?$/.test(cleaned)) {
    return '2.1.0';
  }
  return cleaned;
}

export function renderPackageReadme({
  templatePath = README_TEMPLATE_PATH,
  appVersion = '2.1.0',
  platformHeader,
  installSteps,
  unlockHotkey,
  dataDir,
  eol = '\n',
} = {}) {
  const rawTmpl = fs.readFileSync(templatePath, 'utf8').replace(/\r\n/g, '\n');
  const vars = {
    APP_VERSION: normalizeAppVersion(appVersion),
    PLATFORM_HEADER: String(platformHeader || '').trim(),
    INSTALL_STEPS: String(installSteps || '').replace(/\r\n/g, '\n').trim(),
    UNLOCK_HOTKEY: String(unlockHotkey || '').trim(),
    DATA_DIR: String(dataDir || '').trim(),
  };
  for (const [key, val] of Object.entries(vars)) {
    if (!val) {
      throw new Error(`README-CN.txt.tmpl 渲染缺少必填变量: ${key}`);
    }
  }

  let rendered = rawTmpl;
  for (const [key, val] of Object.entries(vars)) {
    const token = `{{${key}}}`;
    if (!rendered.includes(token)) {
      throw new Error(`README-CN.txt.tmpl 缺少预期占位符: ${token}`);
    }
    rendered = rendered.split(token).join(val);
  }

  const leftover = rendered.match(/\{\{[A-Z0-9_]+\}\}/g);
  if (leftover) {
    throw new Error(`README-CN.txt.tmpl 存在未替换占位符: ${leftover.join(', ')}`);
  }

  const normalized = rendered.trimEnd() + '\n';
  return eol === '\r\n' ? normalized.replace(/\n/g, '\r\n') : normalized;
}

export function buildWindowsPackageReadme(appVersion = process.env.MEOW_APP_VERSION) {
  const installSteps = [
    '1. 解压后直接双击 MeowPet.exe 即可运行（无需安装 Python 或 Node.js，后台纯原生驻留不弹黑框）。',
    '2. 首次启动如弹出 Windows SmartScreen 蓝色安全提示弹窗：',
    '   点击「更多信息」→「仍要运行」即可（免费开源项目未购买商业代码签名证书）。',
  ].join('\n');

  return renderPackageReadme({
    appVersion,
    platformHeader: 'Windows 免安装单文件版 · 64 位原生引擎',
    installSteps,
    unlockHotkey: 'Alt+Shift+W',
    dataDir: '%USERPROFILE%\\.meow-pet\\',
    eol: '\r\n',
  });
}

export function stageWindowsPackage(
  rawExePath = process.argv[2],
  rawOutDir = process.argv[3],
  appVersion = process.env.MEOW_APP_VERSION
) {
  const exePath = rawExePath ? path.resolve(rawExePath) : path.join(DIST_ROOT, 'windows', 'MeowPet.exe');
  const outDir = rawOutDir ? path.resolve(rawOutDir) : path.join(DIST_ROOT, 'windows-pkg', 'MeowPet');

  const relOut = path.relative(DIST_ROOT, outDir);
  if (!relOut || relOut.startsWith('..') || path.isAbsolute(relOut) || outDir === REPO_ROOT || outDir === DIST_ROOT) {
    throw new Error(`安全拦截：输出目录必须位于 dist/ 子目录下，拒绝清空 ${outDir}`);
  }

  if (!fs.existsSync(exePath)) {
    throw new Error(`找不到已编译的 MeowPet.exe: ${exePath}`);
  }
  const relExeInOut = path.relative(outDir, exePath);
  if (relExeInOut === '' || (!relExeInOut.startsWith('..') && !path.isAbsolute(relExeInOut))) {
    throw new Error(`安全拦截：输出目录 ${outDir} 不得包含源可执行文件 ${exePath}`);
  }

  fs.rmSync(outDir, { recursive: true, force: true });
  fs.mkdirSync(outDir, { recursive: true });
  fs.copyFileSync(exePath, path.join(outDir, 'MeowPet.exe'));

  const readme = buildWindowsPackageReadme(appVersion);
  // 写入带 UTF-8 BOM 的中文说明（ASCII 文件名确保任意解压工具零乱码）
  fs.writeFileSync(path.join(outDir, 'README-CN.txt'), '\uFEFF' + readme, 'utf8');
  console.log(`[stage-windows-package] 已生成绿色发布目录: ${outDir}`);
  return outDir;
}

if (process.argv[1] && path.resolve(process.argv[1]) === SCRIPT_PATH) {
  try {
    stageWindowsPackage();
  } catch (err) {
    console.error(err?.message || err);
    process.exit(1);
  }
}
