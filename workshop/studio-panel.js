// 制作工作台批次网格、单格精修与跨帧归一化无状态纯函数模块

import {
  BATCH_META, POSE_SLOTS, h, toDataUrl, extractPoseUrl,
  isSupportedImageFile, loadImage, readFileAsDataURL, detectAlphaBounds,
} from './prompt-kit.js';
import { detectWalkGaitCollapse } from './stage-probe.js';
import { syncBatchSidePhotoHintPanel } from './ref-photo-panel.js';
import { triggerStageBouncePanel } from './stage-panel.js';

const CORE_BATCHES = BATCH_META.filter((b) => b.isCore);
const EXT_BATCHES = BATCH_META.filter((b) => !b.isCore);
const resolveDom = (ctx) => ctx?.$ || ((id) => document.getElementById(id));
const makeEmptyCell = () => ({ rawDataUrl: '', dataUrl: '', img: null, bounds: null });

export const getCellSourceUrl = (cell) => cell?.rawDataUrl || cell?.dataUrl || '';
export const getBatchSlots = (bIdx) => POSE_SLOTS.filter((s) => s.batch === bIdx);
export const countBatchFilled = (state, bIdx) => getBatchSlots(bIdx).reduce((n, s) => n + (state.cells[s.index]?.img ? 1 : 0), 0);
export const countCoreFilled = (state) => POSE_SLOTS.reduce((n, s) => n + (s.isCore && state.cells[s.index]?.img ? 1 : 0), 0);
export const countExtFilled = (state) => POSE_SLOTS.reduce((n, s) => n + (!s.isCore && state.cells[s.index]?.img ? 1 : 0), 0);
export const countTotalFilled = (state) => state.cells.reduce((n, c) => n + (c.img ? 1 : 0), 0);
export const hasLockedCatRef = (state) => countCoreFilled(state) > 0 || countExtFilled(state) > 0;
export const computeFilledFramesSignature = (state) => POSE_SLOTS.map((s) => `${s.key}:${getCellSourceUrl(state.cells[s.index])}`).join('|');

export function updatePoseCellDomPanel(ctx, idx) {
  const $ = resolveDom(ctx);
  const { state } = ctx;
  const [box, cellEl] = [$(`pose-box-${idx}`), $(`pose-cell-${idx}`)];
  if (!box || !cellEl) return;
  const [cell, slot] = [state.cells[idx], POSE_SLOTS[idx]];
  cellEl.classList.toggle('is-selected', state.selectedCell === idx);
  cellEl.classList.toggle('is-in-batch', slot.batch === state.activeBatch);
  let [imgEl, emptyEl] = [box.querySelector('img'), box.querySelector('span')];
  if (cell?.dataUrl && cell?.img) {
    if (emptyEl) emptyEl.remove();
    if (!imgEl) { imgEl = h('img', { className: 'pose-thumb-img', alt: slot.full }); box.appendChild(imgEl); }
    if (imgEl.src !== cell.dataUrl) imgEl.src = cell.dataUrl;
  } else {
    if (imgEl) imgEl.remove();
    const label = slot.isCore ? String(idx + 1) : slot.corner;
    if (!emptyEl) box.appendChild(h('span', { className: 'pose-empty-idx' }, label));
    else emptyEl.textContent = label;
  }
}

export async function setCellDataUrlPanel(ctx, idx, rawUrl, { preserveRaw = false } = {}) {
  const { state } = ctx;
  const cell = state.cells[idx];
  if (!cell) return;
  const cleanUrl = toDataUrl(rawUrl);
  if (!cleanUrl) { Object.assign(cell, makeEmptyCell()); updatePoseCellDomPanel(ctx, idx); return; }
  try {
    const img = await loadImage(cleanUrl, true), bounds = detectAlphaBounds(img);
    if (bounds.empty) Object.assign(cell, makeEmptyCell());
    else Object.assign(cell, { rawDataUrl: preserveRaw ? (cell.rawDataUrl || cleanUrl) : cleanUrl, dataUrl: cleanUrl, img, bounds });
  } catch {
    Object.assign(cell, makeEmptyCell());
  }
  updatePoseCellDomPanel(ctx, idx);
}

function createPoseCellButton(ctx, slot) {
  const { showToast, unsupportedFileToast } = ctx;
  const cellEl = h('button', {
    type: 'button',
    id: `pose-cell-${slot.index}`,
    className: 'pose-cell',
    title: `${slot.full}（${BATCH_META[slot.batch]?.shortTitle || ''} · ${slot.corner}）`,
    onclick: () => selectPoseCellPanel(ctx, slot.index, true),
  },
    h('div', { className: 'pose-thumb-box', id: `pose-box-${slot.index}` }),
    h('span', { className: 'pose-cell-lbl' }, slot.short)
  );
  cellEl.ondragover = (e) => { e.preventDefault(); cellEl.classList.add('is-dragover'); };
  cellEl.ondragleave = () => cellEl.classList.remove('is-dragover');
  cellEl.ondrop = async (e) => {
    e.preventDefault(); cellEl.classList.remove('is-dragover');
    const allFiles = Array.from(e.dataTransfer?.files || []).filter(Boolean);
    const f = allFiles.find((x) => isSupportedImageFile(x));
    if (f) { selectPoseCellPanel(ctx, slot.index, false); await replaceSingleCellWithFilePanel(ctx, slot.index, f); }
    else if (allFiles.length > 0) showToast(unsupportedFileToast);
  };
  return cellEl;
}

export function buildCorePoseGridDomPanel(ctx) {
  const $ = resolveDom(ctx);
  const grid = $('pose-cells-grid');
  if (!grid) return;
  grid.innerHTML = '';
  for (const slot of POSE_SLOTS.filter((s) => s.isCore)) {
    grid.appendChild(createPoseCellButton(ctx, slot));
    updatePoseCellDomPanel(ctx, slot.index);
  }
}

export function buildExtPoseGridDomPanel(ctx) {
  const $ = resolveDom(ctx);
  const { state } = ctx;
  const grid = $('ext-pose-cells-grid');
  if (!grid) return;
  grid.innerHTML = '';
  for (const slot of getBatchSlots(state.activeExtBatch)) {
    grid.appendChild(createPoseCellButton(ctx, slot));
    updatePoseCellDomPanel(ctx, slot.index);
  }
}

export function syncRefinerToolButtonsPanel(ctx) {
  const $ = resolveDom(ctx);
  const { state } = ctx;
  if ($('btn-cell-clear')) $('btn-cell-clear').disabled = !state.cells[state.selectedCell]?.img;
  ctx.syncStageChrome?.();
}

export function selectPoseCellPanel(ctx, idx, syncMode = true) {
  const $ = resolveDom(ctx);
  const { state } = ctx;
  if (idx >= 0 && idx < POSE_SLOTS.length && !POSE_SLOTS[idx].isCore) {
    const slotBatch = POSE_SLOTS[idx].batch;
    if (state.activeExtBatch !== slotBatch) {
      state.activeExtBatch = slotBatch;
      buildExtPoseGridDomPanel(ctx);
      renderBatchTabsAndRelayPanel(ctx);
    }
  }
  state.selectedCell = idx;
  POSE_SLOTS.forEach((s) => $(`pose-cell-${s.index}`)?.classList.toggle('is-selected', s.index === idx));
  if (idx < 0 || idx >= POSE_SLOTS.length) {
    if ($('cell-refiner')) $('cell-refiner').hidden = true;
    ctx.syncStageChrome?.();
    return;
  }
  const slot = POSE_SLOTS[idx];
  if (syncMode) {
    state.previewMode = slot.mode;
    ctx.renderMotionPills?.();
  }
  if ($('cell-refiner')) $('cell-refiner').hidden = false;
  if ($('refiner-title')) $('refiner-title').textContent = `${slot.full}（${slot.corner}）`;
  if ($('refiner-status')) $('refiner-status').hidden = true;
  syncRefinerToolButtonsPanel(ctx);
}

export function setActiveBatchPanel(ctx, bIdx, { focusFirstCell = false } = {}) {
  const $ = resolveDom(ctx);
  const { state } = ctx;
  const clamped = Math.max(0, Math.min(BATCH_META.length - 1, Number(bIdx) || 0));
  state.activeBatch = clamped;
  state.singleCellPasteArmedUntil = 0;
  if (clamped >= 3 && state.activeExtBatch !== clamped) {
    state.activeExtBatch = clamped;
    buildExtPoseGridDomPanel(ctx);
  }
  if ($('batch-messy-card')) $('batch-messy-card').hidden = true;
  if ($('batch-status-msg')) $('batch-status-msg').hidden = true;
  if (focusFirstCell) {
    const firstSlot = getBatchSlots(clamped)[0];
    if (firstSlot) selectPoseCellPanel(ctx, firstSlot.index, true);
  }
  renderStudioStatePanel(ctx);
}

export function renderBatchTabsAndRelayPanel(ctx) {
  const $ = resolveDom(ctx);
  const { state, kbdPaste, syncAllPrompts } = ctx;
  const tabsWrap = $('batch-tabs');
  if (!tabsWrap) return;
  tabsWrap.innerHTML = '';
  for (const meta of CORE_BATCHES) {
    const total = getBatchSlots(meta.index).length;
    const filled = countBatchFilled(state, meta.index);
    const [done, active] = [filled === total, meta.index === state.activeBatch];
    tabsWrap.appendChild(h('button', {
      type: 'button',
      className: `batch-tab${active ? ' is-active' : ''}`,
      role: 'tab', 'aria-selected': String(active),
      onclick: () => setActiveBatchPanel(ctx, meta.index),
    },
      h('div', { className: 'batch-tab-top' },
        h('span', { className: 'batch-tab-num' }, meta.shortTitle),
        h('span', { className: `batch-tab-count${done ? ' is-done' : ''}` }, done && h('span', { className: 'batch-done-dot' }), `${filled}/${total}`)
      ),
      h('span', { className: 'batch-tab-sub' }, meta.subtitle)
    ));
  }

  const extWrap = $('ext-batch-pills'), rightPills = $('ext-right-pills');
  extWrap.innerHTML = ''; rightPills.innerHTML = '';
  for (const meta of EXT_BATCHES) {
    const total = getBatchSlots(meta.index).length;
    const filled = countBatchFilled(state, meta.index);
    const [done, activeLeft, activeRight] = [filled === total, meta.index === state.activeBatch, meta.index === state.activeExtBatch];
    extWrap.appendChild(h('button', {
      type: 'button',
      className: `ext-pill${activeLeft ? ' is-active' : ''}${filled > 0 ? ' has-frames' : ''}`,
      role: 'tab', 'aria-selected': String(activeLeft), title: `${meta.shortTitle}（${meta.subtitle}）`,
      onclick: () => setActiveBatchPanel(ctx, meta.index),
    },
      h('span', {}, meta.shortPill || meta.shortTitle),
      filled > 0 && h('span', { className: `ext-pill-meta${done ? ' is-done' : ''}` }, done ? h('span', { className: 'batch-done-dot' }) : `${filled}/${total}`)
    ));
    rightPills.appendChild(h('button', {
      type: 'button',
      className: `ext-mini-pill${activeRight ? ' is-active' : ''}${filled > 0 ? ' has-frames' : ''}`,
      role: 'tab', 'aria-selected': String(activeRight), title: `查看「${meta.shortTitle}」${total}格槽位`,
      onclick: () => { state.activeExtBatch = meta.index; buildExtPoseGridDomPanel(ctx); setActiveBatchPanel(ctx, meta.index); },
    },
      h('span', {}, meta.shortPill || meta.shortTitle),
      done && h('span', { className: 'batch-done-dot' })
    ));
  }
  if ($('ext-active-count')) {
    $('ext-active-count').textContent = `${countBatchFilled(state, state.activeExtBatch)}/${getBatchSlots(state.activeExtBatch).length}`;
  }

  const curMeta = BATCH_META[state.activeBatch];
  const batchLocked = hasLockedCatRef(state) && (state.activeBatch > 0 || Boolean(state.editingCat));
  syncBatchSidePhotoHintPanel(ctx);
  $('lbl-download-ref').textContent = batchLocked ? '下载锁定图' : '下载参考图';
  $('lbl-batch-drop-main').textContent = curMeta.keys.length >= 8
    ? `拖入或按 ${kbdPaste} 粘贴 16:9 八格图`
    : `拖入或按 ${kbdPaste} 粘贴四格图`;

  const tagsWrap = $('batch-pose-tags');
  tagsWrap.innerHTML = '';
  getBatchSlots(state.activeBatch).forEach((slot) => {
    const filled = Boolean(state.cells[slot.index]?.img);
    tagsWrap.appendChild(h('button', {
      type: 'button',
      className: `quad-tag${filled ? ' is-filled' : ''}`,
      title: `点击在右侧选中「${slot.full}」`,
      onclick: () => selectPoseCellPanel(ctx, slot.index, true),
    }, `${slot.corner} · `, h('strong', {}, slot.full)));
  });

  POSE_SLOTS.forEach((s) => $(`pose-cell-${s.index}`)?.classList.toggle('is-in-batch', s.batch === state.activeBatch));
  syncAllPrompts?.(false);
}

export function updateCommitBarAndStageHintPanel(ctx) {
  const $ = resolveDom(ctx);
  const { state } = ctx;
  const btn = $('btn-commit-main');
  if (!btn) return;
  if (state.createMode === 'single') {
    btn.disabled = !state.singleCat.img;
    btn.textContent = (state.editingCat && !state.editingCat.isTemplate) ? '保存修改' : '送上桌面';
    ctx.syncStageChrome?.();
    return;
  }
  const [coreN, coreTotal, extN, totalN] = [
    countCoreFilled(state), POSE_SLOTS.filter((s) => s.isCore).length, countExtFilled(state), countTotalFilled(state),
  ];
  const countText = extN > 0 ? `${coreN}/${coreTotal} · +${extN}` : `${coreN}/${coreTotal}`;
  if ($('poses-count-label')) $('poses-count-label').textContent = totalN > 0 ? `${countText} · 点单格可重画` : countText;
  btn.disabled = totalN < 1;
  btn.textContent = state.editingCat ? '保存修改' : '送上桌面';
  ctx.syncStageChrome?.();
}

export function renderStudioStatePanel(ctx) {
  renderBatchTabsAndRelayPanel(ctx);
  ctx.renderMotionPills?.();
  syncRefinerToolButtonsPanel(ctx);
  updateCommitBarAndStageHintPanel(ctx);
}

export async function autoNormalizeFilledPosesPanel(ctx) {
  const { state, postJson, extractKeyedPoseMap } = ctx;
  if (state.normalizingPromise) await state.normalizingPromise;
  const filledSlots = POSE_SLOTS.filter((s) => Boolean(getCellSourceUrl(state.cells[s.index])));
  if (filledSlots.length < 1) { state.lastNormalizedSig = ''; return false; }
  if (computeFilledFramesSignature(state) === state.lastNormalizedSig) return true;

  const runTask = (async () => {
    state.normalizingPoses = true;
    try {
      const curFilled = POSE_SLOTS.filter((s) => Boolean(getCellSourceUrl(state.cells[s.index])));
      if (curFilled.length < 1) { state.lastNormalizedSig = ''; return false; }
      const poseItems = curFilled.map((s) => ({ key: s.key, imageBase64: getCellSourceUrl(state.cells[s.index]) }));
      const framesMap = Object.fromEntries(poseItems.map((it) => [it.key, it.imageBase64]));
      const anchorKey = getCellSourceUrl(state.cells[0]) ? 'idle_open' : poseItems[0].key;
      const res = await postJson('/api/workshop/normalize-poses', { anchorKey, frames: framesMap, poses: poseItems });
      const keyMap = extractKeyedPoseMap(res);
      const updates = [];
      for (const s of curFilled) {
        if (keyMap[s.key] && getCellSourceUrl(state.cells[s.index])) {
          updates.push(setCellDataUrlPanel(ctx, s.index, keyMap[s.key], { preserveRaw: true }));
        }
      }
      if (updates.length === 0 && Array.isArray(res.poses) && res.poses.length === curFilled.length) {
        curFilled.forEach((s, i) => {
          const u = extractPoseUrl(res.poses[i]);
          if (u && getCellSourceUrl(state.cells[s.index])) updates.push(setCellDataUrlPanel(ctx, s.index, u, { preserveRaw: true }));
        });
      }
      await Promise.all(updates);
      state.lastNormalizedSig = computeFilledFramesSignature(state);
      return true;
    } catch { return false; }
    finally { state.normalizingPoses = false; state.normalizingPromise = null; }
  })();
  state.normalizingPromise = runTask;
  return runTask;
}

export async function sliceIncomingBatchDataUrlPanel(ctx, rawDataUrl, targetBatch = ctx.state.activeBatch) {
  const $ = resolveDom(ctx);
  const { state, postJson, setStatus, syncAllPrompts } = ctx;
  if (!rawDataUrl) return;
  const meta = BATCH_META[targetBatch] || BATCH_META[0], slots = getBatchSlots(targetBatch);
  $('batch-messy-card').hidden = true; $('batch-status-msg').hidden = true; $('batch-loading').hidden = false;
  try {
    const res = await postJson('/api/workshop/batch-slice', {
      imageBase64: rawDataUrl, batchIndex: targetBatch + 1, batchId: meta.id, keys: meta.keys,
    });
    const rawList = res.cells || res.poses || res.slices || res.images || (Array.isArray(res.frames) ? res.frames : []);
    const keyedFrames = (res.frames && typeof res.frames === 'object' && !Array.isArray(res.frames)) ? res.frames : {};
    const cellUrls = slots.map((slot, i) => {
      const matched = Array.isArray(rawList) ? rawList.find((it) => it && typeof it === 'object' && it.key === slot.key) : null;
      return extractPoseUrl(keyedFrames[slot.key] || matched || rawList[i]);
    });
    const autoColor = res.dominantColor || res.suggestedColor || '';
    if (!state.colorTouched && autoColor && /^#[0-9a-fA-F]{6}$/.test(autoColor)) $('inp-cat-color').value = autoColor;
    if (!meta.isCore && state.activeExtBatch !== targetBatch) { state.activeExtBatch = targetBatch; buildExtPoseGridDomPanel(ctx); }
    await Promise.all(slots.map((slot, k) => setCellDataUrlPanel(ctx, slot.index, cellUrls[k] || '')));
    await autoNormalizeFilledPosesPanel(ctx);
    selectPoseCellPanel(ctx, slots[0].index, true);
    syncAllPrompts?.(false); renderStudioStatePanel(ctx); triggerStageBouncePanel(state);
    if (targetBatch === 2 || targetBatch === 6) {
      const walkCheck = detectWalkGaitCollapse(slots.map((s) => state.cells[s.index]?.img));
      if (walkCheck.collapsed) {
        const msg = walkCheck.reason === 'no_swap'
          ? `检测到「${slots[0].short}」与「${slots[2].short}」未换脚，建议重试或点右侧「${slots[2].short}」单格替换`
          : '检测到 4 格腿部几乎相同，建议重试或点右侧单格替换';
        setStatus('batch-status-msg', msg, 'err');
        return;
      }
    }
    setStatus('batch-status-msg', `${meta.shortTitle} 已切分就位`, 'ok');
  } catch (err) {
    if (err.code === 'messy_photo' || err.status === 422) $('batch-messy-card').hidden = false;
    else setStatus('batch-status-msg', err.message, 'err');
  } finally { $('batch-loading').hidden = true; }
}

export async function handleBatchFilePanel(ctx, file) {
  const { state, showToast, setStatus, unsupportedFileToast } = ctx;
  if (!file) return;
  if (!isSupportedImageFile(file)) { showToast(unsupportedFileToast); return; }
  try { await sliceIncomingBatchDataUrlPanel(ctx, await readFileAsDataURL(file, 2400), state.activeBatch); }
  catch (err) { const msg = err?.message || '读取图片失败，请换一张 JPG 或 PNG 图片再试'; setStatus('batch-status-msg', msg, 'err'); showToast(msg); }
}

async function normalizeSingleCellDataUrl(srcUrl) {
  const clean = toDataUrl(srcUrl);
  if (!clean) return '';
  const img = await loadImage(clean, true);
  const [nw, nh] = [img.naturalWidth || img.width || 1, img.naturalHeight || img.height || 1];
  const bounds = detectAlphaBounds(img);
  if (bounds.empty) return '';
  if (nw === 192 && nh === 208 && bounds.sw <= 184 && bounds.sh <= 200) return clean;
  const cv = document.createElement('canvas');
  cv.width = 192; cv.height = 208;
  const c2d = cv.getContext('2d');
  if (!c2d) return clean;
  c2d.imageSmoothingEnabled = true; c2d.imageSmoothingQuality = 'high';
  const fit = Math.min(172 / Math.max(1, bounds.sw), 188 / Math.max(1, bounds.sh));
  const [dw, dh] = [Math.max(1, Math.round(bounds.sw * fit)), Math.max(1, Math.round(bounds.sh * fit))];
  c2d.drawImage(img, bounds.sx, bounds.sy, bounds.sw, bounds.sh, Math.round((192 - dw) / 2), 200 - dh, dw, dh);
  return cv.toDataURL('image/png') || clean;
}

export async function replaceSingleCellWithFilePanel(ctx, idx, file) {
  const { state, postJson, setStatus, showToast, unsupportedFileToast } = ctx;
  if (!file) return;
  if (!isSupportedImageFile(file)) { showToast(unsupportedFileToast); return; }
  let rawDataUrl;
  try { rawDataUrl = await readFileAsDataURL(file, 1400); }
  catch (err) { const msg = err?.message || '读取图片失败，请换一张 JPG 或 PNG 图片再试'; setStatus('refiner-status', msg, 'err'); showToast(msg); return; }
  if (idx < 0 || idx >= POSE_SLOTS.length || !rawDataUrl) return;
  setStatus('refiner-status', '正在自动去底…');
  try {
    const res = await postJson('/api/workshop/cutout', { imageBase64: rawDataUrl, normalizeCell: true });
    const cutUrl = res.fallbackClientCanvas
      ? toDataUrl(rawDataUrl)
      : toDataUrl(res.dataUrl || res.pngBase64 || res.imageBase64 || res.previewUrl || res.previewBase64 || rawDataUrl);
    const alignedUrl = await normalizeSingleCellDataUrl(cutUrl);
    if (!alignedUrl) throw new Error('未能识别到清晰猫咪轮廓，请换一张纯色底全身图再试');
    await setCellDataUrlPanel(ctx, idx, alignedUrl);
    await autoNormalizeFilledPosesPanel(ctx);
    renderStudioStatePanel(ctx); triggerStageBouncePanel(state);
    setStatus('refiner-status', `已更新「${POSE_SLOTS[idx].full}」`, 'ok');
  } catch (err) {
    setStatus('refiner-status', (err.code === 'messy_photo' || err.status === 422)
      ? '这张像是实拍生活照，请先复制「本格单画指令」生成纯色底全身图再贴入'
      : err.message, 'err');
  }
}
