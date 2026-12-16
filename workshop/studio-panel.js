// 制作工作台批次网格、单格精修微工具（翻转/补去残底/撤销）与后端锚点归一化模块

import {
  BATCH_META, POSE_SLOTS, h, toDataUrl, extractPoseUrl,
  isSupportedImageFile, loadImage, readFileAsDataURL, detectAlphaBounds,
} from './prompt-kit.js';
import { extractRawAnchor, flipFootAnchor } from './stage-probe.js';
import { makeEmptyCell } from './studio-store.js';
import { syncBatchSidePhotoHintPanel } from './ref-photo-panel.js';
import {
  syncStageChromePanel, renderMotionPillsPanel, redrawStageImmediatePanel, triggerStageBouncePanel,
} from './stage-panel.js';

const CORE_BATCHES = BATCH_META.filter((b) => b.isCore);
const EXT_BATCHES = BATCH_META.filter((b) => !b.isCore);
const resolveDom = (deps) => deps?.ui?.$ || ((id) => document.getElementById(id));

export const getCellSourceUrl = (cell) => cell?.rawDataUrl || cell?.dataUrl || '';
export const getBatchSlots = (bIdx) => POSE_SLOTS.filter((s) => s.batch === bIdx);
export const countBatchFilled = (studio, bIdx) => getBatchSlots(bIdx).reduce((n, s) => n + (studio.cells[s.index]?.img ? 1 : 0), 0);
export const countCoreFilled = (studio) => POSE_SLOTS.reduce((n, s) => n + (s.isCore && studio.cells[s.index]?.img ? 1 : 0), 0);
export const countExtFilled = (studio) => POSE_SLOTS.reduce((n, s) => n + (!s.isCore && studio.cells[s.index]?.img ? 1 : 0), 0);
export const countTotalFilled = (studio) => studio.cells.reduce((n, c) => n + (c.img ? 1 : 0), 0);
export const hasLockedCatRef = (studio) => countCoreFilled(studio) > 0 || countExtFilled(studio) > 0;
export const computeFilledFramesSignature = (studio) => POSE_SLOTS.map((s) => `${s.key}:${getCellSourceUrl(studio.cells[s.index])}`).join('|');

function makeOffscreenCanvas(img, willReadFrequently = false) {
  const [w, h] = [img?.naturalWidth || img?.width || 0, img?.naturalHeight || img?.height || 0];
  if (w < 1 || h < 1 || typeof document === 'undefined') return null;
  const cv = document.createElement('canvas');
  [cv.width, cv.height] = [w, h];
  const c2d = cv.getContext('2d', willReadFrequently ? { willReadFrequently: true } : undefined);
  return c2d ? { cv, c2d, w, h } : null;
}

export function flipImageCanvasDataUrl(img) {
  const box = makeOffscreenCanvas(img);
  if (!box) return '';
  box.c2d.translate(box.w, 0);
  box.c2d.scale(-1, 1);
  box.c2d.drawImage(img, 0, 0, box.w, box.h);
  return box.cv.toDataURL('image/png');
}

export function eraseConnectedBgAtPoint(img, nx, ny, tolerance = 46) {
  const box = makeOffscreenCanvas(img, true);
  if (!box) return '';
  const { cv, c2d, w, h } = box;
  const px = Math.max(0, Math.min(w - 1, !Number.isInteger(nx) && nx >= 0 && nx <= 1 ? Math.floor(nx * w) : Math.round(nx)));
  const py = Math.max(0, Math.min(h - 1, !Number.isInteger(ny) && ny >= 0 && ny <= 1 ? Math.floor(ny * h) : Math.round(ny)));
  c2d.drawImage(img, 0, 0, w, h);
  const imgData = c2d.getImageData(0, 0, w, h);
  const [d, s0] = [imgData.data, (py * w + px) * 4];
  if (!d || d[s0 + 3] === 0) return '';
  const [r0, g0, b0, tolSq] = [d[s0], d[s0 + 1], d[s0 + 2], tolerance * tolerance];
  const [vis, q] = [new Uint8Array(w * h), new Int32Array(w * h)];
  let [head, tail] = [0, 0];
  vis[py * w + px] = 1;
  q[tail++] = py * w + px;
  while (head < tail) {
    const cur = q[head++];
    d[cur * 4 + 3] = 0;
    const [cx, cy] = [cur % w, (cur / w) | 0];
    for (const [dx, dy] of [[-1, 0], [1, 0], [0, -1], [0, 1]]) {
      const [tx, ty] = [cx + dx, cy + dy];
      const ni = ty * w + tx;
      if (tx < 0 || tx >= w || ty < 0 || ty >= h || vis[ni] || d[ni * 4 + 3] === 0) continue;
      const [dr, dg, db] = [d[ni * 4] - r0, d[ni * 4 + 1] - g0, d[ni * 4 + 2] - b0];
      if (dr * dr + dg * dg + db * db <= tolSq) { vis[ni] = 1; q[tail++] = ni; }
    }
  }
  c2d.putImageData(imgData, 0, 0);
  return cv.toDataURL('image/png');
}

export function updatePoseCellDomPanel(deps, idx) {
  const $ = resolveDom(deps);
  const { studio } = deps;
  const [box, cellEl] = [$(`pose-box-${idx}`), $(`pose-cell-${idx}`)];
  if (!box || !cellEl) return;
  const [cell, slot] = [studio.cells[idx], POSE_SLOTS[idx]];
  cellEl.classList.toggle('is-selected', studio.selectedCell === idx);
  cellEl.classList.toggle('is-in-batch', slot.batch === studio.activeBatch);
  let [imgEl, emptyEl] = [box.querySelector('img'), box.querySelector('span')];
  if (cell?.dataUrl && cell?.img) {
    emptyEl?.remove();
    if (!imgEl) box.appendChild(imgEl = h('img', { className: 'pose-thumb-img', alt: slot.full }));
    if (imgEl.src !== cell.dataUrl) imgEl.src = cell.dataUrl;
  } else {
    imgEl?.remove();
    const label = slot.isCore ? String(idx + 1) : slot.corner;
    if (!emptyEl) box.appendChild(h('span', { className: 'pose-empty-idx' }, label));
    else emptyEl.textContent = label;
  }
}

export async function setCellDataUrlPanel(deps, idx, rawUrl, { preserveRaw = false, rawOverride = '', anchor = undefined } = {}) {
  const { studio } = deps;
  const cell = studio.cells[idx];
  if (!cell) return;
  const cleanUrl = toDataUrl(rawUrl);
  if (!cleanUrl) {
    Object.assign(cell, makeEmptyCell());
    updatePoseCellDomPanel(deps, idx);
    return;
  }
  try {
    const img = await loadImage(cleanUrl, true);
    const bounds = detectAlphaBounds(img);
    Object.assign(cell, bounds.empty ? makeEmptyCell() : {
      rawDataUrl: rawOverride || (preserveRaw ? (cell.rawDataUrl || cleanUrl) : cleanUrl),
      dataUrl: cleanUrl,
      img,
      bounds,
      anchor: anchor !== undefined ? anchor : (preserveRaw ? cell.anchor : null),
    });
  } catch {
    Object.assign(cell, makeEmptyCell());
  }
  updatePoseCellDomPanel(deps, idx);
}

function populatePoseGrid(deps, gridId, slots) {
  const $ = resolveDom(deps);
  const grid = $(gridId);
  if (!grid) return;
  grid.innerHTML = '';
  for (const slot of slots) {
    const cellEl = h('button', {
      type: 'button', id: `pose-cell-${slot.index}`, className: 'pose-cell',
      title: `${slot.full}（${BATCH_META[slot.batch]?.shortTitle || ''} · ${slot.corner}）`,
      onclick: () => selectPoseCellPanel(deps, slot.index, true),
    },
      h('div', { className: 'pose-thumb-box', id: `pose-box-${slot.index}` }),
      h('span', { className: 'pose-cell-lbl' }, slot.short)
    );
    cellEl.ondragover = (e) => { e.preventDefault(); cellEl.classList.add('is-dragover'); };
    cellEl.ondragleave = () => cellEl.classList.remove('is-dragover');
    cellEl.ondrop = async (e) => {
      e.preventDefault();
      cellEl.classList.remove('is-dragover');
      const allFiles = Array.from(e.dataTransfer?.files || []).filter(Boolean);
      const f = allFiles.find((x) => isSupportedImageFile(x));
      if (f) {
        selectPoseCellPanel(deps, slot.index, false);
        await replaceSingleCellWithFilePanel(deps, slot.index, f);
      } else if (allFiles.length > 0) deps.ui?.showToast?.(deps.ui.unsupportedFileToast);
    };
    grid.appendChild(cellEl);
    updatePoseCellDomPanel(deps, slot.index);
  }
}

export const buildCorePoseGridDomPanel = (deps) => populatePoseGrid(deps, 'pose-cells-grid', POSE_SLOTS.filter((s) => s.isCore));
export const buildExtPoseGridDomPanel = (deps) => populatePoseGrid(deps, 'ext-pose-cells-grid', getBatchSlots(deps.studio.activeExtBatch));

export function renderRefinerCanvasPanel(deps) {
  const $ = resolveDom(deps);
  const { studio } = deps;
  const [stageWrap, cv] = [$('cell-refiner-stage'), $('cell-refiner-canvas')];
  if (!stageWrap || !cv) return;
  const cell = studio.cells[studio.selectedCell];
  const show = Boolean(studio.eraserActive && cell?.img);
  stageWrap.hidden = !show;
  if (!show) return;
  const [w, h] = [cell.img.naturalWidth || cell.img.width || 192, cell.img.naturalHeight || cell.img.height || 208];
  if (cv.width !== w || cv.height !== h) [cv.width, cv.height] = [w, h];
  const c2d = cv.getContext('2d');
  if (!c2d) return;
  c2d.clearRect(0, 0, w, h);
  c2d.drawImage(cell.img, 0, 0, w, h);
}

export function syncRefinerToolButtonsPanel(deps) {
  const $ = resolveDom(deps);
  const { studio } = deps;
  const idx = studio.selectedCell;
  const hasImg = Boolean(idx >= 0 && studio.cells[idx]?.img);
  if (!hasImg) studio.eraserActive = false;
  const canUndo = Boolean(idx >= 0 && studio.canUndoCell?.(idx));
  const erasing = Boolean(studio.eraserActive && hasImg);
  if ($('btn-cell-flip')) $('btn-cell-flip').disabled = !hasImg;
  if ($('btn-cell-erase-bg')) {
    $('btn-cell-erase-bg').disabled = !hasImg;
    $('btn-cell-erase-bg').classList.toggle('is-active', erasing);
    $('btn-cell-erase-bg').setAttribute('aria-pressed', String(erasing));
  }
  if ($('btn-cell-undo')) {
    $('btn-cell-undo').hidden = !canUndo;
    $('btn-cell-undo').disabled = !canUndo;
  }
  if ($('btn-cell-clear')) $('btn-cell-clear').disabled = !hasImg;
  renderRefinerCanvasPanel(deps);
  syncStageChromePanel(deps);
}

async function applyLocalCellMutation(deps, idx, nextUrl, nextAnchor, rawOverride = '') {
  await setCellDataUrlPanel(deps, idx, nextUrl, { rawOverride, anchor: nextAnchor });
  deps.studio.lastNormalizedSig = computeFilledFramesSignature(deps.studio);
  renderStudioStatePanel(deps);
  redrawStageImmediatePanel(deps);
  return true;
}

export async function flipSelectedCellPanel(deps) {
  const { studio } = deps;
  const idx = studio.selectedCell;
  const cell = studio.cells[idx];
  if (idx < 0 || !cell?.img) return false;
  const flippedUrl = flipImageCanvasDataUrl(cell.img);
  if (!flippedUrl) return false;
  studio.pushCellUndo(idx);
  return applyLocalCellMutation(deps, idx, flippedUrl, flipFootAnchor(cell.anchor, true));
}

export function toggleCellEraserModePanel(deps, force) {
  const { studio } = deps;
  if (studio.selectedCell < 0 || !studio.cells[studio.selectedCell]?.img) return false;
  studio.eraserActive = force !== undefined ? Boolean(force) : !studio.eraserActive;
  syncRefinerToolButtonsPanel(deps);
  return studio.eraserActive;
}

export async function eraseCellBgAtCanvasPointPanel(deps, nx, ny) {
  const { studio } = deps;
  const idx = studio.selectedCell;
  const cell = studio.cells[idx];
  if (idx < 0 || !cell?.img || !studio.eraserActive) return false;
  const nextUrl = eraseConnectedBgAtPoint(cell.img, nx, ny, 46);
  if (!nextUrl) return false;
  studio.pushCellUndo(idx);
  return applyLocalCellMutation(deps, idx, nextUrl, cell.anchor ? { ...cell.anchor } : null);
}

export async function undoSelectedCellPanel(deps) {
  const { studio } = deps;
  const idx = studio.selectedCell;
  const snap = idx >= 0 ? studio.popCellUndo(idx) : null;
  if (!snap) return false;
  return applyLocalCellMutation(deps, idx, snap.dataUrl || snap.rawDataUrl || '', snap.anchor, snap.rawDataUrl);
}

export function selectPoseCellPanel(deps, idx, syncMode = true) {
  const $ = resolveDom(deps);
  const { studio } = deps;
  if (studio.selectedCell !== idx || idx < 0) studio.eraserActive = false;
  if (idx >= 0 && idx < POSE_SLOTS.length && !POSE_SLOTS[idx].isCore && studio.activeExtBatch !== POSE_SLOTS[idx].batch) {
    studio.activeExtBatch = POSE_SLOTS[idx].batch;
    buildExtPoseGridDomPanel(deps);
    renderBatchTabsAndRelayPanel(deps);
  }
  studio.selectedCell = idx;
  POSE_SLOTS.forEach((s) => $(`pose-cell-${s.index}`)?.classList.toggle('is-selected', s.index === idx));
  if (idx < 0 || idx >= POSE_SLOTS.length) {
    if ($('cell-refiner')) $('cell-refiner').hidden = true;
    renderRefinerCanvasPanel(deps);
    syncStageChromePanel(deps);
    return;
  }
  const slot = POSE_SLOTS[idx];
  if (syncMode) {
    studio.previewMode = slot.mode;
    renderMotionPillsPanel(deps);
  }
  if ($('cell-refiner')) $('cell-refiner').hidden = false;
  if ($('refiner-title')) $('refiner-title').textContent = `${slot.full}（${slot.corner}）`;
  if ($('refiner-status')) $('refiner-status').hidden = true;
  syncRefinerToolButtonsPanel(deps);
}

export function setActiveBatchPanel(deps, bIdx, { focusFirstCell = false } = {}) {
  const $ = resolveDom(deps);
  const { studio } = deps;
  const clamped = Math.max(0, Math.min(BATCH_META.length - 1, Number(bIdx) || 0));
  studio.activeBatch = clamped;
  studio.singleCellPasteArmedUntil = 0;
  if (clamped >= 3 && studio.activeExtBatch !== clamped) {
    studio.activeExtBatch = clamped;
    buildExtPoseGridDomPanel(deps);
  }
  if ($('batch-messy-card')) $('batch-messy-card').hidden = true;
  if ($('batch-status-msg')) $('batch-status-msg').hidden = true;
  if (focusFirstCell) {
    const firstSlot = getBatchSlots(clamped)[0];
    if (firstSlot) selectPoseCellPanel(deps, firstSlot.index, true);
  }
  renderStudioStatePanel(deps);
}

export function renderBatchTabsAndRelayPanel(deps) {
  const $ = resolveDom(deps);
  const { studio, ui, onPromptsSync } = deps;
  const tabsWrap = $('batch-tabs');
  if (!tabsWrap) return;
  tabsWrap.innerHTML = '';
  for (const meta of CORE_BATCHES) {
    const [total, filled] = [getBatchSlots(meta.index).length, countBatchFilled(studio, meta.index)];
    const [done, active] = [filled === total, meta.index === studio.activeBatch];
    tabsWrap.appendChild(h('button', {
      type: 'button', className: `batch-tab${active ? ' is-active' : ''}`,
      role: 'tab', 'aria-selected': String(active), onclick: () => setActiveBatchPanel(deps, meta.index),
    },
      h('div', { className: 'batch-tab-top' },
        h('span', { className: 'batch-tab-num' }, meta.shortTitle),
        h('span', { className: `batch-tab-count${done ? ' is-done' : ''}` }, done && h('span', { className: 'batch-done-dot' }), `${filled}/${total}`)
      ),
      h('span', { className: 'batch-tab-sub' }, meta.subtitle)
    ));
  }

  const [extWrap, rightPills] = [$('ext-batch-pills'), $('ext-right-pills')];
  extWrap.innerHTML = '';
  rightPills.innerHTML = '';
  for (const meta of EXT_BATCHES) {
    const [total, filled] = [getBatchSlots(meta.index).length, countBatchFilled(studio, meta.index)];
    const [done, activeL, activeR] = [filled === total, meta.index === studio.activeBatch, meta.index === studio.activeExtBatch];
    const lbl = meta.shortPill || meta.shortTitle;
    extWrap.appendChild(h('button', {
      type: 'button', className: `ext-pill${activeL ? ' is-active' : ''}${filled > 0 ? ' has-frames' : ''}`,
      role: 'tab', 'aria-selected': String(activeL), title: `${meta.shortTitle}（${meta.subtitle}）`,
      onclick: () => setActiveBatchPanel(deps, meta.index),
    }, h('span', {}, lbl), filled > 0 && h('span', { className: `ext-pill-meta${done ? ' is-done' : ''}` }, done ? h('span', { className: 'batch-done-dot' }) : `${filled}/${total}`)));
    rightPills.appendChild(h('button', {
      type: 'button', className: `ext-mini-pill${activeR ? ' is-active' : ''}${filled > 0 ? ' has-frames' : ''}`,
      role: 'tab', 'aria-selected': String(activeR), title: `查看「${meta.shortTitle}」${total}格槽位`,
      onclick: () => { studio.activeExtBatch = meta.index; buildExtPoseGridDomPanel(deps); setActiveBatchPanel(deps, meta.index); },
    }, h('span', {}, lbl), done && h('span', { className: 'batch-done-dot' })));
  }
  if ($('ext-active-count')) {
    $('ext-active-count').textContent = `${countBatchFilled(studio, studio.activeExtBatch)}/${getBatchSlots(studio.activeExtBatch).length}`;
  }

  const curMeta = BATCH_META[studio.activeBatch];
  const batchLocked = hasLockedCatRef(studio) && (studio.activeBatch > 0 || Boolean(studio.editingCat));
  syncBatchSidePhotoHintPanel(deps);
  $('lbl-download-ref').textContent = batchLocked ? '下载锁定图' : '下载参考图';
  $('lbl-batch-drop-main').textContent = curMeta.keys.length >= 8
    ? `拖入或按 ${ui?.kbdPaste || '⌘V'} 粘贴 16:9 八格图`
    : `拖入或按 ${ui?.kbdPaste || '⌘V'} 粘贴四格图`;

  const tagsWrap = $('batch-pose-tags');
  tagsWrap.innerHTML = '';
  for (const slot of getBatchSlots(studio.activeBatch)) {
    tagsWrap.appendChild(h('button', {
      type: 'button', className: `quad-tag${studio.cells[slot.index]?.img ? ' is-filled' : ''}`,
      title: `点击在右侧选中「${slot.full}」`, onclick: () => selectPoseCellPanel(deps, slot.index, true),
    }, `${slot.corner} · `, h('strong', {}, slot.full)));
  }
  POSE_SLOTS.forEach((s) => $(`pose-cell-${s.index}`)?.classList.toggle('is-in-batch', s.batch === studio.activeBatch));
  onPromptsSync?.(false);
}

export function updateCommitBarAndStageHintPanel(deps) {
  const $ = resolveDom(deps);
  const { studio } = deps;
  const btn = $('btn-commit-main');
  if (!btn) return;
  if (studio.createMode === 'single') {
    btn.disabled = !studio.singleCat.img;
    btn.textContent = (studio.editingCat && !studio.editingCat.isTemplate) ? '保存修改' : '送上桌面';
    syncStageChromePanel(deps);
    return;
  }
  const [coreN, coreTotal, extN, totalN] = [
    countCoreFilled(studio), POSE_SLOTS.filter((s) => s.isCore).length, countExtFilled(studio), countTotalFilled(studio),
  ];
  const countText = extN > 0 ? `${coreN}/${coreTotal} · +${extN}` : `${coreN}/${coreTotal}`;
  if ($('poses-count-label')) $('poses-count-label').textContent = totalN > 0 ? `${countText} · 点单格可重画` : countText;
  btn.disabled = totalN < 1;
  btn.textContent = studio.editingCat ? '保存修改' : '送上桌面';
  syncStageChromePanel(deps);
}

export function renderStudioStatePanel(deps) {
  renderBatchTabsAndRelayPanel(deps);
  renderMotionPillsPanel(deps);
  syncRefinerToolButtonsPanel(deps);
  updateCommitBarAndStageHintPanel(deps);
}

export async function autoNormalizeFilledPosesPanel(deps) {
  const { studio, api } = deps;
  if (studio.normalizingPromise) await studio.normalizingPromise;
  const filledSlots = POSE_SLOTS.filter((s) => Boolean(getCellSourceUrl(studio.cells[s.index])));
  if (filledSlots.length < 1) {
    studio.lastNormalizedSig = '';
    studio.walkWarning = '';
    return false;
  }
  if (computeFilledFramesSignature(studio) === studio.lastNormalizedSig) return true;

  const runTask = (async () => {
    studio.normalizingPoses = true;
    try {
      const curFilled = POSE_SLOTS.filter((s) => Boolean(getCellSourceUrl(studio.cells[s.index])));
      if (curFilled.length < 1) {
        studio.lastNormalizedSig = '';
        studio.walkWarning = '';
        return false;
      }
      const res = await api.normalizePoses(Object.fromEntries(curFilled.map((s) => [s.key, getCellSourceUrl(studio.cells[s.index])])));
      const normFrames = (res?.frames && typeof res.frames === 'object' && !Array.isArray(res.frames)) ? res.frames : {};
      if (res?.scales && typeof res.scales === 'object' && !Array.isArray(res.scales)) studio.lastPoseScales = res.scales;
      studio.walkWarning = typeof res?.walkWarning === 'string' ? res.walkWarning : '';
      const updates = [];
      for (const s of curFilled) {
        const incomingAnchor = extractRawAnchor(res?.anchors?.[s.key]);
        const normUrl = extractPoseUrl(normFrames[s.key]);
        if (normUrl && getCellSourceUrl(studio.cells[s.index])) {
          updates.push(setCellDataUrlPanel(deps, s.index, normUrl, { preserveRaw: true, ...(incomingAnchor ? { anchor: incomingAnchor } : {}) }));
        } else if (incomingAnchor && studio.cells[s.index]?.img) {
          studio.cells[s.index].anchor = incomingAnchor;
        }
      }
      await Promise.all(updates);
      studio.lastNormalizedSig = computeFilledFramesSignature(studio);
      return true;
    } catch {
      return false;
    } finally {
      studio.normalizingPoses = false;
      studio.normalizingPromise = null;
    }
  })();
  studio.normalizingPromise = runTask;
  return runTask;
}

const formatWalkBatchWarning = (reason) => (
  reason === 'frozen' ? '检测到步态帧腿部未迈动，建议重试或点右侧单格替换'
    : reason === 'no_swap' ? '检测到步态帧缺少左右脚交替，建议重试或点右侧单格替换' : reason
);

export async function sliceIncomingBatchDataUrlPanel(deps, rawDataUrl, targetBatch = deps.studio.activeBatch) {
  const $ = resolveDom(deps);
  const { studio, api, ui, onPromptsSync } = deps;
  if (!rawDataUrl) return;
  const [meta, slots] = [BATCH_META[targetBatch] || BATCH_META[0], getBatchSlots(targetBatch)];
  $('batch-messy-card').hidden = true;
  $('batch-status-msg').hidden = true;
  $('batch-loading').hidden = false;
  try {
    const res = await api.sliceBatch({ imageBase64: rawDataUrl, batchIndex: targetBatch + 1, keys: meta.keys });
    const rawCells = Array.isArray(res.cells) ? res.cells : [];
    const keyedFrames = (res.frames && typeof res.frames === 'object' && !Array.isArray(res.frames)) ? res.frames : {};
    if (!studio.colorTouched && /^#[0-9a-fA-F]{6}$/.test(res.dominantColor || '')) $('inp-cat-color').value = res.dominantColor;
    if (!meta.isCore && studio.activeExtBatch !== targetBatch) {
      studio.activeExtBatch = targetBatch;
      buildExtPoseGridDomPanel(deps);
    }
    await Promise.all(slots.map((slot, i) => {
      const matched = rawCells.find((it) => it && typeof it === 'object' && it.key === slot.key) || rawCells[i];
      const url = extractPoseUrl(keyedFrames[slot.key] || matched || rawCells[i]);
      const anchor = extractRawAnchor(matched) || extractRawAnchor(res?.anchors?.[slot.key]) || extractRawAnchor(keyedFrames[slot.key]);
      studio.clearCellUndo(slot.index);
      return setCellDataUrlPanel(deps, slot.index, url || '', { anchor });
    }));
    const sliceWarn = typeof res?.walkWarning === 'string' ? res.walkWarning : '';
    if (sliceWarn) studio.walkWarning = sliceWarn;
    await autoNormalizeFilledPosesPanel(deps);
    if (sliceWarn && !studio.walkWarning) studio.walkWarning = sliceWarn;
    selectPoseCellPanel(deps, slots[0].index, true);
    onPromptsSync?.(false);
    renderStudioStatePanel(deps);
    triggerStageBouncePanel(studio);
    if ((targetBatch === 2 || targetBatch === 6) && studio.walkWarning) {
      ui?.setStatus?.('batch-status-msg', formatWalkBatchWarning(studio.walkWarning), 'err');
      return;
    }
    ui?.setStatus?.('batch-status-msg', `${meta.shortTitle} 已切分就位`, 'ok');
  } catch (err) {
    if (err.code === 'messy_photo' || err.status === 422) $('batch-messy-card').hidden = false;
    else ui?.setStatus?.('batch-status-msg', err.message, 'err');
  } finally {
    $('batch-loading').hidden = true;
  }
}

export async function handleBatchFilePanel(deps, file) {
  const { studio, ui } = deps;
  if (!file) return;
  if (!isSupportedImageFile(file)) return void ui?.showToast?.(ui.unsupportedFileToast);
  try {
    await sliceIncomingBatchDataUrlPanel(deps, await readFileAsDataURL(file, 2400), studio.activeBatch);
  } catch (err) {
    const msg = err?.message || '读取图片失败，请换一张 JPG 或 PNG 图片再试';
    ui?.setStatus?.('batch-status-msg', msg, 'err');
    ui?.showToast?.(msg);
  }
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
  [cv.width, cv.height] = [192, 208];
  const c2d = cv.getContext('2d');
  if (!c2d) return clean;
  c2d.imageSmoothingEnabled = true;
  c2d.imageSmoothingQuality = 'high';
  const fit = Math.min(172 / Math.max(1, bounds.sw), 188 / Math.max(1, bounds.sh));
  const [dw, dh] = [Math.max(1, Math.round(bounds.sw * fit)), Math.max(1, Math.round(bounds.sh * fit))];
  c2d.drawImage(img, bounds.sx, bounds.sy, bounds.sw, bounds.sh, Math.round((192 - dw) / 2), 200 - dh, dw, dh);
  return cv.toDataURL('image/png') || clean;
}

export async function replaceSingleCellWithFilePanel(deps, idx, file) {
  const { studio, api, ui } = deps;
  if (!file) return;
  if (!isSupportedImageFile(file)) return void ui?.showToast?.(ui.unsupportedFileToast);
  let rawDataUrl;
  try {
    rawDataUrl = await readFileAsDataURL(file, 1400);
  } catch (err) {
    const msg = err?.message || '读取图片失败，请换一张 JPG 或 PNG 图片再试';
    ui?.setStatus?.('refiner-status', msg, 'err');
    ui?.showToast?.(msg);
    return;
  }
  if (idx < 0 || idx >= POSE_SLOTS.length || !rawDataUrl) return;
  ui?.setStatus?.('refiner-status', '正在自动去底…');
  try {
    const res = await api.cutoutCell({ imageBase64: rawDataUrl, normalizeCell: true });
    if (!res?.dataUrl) throw new Error(res?.error || '未能完成自动抠底，请换一张纯色底全身图再试');
    const alignedUrl = await normalizeSingleCellDataUrl(toDataUrl(res.dataUrl));
    if (!alignedUrl) throw new Error('未能识别到清晰猫咪轮廓，请换一张纯色底全身图再试');
    studio.clearCellUndo(idx);
    studio.eraserActive = false;
    await setCellDataUrlPanel(deps, idx, alignedUrl, { anchor: extractRawAnchor(res) });
    await autoNormalizeFilledPosesPanel(deps);
    renderStudioStatePanel(deps);
    triggerStageBouncePanel(studio);
    ui?.setStatus?.('refiner-status', `已更新「${POSE_SLOTS[idx].full}」`, 'ok');
  } catch (err) {
    ui?.setStatus?.('refiner-status', (err.code === 'messy_photo' || err.status === 422)
      ? '这张像是实拍生活照，请先复制「本格单画指令」生成纯色底全身图再贴入'
      : err.message, 'err');
  }
}
