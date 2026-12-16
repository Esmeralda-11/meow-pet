// MeowPet 猫咪工坊主入口：窄边界三模块（fleetStore / studioStore / workshopApi）与各独立面板装配

import {
  PROPORTION_PRESETS, getProportionPreset, STYLE_PRESETS, getStylePreset,
  BATCH_META, POSE_SLOTS, POSE_INDEX_BY_KEY, selectLockedFramesForBatch,
  buildBatchPrompt, buildSingleCellPrompt, buildSinglePosePrompt, composeReferencePngDataUrl,
  h, toDataUrl, extractPoseUrl, isSupportedImageFile, loadImage, readFileAsDataURL,
  detectAlphaBounds, copyTextSafe, sampleDominantCatColor,
} from './prompt-kit.js';
import { fleetStore } from './fleet-store.js';
import { studioStore, makeEmptyCell, styleRefCacheKey } from './studio-store.js';
import { workshopApi } from './workshop-api.js';
import { extractRawAnchor, normalizeFootAnchor } from './stage-probe.js';
import { normalizeActiveCats, closeFloatingMenu, renderGalleryPanel } from './gallery-panel.js';
import { refreshAgentsStatusPanel } from './agents-panel.js';
import {
  isPreviewModeUploadedPanel, renderMotionPillsPanel, syncStageChromePanel,
  triggerStageBouncePanel, pickStageSpritePanel, renderStageFramePanel,
  redrawStageImmediatePanel, startLiveStageLoopPanel, bindStageEventsPanel,
} from './stage-panel.js';
import {
  initAppearancePanel, renderSettingsPanel, renderUpdateStatePanel, bindSettingsEventsPanel,
} from './settings-panel.js';
import {
  renderRefPhotoSlotPanel, setRefPhotoTagPanel, clearAllRefPhotosPanel,
  handleRefPhotoFilesPanel, bindRefPhotoSlotPanel,
} from './ref-photo-panel.js';
import {
  getCellSourceUrl, getBatchSlots, countBatchFilled, countCoreFilled, countExtFilled, countTotalFilled,
  hasLockedCatRef, computeFilledFramesSignature, updatePoseCellDomPanel, setCellDataUrlPanel,
  buildCorePoseGridDomPanel, buildExtPoseGridDomPanel, selectPoseCellPanel,
  updateCommitBarAndStageHintPanel, renderStudioStatePanel, autoNormalizeFilledPosesPanel,
  handleBatchFilePanel, replaceSingleCellWithFilePanel,
  flipSelectedCellPanel, toggleCellEraserModePanel, eraseCellBgAtCanvasPointPanel, undoSelectedCellPanel,
} from './studio-panel.js';

export { fleetStore, studioStore, workshopApi };

const $ = (id) => document.getElementById(id);
const IS_WIN = typeof navigator !== 'undefined' && /win/i.test(navigator.platform || navigator.userAgent || '');
const KBD_PASTE = IS_WIN ? 'Ctrl+V' : '⌘V';
const UNSUPPORTED_FILE_TOAST = '请选择 PNG、JPG、WebP 或 GIF 等常见图片文件';
const EXT_BATCHES = BATCH_META.filter((b) => !b.isCore);
const SVG_NS = 'http://www.w3.org/2000/svg';
let toastTimer = 0;

export function extractClipboardImageFiles(clipboardData) {
  if (!clipboardData) return [];
  const directFiles = Array.from(clipboardData.files || []).filter((f) => isSupportedImageFile(f));
  if (directFiles.length > 0) return directFiles;
  const fromItems = [];
  for (const item of Array.from(clipboardData.items || [])) {
    if (!item || item.kind !== 'file' || typeof item.getAsFile !== 'function') continue;
    const f = item.getAsFile();
    if (f && (isSupportedImageFile(f) || String(item.type || '').toLowerCase().startsWith('image/'))) fromItems.push(f);
  }
  return fromItems;
}

const PROPORTION_ICON_PATHS = {
  chibi: 'M3.4 5.5L2.9 1.7L6.2 3.4A4.9 4.0 0 0 1 9.8 3.4L13.1 1.7L12.6 5.5A4.8 4.0 0 0 1 10.8 9.2C11.4 10.0 11.6 11.3 11.4 12.6C11.1 13.8 9.8 14.5 8 14.5C6.2 14.5 4.9 13.8 4.6 12.6C4.4 11.3 4.6 10.0 5.2 9.2A4.8 4.0 0 0 1 3.4 5.5Z',
  natural: 'M5.3 4.3L4.9 1.6L7.0 3.0A3.1 2.7 0 0 1 9.0 3.0L11.1 1.6L10.7 4.3A3.0 2.7 0 0 1 9.8 6.9C10.9 7.8 11.4 9.8 11.2 12.2C11.1 13.7 9.8 14.5 8 14.5C6.2 14.5 4.9 13.7 4.8 12.2C4.6 9.8 5.1 7.8 6.2 6.9A3.0 2.7 0 0 1 5.3 4.3Z',
  balanced: 'M4.5 5.0L4.0 1.8L6.7 3.3A3.9 3.3 0 0 1 9.3 3.3L12.0 1.8L11.5 5.0A3.8 3.3 0 0 1 10.5 8.1C11.6 8.9 12.1 10.4 12.1 12.1C12.1 13.7 10.5 14.5 8 14.5C5.5 14.5 3.9 13.7 3.9 12.1C3.9 10.4 4.4 8.9 5.5 8.1A3.8 3.3 0 0 1 4.5 5.0Z',
};

function buildProportionIcon(proportionId) {
  const mk = (tag, attrs) => {
    const el = typeof document.createElementNS === 'function' ? document.createElementNS(SVG_NS, tag) : document.createElement(tag);
    for (const [k, v] of Object.entries(attrs)) el.setAttribute(k, String(v));
    return el;
  };
  const svg = mk('svg', { class: 'proportion-icon', width: '14', height: '14', viewBox: '0 0 16 16', 'aria-hidden': 'true' });
  svg.appendChild(mk('path', { fill: 'currentColor', d: PROPORTION_ICON_PATHS[proportionId] || PROPORTION_ICON_PATHS.balanced }));
  return svg;
}

function showToast(text) {
  const el = $('toast');
  if (!el) return;
  el.textContent = text;
  el.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { el.hidden = true; }, 2600);
  toastTimer?.unref?.();
}

function setStatus(id, text, kind = '') {
  const el = $(id);
  if (!el) return;
  el.textContent = text;
  el.className = `status-msg${kind === 'ok' ? ' is-ok' : (kind === 'err' ? ' is-error' : '')}`;
  el.hidden = !text;
}

function flashButtonLabel(el, tempText, restoreText, ms = 2000) {
  if (!el) return;
  el.textContent = tempText;
  clearTimeout(el._flashTimer);
  el._flashTimer = setTimeout(() => { el.textContent = restoreText; }, ms);
  el._flashTimer?.unref?.();
}

function openDialog({ title, message = '', defaultValue = null, okText = '确认', danger = false }) {
  return new Promise((resolve) => {
    const [dlg, inp, msg, okBtn] = [$('modal-dialog'), $('dialog-input'), $('dialog-msg'), $('btn-dialog-ok')];
    $('dialog-title').textContent = title;
    msg.textContent = message;
    msg.hidden = !message;
    const isPrompt = defaultValue !== null;
    inp.hidden = !isPrompt;
    if (isPrompt) inp.value = defaultValue;
    okBtn.textContent = okText;
    okBtn.className = `btn btn-sm ${danger ? 'btn-danger' : 'btn-primary'}`;
    const finish = (val) => { dlg.close(); resolve(val); };
    $('btn-dialog-cancel').onclick = () => finish(null);
    $('form-dialog').onsubmit = (e) => { e.preventDefault(); finish(isPrompt ? inp.value.trim() : true); };
    dlg.oncancel = () => resolve(null);
    dlg.showModal();
    if (isPrompt) { inp.focus(); inp.select(); } else okBtn.focus();
  });
}

const ui = { $, isWin: IS_WIN, kbdPaste: KBD_PASTE, unsupportedFileToast: UNSUPPORTED_FILE_TOAST, showToast, setStatus, flashButtonLabel, openDialog };
const patchSettings = async (patch) => {
  try { await workshopApi.patchSettings(patch); await syncState(); } catch (err) { showToast(err.message); }
};
const agentsDeps = { fleet: fleetStore, api: workshopApi, ui, onGotoCreate: () => switchTab('create') };
const settingsDeps = { fleet: fleetStore, api: workshopApi, ui, onPatchSettings: patchSettings, onRefreshAgents: () => refreshAgentsStatusPanel(agentsDeps) };
const galleryDeps = {
  fleet: fleetStore, api: workshopApi, ui,
  onSyncState: () => syncState(),
  onEditCat: (pack, v) => openCatInRefiner(pack, v),
  onNewCat: (info) => {
    if (!info || (studioStore.editingCat?.packId === info.deletedPackId && studioStore.editingCat?.variantId === info.deletedVariantId)) resetStudioToNewCat();
  },
  onCatMoved: (fromPackId, fromVarId, moved, destLabel) => {
    if (studioStore.editingCat?.packId === fromPackId && studioStore.editingCat?.variantId === fromVarId) {
      Object.assign(studioStore.editingCat, {
        packId: moved.toPackId || studioStore.editingCat.packId,
        variantId: moved.toVariantId || studioStore.editingCat.variantId,
        packName: destLabel,
      });
    }
  },
};
const stageDeps = { studio: studioStore, fleet: fleetStore, api: workshopApi, ui };
const refPhotoDeps = { studio: studioStore, fleet: fleetStore, api: workshopApi, ui, onPromptsSync: (force) => syncAllPrompts(force) };
const studioDeps = { studio: studioStore, fleet: fleetStore, api: workshopApi, ui, onPromptsSync: (force) => syncAllPrompts(force) };

export function extractKeyedPoseMap(res = {}) {
  const map = {};
  if (res.frames && typeof res.frames === 'object' && !Array.isArray(res.frames)) {
    for (const [k, v] of Object.entries(res.frames)) {
      const u = extractPoseUrl(v);
      if (u) map[k] = u;
    }
  }
  for (const arr of [res.poses, res.cells, Array.isArray(res.frames) ? res.frames : null]) {
    if (!Array.isArray(arr) || arr.length === 0) continue;
    if (arr.some((it) => it && typeof it === 'object' && it.key)) {
      for (const it of arr) {
        if (it?.key && !map[it.key]) {
          const u = extractPoseUrl(it);
          if (u) map[it.key] = u;
        }
      }
    } else if (Object.keys(map).length === 0) {
      arr.forEach((raw, i) => {
        const [k, u] = [POSE_SLOTS[i]?.key, extractPoseUrl(raw)];
        if (k && u) map[k] = u;
      });
    }
  }
  if (!map.jump_rise && map.jump_crouch) map.jump_rise = map.jump_crouch;
  if (!map.jump_apex && (map.jump_right || map.jump_leap)) map.jump_apex = map.jump_right || map.jump_leap;
  if (!map.jump_fall && map.jump_left) map.jump_fall = map.jump_left;
  if (!map.jump && map.jump_hop) map.jump = map.jump_hop;
  return map;
}

const isSingleImageVariant = (v) => Boolean(v && typeof v === 'object' && (
  v.singleImage || v.layout === 'single-image' || (Number(v.cols) === 1 && Number(v.rows) === 1)
));

export const isPreviewModeUploaded = (modeId) => isPreviewModeUploadedPanel(studioStore, modeId);
export const renderMotionPills = () => renderMotionPillsPanel(stageDeps);
export const setRefPhotoTag = (index, tag, opts) => setRefPhotoTagPanel(refPhotoDeps, index, tag, opts);
export const clearAllRefPhotos = () => clearAllRefPhotosPanel(refPhotoDeps);
export const handleRefPhotoFiles = (rawFiles) => handleRefPhotoFilesPanel(refPhotoDeps, rawFiles);
export const pickStageSprite = (now, t, W = 260) => pickStageSpritePanel(studioStore, now, t, W);
export const renderStageFrame = (canvasCtx, W, H, now, darkMq = null) => renderStageFramePanel(stageDeps, canvasCtx, W, H, now, darkMq);

function switchTab(tab) {
  closeFloatingMenu(fleetStore);
  const valid = ['gallery', 'create', 'settings'].includes(tab) ? tab : 'gallery';
  document.querySelectorAll('[data-tab]').forEach((btn) => {
    const active = btn.dataset.tab === valid;
    btn.classList.toggle('is-active', active);
    btn.setAttribute('aria-selected', String(active));
  });
  ['gallery', 'create', 'settings'].forEach((id) => { $(`panel-${id}`).hidden = id !== valid; });
  if (valid === 'settings' && ($('fold-geek-lab')?.open || !fleetStore.agentsLoaded)) refreshAgentsStatusPanel(agentsDeps);
  if (location.hash !== `#${valid}`) history.replaceState(null, '', `#${valid}`);
}

function syncAllPrompts(force = false) {
  const [traits, customStyle] = [$('inp-cat-traits').value, $('inp-custom-style').value];
  const [hasPhoto, locked, isEditingLocked] = [studioStore.refPhotos.length > 0, hasLockedCatRef(studioStore), Boolean(studioStore.editingCat)];
  const hasRightWalkMirror = countBatchFilled(studioStore, 2) >= 4;

  for (let b = 0; b < BATCH_META.length; b++) {
    if (force || !studioStore.batchPromptEdited[b]) {
      studioStore.batchPromptDrafts[b] = buildBatchPrompt({
        batchIndex: b, proportionId: studioStore.proportionId, styleId: studioStore.styleId,
        customStyle, styleRefCat: studioStore.styleRefCat, traits, hasPhoto,
        hasLockedRef: locked, hasMirrorGuide: b === 6 && hasRightWalkMirror,
        isEditingLocked, refPhotos: studioStore.refPhotos,
      });
      if (force) studioStore.batchPromptEdited[b] = false;
    }
  }
  const curBatchText = studioStore.batchPromptDrafts[studioStore.activeBatch] || '';
  $('txt-batch-prompt').value = curBatchText;
  $('batch-prompt-count').textContent = `当前指令 ${curBatchText.length} 字`;
  $('btn-reset-batch-prompt').hidden = !studioStore.batchPromptEdited[studioStore.activeBatch];
  if (force || !studioStore.singlePromptEdited) {
    const singleText = buildSinglePosePrompt({
      proportionId: studioStore.proportionId, styleId: studioStore.styleId,
      customStyle, styleRefCat: studioStore.styleRefCat, traits, hasPhoto, refPhotos: studioStore.refPhotos,
    });
    $('txt-single-prompt').value = singleText;
    $('single-prompt-count').textContent = `当前指令 ${singleText.length} 字`;
    if (force) {
      studioStore.singlePromptEdited = false;
      $('btn-reset-single-prompt').hidden = true;
    }
  }
}

export async function syncState() {
  const seq = fleetStore.nextSyncSeq();
  try {
    const data = await workshopApi.getState();
    if (seq < fleetStore.syncSeq) return;
    fleetStore.applyServerState(data);
    $('live-dot').classList.add('is-online');

    const s = fleetStore.settings;
    const activeCats = normalizeActiveCats(s);
    const primaryCat = activeCats.find((c) => c.primary) || activeCats[0];
    const activePack = fleetStore.packs.find((p) => p.id === primaryCat?.packId) || fleetStore.packs[0];
    const activeVar = activePack?.variants?.find((v) => v.id === primaryCat?.variantId) || activePack?.variants?.[0];
    if (activeVar?.thumbUrl || activeVar?.assetUrl) $('brand-avatar').src = activeVar.thumbUrl || activeVar.assetUrl;
    $('btn-toggle-pet').textContent = s.petHidden ? '显示' : '隐藏';
    $('btn-toggle-pet').classList.toggle('is-active', Boolean(s.petHidden));

    if (!fleetStore.menuEl) renderGalleryPanel(galleryDeps);
    reconcileStyleRefCatWithPacks();
    renderSettingsPanel(settingsDeps);
    renderUpdateStatePanel(settingsDeps);
  } catch {
    if (seq >= fleetStore.syncSeq) $('live-dot').classList.remove('is-online');
  }
}

function listStyleRefCandidates() {
  const ordered = [...fleetStore.packs].sort((a, b) => {
    const [aTpl, bTpl] = [Boolean(a.isTemplate || a.id === 'dahei'), Boolean(b.isTemplate || b.id === 'dahei')];
    return aTpl !== bTpl ? (aTpl ? 1 : -1) : (a.id || '').localeCompare(b.id || '');
  });
  const out = [];
  for (const pack of ordered) {
    for (const v of pack.variants || []) {
      if (studioStore.editingCat && studioStore.editingCat.packId === pack.id && studioStore.editingCat.variantId === v.id) continue;
      const thumbUrl = v.thumbUrl || v.assetUrl || '';
      if (!thumbUrl) continue;
      out.push({
        key: `${pack.id}/${v.id}`, packId: pack.id, variantId: v.id, name: v.name || v.id || '猫咪',
        thumbUrl, assetUrl: v.assetUrl || '', isTemplate: Boolean(pack.isTemplate || pack.id === 'dahei'),
        cols: Number(v.cols || 1), rows: Number(v.rows || 1),
        frameWidth: Number(v.frameWidth || 0), frameHeight: Number(v.frameHeight || 0),
        hasSeparateThumb: Boolean(v.thumbUrl && v.thumbUrl !== v.assetUrl),
      });
    }
  }
  const hasActive = (Array.isArray(fleetStore.settings?.activeCats) && fleetStore.settings.activeCats.length > 0)
    || Boolean(fleetStore.settings?.packId && fleetStore.settings?.variantId);
  const activeCats = hasActive ? normalizeActiveCats(fleetStore.settings) : [];
  const primaryCat = activeCats.find((c) => c.primary) || activeCats[0];
  const primaryKey = primaryCat ? `${primaryCat.packId}/${primaryCat.variantId}` : '';
  const deskKeys = new Set(activeCats.map((c) => `${c.packId}/${c.variantId}`));
  const rank = (c) => (c.key === primaryKey ? 2 : (deskKeys.has(c.key) ? 1 : 0));
  return out.sort((a, b) => rank(b) - rank(a));
}

function reconcileStyleRefCatWithPacks() {
  if (!studioStore.styleRefCat) return;
  const matched = listStyleRefCandidates().find((c) => c.key === studioStore.styleRefCat.key);
  if (!matched) {
    setStyleRefCat(null, false);
    return;
  }
  if (matched.name !== studioStore.styleRefCat.name || matched.thumbUrl !== studioStore.styleRefCat.thumbUrl) {
    studioStore.styleRefCat = matched;
    renderProportionSeg();
    syncStylePreview();
  }
}

function renderProportionSeg() {
  const [wrap, noteEl] = [$('seg-proportion'), $('proportion-lock-note')];
  if (!wrap) return;
  wrap.innerHTML = '';
  const activeId = getProportionPreset(studioStore.proportionId).id;
  studioStore.proportionId = activeId;
  const lockedByRefCat = Boolean(studioStore.styleRefCat);
  wrap.classList.toggle('is-locked', lockedByRefCat);
  wrap.setAttribute('aria-disabled', String(lockedByRefCat));

  for (const preset of PROPORTION_PRESETS) {
    const active = !lockedByRefCat && preset.id === activeId;
    wrap.appendChild(h('button', {
      type: 'button', id: `btn-proportion-${preset.id}`, 'data-proportion': preset.id,
      className: `proportion-btn${active ? ' is-active' : ''}`,
      role: 'radio', 'aria-checked': String(active), disabled: lockedByRefCat,
      onclick: () => {
        if (studioStore.styleRefCat) return;
        studioStore.proportionId = getProportionPreset(preset.id).id;
        renderProportionSeg();
        syncAllPrompts(true);
        studioStore.ensureProportionDemoLoaded(studioStore.proportionId);
      },
    }, buildProportionIcon(preset.id), h('span', {}, preset.label)));
  }
  if (noteEl) {
    noteEl.textContent = lockedByRefCat ? `随「${studioStore.styleRefCat.name}」比例` : '';
    noteEl.hidden = !lockedByRefCat;
  }
}

function setStyleRefCat(candidate = null, forcePrompts = true) {
  studioStore.styleRefCat = candidate ? { ...candidate } : null;
  renderProportionSeg();
  renderStyleChips();
  syncStylePreview();
  syncAllPrompts(forcePrompts);
}

function openStyleRefPopover(btnEl) {
  const alreadyOpen = fleetStore.menuEl?.id === 'style-ref-popover';
  closeFloatingMenu(fleetStore);
  if (alreadyOpen || !btnEl) return;

  btnEl.classList.add('is-open');
  btnEl.setAttribute('aria-expanded', 'true');
  const candidates = listStyleRefCandidates();
  const pop = h('div', { id: 'style-ref-popover', className: 'style-ref-popover', role: 'listbox', 'aria-label': '选择参考猫咪画风' });
  if (candidates.length === 0) {
    pop.appendChild(h('div', { className: 'style-ref-empty' }, '暂无可参考的猫咪'));
  } else {
    for (const c of candidates) {
      const checked = Boolean(studioStore.styleRefCat && studioStore.styleRefCat.key === c.key);
      pop.appendChild(h('button', {
        type: 'button', className: `style-ref-opt${checked ? ' is-checked' : ''}`,
        role: 'option', 'aria-selected': String(checked), 'data-ref-cat-key': c.key,
        onclick: (e) => { e.stopPropagation(); closeFloatingMenu(fleetStore); setStyleRefCat(checked ? null : c); },
      },
        h('span', { className: 'style-ref-check', 'aria-hidden': 'true' }, checked ? '✓' : ''),
        h('span', { className: 'style-ref-thumb' }, h('img', { src: c.thumbUrl, alt: '' })),
        h('span', { className: 'style-ref-name' }, c.name),
        c.isTemplate && h('span', { className: 'style-ref-kind' }, '内置')
      ));
    }
  }
  document.body.appendChild(pop);
  fleetStore.openMenu(pop, () => { btnEl.classList.remove('is-open'); btnEl.setAttribute('aria-expanded', 'false'); });
  const r = btnEl.getBoundingClientRect();
  const [pw, ph] = [pop.offsetWidth || 226, Math.min(272, Math.max(48, candidates.length * 40 + 12))];
  pop.style.left = `${Math.min(window.innerWidth - pw - 12, Math.max(12, r.right - pw))}px`;
  pop.style.top = `${r.bottom + ph + 12 <= window.innerHeight ? r.bottom + 6 : Math.max(12, r.top - ph - 6)}px`;
}

function renderStyleChips() {
  const wrap = $('style-chips');
  if (!wrap) return;
  wrap.innerHTML = '';
  const activeId = getStylePreset(studioStore.styleId).id;
  studioStore.styleId = activeId;
  for (const preset of STYLE_PRESETS) {
    const active = !studioStore.styleRefCat && preset.id === activeId;
    wrap.appendChild(h('button', {
      type: 'button', 'data-style-id': preset.id, className: `style-chip${active ? ' is-active' : ''}`,
      role: 'radio', 'aria-checked': String(active), title: `${preset.label} · ${preset.tag}`,
      onclick: () => {
        closeFloatingMenu(fleetStore);
        const hadRefCat = Boolean(studioStore.styleRefCat);
        studioStore.styleRefCat = null;
        studioStore.styleId = preset.id;
        if (hadRefCat) renderProportionSeg();
        renderStyleChips();
        syncStylePreview();
        syncAllPrompts(true);
        if (preset.id === 'custom') $('inp-custom-style')?.focus();
      },
    }, preset.label));
  }
  const refCat = studioStore.styleRefCat;
  const refBtn = h('button', {
    type: 'button', id: 'btn-style-ref-cat', className: `style-chip style-ref-btn${refCat ? ' is-active' : ''}`,
    'aria-haspopup': 'listbox', 'aria-expanded': 'false',
    title: refCat ? `沿用「${refCat.name}」画风与比例` : '沿用当前猫咪画风',
    onclick: (e) => { e.stopPropagation(); openStyleRefPopover(refBtn); },
  }, h('span', { id: 'lbl-style-ref-cat' }, refCat ? refCat.name : '沿用当前'), !refCat && h('span', { className: 'style-ref-caret', 'aria-hidden': 'true' }, '▾'));
  const clearBtn = h('button', {
    type: 'button', id: 'btn-clear-style-ref', className: 'style-ref-clear', title: '取消沿用', 'aria-label': '取消沿用', hidden: !refCat,
    onclick: (e) => { e.stopPropagation(); closeFloatingMenu(fleetStore); setStyleRefCat(null); },
  }, '×');
  wrap.appendChild(h('div', { id: 'style-ref-slot', className: `style-ref-slot${refCat ? ' is-active' : ''}` }, refBtn, clearBtn));
}

function syncStylePreview() {
  const refCat = studioStore.styleRefCat;
  const preset = getStylePreset(studioStore.styleId);
  studioStore.styleId = preset.id;
  if ($('custom-style-wrap')) $('custom-style-wrap').hidden = Boolean(refCat) || preset.id !== 'custom';
  $('style-ref-slot')?.classList.toggle('is-active', Boolean(refCat));
  $('btn-style-ref-cat')?.classList.toggle('is-active', Boolean(refCat));
  if ($('lbl-style-ref-cat')) $('lbl-style-ref-cat').textContent = refCat ? refCat.name : '沿用当前';
  if ($('btn-clear-style-ref')) $('btn-clear-style-ref').hidden = !refCat;
  const refresh = () => { syncStageChromePanel(stageDeps); redrawStageImmediatePanel(stageDeps); };
  refresh();
  if (refCat) {
    const expectedKey = styleRefCacheKey(refCat);
    studioStore.ensureStyleRefCatLoaded(refCat).then(() => {
      if (studioStore.styleRefCat && styleRefCacheKey(studioStore.styleRefCat) === expectedKey) refresh();
    });
  } else {
    studioStore.ensureStyleDemoLoaded(preset.id).then(() => {
      if (!studioStore.styleRefCat && getStylePreset(studioStore.styleId).id === preset.id) refresh();
    });
  }
}

export const pickLockedReferenceFrames = (batchIndex = studioStore.activeBatch) => (
  selectLockedFramesForBatch(batchIndex, (key) => studioStore.getCellByKey(key)?.img || null)
);

export const buildCurrentReferenceDataUrl = async (forBatchIndex = studioStore.activeBatch, { singleMode = false, cellKey = '' } = {}) => {
  const isSingle = Boolean(singleMode || studioStore.createMode === 'single');
  const effBatch = isSingle ? 0 : forBatchIndex;
  const isEditingLocked = isSingle ? false : Boolean(studioStore.editingCat);
  const lockedFrames = isSingle ? [] : pickLockedReferenceFrames(effBatch);
  const needSplitRef = !((effBatch > 0 || isEditingLocked) && lockedFrames.length >= 1) && !studioStore.styleRefCat;
  const effProp = getProportionPreset(studioStore.proportionId).id;
  const [demoImg, proportionImg, swatchImg] = await Promise.all([
    studioStore.ensureDemoThumbLoaded(studioStore.styleId),
    needSplitRef ? studioStore.ensureProportionDemoLoaded(effProp) : Promise.resolve(null),
    needSplitRef ? studioStore.ensureStyleSwatchLoaded(studioStore.styleId) : Promise.resolve(null),
  ]);
  const mirrorGuideFrames = effBatch === 6
    ? ['walk_right_0', 'walk_right_1', 'walk_right_2', 'walk_right_3', 'walk_right_4', 'walk_right_5', 'walk_right_6', 'walk_right_7']
      .map((k) => studioStore.cells[POSE_INDEX_BY_KEY[k]]?.img || null)
    : [];
  return composeReferencePngDataUrl({
    batchIndex: effBatch, cellKey, proportionId: effProp, proportionImg,
    styleRefCat: studioStore.styleRefCat, demoImg, swatchImg,
    userPhotos: studioStore.refPhotos, userPhotoImg: studioStore.refPhotos[0]?.img || null,
    lockedFrames, mirrorGuideFrames, isEditingLocked,
  });
};

async function downloadBatchReferencePng(forBatchIndex = studioStore.activeBatch, { singleMode = false } = {}) {
  const isSingle = Boolean(singleMode || studioStore.createMode === 'single');
  const effBatch = isSingle ? 0 : forBatchIndex;
  const meta = BATCH_META[effBatch] || BATCH_META[0];
  const dataUrl = await buildCurrentReferenceDataUrl(effBatch, { singleMode: isSingle });
  const name = ($('inp-cat-name').value.trim() || '猫咪').replace(/[\\/:*?"<>|]/g, '');
  const isLocked = !isSingle && (effBatch > 0 || Boolean(studioStore.editingCat)) && hasLockedCatRef(studioStore);
  const a = h('a', { href: dataUrl, download: `${name}-${isLocked ? `角色锁定图-${meta.shortTitle}` : `${meta.shortTitle}参考图`}.png` });
  document.body.appendChild(a);
  a.click();
  a.remove();
  showToast('参考图已开始下载，发给生图工具时请一并附上');
}

async function openCatInRefiner(pack, variant) {
  const isSingle = isSingleImageVariant(variant);
  studioStore.editingCat = {
    packId: pack.id, packName: pack.name || '我的猫咪', variantId: variant.id,
    name: variant.name || '猫咪', isTemplate: Boolean(pack.isTemplate), isSingleImage: isSingle,
  };
  studioStore.eraserActive = false;
  studioStore.cellUndoMap.clear();
  switchTab('create');
  if (studioStore.styleRefCat?.packId === pack.id && studioStore.styleRefCat?.variantId === variant.id) setStyleRefCat(null, false);
  $('inp-cat-name').value = variant.name || '';
  if (/^#[0-9a-fA-F]{6}$/.test(variant.color || '')) {
    $('inp-cat-color').value = variant.color;
    studioStore.colorTouched = true;
  }
  $('editing-banner').hidden = false;
  $('editing-label').textContent = `正在编辑：${variant.name}`;

  if (isSingle) {
    await Promise.all(POSE_SLOTS.map((slot) => setCellDataUrlPanel(studioDeps, slot.index, '')));
    studioStore.lastNormalizedSig = '';
    studioStore.selectedCell = -1;
    $('cell-refiner').hidden = true;
  }
  studioStore.singleCat = makeEmptyCell();
  setCreateMode(isSingle ? 'single' : 'batches');
  const statusId = isSingle ? 'single-status-msg' : 'batch-status-msg';
  setStatus(statusId, isSingle ? '正在载入该猫咪单图…' : '正在载入该猫咪已就位的核心与扩展动作…');

  try {
    const res = await workshopApi.getCatPoses(pack.id, variant.id);
    studioStore.walkWarning = res.walkWarning || '';
    const keyMap = extractKeyedPoseMap(res);
    if (/^#[0-9a-fA-F]{6}$/.test(res.color || '')) $('inp-cat-color').value = res.color;
    if (isSingle) {
      const singleUrl = toDataUrl(keyMap.idle_open || res.imageBase64 || res.dataUrl || variant.assetUrl || variant.thumbUrl || '');
      const rawAnchor = res.anchors?.idle_open || res.anchor || (res.footY ? { footY: res.footY, footL: res.footL, footR: res.footR } : null);
      const anchor = rawAnchor ? normalizeFootAnchor(rawAnchor, true) : null;
      if (singleUrl) {
        const img = await loadImage(singleUrl, true);
        const bounds = detectAlphaBounds(img);
        studioStore.singleCat = bounds.empty ? makeEmptyCell() : { rawDataUrl: singleUrl, dataUrl: singleUrl, img, bounds, anchor };
      }
      studioStore.previewMode = 'idle';
      syncAllPrompts(true);
      renderStudioStatePanel(studioDeps);
      redrawStageImmediatePanel(stageDeps);
      triggerStageBouncePanel(studioStore);
      setStatus(statusId, `已载入「${variant.name}」`, 'ok');
      return;
    }
    await Promise.all(POSE_SLOTS.map((slot) => (
      setCellDataUrlPanel(studioDeps, slot.index, keyMap[slot.key] || '', { anchor: extractRawAnchor(res?.anchors?.[slot.key]) })
    )));
    studioStore.lastNormalizedSig = computeFilledFramesSignature(studioStore);
    studioStore.activeBatch = [0, 1, 2].find((b) => countBatchFilled(studioStore, b) < getBatchSlots(b).length) ?? 0;
    studioStore.activeExtBatch = EXT_BATCHES.map((b) => b.index).find((b) => countBatchFilled(studioStore, b) > 0) ?? 3;
    buildExtPoseGridDomPanel(studioDeps);
    const firstFilled = studioStore.cells.findIndex((c) => Boolean(c.img));
    selectPoseCellPanel(studioDeps, firstFilled >= 0 ? firstFilled : 0, false);
    studioStore.previewMode = 'idle';
    syncAllPrompts(true);
    renderStudioStatePanel(studioDeps);
    triggerStageBouncePanel(studioStore);
    const [coreN, coreTotal, extN] = [countCoreFilled(studioStore), POSE_SLOTS.filter((s) => s.isCore).length, countExtFilled(studioStore)];
    setStatus(statusId, `已载入「${variant.name}」（核心 ${coreN}/${coreTotal}${extN ? ` · 扩展 ${extN} 格` : ''}），可随时补画核心批次或扩展动作`, 'ok');
  } catch (err) {
    setStatus(statusId, err.message, 'err');
  }
}

function resetStudioToNewCat() {
  studioStore.resetForNewCat();
  $('editing-banner').hidden = true;
  $('inp-cat-name').value = '';
  $('inp-cat-traits').value = '';
  $('inp-cat-color').value = '#5A6B5C';
  renderRefPhotoSlotPanel(refPhotoDeps);
  ['cell-refiner', 'batch-status-msg', 'batch-messy-card', 'single-status-msg', 'single-messy-card'].forEach((id) => { $(id).hidden = true; });
  buildCorePoseGridDomPanel(studioDeps);
  buildExtPoseGridDomPanel(studioDeps);
  renderProportionSeg();
  renderStyleChips();
  syncStylePreview();
  syncAllPrompts(true);
  setCreateMode('batches');
}

function setCreateMode(mode) {
  studioStore.createMode = mode === 'single' ? 'single' : 'batches';
  const isBatch = studioStore.createMode === 'batches';
  if (isBatch && studioStore.editingCat?.isSingleImage && !studioStore.cells[0]?.img) {
    const srcUrl = studioStore.singleCat.rawDataUrl || studioStore.singleCat.dataUrl;
    if (srcUrl && studioStore.singleCat.img) {
      Object.assign(studioStore.cells[0], {
        rawDataUrl: srcUrl, dataUrl: studioStore.singleCat.dataUrl || srcUrl,
        img: studioStore.singleCat.img, bounds: studioStore.singleCat.bounds, anchor: studioStore.singleCat.anchor || null,
      });
      updatePoseCellDomPanel(studioDeps, 0);
      studioStore.activeBatch = 0;
      selectPoseCellPanel(studioDeps, 0, false);
      syncAllPrompts(true);
    } else if (srcUrl) {
      setCellDataUrlPanel(studioDeps, 0, srcUrl, { anchor: studioStore.singleCat.anchor || null }).then(() => {
        renderStudioStatePanel(studioDeps);
        redrawStageImmediatePanel(stageDeps);
      });
    }
  }
  $('btn-mode-batches').classList.toggle('is-active', isBatch);
  $('btn-mode-batches').setAttribute('aria-selected', String(isBatch));
  $('btn-mode-single').classList.toggle('is-active', !isBatch);
  $('btn-mode-single').setAttribute('aria-selected', String(!isBatch));
  $('pane-batches-left').hidden = !isBatch;
  $('pane-single-left').hidden = isBatch;
  $('poses-panel').hidden = !isBatch;
  renderStudioStatePanel(studioDeps);
  redrawStageImmediatePanel(stageDeps);
}

async function previewSingleCatDataUrl(rawDataUrl) {
  if (!rawDataUrl) return;
  $('single-messy-card').hidden = true;
  $('single-status-msg').hidden = true;
  $('single-loading').hidden = false;
  try {
    const res = await workshopApi.previewSingleCat(rawDataUrl);
    if (!res?.previewUrl) throw new Error('未能生成猫咪透明预览，请换一张纯色底全身图再试');
    const finalUrl = toDataUrl(res.previewUrl);
    if (!studioStore.colorTouched && /^#[0-9a-fA-F]{6}$/.test(res.dominantColor || '')) $('inp-cat-color').value = res.dominantColor;
    const img = await loadImage(finalUrl);
    const rawAnchor = res.anchor || (res.footY ? { footY: res.footY, footL: res.footL, footR: res.footR } : null);
    const anchor = rawAnchor ? normalizeFootAnchor(rawAnchor, true) : null;
    studioStore.singleCat = { rawDataUrl: finalUrl, dataUrl: finalUrl, img, bounds: detectAlphaBounds(img), anchor };
    if (!studioStore.colorTouched) $('inp-cat-color').value = sampleDominantCatColor(img, $('inp-cat-color').value);
    updateCommitBarAndStageHintPanel(studioDeps);
    triggerStageBouncePanel(studioStore);
  } catch (err) {
    if (err.code === 'messy_photo' || err.status === 422) $('single-messy-card').hidden = false;
    else setStatus('single-status-msg', err.message, 'err');
  } finally {
    $('single-loading').hidden = true;
  }
}

const handleSingleFile = async (file) => {
  if (!file) return;
  if (!isSupportedImageFile(file)) return void showToast(UNSUPPORTED_FILE_TOAST);
  try {
    await previewSingleCatDataUrl(await readFileAsDataURL(file, 2048));
  } catch (err) {
    const msg = err?.message || '读取图片失败，请换一张 JPG 或 PNG 图片再试';
    setStatus('single-status-msg', msg, 'err');
    showToast(msg);
  }
};

async function commitMainAction() {
  const name = $('inp-cat-name').value.trim() || (studioStore.editingCat?.name || '新猫咪');
  const color = $('inp-cat-color').value || '#5A6B5C';
  const btn = $('btn-commit-main');
  btn.disabled = true;
  btn.textContent = '正在同步到桌面…';
  try {
    const edit = studioStore.editingCat && !studioStore.editingCat.isTemplate ? studioStore.editingCat : null;
    const packBase = { packId: edit ? edit.packId : 'my-cats', packName: edit ? edit.packName : '我的猫咪' };
    if (studioStore.createMode === 'single') {
      const singleUrl = studioStore.singleCat.dataUrl || studioStore.singleCat.rawDataUrl;
      if (!singleUrl) return;
      await workshopApi.importSingleCat({ ...packBase, ...(edit ? { variantId: edit.variantId } : {}), name, color, imageBase64: singleUrl, activate: true });
    } else {
      let filledSlots = POSE_SLOTS.filter((s) => Boolean(getCellSourceUrl(studioStore.cells[s.index])));
      if (filledSlots.length < 1) return;
      if (studioStore.normalizingPromise || computeFilledFramesSignature(studioStore) !== studioStore.lastNormalizedSig) {
        btn.textContent = '正在复核统一动作大小…';
        await autoNormalizeFilledPosesPanel(studioDeps);
        btn.textContent = '正在同步到桌面…';
        filledSlots = POSE_SLOTS.filter((s) => Boolean(getCellSourceUrl(studioStore.cells[s.index])));
      }
      const frames = Object.fromEntries(filledSlots.map((s) => [s.key, getCellSourceUrl(studioStore.cells[s.index])]));
      await workshopApi.commitBatches({ ...packBase, variantId: edit ? edit.variantId : '', name, color, activate: true, replaceAllPoses: true, frames });
    }
    studioStore.eraserActive = false;
    studioStore.cellUndoMap.clear();
    await syncState();
    showToast(edit ? `已保存「${name}」并同步更新到桌面` : `「${name}」已跳上桌面陪伴你`);
    switchTab('gallery');
  } catch (err) {
    setStatus(studioStore.createMode === 'single' ? 'single-status-msg' : 'batch-status-msg', err.message, 'err');
  } finally {
    btn.disabled = false;
    updateCommitBarAndStageHintPanel(studioDeps);
  }
}

function bindDropzone(el, inputEl, onFile) {
  el.onclick = () => inputEl.click();
  el.onkeydown = (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); inputEl.click(); } };
  el.ondragover = (e) => { e.preventDefault(); el.classList.add('is-dragover'); };
  el.ondragleave = () => el.classList.remove('is-dragover');
  el.ondrop = (e) => {
    e.preventDefault();
    el.classList.remove('is-dragover');
    const allFiles = Array.from(e.dataTransfer?.files || []).filter(Boolean);
    const f = allFiles.find((x) => isSupportedImageFile(x));
    if (f) onFile(f);
    else if (allFiles.length > 0) showToast(UNSUPPORTED_FILE_TOAST);
  };
  inputEl.onchange = (e) => { const f = e.target.files?.[0]; e.target.value = ''; if (f) onFile(f); };
}

function bindPromptRelay({ copyBtn, copyLbl, copyDefault, getToast, messyBtn, toggleBtn, drawerId, txtId, countId, resetBtn, onEdit, onReset }) {
  $(copyBtn).onclick = async () => {
    const ok = await copyTextSafe($(txtId).value);
    if (ok) flashButtonLabel($(copyLbl), '已复制 ✓', copyDefault);
    showToast(ok ? getToast() : '复制未成功，请点开指令框手动复制');
  };
  $(messyBtn).onclick = () => $(copyBtn).click();
  $(toggleBtn).onclick = () => {
    const d = $(drawerId);
    d.hidden = !d.hidden;
    $(toggleBtn).textContent = d.hidden ? '查看/微调指令' : '收起指令';
  };
  $(txtId).oninput = () => {
    onEdit($(txtId).value);
    $(countId).textContent = `当前指令 ${$(txtId).value.length} 字`;
    $(resetBtn).hidden = false;
  };
  $(resetBtn).onclick = () => { onReset(); syncAllPrompts(false); };
}

export function initWorkshop() {
  fleetStore.reset();
  studioStore.clearAssetCaches();
  studioStore.resetForNewCat();
  studioStore.styleId = 'cartoon';
  initAppearancePanel(settingsDeps);
  $('lbl-single-drop-main').textContent = `拖入或按 ${KBD_PASTE} 粘贴单张全身图`;
  $('lbl-click-lock').textContent = IS_WIN ? '鼠标穿透锁定（Alt+Shift+W）' : '鼠标穿透锁定（⌥⇧W）';
  if ($('btn-update-download') && !$('btn-update-download').textContent) $('btn-update-download').textContent = '前往下载新版';
  if ($('btn-update-dismiss') && !$('btn-update-dismiss').textContent) $('btn-update-dismiss').textContent = '暂不提醒';

  renderRefPhotoSlotPanel(refPhotoDeps);
  renderProportionSeg();
  renderStyleChips();
  syncStylePreview();
  buildCorePoseGridDomPanel(studioDeps);
  buildExtPoseGridDomPanel(studioDeps);
  syncAllPrompts(true);
  renderStudioStatePanel(studioDeps);
  renderUpdateStatePanel(settingsDeps);
  startLiveStageLoopPanel(stageDeps);
  bindStageEventsPanel(stageDeps);

  document.querySelectorAll('[data-tab]').forEach((b) => { b.onclick = () => switchTab(b.dataset.tab); });
  $('btn-toggle-pet').onclick = () => patchSettings({ petHidden: !fleetStore.settings.petHidden });
  $('btn-goto-create').onclick = () => { resetStudioToNewCat(); switchTab('create'); };
  $('btn-restore-dahei').onclick = async () => { await workshopApi.restoreDahei(); await syncState(); showToast('已恢复默认「大黑」'); };
  $('btn-mode-batches').onclick = () => setCreateMode('batches');
  $('btn-mode-single').onclick = () => setCreateMode('single');
  $('btn-exit-edit').onclick = resetStudioToNewCat;
  ['inp-cat-traits', 'inp-custom-style'].forEach((id) => { $(id).oninput = () => syncAllPrompts(false); });
  $('inp-cat-color').oninput = () => { studioStore.colorTouched = true; };

  bindRefPhotoSlotPanel(refPhotoDeps);
  $('btn-download-ref').onclick = () => downloadBatchReferencePng(studioStore.activeBatch, { singleMode: false });
  $('btn-single-dl-ref').onclick = () => downloadBatchReferencePng(0, { singleMode: true });
  bindDropzone($('batch-dropzone'), $('inp-batch-image'), (f) => handleBatchFilePanel(studioDeps, f));
  bindDropzone($('single-dropzone'), $('inp-single-image'), handleSingleFile);

  bindPromptRelay({
    copyBtn: 'btn-copy-batch-prompt', copyLbl: 'lbl-copy-batch-prompt', copyDefault: '复制指令',
    getToast: () => `「${BATCH_META[studioStore.activeBatch]?.shortTitle || '本批'}」指令已复制`,
    messyBtn: 'btn-batch-messy-copy', toggleBtn: 'btn-toggle-batch-prompt',
    drawerId: 'batch-prompt-drawer', txtId: 'txt-batch-prompt', countId: 'batch-prompt-count', resetBtn: 'btn-reset-batch-prompt',
    onEdit: (v) => { studioStore.batchPromptEdited[studioStore.activeBatch] = true; studioStore.batchPromptDrafts[studioStore.activeBatch] = v; },
    onReset: () => { studioStore.batchPromptEdited[studioStore.activeBatch] = false; },
  });
  bindPromptRelay({
    copyBtn: 'btn-copy-single-prompt', copyLbl: 'lbl-copy-single-prompt', copyDefault: '复制指令',
    getToast: () => '单图指令已复制', messyBtn: 'btn-single-messy-copy', toggleBtn: 'btn-toggle-single-prompt',
    drawerId: 'single-prompt-drawer', txtId: 'txt-single-prompt', countId: 'single-prompt-count', resetBtn: 'btn-reset-single-prompt',
    onEdit: () => { studioStore.singlePromptEdited = true; },
    onReset: () => { studioStore.singlePromptEdited = false; },
  });

  $('btn-close-refiner').onclick = () => selectPoseCellPanel(studioDeps, -1, false);
  $('btn-cell-replace').onclick = () => $('inp-cell-replace').click();
  $('inp-cell-replace').onchange = (e) => {
    const f = e.target.files?.[0];
    e.target.value = '';
    if (f && studioStore.selectedCell >= 0) replaceSingleCellWithFilePanel(studioDeps, studioStore.selectedCell, f);
  };
  $('btn-cell-paste').onclick = async () => {
    if (studioStore.selectedCell < 0) return;
    try {
      if (navigator.clipboard?.read) {
        for (const it of await navigator.clipboard.read()) {
          const mime = it.types.find((t) => t.startsWith('image/'));
          if (mime) return await replaceSingleCellWithFilePanel(studioDeps, studioStore.selectedCell, new File([await it.getType(mime)], 'paste.png', { type: mime }));
        }
      }
    } catch { /* fallback to shortcut */ }
    studioStore.singleCellPasteArmedUntil = Date.now() + 15000;
    setStatus('refiner-status', `请直接按 ${KBD_PASTE}，将剪贴板单张图贴入「${POSE_SLOTS[studioStore.selectedCell].full}」`, 'ok');
  };
  if ($('btn-cell-flip')) $('btn-cell-flip').onclick = () => flipSelectedCellPanel(studioDeps);
  if ($('btn-cell-erase-bg')) $('btn-cell-erase-bg').onclick = () => toggleCellEraserModePanel(studioDeps);
  if ($('btn-cell-undo')) $('btn-cell-undo').onclick = () => undoSelectedCellPanel(studioDeps);
  if ($('cell-refiner-canvas')) {
    $('cell-refiner-canvas').onclick = (e) => {
      const cell = studioStore.cells[studioStore.selectedCell];
      if (!cell?.img || !studioStore.eraserActive) return;
      const cv = $('cell-refiner-canvas');
      const [w, h] = [cell.img.naturalWidth || cell.img.width || 192, cell.img.naturalHeight || cell.img.height || 208];
      const rect = cv.getBoundingClientRect();
      const rx = rect.width > 0 && e.clientX !== undefined ? (e.clientX - rect.left) / rect.width : (e.offsetX ?? 0) / Math.max(1, cv.width);
      const ry = rect.height > 0 && e.clientY !== undefined ? (e.clientY - rect.top) / rect.height : (e.offsetY ?? 0) / Math.max(1, cv.height);
      eraseCellBgAtCanvasPointPanel(studioDeps, Math.max(0, Math.min(w - 1, Math.floor(rx * w))), Math.max(0, Math.min(h - 1, Math.floor(ry * h))));
    };
  }
  $('btn-cell-copy-prompt').onclick = async () => {
    if (studioStore.selectedCell < 0) return;
    const slotBatch = POSE_SLOTS[studioStore.selectedCell]?.batch ?? 0;
    const isEditingLocked = Boolean(studioStore.editingCat);
    const ok = await copyTextSafe(buildSingleCellPrompt({
      cellIndex: studioStore.selectedCell, proportionId: studioStore.proportionId, styleId: studioStore.styleId,
      customStyle: $('inp-custom-style').value, styleRefCat: studioStore.styleRefCat, traits: $('inp-cat-traits').value,
      hasPhoto: studioStore.refPhotos.length > 0, hasLockedRef: hasLockedCatRef(studioStore) && (slotBatch > 0 || isEditingLocked),
      isEditingLocked, refPhotos: studioStore.refPhotos,
    }));
    if (ok) flashButtonLabel($('btn-cell-copy-prompt'), '已复制 ✓', '复制单格指令');
    showToast(ok ? `已复制「${POSE_SLOTS[studioStore.selectedCell].full}」单格指令` : '复制未成功');
  };
  $('btn-cell-clear').onclick = async () => {
    if (studioStore.selectedCell >= 0) {
      studioStore.clearCellUndo(studioStore.selectedCell);
      studioStore.eraserActive = false;
      await setCellDataUrlPanel(studioDeps, studioStore.selectedCell, '');
      if (countTotalFilled(studioStore) < 1) { studioStore.lastNormalizedSig = ''; studioStore.walkWarning = ''; }
      renderStudioStatePanel(studioDeps);
      redrawStageImmediatePanel(stageDeps);
      setStatus('refiner-status', '已清空当前动作格');
    }
  };
  $('btn-commit-main').onclick = commitMainAction;

  window.addEventListener('paste', (e) => {
    const files = extractClipboardImageFiles(e.clipboardData);
    if (files.length === 0) return;
    e.preventDefault();
    if (document.activeElement === $('ref-dropzone') || $('ref-photo-slot')?.contains(document.activeElement)) return handleRefPhotoFiles(files);
    if ($('panel-create').hidden) switchTab('create');
    if (studioStore.createMode === 'batches' && studioStore.selectedCell >= 0 && (Date.now() < studioStore.singleCellPasteArmedUntil || $('cell-refiner').contains(document.activeElement))) {
      studioStore.singleCellPasteArmedUntil = 0;
      return replaceSingleCellWithFilePanel(studioDeps, studioStore.selectedCell, files[0]);
    }
    return studioStore.createMode === 'single' ? handleSingleFile(files[0]) : handleBatchFilePanel(studioDeps, files[0]);
  });

  bindSettingsEventsPanel(settingsDeps);
  document.addEventListener('click', (e) => { if (fleetStore.menuEl && !fleetStore.menuEl.contains(e.target)) closeFloatingMenu(fleetStore); });
  document.addEventListener('keydown', (e) => { if (e.key === 'Escape') closeFloatingMenu(fleetStore); });
  const initHash = location.hash.replace(/^#/, '');
  if (['gallery', 'create', 'settings'].includes(initHash)) switchTab(initHash);
  syncState();
  const pollTimer = setInterval(syncState, 5000);
  pollTimer?.unref?.();
}

if (typeof document !== 'undefined' && document.getElementById('live-cat-canvas')) {
  initWorkshop();
}
