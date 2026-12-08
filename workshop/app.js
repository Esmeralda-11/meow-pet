// MeowPet 2.0 猫咪工坊主程序：陈列馆切猫、3 批 × 4 格免费 AI 接力、12 格逐格精修、活体物理试播与系统设置

import {
  STYLE_PRESETS, BATCH_META, POSE_SLOTS, PREVIEW_MODES,
  buildBatchPrompt, buildSingleCellPrompt, buildSingleCatPrompt, composeReferencePngDataUrl,
  loadSessionAiConfig, saveSessionAiConfig, copyTextSafe, sampleDominantCatColor, translateFriendlyError,
} from './prompt-kit.js';

const $ = (id) => document.getElementById(id);
const IS_WIN = typeof navigator !== 'undefined' && /win/i.test(navigator.platform || navigator.userAgent || '');
const KBD_PASTE = IS_WIN ? 'Ctrl+V' : '⌘V';
const [CELL_W, CELL_H] = [192, 208];

function h(tag, props = {}, ...children) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (v === null || v === undefined || v === false) continue;
    if (k === 'className') el.className = v;
    else if (k.startsWith('on') && typeof v === 'function') el[k] = v;
    else if (k === 'disabled') el.disabled = Boolean(v);
    else el.setAttribute(k, String(v));
  }
  for (const ch of children) if (ch !== null && ch !== undefined && ch !== false) el.append(ch);
  return el;
}

const makeEmptyCell = () => ({ baseUrl: '', dataUrl: '', img: null, bounds: null, dx: 0, dy: 0, scale: 1, flipX: false });

const state = {
  packs: [], settings: {}, pendingApprovals: [], syncSeq: 0, laserTimer: 0, menuEl: null,
  createMode: 'batches', editingCat: null, styleId: 'dahei', colorTouched: false,
  refPhotoUrl: '', refPhotoImg: null, demoThumbImg: null,
  activeBatch: 0, batchPromptEdited: [false, false, false], batchPromptDrafts: ['', '', ''], singlePromptEdited: false,
  cells: Array.from({ length: 12 }, makeEmptyCell), selectedCell: -1, singleCellPasteArmedUntil: 0,
  singleCat: { dataUrl: '', img: null, bounds: null },
  previewMode: 'idle', stageRaf: 0, bounceAt: 0, blinkNextAt: 0, blinkUntil: 0, hearts: [],
};

const toDataUrl = (b64, mime = 'image/png') => {
  const s = String(b64 || '').trim();
  if (!s) return '';
  return /^(data:image\/|https?:\/\/|\/)/.test(s) ? s : `data:${mime};base64,${s}`;
};

function loadImage(src, crossOrigin = false) {
  return new Promise((resolve, reject) => {
    const img = new Image();
    if (crossOrigin) img.crossOrigin = 'anonymous';
    img.onload = () => resolve(img);
    img.onerror = () => reject(new Error('无法读取该图片，请换一张清晰的 PNG 或 WebP 图片试试'));
    img.src = src;
  });
}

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

function readFileAsDataURL(file, maxEdge = 2200) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = async () => {
      const raw = String(reader.result || '');
      if (file.type === 'image/gif' || file.size < 1_800_000) return resolve(raw);
      try {
        const img = await loadImage(raw);
        const sc = Math.min(1, maxEdge / Math.max(img.naturalWidth || 1, img.naturalHeight || 1));
        if (sc >= 1) return resolve(raw);
        const cv = document.createElement('canvas');
        cv.width = Math.max(1, Math.round(img.naturalWidth * sc));
        cv.height = Math.max(1, Math.round(img.naturalHeight * sc));
        cv.getContext('2d').drawImage(img, 0, 0, cv.width, cv.height);
        resolve(cv.toDataURL('image/png'));
      } catch { resolve(raw); }
    };
    reader.onerror = () => reject(new Error('读取图片失败，请换一张图片再试'));
    reader.readAsDataURL(file);
  });
}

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

// ── 图像边界检测与前端无缝兜底引擎 ──────────────────────────────────────────

function detectAlphaBounds(img) {
  const [w, h] = [img.naturalWidth || img.width || 1, img.naturalHeight || img.height || 1];
  const sc = Math.min(1, 220 / Math.max(w, h));
  const [sw, sh] = [Math.max(1, Math.round(w * sc)), Math.max(1, Math.round(h * sc))];
  const cv = document.createElement('canvas');
  cv.width = sw; cv.height = sh;
  const ctx = cv.getContext('2d', { willReadFrequently: true });
  ctx.drawImage(img, 0, 0, sw, sh);
  const { data } = ctx.getImageData(0, 0, sw, sh);
  let minX = sw, minY = sh, maxX = -1, maxY = -1;
  for (let y = 0; y < sh; y++) {
    for (let x = 0; x < sw; x++) {
      if (data[(y * sw + x) * 4 + 3] > 20) {
        if (x < minX) minX = x; if (x > maxX) maxX = x;
        if (y < minY) minY = y; if (y > maxY) maxY = y;
      }
    }
  }
  if (maxX < minX) return { empty: true, sx: 0, sy: 0, sw: w, sh: h };
  return {
    empty: false, sx: Math.max(0, Math.floor(minX / sc)), sy: Math.max(0, Math.floor(minY / sc)),
    sw: Math.min(w, Math.ceil((maxX - minX + 1) / sc)), sh: Math.min(h, Math.ceil((maxY - minY + 1) / sc)),
  };
}

function renderTransformedCellCanvas(img, { dx = 0, dy = 0, scale = 1, flipX = false } = {}) {
  const cv = document.createElement('canvas');
  cv.width = CELL_W; cv.height = CELL_H;
  const ctx = cv.getContext('2d');
  const b = detectAlphaBounds(img);
  if (b.empty) return '';
  const fit = Math.min((CELL_W - 20) / Math.max(1, b.sw), (CELL_H - 20) / Math.max(1, b.sh)) * Math.max(0.45, Math.min(1.8, scale || 1));
  const [dw, dh] = [b.sw * fit, b.sh * fit];
  ctx.save();
  ctx.translate(CELL_W / 2 + (dx || 0), CELL_H - 8 + (dy || 0));
  if (flipX) ctx.scale(-1, 1);
  ctx.drawImage(img, b.sx, b.sy, b.sw, b.sh, -dw / 2, -dh, dw, dh);
  ctx.restore();
  return cv.toDataURL('image/png');
}

async function stripSingleQuadFallback(quadDataUrl) {
  const res = await postJson('/api/workshop/preview-cat', { imageBase64: quadDataUrl });
  const raw = res.previewUrl || res.dataUrl || res.previewBase64 || res.imageBase64 || res.pngBase64;
  return { dataUrl: toDataUrl(raw), color: res.dominantColor || res.suggestedColor || '' };
}

async function sliceBatchClientFallback(imageDataUrl) {
  const img = await loadImage(imageDataUrl);
  const [hw, hh] = [Math.max(1, Math.floor(img.naturalWidth / 2)), Math.max(1, Math.floor(img.naturalHeight / 2))];
  const [padX, padY, urls] = [Math.floor(hw * 0.02), Math.floor(hh * 0.02), []];
  let suggestedColor = '';
  for (let i = 0; i < 4; i++) {
    const cv = document.createElement('canvas');
    cv.width = Math.max(1, hw - padX * 2); cv.height = Math.max(1, hh - padY * 2);
    cv.getContext('2d').drawImage(img, (i % 2) * hw + padX, Math.floor(i / 2) * hh + padY, cv.width, cv.height, 0, 0, cv.width, cv.height);
    const stripped = await stripSingleQuadFallback(cv.toDataURL('image/png'));
    if (!suggestedColor && stripped.color) suggestedColor = stripped.color;
    urls.push(renderTransformedCellCanvas(await loadImage(stripped.dataUrl)));
  }
  return { cells: urls, dominantColor: suggestedColor };
}

async function extractPosesClientFallback(variant) {
  const src = `${variant.assetUrl}${variant.assetUrl.includes('?') ? '&' : '?'}t=${Date.now()}`;
  const img = await loadImage(src, true);
  const [cols, rows] = [Math.max(1, Number(variant.cols) || 1), Math.max(1, Number(variant.rows) || 1)];
  if (cols === 1 && rows === 1) return [renderTransformedCellCanvas(img), ...Array(11).fill('')];
  const [cw, ch] = [Math.floor(img.naturalWidth / cols), Math.floor(img.naturalHeight / rows)];
  const grab = (r, c, mirror = false) => {
    if (r >= rows || c >= cols) return '';
    const cv = document.createElement('canvas');
    cv.width = cw; cv.height = ch;
    const ctx = cv.getContext('2d', { willReadFrequently: true });
    if (mirror) { ctx.translate(cw, 0); ctx.scale(-1, 1); }
    ctx.drawImage(img, c * cw, r * ch, cw, ch, 0, 0, cw, ch);
    const { data } = ctx.getImageData(0, 0, cw, ch);
    for (let i = 3; i < data.length; i += 16) if (data[i] > 20) return cv.toDataURL('image/png');
    return '';
  };
  if (cols >= 8 && rows >= 11) {
    return [
      grab(0, 0), grab(0, 2) || grab(0, 1), grab(1, 0), grab(2, 0) || grab(1, 0, true),
      grab(3, 1) || grab(3, 0), grab(4, 2) || grab(4, 1), grab(4, 5) || grab(4, 2), grab(5, 1) || grab(5, 0),
      grab(6, 2) || grab(6, 0), grab(7, 1) || grab(7, 0), grab(8, 1) || grab(8, 0), grab(9, 0) || grab(0, 0),
    ];
  }
  if (cols === 4 && rows === 3) return Array.from({ length: 12 }, (_, idx) => grab(Math.floor(idx / 4), idx % 4));
  return Array.from({ length: 12 }, (_, idx) => grab(Math.floor(idx / cols) % rows, idx % cols));
}

function extractPoseUrlFromItem(item) {
  if (!item) return '';
  if (typeof item === 'string') return toDataUrl(item);
  if (item.empty === true || item.hasImage === false || item.hasPose === false) return '';
  return toDataUrl(item.dataUrl || item.previewUrl || item.imageUrl || item.url || item.imageBase64 || item.pngBase64 || item.previewBase64 || '');
}

// ── 顶部外观、导航与全局状态同步 ───────────────────────────────────────────

function initAppearance() {
  const applyPalette = (pal) => {
    const valid = ['forest', 'graphite', 'amber', 'ocean'].includes(pal) ? pal : 'forest';
    document.documentElement.dataset.palette = valid;
    localStorage.setItem('meow-palette', valid);
    document.querySelectorAll('.tint-dot').forEach((b) => b.classList.toggle('is-active', b.dataset.palette === valid));
  };
  applyPalette(localStorage.getItem('meow-palette') || 'forest');
  document.querySelectorAll('.tint-dot').forEach((b) => { b.onclick = () => applyPalette(b.dataset.palette); });

  const themes = ['system', 'light', 'dark'];
  const labels = { system: '自动', light: '浅色', dark: '深色' };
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
  if (location.hash !== `#${valid}`) history.replaceState(null, '', `#${valid}`);
}

async function triggerLaserToy() {
  const btn = $('btn-laser-toy');
  try {
    await postJson('/api/toy', { toy: 'laser', durationSec: 25 });
    btn.classList.add('is-playing'); $('lbl-laser-toy').textContent = '逗猫中';
    showToast('桌面已放出激光红点，快看猫咪追逐吧');
    clearTimeout(state.laserTimer);
    state.laserTimer = setTimeout(() => { btn.classList.remove('is-playing'); $('lbl-laser-toy').textContent = '逗猫'; }, 25000);
  } catch (err) { showToast(err.message); }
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

// ── 1. 我的猫咪陈列馆 ──────────────────────────────────────────────────────

function closeFloatingMenu() {
  if (state.menuEl) { state.menuEl.remove(); state.menuEl = null; }
  document.querySelectorAll('.cat-menu-btn.is-open').forEach((b) => b.classList.remove('is-open'));
}

const isSingleVariant = (v) => v.layout === 'single-image' || (Number(v.cols || 1) === 1 && Number(v.rows || 1) === 1);
const getVariantBadgeText = (v) => {
  if (isSingleVariant(v)) return '单图微动';
  const n = Number(v.poseCount || v.filledPoses || 0);
  return n > 0 ? `${n} 动作` : '12 动作';
};

function openCatCardMenu(btnEl, pack, variant, totalVariants, hasDahei) {
  closeFloatingMenu();
  btnEl.classList.add('is-open');
  const canDelete = totalVariants > 1 && !pack.isTemplate;

  const menu = h('div', { className: 'floating-menu', role: 'menu' },
    !pack.isTemplate && h('button', {
      type: 'button', className: 'menu-item',
      onclick: async () => {
        closeFloatingMenu();
        const next = await openDialog({ title: '修改猫咪名字', defaultValue: variant.name, okText: '保存' });
        if (!next || next === variant.name) return;
        try {
          await postJson('/api/workshop/pack/rename', { packId: pack.id, variantId: variant.id, name: next, variantName: next });
          await syncState(); showToast(`已改名为「${next}」`);
        } catch (err) { showToast(err.message); }
      },
    }, '改名'),
    !pack.isTemplate && h('button', {
      type: 'button', className: 'menu-item is-danger', disabled: !canDelete,
      onclick: async () => {
        closeFloatingMenu();
        if (!canDelete) return;
        const yes = await openDialog({ title: `移除「${variant.name}」？`, message: '移除后该猫咪将从本地陈列馆删除。', okText: '确认删除', danger: true });
        if (!yes) return;
        try {
          await postJson('/api/workshop/pack/delete', { packId: pack.id, variantId: variant.id });
          if (state.editingCat?.packId === pack.id && state.editingCat?.variantId === variant.id) resetStudioToNewCat();
          await syncState(); showToast(`已删除「${variant.name}」`);
        } catch (err) { showToast(err.message); }
      },
    }, canDelete ? '删猫' : '删猫（至少留 1 只）'),
    !hasDahei && h('button', {
      type: 'button', className: 'menu-item',
      onclick: async () => {
        closeFloatingMenu();
        await postJson('/api/workshop/pack/restore-dahei');
        await syncState(); showToast('已恢复默认「大黑」');
      },
    }, '恢复默认大黑')
  );

  document.body.appendChild(menu);
  state.menuEl = menu;
  const r = btnEl.getBoundingClientRect();
  const [mw, mh] = [menu.offsetWidth || 152, menu.offsetHeight || 92];
  menu.style.left = `${Math.min(window.innerWidth - mw - 12, Math.max(12, r.right - mw))}px`;
  menu.style.top = `${r.bottom + mh + 12 <= window.innerHeight ? r.bottom + 6 : Math.max(12, r.top - mh - 6)}px`;
}

function renderGallery() {
  const root = $('gallery-list');
  root.innerHTML = '';
  const ordered = [...state.packs].sort((a, b) => (
    (a.id === 'dahei') !== (b.id === 'dahei') ? (a.id === 'dahei' ? 1 : -1) : (a.id || '').localeCompare(b.id || '')
  ));
  const totalVariants = ordered.reduce((acc, p) => acc + (p.variants?.length || 0), 0);
  const hasDahei = ordered.some((p) => (p.variants || []).some((v) => v.id === 'dahei'));
  $('btn-restore-dahei').hidden = hasDahei;

  for (const pack of ordered) {
    const head = h('div', { className: 'shelf-head' },
      h('div', { className: 'shelf-title-wrap' },
        h('h2', { className: 'shelf-title' }, pack.slotLabel || pack.name || pack.id),
        h('span', { className: 'count-pill' }, `${pack.variants?.length || 0} 只`)
      ),
      !pack.isTemplate && h('button', {
        type: 'button', className: 'btn btn-ghost btn-xs',
        onclick: async () => {
          const next = await openDialog({ title: '修改分组名称', defaultValue: pack.name, okText: '保存' });
          if (next && next !== pack.name) { await postJson('/api/workshop/pack/rename', { packId: pack.id, name: next }); syncState(); }
        },
      }, '改组名')
    );

    const grid = h('div', { className: 'cat-grid' });
    for (const v of pack.variants || []) {
      const active = state.settings.packId === pack.id && state.settings.variantId === v.id;
      const card = h('div', { className: `cat-card${active ? ' is-active' : ''}` },
        h('button', {
          type: 'button', className: 'cat-select-btn',
          onclick: async () => {
            try { await postJson('/api/settings', { packId: pack.id, variantId: v.id }); await syncState(); }
            catch (err) { showToast(err.message); }
          },
        },
          h('div', { className: 'cat-art-frame' }, h('img', { className: 'cat-thumb', src: v.thumbUrl || v.assetUrl || '', alt: v.name })),
          h('div', { className: 'cat-meta' },
            h('span', { className: 'cat-name' }, v.name),
            h('div', { className: 'cat-badges' },
              h('span', { className: 'meta-tag' }, getVariantBadgeText(v)),
              active && h('span', { className: 'active-tag' }, '陪伴中')
            )
          )
        ),
        h('div', { className: 'cat-card-foot' },
          h('button', { type: 'button', className: 'refine-jump-btn', onclick: (e) => { e.stopPropagation(); openCatInRefiner(pack, v); } }, '精修动作')
        )
      );
      if (!pack.isTemplate || !hasDahei) {
        const menuBtn = h('button', {
          type: 'button', className: 'cat-menu-btn', title: '更多操作', 'aria-label': `${v.name} 更多操作`,
          onclick: (e) => { e.stopPropagation(); openCatCardMenu(menuBtn, pack, v, totalVariants, hasDahei); },
        }, '⋯');
        card.appendChild(menuBtn);
      }
      grid.appendChild(card);
    }
    root.appendChild(h('section', { className: 'shelf-block' }, head, grid));
  }
}

// ── 2. 制作猫咪工作台（12 动作精绘 & 30 秒单图速成） ─────────────────────────

async function setCellDataUrl(idx, rawUrl, { resetTransform = true } = {}) {
  const cell = state.cells[idx];
  if (!cell) return;
  const cleanUrl = toDataUrl(rawUrl);
  if (!cleanUrl) { Object.assign(cell, makeEmptyCell()); updatePoseCellDom(idx); return; }
  try {
    const img = await loadImage(cleanUrl, true);
    const bounds = detectAlphaBounds(img);
    if (bounds.empty) Object.assign(cell, makeEmptyCell());
    else {
      cell.dataUrl = cleanUrl; cell.img = img; cell.bounds = bounds;
      if (resetTransform || !cell.baseUrl) Object.assign(cell, { baseUrl: cleanUrl, dx: 0, dy: 0, scale: 1, flipX: false });
    }
  } catch { Object.assign(cell, makeEmptyCell()); }
  updatePoseCellDom(idx);
}

async function openCatInRefiner(pack, variant) {
  switchTab('create');
  setCreateMode('batches');
  state.editingCat = { packId: pack.id, packName: pack.name || '我的猫咪', variantId: variant.id, name: variant.name || '猫咪', isTemplate: Boolean(pack.isTemplate) };
  $('inp-cat-name').value = variant.name || '';
  if (variant.color && /^#[0-9a-fA-F]{6}$/.test(variant.color)) { $('inp-cat-color').value = variant.color; state.colorTouched = true; }
  $('editing-banner').hidden = false;
  $('editing-label').textContent = `正在精修：${variant.name}`;
  setStatus('batch-status-msg', '正在载入该猫咪的 12 个动作槽位…');

  try {
    let urls = [];
    try {
      const res = await api(`/api/workshop/cat-poses?packId=${encodeURIComponent(pack.id)}&variantId=${encodeURIComponent(variant.id)}`);
      const list = res.poses || res.cells || res.slots || [];
      if (Array.isArray(list) && list.length > 0) {
        urls = Array.from({ length: 12 }, (_, i) => extractPoseUrlFromItem(list[i]));
      } else if (res.frames && typeof res.frames === 'object') {
        urls = POSE_SLOTS.map((slot) => extractPoseUrlFromItem(res.frames[slot.key]));
      }
      if (res.color && /^#[0-9a-fA-F]{6}$/.test(res.color)) $('inp-cat-color').value = res.color;
    } catch (err) {
      if (err.status !== 404) throw err;
      urls = await extractPosesClientFallback(variant);
    }
    await Promise.all(Array.from({ length: 12 }, (_, i) => setCellDataUrl(i, urls[i] || '', { resetTransform: true })));
    state.activeBatch = [0, 1, 2].find((b) => countBatchFilled(b) < 4) ?? 0;
    const firstFilledIdx = state.cells.findIndex((c) => Boolean(c.img));
    selectPoseCell(firstFilledIdx >= 0 ? firstFilledIdx : 0, false);
    state.previewMode = 'idle';
    renderStudioState();
    triggerStageBounce();
    setStatus('batch-status-msg', `已载入「${variant.name}」，点右侧任意一格即可微调或补齐批次`, 'ok');
  } catch (err) { setStatus('batch-status-msg', err.message, 'err'); }
}

function resetStudioToNewCat() {
  state.editingCat = null;
  $('editing-banner').hidden = true;
  $('inp-cat-name').value = '';
  state.colorTouched = false;
  state.cells = Array.from({ length: 12 }, makeEmptyCell);
  state.selectedCell = -1;
  state.activeBatch = 0;
  state.batchPromptEdited = [false, false, false];
  $('cell-refiner').hidden = true;
  $('batch-status-msg').hidden = true;
  $('batch-messy-card').hidden = true;
  buildPoseGridDom();
  renderStudioState();
}

function setCreateMode(mode) {
  state.createMode = mode === 'single' ? 'single' : 'batches';
  const isBatch = state.createMode === 'batches';
  $('btn-mode-batches').classList.toggle('is-active', isBatch);
  $('btn-mode-batches').setAttribute('aria-selected', String(isBatch));
  $('btn-mode-single').classList.toggle('is-active', !isBatch);
  $('btn-mode-single').setAttribute('aria-selected', String(!isBatch));
  $('pane-batches-left').hidden = !isBatch;
  $('pane-single-left').hidden = isBatch;
  $('poses-panel').hidden = !isBatch;
  $('lbl-direct-fold').textContent = isBatch ? '我有接口密钥 · 本批一键直出' : '我有接口密钥 · 单图一键直出';
  renderStudioState();
}

const countBatchFilled = (bIdx) => [0, 1, 2, 3].reduce((n, k) => n + (state.cells[bIdx * 4 + k]?.img ? 1 : 0), 0);
const countTotalFilled = () => state.cells.reduce((n, c) => n + (c.img ? 1 : 0), 0);
const hasBatch1LockedRef = () => countBatchFilled(0) > 0;

function renderStyleChips() {
  const wrap = $('style-chips');
  wrap.innerHTML = '';
  for (const preset of STYLE_PRESETS) {
    const active = preset.id === state.styleId;
    wrap.appendChild(h('button', {
      type: 'button', className: `style-chip${active ? ' is-active' : ''}`, role: 'radio', 'aria-checked': String(active),
      onclick: () => {
        state.styleId = preset.id;
        $('custom-style-wrap').hidden = preset.id !== 'custom';
        renderStyleChips(); syncAllPrompts(true);
        if (preset.id === 'custom') $('inp-custom-style').focus();
      },
    }, preset.label));
  }
}

function syncAllPrompts(force = false) {
  const [catName, customStyle, hasPhoto, locked] = [$('inp-cat-name').value, $('inp-custom-style').value, Boolean(state.refPhotoUrl), hasBatch1LockedRef()];
  for (let b = 0; b < 3; b++) {
    if (force || !state.batchPromptEdited[b]) {
      state.batchPromptDrafts[b] = buildBatchPrompt({ batchIndex: b, catName, styleId: state.styleId, customStyle, hasPhoto, hasLockedRef: locked });
      if (force) state.batchPromptEdited[b] = false;
    }
  }
  const curBatchText = state.batchPromptDrafts[state.activeBatch];
  $('txt-batch-prompt').value = curBatchText;
  $('batch-prompt-count').textContent = `当前指令 ${curBatchText.length} 字（上限 160 字）`;
  $('btn-reset-batch-prompt').hidden = !state.batchPromptEdited[state.activeBatch];

  if (force || !state.singlePromptEdited) {
    const singleText = buildSingleCatPrompt({ catName, styleId: state.styleId, customStyle, hasPhoto });
    $('txt-single-prompt').value = singleText;
    $('single-prompt-count').textContent = `当前指令 ${singleText.length} 字（上限 95 字）`;
    if (force) { state.singlePromptEdited = false; $('btn-reset-single-prompt').hidden = true; }
  }
}

function renderBatchTabsAndRelay() {
  const tabsWrap = $('batch-tabs');
  tabsWrap.innerHTML = '';
  for (const meta of BATCH_META) {
    const filled = countBatchFilled(meta.index);
    const [done, active] = [filled === 4, meta.index === state.activeBatch];
    tabsWrap.appendChild(h('button', {
      type: 'button', className: `batch-tab${active ? ' is-active' : ''}`, role: 'tab', 'aria-selected': String(active),
      onclick: () => {
        state.activeBatch = meta.index; state.singleCellPasteArmedUntil = 0;
        $('batch-messy-card').hidden = true; $('batch-status-msg').hidden = true;
        renderStudioState();
      },
    },
      h('div', { className: 'batch-tab-top' },
        h('span', { className: 'batch-tab-num' }, meta.shortTitle),
        h('span', { className: `batch-tab-count${done ? ' is-done' : ''}` }, done && h('span', { className: 'batch-done-dot' }), `${filled}/4`)
      ),
      h('span', { className: 'batch-tab-sub' }, meta.subtitle)
    ));
  }
  const curMeta = BATCH_META[state.activeBatch];
  const locked = hasBatch1LockedRef();
  $('batch-guide-text').textContent = state.activeBatch === 0 ? curMeta.guideNew : (locked ? curMeta.guideLocked : curMeta.guideUnlocked);
  $('lbl-download-ref').textContent = (state.activeBatch > 0 && locked) ? '下载角色锁定图' : '下载本批参考图';
  $('lbl-batch-drop-main').textContent = `把第 ${state.activeBatch + 1} 批画好的 2×2 四格图拖到这里，或直接按 ${KBD_PASTE} 粘贴`;

  const tagsWrap = $('batch-pose-tags');
  tagsWrap.innerHTML = '';
  for (const slot of POSE_SLOTS.filter((s) => s.batch === state.activeBatch)) {
    tagsWrap.appendChild(h('div', { className: 'quad-tag' }, `${slot.corner} · `, h('strong', {}, slot.full)));
  }
  syncAllPrompts(false);
}

function renderMotionPills() {
  const wrap = $('stage-motion-bar');
  wrap.innerHTML = '';
  for (const m of PREVIEW_MODES) {
    const active = state.previewMode === m.id;
    wrap.appendChild(h('button', {
      type: 'button', className: `motion-pill${active ? ' is-active' : ''}`,
      onclick: () => { state.previewMode = m.id; renderMotionPills(); triggerStageBounce(); },
    }, m.label));
  }
}

function buildPoseGridDom() {
  const grid = $('pose-cells-grid');
  grid.innerHTML = '';
  for (const slot of POSE_SLOTS) {
    const cellEl = h('button', {
      type: 'button', id: `pose-cell-${slot.index}`, className: 'pose-cell', onclick: () => selectPoseCell(slot.index, true),
    }, h('div', { className: 'pose-thumb-box', id: `pose-box-${slot.index}` }), h('span', { className: 'pose-cell-lbl' }, slot.short));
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
  $('btn-cell-flip').disabled = !hasImg;
  $('btn-cell-clear').disabled = !hasImg;
}

function updateCommitBarAndStageHint() {
  const btn = $('btn-commit-main');
  if (state.createMode === 'single') {
    const ready = Boolean(state.singleCat.img);
    $('stage-empty-hint').hidden = ready;
    btn.disabled = !ready;
    btn.textContent = ready ? '送上桌面陪伴我' : '贴入 1 张猫咪全身立绘即可送上桌面';
    return;
  }
  const filled = countTotalFilled();
  $('poses-count-label').textContent = `已就位 ${filled}/12 · 点任意格精修`;
  $('stage-empty-hint').hidden = filled > 0;
  btn.disabled = filled < 1;
  if (filled < 1) btn.textContent = '贴入至少 1 批动作图即可送上桌面';
  else if (state.editingCat) btn.textContent = filled >= 12 ? '保存修改并更新桌面（12/12 完整动作）' : `保存修改并更新桌面（已含 ${filled}/12 动作）`;
  else btn.textContent = filled >= 12 ? '送上桌面（12/12 完整动作）' : `送上桌面（已含 ${filled}/12 动作，随时可回来精修）`;
}

function renderStudioState() {
  renderBatchTabsAndRelay();
  renderMotionPills();
  syncRefinerToolButtons();
  updateCommitBarAndStageHint();
}

// ── 参考照、参考图下载、批量切图与单格精修 ──────────────────────────────────

async function ensureDemoThumbLoaded() {
  if (!state.demoThumbImg) state.demoThumbImg = await loadImage('/templates/dahei/thumbs/dahei.png', true).catch(() => null);
  return state.demoThumbImg;
}

async function handleRefPhotoFile(file) {
  if (!file || !file.type.startsWith('image/')) return;
  const dataUrl = await readFileAsDataURL(file, 1024);
  const img = await loadImage(dataUrl);
  state.refPhotoUrl = dataUrl; state.refPhotoImg = img;
  if (!state.colorTouched) $('inp-cat-color').value = sampleDominantCatColor(img, '#005b36');
  $('img-ref-preview').src = dataUrl; $('img-ref-preview').hidden = false;
  $('ref-empty-copy').hidden = true; $('btn-clear-ref').hidden = false;
  if (!$('inp-cat-name').value.trim()) {
    const clean = (file.name || '').replace(/\.[^.]+$/, '').replace(/[-_0-9]+$/g, '').trim().slice(0, 10);
    if (clean && !/^(img|image|photo|screenshot|wechat|dsc)/i.test(clean)) $('inp-cat-name').value = clean;
  }
  syncAllPrompts(true);
}

async function buildCurrentReferenceDataUrl(forBatchIndex = state.activeBatch) {
  return composeReferencePngDataUrl({
    batchIndex: forBatchIndex, catName: $('inp-cat-name').value,
    demoImg: await ensureDemoThumbLoaded(), userPhotoImg: state.refPhotoImg,
    batch1Imgs: [0, 1, 2, 3].map((i) => state.cells[i]?.img || null),
  });
}

async function downloadBatchReferencePng(forBatchIndex = state.activeBatch) {
  const dataUrl = await buildCurrentReferenceDataUrl(forBatchIndex);
  const name = ($('inp-cat-name').value.trim() || '猫咪').replace(/[\\/:*?"<>|]/g, '');
  const suffix = (forBatchIndex > 0 && hasBatch1LockedRef()) ? `角色锁定参考图-第${forBatchIndex + 1}批` : `第${forBatchIndex + 1}批参考图`;
  const a = h('a', { href: dataUrl, download: `${name}-${suffix}.png` });
  document.body.appendChild(a); a.click(); a.remove();
  showToast('参考图已开始下载，发给 AI 时请一并附上');
}

async function sliceIncomingBatchDataUrl(rawDataUrl, targetBatch = state.activeBatch) {
  if (!rawDataUrl) return;
  $('batch-messy-card').hidden = true;
  $('batch-status-msg').hidden = true;
  $('batch-loading').hidden = false;
  try {
    let cellUrls = [], autoColor = '';
    try {
      const res = await postJson('/api/workshop/batch-slice', { imageBase64: rawDataUrl, batchIndex: targetBatch + 1 });
      const rawList = res.cells || res.poses || res.frames || res.slices || res.images || [];
      cellUrls = Array.from({ length: 4 }, (_, i) => extractPoseUrlFromItem(rawList[i]));
      autoColor = res.dominantColor || res.suggestedColor || '';
    } catch (err) {
      if (err.code === 'messy_photo' || err.status === 422) { $('batch-messy-card').hidden = false; return; }
      if (err.status !== 404) throw err;
      const fb = await sliceBatchClientFallback(rawDataUrl);
      cellUrls = fb.cells; autoColor = fb.dominantColor;
    }
    if (!state.colorTouched && autoColor && /^#[0-9a-fA-F]{6}$/.test(autoColor)) $('inp-cat-color').value = autoColor;
    const baseIdx = targetBatch * 4;
    await Promise.all([0, 1, 2, 3].map((k) => setCellDataUrl(baseIdx + k, cellUrls[k] || '', { resetTransform: true })));
    selectPoseCell(baseIdx, true);
    syncAllPrompts(false);
    renderStudioState();
    triggerStageBounce();

    const nextEmpty = [0, 1, 2].find((b) => countBatchFilled(b) < 4);
    setStatus('batch-status-msg', nextEmpty !== undefined && nextEmpty !== targetBatch
      ? `第 ${targetBatch + 1} 批 4 格已切好！可继续点「第 ${nextEmpty + 1} 批」，或随时先送上桌面`
      : `第 ${targetBatch + 1} 批 4 格动作已就位，点右侧任意一格可精细微调`, 'ok');
  } catch (err) {
    if (err.code === 'messy_photo' || err.status === 422) $('batch-messy-card').hidden = false;
    else setStatus('batch-status-msg', err.message, 'err');
  } finally { $('batch-loading').hidden = true; }
}

const handleBatchFile = async (file) => {
  if (file && file.type.startsWith('image/')) await sliceIncomingBatchDataUrl(await readFileAsDataURL(file, 2400), state.activeBatch);
};

async function callRefineCellApi({ imageBase64, dx = 0, dy = 0, scale = 1, flipX = false, stripBg = false }) {
  try {
    const res = await postJson('/api/workshop/refine-cell', { imageBase64, dx, dy, scale, flipX, stripBg });
    const out = res.dataUrl || res.previewUrl || res.imageBase64 || res.pngBase64 || res.previewBase64;
    if (!out) throw new Error('未返回有效单格图像');
    return toDataUrl(out);
  } catch (err) {
    if (err.status !== 404) throw err;
    const srcUrl = stripBg ? (await stripSingleQuadFallback(imageBase64)).dataUrl : imageBase64;
    return renderTransformedCellCanvas(await loadImage(srcUrl), { dx, dy, scale, flipX });
  }
}

async function replaceSingleCellDataUrl(idx, rawDataUrl) {
  if (idx < 0 || idx >= 12 || !rawDataUrl) return;
  setStatus('refiner-status', '正在自动去底并对齐当前格…');
  try {
    const cleanUrl = await callRefineCellApi({ imageBase64: rawDataUrl, dx: 0, dy: 0, scale: 1, flipX: false, stripBg: true });
    await setCellDataUrl(idx, cleanUrl, { resetTransform: true });
    renderStudioState(); triggerStageBounce();
    setStatus('refiner-status', `已更新「${POSE_SLOTS[idx].full}」`, 'ok');
  } catch (err) {
    setStatus('refiner-status', (err.code === 'messy_photo' || err.status === 422)
      ? '这张像是实拍生活照，建议复制「本格单画指令」让 AI 画成纯色底立绘再贴入'
      : err.message, 'err');
  }
}

const replaceSingleCellWithFile = async (idx, file) => {
  if (file && file.type.startsWith('image/')) await replaceSingleCellDataUrl(idx, await readFileAsDataURL(file, 1400));
};

async function transformSelectedCell({ dDx = 0, dDy = 0, dScale = 0, toggleFlip = false } = {}) {
  const idx = state.selectedCell, cell = state.cells[idx];
  if (idx < 0 || !cell?.baseUrl) return;
  const nextDx = Math.max(-72, Math.min(72, cell.dx + dDx));
  const nextDy = Math.max(-72, Math.min(72, cell.dy + dDy));
  const nextScale = Math.max(0.5, Math.min(1.75, Number((cell.scale + dScale).toFixed(2))));
  const nextFlip = toggleFlip ? !cell.flipX : cell.flipX;
  try {
    const outUrl = await callRefineCellApi({ imageBase64: cell.baseUrl, dx: nextDx, dy: nextDy, scale: nextScale, flipX: nextFlip, stripBg: false });
    const img = await loadImage(outUrl);
    Object.assign(cell, { dataUrl: outUrl, img, bounds: detectAlphaBounds(img), dx: nextDx, dy: nextDy, scale: nextScale, flipX: nextFlip });
    updatePoseCellDom(idx);
    setStatus('refiner-status', '', 'ok');
  } catch (err) { setStatus('refiner-status', err.message, 'err'); }
}

// ── 30 秒单图速成、接口一键生图与提交上桌 ───────────────────────────────────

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

const handleSingleFile = async (file) => {
  if (file && file.type.startsWith('image/')) await previewSingleCatDataUrl(await readFileAsDataURL(file, 2048));
};

async function runDirectAiGenerate() {
  const cfg = saveSessionAiConfig({
    provider: $('sel-ai-provider').value, apiKey: $('inp-ai-key').value,
    baseUrl: $('inp-ai-base').value, model: $('inp-ai-model').value,
  });
  if (!cfg.apiKey) { setStatus('ai-gen-status', '请先填入有效的生图接口密钥', 'err'); return $('inp-ai-key').focus(); }
  const isBatch = state.createMode === 'batches';
  const prompt = (isBatch ? $('txt-batch-prompt').value : $('txt-single-prompt').value).trim();
  $('btn-ai-generate').disabled = true;
  setStatus('ai-gen-status', isBatch ? `正在请求接口绘制第 ${state.activeBatch + 1} 批四格图，约 12–25 秒…` : '正在请求接口绘制全身立绘，约 10–20 秒…');
  try {
    const refPng = isBatch ? await buildCurrentReferenceDataUrl(state.activeBatch) : (state.refPhotoUrl || undefined);
    const res = await postJson('/api/workshop/ai-generate', { ...cfg, prompt, referenceImageBase64: refPng });
    const outB64 = res.imageBase64 || res.pngBase64 || res.dataUrl;
    if (!outB64) throw new Error('生图接口未返回有效图片');
    setStatus('ai-gen-status', '生成成功，已自动切分并载入右侧舞台', 'ok');
    const dataUrl = toDataUrl(outB64);
    if (isBatch) await sliceIncomingBatchDataUrl(dataUrl, state.activeBatch);
    else await previewSingleCatDataUrl(dataUrl);
  } catch (err) { setStatus('ai-gen-status', err.message, 'err'); }
  finally { $('btn-ai-generate').disabled = false; }
}

function composeFallbackCompact4x3() {
  const cv = document.createElement('canvas');
  cv.width = CELL_W * 4; cv.height = CELL_H * 3;
  const ctx = cv.getContext('2d');
  const firstValid = state.cells.find((c) => c.img)?.img || null;
  const pick = (idx, alt = 0) => state.cells[idx]?.img || state.cells[alt]?.img || firstValid;
  const gridMap = [
    [pick(0), pick(1, 0), pick(4, 5), pick(6, 7)],
    [pick(2, 0), pick(0), pick(2, 0), pick(0)],
    [pick(9, 10), pick(10, 9), pick(8, 1), pick(8, 0)],
  ];
  for (let r = 0; r < 3; r++) {
    for (let c = 0; c < 4; c++) {
      const im = gridMap[r][c];
      if (!im) continue;
      const b = detectAlphaBounds(im);
      const fit = Math.min((CELL_W - 16) / Math.max(1, b.sw), (CELL_H - 16) / Math.max(1, b.sh));
      const [dw, dh] = [b.sw * fit, b.sh * fit];
      ctx.drawImage(im, b.sx, b.sy, b.sw, b.sh, c * CELL_W + (CELL_W - dw) / 2, (r + 1) * CELL_H - 6 - dh, dw, dh);
    }
  }
  const thumb = document.createElement('canvas');
  thumb.width = 128; thumb.height = 128;
  if (firstValid) {
    const b = detectAlphaBounds(firstValid);
    const fit = Math.min(112 / Math.max(1, b.sw), 112 / Math.max(1, b.sh));
    thumb.getContext('2d').drawImage(firstValid, b.sx, b.sy, b.sw, b.sh, (128 - b.sw * fit) / 2, (128 - b.sh * fit) / 2, b.sw * fit, b.sh * fit);
  }
  return { sheetUrl: cv.toDataURL('image/png'), thumbUrl: thumb.toDataURL('image/png') };
}

async function commitMainAction() {
  const name = $('inp-cat-name').value.trim() || (state.editingCat?.name || '新猫咪');
  const color = $('inp-cat-color').value || '#005b36';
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
    const poseList = state.cells.map((c) => c.dataUrl || '');
    const framesObj = {};
    POSE_SLOTS.forEach((slot, i) => { if (poseList[i]) framesObj[slot.key] = poseList[i]; });
    try {
      await postJson('/api/workshop/commit-batches', {
        packId, packName, variantId, name, variantName: name, color,
        frames: framesObj, poses: poseList, activate: true,
      });
    } catch (err) {
      if (err.status !== 404) throw err;
      const { sheetUrl, thumbUrl } = composeFallbackCompact4x3();
      await postJson('/api/workshop/import', {
        packId, packName, variantId, name, variantName: name, color, layout: 'compact-4x3', cols: 4, rows: 3,
        frameWidth: CELL_W, frameHeight: CELL_H, spritesheetBase64: sheetUrl, pngBase64: sheetUrl, thumbBase64: thumbUrl, activate: true,
      });
    }
    await syncState();
    showToast(edit ? `已保存「${name}」并同步更新到桌面` : `「${name}」已跳上桌面陪伴你`);
    switchTab('gallery');
  } catch (err) {
    setStatus(state.createMode === 'single' ? 'single-status-msg' : 'batch-status-msg', err.message, 'err');
  } finally { btn.disabled = false; updateCommitBarAndStageHint(); }
}

// ── 右栏：活体动态物理试播舞台（7 种动作实时物理驱动） ──────────────────────

function triggerStageBounce() {
  state.bounceAt = performance.now();
  state.hearts.push({ x: 140 + (Math.random() - 0.5) * 34, y: 52, born: state.bounceAt });
  if (state.hearts.length > 6) state.hearts.shift();
}

function pickStageSprite(now, t) {
  if (state.createMode === 'single') {
    const s = state.singleCat;
    return s.img ? { img: s.img, bounds: s.bounds, flip: false, isFallbackSingle: true } : null;
  }
  const has = (i) => (state.cells[i]?.img ? state.cells[i] : null);
  const base = has(0) || state.cells.find((c) => Boolean(c.img));
  if (!base) return null;
  const pick = (i, alt = 0) => has(i) || has(alt) || base;

  switch (state.previewMode) {
    case 'walk': {
      const [dirRight, stepAlt] = [Math.cos(t * 1.45) >= 0, Math.floor(t * 7.2) % 2 === 0];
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
  const cv = $('live-cat-canvas'), [W, H] = [260, 176], dpr = Math.min(2, window.devicePixelRatio || 1);
  cv.width = W * dpr; cv.height = H * dpr;
  const ctx = cv.getContext('2d');
  state.blinkNextAt = performance.now() + 2500;

  const tick = (now) => {
    state.stageRaf = requestAnimationFrame(tick);
    if ($('panel-create').hidden) return;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, W, H);
    if (now >= state.blinkNextAt) { state.blinkUntil = now + 170; state.blinkNextAt = now + 2900 + Math.random() * 1700; }

    const t = now / 1000, sp = pickStageSprite(now, t);
    if (!sp) return;
    let [cx, groundY, liftY, scaleX, scaleY, tilt] = [W / 2, 156, 0, 1, 1, 0];
    const mode = state.previewMode;

    if (mode === 'walk') {
      cx = W / 2 + Math.sin(t * 1.45) * 56; liftY = Math.abs(Math.sin(t * 7.2)) * 6.5; tilt = Math.sin(t * 7.2) * 0.04;
      if (sp.isFallbackSingle && Math.cos(t * 1.45) < 0) sp.flip = true;
    } else if (mode === 'jump') {
      const p = sp.jumpPhase ?? ((t * 0.95) % 1);
      if (p <= 0.18) { const k = Math.sin((p / 0.18) * Math.PI); scaleX = 1 + k * 0.13; scaleY = 1 - k * 0.14; }
      else if (p < 0.76) { liftY = Math.sin(((p - 0.18) / 0.58) * Math.PI) * 40; scaleX = 0.94; scaleY = 1.07; }
      else { const k = Math.sin(((p - 0.76) / 0.24) * Math.PI) * Math.exp(-(p - 0.76) * 8); scaleX = 1 + k * 0.12; scaleY = 1 - k * 0.11; }
    } else if (mode === 'hold') {
      liftY = 22; tilt = Math.sin(t * 3.1) * 0.13; scaleY = 1.03; scaleX = 0.97;
    } else if (mode === 'wave') {
      scaleY = 1 + Math.sin(t * 5.2) * 0.035; tilt = Math.sin(t * 6.4) * 0.055;
    } else if (mode === 'sleep') {
      const br = Math.sin(t * 1.6);
      scaleX = (sp.isFallbackSingle ? 1.05 : 1) + br * 0.022; scaleY = (sp.isFallbackSingle ? 0.92 : 1) - br * 0.02;
    } else if (mode === 'yarn') {
      tilt = Math.sin(t * 4.8) * 0.045; liftY = Math.abs(Math.sin(t * 4.8)) * 3;
    } else {
      const br = Math.sin(t * 2.3);
      scaleY = 1 + br * 0.022; scaleX = 1 - br * 0.014;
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

    ctx.fillStyle = 'rgba(20, 22, 20, 0.14)';
    ctx.beginPath(); ctx.ellipse(cx, groundY + 2, Math.max(20, dw * 0.34 * shSc), 5.5 * shSc, 0, 0, Math.PI * 2); ctx.fill();

    ctx.save();
    if (mode === 'hold') {
      ctx.translate(cx, groundY - liftY - dh + dh * 0.14);
      ctx.rotate(tilt); ctx.scale((sp.flip ? -1 : 1) * scaleX, scaleY);
      ctx.drawImage(sp.img, b.sx, b.sy, b.sw, b.sh, -dw / 2, -dh * 0.14, dw, dh);
    } else {
      ctx.translate(cx, groundY - liftY);
      ctx.rotate(tilt); ctx.scale((sp.flip ? -1 : 1) * scaleX, scaleY);
      ctx.drawImage(sp.img, b.sx, b.sy, b.sw, b.sh, -dw / 2, -dh, dw, dh);
    }
    ctx.restore();

    if (mode === 'yarn') {
      const [yx, yy] = [cx + 36 + Math.sin(t * 4.8) * 11, groundY - 7 - Math.abs(Math.cos(t * 4.8)) * 5];
      ctx.fillStyle = '#d96b43'; ctx.beginPath(); ctx.arc(yx, yy, 7.5, 0, Math.PI * 2); ctx.fill();
      ctx.strokeStyle = 'rgba(255,255,255,0.45)'; ctx.lineWidth = 1.2;
      ctx.beginPath(); ctx.arc(yx - 1, yy - 1, 4.5, 0.3, 2.4); ctx.stroke();
    }
    if (mode === 'sleep') {
      const zp = (t * 0.7) % 1;
      ctx.fillStyle = 'rgba(115, 138, 128, 0.78)'; ctx.font = '600 12px -apple-system, system-ui, sans-serif';
      ctx.globalAlpha = Math.sin(zp * Math.PI); ctx.fillText('z Z', cx + dw * 0.28 + zp * 10, groundY - dh * 0.78 - zp * 18); ctx.globalAlpha = 1;
    }
    state.hearts = state.hearts.filter((p) => now - p.born < 850);
    for (const p of state.hearts) {
      const age = (now - p.born) / 850;
      ctx.globalAlpha = 1 - age; ctx.fillStyle = '#e25b6d'; ctx.font = '13px -apple-system, sans-serif';
      ctx.fillText('♥', p.x, p.y - age * 22); ctx.globalAlpha = 1;
    }
  };
  state.stageRaf = requestAnimationFrame(tick);
}

// ── 3. 设置页同步与全局初始化 ──────────────────────────────────────────────

const setSegActive = (segId, attr, val) => {
  document.querySelectorAll(`#${segId} .seg-btn`).forEach((b) => b.classList.toggle('is-active', b.dataset[attr] === String(val)));
};

function renderSettings() {
  const s = state.settings;
  const ms = Number(s.mainScale ?? 1.0);
  $('rng-main-scale').value = String(ms); $('val-main-scale').textContent = `${Math.round(ms * 100)}%`;
  setSegActive('seg-temperament', 'temp', s.temperament || 'daily');
  $('chk-roam').checked = s.roam !== 'off';
  $('chk-perch-windows').checked = Boolean(s.perchOnWindows);
  $('chk-power-saver').checked = Number(s.powerSaverFps) === 24;

  const hyd = Number(s.hydrationMinutes || 0);
  setSegActive('seg-hydration', 'hydration', [60, 90].includes(hyd) ? hyd : 0);
  const rawBed = s.bedtimeHour;
  const normBed = (rawBed === null || rawBed === undefined || Number(rawBed) < 0) ? '-1' : (Number(rawBed) === 24 ? '0' : String(Number(rawBed)));
  setSegActive('seg-bedtime', 'bedtime', ['22', '23', '0'].includes(normBed) ? normBed : '-1');
  $('chk-sound').checked = Boolean(s.soundOn);

  $('chk-geek-enabled').checked = Boolean(s.geekCompanionEnabled);
  $('chk-speech').checked = s.showSpeechBubble !== false;
  $('chk-status-pill').checked = s.showStatusPill !== false;
  $('chk-telemetry').checked = s.showTelemetryBar !== false;

  const ss = Number(s.subagentScale ?? 0.75);
  $('rng-sub-scale').value = String(ss); $('val-sub-scale').textContent = `${Math.round(ss * 100)}%`;
  const subHudOn = s.showSubagentHud !== false;
  $('chk-sub-hud').checked = subHudOn; $('sub-hud-children').hidden = !subHudOn;
  $('chk-sub-name').checked = s.showSubagentName !== false;
  $('chk-sub-progress').checked = s.showSubagentProgress !== false;
  $('chk-sub-bar').checked = s.showSubagentBar !== false;

  const gate = (!s.safetyGateEnabled || (!s.interceptAllCommands && !s.interceptRiskyOnly)) ? 'off' : (s.interceptAllCommands ? 'all' : 'risky');
  setSegActive('seg-safety-gate', 'gate', gate);
  $('chk-click-lock').checked = Boolean(s.clickThroughLocked);
}

const patchSettings = async (patch) => {
  try { await postJson('/api/settings', patch); await syncState(); }
  catch (err) { showToast(err.message); }
};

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
  $('btn-laser-toy').onclick = triggerLaserToy;
  $('btn-toggle-pet').onclick = () => patchSettings({ petHidden: !state.settings.petHidden });
  $('btn-goto-create').onclick = () => { resetStudioToNewCat(); switchTab('create'); };
  $('btn-restore-dahei').onclick = async () => { await postJson('/api/workshop/pack/restore-dahei'); await syncState(); showToast('已恢复默认「大黑」'); };

  $('btn-mode-batches').onclick = () => setCreateMode('batches');
  $('btn-mode-single').onclick = () => setCreateMode('single');
  $('btn-exit-edit').onclick = resetStudioToNewCat;

  $('inp-cat-name').oninput = () => syncAllPrompts(false);
  $('inp-custom-style').oninput = () => syncAllPrompts(false);
  $('inp-cat-color').oninput = () => { state.colorTouched = true; };

  bindDropzone($('ref-dropzone'), $('inp-ref-photo'), handleRefPhotoFile);
  $('btn-clear-ref').onclick = (e) => {
    e.stopPropagation();
    state.refPhotoUrl = ''; state.refPhotoImg = null;
    $('img-ref-preview').hidden = true; $('img-ref-preview').removeAttribute('src');
    $('ref-empty-copy').hidden = false; $('btn-clear-ref').hidden = true;
    syncAllPrompts(true);
  };

  $('btn-download-ref').onclick = () => downloadBatchReferencePng(state.activeBatch);
  $('btn-copy-batch-prompt').onclick = async () => {
    const ok = await copyTextSafe($('txt-batch-prompt').value);
    if (ok) flashButtonLabel($('lbl-copy-batch-prompt'), '已复制 ✓', '一键复制本批指令');
    showToast(ok ? `第 ${state.activeBatch + 1} 批绘画指令已复制` : '复制未成功，请点开指令框手动复制');
  };
  $('btn-batch-messy-copy').onclick = () => $('btn-copy-batch-prompt').click();
  $('btn-toggle-batch-prompt').onclick = () => {
    const drawer = $('batch-prompt-drawer');
    drawer.hidden = !drawer.hidden;
    $('btn-toggle-batch-prompt').textContent = drawer.hidden ? '查看/微调指令' : '收起指令';
  };
  $('txt-batch-prompt').oninput = () => {
    state.batchPromptEdited[state.activeBatch] = true;
    state.batchPromptDrafts[state.activeBatch] = $('txt-batch-prompt').value;
    $('batch-prompt-count').textContent = `当前指令 ${$('txt-batch-prompt').value.length} 字（上限 160 字）`;
    $('btn-reset-batch-prompt').hidden = false;
  };
  $('btn-reset-batch-prompt').onclick = () => { state.batchPromptEdited[state.activeBatch] = false; syncAllPrompts(false); };
  bindDropzone($('batch-dropzone'), $('inp-batch-image'), handleBatchFile);

  $('btn-single-dl-ref').onclick = () => downloadBatchReferencePng(0);
  $('btn-copy-single-prompt').onclick = async () => {
    const ok = await copyTextSafe($('txt-single-prompt').value);
    if (ok) flashButtonLabel($('lbl-copy-single-prompt'), '已复制 ✓', '一键复制单图指令');
    showToast(ok ? '95 字单图指令已复制' : '复制未成功，请展开指令手动复制');
  };
  $('btn-single-messy-copy').onclick = () => $('btn-copy-single-prompt').click();
  $('btn-toggle-single-prompt').onclick = () => {
    const drawer = $('single-prompt-drawer');
    drawer.hidden = !drawer.hidden;
    $('btn-toggle-single-prompt').textContent = drawer.hidden ? '查看/微调指令' : '收起指令';
  };
  $('txt-single-prompt').oninput = () => {
    state.singlePromptEdited = true;
    $('single-prompt-count').textContent = `当前指令 ${$('txt-single-prompt').value.length} 字（上限 95 字）`;
    $('btn-reset-single-prompt').hidden = false;
  };
  $('btn-reset-single-prompt').onclick = () => { state.singlePromptEdited = false; syncAllPrompts(false); };
  bindDropzone($('single-dropzone'), $('inp-single-image'), handleSingleFile);

  ['sel-ai-provider', 'inp-ai-key', 'inp-ai-base', 'inp-ai-model'].forEach((id) => {
    $(id).addEventListener('input', () => saveSessionAiConfig({
      provider: $('sel-ai-provider').value, apiKey: $('inp-ai-key').value,
      baseUrl: $('inp-ai-base').value, model: $('inp-ai-model').value,
    }));
  });
  $('btn-ai-generate').onclick = runDirectAiGenerate;

  $('live-stage-pedestal').onclick = triggerStageBounce;
  $('btn-close-refiner').onclick = () => selectPoseCell(-1, false);
  $('btn-cell-replace').onclick = () => $('inp-cell-replace').click();
  $('inp-cell-replace').onchange = (e) => {
    const f = e.target.files?.[0]; e.target.value = '';
    if (f && state.selectedCell >= 0) replaceSingleCellWithFile(state.selectedCell, f);
  };
  $('btn-cell-paste').onclick = async () => {
    if (state.selectedCell < 0) return;
    try {
      if (navigator.clipboard?.read) {
        const items = await navigator.clipboard.read();
        for (const it of items) {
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
    const ok = await copyTextSafe(buildSingleCellPrompt({ cellIndex: state.selectedCell, styleId: state.styleId, customStyle: $('inp-custom-style').value }));
    if (ok) flashButtonLabel($('btn-cell-copy-prompt'), '已复制 ✓', '复制本格单画指令');
    showToast(ok ? `已复制「${POSE_SLOTS[state.selectedCell].full}」80 字重画指令` : '复制未成功');
  };
  document.querySelectorAll('[data-cell-nudge]').forEach((b) => {
    b.onclick = () => { const [dDx, dDy] = b.dataset.cellNudge.split(',').map(Number); transformSelectedCell({ dDx, dDy }); };
  });
  document.querySelectorAll('[data-cell-scale]').forEach((b) => { b.onclick = () => transformSelectedCell({ dScale: Number(b.dataset.cellScale) }); });
  $('btn-cell-flip').onclick = () => transformSelectedCell({ toggleFlip: true });
  $('btn-cell-clear').onclick = async () => {
    if (state.selectedCell < 0) return;
    await setCellDataUrl(state.selectedCell, '', { resetTransform: true });
    renderStudioState(); setStatus('refiner-status', '已清空当前动作格');
  };
  $('btn-commit-main').onclick = commitMainAction;

  window.addEventListener('paste', (e) => {
    const file = Array.from(e.clipboardData?.files || []).find((f) => f.type.startsWith('image/'));
    if (!file) return;
    e.preventDefault();
    if (document.activeElement === $('ref-dropzone')) return handleRefPhotoFile(file);
    if ($('panel-create').hidden) switchTab('create');
    if (state.createMode === 'batches' && state.selectedCell >= 0 && (
      Date.now() < state.singleCellPasteArmedUntil || $('cell-refiner').contains(document.activeElement)
    )) {
      state.singleCellPasteArmedUntil = 0;
      return replaceSingleCellWithFile(state.selectedCell, file);
    }
    if (state.createMode === 'single') return handleSingleFile(file);
    handleBatchFile(file);
  });

  $('rng-main-scale').oninput = (e) => { $('val-main-scale').textContent = `${Math.round(Number(e.target.value) * 100)}%`; };
  $('rng-main-scale').onchange = (e) => patchSettings({ mainScale: Number(e.target.value) });
  document.querySelectorAll('#seg-temperament .seg-btn').forEach((b) => { b.onclick = () => patchSettings({ temperament: b.dataset.temp }); });
  document.querySelectorAll('#seg-hydration .seg-btn').forEach((b) => { b.onclick = () => patchSettings({ hydrationMinutes: Number(b.dataset.hydration) }); });
  document.querySelectorAll('#seg-bedtime .seg-btn').forEach((b) => { b.onclick = () => patchSettings({ bedtimeHour: Number(b.dataset.bedtime) }); });
  $('chk-roam').onchange = (e) => patchSettings({ roam: e.target.checked ? 'free' : 'off' });
  $('chk-perch-windows').onchange = (e) => patchSettings({ perchOnWindows: e.target.checked });
  $('chk-power-saver').onchange = (e) => patchSettings({ powerSaverFps: e.target.checked ? 24 : 60 });
  $('chk-sound').onchange = (e) => patchSettings({ soundOn: e.target.checked });
  $('btn-reset-pos').onclick = async () => { await postJson('/api/reset-position'); showToast('已把猫咪放回桌面角落'); };
  $('btn-open-packs-dir').onclick = () => postJson('/api/packs/open-dir');

  [['chk-geek-enabled', 'geekCompanionEnabled'], ['chk-speech', 'showSpeechBubble'], ['chk-status-pill', 'showStatusPill'], ['chk-telemetry', 'showTelemetryBar'], ['chk-click-lock', 'clickThroughLocked']]
    .forEach(([id, key]) => { $(id).onchange = (e) => patchSettings({ [key]: e.target.checked }); });

  $('rng-sub-scale').oninput = (e) => { $('val-sub-scale').textContent = `${Math.round(Number(e.target.value) * 100)}%`; };
  $('rng-sub-scale').onchange = (e) => patchSettings({ subagentScale: Number(e.target.value) });
  $('chk-sub-hud').onchange = (e) => {
    const on = e.target.checked;
    const patch = { showSubagentHud: on };
    if (on && !state.settings.showSubagentName && !state.settings.showSubagentProgress && !state.settings.showSubagentBar) {
      Object.assign(patch, { showSubagentName: true, showSubagentProgress: true, showSubagentBar: true });
    }
    patchSettings(patch);
  };
  [['showSubagentName', 'chk-sub-name'], ['showSubagentProgress', 'chk-sub-progress'], ['showSubagentBar', 'chk-sub-bar']].forEach(([key, id]) => {
    $(id).onchange = (e) => {
      const checked = e.target.checked;
      const anyLeft = ['chk-sub-name', 'chk-sub-progress', 'chk-sub-bar'].some((cid) => (cid === id ? checked : $(cid).checked));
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
