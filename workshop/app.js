// MeowPet 2.0 猫咪工坊主程序：陈列馆分组管理、3 批 × 4 格接力、12 格逐格精修、活体试播与 AI 助手联动

import {
  STYLE_PRESETS, BATCH_META, POSE_SLOTS, PREVIEW_MODES, AGENT_DEFAULTS, normalizeAgentItem,
  buildBatchPrompt, buildSingleCellPrompt, buildSinglePosePrompt, composeReferencePngDataUrl,
  h, toDataUrl, extractPoseUrl, loadImage, readFileAsDataURL, detectAlphaBounds,
  loadSessionAiConfig, saveSessionAiConfig, copyTextSafe, sampleDominantCatColor, translateFriendlyError,
} from './prompt-kit.js';

const $ = (id) => document.getElementById(id);
const IS_WIN = typeof navigator !== 'undefined' && /win/i.test(navigator.platform || navigator.userAgent || '');
const KBD_PASTE = IS_WIN ? 'Ctrl+V' : '⌘V';
const PALETTES = ['sage', 'clay', 'slate', 'pebble'];
const LEGACY_PALETTES = { forest: 'sage', amber: 'clay', ocean: 'slate', graphite: 'pebble' };
const makeEmptyCell = () => ({ baseUrl: '', dataUrl: '', img: null, bounds: null, dx: 0, dy: 0, scale: 1, flipX: false });

const state = {
  packs: [], settings: {}, pendingApprovals: [], syncSeq: 0, menuEl: null,
  agentsLoaded: false, agentsLoading: false,
  createMode: 'batches', editingCat: null, styleId: 'dahei', colorTouched: false,
  refPhotoUrl: '', refPhotoImg: null, demoThumbImg: null,
  activeBatch: 0, batchPromptEdited: [false, false, false], batchPromptDrafts: ['', '', ''], singlePromptEdited: false,
  cells: Array.from({ length: 12 }, makeEmptyCell), selectedCell: -1, singleCellPasteArmedUntil: 0,
  singleCat: { dataUrl: '', img: null, bounds: null },
  previewMode: 'idle', stageRaf: 0, bounceAt: 0, blinkNextAt: 0, blinkUntil: 0, hearts: [],
};

async function api(path, options = {}) {
  let res;
  try {
    res = await fetch(path, { headers: options.body ? { 'Content-Type': 'application/json' } : undefined, ...options });
  } catch (err) {
    throw Object.assign(new Error(translateFriendlyError(err?.message || 'networkerror', 0, path)), { status: 0 });
  }
  const data = await res.json().catch(() => ({ ok: false, error: `HTTP ${res.status}` }));
  if (!res.ok || data.ok === false) {
    const msg = translateFriendlyError(data.error || data.message || `HTTP ${res.status}`, res.status, path);
    throw Object.assign(new Error(msg), { status: res.status, code: data.code || '', data });
  }
  return data;
}
const postJson = (path, body = {}) => api(path, { method: 'POST', body: JSON.stringify(body) });

let toastTimer = 0;
function showToast(text) {
  const el = $('toast');
  el.textContent = text; el.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { el.hidden = true; }, 2600);
}

function setStatus(id, text, kind = '') {
  const el = $(id);
  el.textContent = text;
  el.className = `status-msg${kind === 'ok' ? ' is-ok' : (kind === 'err' ? ' is-error' : '')}`;
  el.hidden = !text;
}

function flashButtonLabel(el, tempText, restoreText, ms = 2000) {
  el.textContent = tempText;
  clearTimeout(el._flashTimer);
  el._flashTimer = setTimeout(() => { el.textContent = restoreText; }, ms);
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
    state.pendingApprovals = Array.isArray(data.pendingApprovals) ? data.pendingApprovals : [];
    $('live-dot').classList.add('is-online');

    const s = state.settings;
    const activePack = state.packs.find((p) => p.id === s.packId) || state.packs[0];
    const activeVar = activePack?.variants?.find((v) => v.id === s.variantId) || activePack?.variants?.[0];
    if (activeVar?.thumbUrl || activeVar?.assetUrl) $('brand-avatar').src = activeVar.thumbUrl || activeVar.assetUrl;
    $('btn-toggle-pet').textContent = s.petHidden ? '显示' : '隐藏';
    $('btn-toggle-pet').classList.toggle('is-active', Boolean(s.petHidden));

    if (!state.menuEl) renderGallery();
    renderSettings();
    renderApprovals();
  } catch {
    if (seq >= state.syncSeq) $('live-dot').classList.remove('is-online');
  }
}

function renderApprovals() {
  const req = state.pendingApprovals[0];
  $('approval-bar').hidden = !req;
  if (!req) return;
  $('approval-cmd').textContent = req.command || req.summary || '外部助手请求执行敏感操作';
  $('btn-approve-allow').onclick = async () => { await postJson('/api/approval/respond', { id: req.id, decision: 'allow' }); syncState(); };
  $('btn-approve-deny').onclick = async () => { await postJson('/api/approval/respond', { id: req.id, decision: 'deny' }); syncState(); };
}

// ── 1. 我的猫咪陈列馆与跨分组移动 ───────────────────────────────────────────

function closeFloatingMenu() {
  if (state.menuEl) { state.menuEl.remove(); state.menuEl = null; }
  document.querySelectorAll('.cat-menu-btn.is-open').forEach((b) => b.classList.remove('is-open'));
}

function getVariantBadgeText(v) {
  if (v.layout === 'single-image' || (Number(v.cols || 1) === 1 && Number(v.rows || 1) === 1)) return '单图微动';
  const n = Number(v.poseCount || v.filledPoses || 0);
  return n > 0 ? `${n} 动作` : '12 动作';
}

function openMoveCatDialog(pack, variant) {
  const [dlg, sel, newWrap, newInp, errEl] = [$('move-dialog'), $('sel-move-pack'), $('move-new-wrap'), $('inp-move-new-pack'), $('move-dialog-err')];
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
        h('div', { className: 'cat-card-foot' }, h('button', { type: 'button', className: 'refine-jump-btn', onclick: (e) => { e.stopPropagation(); openCatInRefiner(pack, v); } }, '精修动作'))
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

// ── 2. 制作猫咪工作台（全走 Go 本地服务接口） ───────────────────────────────

const countBatchFilled = (bIdx) => [0, 1, 2, 3].reduce((n, k) => n + (state.cells[bIdx * 4 + k]?.img ? 1 : 0), 0);
const countTotalFilled = () => state.cells.reduce((n, c) => n + (c.img ? 1 : 0), 0);
const hasBatch1LockedRef = () => countBatchFilled(0) > 0;

async function setCellDataUrl(idx, rawUrl, { resetTransform = true } = {}) {
  const cell = state.cells[idx];
  if (!cell) return;
  const cleanUrl = toDataUrl(rawUrl);
  if (!cleanUrl) { Object.assign(cell, makeEmptyCell()); updatePoseCellDom(idx); return; }
  try {
    const img = await loadImage(cleanUrl, true), bounds = detectAlphaBounds(img);
    if (bounds.empty) Object.assign(cell, makeEmptyCell());
    else {
      Object.assign(cell, { dataUrl: cleanUrl, img, bounds });
      if (resetTransform || !cell.baseUrl) Object.assign(cell, { baseUrl: cleanUrl, dx: 0, dy: 0, scale: 1, flipX: false });
    }
  } catch { Object.assign(cell, makeEmptyCell()); }
  updatePoseCellDom(idx);
}

async function openCatInRefiner(pack, variant) {
  switchTab('create'); setCreateMode('batches');
  state.editingCat = { packId: pack.id, packName: pack.name || '我的猫咪', variantId: variant.id, name: variant.name || '猫咪', isTemplate: Boolean(pack.isTemplate) };
  $('inp-cat-name').value = variant.name || '';
  if (variant.color && /^#[0-9a-fA-F]{6}$/.test(variant.color)) { $('inp-cat-color').value = variant.color; state.colorTouched = true; }
  $('editing-banner').hidden = false; $('editing-label').textContent = `正在精修：${variant.name}`;
  setStatus('batch-status-msg', '正在载入该猫咪的 12 个动作槽位…');
  try {
    const res = await api(`/api/workshop/cat-poses?packId=${encodeURIComponent(pack.id)}&variantId=${encodeURIComponent(variant.id)}`);
    const list = res.poses || res.cells || res.slots || [];
    const urls = (Array.isArray(list) && list.length > 0) ? Array.from({ length: 12 }, (_, i) => extractPoseUrl(list[i])) : POSE_SLOTS.map((slot) => extractPoseUrl(res.frames?.[slot.key]));
    if (res.color && /^#[0-9a-fA-F]{6}$/.test(res.color)) $('inp-cat-color').value = res.color;
    await Promise.all(Array.from({ length: 12 }, (_, i) => setCellDataUrl(i, urls[i] || '', { resetTransform: true })));
    state.activeBatch = [0, 1, 2].find((b) => countBatchFilled(b) < 4) ?? 0;
    const firstFilled = state.cells.findIndex((c) => Boolean(c.img));
    selectPoseCell(firstFilled >= 0 ? firstFilled : 0, false);
    state.previewMode = 'idle'; renderStudioState(); triggerStageBounce();
    setStatus('batch-status-msg', `已载入「${variant.name}」，点右侧任意一格即可微调或补齐批次`, 'ok');
  } catch (err) { setStatus('batch-status-msg', err.message, 'err'); }
}

function resetStudioToNewCat() {
  state.editingCat = null; $('editing-banner').hidden = true;
  $('inp-cat-name').value = ''; $('inp-cat-traits').value = ''; $('inp-cat-color').value = '#5A6B5C';
  state.colorTouched = false; state.cells = Array.from({ length: 12 }, makeEmptyCell);
  state.selectedCell = -1; state.activeBatch = 0;
  state.batchPromptEdited = [false, false, false]; state.singlePromptEdited = false;
  $('cell-refiner').hidden = true; $('batch-status-msg').hidden = true; $('batch-messy-card').hidden = true;
  buildPoseGridDom(); syncAllPrompts(true); renderStudioState();
}

function setCreateMode(mode) {
  state.createMode = mode === 'single' ? 'single' : 'batches';
  const isBatch = state.createMode === 'batches';
  $('btn-mode-batches').classList.toggle('is-active', isBatch); $('btn-mode-batches').setAttribute('aria-selected', String(isBatch));
  $('btn-mode-single').classList.toggle('is-active', !isBatch); $('btn-mode-single').setAttribute('aria-selected', String(!isBatch));
  $('pane-batches-left').hidden = !isBatch; $('pane-single-left').hidden = isBatch; $('poses-panel').hidden = !isBatch;
  $('lbl-direct-fold').textContent = isBatch ? '自备生图密钥 · 本批直接出图' : '自备生图密钥 · 单图直接出图';
  renderStudioState();
}

function renderStyleChips() {
  const wrap = $('style-chips');
  wrap.innerHTML = '';
  for (const preset of STYLE_PRESETS) {
    const active = preset.id === state.styleId;
    wrap.appendChild(h('button', { type: 'button', className: `style-chip${active ? ' is-active' : ''}`, role: 'radio', 'aria-checked': String(active), onclick: () => {
      state.styleId = preset.id; $('custom-style-wrap').hidden = preset.id !== 'custom';
      renderStyleChips(); syncAllPrompts(true);
      if (preset.id === 'custom') $('inp-custom-style').focus();
    } }, preset.label));
  }
}

function syncAllPrompts(force = false) {
  const [catName, traits, customStyle, hasPhoto, locked] = [$('inp-cat-name').value, $('inp-cat-traits').value, $('inp-custom-style').value, Boolean(state.refPhotoUrl), hasBatch1LockedRef()];
  for (let b = 0; b < 3; b++) {
    if (force || !state.batchPromptEdited[b]) {
      state.batchPromptDrafts[b] = buildBatchPrompt({ batchIndex: b, catName, styleId: state.styleId, customStyle, traits, hasPhoto, hasLockedRef: locked });
      if (force) state.batchPromptEdited[b] = false;
    }
  }
  const curBatchText = state.batchPromptDrafts[state.activeBatch];
  $('txt-batch-prompt').value = curBatchText;
  $('batch-prompt-count').textContent = `当前指令 ${curBatchText.length} 字`;
  $('btn-reset-batch-prompt').hidden = !state.batchPromptEdited[state.activeBatch];
  if (force || !state.singlePromptEdited) {
    const singleText = buildSinglePosePrompt({ catName, styleId: state.styleId, customStyle, traits, hasPhoto });
    $('txt-single-prompt').value = singleText;
    $('single-prompt-count').textContent = `当前指令 ${singleText.length} 字`;
    if (force) { state.singlePromptEdited = false; $('btn-reset-single-prompt').hidden = true; }
  }
}

function renderBatchTabsAndRelay() {
  const tabsWrap = $('batch-tabs');
  tabsWrap.innerHTML = '';
  for (const meta of BATCH_META) {
    const filled = countBatchFilled(meta.index), [done, active] = [filled === 4, meta.index === state.activeBatch];
    tabsWrap.appendChild(h('button', { type: 'button', className: `batch-tab${active ? ' is-active' : ''}`, role: 'tab', 'aria-selected': String(active), onclick: () => {
      state.activeBatch = meta.index; state.singleCellPasteArmedUntil = 0;
      $('batch-messy-card').hidden = true; $('batch-status-msg').hidden = true; renderStudioState();
    } },
      h('div', { className: 'batch-tab-top' }, h('span', { className: 'batch-tab-num' }, meta.shortTitle), h('span', { className: `batch-tab-count${done ? ' is-done' : ''}` }, done && h('span', { className: 'batch-done-dot' }), `${filled}/4`)),
      h('span', { className: 'batch-tab-sub' }, meta.subtitle)
    ));
  }
  const [curMeta, locked] = [BATCH_META[state.activeBatch], hasBatch1LockedRef()];
  $('batch-guide-text').textContent = state.activeBatch === 0 ? curMeta.guideNew : (locked ? curMeta.guideLocked : curMeta.guideUnlocked);
  $('lbl-download-ref').textContent = (state.activeBatch > 0 && locked) ? '下载角色锁定图' : '下载本批参考图';
  $('lbl-batch-drop-main').textContent = `把第 ${state.activeBatch + 1} 批画好的 2×2 四格图拖到这里，或直接按 ${KBD_PASTE} 粘贴`;
  const tagsWrap = $('batch-pose-tags');
  tagsWrap.innerHTML = '';
  POSE_SLOTS.filter((s) => s.batch === state.activeBatch).forEach((slot) => tagsWrap.appendChild(h('div', { className: 'quad-tag' }, `${slot.corner} · `, h('strong', {}, slot.full))));
  syncAllPrompts(false);
}

function renderMotionPills() {
  const wrap = $('stage-motion-bar');
  wrap.innerHTML = '';
  PREVIEW_MODES.forEach((m) => wrap.appendChild(h('button', { type: 'button', className: `motion-pill${state.previewMode === m.id ? ' is-active' : ''}`, onclick: () => { state.previewMode = m.id; renderMotionPills(); triggerStageBounce(); } }, m.label)));
}

function buildPoseGridDom() {
  const grid = $('pose-cells-grid');
  grid.innerHTML = '';
  for (const slot of POSE_SLOTS) {
    const cellEl = h('button', { type: 'button', id: `pose-cell-${slot.index}`, className: 'pose-cell', onclick: () => selectPoseCell(slot.index, true) }, h('div', { className: 'pose-thumb-box', id: `pose-box-${slot.index}` }), h('span', { className: 'pose-cell-lbl' }, slot.short));
    cellEl.ondragover = (e) => { e.preventDefault(); cellEl.classList.add('is-dragover'); };
    cellEl.ondragleave = () => cellEl.classList.remove('is-dragover');
    cellEl.ondrop = async (e) => {
      e.preventDefault(); cellEl.classList.remove('is-dragover');
      const f = Array.from(e.dataTransfer?.files || []).find((x) => x.type.startsWith('image/'));
      if (f) { selectPoseCell(slot.index, false); await replaceSingleCellWithFile(slot.index, f); }
    };
    grid.appendChild(cellEl);
    updatePoseCellDom(slot.index);
  }
}

function updatePoseCellDom(idx) {
  const [box, cellEl] = [$(`pose-box-${idx}`), $(`pose-cell-${idx}`)];
  if (!box || !cellEl) return;
  const cell = state.cells[idx];
  cellEl.classList.toggle('is-selected', state.selectedCell === idx);
  let [imgEl, emptyEl] = [box.querySelector('img'), box.querySelector('span')];
  if (cell?.dataUrl && cell?.img) {
    if (emptyEl) emptyEl.remove();
    if (!imgEl) { imgEl = h('img', { className: 'pose-thumb-img', alt: POSE_SLOTS[idx].full }); box.appendChild(imgEl); }
    if (imgEl.src !== cell.dataUrl) imgEl.src = cell.dataUrl;
  } else {
    if (imgEl) imgEl.remove();
    if (!emptyEl) box.appendChild(h('span', { className: 'pose-empty-idx' }, String(idx + 1)));
  }
}

function selectPoseCell(idx, syncMode = true) {
  state.selectedCell = idx;
  for (let i = 0; i < 12; i++) $(`pose-cell-${i}`)?.classList.toggle('is-selected', i === idx);
  if (idx < 0 || idx >= 12) { $('cell-refiner').hidden = true; return; }
  const slot = POSE_SLOTS[idx];
  if (syncMode) { state.previewMode = slot.mode; renderMotionPills(); }
  $('cell-refiner').hidden = false;
  $('refiner-title').textContent = `正在精修：${slot.full}（第 ${slot.batch + 1} 批 · ${slot.corner}）`;
  $('refiner-status').hidden = true;
  syncRefinerToolButtons();
}

function syncRefinerToolButtons() {
  const hasImg = Boolean(state.cells[state.selectedCell]?.img);
  document.querySelectorAll('[data-cell-nudge], [data-cell-scale]').forEach((b) => { b.disabled = !hasImg; });
  $('btn-cell-flip').disabled = !hasImg; $('btn-cell-clear').disabled = !hasImg;
}

function updateCommitBarAndStageHint() {
  const btn = $('btn-commit-main');
  if (state.createMode === 'single') {
    const ready = Boolean(state.singleCat.img);
    $('stage-empty-hint').hidden = ready; btn.disabled = !ready;
    btn.textContent = ready ? '送上桌面陪伴我' : '贴入 1 张猫咪全身图即可送上桌面';
    return;
  }
  const filled = countTotalFilled();
  $('poses-count-label').textContent = `已就位 ${filled}/12 · 点任意格精修`;
  $('stage-empty-hint').hidden = filled > 0; btn.disabled = filled < 1;
  if (filled < 1) btn.textContent = '贴入至少 1 批动作图即可送上桌面';
  else if (state.editingCat) btn.textContent = filled >= 12 ? '保存修改并更新桌面（12/12 完整动作）' : `保存修改并更新桌面（已含 ${filled}/12 动作）`;
  else btn.textContent = filled >= 12 ? '送上桌面（12/12 完整动作）' : `送上桌面（已含 ${filled}/12 动作，随时可回来精修）`;
}

const renderStudioState = () => { renderBatchTabsAndRelay(); renderMotionPills(); syncRefinerToolButtons(); updateCommitBarAndStageHint(); };

async function ensureDemoThumbLoaded() {
  if (!state.demoThumbImg) state.demoThumbImg = await loadImage('/templates/dahei/thumbs/dahei.png', true).catch(() => null);
  return state.demoThumbImg;
}

async function handleRefPhotoFile(file) {
  if (!file || !file.type.startsWith('image/')) return;
  const dataUrl = await readFileAsDataURL(file, 1024), img = await loadImage(dataUrl);
  state.refPhotoUrl = dataUrl; state.refPhotoImg = img;
  if (!state.colorTouched) $('inp-cat-color').value = sampleDominantCatColor(img, '#5A6B5C');
  $('img-ref-preview').src = dataUrl; $('img-ref-preview').hidden = false;
  $('ref-empty-copy').hidden = true; $('btn-clear-ref').hidden = false;
  if (!$('inp-cat-name').value.trim()) {
    const clean = (file.name || '').replace(/\.[^.]+$/, '').replace(/[-_0-9]+$/g, '').trim().slice(0, 10);
    if (clean && !/^(img|image|photo|screenshot|wechat|dsc)/i.test(clean)) $('inp-cat-name').value = clean;
  }
  syncAllPrompts(true);
}

const buildCurrentReferenceDataUrl = async (forBatchIndex = state.activeBatch) => composeReferencePngDataUrl({
  batchIndex: forBatchIndex, catName: $('inp-cat-name').value,
  demoImg: await ensureDemoThumbLoaded(), userPhotoImg: state.refPhotoImg,
  batch1Imgs: [0, 1, 2, 3].map((i) => state.cells[i]?.img || null),
});

async function downloadBatchReferencePng(forBatchIndex = state.activeBatch) {
  const dataUrl = await buildCurrentReferenceDataUrl(forBatchIndex);
  const name = ($('inp-cat-name').value.trim() || '猫咪').replace(/[\\/:*?"<>|]/g, '');
  const suffix = (forBatchIndex > 0 && hasBatch1LockedRef()) ? `角色锁定参考图-第${forBatchIndex + 1}批` : `第${forBatchIndex + 1}批参考图`;
  const a = h('a', { href: dataUrl, download: `${name}-${suffix}.png` });
  document.body.appendChild(a); a.click(); a.remove();
  showToast('参考图已开始下载，发给生图工具时请一并附上');
}

async function sliceIncomingBatchDataUrl(rawDataUrl, targetBatch = state.activeBatch) {
  if (!rawDataUrl) return;
  $('batch-messy-card').hidden = true; $('batch-status-msg').hidden = true; $('batch-loading').hidden = false;
  try {
    const res = await postJson('/api/workshop/batch-slice', { imageBase64: rawDataUrl, batchIndex: targetBatch + 1 });
    const rawList = res.cells || res.poses || res.frames || res.slices || res.images || [];
    const cellUrls = Array.from({ length: 4 }, (_, i) => extractPoseUrl(rawList[i]));
    const autoColor = res.dominantColor || res.suggestedColor || '';
    if (!state.colorTouched && autoColor && /^#[0-9a-fA-F]{6}$/.test(autoColor)) $('inp-cat-color').value = autoColor;
    const baseIdx = targetBatch * 4;
    await Promise.all([0, 1, 2, 3].map((k) => setCellDataUrl(baseIdx + k, cellUrls[k] || '', { resetTransform: true })));
    selectPoseCell(baseIdx, true); syncAllPrompts(false); renderStudioState(); triggerStageBounce();
    const nextEmpty = [0, 1, 2].find((b) => countBatchFilled(b) < 4);
    setStatus('batch-status-msg', nextEmpty !== undefined && nextEmpty !== targetBatch
      ? `第 ${targetBatch + 1} 批 4 格已切好，可继续点「第 ${nextEmpty + 1} 批」或直接送上桌面`
      : `第 ${targetBatch + 1} 批 4 格动作已就位，点右侧任意一格可精细微调`, 'ok');
  } catch (err) {
    if (err.code === 'messy_photo' || err.status === 422) $('batch-messy-card').hidden = false;
    else setStatus('batch-status-msg', err.message, 'err');
  } finally { $('batch-loading').hidden = true; }
}
const handleBatchFile = async (file) => { if (file && file.type.startsWith('image/')) await sliceIncomingBatchDataUrl(await readFileAsDataURL(file, 2400), state.activeBatch); };

async function callRefineCellApi({ imageBase64, dx = 0, dy = 0, scale = 1, flipX = false, stripBg = false }) {
  const res = await postJson('/api/workshop/refine-cell', { imageBase64, dx, dy, scale, flipX, stripBg });
  const out = res.dataUrl || res.previewUrl || res.imageBase64 || res.pngBase64 || res.previewBase64;
  if (!out) throw new Error('未返回有效单格图像');
  return toDataUrl(out);
}

async function replaceSingleCellDataUrl(idx, rawDataUrl) {
  if (idx < 0 || idx >= 12 || !rawDataUrl) return;
  setStatus('refiner-status', '正在自动去底并对齐当前格…');
  try {
    const cleanUrl = await callRefineCellApi({ imageBase64: rawDataUrl, stripBg: true });
    await setCellDataUrl(idx, cleanUrl, { resetTransform: true });
    renderStudioState(); triggerStageBounce();
    setStatus('refiner-status', `已更新「${POSE_SLOTS[idx].full}」`, 'ok');
  } catch (err) {
    setStatus('refiner-status', (err.code === 'messy_photo' || err.status === 422) ? '这张像是实拍生活照，请先复制「本格单画指令」生成纯色底全身图再贴入' : err.message, 'err');
  }
}
const replaceSingleCellWithFile = async (idx, file) => { if (file && file.type.startsWith('image/')) await replaceSingleCellDataUrl(idx, await readFileAsDataURL(file, 1400)); };

async function transformSelectedCell({ dDx = 0, dDy = 0, dScale = 0, toggleFlip = false } = {}) {
  const idx = state.selectedCell, cell = state.cells[idx];
  if (idx < 0 || !cell?.baseUrl) return;
  const nextDx = Math.max(-64, Math.min(64, cell.dx + dDx)), nextDy = Math.max(-64, Math.min(64, cell.dy + dDy));
  const nextScale = Math.max(0.6, Math.min(1.5, Number((cell.scale + dScale).toFixed(2)))), nextFlip = toggleFlip ? !cell.flipX : cell.flipX;
  try {
    const outUrl = await callRefineCellApi({ imageBase64: cell.baseUrl, dx: nextDx, dy: nextDy, scale: nextScale, flipX: nextFlip });
    const img = await loadImage(outUrl);
    Object.assign(cell, { dataUrl: outUrl, img, bounds: detectAlphaBounds(img), dx: nextDx, dy: nextDy, scale: nextScale, flipX: nextFlip });
    updatePoseCellDom(idx); setStatus('refiner-status', '', 'ok');
  } catch (err) { setStatus('refiner-status', err.message, 'err'); }
}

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

async function runDirectAiGenerate() {
  const cfg = saveSessionAiConfig({ provider: $('sel-ai-provider').value, apiKey: $('inp-ai-key').value, baseUrl: $('inp-ai-base').value, model: $('inp-ai-model').value });
  if (!cfg.apiKey) { setStatus('ai-gen-status', '请先填入生图密钥', 'err'); return $('inp-ai-key').focus(); }
  const isBatch = state.createMode === 'batches', prompt = (isBatch ? $('txt-batch-prompt').value : $('txt-single-prompt').value).trim();
  $('btn-ai-generate').disabled = true;
  setStatus('ai-gen-status', isBatch ? `正在绘制第 ${state.activeBatch + 1} 批四格图，约 12–25 秒…` : '正在绘制全身立绘，约 10–20 秒…');
  try {
    const refPng = isBatch ? await buildCurrentReferenceDataUrl(state.activeBatch) : (state.refPhotoUrl || undefined);
    const res = await postJson('/api/workshop/ai-generate', { ...cfg, prompt, referenceImageBase64: refPng });
    const outB64 = res.imageBase64 || res.pngBase64 || res.dataUrl;
    if (!outB64) throw new Error('生图服务未返回有效图片');
    setStatus('ai-gen-status', '已生成并载入右侧舞台', 'ok');
    const dataUrl = toDataUrl(outB64);
    if (isBatch) await sliceIncomingBatchDataUrl(dataUrl, state.activeBatch); else await previewSingleCatDataUrl(dataUrl);
  } catch (err) { setStatus('ai-gen-status', err.message, 'err'); }
  finally { $('btn-ai-generate').disabled = false; }
}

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
    if (countTotalFilled() < 1) return;
    const edit = state.editingCat && !state.editingCat.isTemplate ? state.editingCat : null;
    const [packId, packName, variantId] = [edit ? edit.packId : 'my-cats', edit ? edit.packName : '我的猫咪', edit ? edit.variantId : ''];
    const poseList = state.cells.map((c) => c.dataUrl || ''), framesObj = {};
    POSE_SLOTS.forEach((slot, i) => { if (poseList[i]) framesObj[slot.key] = poseList[i]; });
    await postJson('/api/workshop/commit-batches', { packId, packName, variantId, name, variantName: name, color, frames: framesObj, poses: poseList, activate: true });
    await syncState();
    showToast(edit ? `已保存「${name}」并同步更新到桌面` : `「${name}」已跳上桌面陪伴你`);
    switchTab('gallery');
  } catch (err) {
    setStatus(state.createMode === 'single' ? 'single-status-msg' : 'batch-status-msg', err.message, 'err');
  } finally { btn.disabled = false; updateCommitBarAndStageHint(); }
}

// ── 右栏：活体动态试播舞台（7 种模式实时动画） ──────────────────────────────

function triggerStageBounce() {
  state.bounceAt = performance.now();
  state.hearts.push({ x: 130 + (Math.random() - 0.5) * 34, y: 52, born: state.bounceAt });
  if (state.hearts.length > 6) state.hearts.shift();
}

function pickStageSprite(now, t) {
  if (state.createMode === 'single') return state.singleCat.img ? { img: state.singleCat.img, bounds: state.singleCat.bounds, flip: false, isFallbackSingle: true } : null;
  const has = (i) => (state.cells[i]?.img ? state.cells[i] : null);
  const base = has(0) || state.cells.find((c) => Boolean(c.img));
  if (!base) return null;
  const pick = (i, alt = 0) => has(i) || has(alt) || base;
  switch (state.previewMode) {
    case 'walk':
    case 'run': {
      const [freq, stepFreq] = state.previewMode === 'run' ? [2.4, 11.5] : [1.35, 6.8];
      const [dirRight, stepAlt] = [Math.cos(t * freq) >= 0, Math.floor(t * stepFreq) % 2 === 0];
      if (dirRight) { const c = stepAlt ? (has(2) || base) : (has(0) || has(2) || base); return { img: c.img, bounds: c.bounds, flip: false, isFallbackSingle: !has(2) }; }
      if (has(3)) { const c = stepAlt ? has(3) : (has(0) || has(3)); return { img: c.img, bounds: c.bounds, flip: false, isFallbackSingle: false }; }
      const rb = stepAlt ? (has(2) || base) : base;
      return { img: rb.img, bounds: rb.bounds, flip: true, isFallbackSingle: !has(2) };
    }
    case 'wave': { const c = Math.floor(t * 3.6) % 3 === 0 ? (has(0) || pick(4)) : pick(4); return { img: c.img, bounds: c.bounds, flip: false, isFallbackSingle: !has(4) }; }
    case 'jump': { const phase = (t * 0.95) % 1, c = (phase > 0.18 && phase < 0.76) ? pick(5) : base; return { img: c.img, bounds: c.bounds, flip: false, isFallbackSingle: !has(5), jumpPhase: phase }; }
    case 'hold': { const c = pick(6, 5); return { img: c.img, bounds: c.bounds, flip: false, isFallbackSingle: !has(6) }; }
    case 'sleep': { const c = pick(8, 1); return { img: c.img, bounds: c.bounds, flip: false, isFallbackSingle: !has(8) }; }
    case 'yarn': { const c = Math.floor(t * 3.2) % 2 === 0 ? pick(9, 10) : pick(10, 7); return { img: c.img, bounds: c.bounds, flip: false, isFallbackSingle: !has(9) && !has(10) }; }
    default: {
      if (now < state.blinkUntil && has(1)) return { img: has(1).img, bounds: has(1).bounds, flip: false, isFallbackSingle: false };
      const cyc = Math.floor(t / 3.8) % 5;
      if (cyc === 2 && has(7)) return { img: has(7).img, bounds: has(7).bounds, flip: false, isFallbackSingle: false };
      if (cyc === 4 && has(11)) return { img: has(11).img, bounds: has(11).bounds, flip: false, isFallbackSingle: false };
      return { img: base.img, bounds: base.bounds, flip: false, isFallbackSingle: !has(1) };
    }
  }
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
    syncCanvasDpr(); ctx.clearRect(0, 0, W, H);
    if (now >= state.blinkNextAt) { state.blinkUntil = now + 170; state.blinkNextAt = now + 2900 + Math.random() * 1700; }
    const t = now / 1000, sp = pickStageSprite(now, t);
    if (!sp) return;
    const rootTheme = document.documentElement.dataset.theme;
    const isDark = rootTheme === 'dark' || (!rootTheme && Boolean(darkMq?.matches));
    let [cx, groundY, liftY, scaleX, scaleY, tilt] = [W / 2, 156, 0, 1, 1, 0];
    const mode = state.previewMode;
    if (mode === 'walk' || mode === 'run') {
      const [freq, stepFreq, span, hop] = mode === 'run' ? [2.4, 11.5, 68, 11] : [1.35, 6.8, 52, 5.5];
      cx = W / 2 + Math.sin(t * freq) * span; liftY = Math.abs(Math.sin(t * stepFreq)) * hop;
      tilt = Math.sin(t * stepFreq) * (mode === 'run' ? 0.065 : 0.038);
      if (sp.isFallbackSingle && Math.cos(t * freq) < 0) sp.flip = true;
    } else if (mode === 'jump') {
      const p = sp.jumpPhase ?? ((t * 0.95) % 1);
      if (p <= 0.18) { const k = Math.sin((p / 0.18) * Math.PI); scaleX = 1 + k * 0.13; scaleY = 1 - k * 0.14; }
      else if (p < 0.76) { liftY = Math.sin(((p - 0.18) / 0.58) * Math.PI) * 40; scaleX = 0.94; scaleY = 1.07; }
      else { const k = Math.sin(((p - 0.76) / 0.24) * Math.PI) * Math.exp(-(p - 0.76) * 8); scaleX = 1 + k * 0.12; scaleY = 1 - k * 0.11; }
    } else if (mode === 'hold') { liftY = 22; tilt = Math.sin(t * 3.1) * 0.13; scaleY = 1.03; scaleX = 0.97; }
    else if (mode === 'wave') { scaleY = 1 + Math.sin(t * 5.2) * 0.035; tilt = Math.sin(t * 6.4) * 0.055; }
    else if (mode === 'sleep') { const br = Math.sin(t * 1.6); scaleX = (sp.isFallbackSingle ? 1.05 : 1) + br * 0.022; scaleY = (sp.isFallbackSingle ? 0.92 : 1) - br * 0.02; }
    else if (mode === 'yarn') { tilt = Math.sin(t * 4.8) * 0.045; liftY = Math.abs(Math.sin(t * 4.8)) * 3; }
    else {
      const br = Math.sin(t * 2.3); scaleY = 1 + br * 0.022; scaleX = 1 - br * 0.014;
      if (now < state.blinkUntil && sp.isFallbackSingle) { scaleY *= 0.968; scaleX *= 1.02; }
    }
    const dt = (now - state.bounceAt) / 1000;
    if (state.bounceAt > 0 && dt >= 0 && dt < 0.75) {
      const env = Math.exp(-6.2 * dt), wv = Math.sin(dt * 21);
      scaleY += wv * env * 0.15; scaleX -= wv * env * 0.11; liftY += Math.max(0, Math.sin(dt * 11)) * env * 13;
    }
    const b = sp.bounds || { sx: 0, sy: 0, sw: sp.img.naturalWidth || 1, sh: sp.img.naturalHeight || 1 };
    const fit = Math.min(118 / Math.max(1, b.sw), 122 / Math.max(1, b.sh));
    const [dw, dh, shSc] = [b.sw * fit, b.sh * fit, Math.max(0.45, 1 - liftY / 95)];
    ctx.fillStyle = isDark ? 'rgba(0, 0, 0, 0.30)' : 'rgba(20, 22, 20, 0.14)';
    ctx.beginPath(); ctx.ellipse(cx, groundY + 2, Math.max(20, dw * 0.34 * shSc), 5.5 * shSc, 0, 0, Math.PI * 2); ctx.fill();
    ctx.save();
    ctx.translate(cx, mode === 'hold' ? groundY - liftY - dh * 0.86 : groundY - liftY);
    ctx.rotate(tilt); ctx.scale((sp.flip ? -1 : 1) * scaleX, scaleY);
    ctx.drawImage(sp.img, b.sx, b.sy, b.sw, b.sh, -dw / 2, mode === 'hold' ? -dh * 0.14 : -dh, dw, dh);
    ctx.restore();
    if (mode === 'yarn') {
      const [yx, yy] = [cx + 36 + Math.sin(t * 4.8) * 11, groundY - 7 - Math.abs(Math.cos(t * 4.8)) * 5];
      ctx.fillStyle = isDark ? '#D9896E' : '#C27358'; ctx.beginPath(); ctx.arc(yx, yy, 7.5, 0, Math.PI * 2); ctx.fill();
    }
    if (mode === 'sleep') {
      const zp = (t * 0.7) % 1;
      ctx.fillStyle = isDark ? 'rgba(210, 224, 212, 0.88)' : 'rgba(80, 96, 83, 0.82)'; ctx.font = '600 12px -apple-system, system-ui, sans-serif';
      ctx.globalAlpha = Math.sin(zp * Math.PI); ctx.fillText('z Z', cx + dw * 0.28 + zp * 10, groundY - dh * 0.78 - zp * 18); ctx.globalAlpha = 1;
    }
    state.hearts = state.hearts.filter((p) => now - p.born < 850);
    for (const p of state.hearts) {
      const age = (now - p.born) / 850;
      ctx.globalAlpha = 1 - age; ctx.fillStyle = isDark ? '#DF8B7C' : '#C46858'; ctx.font = '13px -apple-system, sans-serif';
      ctx.fillText('♥', p.x, p.y - age * 22); ctx.globalAlpha = 1;
    }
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
  const s = state.settings, [ms, ss] = [Number(s.mainScale ?? 1.0), Number(s.subagentScale ?? 0.75)];
  $('rng-main-scale').value = String(ms); $('val-main-scale').textContent = `${Math.round(ms * 100)}%`;
  $('rng-sub-scale').value = String(ss); $('val-sub-scale').textContent = `${Math.round(ss * 100)}%`;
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
  $('chk-telemetry').checked = s.showTelemetryBar !== false;
  $('chk-click-lock').checked = Boolean(s.clickThroughLocked);

  const subHudOn = s.showSubagentHud !== false;
  $('chk-sub-hud').checked = subHudOn; $('sub-hud-children').hidden = !subHudOn;
  $('chk-sub-name').checked = s.showSubagentName !== false;
  $('chk-sub-progress').checked = s.showSubagentProgress !== false;
  $('chk-sub-bar').checked = s.showSubagentBar !== false;
  setSegActive('seg-safety-gate', 'gate', (!s.safetyGateEnabled || (!s.interceptAllCommands && !s.interceptRiskyOnly)) ? 'off' : (s.interceptAllCommands ? 'all' : 'risky'));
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

function initWorkshop() {
  initAppearance();
  $('lbl-single-drop-main').textContent = `把画好的 1 张全身立绘拖到这里，或直接按 ${KBD_PASTE} 粘贴`;
  $('lbl-click-lock').textContent = IS_WIN ? '鼠标穿透锁定（Alt+Shift+W）' : '鼠标穿透锁定（⌥⇧W）';

  const savedAi = loadSessionAiConfig();
  $('sel-ai-provider').value = savedAi.provider; $('inp-ai-key').value = savedAi.apiKey;
  $('inp-ai-base').value = savedAi.baseUrl; $('inp-ai-model').value = savedAi.model;

  renderStyleChips(); buildPoseGridDom(); syncAllPrompts(true); renderStudioState();
  startLiveStageLoop(); ensureDemoThumbLoaded();

  document.querySelectorAll('[data-tab]').forEach((b) => { b.onclick = () => switchTab(b.dataset.tab); });
  $('btn-toggle-pet').onclick = () => patchSettings({ petHidden: !state.settings.petHidden });
  $('btn-goto-create').onclick = () => { resetStudioToNewCat(); switchTab('create'); };
  $('btn-restore-dahei').onclick = async () => { await postJson('/api/workshop/pack/restore-dahei'); await syncState(); showToast('已恢复默认「大黑」'); };
  $('btn-mode-batches').onclick = () => setCreateMode('batches');
  $('btn-mode-single').onclick = () => setCreateMode('single');
  $('btn-exit-edit').onclick = resetStudioToNewCat;

  ['inp-cat-name', 'inp-cat-traits', 'inp-custom-style'].forEach((id) => { $(id).oninput = () => syncAllPrompts(false); });
  $('inp-cat-color').oninput = () => { state.colorTouched = true; };

  bindDropzone($('ref-dropzone'), $('inp-ref-photo'), handleRefPhotoFile);
  $('btn-clear-ref').onclick = (e) => {
    e.stopPropagation(); state.refPhotoUrl = ''; state.refPhotoImg = null;
    $('img-ref-preview').hidden = true; $('img-ref-preview').removeAttribute('src');
    $('ref-empty-copy').hidden = false; $('btn-clear-ref').hidden = true; syncAllPrompts(true);
  };
  $('btn-download-ref').onclick = () => downloadBatchReferencePng(state.activeBatch);
  $('btn-single-dl-ref').onclick = () => downloadBatchReferencePng(0);
  bindDropzone($('batch-dropzone'), $('inp-batch-image'), handleBatchFile);
  bindDropzone($('single-dropzone'), $('inp-single-image'), handleSingleFile);

  bindPromptRelay({
    copyBtn: 'btn-copy-batch-prompt', copyLbl: 'lbl-copy-batch-prompt', copyDefault: '一键复制本批指令',
    getToast: () => `第 ${state.activeBatch + 1} 批绘画指令已复制`, messyBtn: 'btn-batch-messy-copy',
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

  ['sel-ai-provider', 'inp-ai-key', 'inp-ai-base', 'inp-ai-model'].forEach((id) => {
    $(id).addEventListener('input', () => saveSessionAiConfig({ provider: $('sel-ai-provider').value, apiKey: $('inp-ai-key').value, baseUrl: $('inp-ai-base').value, model: $('inp-ai-model').value }));
  });
  $('btn-ai-generate').onclick = runDirectAiGenerate;

  $('live-stage-pedestal').onclick = triggerStageBounce;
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
    const ok = await copyTextSafe(buildSingleCellPrompt({ cellIndex: state.selectedCell, styleId: state.styleId, customStyle: $('inp-custom-style').value, traits: $('inp-cat-traits').value }));
    if (ok) flashButtonLabel($('btn-cell-copy-prompt'), '已复制 ✓', '复制本格单画指令');
    showToast(ok ? `已复制「${POSE_SLOTS[state.selectedCell].full}」单格指令` : '复制未成功');
  };
  document.querySelectorAll('[data-cell-nudge]').forEach((b) => { b.onclick = () => { const [dDx, dDy] = b.dataset.cellNudge.split(',').map(Number); transformSelectedCell({ dDx, dDy }); }; });
  document.querySelectorAll('[data-cell-scale]').forEach((b) => { b.onclick = () => transformSelectedCell({ dScale: Number(b.dataset.cellScale) }); });
  $('btn-cell-flip').onclick = () => transformSelectedCell({ toggleFlip: true });
  $('btn-cell-clear').onclick = async () => { if (state.selectedCell >= 0) { await setCellDataUrl(state.selectedCell, '', { resetTransform: true }); renderStudioState(); setStatus('refiner-status', '已清空当前动作格'); } };
  $('btn-commit-main').onclick = commitMainAction;

  window.addEventListener('paste', (e) => {
    const file = Array.from(e.clipboardData?.files || []).find((f) => f.type.startsWith('image/'));
    if (!file) return;
    e.preventDefault();
    if (document.activeElement === $('ref-dropzone')) return handleRefPhotoFile(file);
    if ($('panel-create').hidden) switchTab('create');
    if (state.createMode === 'batches' && state.selectedCell >= 0 && (Date.now() < state.singleCellPasteArmedUntil || $('cell-refiner').contains(document.activeElement))) {
      state.singleCellPasteArmedUntil = 0; return replaceSingleCellWithFile(state.selectedCell, file);
    }
    return state.createMode === 'single' ? handleSingleFile(file) : handleBatchFile(file);
  });

  $('fold-geek-lab').addEventListener('toggle', () => { if ($('fold-geek-lab').open) refreshAgentsStatus(); });
  $('btn-refresh-agents').onclick = refreshAgentsStatus;

  [['rng-main-scale', 'val-main-scale', 'mainScale'], ['rng-sub-scale', 'val-sub-scale', 'subagentScale']].forEach(([rId, vId, key]) => {
    $(rId).oninput = (e) => { $(vId).textContent = `${Math.round(Number(e.target.value) * 100)}%`; };
    $(rId).onchange = (e) => patchSettings({ [key]: Number(e.target.value) });
  });
  document.querySelectorAll('#seg-temperament .seg-btn').forEach((b) => { b.onclick = () => patchSettings({ temperament: b.dataset.temp }); });
  document.querySelectorAll('#seg-hydration .seg-btn').forEach((b) => { b.onclick = () => patchSettings({ hydrationMinutes: Number(b.dataset.hydration) }); });
  document.querySelectorAll('#seg-bedtime .seg-btn').forEach((b) => { b.onclick = () => patchSettings({ bedtimeHour: Number(b.dataset.bedtime) }); });
  $('chk-roam').onchange = (e) => patchSettings({ roam: e.target.checked ? 'free' : 'off' });
  $('chk-power-saver').onchange = (e) => patchSettings({ powerSaverFps: e.target.checked ? 24 : 60 });
  $('btn-reset-pos').onclick = async () => { await postJson('/api/reset-position'); showToast('已把猫咪放回桌面角落'); };
  $('btn-open-packs-dir').onclick = () => postJson('/api/packs/open-dir');

  [['chk-perch-windows', 'perchOnWindows'], ['chk-sound', 'soundOn'], ['chk-geek-enabled', 'geekCompanionEnabled'], ['chk-speech', 'showSpeechBubble'], ['chk-status-pill', 'showStatusPill'], ['chk-telemetry', 'showTelemetryBar'], ['chk-click-lock', 'clickThroughLocked']]
    .forEach(([id, key]) => { $(id).onchange = (e) => patchSettings({ [key]: e.target.checked }); });

  $('chk-sub-hud').onchange = (e) => {
    const on = e.target.checked, patch = { showSubagentHud: on };
    if (on && !state.settings.showSubagentName && !state.settings.showSubagentProgress && !state.settings.showSubagentBar) Object.assign(patch, { showSubagentName: true, showSubagentProgress: true, showSubagentBar: true });
    patchSettings(patch);
  };
  [['showSubagentName', 'chk-sub-name'], ['showSubagentProgress', 'chk-sub-progress'], ['showSubagentBar', 'chk-sub-bar']].forEach(([key, id]) => {
    $(id).onchange = (e) => {
      const checked = e.target.checked, anyLeft = ['chk-sub-name', 'chk-sub-progress', 'chk-sub-bar'].some((cid) => (cid === id ? checked : $(cid).checked));
      patchSettings({ [key]: checked, ...(!anyLeft ? { showSubagentHud: false } : {}) });
    };
  });
  document.querySelectorAll('#seg-safety-gate .seg-btn').forEach((b) => {
    b.onclick = () => {
      const m = b.dataset.gate;
      patchSettings(m === 'all' ? { safetyGateEnabled: true, interceptAllCommands: true, interceptRiskyOnly: true }
        : (m === 'risky' ? { safetyGateEnabled: true, interceptAllCommands: false, interceptRiskyOnly: true }
          : { safetyGateEnabled: false, interceptAllCommands: false, interceptRiskyOnly: false }));
    };
  });
  $('btn-test-subs').onclick = () => postJson('/api/subagents/test');
  $('btn-clear-subs').onclick = () => postJson('/api/subagents/clear');

  document.addEventListener('click', (e) => { if (state.menuEl && !state.menuEl.contains(e.target)) closeFloatingMenu(); });
  document.addEventListener('keydown', (e) => { if (e.key === 'Escape') closeFloatingMenu(); });
  const initHash = location.hash.replace(/^#/, '');
  if (['gallery', 'create', 'settings'].includes(initHash)) switchTab(initHash);
  syncState();
  setInterval(syncState, 5000);
}

initWorkshop();
