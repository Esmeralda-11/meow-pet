// 喵宠 2.0 极简工坊主交互：画廊切猫、30 秒三步变猫、活体微动预览与分层设置

import {
  STYLE_PRESETS, ROW_LABELS_8X11, ROW_LABELS_4X3,
  buildSingleCatPrompt, loadSessionAiConfig, saveSessionAiConfig,
  copyTextSafe, sampleDominantCatColor, translateFriendlyError,
} from './prompt-kit.js';

const $ = (id) => document.getElementById(id);
const IS_WIN = typeof navigator !== 'undefined' && /win/i.test(navigator.platform || navigator.userAgent || '');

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

const state = {
  packs: [], settings: {}, pendingApprovals: [], syncSeq: 0, laserTimer: 0,
  styleId: 'dahei', refPhotoDataUrl: '', promptEdited: false, colorTouched: false,
  previewImageEl: null, previewBounds: null, previewBase64: '',
  stageRaf: 0, bounceAt: 0, blinkNextAt: 0, blinkUntil: 0,
  legacyFileDataUrl: '', legacyNaturalW: 0, legacyNaturalH: 0, menuEl: null,
  frameModal: { packId: '', variantId: '', cols: 8, rows: 11, row: 0, col: 0, playing: true, timer: 0, sheetCanvas: null, activeCols: [0] },
};

const toDataUrl = (b64, mime = 'image/png') => {
  const s = String(b64 || '').trim();
  return !s ? '' : (s.startsWith('data:image/') ? s : `data:${mime};base64,${s}`);
};

function loadImage(src, crossOrigin = false) {
  return new Promise((resolve, reject) => {
    const img = new Image();
    if (crossOrigin) img.crossOrigin = 'anonymous';
    img.onload = () => resolve(img);
    img.onerror = () => reject(new Error('无法解析这张图片，请换一张 PNG 或 WebP 图片试试'));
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

function readFileAsDataURL(file, maxEdge = 2048) {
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
    reader.onerror = () => reject(new Error('读取图片失败，请换一张再试'));
    reader.readAsDataURL(file);
  });
}

let toastTimer = 0;
function showToast(text) {
  const el = $('toast');
  el.textContent = text;
  el.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { el.hidden = true; }, 2800);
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

// ── 顶部主题、导航、激光逗猫与高危审批条 ─────────────────────────────────────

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
    btn.classList.add('is-playing');
    $('lbl-laser-toy').textContent = '逗猫中';
    showToast('激光红点已放出，快看桌面上的猫咪！');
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
  } catch { if (seq >= state.syncSeq) $('live-dot').classList.remove('is-online'); }
}

function renderApprovals() {
  const req = state.pendingApprovals[0];
  $('approval-bar').hidden = !req;
  if (!req) return;
  $('approval-cmd').textContent = req.command || req.summary || '外部工具请求执行高危命令';
  $('btn-approve-allow').onclick = async () => { await postJson('/api/approval/respond', { id: req.id, decision: 'allow' }); syncState(); };
  $('btn-approve-deny').onclick = async () => { await postJson('/api/approval/respond', { id: req.id, decision: 'deny' }); syncState(); };
}

// ── 1. 我的猫咪画廊 ────────────────────────────────────────────────────────

function closeFloatingMenu() {
  if (state.menuEl) { state.menuEl.remove(); state.menuEl = null; }
  document.querySelectorAll('.cat-menu-btn.is-open').forEach((b) => b.classList.remove('is-open'));
}

const isSingleVariant = (v) => v.layout === 'single-image' || (Number(v.cols || 1) === 1 && Number(v.rows || 1) === 1);

function openCatCardMenu(btnEl, pack, variant, totalVariants, hasDahei) {
  closeFloatingMenu();
  btnEl.classList.add('is-open');
  const canDelete = totalVariants > 1;

  const menu = h('div', { className: 'floating-menu', role: 'menu' },
    h('button', {
      type: 'button', className: 'menu-item',
      onclick: async () => {
        closeFloatingMenu();
        const next = await openDialog({ title: '给猫咪改名', defaultValue: variant.name, okText: '保存' });
        if (!next || next === variant.name) return;
        try {
          await postJson('/api/workshop/pack/rename', { packId: pack.id, variantId: variant.id, name: next, variantName: next });
          await syncState();
          showToast(`已改名为「${next}」`);
        } catch (err) { showToast(err.message); }
      },
    }, '改名'),
    h('button', {
      type: 'button', className: 'menu-item is-danger', disabled: !canDelete,
      onclick: async () => {
        closeFloatingMenu();
        if (!canDelete) return;
        const yes = await openDialog({ title: `删除「${variant.name}」？`, message: '删除后该猫咪将从本地画廊移除。', okText: '确认删除', danger: true });
        if (!yes) return;
        try {
          await postJson('/api/workshop/pack/delete', { packId: pack.id, variantId: variant.id });
          await syncState();
          showToast(`已移除「${variant.name}」`);
        } catch (err) { showToast(err.message); }
      },
    }, canDelete ? '删猫' : '删猫（至少留 1 只）'),
    !hasDahei && h('button', {
      type: 'button', className: 'menu-item',
      onclick: async () => { closeFloatingMenu(); await postJson('/api/workshop/pack/restore-dahei'); await syncState(); showToast('已恢复默认「大黑」'); },
    }, '恢复默认大黑'),
    !isSingleVariant(variant) && !pack.isTemplate && h('details', { className: 'menu-fold' },
      h('summary', { className: 'menu-fold-sum' }, '多帧老包维护 ▸'),
      h('button', {
        type: 'button', className: 'menu-item',
        onclick: () => { closeFloatingMenu(); openFrameEditModal(pack, variant); },
      }, '微调单帧…')
    )
  );

  document.body.appendChild(menu);
  state.menuEl = menu;
  const r = btnEl.getBoundingClientRect();
  const [mw, mh] = [menu.offsetWidth || 156, menu.offsetHeight || 96];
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
    const head = h('div', { className: 'pack-head' },
      h('div', { className: 'pack-title-row' },
        h('h2', { className: 'pack-title' }, pack.slotLabel || pack.name || pack.id),
        h('span', { className: 'count-chip' }, `${pack.variants?.length || 0} 只`)
      ),
      !pack.isTemplate && h('button', {
        type: 'button', className: 'btn btn-ghost btn-xs',
        onclick: async () => {
          const next = await openDialog({ title: '修改分组名称', defaultValue: pack.name, okText: '保存' });
          if (next && next !== pack.name) { await postJson('/api/workshop/pack/rename', { packId: pack.id, name: next }); syncState(); }
        },
      }, '分组改名')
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
          h('img', { className: 'cat-thumb', src: v.thumbUrl || v.assetUrl || '', alt: v.name }),
          h('span', { className: 'cat-name' }, v.name),
          h('div', { className: 'cat-badges' },
            h('span', { className: 'type-badge' }, isSingleVariant(v) ? '单图微动' : '多帧动作'),
            active && h('span', { className: 'active-badge' }, '陪伴中')
          )
        )
      );
      if (!pack.isTemplate) {
        const menuBtn = h('button', {
          type: 'button', className: 'cat-menu-btn', title: '更多操作', 'aria-label': `${v.name} 更多操作`,
          onclick: (e) => { e.stopPropagation(); openCatCardMenu(menuBtn, pack, v, totalVariants, hasDahei); },
        }, '⋯');
        card.appendChild(menuBtn);
      }
      grid.appendChild(card);
    }
    root.appendChild(h('div', { className: 'card' }, head, grid));
  }
}

// ── 2. 变出一只猫（三步零门槛闭环） ─────────────────────────────────────────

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
        renderStyleChips();
        syncPromptText(true);
        if (preset.id === 'custom') $('inp-custom-style').focus();
      },
    }, preset.label));
  }
}

function syncPromptText(force = false) {
  if (!force && state.promptEdited) return;
  const text = buildSingleCatPrompt({
    catName: $('inp-cat-name').value, styleId: state.styleId,
    customStyle: $('inp-custom-style').value, hasPhoto: Boolean(state.refPhotoDataUrl),
  });
  $('txt-prompt').value = text;
  $('prompt-char-count').textContent = `${text.length} 字`;
  if (force) { state.promptEdited = false; $('btn-reset-prompt').hidden = true; }
}

async function handleRefPhotoFile(file) {
  if (!file || !file.type.startsWith('image/')) return;
  const dataUrl = await readFileAsDataURL(file, 1024);
  state.refPhotoDataUrl = dataUrl;
  const img = $('img-ref-preview');
  img.onload = () => { if (!state.colorTouched) $('inp-cat-color').value = sampleDominantCatColor(img, '#005b36'); };
  img.src = dataUrl;
  img.hidden = false;
  $('ref-empty-copy').hidden = true;
  $('btn-clear-ref').hidden = false;
  if (!$('inp-cat-name').value.trim()) {
    const clean = (file.name || '').replace(/\.[^.]+$/, '').replace(/[-_0-9]+$/g, '').trim().slice(0, 12);
    if (clean && !/^(img|image|photo|screenshot|wechat)/i.test(clean)) $('inp-cat-name').value = clean;
  }
  syncPromptText(true);
}

async function copyCurrentPrompt(feedbackEl = $('copy-feedback')) {
  const ok = await copyTextSafe($('txt-prompt').value);
  if (feedbackEl) {
    feedbackEl.textContent = ok ? '已复制指令，快去发给豆包 / Gemini 吧' : '复制失败，请手动全选复制';
    feedbackEl.className = `status-msg ${ok ? 'is-ok' : 'is-error'}`;
  }
  if (ok) showToast('绘画指令已复制');
}

async function runDirectAiGenerate() {
  const cfg = saveSessionAiConfig({
    provider: $('sel-ai-provider').value, apiKey: $('inp-ai-key').value,
    baseUrl: $('inp-ai-base').value, model: $('inp-ai-model').value,
  });
  const statusEl = $('ai-gen-status');
  if (!cfg.apiKey) {
    statusEl.textContent = '请先粘贴生图接口密钥';
    statusEl.className = 'status-msg is-error';
    return $('inp-ai-key').focus();
  }
  $('btn-ai-generate').disabled = true;
  statusEl.textContent = '正在请求 AI 绘制全身立绘，约需 10–20 秒…';
  statusEl.className = 'status-msg';
  try {
    const res = await postJson('/api/workshop/ai-generate', {
      ...cfg, prompt: $('txt-prompt').value.trim(), referenceImageBase64: state.refPhotoDataUrl || undefined,
    });
    const outB64 = res.imageBase64 || res.pngBase64;
    if (!outB64) throw new Error('模型未返回有效图片');
    statusEl.textContent = '绘制完成，已自动送入下方活体预览！';
    statusEl.className = 'status-msg is-ok';
    await previewIncomingCatDataUrl(toDataUrl(outB64, res.mimeType || 'image/png'));
  } catch (err) {
    statusEl.textContent = err.message;
    statusEl.className = 'status-msg is-error';
  } finally { $('btn-ai-generate').disabled = false; }
}

function detectAlphaBounds(img) {
  const [w, h] = [img.naturalWidth || 1, img.naturalHeight || 1];
  const sc = Math.min(1, 256 / Math.max(w, h));
  const [sw, sh] = [Math.max(1, Math.round(w * sc)), Math.max(1, Math.round(h * sc))];
  const cv = document.createElement('canvas');
  cv.width = sw; cv.height = sh;
  const ctx = cv.getContext('2d', { willReadFrequently: true });
  ctx.drawImage(img, 0, 0, sw, sh);
  const { data } = ctx.getImageData(0, 0, sw, sh);
  let minX = sw, minY = sh, maxX = 0, maxY = 0, found = false;
  for (let y = 0; y < sh; y++) {
    for (let x = 0; x < sw; x++) {
      if (data[(y * sw + x) * 4 + 3] > 20) {
        minX = Math.min(minX, x); maxX = Math.max(maxX, x);
        minY = Math.min(minY, y); maxY = Math.max(maxY, y);
        found = true;
      }
    }
  }
  return !found ? { sx: 0, sy: 0, sw: w, sh: h } : {
    sx: Math.max(0, Math.floor(minX / sc)), sy: Math.max(0, Math.floor(minY / sc)),
    sw: Math.min(w, Math.ceil((maxX - minX + 1) / sc)), sh: Math.min(h, Math.ceil((maxY - minY + 1) / sc)),
  };
}

const triggerStageBounce = () => { state.bounceAt = performance.now(); };

function startLiveStageLoop() {
  cancelAnimationFrame(state.stageRaf);
  const cv = $('live-cat-canvas');
  const dpr = Math.min(2, window.devicePixelRatio || 1);
  const size = 204;
  cv.width = size * dpr; cv.height = size * dpr;
  const ctx = cv.getContext('2d');
  state.blinkNextAt = performance.now() + 2600;

  const draw = (now) => {
    state.stageRaf = requestAnimationFrame(draw);
    if (!state.previewImageEl || $('live-stage-card').hidden) return;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, size, size);

    const t = now / 1000;
    let scaleY = 1 + Math.sin(t * 2.3) * 0.025;
    let scaleX = 1 - Math.sin(t * 2.3) * 0.015;
    let tilt = Math.sin(t * 1.15) * 0.014;

    if (now >= state.blinkNextAt) { state.blinkUntil = now + 155; state.blinkNextAt = now + 3200 + Math.random() * 1600; }
    const blinking = now < state.blinkUntil;
    if (blinking) { scaleY *= 0.968; scaleX *= 1.022; }

    let jumpY = 0;
    const dt = (now - state.bounceAt) / 1000;
    if (state.bounceAt > 0 && dt >= 0 && dt < 0.78) {
      const env = Math.exp(-6.2 * dt);
      const wave = Math.sin(dt * 21);
      scaleY += wave * env * 0.14; scaleX -= wave * env * 0.1;
      tilt += Math.sin(dt * 16) * env * 0.07;
      jumpY = -Math.max(0, Math.sin(dt * 11)) * env * 14;
    }

    const b = state.previewBounds || { sx: 0, sy: 0, sw: state.previewImageEl.naturalWidth || 1, sh: state.previewImageEl.naturalHeight || 1 };
    const fit = Math.min(148 / Math.max(1, b.sw), 152 / Math.max(1, b.sh));
    const [drawW, drawH, groundY] = [b.sw * fit, b.sh * fit, 182];

    ctx.fillStyle = 'rgba(20, 25, 23, 0.14)';
    ctx.beginPath();
    ctx.ellipse(size / 2, groundY + 3, Math.max(26, drawW * 0.36 * scaleX), 7, 0, 0, Math.PI * 2);
    ctx.fill();

    ctx.save();
    ctx.translate(size / 2, groundY + jumpY);
    ctx.rotate(tilt);
    ctx.scale(scaleX, scaleY);
    ctx.drawImage(state.previewImageEl, b.sx, b.sy, b.sw, b.sh, -drawW / 2, -drawH, drawW, drawH);
    if (blinking) {
      ctx.strokeStyle = 'rgba(255, 190, 92, 0.92)';
      ctx.lineWidth = 2; ctx.lineCap = 'round';
      ctx.beginPath(); ctx.arc(drawW * 0.38, -drawH * 0.82, 5, 0.15 * Math.PI, 0.85 * Math.PI); ctx.stroke();
    }
    ctx.restore();
  };
  state.stageRaf = requestAnimationFrame(draw);
}

async function previewIncomingCatDataUrl(rawDataUrl) {
  if (!rawDataUrl) return;
  $('messy-photo-card').hidden = true;
  $('step3-error').hidden = true;
  $('preview-loading').hidden = false;
  try {
    let finalDataUrl = rawDataUrl;
    try {
      const res = await postJson('/api/workshop/preview-cat', { imageBase64: rawDataUrl });
      const returned = res.previewDataUrl || res.dataUrl || res.previewBase64 || res.cutoutBase64 || res.imageBase64 || res.pngBase64;
      if (returned) finalDataUrl = toDataUrl(returned);
      const autoColor = res.dominantColor || res.suggestedColor;
      if (!state.colorTouched && autoColor && /^#[0-9a-fA-F]{6}$/.test(autoColor)) $('inp-cat-color').value = autoColor;
    } catch (err) {
      if (err.code === 'messy_photo' || err.status === 422) {
        $('live-stage-card').hidden = true;
        $('step3-grid').classList.remove('has-stage');
        $('messy-photo-card').hidden = false;
        return;
      }
      if (err.status !== 404) throw err;
    }

    const img = await loadImage(finalDataUrl);
    state.previewImageEl = img;
    state.previewBounds = detectAlphaBounds(img);
    state.previewBase64 = finalDataUrl;
    if (!state.colorTouched) $('inp-cat-color').value = sampleDominantCatColor(img, $('inp-cat-color').value);

    $('step3-grid').classList.add('has-stage');
    $('live-stage-card').hidden = false;
    startLiveStageLoop();
    triggerStageBounce();
  } catch (err) {
    $('step3-error').textContent = err.message;
    $('step3-error').hidden = false;
  } finally { $('preview-loading').hidden = true; }
}

const handleIncomingCatFile = async (file) => {
  if (file && file.type.startsWith('image/')) await previewIncomingCatDataUrl(await readFileAsDataURL(file, 2048));
};

async function commitPreviewCatToDesktop() {
  if (!state.previewBase64) return;
  const name = $('inp-cat-name').value.trim() || '新猫咪';
  const color = $('inp-cat-color').value || '#005b36';
  const btn = $('btn-commit-cat');
  btn.disabled = true; btn.textContent = '正在送上桌面…';
  const payload = { name, packId: 'my-cats', packName: '我的猫咪', color, imageBase64: state.previewBase64, activate: true };
  try {
    try { await postJson('/api/workshop/import-cat', payload); }
    catch (err) {
      if (err.status !== 404) throw err;
      await postJson('/api/workshop/import', { ...payload, variantName: name, layout: 'single-image', cols: 1, rows: 1, pngBase64: state.previewBase64 });
    }
    await syncState();
    showToast(`太棒了！「${name}」已跳上桌面陪伴你`);
    switchTab('gallery');
  } catch (err) {
    $('step3-error').textContent = err.message;
    $('step3-error').hidden = false;
  } finally { btn.disabled = false; btn.textContent = '太可爱了，送上桌面'; }
}

// ── 高级折叠导入多帧与微调单帧弹窗 ─────────────────────────────────────────

async function handleLegacySheetPick(file) {
  if (!file || !file.type.startsWith('image/')) return;
  const dataUrl = await readFileAsDataURL(file, 3200);
  const img = await loadImage(dataUrl).catch(() => ({ naturalWidth: 768, naturalHeight: 624 }));
  Object.assign(state, { legacyFileDataUrl: dataUrl, legacyNaturalW: img.naturalWidth, legacyNaturalH: img.naturalHeight });
  $('lbl-legacy-file').textContent = `${file.name} (${img.naturalWidth}×${img.naturalHeight})`;
  $('btn-import-legacy').disabled = false;
}

async function runLegacyMultiFrameImport() {
  if (!state.legacyFileDataUrl) return;
  const mode = $('sel-legacy-layout').value;
  const is8x11 = mode === 'full-8x11' || (mode === 'auto' && state.legacyNaturalH > state.legacyNaturalW * 1.15);
  const [cols, rows] = is8x11 ? [8, 11] : [4, 3];
  const name = $('inp-cat-name').value.trim() || '多帧猫咪';
  const statusEl = $('legacy-status');
  $('btn-import-legacy').disabled = true;
  statusEl.textContent = '正在导入多帧猫包…';
  statusEl.className = 'status-msg';
  try {
    await postJson('/api/workshop/import', {
      name, variantName: name, packId: 'my-cats', packName: '我的猫咪',
      color: $('inp-cat-color').value || '#005b36',
      layout: is8x11 ? ['c', 'odex-v2-8x11'].join('') : 'compact-4x3',
      cols, rows,
      frameWidth: Math.max(32, Math.floor(state.legacyNaturalW / cols) || 192),
      frameHeight: Math.max(32, Math.floor(state.legacyNaturalH / rows) || 208),
      spritesheetBase64: state.legacyFileDataUrl, pngBase64: state.legacyFileDataUrl,
      imageBase64: state.legacyFileDataUrl, activate: true,
    });
    statusEl.textContent = '';
    await syncState();
    showToast(`已导入多帧猫咪「${name}」`);
    switchTab('gallery');
  } catch (err) {
    statusEl.textContent = err.message;
    statusEl.className = 'status-msg is-error';
  } finally { $('btn-import-legacy').disabled = false; }
}

async function openFrameEditModal(pack, variant) {
  const fm = state.frameModal;
  Object.assign(fm, { packId: pack.id, variantId: variant.id, cols: Math.max(1, Number(variant.cols) || 8), rows: Math.max(1, Number(variant.rows) || 11), row: 0, col: 0, playing: true });
  $('btn-frame-play').textContent = '暂停';
  $('frame-modal-title').textContent = `微调单帧 · ${variant.name}`;
  $('frame-edit-status').textContent = '';

  const labels = fm.rows >= 11 ? ROW_LABELS_8X11 : (fm.rows === 3 ? ROW_LABELS_4X3 : []);
  const sel = $('sel-frame-row');
  sel.innerHTML = '';
  for (let r = 0; r < fm.rows; r++) sel.appendChild(h('option', { value: r }, labels[r] ? `第 ${r + 1} 行 · ${labels[r]}` : `第 ${r + 1} 行`));

  $('modal-frame-edit').showModal();
  const img = await loadImage(`${variant.assetUrl}${variant.assetUrl.includes('?') ? '&' : '?'}t=${Date.now()}`, true);
  const cv = document.createElement('canvas');
  cv.width = img.naturalWidth; cv.height = img.naturalHeight;
  cv.getContext('2d').drawImage(img, 0, 0);
  fm.sheetCanvas = cv;
  renderFrameCells();
  clearInterval(fm.timer);
  let idx = 0;
  fm.timer = setInterval(() => {
    if (!fm.playing || !$('modal-frame-edit').open) return;
    idx = (idx + 1) % fm.activeCols.length;
    drawSingleFramePreview(fm.activeCols[idx]);
  }, 170);
}

function renderFrameCells() {
  const fm = state.frameModal;
  const sheet = fm.sheetCanvas;
  const strip = $('frame-cells-strip');
  strip.innerHTML = '';
  if (!sheet) return;
  const [cw, ch] = [Math.floor(sheet.width / fm.cols), Math.floor(sheet.height / fm.rows)];
  const activeCols = [];
  for (let c = 0; c < fm.cols; c++) {
    const cellCv = document.createElement('canvas');
    cellCv.width = cw; cellCv.height = ch;
    const ctx = cellCv.getContext('2d', { willReadFrequently: true });
    ctx.drawImage(sheet, c * cw, fm.row * ch, cw, ch, 0, 0, cw, ch);
    const { data } = ctx.getImageData(0, 0, cw, ch);
    for (let i = 3; i < data.length; i += 16) if (data[i] > 16) { activeCols.push(c); break; }
    strip.appendChild(h('div', {
      className: `frame-cell${c === fm.col ? ' is-selected' : ''}`,
      onclick: () => { fm.col = c; fm.playing = false; $('btn-frame-play').textContent = '播放'; renderFrameCells(); },
    }, cellCv, h('span', {}, `帧 ${c + 1}`)));
  }
  fm.activeCols = activeCols.length ? activeCols : [0];
  drawSingleFramePreview(fm.col);
}

function drawSingleFramePreview(col) {
  const fm = state.frameModal;
  const target = $('frame-canvas');
  const ctx = target.getContext('2d');
  ctx.clearRect(0, 0, target.width, target.height);
  if (!fm.sheetCanvas) return;
  const [cw, ch] = [Math.floor(fm.sheetCanvas.width / fm.cols), Math.floor(fm.sheetCanvas.height / fm.rows)];
  ctx.drawImage(fm.sheetCanvas, col * cw, fm.row * ch, cw, ch, 0, 0, target.width, target.height);
}

async function applyFrameEdit(action, extra = {}) {
  const fm = state.frameModal;
  if (!fm.sheetCanvas) return;
  const sheet = fm.sheetCanvas;
  const [cw, ch] = [Math.floor(sheet.width / fm.cols), Math.floor(sheet.height / fm.rows)];
  const [sx, sy] = [fm.col * cw, fm.row * ch];
  const ctx = sheet.getContext('2d');

  if (action === 'clear') ctx.clearRect(sx, sy, cw, ch);
  else if (action === 'nudge') {
    const tmp = document.createElement('canvas');
    tmp.width = cw; tmp.height = ch;
    tmp.getContext('2d').drawImage(sheet, sx, sy, cw, ch, 0, 0, cw, ch);
    ctx.clearRect(sx, sy, cw, ch);
    ctx.drawImage(tmp, sx + (extra.dx || 0), sy + (extra.dy || 0));
  } else if (action === 'replace' && extra.pngBase64) {
    const rep = await loadImage(extra.pngBase64);
    ctx.clearRect(sx, sy, cw, ch);
    const sc = Math.min(cw / rep.naturalWidth, ch / rep.naturalHeight);
    ctx.drawImage(rep, sx + (cw - rep.naturalWidth * sc) / 2, sy + (ch - rep.naturalHeight * sc), rep.naturalWidth * sc, rep.naturalHeight * sc);
  }

  $('frame-edit-status').textContent = '正在保存单帧修改…';
  try {
    await postJson('/api/workshop/frame/edit', {
      packId: fm.packId, variantId: fm.variantId, row: fm.row, col: fm.col,
      action, ...extra, spritesheetBase64: sheet.toDataURL('image/png'),
    });
    $('frame-edit-status').textContent = '已保存并同步到桌面';
    $('frame-edit-status').className = 'status-msg is-ok';
    renderFrameCells();
    await syncState();
  } catch (err) {
    $('frame-edit-status').textContent = err.message;
    $('frame-edit-status').className = 'status-msg is-error';
  }
}

// ── 3. 设置页与全局事件绑定 ─────────────────────────────────────────────────

const setSegActive = (segId, attr, val) => {
  document.querySelectorAll(`#${segId} .seg-btn`).forEach((b) => b.classList.toggle('is-active', b.dataset[attr] === String(val)));
};

function renderSettings() {
  const s = state.settings;
  const ms = Number(s.mainScale ?? 1.0);
  $('rng-main-scale').value = String(ms);
  $('val-main-scale').textContent = `${Math.round(ms * 100)}%`;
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
  $('rng-sub-scale').value = String(ss);
  $('val-sub-scale').textContent = `${Math.round(ss * 100)}%`;
  const subHudOn = s.showSubagentHud !== false;
  $('chk-sub-hud').checked = subHudOn;
  $('sub-hud-children').hidden = !subHudOn;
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
  $('paste-kbd').textContent = IS_WIN ? 'Ctrl+V' : '⌘V';
  $('lbl-click-lock').textContent = IS_WIN ? '鼠标穿透锁定（Alt+Shift+W）' : '鼠标穿透锁定（⌥⇧W）';

  const savedAi = loadSessionAiConfig();
  $('sel-ai-provider').value = savedAi.provider;
  $('inp-ai-key').value = savedAi.apiKey;
  $('inp-ai-base').value = savedAi.baseUrl;
  $('inp-ai-model').value = savedAi.model;

  renderStyleChips();
  syncPromptText(true);

  document.querySelectorAll('[data-tab]').forEach((b) => { b.onclick = () => switchTab(b.dataset.tab); });
  $('btn-laser-toy').onclick = triggerLaserToy;
  $('btn-toggle-pet').onclick = () => patchSettings({ petHidden: !state.settings.petHidden });
  $('btn-goto-create').onclick = () => switchTab('create');
  $('btn-restore-dahei').onclick = async () => { await postJson('/api/workshop/pack/restore-dahei'); await syncState(); showToast('已恢复默认「大黑」'); };

  $('inp-cat-name').oninput = () => syncPromptText(true);
  $('inp-custom-style').oninput = () => syncPromptText(true);
  $('inp-cat-color').oninput = () => { state.colorTouched = true; };
  bindDropzone($('ref-dropzone'), $('inp-ref-photo'), handleRefPhotoFile);
  $('btn-clear-ref').onclick = () => {
    state.refPhotoDataUrl = '';
    $('img-ref-preview').hidden = true; $('img-ref-preview').removeAttribute('src');
    $('ref-empty-copy').hidden = false; $('btn-clear-ref').hidden = true;
    syncPromptText(true);
  };

  $('txt-prompt').oninput = () => {
    state.promptEdited = true;
    $('prompt-char-count').textContent = `${$('txt-prompt').value.length} 字`;
    $('btn-reset-prompt').hidden = false;
  };
  $('btn-reset-prompt').onclick = () => syncPromptText(true);
  $('btn-copy-prompt').onclick = () => copyCurrentPrompt($('copy-feedback'));
  $('btn-messy-copy').onclick = () => copyCurrentPrompt(null);

  ['sel-ai-provider', 'inp-ai-key', 'inp-ai-base', 'inp-ai-model'].forEach((id) => {
    $(id).addEventListener('input', () => saveSessionAiConfig({
      provider: $('sel-ai-provider').value, apiKey: $('inp-ai-key').value,
      baseUrl: $('inp-ai-base').value, model: $('inp-ai-model').value,
    }));
  });
  $('btn-ai-generate').onclick = runDirectAiGenerate;

  bindDropzone($('cat-dropzone'), $('inp-cat-image'), handleIncomingCatFile);
  $('live-stage-pedestal').onclick = triggerStageBounce;
  $('btn-commit-cat').onclick = commitPreviewCatToDesktop;

  window.addEventListener('paste', (e) => {
    const file = Array.from(e.clipboardData?.files || []).find((f) => f.type.startsWith('image/'));
    if (!file) return;
    e.preventDefault();
    if (document.activeElement === $('ref-dropzone')) return handleRefPhotoFile(file);
    if ($('panel-create').hidden) switchTab('create');
    handleIncomingCatFile(file);
  });

  $('btn-pick-legacy').onclick = () => $('inp-legacy-file').click();
  $('inp-legacy-file').onchange = (e) => { handleLegacySheetPick(e.target.files?.[0]); e.target.value = ''; };
  $('btn-import-legacy').onclick = runLegacyMultiFrameImport;

  $('btn-close-frame-modal').onclick = () => { clearInterval(state.frameModal.timer); $('modal-frame-edit').close(); };
  $('sel-frame-row').onchange = (e) => { state.frameModal.row = Number(e.target.value); state.frameModal.col = 0; renderFrameCells(); };
  $('btn-frame-play').onclick = () => { state.frameModal.playing = !state.frameModal.playing; $('btn-frame-play').textContent = state.frameModal.playing ? '暂停' : '播放'; };
  document.querySelectorAll('[data-frame-bg]').forEach((b) => {
    b.onclick = () => {
      document.querySelectorAll('[data-frame-bg]').forEach((x) => x.classList.toggle('is-active', x === b));
      $('frame-stage-box').className = `frame-stage bg-${b.dataset.frameBg}`;
    };
  });
  $('btn-frame-replace').onclick = () => $('inp-frame-replace').click();
  $('inp-frame-replace').onchange = async (e) => {
    const f = e.target.files?.[0]; e.target.value = '';
    if (f) await applyFrameEdit('replace', { pngBase64: await readFileAsDataURL(f, 512) });
  };
  document.querySelectorAll('[data-nudge]').forEach((b) => { b.onclick = () => { const [dx, dy] = b.dataset.nudge.split(',').map(Number); applyFrameEdit('nudge', { dx, dy }); }; });
  $('btn-frame-clear').onclick = () => applyFrameEdit('clear');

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
