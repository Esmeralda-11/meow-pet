#!/usr/bin/env node
// 组装 Windows 免安装绿色发布目录（MeowPet.exe + 可选 tools + UTF-8 BOM 中文使用说明.txt）

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const REPO_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const exePath = process.argv[2] ? path.resolve(process.argv[2]) : path.join(REPO_ROOT, 'dist', 'windows', 'MeowPet.exe');
const outDir = process.argv[3] ? path.resolve(process.argv[3]) : path.join(REPO_ROOT, 'dist', 'windows-pkg', 'MeowPet');

if (!fs.existsSync(exePath)) {
  console.error(`找不到已编译的 MeowPet.exe: ${exePath}`);
  process.exit(1);
}

fs.rmSync(outDir, { recursive: true, force: true });
fs.mkdirSync(path.join(outDir, 'tools'), { recursive: true });
fs.copyFileSync(exePath, path.join(outDir, 'MeowPet.exe'));

for (const name of ['cartoon_pipeline.py', 'photo-synthesizer.py', 'pack-tool.mjs', 'migrate-local-packs.mjs']) {
  const src = path.join(REPO_ROOT, 'tools', name);
  if (fs.existsSync(src)) {
    fs.copyFileSync(src, path.join(outDir, 'tools', name));
  }
}

const readme = [
  'MeowPet 桌面猫宠 (Windows 纯原生绿色版)',
  '======================================',
  '',
  '【开箱即用 · 零安装】',
  '1. 将整个 MeowPet 文件夹解压到任意目录，直接双击 MeowPet.exe 即可召唤桌面猫咪（无需安装 Node.js、无需命令行）。',
  '2. 如首次启动弹出 Windows Defender SmartScreen 蓝屏提示：',
  '   点击「更多信息」→「仍要运行」即可（开源免费项目未购买商业代码签名证书）。',
  '',
  '【日常交互】',
  '- 摸头撸猫：鼠标轻抚猫咪会冒爱心并打招呼',
  '- 单击 / 双击：招手打招呼 / 蹦跳卖萌',
  '- 拖拽抛起：按住拖拽可拎起小猫，松手带重力落地',
  '- 右键猫咪或右下角托盘图标：切换猫咪、自由走动、调整头顶信息、打开猫咪工坊',
  '- 点击穿透锁定：按 Alt+Shift+W 一键切换（防止遮挡窗口点击）',
  '- 制作专属猫咪：右键「设置与猫咪工坊…」或浏览器打开 http://127.0.0.1:17920/workshop',
  '',
  '【数据与隐私】',
  '- 你添加的猫咪与设置全部保存在本机 %USERPROFILE%\\.meow-pet\\ 目录，纯本地运行，绝不上传云端。',
  ''
].join('\r\n');

// 写入带 UTF-8 BOM 的中文说明（ASCII 文件名确保任意解压工具零乱码）
fs.writeFileSync(path.join(outDir, 'README-CN.txt'), '\uFEFF' + readme, 'utf8');
console.log(`[stage-windows-package] 已生成绿色发布目录: ${outDir}`);
