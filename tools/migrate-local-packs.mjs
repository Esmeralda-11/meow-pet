#!/usr/bin/env node
// MeowPet 本地私有猫包只读无损迁移工具（严禁删除或修改源目录任何文件）

import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const getDefaultDestDir = () => path.join(process.env.MEOW_PET_HOME || path.join(os.homedir(), '.meow-pet'), 'packs', 'my-cats');
const isSafeRel = (rel) => typeof rel === 'string' && Boolean(rel.trim()) && !path.isAbsolute(rel) && !rel.includes('\\') && !path.posix.normalize(rel).startsWith('../') && path.posix.normalize(rel) !== '..';
const fmtMb = (b) => `${(b / 1048576).toFixed(2)} MB`;

function measureAndSnapshot(rootDir) {
  const stats = { totalBytes: 0, toolsBytes: 0, backupBytes: 0, rootQaBytes: 0, templateDupBytes: 0 };
  const sig = [];
  const walk = (dir, relPrefix = '') => {
    for (const ent of fs.readdirSync(dir, { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
      const abs = path.join(dir, ent.name), rel = relPrefix ? `${relPrefix}/${ent.name}` : ent.name, top = rel.split('/')[0];
      if (ent.isDirectory()) walk(abs, rel);
      else if (ent.isFile()) {
        const sz = fs.statSync(abs).size;
        sig.push(`${rel}:${sz}`);
        stats.totalBytes += sz;
        if (top === '_tools') stats.toolsBytes += sz;
        else if (top.startsWith('_backup_')) stats.backupBytes += sz;
        else if (top === 'pet-10' || rel === 'thumbs/pet-10.png' || rel === 'thumbs/pet-10.webp') stats.templateDupBytes += sz;
        else if (!relPrefix && ent.name !== 'pack.json' && /\.(png|webp|jpg|jpeg|html)$/i.test(ent.name)) stats.rootQaBytes += sz;
      }
    }
  };
  walk(rootDir);
  return { stats, snapshot: sig.join('|') };
}

export function migrateLocalPacks(options = {}) {
  if (!options.from || !String(options.from).trim()) {
    throw new Error('请通过 --from <源猫包目录> 指定待迁入的本地猫包路径');
  }
  const fromDir = path.resolve(options.from);
  const toDir = path.resolve(options.to || getDefaultDestDir());
  const dryRun = Boolean(options.dryRun), includeDahei = Boolean(options.includeDahei);

  if (!fs.existsSync(fromDir)) throw new Error(`源目录不存在: ${fromDir}`);
  if (fromDir === toDir || toDir.startsWith(fromDir + path.sep) || fromDir.startsWith(toDir + path.sep)) {
    throw new Error(`源目录与目标目录不可重叠: ${fromDir} <-> ${toDir}`);
  }
  const srcPackPath = path.join(fromDir, 'pack.json');
  if (!fs.existsSync(srcPackPath)) throw new Error(`源目录缺少 pack.json: ${srcPackPath}`);

  const { stats: treeStats, snapshot: beforeSnap } = measureAndSnapshot(fromDir);
  const srcPack = JSON.parse(fs.readFileSync(srcPackPath, 'utf8'));
  if (!Array.isArray(srcPack?.variants)) throw new Error('源 pack.json 缺少 variants 数组');

  const migratedVariants = [], skippedVariants = [], copyPlan = [];
  for (const raw of srcPack.variants) {
    if (!raw?.id) continue;
    const varId = String(raw.id).trim();
    if (!/^[a-zA-Z0-9_-]{1,64}$/.test(varId)) {
      skippedVariants.push({ id: varId, reason: 'invalid-variant-id' });
      continue;
    }
    const assetRel = String(raw.asset || `${varId}/spritesheet.webp`).trim();
    const thumbRel = String(raw.thumb || `thumbs/${varId}.png`).trim();

    if ((varId === 'pet-10' || varId === 'dahei' || assetRel.startsWith('pet-10/')) && !includeDahei) {
      skippedVariants.push({ id: varId, reason: 'builtin-template-duplicate' });
      continue;
    }
    if (!isSafeRel(assetRel) || !isSafeRel(thumbRel) || assetRel.startsWith('_tools/') || assetRel.startsWith('_backup_') || thumbRel.startsWith('_tools/') || thumbRel.startsWith('_backup_')) {
      skippedVariants.push({ id: varId, reason: 'skipped-internal-or-unsafe' });
      continue;
    }

    const srcAsset = path.join(fromDir, assetRel), srcThumb = path.join(fromDir, thumbRel);
    if (!fs.existsSync(srcAsset) || !fs.existsSync(srcThumb)) throw new Error(`源角色 [${varId}] 缺少精灵图或缩略图`);
    const assetBytes = fs.statSync(srcAsset).size, thumbBytes = fs.statSync(srcThumb).size;
    if (assetBytes <= 0 || thumbBytes <= 0) throw new Error(`源角色 [${varId}] 资产文件大小为 0`);

    const cleanAsset = `${varId}/${path.posix.basename(assetRel)}`;
    const cleanThumb = `thumbs/${path.posix.basename(thumbRel)}`;
    copyPlan.push(
      { src: srcAsset, dst: path.join(toDir, cleanAsset), bytes: assetBytes },
      { src: srcThumb, dst: path.join(toDir, cleanThumb), bytes: thumbBytes }
    );
    migratedVariants.push({
      id: varId, name: String(raw.name || varId), color: String(raw.color || '#F59E0B'),
      thumb: cleanThumb, asset: cleanAsset, layout: String(raw.layout || 'codex-v2-8x11'),
      frameWidth: Number(raw.frameWidth || 192), frameHeight: Number(raw.frameHeight || 208),
      cols: Number(raw.cols || 8), rows: Number(raw.rows || 11), asymmetric: Boolean(raw.asymmetric)
    });
  }

  if (!migratedVariants.length) throw new Error('过滤后无可迁移的私有猫角色');
  const packId = String(options.packId || path.basename(toDir) || 'my-cats');
  const packName = String(options.packName || '我的猫');
  const cleanPack = {
    id: packId, name: packName, slotLabel: packName, type: 'sprite',
    defaultVariant: migratedVariants.some((v) => v.id === srcPack.defaultVariant) ? srcPack.defaultVariant : migratedVariants[0].id,
    variants: migratedVariants
  };
  const packJsonText = `${JSON.stringify(cleanPack, null, 2)}\n`;

  let copiedBytes = 0, verifiedFiles = 0;
  if (!dryRun) {
    fs.mkdirSync(toDir, { recursive: true });
    for (const item of copyPlan) {
      fs.mkdirSync(path.dirname(item.dst), { recursive: true });
      fs.copyFileSync(item.src, item.dst);
      const actual = fs.statSync(item.dst).size;
      if (actual !== item.bytes) throw new Error(`无损字节校验不一致 (${item.dst}): ${actual} !== ${item.bytes}`);
      copiedBytes += actual;
      verifiedFiles++;
    }
    const dstPackPath = path.join(toDir, 'pack.json'), tmp = `${dstPackPath}.${process.pid}.tmp`;
    fs.writeFileSync(tmp, packJsonText, 'utf8');
    fs.renameSync(tmp, dstPackPath);
  } else {
    for (const item of copyPlan) { copiedBytes += item.bytes; verifiedFiles++; }
  }

  if (measureAndSnapshot(fromDir).snapshot !== beforeSnap) throw new Error('严重异常：源目录快照发生变化');
  const destTotalBytes = copiedBytes + Buffer.byteLength(packJsonText, 'utf8');
  const savedBytes = Math.max(0, treeStats.totalBytes - destTotalBytes);
  const savedPct = treeStats.totalBytes > 0 ? Number(((savedBytes / treeStats.totalBytes) * 100).toFixed(1)) : 0;

  return {
    ok: true, dryRun, fromDir, toDir, migratedCount: migratedVariants.length, skippedVariants, verifiedFiles,
    sourceTotalBytes: treeStats.totalBytes, destTotalBytes, savedBytes, savedPct,
    skippedBreakdownBytes: {
      tools: treeStats.toolsBytes, backups: treeStats.backupBytes,
      rootQaImages: treeStats.rootQaBytes, templateDuplicate: includeDahei ? 0 : treeStats.templateDupBytes
    }
  };
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const argv = process.argv.slice(2), opts = {};
  for (let i = 0; i < argv.length; i++) {
    if (argv[i] === '--dry-run') opts.dryRun = true;
    else if (argv[i] === '--include-dahei') opts.includeDahei = true;
    else if (argv[i] === '--json') opts.json = true;
    else if (argv[i] === '--from' && argv[i + 1]) opts.from = argv[++i];
    else if (argv[i] === '--to' && argv[i + 1]) opts.to = argv[++i];
    else if (argv[i] === '--help' || argv[i] === '-h') { console.log('用法: migrate-local-packs.mjs --from <dir> [--to <dir>] [--dry-run] [--include-dahei] [--json]'); process.exit(0); }
  }
  try {
    const r = migrateLocalPacks(opts);
    if (opts.json) console.log(JSON.stringify(r, null, 2));
    else {
      console.log(`[${r.dryRun ? 'DRY-RUN' : 'OK'}] 只读无损迁移完成: ${r.migratedCount} 只猫咪 (${r.verifiedFiles}/${r.verifiedFiles} 文件字节一致)`);
      console.log(`  源目录 (只读零改动): ${r.fromDir} (${fmtMb(r.sourceTotalBytes)})`);
      console.log(`  目标目录:           ${r.toDir} (${fmtMb(r.destTotalBytes)})`);
      console.log(`  跳过冗余:           _tools=${fmtMb(r.skippedBreakdownBytes.tools)}, _backup_*=${fmtMb(r.skippedBreakdownBytes.backups)}, QA图=${fmtMb(r.skippedBreakdownBytes.rootQaImages)}, 模板防重=${fmtMb(r.skippedBreakdownBytes.templateDuplicate)}`);
      console.log(`  节省空间:           ${fmtMb(r.savedBytes)} (${r.savedPct}%)`);
    }
  } catch (err) { console.error(`[ERROR] ${err.message}`); process.exit(1); }
}
