#!/usr/bin/env node
// 组装 Windows 免安装绿色发布目录（单文件 MeowPet.exe + UTF-8 BOM 中文说明 README-CN.txt，零 Python 依赖）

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
fs.mkdirSync(outDir, { recursive: true });
fs.copyFileSync(exePath, path.join(outDir, 'MeowPet.exe'));

const readme = [
  'MeowPet 2.0 桌面猫宠 (Windows 纯原生绿色单文件版)',
  '================================================',
  '',
  '【开箱即用 · 零安装】',
  '1. 解压后直接双击 MeowPet.exe 即可召唤桌面猫咪（无需安装 Python / Node.js，不弹黑框）。',
  '2. 如首次启动弹出 Windows Defender SmartScreen 蓝屏提示：',
  '   点击「更多信息」→「仍要运行」即可（开源免费项目未购买商业代码签名证书）。',
  '',
  '【日常陪伴与交互】',
  '- 摸头撸猫：鼠标轻抚猫咪会冒爱心并打招呼',
  '- 跳上窗口顶边：可自动跳上浏览器或文档窗口顶边趴着陪你（可在设置随时开关）',
  '- 拖拽跨屏：按住拖拽可拎起小猫跨多块显示器自由移动，松手带重力缓冲落地',
  '- 激光红点逗猫：右键猫咪或右下角托盘菜单点「逗猫：激光红点」',
  '- 变出自家小猫：打开「猫咪工坊」（http://127.0.0.1:17920/workshop），只需 1 张 AI 立绘粘贴即活，零抠图操作',
  '- 点击穿透锁定：按 Alt+Shift+W 一键切换',
  '',
  '【低配省电与隐私】',
  '- 默认开启 24 帧省电模式与静止停绘，4GB 老电脑流畅常驻。',
  '- 你的猫咪与设置全部保存在本机 %USERPROFILE%\\.meow-pet\\，纯本地运行，绝不上传云端。',
  ''
].join('\r\n');

// 写入带 UTF-8 BOM 的中文说明（ASCII 文件名确保任意解压工具零乱码）
fs.writeFileSync(path.join(outDir, 'README-CN.txt'), '\uFEFF' + readme, 'utf8');
console.log(`[stage-windows-package] 已生成绿色发布目录: ${outDir}`);
