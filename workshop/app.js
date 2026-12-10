// MeowPet 2.0 猫咪工坊主程序：陈列馆分组管理、核心 3 批 + 5 项扩展动作（32 格）、11 套内置画风与勾选已有猫参考联动、多真照轻量单框、全自动统一大小与活体试播

import {
  MAX_REF_PHOTOS, PHOTO_TAG_OPTIONS,
  STYLE_PRESETS, getStylePreset, BATCH_META, POSE_SLOTS, POSE_INDEX_BY_KEY,
  PREVIEW_MODES, AGENT_DEFAULTS, normalizeAgentItem,
  buildBatchPrompt, buildSingleCellPrompt, buildSinglePosePrompt, composeReferencePngDataUrl,
  h, toDataUrl, extractPoseUrl, loadImage, readFileAsDataURL, detectAlphaBounds,
  copyTextSafe, sampleDominantCatColor, translateFriendlyError,
} from './prompt-kit.js';

const $ = (id) => document.getElementById(id);
const IS_WIN = typeof navigator !== 'undefined' && /win/i.test(navigator.platform || navigator.userAgent || '');
const KBD_PASTE = IS_WIN ? 'Ctrl+V' : '⌘V';
const PALETTES = ['sage', 'clay', 'slate', 'pebble'];
const LEGACY_PALETTES = { forest: 'sage', amber: 'clay', ocean: 'slate', graphite: 'pebble' };
const CORE_BATCHES = BATCH_META.filter((b) => b.isCore);
const EXT_BATCHES = BATCH_META.filter((b) => !b.isCore);
const PHOTO_TAG_BY_ID = Object.fromEntries(PHOTO_TAG_OPTIONS.map((t) => [t.id, t]));
const makeEmptyCell = () => ({ dataUrl: '', img: null, bounds: null });
let refPhotoSeq = 0;

export const state = {
  packs: [], settings: {}, syncSeq: 0, menuEl: null,
  agentsLoaded: false, agentsLoading: false,
  createMode: 'batches', editingCat: null, styleId: 'cartoon', colorTouched: false,
  styleRefCat: null, styleRefCatImgs: {},
  styleDemoImgs: {},
  refPhotos: [], activeRefPhotoIndex: 0, refTagBarOpen: false,
  refPhotoUrl: '', refPhotoImg: null, demoThumbImg: null,
  activeBatch: 0, activeExtBatch: 3,
  batchPromptEdited: Array(BATCH_META.length).fill(false),
  batchPromptDrafts: Array(BATCH_META.length).fill(''),
  singlePromptEdited: false,
  cells: Array.from({ length: POSE_SLOTS.length }, makeEmptyCell),
  selectedCell: -1, singleCellPasteArmedUntil: 0,
  normalizingPoses: false, normalizingPromise: null, lastNormalizedSig: '',
  stagePointer: { active: false, x: 130, y: 88 },
  singleCat: { dataUrl: '', img: null, bounds: null },
  previewMode: 'idle', stageRaf: 0, bounceAt: 0, blinkNextAt: 0, blinkUntil: 0, hearts: [],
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

let toastTimer = 0;
function showToast(text) {
  const el = $('toast');
  if (!el) return;
  el.textContent = text; el.hidden = false;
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

function setNormStatusNote(text = '') {
  const el = $('poses-norm-note');
  if (!el) return;
  el.textContent = text;
  el.hidden = !text;
}

function flashButtonLabel(el, tempText, restoreText, ms = 2000) {
  el.textContent = tempText;
  clearTimeout(el._flashTimer);
  el._flashTimer = setTimeout(() => { el.textContent = restoreText; }, ms);
  el._flashTimer?.unref?.();
}

function openDialog({ title, message = '', defaultValue = null, okText = '确认', danger = false }) {
  return new Promise((resolve) => {
    const [dlg, inp, msg, okBtn] = [$('modal-dialog'), $('dialog-input'), $('dialog-msg'), $('btn-dialog-ok')];
    $('dialog-title').textContent = title;
    msg.textContent = message; msg.hidden = !message;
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

// ── 顶部莫兰迪色板、亮暗外观与全局同步 ──────────────────────────────────────

function initAppearance() {
  const applyPalette = (rawPal) => {
    const migrated = LEGACY_PALETTES[rawPal] || rawPal;
    const valid = PALETTES.includes(migrated) ? migrated : 'sage';
    document.documentElement.dataset.palette = valid;
    localStorage.setItem('meow-palette', valid);
    document.querySelectorAll('.tint-dot').forEach((b) => b.classList.toggle('is-active', b.dataset.palette === valid));
  };
  applyPalette(localStorage.getItem('meow-palette') || 'sage');
  document.querySelectorAll('.tint-dot').forEach((b) => { b.onclick = () => applyPalette(b.dataset.palette); });

  const themes = ['system', 'light', 'dark'], labels = { system: '自动', light: '浅色', dark: '深色' };
  let cur = localStorage.getItem('meow-theme') || 'system';
  const applyTheme = (t) => {
    cur = themes.includes(t) ? t : 'system';
    if (cur === 'system') { delete document.documentElement.dataset.theme; localStorage.removeItem('meow-theme'); }
    else { document.documentElement.dataset.theme = cur; localStorage.setItem('meow-theme', cur); }
    $('btn-theme').textContent = labels[cur];
  };
  applyTheme(cur);
  $('btn-theme').onclick = () => applyTheme(themes[(themes.indexOf(cur) + 1) % themes.length]);
}

function switchTab(tab) {
  closeFloatingMenu();
  const valid = ['gallery', 'create', 'settings'].includes(tab) ? tab : 'gallery';
  document.querySelectorAll('[data-tab]').forEach((btn) => {
    const active = btn.dataset.tab === valid;
    btn.classList.toggle('is-active', active);
    btn.setAttribute('aria-selected', String(active));
  });
  ['gallery', 'create', 'settings'].forEach((id) => { $(`panel-${id}`).hidden = id !== valid; });
  if (valid === 'settings' && ($('fold-geek-lab').open || !state.agentsLoaded)) refreshAgentsStatus();
  if (location.hash !== `#${valid}`) history.replaceState(null, '', `#${valid}`);
}

async function syncState() {
  const seq = ++state.syncSeq;
  try {
    const data = await api('/api/state');
    if (seq < state.syncSeq) return;
    state.packs = Array.isArray(data.packs) ? data.packs : [];
    state.settings = data.settings || {};
    $('live-dot').classList.add('is-online');

    const s = state.settings;
    const activePack = state.packs.find((p) => p.id === s.packId) || state.packs[0];
    const activeVar = activePack?.variants?.find((v) => v.id === s.variantId) || activePack?.variants?.[0];
    if (activeVar?.thumbUrl || activeVar?.assetUrl) $('brand-avatar').src = activeVar.thumbUrl || activeVar.assetUrl;
    $('btn-toggle-pet').textContent = s.petHidden ? '显示' : '隐藏';
    $('btn-toggle-pet').classList.toggle('is-active', Boolean(s.petHidden));

    if (!state.menuEl) renderGallery();
    reconcileStyleRefCatWithPacks();
    renderSettings();
  } catch {
    if (seq >= state.syncSeq) $('live-dot').classList.remove('is-online');
  }
}

// ── 1. 我的猫咪陈列馆与跨分组移动 ───────────────────────────────────────────

function closeFloatingMenu() {
  if (state.menuEl) { state.menuEl.remove(); state.menuEl = null; }
  document.querySelectorAll('.cat-menu-btn.is-open').forEach((b) => b.classList.remove('is-open'));
  const refBtn = $('btn-style-ref-cat');
  if (refBtn) {
    refBtn.classList.remove('is-open');
    refBtn.setAttribute('aria-expanded', 'false');
  }
}

function getVariantBadgeText(v) {
  if (v.layout === 'single-image' || (Number(v.cols || 1) === 1 && Number(v.rows || 1) === 1)) return '单图微动';
  const n = Number(v.poseCount || v.filledPoses || 0);
  return n > 0 ? `${n} 动作` : '12 动作';
}

function openMoveCatDialog(pack, variant) {
  const newInp = $('move-new-name') || $('inp-move-new-pack');
  const [dlg, sel, newWrap, errEl] = [$('move-dialog'), $('sel-move-pack'), $('move-new-wrap'), $('move-dialog-err')];
  $('move-dialog-title').textContent = `将「${variant.name}」移动到分组`;
  sel.innerHTML = '';
  const candidates = state.packs.filter((p) => p.id !== pack.id && !p.isTemplate);
  candidates.forEach((p) => sel.appendChild(h('option', { value: p.id }, p.slotLabel || p.name || p.id)));
  sel.appendChild(h('option', { value: '__new__' }, '+ 新建分组'));

  const syncNewField = () => {
    const isNew = sel.value === '__new__';
    newWrap.hidden = !isNew; errEl.hidden = true;
    if (isNew) newInp.focus();
  };
  sel.value = candidates.length > 0 ? candidates[0].id : '__new__';
  newInp.value = ''; errEl.hidden = true;
  sel.onchange = syncNewField;
  $('btn-move-cancel').onclick = () => dlg.close();

  $('form-move').onsubmit = async (e) => {
    e.preventDefault();
    const isNew = sel.value === '__new__', newPackName = isNew ? newInp.value.trim() : '';
    if (isNew && !newPackName) { errEl.textContent = '请输入新分组名称'; errEl.hidden = false; return newInp.focus(); }
    const targetPack = !isNew ? candidates.find((p) => p.id === sel.value) : null;
    const toPackId = isNew ? '' : sel.value;
    const destLabel = isNew ? newPackName : (targetPack?.slotLabel || targetPack?.name || toPackId);
    $('btn-move-ok').disabled = true;
    try {
      const res = await postJson('/api/workshop/pack/move', {
        fromPackId: pack.id, packId: pack.id, variantId: variant.id,
        toPackId, targetPackId: toPackId, newPackName, targetPackName: isNew ? newPackName : destLabel,
      });
      if (state.editingCat?.packId === pack.id && state.editingCat?.variantId === variant.id && res.moved) {
        Object.assign(state.editingCat, { packId: res.moved.toPackId || state.editingCat.packId, variantId: res.moved.toVariantId || state.editingCat.variantId, packName: destLabel });
      }
      dlg.close(); await syncState(); showToast(`已将「${variant.name}」移至「${destLabel}」`);
    } catch (err) { errEl.textContent = err.message; errEl.hidden = false; }
    finally { $('btn-move-ok').disabled = false; }
  };
  dlg.showModal();
  syncNewField();
}

function openCatCardMenu(btnEl, pack, variant, totalVariants, hasDahei) {
  closeFloatingMenu();
  btnEl.classList.add('is-open');
  const canDelete = totalVariants > 1 && !pack.isTemplate;
  const menu = h('div', { className: 'floating-menu', role: 'menu' },
    !pack.isTemplate && h('button', { type: 'button', className: 'menu-item', onclick: async () => {
      closeFloatingMenu();
      const next = await openDialog({ title: '重命名猫咪', defaultValue: variant.name, okText: '保存' });
      if (!next || next === variant.name) return;
      try { await postJson('/api/workshop/pack/rename', { packId: pack.id, variantId: variant.id, name: next, variantName: next }); await syncState(); showToast(`已重命名为「${next}」`); }
      catch (err) { showToast(err.message); }
    } }, '重命名'),
    !pack.isTemplate && h('button', { type: 'button', className: 'menu-item', onclick: () => { closeFloatingMenu(); openMoveCatDialog(pack, variant); } }, '移动到分组…'),
    !pack.isTemplate && h('button', { type: 'button', className: 'menu-item is-danger', disabled: !canDelete, onclick: async () => {
      closeFloatingMenu();
      if (!canDelete || !(await openDialog({ title: `删除「${variant.name}」？`, message: '删除后该猫咪将从本地陈列馆移除。', okText: '确认删除', danger: true }))) return;
      try {
        await postJson('/api/workshop/pack/delete', { packId: pack.id, variantId: variant.id });
        if (state.editingCat?.packId === pack.id && state.editingCat?.variantId === variant.id) resetStudioToNewCat();
        await syncState(); showToast(`已删除「${variant.name}」`);
      } catch (err) { showToast(err.message); }
    } }, canDelete ? '删除' : '删除（至少留 1 只）'),
    !hasDahei && h('button', { type: 'button', className: 'menu-item', onclick: async () => {
      closeFloatingMenu(); await postJson('/api/workshop/pack/restore-dahei'); await syncState(); showToast('已恢复默认「大黑」');
    } }, '恢复默认大黑')
  );
  document.body.appendChild(menu);
  state.menuEl = menu;
  const r = btnEl.getBoundingClientRect(), [mw, mh] = [menu.offsetWidth || 156, menu.offsetHeight || 116];
  menu.style.left = `${Math.min(window.innerWidth - mw - 12, Math.max(12, r.right - mw))}px`;
  menu.style.top = `${r.bottom + mh + 12 <= window.innerHeight ? r.bottom + 6 : Math.max(12, r.top - mh - 6)}px`;
}

function renderGallery() {
  const root = $('gallery-list');
  root.innerHTML = '';
  const ordered = [...state.packs].sort((a, b) => ((a.id === 'dahei') !== (b.id === 'dahei') ? (a.id === 'dahei' ? 1 : -1) : (a.id || '').localeCompare(b.id || '')));
  const totalVariants = ordered.reduce((acc, p) => acc + (p.variants?.length || 0), 0);
  const hasDahei = ordered.some((p) => (p.variants || []).some((v) => v.id === 'dahei'));
  $('btn-restore-dahei').hidden = hasDahei;

  for (const pack of ordered) {
    const head = h('div', { className: 'shelf-head' },
      h('div', { className: 'shelf-title-wrap' }, h('h2', { className: 'shelf-title' }, pack.slotLabel || pack.name || pack.id), h('span', { className: 'count-pill' }, `${pack.variants?.length || 0} 只`)),
      !pack.isTemplate && h('button', { type: 'button', className: 'btn btn-ghost btn-xs', onclick: async () => {
        const next = await openDialog({ title: '修改分组名称', defaultValue: pack.name, okText: '保存' });
        if (next && next !== pack.name) { await postJson('/api/workshop/pack/rename', { packId: pack.id, name: next }); syncState(); }
      } }, '改组名')
    );
    const grid = h('div', { className: 'cat-grid' });
    for (const v of pack.variants || []) {
      const active = state.settings.packId === pack.id && state.settings.variantId === v.id;
      const card = h('div', { className: `cat-card${active ? ' is-active' : ''}` },
        h('button', { type: 'button', className: 'cat-select-btn', onclick: async () => {
          try { await postJson('/api/settings', { packId: pack.id, variantId: v.id }); await syncState(); } catch (err) { showToast(err.message); }
        } },
          h('div', { className: 'cat-art-frame' }, h('img', { className: 'cat-thumb', src: v.thumbUrl || v.assetUrl || '', alt: v.name })),
          h('div', { className: 'cat-meta' }, h('span', { className: 'cat-name' }, v.name), h('div', { className: 'cat-badges' }, h('span', { className: 'meta-tag' }, getVariantBadgeText(v)), active && h('span', { className: 'active-tag' }, '陪伴中')))
        ),
        h('div', { className: 'cat-card-foot' }, h('button', { type: 'button', className: 'refine-jump-btn', onclick: (e) => { e.stopPropagation(); openCatInRefiner(pack, v); } }, '编辑动作'))
      );
      if (!pack.isTemplate || !hasDahei) {
        const menuBtn = h('button', { type: 'button', className: 'cat-menu-btn', title: '更多操作', 'aria-label': `${v.name} 更多操作`, onclick: (e) => { e.stopPropagation(); openCatCardMenu(menuBtn, pack, v, totalVariants, hasDahei); } }, '⋯');
        card.appendChild(menuBtn);
      }
      grid.appendChild(card);
    }
    root.appendChild(h('section', { className: 'shelf-block' }, head, grid));
  }
}

// ── 2. 制作猫咪工作台（核心 3 批 + 5 枚扩展动作胶囊 + 多画风实时示范 + 多真照轻量单框 + 全自动统一大小） ──

const getCellByKey = (key) => { const idx = POSE_INDEX_BY_KEY[key]; return idx !== undefined ? state.cells[idx] : null; };
const getBatchSlots = (bIdx) => POSE_SLOTS.filter((s) => s.batch === bIdx);
const countBatchFilled = (bIdx) => getBatchSlots(bIdx).reduce((n, s) => n + (state.cells[s.index]?.img ? 1 : 0), 0);
const countCoreFilled = () => POSE_SLOTS.reduce((n, s) => n + (s.isCore && state.cells[s.index]?.img ? 1 : 0), 0);
const countExtFilled = () => POSE_SLOTS.reduce((n, s) => n + (!s.isCore && state.cells[s.index]?.img ? 1 : 0), 0);
const countTotalFilled = () => state.cells.reduce((n, c) => n + (c.img ? 1 : 0), 0);
const hasLockedCatRef = () => countCoreFilled() > 0 || countExtFilled() > 0;
const hasStageUserCat = () => (state.createMode === 'single' ? Boolean(state.singleCat.img) : countTotalFilled() > 0);
const computeFilledFramesSignature = () => POSE_SLOTS.map((s) => `${s.key}:${state.cells[s.index]?.dataUrl || ''}`).join('|');

function styleRefCacheKey(refCat) {
  if (!refCat) return '';
  return `${refCat.packId || ''}/${refCat.variantId || ''}:${refCat.thumbUrl || refCat.assetUrl || ''}`;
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
  return out;
}

function reconcileStyleRefCatWithPacks() {
  if (!state.styleRefCat) return;
  const cands = listStyleRefCandidates();
  const matched = cands.find((c) => c.key === state.styleRefCat.key);
  if (!matched) {
    state.styleRefCat = null;
    renderStyleChips();
    syncStylePreview();
    syncAllPrompts(false);
    return;
  }
  if (matched.name !== state.styleRefCat.name || matched.thumbUrl !== state.styleRefCat.thumbUrl) {
    state.styleRefCat = matched;
    syncStylePreview();
  }
}

const styleRefLoadingMap = new Map();

function cropFirstSheetCellIfNeeded(img, refCat) {
  if (!img || !refCat || refCat.hasSeparateThumb || typeof document === 'undefined') return img;
  const cols = Math.max(1, Number(refCat.cols || 1));
  const rows = Math.max(1, Number(refCat.rows || 1));
  const nw = img.naturalWidth || img.width || 0;
  const nh = img.naturalHeight || img.height || 0;
  if ((cols <= 1 && rows <= 1) || nw < cols * 48 || nh < rows * 48) return img;
  try {
    const cw = refCat.frameWidth > 0 ? Math.min(nw, refCat.frameWidth) : Math.floor(nw / cols);
    const ch = refCat.frameHeight > 0 ? Math.min(nh, refCat.frameHeight) : Math.floor(nh / rows);
    const cv = document.createElement('canvas');
    cv.width = cw; cv.height = ch;
    const ctx = cv.getContext('2d');
    if (!ctx) return img;
    ctx.drawImage(img, 0, 0, cw, ch, 0, 0, cw, ch);
    return Object.assign(cv, { naturalWidth: cw, naturalHeight: ch, src: img.src });
  } catch {
    return img;
  }
}

export async function ensureStyleRefCatLoaded(refCat = state.styleRefCat) {
  if (!refCat) return null;
  const cKey = styleRefCacheKey(refCat);
  if (state.styleRefCatImgs[cKey]) {
    if (state.styleRefCat && styleRefCacheKey(state.styleRefCat) === cKey) state.demoThumbImg = state.styleRefCatImgs[cKey];
    return state.styleRefCatImgs[cKey];
  }
  if (styleRefLoadingMap.has(cKey)) return styleRefLoadingMap.get(cKey);
  const task = (async () => {
    const raw = await loadImage(refCat.thumbUrl || refCat.assetUrl, true).catch(() => null);
    const img = cropFirstSheetCellIfNeeded(raw, refCat);
    if (img) {
      state.styleRefCatImgs[cKey] = img;
      if (state.styleRefCat && styleRefCacheKey(state.styleRefCat) === cKey) state.demoThumbImg = img;
    }
    return img;
  })();
  styleRefLoadingMap.set(cKey, task);
  try {
    return await task;
  } finally {
    styleRefLoadingMap.delete(cKey);
  }
}

export function setStyleRefCat(candidate = null) {
  state.styleRefCat = candidate ? { ...candidate } : null;
  renderStyleChips();
  syncStylePreview();
  syncAllPrompts(true);
}

function openStyleRefPopover(btnEl) {
  const alreadyOpen = state.menuEl?.id === 'style-ref-popover';
  closeFloatingMenu();
  if (alreadyOpen || !btnEl) return;

  btnEl.classList.add('is-open');
  btnEl.setAttribute('aria-expanded', 'true');
  const candidates = listStyleRefCandidates();
  const pop = h('div', { id: 'style-ref-popover', className: 'style-ref-popover', role: 'listbox', 'aria-label': '勾选已有猫咪作为画风参考' });

  if (candidates.length === 0) {
    pop.appendChild(h('div', { className: 'style-ref-empty' }, '暂无可参考的已有猫咪'));
  } else {
    for (const c of candidates) {
      const checked = Boolean(state.styleRefCat && state.styleRefCat.key === c.key);
      pop.appendChild(h('button', {
        type: 'button',
        className: `style-ref-opt${checked ? ' is-checked' : ''}`,
        role: 'option',
        'aria-selected': String(checked),
        'data-ref-cat-key': c.key,
        onclick: (e) => {
          e.stopPropagation();
          closeFloatingMenu();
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

function getActiveStyleDemoImg(styleId = state.styleId) {
  if (state.styleRefCat) {
    return state.styleRefCatImgs[styleRefCacheKey(state.styleRefCat)] || null;
  }
  const preset = getStylePreset(styleId);
  return state.styleDemoImgs[preset.id] || (preset.id === 'custom' ? state.styleDemoImgs.cartoon : null) || null;
}

const styleDemoLoadingMap = new Map();

export async function ensureStyleDemoLoaded(styleId = state.styleId) {
  const preset = getStylePreset(styleId);
  const key = preset.id;
  if (state.styleDemoImgs[key]) {
    if (key === getStylePreset(state.styleId).id) state.demoThumbImg = state.styleDemoImgs[key];
    return state.styleDemoImgs[key];
  }
  if (styleDemoLoadingMap.has(key)) return styleDemoLoadingMap.get(key);

  const task = (async () => {
    let img = await loadImage(preset.demoUrl, true).catch(() => null);
    if (!img) {
      img = await loadImage('/templates/dahei/thumbs/dahei.png', true).catch(() => null);
    }
    if (img) {
      state.styleDemoImgs[key] = img;
      if (key === getStylePreset(state.styleId).id) state.demoThumbImg = img;
    }
    return img;
  })();

  styleDemoLoadingMap.set(key, task);
  try {
    return await task;
  } finally {
    styleDemoLoadingMap.delete(key);
  }
}

export const ensureDemoThumbLoaded = (styleId = state.styleId) => (
  state.styleRefCat ? ensureStyleRefCatLoaded(state.styleRefCat) : ensureStyleDemoLoaded(styleId)
);

function syncStageChrome() {
  const hasUserCat = hasStageUserCat();
  const refCat = state.styleRefCat;
  const preset = getStylePreset(state.styleId);
  const demoImg = getActiveStyleDemoImg(preset.id);

  const emptyEl = $('stage-empty-hint');
  if (emptyEl) {
    const hideEmpty = hasUserCat || Boolean(demoImg);
    if (emptyEl.hidden !== hideEmpty) emptyEl.hidden = hideEmpty;
  }

  const motionBar = $('stage-motion-bar');
  if (motionBar) {
    const hideMotion = !hasUserCat;
    if (motionBar.hidden !== hideMotion) motionBar.hidden = hideMotion;
  }

  const noteEl = $('stage-hint-note');
  if (noteEl) {
    const styleLabel = refCat ? `沿用：${refCat.name}` : preset.label;
    const nextNote = !hasUserCat
      ? `画风示范（${styleLabel}）· 贴入成图后切换为你的猫`
      : ((state.previewMode === 'gaze' && state.createMode === 'batches')
        ? '在舞台移动鼠标实时驱动猫咪转头'
        : '点猫咪可互动回弹');
    if (noteEl.textContent !== nextNote) noteEl.textContent = nextNote;
  }
}

function redrawStageImmediate() {
  const cv = $('live-cat-canvas');
  if (!cv || $('panel-create')?.hidden) return;
  const ctx = cv.getContext('2d');
  if (!ctx) return;
  const dpr = Math.min(3, Math.max(1, (typeof window !== 'undefined' && window.devicePixelRatio) || 1));
  const [W, H] = [260, 176];
  if (cv.width !== Math.round(W * dpr) || cv.height !== Math.round(H * dpr)) {
    [cv.width, cv.height] = [Math.round(W * dpr), Math.round(H * dpr)];
  }
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  ctx.imageSmoothingEnabled = true;
  ctx.imageSmoothingQuality = 'high';
  const darkMq = typeof window !== 'undefined' ? window.matchMedia?.('(prefers-color-scheme: dark)') : null;
  renderStageFrame(ctx, W, H, performance.now(), darkMq);
}

export function syncStylePreview() {
  const refCat = state.styleRefCat;
  const preset = getStylePreset(state.styleId);
  state.styleId = preset.id;
  const demoImgEl = $('img-style-demo');
  const refBtn = $('btn-style-ref-cat');
  const refLbl = $('lbl-style-ref-cat');
  const refClear = $('btn-clear-style-ref');

  if (refCat) {
    if (demoImgEl) {
      demoImgEl.src = refCat.thumbUrl;
      demoImgEl.alt = `沿用「${refCat.name}」画风参考`;
      demoImgEl.classList.remove('is-pixel');
    }
    if ($('style-demo-name')) $('style-demo-name').textContent = `沿用「${refCat.name}」`;
    if ($('style-demo-tag')) $('style-demo-tag').textContent = '已有猫参考';
    if ($('style-demo-desc')) $('style-demo-desc').textContent = '学习该猫的画风、线条与比例，毛色花纹按新猫照或特征画';
    if ($('custom-style-wrap')) $('custom-style-wrap').hidden = true;
    if (refBtn) refBtn.classList.add('is-active');
    if (refLbl) refLbl.textContent = refCat.name;
    if (refClear) refClear.hidden = false;

    syncStageChrome();
    redrawStageImmediate();
    const expectedKey = styleRefCacheKey(refCat);
    ensureStyleRefCatLoaded(refCat).then(() => {
      if (state.styleRefCat && styleRefCacheKey(state.styleRefCat) === expectedKey) {
        syncStageChrome();
        redrawStageImmediate();
      }
    });
    return;
  }

  if (demoImgEl) {
    demoImgEl.src = preset.demoUrl;
    demoImgEl.alt = `${preset.label}画风示范`;
    demoImgEl.classList.toggle('is-pixel', preset.id === 'pixel');
  }
  if ($('style-demo-name')) $('style-demo-name').textContent = preset.label;
  if ($('style-demo-tag')) $('style-demo-tag').textContent = preset.tag || '';
  if ($('style-demo-desc')) $('style-demo-desc').textContent = preset.desc || '';
  if ($('custom-style-wrap')) $('custom-style-wrap').hidden = preset.id !== 'custom';
  if (refBtn) refBtn.classList.remove('is-active');
  if (refLbl) refLbl.textContent = '沿用已有猫';
  if (refClear) refClear.hidden = true;

  syncStageChrome();
  redrawStageImmediate();
  ensureStyleDemoLoaded(preset.id).then(() => {
    if (!state.styleRefCat && getStylePreset(state.styleId).id === preset.id) {
      syncStageChrome();
      redrawStageImmediate();
    }
  });
}

function syncLegacyRefPhotoState() {
  const first = state.refPhotos[0] || null;
  state.refPhotoUrl = first ? first.dataUrl : '';
  state.refPhotoImg = first ? first.img : null;
}

export function renderRefPhotoSlot() {
  syncLegacyRefPhotoState();
  const count = state.refPhotos.length;
  if (state.activeRefPhotoIndex >= count) state.activeRefPhotoIndex = Math.max(0, count - 1);

  const [dropEl, imgEl, emptyEl, clearBtn, multiGrid, cornerTools, tagToggleBtn, tagBar] = [
    $('ref-dropzone'), $('img-ref-preview'), $('ref-empty-copy'), $('btn-clear-ref'),
    $('ref-multi-grid'), $('ref-corner-tools'), $('btn-ref-tag-toggle'), $('ref-tag-bar'),
  ];
  if (!dropEl || !imgEl || !emptyEl) return;

  if (count === 0) {
    state.refTagBarOpen = false;
    dropEl.hidden = false;
    imgEl.hidden = true; imgEl.removeAttribute('src');
    emptyEl.hidden = false;
    if (clearBtn) clearBtn.hidden = true;
    if (multiGrid) { multiGrid.hidden = true; multiGrid.innerHTML = ''; }
    if (cornerTools) cornerTools.hidden = true;
    if (tagBar) { tagBar.hidden = true; tagBar.innerHTML = ''; }
    return;
  }

  if (count === 1) {
    const p0 = state.refPhotos[0];
    const tagMeta = PHOTO_TAG_BY_ID[p0.tag];
    dropEl.hidden = false;
    imgEl.src = p0.dataUrl; imgEl.hidden = false;
    emptyEl.hidden = true;
    if (clearBtn) clearBtn.hidden = false;
    if (multiGrid) { multiGrid.hidden = true; multiGrid.innerHTML = ''; }
    if (cornerTools) cornerTools.hidden = false;
    if (tagToggleBtn) {
      tagToggleBtn.textContent = tagMeta ? tagMeta.label : '角度';
      tagToggleBtn.classList.toggle('is-tagged', Boolean(tagMeta));
    }
    renderRefTagChips(tagBar, Boolean(state.refTagBarOpen));
    return;
  }

  dropEl.hidden = true;
  imgEl.hidden = true;
  if (clearBtn) clearBtn.hidden = true;
  if (cornerTools) cornerTools.hidden = true;
  if (multiGrid) {
    multiGrid.hidden = false;
    multiGrid.innerHTML = '';
    state.refPhotos.forEach((ph, idx) => {
      const active = idx === state.activeRefPhotoIndex;
      const tagMeta = PHOTO_TAG_BY_ID[ph.tag];
      const cell = h('div', {
        id: `ref-mini-cell-${idx}`,
        className: `photo-mini-cell${active ? ' is-active' : ''}`,
        role: 'button',
        tabindex: '0',
        title: `第 ${idx + 1} 张猫照${tagMeta ? `（${tagMeta.label}）` : ''} · 点击可切换角度标签`,
        onclick: () => {
          state.activeRefPhotoIndex = idx;
          renderRefPhotoSlot();
        },
      },
        h('img', { className: 'photo-mini-img', src: ph.dataUrl, alt: `猫照 ${idx + 1}` }),
        tagMeta && h('span', { className: 'photo-mini-tag' }, tagMeta.short),
        h('button', {
          type: 'button',
          id: `btn-ref-del-${idx}`,
          className: 'photo-mini-del',
          title: `移除第 ${idx + 1} 张猫照`,
          'aria-label': `移除第 ${idx + 1} 张猫照`,
          onclick: (e) => {
            e.stopPropagation();
            removeRefPhotoAt(idx);
          },
        }, '×')
      );
      multiGrid.appendChild(cell);
    });
    if (count < MAX_REF_PHOTOS) {
      multiGrid.appendChild(h('button', {
        type: 'button',
        id: 'btn-ref-grid-add',
        className: 'photo-mini-add',
        title: `继续添加猫照（已放 ${count}/${MAX_REF_PHOTOS} 张）`,
        'aria-label': '继续添加猫照',
        onclick: () => $('inp-ref-photo')?.click(),
      }, '+'));
    }
  }
  renderRefTagChips(tagBar, true);
}

function renderRefTagChips(tagBar, visible) {
  if (!tagBar) return;
  tagBar.innerHTML = '';
  if (!visible || state.refPhotos.length === 0) {
    tagBar.hidden = true;
    return;
  }
  tagBar.hidden = false;
  const activePhoto = state.refPhotos[state.activeRefPhotoIndex] || state.refPhotos[0];
  for (const opt of PHOTO_TAG_OPTIONS) {
    const isSel = activePhoto?.tag === opt.id;
    tagBar.appendChild(h('button', {
      type: 'button',
      id: `btn-ref-tag-${opt.id}`,
      'data-ref-tag': opt.id,
      className: `photo-tag-chip${isSel ? ' is-active' : ''}`,
      'aria-pressed': String(isSel),
      title: isSel ? `再次点击取消「${opt.label}」标签` : `标记为「${opt.label}」真照`,
      onclick: (e) => {
        e.stopPropagation();
        setRefPhotoTag(state.activeRefPhotoIndex, opt.id, { toggle: true });
      },
    }, opt.label));
  }
}

export function setRefPhotoTag(index, tag, { toggle = false } = {}) {
  const item = state.refPhotos[index];
  if (!item) return;
  const cleanTag = PHOTO_TAG_BY_ID[tag] ? tag : '';
  item.tag = (toggle && item.tag === cleanTag) ? '' : cleanTag;
  if (state.refPhotos.length === 1) state.refTagBarOpen = false;
  renderRefPhotoSlot();
  syncAllPrompts(true);
}

export function removeRefPhotoAt(index) {
  if (index < 0 || index >= state.refPhotos.length) return;
  state.refPhotos.splice(index, 1);
  if (state.activeRefPhotoIndex >= state.refPhotos.length) {
    state.activeRefPhotoIndex = Math.max(0, state.refPhotos.length - 1);
  }
  renderRefPhotoSlot();
  syncAllPrompts(true);
}

export function clearAllRefPhotos() {
  state.refPhotos = [];
  state.activeRefPhotoIndex = 0;
  state.refTagBarOpen = false;
  renderRefPhotoSlot();
  syncAllPrompts(true);
}

export async function handleRefPhotoFiles(rawFiles) {
  const files = Array.from(rawFiles || []).filter((f) => f && String(f.type || '').startsWith('image/'));
  if (files.length === 0) return;

  const remaining = MAX_REF_PHOTOS - state.refPhotos.length;
  if (remaining <= 0) {
    const f = files[0];
    const dataUrl = await readFileAsDataURL(f, 1024);
    const img = await loadImage(dataUrl);
    const targetIdx = Math.max(0, Math.min(MAX_REF_PHOTOS - 1, state.activeRefPhotoIndex));
    state.refPhotos[targetIdx] = {
      ...state.refPhotos[targetIdx],
      id: `ref-${++refPhotoSeq}`,
      dataUrl,
      img,
      name: f.name || '',
    };
    if (files.length > 1) showToast(`最多支持 ${MAX_REF_PHOTOS} 张猫照参考，已替换当前选中猫照`);
  } else {
    const accepted = files.slice(0, remaining);
    if (files.length > remaining) showToast(`最多支持放入 ${MAX_REF_PHOTOS} 张自家猫照`);
    for (const file of accepted) {
      const dataUrl = await readFileAsDataURL(file, 1024);
      const img = await loadImage(dataUrl);
      const wasEmpty = state.refPhotos.length === 0;
      state.refPhotos.push({
        id: `ref-${++refPhotoSeq}`,
        dataUrl,
        img,
        tag: '',
        name: file.name || '',
      });
      state.activeRefPhotoIndex = state.refPhotos.length - 1;
      if (wasEmpty) {
        if (!state.colorTouched) $('inp-cat-color').value = sampleDominantCatColor(img, '#5A6B5C');
        if (!$('inp-cat-name').value.trim()) {
          const clean = (file.name || '').replace(/\.[^.]+$/, '').replace(/[-_0-9]+$/g, '').trim().slice(0, 10);
          if (clean && !/^(img|image|photo|screenshot|wechat|dsc)/i.test(clean)) $('inp-cat-name').value = clean;
        }
      }
    }
  }
  renderRefPhotoSlot();
  syncAllPrompts(true);
}

function extractKeyedPoseMap(res = {}) {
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
  return map;
}

async function setCellDataUrl(idx, rawUrl) {
  const cell = state.cells[idx];
  if (!cell) return;
  const cleanUrl = toDataUrl(rawUrl);
  if (!cleanUrl) { Object.assign(cell, makeEmptyCell()); updatePoseCellDom(idx); return; }
  try {
    const img = await loadImage(cleanUrl, true), bounds = detectAlphaBounds(img);
    if (bounds.empty) Object.assign(cell, makeEmptyCell());
    else Object.assign(cell, { dataUrl: cleanUrl, img, bounds });
  } catch { Object.assign(cell, makeEmptyCell()); }
  updatePoseCellDom(idx);
}

function setActiveBatch(bIdx, { focusFirstCell = false } = {}) {
  const clamped = Math.max(0, Math.min(BATCH_META.length - 1, Number(bIdx) || 0));
  state.activeBatch = clamped;
  state.singleCellPasteArmedUntil = 0;
  if (clamped >= 3 && state.activeExtBatch !== clamped) {
    state.activeExtBatch = clamped;
    buildExtPoseGridDom();
  }
  $('batch-messy-card').hidden = true;
  $('batch-status-msg').hidden = true;
  if (focusFirstCell) {
    const firstSlot = getBatchSlots(clamped)[0];
    if (firstSlot) selectPoseCell(firstSlot.index, true);
  }
  renderStudioState();
}

async function openCatInRefiner(pack, variant) {
  switchTab('create'); setCreateMode('batches');
  state.editingCat = { packId: pack.id, packName: pack.name || '我的猫咪', variantId: variant.id, name: variant.name || '猫咪', isTemplate: Boolean(pack.isTemplate) };
  if (state.styleRefCat && state.styleRefCat.packId === pack.id && state.styleRefCat.variantId === variant.id) {
    state.styleRefCat = null;
    renderStyleChips();
    syncStylePreview();
  }
  $('inp-cat-name').value = variant.name || '';
  if (variant.color && /^#[0-9a-fA-F]{6}$/.test(variant.color)) { $('inp-cat-color').value = variant.color; state.colorTouched = true; }
  $('editing-banner').hidden = false; $('editing-label').textContent = `正在编辑：${variant.name}`;
  setStatus('batch-status-msg', '正在载入该猫咪已就位的核心与扩展动作…');
  try {
    const res = await api(`/api/workshop/cat-poses?packId=${encodeURIComponent(pack.id)}&variantId=${encodeURIComponent(variant.id)}`);
    const keyMap = extractKeyedPoseMap(res);
    if (res.color && /^#[0-9a-fA-F]{6}$/.test(res.color)) $('inp-cat-color').value = res.color;
    await Promise.all(POSE_SLOTS.map((slot) => setCellDataUrl(slot.index, keyMap[slot.key] || '')));
    state.lastNormalizedSig = computeFilledFramesSignature();
    setNormStatusNote(countTotalFilled() > 0 ? '已自动统一大小' : '');
    const nextCore = [0, 1, 2].find((b) => countBatchFilled(b) < 4) ?? 0;
    state.activeBatch = nextCore;
    const firstExt = EXT_BATCHES.map((b) => b.index).find((b) => countBatchFilled(b) > 0);
    state.activeExtBatch = firstExt ?? 3;
    buildExtPoseGridDom();
    const firstFilled = state.cells.findIndex((c) => Boolean(c.img));
    selectPoseCell(firstFilled >= 0 ? firstFilled : 0, false);
    state.previewMode = 'idle'; syncAllPrompts(true); renderStudioState(); triggerStageBounce();
    const [coreN, extN] = [countCoreFilled(), countExtFilled()];
    setStatus('batch-status-msg', `已载入「${variant.name}」（核心 ${coreN}/12${extN ? ` · 扩展 ${extN} 格` : ''}），可随时补画核心批次或扩展动作`, 'ok');
  } catch (err) { setStatus('batch-status-msg', err.message, 'err'); }
}

function resetStudioToNewCat() {
  state.editingCat = null; $('editing-banner').hidden = true;
  state.styleRefCat = null;
  $('inp-cat-name').value = ''; $('inp-cat-traits').value = ''; $('inp-cat-color').value = '#5A6B5C';
  state.colorTouched = false;
  state.refPhotos = []; state.activeRefPhotoIndex = 0; state.refTagBarOpen = false;
  renderRefPhotoSlot();
  state.cells = Array.from({ length: POSE_SLOTS.length }, makeEmptyCell);
  state.singleCat = makeEmptyCell();
  state.lastNormalizedSig = '';
  setNormStatusNote('');
  state.selectedCell = -1; state.activeBatch = 0; state.activeExtBatch = 3;
  state.batchPromptEdited = Array(BATCH_META.length).fill(false);
  state.singlePromptEdited = false;
  $('cell-refiner').hidden = true; $('batch-status-msg').hidden = true; $('batch-messy-card').hidden = true;
  $('single-status-msg').hidden = true; $('single-messy-card').hidden = true;
  buildCorePoseGridDom(); buildExtPoseGridDom(); renderStyleChips(); syncStylePreview(); syncAllPrompts(true); renderStudioState();
}

function setCreateMode(mode) {
  state.createMode = mode === 'single' ? 'single' : 'batches';
  const isBatch = state.createMode === 'batches';
  $('btn-mode-batches').classList.toggle('is-active', isBatch); $('btn-mode-batches').setAttribute('aria-selected', String(isBatch));
  $('btn-mode-single').classList.toggle('is-active', !isBatch); $('btn-mode-single').setAttribute('aria-selected', String(!isBatch));
  $('pane-batches-left').hidden = !isBatch; $('pane-single-left').hidden = isBatch; $('poses-panel').hidden = !isBatch;
  renderStudioState();
  redrawStageImmediate();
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
      role: 'radio',
      'aria-checked': String(active),
      title: `${preset.label} · ${preset.tag}`,
      onclick: () => {
        closeFloatingMenu();
        state.styleRefCat = null;
        state.styleId = preset.id;
        renderStyleChips();
        syncStylePreview();
        syncAllPrompts(true);
        if (preset.id === 'custom') $('inp-custom-style')?.focus();
      },
    }, preset.label));
  }
}

function syncAllPrompts(force = false) {
  const [catName, traits, customStyle, hasPhoto, locked, isEditingLocked] = [
    $('inp-cat-name').value,
    $('inp-cat-traits').value,
    $('inp-custom-style').value,
    state.refPhotos.length > 0 || Boolean(state.refPhotoUrl),
    hasLockedCatRef(),
    Boolean(state.editingCat),
  ];
  for (let b = 0; b < BATCH_META.length; b++) {
    if (force || !state.batchPromptEdited[b]) {
      state.batchPromptDrafts[b] = buildBatchPrompt({
        batchIndex: b,
        catName,
        styleId: state.styleId,
        customStyle,
        styleRefCat: state.styleRefCat,
        traits,
        hasPhoto,
        hasLockedRef: locked,
        isEditingLocked,
        refPhotos: state.refPhotos,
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
      catName,
      styleId: state.styleId,
      customStyle,
      styleRefCat: state.styleRefCat,
      traits,
      hasPhoto,
      refPhotos: state.refPhotos,
    });
    $('txt-single-prompt').value = singleText;
    $('single-prompt-count').textContent = `当前指令 ${singleText.length} 字`;
    if (force) { state.singlePromptEdited = false; $('btn-reset-single-prompt').hidden = true; }
  }
}

function renderBatchTabsAndRelay() {
  const tabsWrap = $('batch-tabs');
  tabsWrap.innerHTML = '';
  for (const meta of CORE_BATCHES) {
    const filled = countBatchFilled(meta.index), [done, active] = [filled === 4, meta.index === state.activeBatch];
    tabsWrap.appendChild(h('button', { type: 'button', className: `batch-tab${active ? ' is-active' : ''}`, role: 'tab', 'aria-selected': String(active), onclick: () => setActiveBatch(meta.index) },
      h('div', { className: 'batch-tab-top' }, h('span', { className: 'batch-tab-num' }, meta.shortTitle), h('span', { className: `batch-tab-count${done ? ' is-done' : ''}` }, done && h('span', { className: 'batch-done-dot' }), `${filled}/4`)),
      h('span', { className: 'batch-tab-sub' }, meta.subtitle)
    ));
  }

  const extWrap = $('ext-batch-pills'), rightPills = $('ext-right-pills');
  extWrap.innerHTML = ''; rightPills.innerHTML = '';
  for (const meta of EXT_BATCHES) {
    const filled = countBatchFilled(meta.index), [done, activeLeft, activeRight] = [filled === 4, meta.index === state.activeBatch, meta.index === state.activeExtBatch];
    extWrap.appendChild(h('button', {
      type: 'button',
      className: `ext-pill${activeLeft ? ' is-active' : ''}${filled > 0 ? ' has-frames' : ''}`,
      role: 'tab',
      'aria-selected': String(activeLeft),
      title: `${meta.shortTitle}（${meta.subtitle}）`,
      onclick: () => setActiveBatch(meta.index),
    },
      h('span', {}, meta.shortPill || meta.shortTitle),
      filled > 0 && h('span', { className: `ext-pill-meta${done ? ' is-done' : ''}` }, done && h('span', { className: 'batch-done-dot' }), `${filled}/4`)
    ));
    rightPills.appendChild(h('button', {
      type: 'button',
      className: `ext-mini-pill${activeRight ? ' is-active' : ''}${filled > 0 ? ' has-frames' : ''}`,
      role: 'tab', 'aria-selected': String(activeRight),
      title: `查看「${meta.shortTitle}」四格槽位`,
      onclick: () => {
        state.activeExtBatch = meta.index;
        buildExtPoseGridDom();
        setActiveBatch(meta.index);
      },
    },
      h('span', {}, meta.shortPill || meta.shortTitle),
      filled > 0 && h('span', { className: `ext-pill-meta${done ? ' is-done' : ''}` }, done && h('span', { className: 'batch-done-dot' }), `${filled}/4`)
    ));
  }

  const [curMeta, locked, isEditingLocked] = [BATCH_META[state.activeBatch], hasLockedCatRef(), Boolean(state.editingCat)];
  const batchLocked = locked && (state.activeBatch > 0 || isEditingLocked);
  $('batch-guide-text').textContent = state.activeBatch === 0
    ? (batchLocked ? curMeta.guideLocked : curMeta.guideNew)
    : (batchLocked ? curMeta.guideLocked : curMeta.guideUnlocked);
  const subEl = $('batch-subnote');
  subEl.textContent = curMeta.subnote || '';
  subEl.hidden = !curMeta.subnote;

  $('lbl-download-ref').textContent = batchLocked ? '下载角色锁定图' : '下载本批参考图';
  $('lbl-batch-drop-main').textContent = `把「${curMeta.shortTitle} · ${curMeta.subtitle}」画好的 2×2 四格图拖到这里，或按 ${KBD_PASTE} 粘贴`;

  const tagsWrap = $('batch-pose-tags');
  tagsWrap.innerHTML = '';
  getBatchSlots(state.activeBatch).forEach((slot) => {
    const filled = Boolean(state.cells[slot.index]?.img);
    tagsWrap.appendChild(h('button', {
      type: 'button',
      className: `quad-tag${filled ? ' is-filled' : ''}`,
      title: `点击在右侧选中「${slot.full}」`,
      onclick: () => selectPoseCell(slot.index, true),
    }, `${slot.corner} · `, h('strong', {}, slot.full)));
  });

  POSE_SLOTS.forEach((s) => $(`pose-cell-${s.index}`)?.classList.toggle('is-in-batch', s.batch === state.activeBatch));
  syncAllPrompts(false);
}

function syncStageHeaderNote() {
  syncStageChrome();
}

function renderMotionPills() {
  const wrap = $('stage-motion-bar');
  wrap.innerHTML = '';
  PREVIEW_MODES.forEach((m) => wrap.appendChild(h('button', {
    type: 'button',
    className: `motion-pill${state.previewMode === m.id ? ' is-active' : ''}`,
    onclick: () => {
      state.previewMode = m.id;
      renderMotionPills(); syncStageHeaderNote(); triggerStageBounce();
    },
  }, m.label)));
  syncStageHeaderNote();
}

function createPoseCellButton(slot) {
  const cellEl = h('button', { type: 'button', id: `pose-cell-${slot.index}`, className: 'pose-cell', title: `${slot.full}（${BATCH_META[slot.batch]?.shortTitle || ''} · ${slot.corner}）`, onclick: () => selectPoseCell(slot.index, true) },
    h('div', { className: 'pose-thumb-box', id: `pose-box-${slot.index}` }),
    h('span', { className: 'pose-cell-lbl' }, slot.short)
  );
  cellEl.ondragover = (e) => { e.preventDefault(); cellEl.classList.add('is-dragover'); };
  cellEl.ondragleave = () => cellEl.classList.remove('is-dragover');
  cellEl.ondrop = async (e) => {
    e.preventDefault(); cellEl.classList.remove('is-dragover');
    const f = Array.from(e.dataTransfer?.files || []).find((x) => x.type.startsWith('image/'));
    if (f) { selectPoseCell(slot.index, false); await replaceSingleCellWithFile(slot.index, f); }
  };
  return cellEl;
}

function buildCorePoseGridDom() {
  const grid = $('pose-cells-grid');
  grid.innerHTML = '';
  for (const slot of POSE_SLOTS.filter((s) => s.isCore)) {
    grid.appendChild(createPoseCellButton(slot));
    updatePoseCellDom(slot.index);
  }
}

function buildExtPoseGridDom() {
  const grid = $('ext-pose-cells-grid');
  grid.innerHTML = '';
  for (const slot of getBatchSlots(state.activeExtBatch)) {
    grid.appendChild(createPoseCellButton(slot));
    updatePoseCellDom(slot.index);
  }
}

function updatePoseCellDom(idx) {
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

function selectPoseCell(idx, syncMode = true) {
  if (idx >= 12 && idx < POSE_SLOTS.length) {
    const slotBatch = POSE_SLOTS[idx].batch;
    if (state.activeExtBatch !== slotBatch) {
      state.activeExtBatch = slotBatch;
      buildExtPoseGridDom();
      renderBatchTabsAndRelay();
    }
  }
  state.selectedCell = idx;
  POSE_SLOTS.forEach((s) => $(`pose-cell-${s.index}`)?.classList.toggle('is-selected', s.index === idx));
  if (idx < 0 || idx >= POSE_SLOTS.length) {
    $('cell-refiner').hidden = true; syncStageHeaderNote(); return;
  }
  const [slot, meta] = [POSE_SLOTS[idx], BATCH_META[POSE_SLOTS[idx].batch]];
  if (syncMode) {
    state.previewMode = slot.mode;
    renderMotionPills();
  }
  $('cell-refiner').hidden = false;
  $('refiner-title').textContent = `当前动作：${slot.full}（${meta.shortTitle} · ${slot.corner}）`;
  $('refiner-status').hidden = true;
  syncRefinerToolButtons();
}

function syncRefinerToolButtons() {
  $('btn-cell-clear').disabled = !state.cells[state.selectedCell]?.img;
  syncStageHeaderNote();
}

function updateCommitBarAndStageHint() {
  const btn = $('btn-commit-main');
  if (state.createMode === 'single') {
    const ready = Boolean(state.singleCat.img);
    btn.disabled = !ready;
    btn.textContent = ready ? '送上桌面陪伴我' : '贴入 1 张猫咪全身图即可送上桌面';
    syncStageChrome();
    return;
  }
  const [coreN, extN, totalN] = [countCoreFilled(), countExtFilled(), countTotalFilled()];
  $('poses-count-label').textContent = extN > 0 ? `核心 ${coreN}/12 · 扩展 +${extN}` : `核心 ${coreN}/12 · 点任意格替换`;
  if (totalN < 1 && !state.normalizingPoses) setNormStatusNote('');
  btn.disabled = totalN < 1;
  if (totalN < 1) {
    btn.textContent = '贴入至少 1 批动作图即可送上桌面';
  } else {
    const detail = coreN >= 12
      ? (extN > 0 ? `12 核心 + ${extN} 扩展动作` : '12/12 核心完整动作')
      : `核心 ${coreN}/12${extN > 0 ? ` + 扩展 ${extN} 格` : ''}`;
    btn.textContent = state.editingCat ? `保存修改并更新桌面（${detail}）` : `送上桌面（${detail}）`;
  }
  syncStageChrome();
}

const renderStudioState = () => { renderBatchTabsAndRelay(); renderMotionPills(); syncRefinerToolButtons(); updateCommitBarAndStageHint(); };

function pickLockedReferenceFrames() {
  const candidates = [
    ['idle_open', '正面端坐基准'],
    ['walk_right_0', '侧面步态基准'],
    ['idle_blink', '表情与脸型基准'],
    ['read', '趴卧比例基准'],
    ['wave', '正面互动基准'],
    ['walk_left_0', '左侧花纹基准'],
    ['tilt', '头身比例基准'],
    ['sleep', '蜷缩体量基准'],
  ];
  const out = [];
  for (const [k, label] of candidates) {
    const c = getCellByKey(k);
    if (c?.img) out.push({ img: c.img, label });
    if (out.length >= 4) break;
  }
  return out;
}

export const buildCurrentReferenceDataUrl = async (forBatchIndex = state.activeBatch, { singleMode = false } = {}) => {
  const isSingle = Boolean(singleMode || state.createMode === 'single');
  return composeReferencePngDataUrl({
    batchIndex: isSingle ? 0 : forBatchIndex,
    catName: $('inp-cat-name').value,
    demoImg: await ensureDemoThumbLoaded(state.styleId),
    userPhotos: state.refPhotos,
    userPhotoImg: state.refPhotos[0]?.img || state.refPhotoImg,
    lockedFrames: isSingle ? [] : pickLockedReferenceFrames(),
    isEditingLocked: isSingle ? false : Boolean(state.editingCat),
  });
};

async function downloadBatchReferencePng(forBatchIndex = state.activeBatch, { singleMode = false } = {}) {
  const isSingle = Boolean(singleMode || state.createMode === 'single');
  const effBatch = isSingle ? 0 : forBatchIndex;
  const meta = BATCH_META[effBatch] || BATCH_META[0];
  const dataUrl = await buildCurrentReferenceDataUrl(effBatch, { singleMode: isSingle });
  const name = ($('inp-cat-name').value.trim() || '猫咪').replace(/[\\/:*?"<>|]/g, '');
  const isEditingLocked = isSingle ? false : Boolean(state.editingCat);
  const isLocked = !isSingle && (effBatch > 0 || isEditingLocked) && hasLockedCatRef();
  const suffix = isLocked ? `角色锁定图-${meta.shortTitle}` : `${meta.shortTitle}参考图`;
  const a = h('a', { href: dataUrl, download: `${name}-${suffix}.png` });
  document.body.appendChild(a); a.click(); a.remove();
  showToast('参考图已开始下载，发给生图工具时请一并附上');
}

export async function autoNormalizeFilledPoses() {
  if (state.normalizingPromise) {
    await state.normalizingPromise;
  }
  const filledSlots = POSE_SLOTS.filter((s) => Boolean(state.cells[s.index]?.dataUrl));
  if (filledSlots.length < 1) {
    state.lastNormalizedSig = '';
    setNormStatusNote('');
    return false;
  }
  const preSig = computeFilledFramesSignature();
  if (preSig === state.lastNormalizedSig) {
    setNormStatusNote('已自动统一大小');
    return true;
  }

  const runTask = (async () => {
    state.normalizingPoses = true;
    setNormStatusNote('正在自动统一大小…');
    try {
      const curFilled = POSE_SLOTS.filter((s) => Boolean(state.cells[s.index]?.dataUrl));
      if (curFilled.length < 1) {
        state.lastNormalizedSig = '';
        setNormStatusNote('');
        return false;
      }
      const poseItems = curFilled.map((s) => ({ key: s.key, imageBase64: state.cells[s.index].dataUrl }));
      const framesMap = Object.fromEntries(poseItems.map((it) => [it.key, it.imageBase64]));
      const anchorKey = state.cells[0]?.dataUrl ? 'idle_open' : poseItems[0].key;
      const res = await postJson('/api/workshop/normalize-poses', { anchorKey, frames: framesMap, poses: poseItems });
      const keyMap = extractKeyedPoseMap(res);
      const updates = [];
      for (const s of curFilled) {
        if (keyMap[s.key]) updates.push(setCellDataUrl(s.index, keyMap[s.key]));
      }
      if (updates.length === 0 && Array.isArray(res.poses) && res.poses.length === curFilled.length) {
        curFilled.forEach((s, i) => {
          const u = extractPoseUrl(res.poses[i]);
          if (u) updates.push(setCellDataUrl(s.index, u));
        });
      }
      await Promise.all(updates);
      state.lastNormalizedSig = computeFilledFramesSignature();
      setNormStatusNote('已自动统一大小');
      return true;
    } catch {
      setNormStatusNote('');
      return false;
    } finally {
      state.normalizingPoses = false;
      state.normalizingPromise = null;
    }
  })();

  state.normalizingPromise = runTask;
  return runTask;
}

async function sliceIncomingBatchDataUrl(rawDataUrl, targetBatch = state.activeBatch) {
  if (!rawDataUrl) return;
  const meta = BATCH_META[targetBatch] || BATCH_META[0];
  const slots = getBatchSlots(targetBatch);
  $('batch-messy-card').hidden = true; $('batch-status-msg').hidden = true; $('batch-loading').hidden = false;
  try {
    const res = await postJson('/api/workshop/batch-slice', {
      imageBase64: rawDataUrl,
      batchIndex: targetBatch + 1,
      batchId: meta.id,
      keys: meta.keys,
    });
    const rawList = res.cells || res.poses || res.slices || res.images || (Array.isArray(res.frames) ? res.frames : []);
    const keyedFrames = (res.frames && typeof res.frames === 'object' && !Array.isArray(res.frames)) ? res.frames : {};
    const cellUrls = slots.map((slot, i) => {
      const matched = Array.isArray(rawList) ? rawList.find((it) => it && typeof it === 'object' && it.key === slot.key) : null;
      return extractPoseUrl(keyedFrames[slot.key] || matched || rawList[i]);
    });
    const autoColor = res.dominantColor || res.suggestedColor || '';
    if (!state.colorTouched && autoColor && /^#[0-9a-fA-F]{6}$/.test(autoColor)) $('inp-cat-color').value = autoColor;
    if (!meta.isCore && state.activeExtBatch !== targetBatch) { state.activeExtBatch = targetBatch; buildExtPoseGridDom(); }
    await Promise.all(slots.map((slot, k) => setCellDataUrl(slot.index, cellUrls[k] || '')));
    const normed = await autoNormalizeFilledPoses();
    const normTag = normed ? '（已自动统一大小）' : '';
    selectPoseCell(slots[0].index, true); syncAllPrompts(false); renderStudioState(); triggerStageBounce();
    const nextEmptyCore = [0, 1, 2].find((b) => countBatchFilled(b) < 4);
    if (meta.isCore && nextEmptyCore !== undefined && nextEmptyCore !== targetBatch) {
      setStatus('batch-status-msg', `${meta.shortTitle} 4 格已就位${normTag}，可继续切到「第 ${nextEmptyCore + 1} 批」或直接送上桌面`, 'ok');
    } else if (meta.isCore && nextEmptyCore === undefined) {
      setStatus('batch-status-msg', `核心 12 格已齐备${normTag}，可直接送上桌面，或点上方扩展动作按需补画`, 'ok');
    } else {
      setStatus('batch-status-msg', `${meta.title} 已切分就位${normTag}，点右侧槽位可按格替换`, 'ok');
    }
  } catch (err) {
    if (err.code === 'messy_photo' || err.status === 422) $('batch-messy-card').hidden = false;
    else setStatus('batch-status-msg', err.message, 'err');
  } finally { $('batch-loading').hidden = true; }
}
const handleBatchFile = async (file) => { if (file && file.type.startsWith('image/')) await sliceIncomingBatchDataUrl(await readFileAsDataURL(file, 2400), state.activeBatch); };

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
  const ctx = cv.getContext('2d');
  if (!ctx) return clean;
  ctx.imageSmoothingEnabled = true; ctx.imageSmoothingQuality = 'high';
  const fit = Math.min(172 / Math.max(1, bounds.sw), 188 / Math.max(1, bounds.sh));
  const [dw, dh] = [Math.max(1, Math.round(bounds.sw * fit)), Math.max(1, Math.round(bounds.sh * fit))];
  ctx.drawImage(img, bounds.sx, bounds.sy, bounds.sw, bounds.sh, Math.round((192 - dw) / 2), 200 - dh, dw, dh);
  return cv.toDataURL('image/png') || clean;
}

async function replaceSingleCellDataUrl(idx, rawDataUrl) {
  if (idx < 0 || idx >= POSE_SLOTS.length || !rawDataUrl) return;
  setStatus('refiner-status', '正在自动去底并统一比例…');
  try {
    const res = await postJson('/api/workshop/cutout', { imageBase64: rawDataUrl, normalizeCell: true });
    const cutUrl = res.fallbackClientCanvas
      ? toDataUrl(rawDataUrl)
      : toDataUrl(res.dataUrl || res.pngBase64 || res.imageBase64 || res.previewUrl || res.previewBase64 || rawDataUrl);
    const alignedUrl = await normalizeSingleCellDataUrl(cutUrl);
    if (!alignedUrl) throw new Error('未能识别到清晰猫咪轮廓，请换一张纯色底全身图再试');
    await setCellDataUrl(idx, alignedUrl);
    const normed = await autoNormalizeFilledPoses();
    renderStudioState(); triggerStageBounce();
    setStatus('refiner-status', `已更新「${POSE_SLOTS[idx].full}」${normed ? ' · 已自动统一大小' : ''}`, 'ok');
  } catch (err) {
    setStatus('refiner-status', (err.code === 'messy_photo' || err.status === 422) ? '这张像是实拍生活照，请先复制「本格单画指令」生成纯色底全身图再贴入' : err.message, 'err');
  }
}
const replaceSingleCellWithFile = async (idx, file) => { if (file && file.type.startsWith('image/')) await replaceSingleCellDataUrl(idx, await readFileAsDataURL(file, 1400)); };

async function previewSingleCatDataUrl(rawDataUrl) {
  if (!rawDataUrl) return;
  $('single-messy-card').hidden = true; $('single-status-msg').hidden = true; $('single-loading').hidden = false;
  try {
    const res = await postJson('/api/workshop/preview-cat', { imageBase64: rawDataUrl });
    const finalUrl = toDataUrl(res.previewUrl || res.dataUrl || res.previewBase64 || res.imageBase64 || res.pngBase64 || rawDataUrl);
    const autoColor = res.dominantColor || res.suggestedColor;
    if (!state.colorTouched && autoColor && /^#[0-9a-fA-F]{6}$/.test(autoColor)) $('inp-cat-color').value = autoColor;
    const img = await loadImage(finalUrl);
    state.singleCat = { dataUrl: finalUrl, img, bounds: detectAlphaBounds(img) };
    if (!state.colorTouched) $('inp-cat-color').value = sampleDominantCatColor(img, $('inp-cat-color').value);
    updateCommitBarAndStageHint(); triggerStageBounce();
  } catch (err) {
    if (err.code === 'messy_photo' || err.status === 422) $('single-messy-card').hidden = false;
    else setStatus('single-status-msg', err.message, 'err');
  } finally { $('single-loading').hidden = true; }
}
const handleSingleFile = async (file) => { if (file && file.type.startsWith('image/')) await previewSingleCatDataUrl(await readFileAsDataURL(file, 2048)); };

async function commitMainAction() {
  const name = $('inp-cat-name').value.trim() || (state.editingCat?.name || '新猫咪'), color = $('inp-cat-color').value || '#5A6B5C';
  const btn = $('btn-commit-main');
  btn.disabled = true; btn.textContent = '正在同步到桌面…';
  try {
    if (state.createMode === 'single') {
      if (!state.singleCat.dataUrl) return;
      await postJson('/api/workshop/import-cat', { name, packId: 'my-cats', packName: '我的猫咪', color, imageBase64: state.singleCat.dataUrl, activate: true });
      await syncState(); showToast(`「${name}」已跳上桌面陪伴你`); switchTab('gallery'); return;
    }
    let filledSlots = POSE_SLOTS.filter((s) => Boolean(state.cells[s.index]?.dataUrl));
    if (filledSlots.length < 1) return;
    if (state.normalizingPromise || computeFilledFramesSignature() !== state.lastNormalizedSig) {
      btn.textContent = '正在复核统一动作大小…';
      await autoNormalizeFilledPoses();
      btn.textContent = '正在同步到桌面…';
      filledSlots = POSE_SLOTS.filter((s) => Boolean(state.cells[s.index]?.dataUrl));
    }
    const edit = state.editingCat && !state.editingCat.isTemplate ? state.editingCat : null;
    const framesObj = Object.fromEntries(filledSlots.map((s) => [s.key, state.cells[s.index].dataUrl]));
    await postJson('/api/workshop/commit-batches', {
      packId: edit ? edit.packId : 'my-cats',
      packName: edit ? edit.packName : '我的猫咪',
      variantId: edit ? edit.variantId : '',
      name, variantName: name, color, activate: true,
      frames: framesObj,
    });
    await syncState();
    showToast(edit ? `已保存「${name}」并同步更新到桌面` : `「${name}」已跳上桌面陪伴你`);
    switchTab('gallery');
  } catch (err) {
    setStatus(state.createMode === 'single' ? 'single-status-msg' : 'batch-status-msg', err.message, 'err');
  } finally { btn.disabled = false; updateCommitBarAndStageHint(); }
}

// ── 右栏：活体动态试播舞台（空态多画风大黑示范 + 去尾爪底基线探测 + 柔化径向渐变接触阴影压合 + 10 模式） ──

const footContactCache = new WeakMap();
const demoBoundsCache = new WeakMap();

function getCachedDemoBounds(img) {
  if (!img || (typeof img !== 'object' && typeof img !== 'function')) return null;
  if (demoBoundsCache.has(img)) return demoBoundsCache.get(img);
  let bounds = null;
  try {
    const b = detectAlphaBounds(img);
    if (b && !b.empty) bounds = b;
  } catch {
    bounds = null;
  }
  demoBoundsCache.set(img, bounds);
  return bounds;
}

export function probeFootContact(img, sx = 0, sy = 0, sw = 0, sh = 0, isStdCell = false) {
  const nw = img?.naturalWidth || img?.width || 1;
  const nh = img?.naturalHeight || img?.height || 1;
  const cropW = sw > 0 ? sw : nw;
  const cropH = sh > 0 ? sh : nh;
  const fallback = { footYCore: isStdCell ? (200 / 208) : 0.98, footL: 0.24, footR: 0.76 };
  if (typeof document === 'undefined') return fallback;
  try {
    const sc = Math.min(1, 96 / Math.max(1, cropW, cropH));
    const cw = Math.max(8, Math.round(cropW * sc));
    const ch = Math.max(8, Math.round(cropH * sc));
    const cv = document.createElement('canvas');
    cv.width = cw; cv.height = ch;
    const ctx = cv.getContext('2d', { willReadFrequently: true });
    if (!ctx) return fallback;
    ctx.drawImage(img, sx, sy, cropW, cropH, 0, 0, cw, ch);
    const { data } = ctx.getImageData(0, 0, cw, ch);
    if (!data || data.length < cw * ch * 4) return fallback;

    const ALPHA_MIN = 24;
    let minX = cw, maxX = -1, minY = ch, maxY = -1;
    for (let y = 0; y < ch; y++) {
      const rowOff = y * cw * 4;
      for (let x = 0; x < cw; x++) {
        if (data[rowOff + x * 4 + 3] > ALPHA_MIN) {
          if (x < minX) minX = x;
          if (x > maxX) maxX = x;
          if (y < minY) minY = y;
          if (y > maxY) maxY = y;
        }
      }
    }
    if (maxX < minX || maxY < minY) return fallback;

    const bodyW = Math.max(1, maxX - minX + 1);
    const bodyH = Math.max(1, maxY - minY + 1);

    const torsoY0 = minY + Math.floor(bodyH * 0.15);
    const torsoY1 = Math.max(torsoY0, minY + Math.floor(bodyH * 0.68));
    const colHist = new Int32Array(cw);
    let torsoMass = 0, torsoXSum = 0;
    for (let y = torsoY0; y <= torsoY1; y++) {
      const rowOff = y * cw * 4;
      for (let x = minX; x <= maxX; x++) {
        if (data[rowOff + x * 4 + 3] > ALPHA_MIN) {
          colHist[x]++;
          torsoMass++;
          torsoXSum += x;
        }
      }
    }
    const torsoCenterX = torsoMass > 0 ? (torsoXSum / torsoMass) : ((minX + maxX) / 2);
    let qLowX = minX, qHighX = maxX;
    if (torsoMass >= 10) {
      let acc = 0;
      for (let x = minX; x <= maxX; x++) {
        acc += colHist[x];
        if (acc >= torsoMass * 0.06) { qLowX = x; break; }
      }
      acc = 0;
      for (let x = maxX; x >= minX; x--) {
        acc += colHist[x];
        if (acc >= torsoMass * 0.06) { qHighX = x; break; }
      }
    }

    const rowCounts = new Int32Array(ch);
    const rowSegs = Array.from({ length: ch }, () => []);
    for (let y = minY; y <= maxY; y++) {
      const rowOff = y * cw * 4;
      const segs = [];
      let cur = null, cnt = 0;
      for (let x = minX; x <= maxX; x++) {
        if (data[rowOff + x * 4 + 3] > ALPHA_MIN) {
          cnt++;
          if (!cur) cur = { x0: x, x1: x };
          else if (x - cur.x1 <= 2) cur.x1 = x;
          else { segs.push(cur); cur = { x0: x, x1: x }; }
        }
      }
      if (cur) segs.push(cur);
      rowCounts[y] = cnt;
      rowSegs[y] = segs;
    }

    const maxTailSegW = Math.max(2, bodyW * 0.19);
    const maxCenterCurlW = Math.max(2, bodyW * 0.15);
    const flankPad = bodyW * 0.035;
    const lookUpRows = Math.max(2, Math.round(bodyH * 0.13));

    const isTailSegment = (y, seg, segsOnRow) => {
      const segW = seg.x1 - seg.x0 + 1;
      if (segW > maxTailSegW) return false;
      if (segsOnRow.length >= 2) {
        const rowSpan = segsOnRow[segsOnRow.length - 1].x1 - segsOnRow[0].x0 + 1;
        if (rowSpan >= bodyW * 0.24 && seg.x0 >= qLowX - flankPad && seg.x1 <= qHighX + flankPad) return false;
      }
      const segCx = (seg.x0 + seg.x1) / 2;
      const outsideCorridor = (segCx < qLowX - flankPad || segCx > qHighX + flankPad)
        && Math.abs(segCx - torsoCenterX) > bodyW * 0.25;
      if (outsideCorridor) return true;
      if (segsOnRow.length === 1 && segW <= maxCenterCurlW) {
        const checkTop = Math.max(minY, y - lookUpRows);
        for (let uy = y - 1; uy >= checkTop; uy--) {
          if (rowCounts[uy] >= Math.max(segW * 2.5, bodyW * 0.35)) return true;
        }
      }
      return false;
    };

    const scanStopY = minY + Math.floor(bodyH * 0.56);
    let footRow = maxY;
    for (let y = maxY; y >= scanStopY; y--) {
      const segs = rowSegs[y];
      if (segs.length === 0) continue;
      const coreSegs = segs.filter((sg) => !isTailSegment(y, sg, segs));
      if (coreSegs.length > 0) {
        footRow = y;
        break;
      }
    }

    const tailDropCols = new Uint8Array(cw);
    const dropStart = footRow + Math.max(1, Math.round(bodyH * 0.025));
    for (let y = dropStart; y <= maxY; y++) {
      const segs = rowSegs[y];
      for (const sg of segs) {
        if (isTailSegment(y, sg, segs)) {
          for (let x = sg.x0; x <= sg.x1; x++) tailDropCols[x] = 1;
        }
      }
    }

    const bandTop = Math.max(minY, footRow - Math.max(1, Math.round(bodyH * 0.045)));
    let pawMinX = cw, pawMaxX = -1;
    for (let y = bandTop; y <= footRow; y++) {
      const segs = rowSegs[y];
      for (const sg of segs) {
        if (isTailSegment(y, sg, segs)) continue;
        for (let x = sg.x0; x <= sg.x1; x++) {
          if (!tailDropCols[x]) {
            if (x < pawMinX) pawMinX = x;
            if (x > pawMaxX) pawMaxX = x;
          }
        }
      }
    }
    if (pawMaxX < pawMinX) {
      pawMinX = qLowX;
      pawMaxX = qHighX;
    }

    const footYCore = Math.max(0.55, Math.min(1.0, (footRow + 1) / ch));
    const footL = Math.max(0.02, Math.min(0.92, pawMinX / cw));
    const footR = Math.max(footL + 0.12, Math.min(0.98, (pawMaxX + 1) / cw));
    return { footYCore, footL, footR };
  } catch {
    return fallback;
  }
}

export function getCachedFootContact(img, sx = 0, sy = 0, sw = 0, sh = 0, isStdCell = false) {
  const fallback = { footYCore: isStdCell ? (200 / 208) : 0.98, footL: 0.24, footR: 0.76 };
  if (!img || (typeof img !== 'object' && typeof img !== 'function')) return fallback;
  const cacheKey = `${sx},${sy},${sw},${sh},${isStdCell ? 1 : 0}`;
  const hit = footContactCache.get(img);
  if (hit && hit.key === cacheKey) return hit.metrics;
  const metrics = probeFootContact(img, sx, sy, sw, sh, isStdCell);
  footContactCache.set(img, { key: cacheKey, metrics });
  return metrics;
}

function triggerStageBounce() {
  state.bounceAt = performance.now();
  state.hearts.push({ x: 130 + (Math.random() - 0.5) * 34, y: 52, born: state.bounceAt });
  if (state.hearts.length > 6) state.hearts.shift();
}

function pickGazeSprite(base, angleRad) {
  const hasK = (k) => { const c = getCellByKey(k); return c?.img ? c : null; };
  const tryKey = (k, mirrorKey = '') => {
    const direct = hasK(k);
    if (direct) return { img: direct.img, bounds: direct.bounds, flip: false, isFallbackSingle: false };
    if (mirrorKey) {
      const mir = hasK(mirrorKey);
      if (mir) return { img: mir.img, bounds: mir.bounds, flip: true, isFallbackSingle: false };
    }
    return null;
  };
  const oct = ((Math.round(angleRad / (Math.PI / 4)) % 8) + 8) % 8;
  const plans = [
    [['gaze_right', 'gaze_left'], ['gaze_ur', 'gaze_ul'], ['gaze_dr', 'gaze_dl']],
    [['gaze_dr', 'gaze_dl'], ['gaze_right', 'gaze_left'], ['gaze_down', '']],
    [['gaze_down', ''], ['gaze_dr', ''], ['gaze_dl', ''], ['read', '']],
    [['gaze_dl', 'gaze_dr'], ['gaze_left', 'gaze_right'], ['gaze_down', '']],
    [['gaze_left', 'gaze_right'], ['gaze_ul', 'gaze_ur'], ['gaze_dl', 'gaze_dr']],
    [['gaze_ul', 'gaze_ur'], ['gaze_left', 'gaze_right'], ['gaze_up', '']],
    [['gaze_up', ''], ['gaze_ur', ''], ['gaze_ul', '']],
    [['gaze_ur', 'gaze_ul'], ['gaze_up', ''], ['gaze_right', 'gaze_left']],
  ];
  for (const [k, mk] of plans[oct]) {
    const found = tryKey(k, mk);
    if (found) return found;
  }
  const tiltC = hasK('tilt');
  if (tiltC && (oct === 0 || oct === 4)) return { img: tiltC.img, bounds: tiltC.bounds, flip: oct === 4, isFallbackSingle: false };
  return { img: base.img, bounds: base.bounds, flip: false, isFallbackSingle: true };
}

export const YARN_STAGE_DURATIONS = [0.28, 0.25, 0.26, 0.28];
const YARN_TOTAL_DUR = YARN_STAGE_DURATIONS.reduce((a, b) => a + b, 0);

export function pickStageSprite(now, t, W = 260) {
  if (state.createMode === 'single') {
    return state.singleCat.img ? { img: state.singleCat.img, bounds: state.singleCat.bounds, flip: false, isFallbackSingle: true } : null;
  }
  const hasK = (k) => { const c = getCellByKey(k); return c?.img ? c : null; };
  const baseKey = hasK('idle_open') ? 'idle_open' : (POSE_SLOTS.find((s) => Boolean(state.cells[s.index]?.img))?.key || '');
  const base = baseKey ? getCellByKey(baseKey) : null;
  if (!base?.img) return null;

  const pickK = (k, altK = 'idle_open') => {
    if (hasK(k)) return { cell: hasK(k), key: k };
    if (hasK(altK)) return { cell: hasK(altK), key: altK };
    return { cell: base, key: baseKey };
  };

  switch (state.previewMode) {
    case 'walk':
    case 'run': {
      const isRun = state.previewMode === 'run';
      const [freq, fps] = isRun ? [2.15, 11.2] : [1.15, 6.2];
      const dirRight = Math.cos(t * freq) >= 0;
      const rightSeq = ['walk_right_0', 'walk_right_1', 'walk_right_2', 'walk_right_3'].map(hasK).filter(Boolean);
      const leftSeq = ['walk_left_0', 'walk_left_1', 'walk_left_2', 'walk_left_3'].map(hasK).filter(Boolean);
      const stepIdx = Math.floor(t * fps);
      if (dirRight) {
        if (rightSeq.length >= 2) {
          const c = rightSeq[stepIdx % rightSeq.length];
          return { img: c.img, bounds: c.bounds, flip: false, isFallbackSingle: false, multiStep: true };
        }
        const c = (stepIdx % 2 === 0 && rightSeq[0]) ? rightSeq[0] : (rightSeq[0] || base);
        return { img: c.img, bounds: c.bounds, flip: false, isFallbackSingle: rightSeq.length === 0, multiStep: false };
      }
      if (leftSeq.length >= 2) {
        const c = leftSeq[stepIdx % leftSeq.length];
        return { img: c.img, bounds: c.bounds, flip: false, isFallbackSingle: false, multiStep: true };
      }
      if (leftSeq.length === 1) return { img: leftSeq[0].img, bounds: leftSeq[0].bounds, flip: false, isFallbackSingle: false, multiStep: false };
      if (rightSeq.length >= 2) {
        const c = rightSeq[stepIdx % rightSeq.length];
        return { img: c.img, bounds: c.bounds, flip: true, isFallbackSingle: false, multiStep: true };
      }
      const rb = rightSeq[0] || base;
      return { img: rb.img, bounds: rb.bounds, flip: true, isFallbackSingle: rightSeq.length === 0, multiStep: false };
    }
    case 'read': {
      const { cell: c } = pickK('read');
      return { img: c.img, bounds: c.bounds, flip: false, isFallbackSingle: !hasK('read') };
    }
    case 'yarn': {
      const yarnKeys = ['yarn_0', 'yarn_1', 'yarn_2', 'yarn_3'];
      const yarnFrames = yarnKeys.map(hasK);
      const hasAnyYarn = yarnFrames.some(Boolean);
      let rem = ((t % YARN_TOTAL_DUR) + YARN_TOTAL_DUR) % YARN_TOTAL_DUR;
      let phaseIdx = 0;
      for (let i = 0; i < 4; i++) {
        if (rem < YARN_STAGE_DURATIONS[i]) { phaseIdx = i; break; }
        rem -= YARN_STAGE_DURATIONS[i];
      }
      if (hasAnyYarn) {
        let pickIdx = phaseIdx;
        if (!yarnFrames[pickIdx]) {
          pickIdx = -1;
          for (let j = phaseIdx - 1; j >= 0; j--) {
            if (yarnFrames[j]) { pickIdx = j; break; }
          }
          if (pickIdx < 0) pickIdx = yarnFrames.findIndex(Boolean);
        }
        const avail = (pickIdx >= 0 && yarnFrames[pickIdx]) || base;
        const usedKey = (pickIdx >= 0 && yarnFrames[pickIdx]) ? yarnKeys[pickIdx] : baseKey;
        return { img: avail.img, bounds: avail.bounds, key: usedKey, flip: false, isFallbackSingle: false, hasRealYarn: true, yarnPhase: phaseIdx };
      }
      const { cell: fb, key: fbKey } = phaseIdx % 2 === 0 ? pickK('wave', 'read') : pickK('read', 'tilt');
      return { img: fb.img, bounds: fb.bounds, key: fbKey, flip: false, isFallbackSingle: true, hasRealYarn: false, yarnPhase: phaseIdx };
    }
    case 'gaze': {
      const ptr = state.stagePointer;
      const [tx, ty] = ptr.active ? [ptr.x, ptr.y] : [W / 2 + Math.cos(t * 1.25) * 76, 78 + Math.sin(t * 1.25) * 52];
      const [dx, dy] = [tx - W / 2, ty - 86];
      if (Math.hypot(dx, dy) < 10) return { img: base.img, bounds: base.bounds, flip: false, isFallbackSingle: false, gazeTarget: { x: tx, y: ty } };
      return { ...pickGazeSprite(base, Math.atan2(dy, dx)), gazeTarget: { x: tx, y: ty } };
    }
    case 'wave': {
      const cyc = ((t % 2.4) + 2.4) % 2.4;
      let chosen = base, chosenKey = baseKey, waveStage = 'start';
      if (cyc < 0.42) {
        waveStage = 'start';
        chosen = hasK('idle_open') || base;
        chosenKey = hasK('idle_open') ? 'idle_open' : baseKey;
      } else if (cyc < 1.56) {
        waveStage = 'wave';
        const p = pickK('wave');
        chosen = p.cell; chosenKey = p.key;
      } else if (cyc < 1.84) {
        waveStage = 'blink';
        if (hasK('idle_blink')) { chosen = hasK('idle_blink'); chosenKey = 'idle_blink'; }
        else { const p = pickK('wave'); chosen = p.cell; chosenKey = p.key; }
      } else {
        waveStage = 'rest';
        chosen = hasK('idle_open') || base;
        chosenKey = hasK('idle_open') ? 'idle_open' : baseKey;
      }
      return { img: chosen.img, bounds: chosen.bounds, key: chosenKey, flip: false, isFallbackSingle: !hasK('wave'), waveStage };
    }
    case 'jump': {
      const totalCyc = 4.4;
      const cyc = ((t % totalCyc) + totalCyc) % totalCyc;
      const crouchC = hasK('jump_crouch');
      const hopC = hasK('jump_hop');
      const leapC = hasK('jump_leap') || hasK('jump');
      const leapKey = hasK('jump_leap') ? 'jump_leap' : (hasK('jump') ? 'jump' : baseKey);
      const landC = hasK('jump_land');

      const isFirstHop = cyc < 0.95;
      const isRightLeap = cyc >= 0.95 && cyc < 2.20;
      const isSecondHop = cyc >= 2.20 && cyc < 3.15;

      if (isFirstHop || isSecondHop) {
        const u = (isFirstHop ? cyc : (cyc - 2.20)) / 0.95;
        const xOff = isFirstHop ? -24 : 24;
        let chosen = base, chosenKey = baseKey, jumpStage = 'rest';
        if (u < 0.22) {
          jumpStage = 'crouch';
          if (crouchC) { chosen = crouchC; chosenKey = 'jump_crouch'; }
        } else if (u < 0.70) {
          jumpStage = 'hop';
          if (hopC) { chosen = hopC; chosenKey = 'jump_hop'; }
        } else if (u < 0.88) {
          jumpStage = 'land';
          if (landC) { chosen = landC; chosenKey = 'jump_land'; }
        }
        return {
          img: chosen.img, bounds: chosen.bounds, key: chosenKey,
          flip: false, isFallbackSingle: !hopC && !leapC,
          jumpKind: 'hop', jumpStage, jumpProgress: u, jumpXOffset: xOff,
          hasRealCrouch: Boolean(crouchC), hasRealLand: Boolean(landC),
        };
      }

      const dir = isRightLeap ? 1 : -1;
      const dirFlip = dir < 0;
      const u = (isRightLeap ? (cyc - 0.95) : (cyc - 3.15)) / 1.25;
      const [fromX, toX] = isRightLeap ? [-24, 24] : [24, -24];
      let chosen = base, chosenKey = baseKey, jumpStage = 'rest', flip = false, xOff = toX;

      if (u < 0.22) {
        jumpStage = 'crouch';
        xOff = fromX;
        if (crouchC) { chosen = crouchC; chosenKey = 'jump_crouch'; flip = dirFlip; }
      } else if (u < 0.74) {
        jumpStage = 'leap';
        const airT = (u - 0.22) / 0.52;
        xOff = fromX + (toX - fromX) * airT;
        if (leapC) { chosen = leapC; chosenKey = leapKey; flip = dirFlip; }
      } else if (u < 0.92) {
        jumpStage = 'land';
        xOff = toX;
        if (landC) { chosen = landC; chosenKey = 'jump_land'; flip = dirFlip; }
      } else {
        jumpStage = 'rest';
        xOff = toX;
      }

      return {
        img: chosen.img, bounds: chosen.bounds, key: chosenKey,
        flip, isFallbackSingle: !leapC,
        jumpKind: 'leap', jumpStage, jumpDir: dir, jumpProgress: u, jumpXOffset: xOff,
        hasRealCrouch: Boolean(crouchC), hasRealLand: Boolean(landC),
      };
    }
    case 'hold': {
      const { cell: c } = pickK('hold', 'jump');
      return { img: c.img, bounds: c.bounds, flip: false, isFallbackSingle: !hasK('hold') };
    }
    case 'sleep': {
      const { cell: c } = pickK('sleep', 'idle_blink');
      return { img: c.img, bounds: c.bounds, flip: false, isFallbackSingle: !hasK('sleep') };
    }
    default: {
      if (now < state.blinkUntil && hasK('idle_blink')) {
        const bl = hasK('idle_blink');
        return { img: bl.img, bounds: bl.bounds, flip: false, isFallbackSingle: false };
      }
      const cyc = Math.floor(t / 3.8) % 5;
      if (cyc === 2 && hasK('tilt')) { const tl = hasK('tilt'); return { img: tl.img, bounds: tl.bounds, flip: false, isFallbackSingle: false }; }
      if (cyc === 4 && hasK('gaze_up')) { const gz = hasK('gaze_up'); return { img: gz.img, bounds: gz.bounds, flip: false, isFallbackSingle: false }; }
      return { img: base.img, bounds: base.bounds, flip: false, isFallbackSingle: !hasK('idle_blink') };
    }
  }
}

export function computeSpriteBox(img, bounds) {
  const [nw, nh] = [img.naturalWidth || img.width || 1, img.naturalHeight || img.height || 1];
  if (nw === 192 && nh === 208) {
    const sc = 132 / 208;
    const foot = getCachedFootContact(img, 0, 0, 192, 208, true);
    return {
      isStdCell: true, sx: 0, sy: 0, sw: 192, sh: 208,
      dw: 192 * sc, dh: 208 * sc,
      footYCore: foot.footYCore, footL: foot.footL, footR: foot.footR,
    };
  }
  const b = bounds || { sx: 0, sy: 0, sw: nw, sh: nh };
  const foot = getCachedFootContact(img, b.sx, b.sy, b.sw, b.sh, false);
  const coreH = Math.max(1, b.sh * foot.footYCore);
  const fit = Math.min(118 / Math.max(1, b.sw), 118 / coreH);
  return {
    isStdCell: false, sx: b.sx, sy: b.sy, sw: b.sw, sh: b.sh,
    dw: b.sw * fit, dh: b.sh * fit,
    footYCore: foot.footYCore, footL: foot.footL, footR: foot.footR,
  };
}

export function drawContactShadow(ctx, box, { cx, groundY, liftY = 0, scaleX = 1, flip = false, isDark = false }) {
  const footL = box.footL ?? 0.24;
  const footR = box.footR ?? 0.76;
  const effL = flip ? (1 - footR) : footL;
  const effR = flip ? (1 - footL) : footR;
  const spanRatio = Math.max(0.18, Math.min(0.92, effR - effL));
  const midOffset = (((effL + effR) / 2) - 0.5) * box.dw * scaleX * 0.82;
  const shSc = Math.max(0.42, 1 - liftY / 95);
  const footSpanPx = spanRatio * box.dw * Math.abs(scaleX);
  const rx = Math.max(17, (footSpanPx * 0.62 + 8) * shSc);
  const ry = Math.max(3.6, 6.8 * shSc);
  const shadowCx = cx + midOffset;
  const shadowCy = groundY - 4.5;
  const alphaSc = Math.max(0.30, 1 - liftY / 110);

  ctx.save();
  ctx.translate(shadowCx, shadowCy);
  ctx.scale(rx, ry);
  const grad = ctx.createRadialGradient(0, 0, 0, 0, 0, 1);
  if (isDark) {
    grad.addColorStop(0, `rgba(0, 0, 0, ${(0.44 * alphaSc).toFixed(3)})`);
    grad.addColorStop(0.52, `rgba(0, 0, 0, ${(0.22 * alphaSc).toFixed(3)})`);
    grad.addColorStop(1, 'rgba(0, 0, 0, 0)');
  } else {
    grad.addColorStop(0, `rgba(20, 22, 20, ${(0.22 * alphaSc).toFixed(3)})`);
    grad.addColorStop(0.52, `rgba(20, 22, 20, ${(0.10 * alphaSc).toFixed(3)})`);
    grad.addColorStop(1, 'rgba(20, 22, 20, 0)');
  }
  ctx.fillStyle = grad;
  ctx.beginPath();
  ctx.arc(0, 0, 1, 0, Math.PI * 2);
  ctx.fill();
  ctx.restore();
}

export function drawStageCat(ctx, box, img, { cx, groundY, liftY = 0, scaleX = 1, scaleY = 1, tilt = 0, flip = false, isHold = false, alpha = 1 }) {
  ctx.save();
  ctx.globalAlpha = alpha;
  ctx.translate(cx, isHold ? groundY - liftY - box.dh * 0.86 : groundY - liftY);
  ctx.rotate(tilt);
  ctx.scale((flip ? -1 : 1) * scaleX, scaleY);
  const footYCore = box.footYCore ?? 0.96;
  const topY = isHold ? -box.dh * 0.14 : (-box.dh * footYCore);
  ctx.drawImage(img, box.sx, box.sy, box.sw, box.sh, -box.dw / 2, topY, box.dw, box.dh);
  ctx.restore();
}

export function renderStageFrame(ctx, W, H, now, darkMq = null) {
  ctx.clearRect(0, 0, W, H);
  syncStageChrome();
  if (now >= state.blinkNextAt) { state.blinkUntil = now + 170; state.blinkNextAt = now + 2900 + Math.random() * 1700; }
  const t = now / 1000, sp = pickStageSprite(now, t, W);
  const rootTheme = document.documentElement.dataset.theme;
  const isDark = rootTheme === 'dark' || (!rootTheme && Boolean(darkMq?.matches));

  if (!sp) {
    const preset = getStylePreset(state.styleId);
    const demoImg = getActiveStyleDemoImg(preset.id);
    if (!demoImg) return false;
    const cx = W / 2;
    const groundY = 156;
    const br = Math.sin(t * 2.1);
    let scaleY = 1 + br * 0.016;
    let scaleX = 1 - br * 0.010;
    let liftY = 0;
    const dt = (now - state.bounceAt) / 1000;
    if (state.bounceAt > 0 && dt >= 0 && dt < 0.75) {
      const env = Math.exp(-6.2 * dt), wv = Math.sin(dt * 21);
      scaleY += wv * env * 0.12;
      scaleX -= wv * env * 0.09;
      liftY += Math.max(0, Math.sin(dt * 11)) * env * 10;
    }
    const box = computeSpriteBox(demoImg, getCachedDemoBounds(demoImg));
    drawContactShadow(ctx, box, { cx, groundY, liftY, scaleX, flip: false, isDark });
    const prevSmooth = ctx.imageSmoothingEnabled;
    if (!state.styleRefCat && preset.id === 'pixel') ctx.imageSmoothingEnabled = false;
    try {
      drawStageCat(ctx, box, demoImg, { cx, groundY, liftY, scaleX, scaleY, tilt: 0, flip: false, isHold: false });
    } finally {
      ctx.imageSmoothingEnabled = prevSmooth;
    }
    state.hearts = state.hearts.filter((p) => now - p.born < 850);
    for (const p of state.hearts) {
      const age = (now - p.born) / 850;
      ctx.globalAlpha = 1 - age; ctx.fillStyle = isDark ? '#DF8B7C' : '#C46858'; ctx.font = '13px -apple-system, sans-serif';
      ctx.fillText('♥', p.x, p.y - age * 22); ctx.globalAlpha = 1;
    }
    return true;
  }

  let [cx, groundY, liftY, scaleX, scaleY, tilt] = [W / 2, 156, 0, 1, 1, 0];
  const mode = state.previewMode;
  if (mode === 'walk' || mode === 'run') {
    const isRun = mode === 'run';
    const [freq, stepFreq, span, hop] = isRun ? [2.15, 11.2, 66, sp.multiStep ? 5.5 : 10] : [1.15, 6.2, 52, sp.multiStep ? 1.8 : 5];
    cx = W / 2 + Math.sin(t * freq) * span;
    liftY = Math.abs(Math.sin(t * stepFreq)) * hop;
    tilt = Math.sin(t * stepFreq) * (isRun ? 0.05 : (sp.multiStep ? 0.015 : 0.035));
  } else if (mode === 'jump') {
    cx = W / 2 + (sp.jumpXOffset || 0);
    const u = sp.jumpProgress ?? 0;
    if (sp.jumpKind === 'hop') {
      if (u < 0.22) {
        const k = Math.sin((u / 0.22) * Math.PI);
        scaleX = 1 + k * 0.055; scaleY = 1 - k * 0.065;
      } else if (u < 0.70) {
        const airT = (u - 0.22) / 0.48;
        liftY = Math.sin(airT * Math.PI) * 14;
        scaleX = 0.98; scaleY = 1.03;
      } else if (u < 0.88) {
        const k = Math.sin(((u - 0.70) / 0.18) * Math.PI);
        scaleX = 1 + k * 0.06; scaleY = 1 - k * 0.06;
      }
    } else {
      if (u < 0.22) {
        const k = Math.sin((u / 0.22) * Math.PI);
        scaleX = 1 + k * (sp.hasRealCrouch ? 0.06 : 0.13);
        scaleY = 1 - k * (sp.hasRealCrouch ? 0.07 : 0.14);
      } else if (u < 0.74) {
        const airT = (u - 0.22) / 0.52;
        liftY = Math.sin(airT * Math.PI) * 42;
        scaleX = 0.94; scaleY = 1.06;
      } else if (u < 0.92) {
        const landT = (u - 0.74) / 0.18;
        const k = Math.sin(landT * Math.PI) * Math.exp(-landT * 1.4);
        scaleX = 1 + k * 0.13; scaleY = 1 - k * 0.12;
      }
    }
  } else if (mode === 'hold') {
    liftY = 22; tilt = Math.sin(t * 3.1) * 0.13; scaleY = 1.03; scaleX = 0.97;
  } else if (mode === 'wave') {
    const br = Math.sin((t / 2.4) * Math.PI * 2);
    scaleY = 1 + br * 0.013;
    scaleX = 1 - br * 0.008;
    tilt = 0;
    if (sp.isFallbackSingle && sp.waveStage === 'blink') { scaleY *= 0.975; scaleX *= 1.015; }
  } else if (mode === 'read') {
    const br = Math.sin(t * 1.8); scaleX = 1 + br * 0.012; scaleY = 1 - br * 0.012;
  } else if (mode === 'sleep') {
    const br = Math.sin(t * 1.6); scaleX = (sp.isFallbackSingle ? 1.05 : 1) + br * 0.022; scaleY = (sp.isFallbackSingle ? 0.92 : 1) - br * 0.02;
  } else if (mode === 'yarn') {
    const br = Math.sin((t / YARN_TOTAL_DUR) * Math.PI * 2);
    scaleY = 1 + br * 0.01;
    scaleX = 1 - br * 0.007;
    tilt = 0;
  } else if (mode === 'gaze') {
    const br = Math.sin(t * 2.1); scaleY = 1 + br * 0.014; scaleX = 1 - br * 0.009;
    if (sp.isFallbackSingle && sp.gazeTarget) tilt = Math.max(-0.08, Math.min(0.08, (sp.gazeTarget.x - cx) * 0.0009));
  } else {
    const br = Math.sin(t * 2.3); scaleY = 1 + br * 0.022; scaleX = 1 - br * 0.014;
    if (now < state.blinkUntil && sp.isFallbackSingle) { scaleY *= 0.968; scaleX *= 1.02; }
  }

  const dt = (now - state.bounceAt) / 1000;
  if (state.bounceAt > 0 && dt >= 0 && dt < 0.75) {
    const env = Math.exp(-6.2 * dt), wv = Math.sin(dt * 21);
    scaleY += wv * env * 0.15; scaleX -= wv * env * 0.11; liftY += Math.max(0, Math.sin(dt * 11)) * env * 13;
  }

  const box = computeSpriteBox(sp.img, sp.bounds);
  drawContactShadow(ctx, box, { cx, groundY, liftY, scaleX, flip: sp.flip, isDark });
  drawStageCat(ctx, box, sp.img, { cx, groundY, liftY, scaleX, scaleY, tilt, flip: sp.flip, isHold: mode === 'hold' });

  if (mode === 'yarn' && !sp.hasRealYarn) {
    const phaseAngle = ((t % YARN_TOTAL_DUR) / YARN_TOTAL_DUR) * Math.PI * 2;
    const [yx, yy] = [cx - 32 - Math.sin(phaseAngle) * 5, groundY - 7];
    ctx.fillStyle = isDark ? '#E8CF5A' : '#DFBE3B';
    ctx.beginPath(); ctx.arc(yx, yy, 7, 0, Math.PI * 2); ctx.fill();
  }
  if (mode === 'gaze' && sp.gazeTarget) {
    ctx.save();
    ctx.strokeStyle = isDark ? 'rgba(189, 210, 191, 0.65)' : 'rgba(90, 107, 92, 0.55)';
    ctx.fillStyle = isDark ? 'rgba(189, 210, 191, 0.22)' : 'rgba(90, 107, 92, 0.18)';
    ctx.lineWidth = 1.4;
    ctx.beginPath(); ctx.arc(sp.gazeTarget.x, sp.gazeTarget.y, 5, 0, Math.PI * 2); ctx.fill(); ctx.stroke();
    ctx.restore();
  }
  if (mode === 'sleep') {
    const zp = (t * 0.7) % 1;
    ctx.fillStyle = isDark ? 'rgba(210, 224, 212, 0.88)' : 'rgba(80, 96, 83, 0.82)'; ctx.font = '600 12px -apple-system, system-ui, sans-serif';
    ctx.globalAlpha = Math.sin(zp * Math.PI); ctx.fillText('z Z', cx + 32 + zp * 10, groundY - 96 - zp * 18); ctx.globalAlpha = 1;
  }
  state.hearts = state.hearts.filter((p) => now - p.born < 850);
  for (const p of state.hearts) {
    const age = (now - p.born) / 850;
    ctx.globalAlpha = 1 - age; ctx.fillStyle = isDark ? '#DF8B7C' : '#C46858'; ctx.font = '13px -apple-system, sans-serif';
    ctx.fillText('♥', p.x, p.y - age * 22); ctx.globalAlpha = 1;
  }
  return true;
}

function startLiveStageLoop() {
  cancelAnimationFrame(state.stageRaf);
  const cv = $('live-cat-canvas'), [W, H] = [260, 176];
  cv.style.width = `${W}px`; cv.style.height = `${H}px`;
  const ctx = cv.getContext('2d'), darkMq = window.matchMedia?.('(prefers-color-scheme: dark)');
  let curDpr = 0;
  const syncCanvasDpr = () => {
    const dpr = Math.min(3, Math.max(1, window.devicePixelRatio || 1));
    if (dpr !== curDpr) { curDpr = dpr; [cv.width, cv.height] = [Math.round(W * dpr), Math.round(H * dpr)]; }
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.imageSmoothingEnabled = true; ctx.imageSmoothingQuality = 'high';
  };
  syncCanvasDpr();
  state.blinkNextAt = performance.now() + 2500;
  const tick = (now) => {
    state.stageRaf = requestAnimationFrame(tick);
    if ($('panel-create').hidden) return;
    syncCanvasDpr();
    renderStageFrame(ctx, W, H, now, darkMq);
  };
  state.stageRaf = requestAnimationFrame(tick);
}

// ── 3. 设置页与 AI 助手联动一键接入面板 ─────────────────────────────────────

async function refreshAgentsStatus() {
  if (state.agentsLoading) return;
  state.agentsLoading = true;
  const listEl = $('agents-list');
  if (!state.agentsLoaded) listEl.innerHTML = '<div class="agent-row"><span class="quiet-note">正在检测本机 AI 客户端状态…</span></div>';
  try {
    const data = await api('/api/agents/status');
    state.agentsLoaded = true;
    $('agents-app-notice').hidden = data.inApplications !== false;
    renderAgentsList(Array.isArray(data.agents) ? data.agents : (Array.isArray(data.clients) ? data.clients : []));
  } catch (err) {
    $('agents-app-notice').hidden = true; listEl.innerHTML = '';
    listEl.appendChild(h('div', { className: 'agent-row' }, h('span', { className: 'quiet-note' }, err.message || '暂无法读取本机客户端接入状态')));
  } finally { state.agentsLoading = false; }
}

async function mutateAgentConnection(action, id, name, force = false) {
  try {
    await postJson(`/api/agents/${action}`, { id, agentId: id, client: id, clientId: id, ...(action === 'connect' ? { force: Boolean(force) } : {}) });
    showToast(action === 'connect' ? `已接入 ${name}` : `已断开 ${name}`);
    await refreshAgentsStatus();
  } catch (err) { showToast(err.message); }
}

function renderAgentsList(rawItems) {
  const listEl = $('agents-list');
  listEl.innerHTML = '';
  const items = rawItems.length > 0 ? rawItems : Object.keys(AGENT_DEFAULTS).map((id) => ({ id, ...AGENT_DEFAULTS[id] }));
  for (const raw of items) {
    const { id, name, isGuide, connected, pathDrift, managedByMagpie, snippet, subNote, badge } = normalizeAgentItem(raw);
    const makeCopyBtn = (cls, label, msg) => {
      const btn = h('button', { type: 'button', className: cls, onclick: async () => {
        const ok = await copyTextSafe(snippet);
        if (ok) flashButtonLabel(btn, '已复制 ✓', label);
        showToast(ok ? msg : '复制未成功，请重试');
      } }, label);
      return btn;
    };
    const actions = h('div', { className: 'agent-actions' });
    if (isGuide) {
      actions.appendChild(makeCopyBtn('btn btn-xs', '复制联动说明', `已复制 ${name} 联动说明`));
    } else if (managedByMagpie && !connected) {
      const forceLink = h('button', { type: 'button', className: 'link-btn', onclick: async () => {
        const yes = await openDialog({ title: `仍要直接写入 ${name} 配置？`, message: `检测到 ${name} 当前由 Magpie 统一托管，直接写入可能与托管配置重叠。确定仍要强制写入吗？`, okText: '仍要写入' });
        if (yes) await mutateAgentConnection('connect', id, name, true);
      } }, '仍要写入');
      actions.append(makeCopyBtn('btn btn-xs', '复制配置片段', `已复制 ${name} 配置片段`), forceLink);
    } else {
      if (!connected) actions.appendChild(h('button', { type: 'button', className: 'btn btn-primary btn-xs', onclick: () => mutateAgentConnection('connect', id, name, false) }, '一键接入'));
      else if (pathDrift) actions.append(
        h('button', { type: 'button', className: 'btn btn-primary btn-xs', onclick: () => mutateAgentConnection('connect', id, name, false) }, '更新位置'),
        h('button', { type: 'button', className: 'btn btn-xs', onclick: () => mutateAgentConnection('disconnect', id, name) }, '断开')
      );
      else actions.appendChild(h('button', { type: 'button', className: 'btn btn-xs', onclick: () => mutateAgentConnection('disconnect', id, name) }, '断开'));
      actions.appendChild(makeCopyBtn('btn btn-ghost btn-xs', '复制片段', `已复制 ${name} 配置片段`));
    }
    const badgeText = (!isGuide && pathDrift) ? '位置已变动' : badge.text;
    listEl.appendChild(h('div', { className: 'agent-row' },
      h('div', { className: 'agent-info' },
        h('div', { className: 'agent-title-row' }, h('span', { className: 'agent-name' }, name), h('span', { className: `agent-badge ${badge.cls}` }, badge.dot && h('span', { className: 'badge-dot' }), badgeText)),
        subNote && h('span', { className: 'agent-sub' }, subNote)
      ),
      actions
    ));
  }
}

const setSegActive = (segId, attr, val) => document.querySelectorAll(`#${segId} .seg-btn`).forEach((b) => b.classList.toggle('is-active', b.dataset[attr] === String(val)));

function renderSettings() {
  const s = state.settings, ms = Number(s.mainScale ?? 1.0);
  $('rng-main-scale').value = String(ms); $('val-main-scale').textContent = `${Math.round(ms * 100)}%`;
  setSegActive('seg-temperament', 'temp', s.temperament || 'daily');
  setSegActive('seg-hydration', 'hydration', [60, 90].includes(Number(s.hydrationMinutes)) ? Number(s.hydrationMinutes) : 0);
  const rawBed = s.bedtimeHour, normBed = (rawBed === null || rawBed === undefined || Number(rawBed) < 0) ? '-1' : (Number(rawBed) === 24 ? '0' : String(Number(rawBed)));
  setSegActive('seg-bedtime', 'bedtime', ['22', '23', '0'].includes(normBed) ? normBed : '-1');

  $('chk-roam').checked = s.roam !== 'off';
  $('chk-perch-windows').checked = Boolean(s.perchOnWindows);
  $('chk-power-saver').checked = Number(s.powerSaverFps) === 24;
  $('chk-sound').checked = Boolean(s.soundOn);
  $('chk-geek-enabled').checked = Boolean(s.geekCompanionEnabled);
  $('chk-speech').checked = s.showSpeechBubble !== false;
  $('chk-status-pill').checked = s.showStatusPill !== false;
  $('chk-click-lock').checked = Boolean(s.clickThroughLocked);
}

const patchSettings = async (patch) => { try { await postJson('/api/settings', patch); await syncState(); } catch (err) { showToast(err.message); } };

function bindDropzone(el, inputEl, onFile) {
  el.onclick = () => inputEl.click();
  el.onkeydown = (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); inputEl.click(); } };
  el.ondragover = (e) => { e.preventDefault(); el.classList.add('is-dragover'); };
  el.ondragleave = () => el.classList.remove('is-dragover');
  el.ondrop = (e) => {
    e.preventDefault(); el.classList.remove('is-dragover');
    const f = Array.from(e.dataTransfer?.files || []).find((x) => x.type.startsWith('image/'));
    if (f) onFile(f);
  };
  inputEl.onchange = (e) => { onFile(e.target.files?.[0]); e.target.value = ''; };
}

function bindRefPhotoSlot() {
  const [slotWrap, dropEl, multiGrid, inputEl] = [$('ref-photo-slot'), $('ref-dropzone'), $('ref-multi-grid'), $('inp-ref-photo')];
  dropEl.onclick = () => inputEl.click();
  dropEl.onkeydown = (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); inputEl.click(); } };
  for (const target of [dropEl, multiGrid, slotWrap].filter(Boolean)) {
    target.ondragover = (e) => { e.preventDefault(); target.classList.add('is-dragover'); };
    target.ondragleave = () => target.classList.remove('is-dragover');
    target.ondrop = async (e) => {
      e.preventDefault();
      e.stopPropagation?.();
      target.classList.remove('is-dragover');
      await handleRefPhotoFiles(e.dataTransfer?.files || []);
    };
  }
  inputEl.onchange = async (e) => {
    const picked = Array.from(e.target.files || []);
    e.target.value = '';
    await handleRefPhotoFiles(picked);
  };
  const tagToggle = $('btn-ref-tag-toggle');
  if (tagToggle) {
    tagToggle.onclick = (e) => {
      e.stopPropagation();
      state.refTagBarOpen = !state.refTagBarOpen;
      renderRefPhotoSlot();
    };
  }
  const addMore = $('btn-ref-add-more');
  if (addMore) {
    addMore.onclick = (e) => {
      e.stopPropagation();
      inputEl.click();
    };
  }
  $('btn-clear-ref').onclick = (e) => {
    e.stopPropagation();
    clearAllRefPhotos();
  };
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
  initAppearance();
  $('lbl-single-drop-main').textContent = `把画好的 1 张全身立绘拖到这里，或直接按 ${KBD_PASTE} 粘贴`;
  $('lbl-click-lock').textContent = IS_WIN ? '鼠标穿透锁定（Alt+Shift+W）' : '鼠标穿透锁定（⌥⇧W）';

  renderRefPhotoSlot(); renderStyleChips(); syncStylePreview(); buildCorePoseGridDom(); buildExtPoseGridDom(); syncAllPrompts(true); renderStudioState();
  startLiveStageLoop();

  document.querySelectorAll('[data-tab]').forEach((b) => { b.onclick = () => switchTab(b.dataset.tab); });
  $('btn-toggle-pet').onclick = () => patchSettings({ petHidden: !state.settings.petHidden });
  $('btn-goto-create').onclick = () => { resetStudioToNewCat(); switchTab('create'); };
  $('btn-restore-dahei').onclick = async () => { await postJson('/api/workshop/pack/restore-dahei'); await syncState(); showToast('已恢复默认「大黑」'); };
  $('btn-mode-batches').onclick = () => setCreateMode('batches');
  $('btn-mode-single').onclick = () => setCreateMode('single');
  $('btn-exit-edit').onclick = resetStudioToNewCat;

  ['inp-cat-name', 'inp-cat-traits', 'inp-custom-style'].forEach((id) => { $(id).oninput = () => syncAllPrompts(false); });
  $('inp-cat-color').oninput = () => { state.colorTouched = true; };
  if ($('btn-style-ref-cat')) $('btn-style-ref-cat').onclick = (e) => { e.stopPropagation(); openStyleRefPopover($('btn-style-ref-cat')); };
  if ($('btn-clear-style-ref')) $('btn-clear-style-ref').onclick = (e) => { e.stopPropagation(); closeFloatingMenu(); setStyleRefCat(null); };

  bindRefPhotoSlot();
  $('btn-download-ref').onclick = () => downloadBatchReferencePng(state.activeBatch, { singleMode: false });
  $('btn-single-dl-ref').onclick = () => downloadBatchReferencePng(0, { singleMode: true });
  bindDropzone($('batch-dropzone'), $('inp-batch-image'), handleBatchFile);
  bindDropzone($('single-dropzone'), $('inp-single-image'), handleSingleFile);

  bindPromptRelay({
    copyBtn: 'btn-copy-batch-prompt', copyLbl: 'lbl-copy-batch-prompt', copyDefault: '一键复制本批指令',
    getToast: () => `「${BATCH_META[state.activeBatch]?.shortTitle || '本批'}」绘画指令已复制`,
    messyBtn: 'btn-batch-messy-copy',
    toggleBtn: 'btn-toggle-batch-prompt', drawerId: 'batch-prompt-drawer', txtId: 'txt-batch-prompt',
    countId: 'batch-prompt-count', resetBtn: 'btn-reset-batch-prompt',
    onEdit: (v) => { state.batchPromptEdited[state.activeBatch] = true; state.batchPromptDrafts[state.activeBatch] = v; },
    onReset: () => { state.batchPromptEdited[state.activeBatch] = false; },
  });
  bindPromptRelay({
    copyBtn: 'btn-copy-single-prompt', copyLbl: 'lbl-copy-single-prompt', copyDefault: '一键复制单图指令',
    getToast: () => '单图绘画指令已复制', messyBtn: 'btn-single-messy-copy',
    toggleBtn: 'btn-toggle-single-prompt', drawerId: 'single-prompt-drawer', txtId: 'txt-single-prompt',
    countId: 'single-prompt-count', resetBtn: 'btn-reset-single-prompt',
    onEdit: () => { state.singlePromptEdited = true; },
    onReset: () => { state.singlePromptEdited = false; },
  });

  const pedestal = $('live-stage-pedestal');
  pedestal.onclick = triggerStageBounce;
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

  $('btn-close-refiner').onclick = () => selectPoseCell(-1, false);
  $('btn-cell-replace').onclick = () => $('inp-cell-replace').click();
  $('inp-cell-replace').onchange = (e) => { const f = e.target.files?.[0]; e.target.value = ''; if (f && state.selectedCell >= 0) replaceSingleCellWithFile(state.selectedCell, f); };
  $('btn-cell-paste').onclick = async () => {
    if (state.selectedCell < 0) return;
    try {
      if (navigator.clipboard?.read) {
        for (const it of await navigator.clipboard.read()) {
          const mime = it.types.find((t) => t.startsWith('image/'));
          if (mime) return await replaceSingleCellWithFile(state.selectedCell, new File([await it.getType(mime)], 'paste.png', { type: mime }));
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
      cellIndex: state.selectedCell,
      catName: $('inp-cat-name').value,
      styleId: state.styleId,
      customStyle: $('inp-custom-style').value,
      styleRefCat: state.styleRefCat,
      traits: $('inp-cat-traits').value,
      hasPhoto: state.refPhotos.length > 0 || Boolean(state.refPhotoUrl),
      hasLockedRef: hasLockedCatRef() && (slotBatch > 0 || isEditingLocked),
      isEditingLocked,
      refPhotos: state.refPhotos,
    }));
    if (ok) flashButtonLabel($('btn-cell-copy-prompt'), '已复制 ✓', '复制本格单画指令');
    showToast(ok ? `已复制「${POSE_SLOTS[state.selectedCell].full}」单格指令` : '复制未成功');
  };
  $('btn-cell-clear').onclick = async () => {
    if (state.selectedCell >= 0) {
      await setCellDataUrl(state.selectedCell, '');
      if (countTotalFilled() < 1) { state.lastNormalizedSig = ''; setNormStatusNote(''); }
      renderStudioState();
      redrawStageImmediate();
      setStatus('refiner-status', '已清空当前动作格');
    }
  };
  $('btn-commit-main').onclick = commitMainAction;

  window.addEventListener('paste', (e) => {
    const files = Array.from(e.clipboardData?.files || []).filter((f) => f.type.startsWith('image/'));
    if (files.length === 0) return;
    e.preventDefault();
    const refSlot = $('ref-photo-slot');
    if (document.activeElement === $('ref-dropzone') || refSlot?.contains(document.activeElement)) {
      return handleRefPhotoFiles(files);
    }
    if ($('panel-create').hidden) switchTab('create');
    if (state.createMode === 'batches' && state.selectedCell >= 0 && (Date.now() < state.singleCellPasteArmedUntil || $('cell-refiner').contains(document.activeElement))) {
      state.singleCellPasteArmedUntil = 0; return replaceSingleCellWithFile(state.selectedCell, files[0]);
    }
    return state.createMode === 'single' ? handleSingleFile(files[0]) : handleBatchFile(files[0]);
  });

  $('fold-geek-lab').addEventListener('toggle', () => { if ($('fold-geek-lab').open) refreshAgentsStatus(); });
  $('btn-refresh-agents').onclick = refreshAgentsStatus;

  $('rng-main-scale').oninput = (e) => { $('val-main-scale').textContent = `${Math.round(Number(e.target.value) * 100)}%`; };
  $('rng-main-scale').onchange = (e) => patchSettings({ mainScale: Number(e.target.value) });
  document.querySelectorAll('#seg-temperament .seg-btn').forEach((b) => { b.onclick = () => patchSettings({ temperament: b.dataset.temp }); });
  document.querySelectorAll('#seg-hydration .seg-btn').forEach((b) => { b.onclick = () => patchSettings({ hydrationMinutes: Number(b.dataset.hydration) }); });
  document.querySelectorAll('#seg-bedtime .seg-btn').forEach((b) => { b.onclick = () => patchSettings({ bedtimeHour: Number(b.dataset.bedtime) }); });
  $('chk-roam').onchange = (e) => patchSettings({ roam: e.target.checked ? 'free' : 'off' });
  $('chk-power-saver').onchange = (e) => patchSettings({ powerSaverFps: e.target.checked ? 24 : 60 });
  $('btn-reset-pos').onclick = async () => { await postJson('/api/reset-position'); showToast('已把猫咪放回桌面角落'); };
  $('btn-open-packs-dir').onclick = () => postJson('/api/packs/open-dir');

  [['chk-perch-windows', 'perchOnWindows'], ['chk-sound', 'soundOn'], ['chk-geek-enabled', 'geekCompanionEnabled'], ['chk-speech', 'showSpeechBubble'], ['chk-status-pill', 'showStatusPill'], ['chk-click-lock', 'clickThroughLocked']]
    .forEach(([id, key]) => { $(id).onchange = (e) => patchSettings({ [key]: e.target.checked }); });

  document.addEventListener('click', (e) => { if (state.menuEl && !state.menuEl.contains(e.target)) closeFloatingMenu(); });
  document.addEventListener('keydown', (e) => { if (e.key === 'Escape') closeFloatingMenu(); });
  const initHash = location.hash.replace(/^#/, '');
  if (['gallery', 'create', 'settings'].includes(initHash)) switchTab(initHash);
  syncState();
  const pollTimer = setInterval(syncState, 5000);
  pollTimer?.unref?.();
}

if (typeof document !== 'undefined' && document.getElementById('live-cat-canvas')) {
  initWorkshop();
}
