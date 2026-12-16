// MeowPet 猫咪工坊主入口：状态容器、多猫画廊/工作台/试播舞台/代理联动/设置面板装配与导出契约

import {
  DEFAULT_PROPORTION_ID,
  PROPORTION_PRESETS,
  getProportionPreset,
  STYLE_PRESETS,
  getStylePreset,
  BATCH_META,
  POSE_SLOTS,
  POSE_INDEX_BY_KEY,
  PREVIEW_MODES,
  selectLockedFramesForBatch,
  buildBatchPrompt,
  buildSingleCellPrompt,
  buildSinglePosePrompt,
  composeReferencePngDataUrl,
  h,
  toDataUrl,
  extractPoseUrl,
  isSupportedImageFile,
  loadImage,
  readFileAsDataURL,
  detectAlphaBounds,
  copyTextSafe,
  sampleDominantCatColor,
  translateFriendlyError,
} from './prompt-kit.js';
import {
  normalizeActiveCats,
  closeFloatingMenu,
  renderGalleryPanel,
} from './gallery-panel.js';
import { refreshAgentsStatusPanel } from './agents-panel.js';
import {
  probeFootContact,
  getCachedFootContact,
  computeSpriteBox,
  drawContactShadow,
  drawStageCat,
  detectWalkGaitCollapse,
} from './stage-probe.js';
import {
  YARN_STAGE_DURATIONS,
  styleRefCacheKey,
  getCellByKeyFromState,
  hasStageUserCatFromState,
  isPreviewModeUploadedPanel,
  ensureStyleRefCatLoadedPanel,
  ensureProportionDemoLoadedPanel,
  ensureStyleSwatchLoadedPanel,
  ensureStyleDemoLoadedPanel,
  ensureDemoThumbLoadedPanel,
  getActiveStyleDemoImg,
  triggerStageBouncePanel,
  pickStageSpritePanel,
  renderStageFramePanel,
  redrawStageImmediatePanel,
  startLiveStageLoopPanel,
} from './stage-panel.js';
import {
  initAppearancePanel,
  renderSettingsPanel,
  renderUpdateStatePanel,
  checkAppUpdatePanel,
  openAppUpdateDownloadPanel,
  dismissAppUpdatePanel,
  bindSettingsEventsPanel,
} from './settings-panel.js';
import {
  renderRefPhotoSlotPanel,
  setRefPhotoTagPanel,
  removeRefPhotoAtPanel,
  clearAllRefPhotosPanel,
  handleRefPhotoFilesPanel,
  bindRefPhotoSlotPanel,
} from './ref-photo-panel.js';
import {
  getCellSourceUrl,
  getBatchSlots,
  countBatchFilled,
  countCoreFilled,
  countExtFilled,
  countTotalFilled,
  hasLockedCatRef,
  computeFilledFramesSignature,
  updatePoseCellDomPanel,
  setCellDataUrlPanel,
  buildCorePoseGridDomPanel,
  buildExtPoseGridDomPanel,
  selectPoseCellPanel,
  updateCommitBarAndStageHintPanel,
  renderStudioStatePanel,
  autoNormalizeFilledPosesPanel,
  handleBatchFilePanel,
  replaceSingleCellWithFilePanel,
} from './studio-panel.js';

export {
  normalizeActiveCats,
  probeFootContact,
  getCachedFootContact,
  YARN_STAGE_DURATIONS,
  computeSpriteBox,
  drawContactShadow,
  drawStageCat,
  detectWalkGaitCollapse,
};

const $ = (id) => document.getElementById(id);
const IS_WIN = typeof navigator !== 'undefined' && /win/i.test(navigator.platform || navigator.userAgent || '');
const KBD_PASTE = IS_WIN ? 'Ctrl+V' : '⌘V';
const UNSUPPORTED_FILE_TOAST = '请选择 PNG、JPG、WebP 或 GIF 等常见图片文件';
const EXT_BATCHES = BATCH_META.filter((b) => !b.isCore);
const SVG_NS = 'http://www.w3.org/2000/svg';
const makeEmptyCell = () => ({ rawDataUrl: '', dataUrl: '', img: null, bounds: null });

export function extractClipboardImageFiles(clipboardData) {
  if (!clipboardData) return [];
  const directFiles = Array.from(clipboardData.files || []).filter((f) => isSupportedImageFile(f));
  if (directFiles.length > 0) return directFiles;
  const fromItems = [];
  for (const item of Array.from(clipboardData.items || [])) {
    if (!item || item.kind !== 'file' || typeof item.getAsFile !== 'function') continue;
    const f = item.getAsFile();
    if (f && (isSupportedImageFile(f) || String(item.type || '').toLowerCase().startsWith('image/'))) {
      fromItems.push(f);
    }
  }
  return fromItems;
}

function svgH(tag, attrs = {}, ...children) {
  const el = typeof document.createElementNS === 'function'
    ? document.createElementNS(SVG_NS, tag)
    : document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (v !== null && v !== undefined && v !== false) el.setAttribute(k, String(v));
  }
  for (const ch of children) {
    if (ch !== null && ch !== undefined && ch !== false) el.appendChild(ch);
  }
  return el;
}

function buildProportionIcon(proportionId) {
  if (proportionId === 'chibi') {
    return svgH('svg', { class: 'proportion-icon', width: '14', height: '14', viewBox: '0 0 16 16', 'aria-hidden': 'true' },
      svgH('path', {
        fill: 'currentColor',
        d: 'M3.4 5.5L2.9 1.7L6.2 3.4A4.9 4.0 0 0 1 9.8 3.4L13.1 1.7L12.6 5.5A4.8 4.0 0 0 1 10.8 9.2C11.4 10.0 11.6 11.3 11.4 12.6C11.1 13.8 9.8 14.5 8 14.5C6.2 14.5 4.9 13.8 4.6 12.6C4.4 11.3 4.6 10.0 5.2 9.2A4.8 4.0 0 0 1 3.4 5.5Z',
      })
    );
  }
  if (proportionId === 'natural') {
    return svgH('svg', { class: 'proportion-icon', width: '14', height: '14', viewBox: '0 0 16 16', 'aria-hidden': 'true' },
      svgH('path', {
        fill: 'currentColor',
        d: 'M5.3 4.3L4.9 1.6L7.0 3.0A3.1 2.7 0 0 1 9.0 3.0L11.1 1.6L10.7 4.3A3.0 2.7 0 0 1 9.8 6.9C10.9 7.8 11.4 9.8 11.2 12.2C11.1 13.7 9.8 14.5 8 14.5C6.2 14.5 4.9 13.7 4.8 12.2C4.6 9.8 5.1 7.8 6.2 6.9A3.0 2.7 0 0 1 5.3 4.3Z',
      })
    );
  }
  return svgH('svg', { class: 'proportion-icon', width: '14', height: '14', viewBox: '0 0 16 16', 'aria-hidden': 'true' },
    svgH('path', {
      fill: 'currentColor',
      d: 'M4.5 5.0L4.0 1.8L6.7 3.3A3.9 3.3 0 0 1 9.3 3.3L12.0 1.8L11.5 5.0A3.8 3.3 0 0 1 10.5 8.1C11.6 8.9 12.1 10.4 12.1 12.1C12.1 13.7 10.5 14.5 8 14.5C5.5 14.5 3.9 13.7 3.9 12.1C3.9 10.4 4.4 8.9 5.5 8.1A3.8 3.3 0 0 1 4.5 5.0Z',
    })
  );
}

export const state = {
  packs: [], settings: {}, version: '2.0.0', update: null, checkingUpdate: false, syncSeq: 0, menuEl: null,
  agentsLoaded: false, agentsLoading: false, agentUniversalSnippet: '', agentHonestBoundary: '', testingAttention: false,
  createMode: 'batches', editingCat: null,
  proportionId: DEFAULT_PROPORTION_ID, proportionDemoImgs: {},
  styleId: 'cartoon', colorTouched: false,
  styleRefCat: null, styleRefCatImgs: {}, styleDemoImgs: {}, styleSwatchImgs: {},
  refPhotos: [], activeRefPhotoIndex: 0, refTagBarOpen: false, refPhotoSeq: 0,
  refPhotoUrl: '', refPhotoImg: null, demoThumbImg: null,
  activeBatch: 0, activeExtBatch: 3,
  batchPromptEdited: Array(BATCH_META.length).fill(false),
  batchPromptDrafts: Array(BATCH_META.length).fill(''),
  singlePromptEdited: false,
  cells: Array.from({ length: POSE_SLOTS.length }, makeEmptyCell),
  selectedCell: -1, singleCellPasteArmedUntil: 0,
  normalizingPoses: false, normalizingPromise: null, lastNormalizedSig: '',
  stagePointer: { active: false, x: 130, y: 88 },
  singleCat: makeEmptyCell(),
  previewMode: 'idle', stageRaf: 0, bounceAt: 0, blinkNextAt: 0, blinkUntil: 0, hearts: [],
  toastTimer: 0,
};

async function api(path, options = {}) {
  let res;
  try {
    res = await fetch(path, { headers: options.body ? { 'Content-Type': 'application/json' } : undefined, ...options });
  } catch (err) {
    throw Object.assign(new Error(translateFriendlyError(err?.message || 'networkerror', 0)), { status: 0 });
  }
  const data = await res.json().catch(() => ({ ok: false, error: `HTTP ${res.status}` }));
  if (!res.ok || data.ok === false) {
    const rawErr = data.error || data.message || `HTTP ${res.status}`;
    const msg = translateFriendlyError(rawErr, res.status);
    throw Object.assign(new Error(msg), { status: res.status, code: data.code || '', rawError: rawErr, data });
  }
  return data;
}
const postJson = (path, body = {}) => api(path, { method: 'POST', body: JSON.stringify(body) });

function showToast(text) {
  const el = $('toast');
  if (!el) return;
  el.textContent = text;
  el.hidden = false;
  clearTimeout(state.toastTimer);
  state.toastTimer = setTimeout(() => { el.hidden = true; }, 2600);
  state.toastTimer?.unref?.();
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

export function extractKeyedPoseMap(res = {}) {
  const map = {};
  if (res.frames && typeof res.frames === 'object' && !Array.isArray(res.frames)) {
    for (const [k, v] of Object.entries(res.frames)) {
      const u = extractPoseUrl(v);
      if (u) map[k] = u;
    }
  }
  for (const arr of [res.poses, res.cells, res.items, res.slots, Array.isArray(res.frames) ? res.frames : null]) {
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
        const k = POSE_SLOTS[i]?.key, u = extractPoseUrl(raw);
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

export function isSingleImageVariant(variant) {
  if (!variant || typeof variant !== 'object') return false;
  return Boolean(variant.singleImage) || variant.layout === 'single-image' || (Number(variant.cols) === 1 && Number(variant.rows) === 1);
}

export const isPreviewModeUploaded = (modeId) => isPreviewModeUploadedPanel(state, modeId);

function syncStageChrome() {
  const hasUserCat = hasStageUserCatFromState(state);
  const preset = getStylePreset(state.styleId);
  const demoImg = getActiveStyleDemoImg(state, preset.id);
  const emptyEl = $('stage-empty-hint');
  if (emptyEl) {
    const hideEmpty = hasUserCat || Boolean(demoImg);
    if (emptyEl.hidden !== hideEmpty) emptyEl.hidden = hideEmpty;
  }
  const motionBar = $('stage-motion-bar');
  if (motionBar) {
    const hideMotion = !hasUserCat || state.createMode === 'single';
    if (motionBar.hidden !== hideMotion) motionBar.hidden = hideMotion;
    if (!hideMotion && motionBar.children) {
      for (const btn of motionBar.children) {
        const mid = btn.dataset?.mode || (typeof btn.getAttribute === 'function' ? btn.getAttribute('data-mode') : '');
        if (mid) btn.classList.toggle('is-unfilled', !isPreviewModeUploaded(mid));
      }
    }
  }
  const noteEl = $('stage-hint-note');
  if (noteEl) {
    const styleLabel = state.styleRefCat ? `沿用：${state.styleRefCat.name}` : preset.label;
    const nextNote = !hasUserCat ? `画风示范 · ${styleLabel}` : '';
    if (noteEl.textContent !== nextNote) noteEl.textContent = nextNote;
    noteEl.hidden = !nextNote;
  }
}

export function renderMotionPills() {
  const wrap = $('stage-motion-bar');
  if (!wrap) return;
  wrap.innerHTML = '';
  const checkUnfilled = state.createMode === 'batches' && hasStageUserCatFromState(state);
  PREVIEW_MODES.forEach((m) => {
    const unfilled = checkUnfilled && !isPreviewModeUploaded(m.id);
    const pill = h('button', {
      type: 'button',
      'data-mode': m.id,
      className: `motion-pill${state.previewMode === m.id ? ' is-active' : ''}${unfilled ? ' is-unfilled' : ''}`,
      onclick: () => {
        state.previewMode = m.id;
        renderMotionPills();
        syncStageChrome();
        triggerStageBouncePanel(state);
      },
    }, m.label);
    if (pill.dataset) pill.dataset.mode = m.id;
    wrap.appendChild(pill);
  });
  syncStageChrome();
}

const patchSettings = async (patch) => {
  try { await postJson('/api/settings', patch); await syncState(); }
  catch (err) { showToast(err.message); }
};

function switchTab(tab) {
  closeFloatingMenu(ctx);
  const valid = ['gallery', 'create', 'settings'].includes(tab) ? tab : 'gallery';
  document.querySelectorAll('[data-tab]').forEach((btn) => {
    const active = btn.dataset.tab === valid;
    btn.classList.toggle('is-active', active);
    btn.setAttribute('aria-selected', String(active));
  });
  ['gallery', 'create', 'settings'].forEach((id) => { $(`panel-${id}`).hidden = id !== valid; });
  if (valid === 'settings' && ($('fold-geek-lab')?.open || !state.agentsLoaded)) refreshAgentsStatusPanel(ctx);
  if (location.hash !== `#${valid}`) history.replaceState(null, '', `#${valid}`);
}

function syncAllPrompts(force = false) {
  const [catName, traits, customStyle, hasPhoto, locked, isEditingLocked] = [
    $('inp-cat-name').value,
    $('inp-cat-traits').value,
    $('inp-custom-style').value,
    state.refPhotos.length > 0 || Boolean(state.refPhotoUrl),
    hasLockedCatRef(state),
    Boolean(state.editingCat),
  ];
  const hasRightWalkMirror = countBatchFilled(state, 2) >= 4;
  for (let b = 0; b < BATCH_META.length; b++) {
    if (force || !state.batchPromptEdited[b]) {
      state.batchPromptDrafts[b] = buildBatchPrompt({
        batchIndex: b, catName, proportionId: state.proportionId, styleId: state.styleId,
        customStyle, styleRefCat: state.styleRefCat, traits, hasPhoto,
        hasLockedRef: locked, hasMirrorGuide: b === 6 && hasRightWalkMirror,
        isEditingLocked, refPhotos: state.refPhotos,
      });
      if (force) state.batchPromptEdited[b] = false;
    }
  }
  const curBatchText = state.batchPromptDrafts[state.activeBatch] || '';
  $('txt-batch-prompt').value = curBatchText;
  $('batch-prompt-count').textContent = `当前指令 ${curBatchText.length} 字`;
  $('btn-reset-batch-prompt').hidden = !state.batchPromptEdited[state.activeBatch];
  if (force || !state.singlePromptEdited) {
    const singleText = buildSinglePosePrompt({
      catName, proportionId: state.proportionId, styleId: state.styleId,
      customStyle, styleRefCat: state.styleRefCat, traits, hasPhoto, refPhotos: state.refPhotos,
    });
    $('txt-single-prompt').value = singleText;
    $('single-prompt-count').textContent = `当前指令 ${singleText.length} 字`;
    if (force) { state.singlePromptEdited = false; $('btn-reset-single-prompt').hidden = true; }
  }
}

const ctx = {
  $,
  state,
  isWin: IS_WIN,
  kbdPaste: KBD_PASTE,
  unsupportedFileToast: UNSUPPORTED_FILE_TOAST,
  agentActionLabels: { connect: '一键接入', repair: '更新位置', disconnect: '断开' },
  api,
  postJson,
  patchSettings,
  syncState: () => syncState(),
  switchTab,
  showToast,
  setStatus,
  flashButtonLabel,
  openDialog,
  syncAllPrompts,
  syncStageChrome,
  renderMotionPills,
  extractKeyedPoseMap,
  openCatInRefiner: (pack, v) => openCatInRefiner(pack, v),
  resetStudioToNewCat: () => resetStudioToNewCat(),
  refreshAgentsStatus: () => refreshAgentsStatusPanel(ctx),
};

export async function syncState() {
  const seq = ++state.syncSeq;
  try {
    const data = await api('/api/state');
    if (seq < state.syncSeq) return;
    state.packs = Array.isArray(data.packs) ? data.packs : [];
    state.settings = data.settings || {};
    if (typeof data.version === 'string' && data.version.trim()) {
      state.version = data.version.trim().replace(/^[vV]/, '');
    } else if (typeof data.update?.currentVersion === 'string' && data.update.currentVersion.trim()) {
      state.version = data.update.currentVersion.trim().replace(/^[vV]/, '');
    }
    if ('update' in data && !state.checkingUpdate) {
      state.update = (data.update && typeof data.update === 'object') ? data.update : null;
    }
    $('live-dot').classList.add('is-online');

    const s = state.settings;
    const activeCats = normalizeActiveCats(s);
    const primaryCat = activeCats.find((c) => c.primary) || activeCats[0];
    const activePack = state.packs.find((p) => p.id === primaryCat?.packId) || state.packs[0];
    const activeVar = activePack?.variants?.find((v) => v.id === primaryCat?.variantId) || activePack?.variants?.[0];
    if (activeVar?.thumbUrl || activeVar?.assetUrl) {
      $('brand-avatar').src = activeVar.thumbUrl || activeVar.assetUrl;
    }
    $('btn-toggle-pet').textContent = s.petHidden ? '显示' : '隐藏';
    $('btn-toggle-pet').classList.toggle('is-active', Boolean(s.petHidden));

    if (!state.menuEl) renderGalleryPanel(ctx);
    reconcileStyleRefCatWithPacks();
    renderSettingsPanel(ctx);
    renderUpdateStatePanel(ctx);
  } catch {
    if (seq >= state.syncSeq) $('live-dot').classList.remove('is-online');
  }
}

export function listStyleRefCandidates() {
  const ordered = [...state.packs].sort((a, b) => {
    const aTpl = Boolean(a.isTemplate || a.id === 'dahei');
    const bTpl = Boolean(b.isTemplate || b.id === 'dahei');
    if (aTpl !== bTpl) return aTpl ? 1 : -1;
    return (a.id || '').localeCompare(b.id || '');
  });
  const out = [];
  for (const pack of ordered) {
    for (const v of pack.variants || []) {
      if (state.editingCat && state.editingCat.packId === pack.id && state.editingCat.variantId === v.id) continue;
      const thumbUrl = v.thumbUrl || v.assetUrl || '';
      if (!thumbUrl) continue;
      out.push({
        key: `${pack.id}/${v.id}`,
        packId: pack.id,
        variantId: v.id,
        name: v.name || v.id || '猫咪',
        thumbUrl,
        assetUrl: v.assetUrl || '',
        isTemplate: Boolean(pack.isTemplate || pack.id === 'dahei'),
        cols: Number(v.cols || 1),
        rows: Number(v.rows || 1),
        frameWidth: Number(v.frameWidth || 0),
        frameHeight: Number(v.frameHeight || 0),
        hasSeparateThumb: Boolean(v.thumbUrl && v.thumbUrl !== v.assetUrl),
      });
    }
  }
  const hasExplicitActive = Array.isArray(state.settings?.activeCats) && state.settings.activeCats.length > 0;
  const hasLegacyActive = Boolean(state.settings?.packId && state.settings?.variantId);
  const activeCats = (hasExplicitActive || hasLegacyActive) ? normalizeActiveCats(state.settings) : [];
  const primaryCat = activeCats.find((c) => c.primary) || activeCats[0];
  const primaryKey = primaryCat ? `${primaryCat.packId}/${primaryCat.variantId}` : '';
  const deskKeys = new Set(activeCats.map((c) => `${c.packId}/${c.variantId}`));
  out.sort((a, b) => {
    const aRank = a.key === primaryKey ? 2 : (deskKeys.has(a.key) ? 1 : 0);
    const bRank = b.key === primaryKey ? 2 : (deskKeys.has(b.key) ? 1 : 0);
    return bRank - aRank;
  });
  return out;
}

function reconcileStyleRefCatWithPacks() {
  if (!state.styleRefCat) return;
  const matched = listStyleRefCandidates().find((c) => c.key === state.styleRefCat.key);
  if (!matched) {
    state.styleRefCat = null;
    renderProportionSeg();
    renderStyleChips();
    syncStylePreview();
    syncAllPrompts(false);
    return;
  }
  if (matched.name !== state.styleRefCat.name || matched.thumbUrl !== state.styleRefCat.thumbUrl) {
    state.styleRefCat = matched;
    renderProportionSeg();
    syncStylePreview();
  }
}

export const ensureStyleRefCatLoaded = (refCat = state.styleRefCat) => ensureStyleRefCatLoadedPanel(state, refCat);
export const ensureProportionDemoLoaded = (proportionId = state.proportionId) => ensureProportionDemoLoadedPanel(state, proportionId);
export const ensureStyleSwatchLoaded = (styleId = state.styleId) => ensureStyleSwatchLoadedPanel(state, styleId);
export const ensureStyleDemoLoaded = (styleId = state.styleId) => ensureStyleDemoLoadedPanel(state, styleId);
export const ensureDemoThumbLoaded = (styleId = state.styleId) => ensureDemoThumbLoadedPanel(state, styleId);

export function setProportion(proportionId) {
  if (state.styleRefCat) return;
  const next = getProportionPreset(proportionId).id;
  state.proportionId = next;
  renderProportionSeg();
  syncAllPrompts(true);
  ensureProportionDemoLoaded(next);
}

export function renderProportionSeg() {
  const wrap = $('seg-proportion');
  const noteEl = $('proportion-lock-note');
  if (!wrap) return;
  wrap.innerHTML = '';
  const activeId = getProportionPreset(state.proportionId).id;
  state.proportionId = activeId;
  const lockedByRefCat = Boolean(state.styleRefCat);
  wrap.classList.toggle('is-locked', lockedByRefCat);
  wrap.setAttribute('aria-disabled', String(lockedByRefCat));

  for (const preset of PROPORTION_PRESETS) {
    const active = !lockedByRefCat && preset.id === activeId;
    wrap.appendChild(h('button', {
      type: 'button',
      id: `btn-proportion-${preset.id}`,
      'data-proportion': preset.id,
      className: `proportion-btn${active ? ' is-active' : ''}`,
      role: 'radio', 'aria-checked': String(active),
      disabled: lockedByRefCat,
      onclick: () => setProportion(preset.id),
    },
      buildProportionIcon(preset.id),
      h('span', {}, preset.label)
    ));
  }
  if (noteEl) {
    noteEl.textContent = lockedByRefCat ? `随「${state.styleRefCat.name}」比例` : '';
    noteEl.hidden = !lockedByRefCat;
  }
}

export function setStyleRefCat(candidate = null) {
  state.styleRefCat = candidate ? { ...candidate } : null;
  renderProportionSeg();
  renderStyleChips();
  syncStylePreview();
  syncAllPrompts(true);
}

function openStyleRefPopover(btnEl) {
  const alreadyOpen = state.menuEl?.id === 'style-ref-popover';
  closeFloatingMenu(ctx);
  if (alreadyOpen || !btnEl) return;

  btnEl.classList.add('is-open');
  btnEl.setAttribute('aria-expanded', 'true');
  const candidates = listStyleRefCandidates();
  const pop = h('div', { id: 'style-ref-popover', className: 'style-ref-popover', role: 'listbox', 'aria-label': '选择参考猫咪画风' });

  if (candidates.length === 0) {
    pop.appendChild(h('div', { className: 'style-ref-empty' }, '暂无可参考的猫咪'));
  } else {
    for (const c of candidates) {
      const checked = Boolean(state.styleRefCat && state.styleRefCat.key === c.key);
      pop.appendChild(h('button', {
        type: 'button',
        className: `style-ref-opt${checked ? ' is-checked' : ''}`,
        role: 'option', 'aria-selected': String(checked),
        'data-ref-cat-key': c.key,
        onclick: (e) => {
          e.stopPropagation();
          closeFloatingMenu(ctx);
          setStyleRefCat(checked ? null : c);
        },
      },
        h('span', { className: 'style-ref-check', 'aria-hidden': 'true' }, checked ? '✓' : ''),
        h('span', { className: 'style-ref-thumb' }, h('img', { src: c.thumbUrl, alt: '' })),
        h('span', { className: 'style-ref-name' }, c.name),
        c.isTemplate && h('span', { className: 'style-ref-kind' }, '内置')
      ));
    }
  }
  document.body.appendChild(pop);
  state.menuEl = pop;
  const r = btnEl.getBoundingClientRect();
  const pw = pop.offsetWidth || 226;
  const ph = Math.min(272, Math.max(48, candidates.length * 40 + 12));
  pop.style.left = `${Math.min(window.innerWidth - pw - 12, Math.max(12, r.right - pw))}px`;
  pop.style.top = `${r.bottom + ph + 12 <= window.innerHeight ? r.bottom + 6 : Math.max(12, r.top - ph - 6)}px`;
}

function renderStyleChips() {
  const wrap = $('style-chips');
  if (!wrap) return;
  wrap.innerHTML = '';
  const activeId = getStylePreset(state.styleId).id;
  state.styleId = activeId;
  for (const preset of STYLE_PRESETS) {
    const active = !state.styleRefCat && preset.id === activeId;
    wrap.appendChild(h('button', {
      type: 'button',
      'data-style-id': preset.id,
      className: `style-chip${active ? ' is-active' : ''}`,
      role: 'radio', 'aria-checked': String(active),
      title: `${preset.label} · ${preset.tag}`,
      onclick: () => {
        closeFloatingMenu(ctx);
        const hadRefCat = Boolean(state.styleRefCat);
        state.styleRefCat = null;
        state.styleId = preset.id;
        if (hadRefCat) renderProportionSeg();
        renderStyleChips();
        syncStylePreview();
        syncAllPrompts(true);
        if (preset.id === 'custom') $('inp-custom-style')?.focus();
      },
    }, preset.label));
  }
  const refCat = state.styleRefCat;
  const refBtn = h('button', {
    type: 'button',
    id: 'btn-style-ref-cat',
    className: `style-chip style-ref-btn${refCat ? ' is-active' : ''}`,
    'aria-haspopup': 'listbox', 'aria-expanded': 'false',
    title: refCat ? `沿用「${refCat.name}」画风与比例` : '沿用当前猫咪画风',
    onclick: (e) => { e.stopPropagation(); openStyleRefPopover(refBtn); },
  },
    h('span', { id: 'lbl-style-ref-cat' }, refCat ? refCat.name : '沿用当前'),
    !refCat && h('span', { className: 'style-ref-caret', 'aria-hidden': 'true' }, '▾')
  );
  const clearBtn = h('button', {
    type: 'button',
    id: 'btn-clear-style-ref',
    className: 'style-ref-clear',
    title: '取消沿用', 'aria-label': '取消沿用',
    hidden: !refCat,
    onclick: (e) => { e.stopPropagation(); closeFloatingMenu(ctx); setStyleRefCat(null); },
  }, '×');
  wrap.appendChild(h('div', { id: 'style-ref-slot', className: `style-ref-slot${refCat ? ' is-active' : ''}` }, refBtn, clearBtn));
}

export function syncStylePreview() {
  const refCat = state.styleRefCat;
  const preset = getStylePreset(state.styleId);
  state.styleId = preset.id;
  const [refSlot, refBtn, refLbl, refClear] = [
    $('style-ref-slot'), $('btn-style-ref-cat'), $('lbl-style-ref-cat'), $('btn-clear-style-ref'),
  ];
  if (refCat) {
    if ($('custom-style-wrap')) $('custom-style-wrap').hidden = true;
    if (refSlot) refSlot.classList.add('is-active');
    if (refBtn) refBtn.classList.add('is-active');
    if (refLbl) refLbl.textContent = refCat.name;
    if (refClear) refClear.hidden = false;
    syncStageChrome();
    redrawStageImmediatePanel(ctx);
    const expectedKey = styleRefCacheKey(refCat);
    ensureStyleRefCatLoaded(refCat).then(() => {
      if (state.styleRefCat && styleRefCacheKey(state.styleRefCat) === expectedKey) {
        syncStageChrome();
        redrawStageImmediatePanel(ctx);
      }
    });
    return;
  }
  if ($('custom-style-wrap')) $('custom-style-wrap').hidden = preset.id !== 'custom';
  if (refSlot) refSlot.classList.remove('is-active');
  if (refBtn) refBtn.classList.remove('is-active');
  if (refLbl) refLbl.textContent = '沿用当前';
  if (refClear) refClear.hidden = true;
  syncStageChrome();
  redrawStageImmediatePanel(ctx);
  ensureStyleDemoLoaded(preset.id).then(() => {
    if (!state.styleRefCat && getStylePreset(state.styleId).id === preset.id) {
      syncStageChrome();
      redrawStageImmediatePanel(ctx);
    }
  });
}

export const renderRefPhotoSlot = () => renderRefPhotoSlotPanel(ctx);
export const setRefPhotoTag = (index, tag, opts) => setRefPhotoTagPanel(ctx, index, tag, opts);
export const removeRefPhotoAt = (index) => removeRefPhotoAtPanel(ctx, index);
export const clearAllRefPhotos = () => clearAllRefPhotosPanel(ctx);
export const handleRefPhotoFiles = (rawFiles) => handleRefPhotoFilesPanel(ctx, rawFiles);
export const autoNormalizeFilledPoses = () => autoNormalizeFilledPosesPanel(ctx);
export const pickStageSprite = (now, t, W = 260) => pickStageSpritePanel(state, now, t, W);
export const renderStageFrame = (canvasCtx, W, H, now, darkMq = null) => renderStageFramePanel(ctx, canvasCtx, W, H, now, darkMq);
export const renderUpdateState = () => renderUpdateStatePanel(ctx);
export const checkAppUpdate = () => checkAppUpdatePanel(ctx);
export const openAppUpdateDownload = () => openAppUpdateDownloadPanel(ctx);
export const dismissAppUpdate = () => dismissAppUpdatePanel(ctx);

export function pickLockedReferenceFrames(batchIndex = state.activeBatch) {
  return selectLockedFramesForBatch(batchIndex, (key) => getCellByKeyFromState(state, key)?.img || null);
}

export const buildCurrentReferenceDataUrl = async (forBatchIndex = state.activeBatch, { singleMode = false, cellKey = '' } = {}) => {
  const isSingle = Boolean(singleMode || state.createMode === 'single');
  const effBatch = isSingle ? 0 : forBatchIndex;
  const isEditingLocked = isSingle ? false : Boolean(state.editingCat);
  const lockedFrames = isSingle ? [] : pickLockedReferenceFrames(effBatch);
  const hasLocked = (effBatch > 0 || isEditingLocked) && lockedFrames.length >= 1;
  const effProp = getProportionPreset(state.proportionId).id;
  const needSplitRef = !hasLocked && !state.styleRefCat;
  const [demoImg, proportionImg, swatchImg] = await Promise.all([
    ensureDemoThumbLoaded(state.styleId),
    needSplitRef ? ensureProportionDemoLoaded(effProp) : Promise.resolve(null),
    needSplitRef ? ensureStyleSwatchLoaded(state.styleId) : Promise.resolve(null),
  ]);
  const mirrorGuideFrames = effBatch === 6
    ? ['walk_right_0', 'walk_right_1', 'walk_right_2', 'walk_right_3', 'walk_right_4', 'walk_right_5', 'walk_right_6', 'walk_right_7']
      .map((k) => state.cells[POSE_INDEX_BY_KEY[k]]?.img || null)
    : [];
  return composeReferencePngDataUrl({
    batchIndex: effBatch, cellKey, catName: $('inp-cat-name').value,
    proportionId: effProp, proportionImg, styleRefCat: state.styleRefCat, demoImg, swatchImg,
    userPhotos: state.refPhotos, userPhotoImg: state.refPhotos[0]?.img || state.refPhotoImg,
    lockedFrames, mirrorGuideFrames, isEditingLocked,
  });
};

async function downloadBatchReferencePng(forBatchIndex = state.activeBatch, { singleMode = false } = {}) {
  const isSingle = Boolean(singleMode || state.createMode === 'single');
  const effBatch = isSingle ? 0 : forBatchIndex;
  const meta = BATCH_META[effBatch] || BATCH_META[0];
  const dataUrl = await buildCurrentReferenceDataUrl(effBatch, { singleMode: isSingle });
  const name = ($('inp-cat-name').value.trim() || '猫咪').replace(/[\\/:*?"<>|]/g, '');
  const isLocked = !isSingle && (effBatch > 0 || Boolean(state.editingCat)) && hasLockedCatRef(state);
  const suffix = isLocked ? `角色锁定图-${meta.shortTitle}` : `${meta.shortTitle}参考图`;
  const a = h('a', { href: dataUrl, download: `${name}-${suffix}.png` });
  document.body.appendChild(a); a.click(); a.remove();
  showToast('参考图已开始下载，发给生图工具时请一并附上');
}

export async function openCatInRefiner(pack, variant) {
  const isSingle = isSingleImageVariant(variant);
  state.editingCat = {
    packId: pack.id, packName: pack.name || '我的猫咪', variantId: variant.id,
    name: variant.name || '猫咪', isTemplate: Boolean(pack.isTemplate), isSingleImage: isSingle,
  };
  switchTab('create');
  if (state.styleRefCat && state.styleRefCat.packId === pack.id && state.styleRefCat.variantId === variant.id) {
    state.styleRefCat = null;
    renderProportionSeg(); renderStyleChips(); syncStylePreview();
  }
  $('inp-cat-name').value = variant.name || '';
  if (variant.color && /^#[0-9a-fA-F]{6}$/.test(variant.color)) {
    $('inp-cat-color').value = variant.color; state.colorTouched = true;
  }
  $('editing-banner').hidden = false;
  $('editing-label').textContent = `正在编辑：${variant.name}`;

  if (isSingle) {
    await Promise.all(POSE_SLOTS.map((slot) => setCellDataUrlPanel(ctx, slot.index, '')));
    state.lastNormalizedSig = ''; state.selectedCell = -1;
    $('cell-refiner').hidden = true; state.singleCat = makeEmptyCell();
    setCreateMode('single');
    setStatus('single-status-msg', '正在载入该猫咪单图…');
    try {
      const res = await api(`/api/workshop/cat-poses?packId=${encodeURIComponent(pack.id)}&variantId=${encodeURIComponent(variant.id)}`);
      const keyMap = extractKeyedPoseMap(res);
      if (res.color && /^#[0-9a-fA-F]{6}$/.test(res.color)) $('inp-cat-color').value = res.color;
      const singleUrl = toDataUrl(keyMap.idle_open || res.imageBase64 || res.dataUrl || variant.assetUrl || variant.thumbUrl || '');
      if (singleUrl) {
        const img = await loadImage(singleUrl, true), bounds = detectAlphaBounds(img);
        state.singleCat = bounds.empty ? makeEmptyCell() : { rawDataUrl: singleUrl, dataUrl: singleUrl, img, bounds };
      }
      state.previewMode = 'idle';
      syncAllPrompts(true); renderStudioStatePanel(ctx); redrawStageImmediatePanel(ctx); triggerStageBouncePanel(state);
      setStatus('single-status-msg', `已载入「${variant.name}」`, 'ok');
    } catch (err) { setStatus('single-status-msg', err.message, 'err'); }
    return;
  }

  state.singleCat = makeEmptyCell();
  setCreateMode('batches');
  setStatus('batch-status-msg', '正在载入该猫咪已就位的核心与扩展动作…');
  try {
    const res = await api(`/api/workshop/cat-poses?packId=${encodeURIComponent(pack.id)}&variantId=${encodeURIComponent(variant.id)}`);
    const keyMap = extractKeyedPoseMap(res);
    if (res.color && /^#[0-9a-fA-F]{6}$/.test(res.color)) $('inp-cat-color').value = res.color;
    await Promise.all(POSE_SLOTS.map((slot) => setCellDataUrlPanel(ctx, slot.index, keyMap[slot.key] || '')));
    state.lastNormalizedSig = computeFilledFramesSignature(state);
    state.activeBatch = [0, 1, 2].find((b) => countBatchFilled(state, b) < getBatchSlots(b).length) ?? 0;
    state.activeExtBatch = EXT_BATCHES.map((b) => b.index).find((b) => countBatchFilled(state, b) > 0) ?? 3;
    buildExtPoseGridDomPanel(ctx);
    const firstFilled = state.cells.findIndex((c) => Boolean(c.img));
    selectPoseCellPanel(ctx, firstFilled >= 0 ? firstFilled : 0, false);
    state.previewMode = 'idle';
    syncAllPrompts(true); renderStudioStatePanel(ctx); triggerStageBouncePanel(state);
    const [coreN, coreTotal, extN] = [countCoreFilled(state), POSE_SLOTS.filter((s) => s.isCore).length, countExtFilled(state)];
    setStatus('batch-status-msg', `已载入「${variant.name}」（核心 ${coreN}/${coreTotal}${extN ? ` · 扩展 ${extN} 格` : ''}），可随时补画核心批次或扩展动作`, 'ok');
  } catch (err) { setStatus('batch-status-msg', err.message, 'err'); }
}

function resetStudioToNewCat() {
  state.editingCat = null; $('editing-banner').hidden = true;
  state.styleRefCat = null; state.proportionId = DEFAULT_PROPORTION_ID;
  $('inp-cat-name').value = ''; $('inp-cat-traits').value = ''; $('inp-cat-color').value = '#5A6B5C';
  state.colorTouched = false;
  state.refPhotos = []; state.activeRefPhotoIndex = 0; state.refTagBarOpen = false;
  renderRefPhotoSlot();
  state.cells = Array.from({ length: POSE_SLOTS.length }, makeEmptyCell);
  state.singleCat = makeEmptyCell();
  state.lastNormalizedSig = ''; state.selectedCell = -1; state.activeBatch = 0; state.activeExtBatch = 3;
  state.batchPromptEdited = Array(BATCH_META.length).fill(false);
  state.singlePromptEdited = false;
  $('cell-refiner').hidden = true; $('batch-status-msg').hidden = true; $('batch-messy-card').hidden = true;
  $('single-status-msg').hidden = true; $('single-messy-card').hidden = true;
  buildCorePoseGridDomPanel(ctx); buildExtPoseGridDomPanel(ctx);
  renderProportionSeg(); renderStyleChips(); syncStylePreview(); syncAllPrompts(true); renderStudioStatePanel(ctx);
}

export function setCreateMode(mode) {
  state.createMode = mode === 'single' ? 'single' : 'batches';
  const isBatch = state.createMode === 'batches';
  if (isBatch && state.editingCat?.isSingleImage && !state.cells[0]?.img) {
    const srcUrl = state.singleCat.rawDataUrl || state.singleCat.dataUrl;
    if (srcUrl && state.singleCat.img) {
      Object.assign(state.cells[0], {
        rawDataUrl: srcUrl, dataUrl: state.singleCat.dataUrl || srcUrl,
        img: state.singleCat.img, bounds: state.singleCat.bounds,
      });
      updatePoseCellDomPanel(ctx, 0);
      state.activeBatch = 0;
      selectPoseCellPanel(ctx, 0, false);
      syncAllPrompts(true);
    } else if (srcUrl) {
      setCellDataUrlPanel(ctx, 0, srcUrl).then(() => { renderStudioStatePanel(ctx); redrawStageImmediatePanel(ctx); });
    }
  }
  $('btn-mode-batches').classList.toggle('is-active', isBatch); $('btn-mode-batches').setAttribute('aria-selected', String(isBatch));
  $('btn-mode-single').classList.toggle('is-active', !isBatch); $('btn-mode-single').setAttribute('aria-selected', String(!isBatch));
  $('pane-batches-left').hidden = !isBatch; $('pane-single-left').hidden = isBatch; $('poses-panel').hidden = !isBatch;
  renderStudioStatePanel(ctx);
  redrawStageImmediatePanel(ctx);
}

export async function previewSingleCatDataUrl(rawDataUrl) {
  if (!rawDataUrl) return;
  $('single-messy-card').hidden = true; $('single-status-msg').hidden = true; $('single-loading').hidden = false;
  try {
    const res = await postJson('/api/workshop/preview-cat', { imageBase64: rawDataUrl });
    const finalUrl = toDataUrl(res.previewUrl || res.dataUrl || res.previewBase64 || res.imageBase64 || res.pngBase64 || rawDataUrl);
    const autoColor = res.dominantColor || res.suggestedColor;
    if (!state.colorTouched && autoColor && /^#[0-9a-fA-F]{6}$/.test(autoColor)) $('inp-cat-color').value = autoColor;
    const img = await loadImage(finalUrl);
    state.singleCat = { rawDataUrl: finalUrl, dataUrl: finalUrl, img, bounds: detectAlphaBounds(img) };
    if (!state.colorTouched) $('inp-cat-color').value = sampleDominantCatColor(img, $('inp-cat-color').value);
    updateCommitBarAndStageHintPanel(ctx); triggerStageBouncePanel(state);
  } catch (err) {
    if (err.code === 'messy_photo' || err.status === 422) $('single-messy-card').hidden = false;
    else setStatus('single-status-msg', err.message, 'err');
  } finally { $('single-loading').hidden = true; }
}

const handleSingleFile = async (file) => {
  if (!file) return;
  if (!isSupportedImageFile(file)) { showToast(UNSUPPORTED_FILE_TOAST); return; }
  try { await previewSingleCatDataUrl(await readFileAsDataURL(file, 2048)); }
  catch (err) { const msg = err?.message || '读取图片失败，请换一张 JPG 或 PNG 图片再试'; setStatus('single-status-msg', msg, 'err'); showToast(msg); }
};

export async function commitMainAction() {
  const name = $('inp-cat-name').value.trim() || (state.editingCat?.name || '新猫咪');
  const color = $('inp-cat-color').value || '#5A6B5C';
  const btn = $('btn-commit-main');
  btn.disabled = true; btn.textContent = '正在同步到桌面…';
  try {
    const edit = state.editingCat && !state.editingCat.isTemplate ? state.editingCat : null;
    if (state.createMode === 'single') {
      const singleUrl = state.singleCat.dataUrl || state.singleCat.rawDataUrl;
      if (!singleUrl) return;
      await postJson('/api/workshop/import-cat', {
        name, packId: edit ? edit.packId : 'my-cats', packName: edit ? edit.packName : '我的猫咪',
        ...(edit ? { variantId: edit.variantId } : {}), color, imageBase64: singleUrl, activate: true,
      });
      await syncState();
      showToast(edit ? `已保存「${name}」并同步更新到桌面` : `「${name}」已跳上桌面陪伴你`);
      switchTab('gallery');
      return;
    }
    let filledSlots = POSE_SLOTS.filter((s) => Boolean(getCellSourceUrl(state.cells[s.index])));
    if (filledSlots.length < 1) return;
    if (state.normalizingPromise || computeFilledFramesSignature(state) !== state.lastNormalizedSig) {
      btn.textContent = '正在复核统一动作大小…';
      await autoNormalizeFilledPoses();
      btn.textContent = '正在同步到桌面…';
      filledSlots = POSE_SLOTS.filter((s) => Boolean(getCellSourceUrl(state.cells[s.index])));
    }
    const framesObj = Object.fromEntries(filledSlots.map((s) => [s.key, getCellSourceUrl(state.cells[s.index])]));
    await postJson('/api/workshop/commit-batches', {
      packId: edit ? edit.packId : 'my-cats', packName: edit ? edit.packName : '我的猫咪',
      variantId: edit ? edit.variantId : '', name, variantName: name, color, activate: true,
      replaceAllPoses: true, frames: framesObj,
    });
    await syncState();
    showToast(edit ? `已保存「${name}」并同步更新到桌面` : `「${name}」已跳上桌面陪伴你`);
    switchTab('gallery');
  } catch (err) {
    setStatus(state.createMode === 'single' ? 'single-status-msg' : 'batch-status-msg', err.message, 'err');
  } finally { btn.disabled = false; updateCommitBarAndStageHintPanel(ctx); }
}

function bindDropzone(el, inputEl, onFile) {
  el.onclick = () => inputEl.click();
  el.onkeydown = (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); inputEl.click(); } };
  el.ondragover = (e) => { e.preventDefault(); el.classList.add('is-dragover'); };
  el.ondragleave = () => el.classList.remove('is-dragover');
  el.ondrop = (e) => {
    e.preventDefault(); el.classList.remove('is-dragover');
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
  $(toggleBtn).onclick = () => { const d = $(drawerId); d.hidden = !d.hidden; $(toggleBtn).textContent = d.hidden ? '查看/微调指令' : '收起指令'; };
  $(txtId).oninput = () => { onEdit($(txtId).value); $(countId).textContent = `当前指令 ${$(txtId).value.length} 字`; $(resetBtn).hidden = false; };
  $(resetBtn).onclick = () => { onReset(); syncAllPrompts(false); };
}

export function initWorkshop() {
  initAppearancePanel(ctx);
  $('lbl-single-drop-main').textContent = `拖入或按 ${KBD_PASTE} 粘贴单张全身图`;
  $('lbl-click-lock').textContent = IS_WIN ? '鼠标穿透锁定（Alt+Shift+W）' : '鼠标穿透锁定（⌥⇧W）';
  if ($('btn-update-download') && !$('btn-update-download').textContent) $('btn-update-download').textContent = '前往下载新版';
  if ($('btn-update-dismiss') && !$('btn-update-dismiss').textContent) $('btn-update-dismiss').textContent = '暂不提醒';

  renderRefPhotoSlot(); renderProportionSeg(); renderStyleChips(); syncStylePreview();
  buildCorePoseGridDomPanel(ctx); buildExtPoseGridDomPanel(ctx);
  syncAllPrompts(true); renderStudioStatePanel(ctx); renderUpdateState();
  startLiveStageLoopPanel(ctx);

  document.querySelectorAll('[data-tab]').forEach((b) => { b.onclick = () => switchTab(b.dataset.tab); });
  $('btn-toggle-pet').onclick = () => patchSettings({ petHidden: !state.settings.petHidden });
  $('btn-goto-create').onclick = () => { resetStudioToNewCat(); switchTab('create'); };
  $('btn-restore-dahei').onclick = async () => { await postJson('/api/workshop/pack/restore-dahei'); await syncState(); showToast('已恢复默认「大黑」'); };
  $('btn-mode-batches').onclick = () => setCreateMode('batches');
  $('btn-mode-single').onclick = () => setCreateMode('single');
  $('btn-exit-edit').onclick = resetStudioToNewCat;

  ['inp-cat-name', 'inp-cat-traits', 'inp-custom-style'].forEach((id) => { $(id).oninput = () => syncAllPrompts(false); });
  $('inp-cat-color').oninput = () => { state.colorTouched = true; };

  bindRefPhotoSlotPanel(ctx);
  $('btn-download-ref').onclick = () => downloadBatchReferencePng(state.activeBatch, { singleMode: false });
  $('btn-single-dl-ref').onclick = () => downloadBatchReferencePng(0, { singleMode: true });
  bindDropzone($('batch-dropzone'), $('inp-batch-image'), (f) => handleBatchFilePanel(ctx, f));
  bindDropzone($('single-dropzone'), $('inp-single-image'), handleSingleFile);

  bindPromptRelay({
    copyBtn: 'btn-copy-batch-prompt', copyLbl: 'lbl-copy-batch-prompt', copyDefault: '复制指令',
    getToast: () => `「${BATCH_META[state.activeBatch]?.shortTitle || '本批'}」指令已复制`,
    messyBtn: 'btn-batch-messy-copy', toggleBtn: 'btn-toggle-batch-prompt',
    drawerId: 'batch-prompt-drawer', txtId: 'txt-batch-prompt', countId: 'batch-prompt-count', resetBtn: 'btn-reset-batch-prompt',
    onEdit: (v) => { state.batchPromptEdited[state.activeBatch] = true; state.batchPromptDrafts[state.activeBatch] = v; },
    onReset: () => { state.batchPromptEdited[state.activeBatch] = false; },
  });
  bindPromptRelay({
    copyBtn: 'btn-copy-single-prompt', copyLbl: 'lbl-copy-single-prompt', copyDefault: '复制指令',
    getToast: () => '单图指令已复制', messyBtn: 'btn-single-messy-copy',
    toggleBtn: 'btn-toggle-single-prompt', drawerId: 'single-prompt-drawer', txtId: 'txt-single-prompt',
    countId: 'single-prompt-count', resetBtn: 'btn-reset-single-prompt',
    onEdit: () => { state.singlePromptEdited = true; },
    onReset: () => { state.singlePromptEdited = false; },
  });

  const pedestal = $('live-stage-pedestal');
  pedestal.onclick = () => triggerStageBouncePanel(state);
  pedestal.addEventListener('pointermove', (e) => {
    const cvRect = $('live-cat-canvas').getBoundingClientRect();
    if (cvRect.width <= 0 || cvRect.height <= 0) return;
    state.stagePointer = {
      active: true,
      x: Math.max(0, Math.min(260, ((e.clientX - cvRect.left) / cvRect.width) * 260)),
      y: Math.max(0, Math.min(176, ((e.clientY - cvRect.top) / cvRect.height) * 176)),
    };
  });
  pedestal.addEventListener('pointerleave', () => { state.stagePointer.active = false; });

  $('btn-close-refiner').onclick = () => selectPoseCellPanel(ctx, -1, false);
  $('btn-cell-replace').onclick = () => $('inp-cell-replace').click();
  $('inp-cell-replace').onchange = (e) => {
    const f = e.target.files?.[0]; e.target.value = '';
    if (f && state.selectedCell >= 0) replaceSingleCellWithFilePanel(ctx, state.selectedCell, f);
  };
  $('btn-cell-paste').onclick = async () => {
    if (state.selectedCell < 0) return;
    try {
      if (navigator.clipboard?.read) {
        for (const it of await navigator.clipboard.read()) {
          const mime = it.types.find((t) => t.startsWith('image/'));
          if (mime) return await replaceSingleCellWithFilePanel(ctx, state.selectedCell, new File([await it.getType(mime)], 'paste.png', { type: mime }));
        }
      }
    } catch { /* fallback to shortcut */ }
    state.singleCellPasteArmedUntil = Date.now() + 15000;
    setStatus('refiner-status', `请直接按 ${KBD_PASTE}，将剪贴板单张图贴入「${POSE_SLOTS[state.selectedCell].full}」`, 'ok');
  };
  $('btn-cell-copy-prompt').onclick = async () => {
    if (state.selectedCell < 0) return;
    const slotBatch = POSE_SLOTS[state.selectedCell]?.batch ?? 0;
    const isEditingLocked = Boolean(state.editingCat);
    const ok = await copyTextSafe(buildSingleCellPrompt({
      cellIndex: state.selectedCell, catName: $('inp-cat-name').value,
      proportionId: state.proportionId, styleId: state.styleId, customStyle: $('inp-custom-style').value,
      styleRefCat: state.styleRefCat, traits: $('inp-cat-traits').value,
      hasPhoto: state.refPhotos.length > 0 || Boolean(state.refPhotoUrl),
      hasLockedRef: hasLockedCatRef(state) && (slotBatch > 0 || isEditingLocked),
      isEditingLocked, refPhotos: state.refPhotos,
    }));
    if (ok) flashButtonLabel($('btn-cell-copy-prompt'), '已复制 ✓', '复制单格指令');
    showToast(ok ? `已复制「${POSE_SLOTS[state.selectedCell].full}」单格指令` : '复制未成功');
  };
  $('btn-cell-clear').onclick = async () => {
    if (state.selectedCell >= 0) {
      await setCellDataUrlPanel(ctx, state.selectedCell, '');
      if (countTotalFilled(state) < 1) state.lastNormalizedSig = '';
      renderStudioStatePanel(ctx);
      redrawStageImmediatePanel(ctx);
      setStatus('refiner-status', '已清空当前动作格');
    }
  };
  $('btn-commit-main').onclick = commitMainAction;

  window.addEventListener('paste', (e) => {
    const files = extractClipboardImageFiles(e.clipboardData);
    if (files.length === 0) return;
    e.preventDefault();
    const refSlot = $('ref-photo-slot');
    if (document.activeElement === $('ref-dropzone') || refSlot?.contains(document.activeElement)) {
      return handleRefPhotoFiles(files);
    }
    if ($('panel-create').hidden) switchTab('create');
    if (state.createMode === 'batches' && state.selectedCell >= 0 && (Date.now() < state.singleCellPasteArmedUntil || $('cell-refiner').contains(document.activeElement))) {
      state.singleCellPasteArmedUntil = 0;
      return replaceSingleCellWithFilePanel(ctx, state.selectedCell, files[0]);
    }
    return state.createMode === 'single' ? handleSingleFile(files[0]) : handleBatchFilePanel(ctx, files[0]);
  });

  bindSettingsEventsPanel(ctx);

  document.addEventListener('click', (e) => { if (state.menuEl && !state.menuEl.contains(e.target)) closeFloatingMenu(ctx); });
  document.addEventListener('keydown', (e) => { if (e.key === 'Escape') closeFloatingMenu(ctx); });
  const initHash = location.hash.replace(/^#/, '');
  if (['gallery', 'create', 'settings'].includes(initHash)) switchTab(initHash);
  syncState();
  const pollTimer = setInterval(syncState, 5000);
  pollTimer?.unref?.();
}

if (typeof document !== 'undefined' && document.getElementById('live-cat-canvas')) {
  initWorkshop();
}
