#!/usr/bin/env node
// 组装 Windows 免安装绿色发布目录（单文件 MeowPet.exe + UTF-8 BOM 中文说明 README-CN.txt）

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const REPO_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const DIST_ROOT = path.join(REPO_ROOT, 'dist');
const exePath = process.argv[2] ? path.resolve(process.argv[2]) : path.join(DIST_ROOT, 'windows', 'MeowPet.exe');
const outDir = process.argv[3] ? path.resolve(process.argv[3]) : path.join(DIST_ROOT, 'windows-pkg', 'MeowPet');

const relOut = path.relative(DIST_ROOT, outDir);
if (!relOut || relOut.startsWith('..') || path.isAbsolute(relOut) || outDir === REPO_ROOT || outDir === DIST_ROOT) {
  console.error(`安全拦截：输出目录必须位于 dist/ 子目录下，拒绝清空 ${outDir}`);
  process.exit(1);
}

if (!fs.existsSync(exePath)) {
  console.error(`找不到已编译的 MeowPet.exe: ${exePath}`);
  process.exit(1);
}
const relExeInOut = path.relative(outDir, exePath);
if (relExeInOut === '' || (!relExeInOut.startsWith('..') && !path.isAbsolute(relExeInOut))) {
  console.error(`安全拦截：输出目录 ${outDir} 不得包含源可执行文件 ${exePath}`);
  process.exit(1);
}

fs.rmSync(outDir, { recursive: true, force: true });
fs.mkdirSync(outDir, { recursive: true });
fs.copyFileSync(exePath, path.join(outDir, 'MeowPet.exe'));

const readme = [
  'MeowPet 桌面猫宠（Windows 免安装单文件版）',
  '================================================',
  '',
  '【直接双击就能用】',
  '1. 解压后双击 MeowPet.exe 即可运行（无需安装 Python 或 Node.js，不弹黑框）。',
  '2. 首次启动如弹出 Windows SmartScreen 蓝色安全提示弹窗：',
  '   点击「更多信息」→「仍要运行」即可（免费开源项目未购买商业签名证书）。',
  '',
  '【日常陪伴与交互】',
  '- 摸头撸猫：鼠标轻抚猫咪会眯眼冒爱心',
  '- 窗口顶边陪伴：可在设置里开启「跳上窗口顶边」，让它趴在浏览器或文档窗口顶边陪你',
  '- 拖拽跨屏：按住后颈拖拽可拎去任意位置或另一块屏幕，松手稳稳落地',
  '- 制作自家小猫：打开「猫咪工坊」（http://127.0.0.1:17920/workshop），支持 30 秒单图速成，也支持用豆包 / 即梦 / Gemini 分批画 16 动作精绘（满配 40 格），贴回后自动去底并统一大小；未上传的动作不会触发，绝不隐身',
  '- 鼠标穿透锁定：按 Alt+Shift+W 一键开启或解除',
  '',
  '【流畅度、省电与本地隐私】',
  '- 默认 60 帧流畅显示，可在工坊设置里一键切换 24 帧省电模式；猫咪静止或睡着时自动停绘，日常几乎不占资源。',
  '- 你的猫咪与设置全部保存在本机 %USERPROFILE%\\.meow-pet\\，纯本地运行，不会上传云端。',
  ''
].join('\r\n');

// 写入带 UTF-8 BOM 的中文说明（ASCII 文件名确保任意解压工具零乱码）
fs.writeFileSync(path.join(outDir, 'README-CN.txt'), '\uFEFF' + readme, 'utf8');
console.log(`[stage-windows-package] 已生成绿色发布目录: ${outDir}`);
