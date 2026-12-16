#!/usr/bin/env node
// 为双端统一 Go 引擎 (desktop/) 准备嵌入式静态资产（内置大黑模板、2.0 极简工坊网页、抽象黑猫图标）与 Windows winres 资源配置

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const REPO_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const DESKTOP_DIR = path.join(REPO_ROOT, 'desktop');
const EMBED_DIR = path.join(DESKTOP_DIR, 'embedded');
const WINRES_DIR = path.join(DESKTOP_DIR, 'winres');

function cleanDirExceptGitkeep(dir) {
  fs.mkdirSync(dir, { recursive: true });
  for (const name of fs.readdirSync(dir)) {
    if (name === '.gitkeep') continue;
    fs.rmSync(path.join(dir, name), { recursive: true, force: true });
  }
}

function shouldExcludeEmbedEntry(name) {
  if (name === '.DS_Store' || name === 'test-workshop.mjs') return true;
  const lower = String(name || '').toLowerCase();
  return lower.includes('test') || lower.includes('.spec.') || lower.endsWith('.md');
}

function copyTree(src, dst) {
  fs.mkdirSync(dst, { recursive: true });
  for (const ent of fs.readdirSync(src, { withFileTypes: true })) {
    if (shouldExcludeEmbedEntry(ent.name)) continue;
    const s = path.join(src, ent.name);
    const d = path.join(dst, ent.name);
    if (ent.isDirectory()) {
      copyTree(s, d);
    } else if (ent.isFile()) {
      fs.copyFileSync(s, d);
    }
  }
}

function resolveWinresVersions(rawEnv) {
  const cleaned = String(rawEnv || '2.0.0').trim().replace(/^[vV]/, '').replace(/\+.*$/, '');
  const match = cleaned.match(/^(\d+)\.(\d+)\.(\d+)(?:-[0-9A-Za-z.-]+)?$/);
  if (!match) {
    return { displayVersion: '2.0.0', quadVersion: '2.0.0.0' };
  }
  return {
    displayVersion: cleaned,
    quadVersion: `${match[1]}.${match[2]}.${match[3]}.0`,
  };
}

function main() {
  cleanDirExceptGitkeep(EMBED_DIR);

  // 1. 仅复制公开模板大黑（绝不触碰任何本机私有猫包目录）
  copyTree(
    path.join(REPO_ROOT, 'assets', 'templates', 'dahei'),
    path.join(EMBED_DIR, 'templates', 'dahei')
  );

  // 2. 复制 2.0 极简工坊静态资源
  copyTree(
    path.join(REPO_ROOT, 'workshop'),
    path.join(EMBED_DIR, 'workshop')
  );

  // 3. 复制抽象黑猫品牌图标（供 macOS/Windows 托盘与应用图标共用）
  const iconSrc = path.join(REPO_ROOT, 'assets', 'brand', 'app-icon.png');
  if (!fs.existsSync(iconSrc)) {
    throw new Error(`缺少应用图标: ${iconSrc}`);
  }
  const brandDst = path.join(EMBED_DIR, 'brand');
  fs.mkdirSync(brandDst, { recursive: true });
  fs.copyFileSync(iconSrc, path.join(brandDst, 'app-icon.png'));

  // 4. 生成 go-winres 配置（嵌入多分辨率 PE 图标 + Per-Monitor DPI v2 清单 + 动态版本元数据）
  const { displayVersion, quadVersion } = resolveWinresVersions(process.env.MEOW_APP_VERSION);
  fs.rmSync(WINRES_DIR, { recursive: true, force: true });
  fs.mkdirSync(WINRES_DIR, { recursive: true });
  fs.copyFileSync(iconSrc, path.join(WINRES_DIR, 'app-icon-src.png'));

  const winresCfg = {
    RT_GROUP_ICON: {
      APP: {
        '0000': ['icon-256.png', 'icon-64.png', 'icon-48.png', 'icon-32.png', 'icon-16.png']
      }
    },
    RT_MANIFEST: {
      '#1': {
        '0409': {
          identity: {
            name: 'MeowPet',
            version: quadVersion
          },
          description: 'MeowPet Native Desktop Cat Companion',
          'minimum-os': 'win10',
          'execution-level': 'as invoker',
          'dpi-awareness': 'per monitor v2'
        }
      }
    },
    RT_VERSION: {
      '#1': {
        '0000': {
          fixed: {
            file_version: quadVersion,
            product_version: quadVersion
          },
          info: {
            '0409': {
              ProductName: 'MeowPet',
              FileDescription: 'MeowPet Native Desktop Cat Companion',
              FileVersion: displayVersion,
              ProductVersion: displayVersion,
              OriginalFilename: 'MeowPet.exe',
              LegalCopyright: 'MIT License'
            }
          }
        }
      }
    }
  };
  fs.writeFileSync(path.join(WINRES_DIR, 'winres.json'), JSON.stringify(winresCfg, null, 2) + '\n', 'utf8');

  console.log(`[prepare-desktop-embed] 已就绪：dahei 模板、2.0 工坊、抽象猫图标与 winres.json (v${displayVersion})`);
}

main();
