// 喵宠工坊主逻辑 · Linear × Apple Notes 极简 3 步卡通创建 + 动作帧单行重绘

import {
  DEFAULT_CLIENTS,
  FINE_STAGE_BATCHES,
  getFineStageBatch,
  normalizeCapabilities,
  isDirectClient,
  loadLocalAiSettings,
  saveLocalAiSettings,
  copyTextSafe,
  DETAIL_TRAIT_TEMPLATE,
  buildCartoonPrompt,
  buildSingleRowPrompt,
  translateFriendlyError,
} from './prompt-kit.js';

const ROLE_OPTIONS = [
  { key: 'front', label: '正面' },
  { key: 'left_side', label: '左侧面' },
  { key: 'right_side', label: '右侧面' },
  { key: 'back', label: '背面' },
  { key: 'top', label: '顶面' },
  { key: 'face_closeup', label: '脸部特写' },
  { key: 'action', label: '动作姿态' },
];

const ROW_DEFS_8X11 = [
  { row: 0, code: 'R00', cols: [0, 1, 2, 3, 4, 5], label: 'R00 待机' },
  { row: 1, code: 'R01', cols: [0, 1, 2, 3, 4, 5, 6, 7], label: 'R01 右跑' },
  { row: 2, code: 'R02', cols: [0, 1, 2, 3, 4, 5, 6, 7], label: 'R02 左跑' },
  { row: 3, code: 'R03', cols: [0, 1, 2, 3], label: 'R03 挥手' },
  { row: 4, code: 'R04', cols: [0, 1, 2, 3, 4], label: 'R04 跳跃' },
  { row: 4, code: 'R04H', cols: [5, 6, 7], label: 'R04 拎起甩动' },
  { row: 5, code: 'R05', cols: [0, 1, 2, 3, 4, 5, 6, 7], label: 'R05 异常' },
  { row: 6, code: 'R06', cols: [0, 1, 2, 3, 4, 5], label: 'R06 睡眠' },
  { row: 7, code: 'R07', cols: [0, 1, 2, 3, 4, 5], label: 'R07 玩毛线' },
  { row: 8, code: 'R08', cols: [0, 1, 2, 3, 4, 5], label: 'R08 查阅' },
  { row: 9, code: 'R09', cols: [0, 1, 2, 3, 4, 5, 6, 7], label: 'R09 环视上' },
  { row: 10, code: 'R10', cols: [0, 1, 2, 3, 4, 5, 6, 7], label: 'R10 环视下' },
];
const ROW_LABELS_4X3 = ['R00 待机 / 跳', 'R01 奔跑', 'R02 工作 / 睡眠'];

const initCap = normalizeCapabilities(null);

const state = {
  packs: [],
  settings: {},
  pendingApprovals: [],
  platform: initCap.platform,
  hasLocalAiClient: initCap.hasLocalAiClient,
  capabilitiesLoaded: false,

  // 添加页状态
  importMode: 'auto',
  smartFiles: [], // { id, name, dataUrl, roleHint, autoRole, autoRoleLabel, previewDataUrl }
  smartFlipSide: false,
  smartAnalysis: null,
  facets: { front: [], left_side: [], right_side: [], back: [], top: [], face_closeup: [], action: [] },
  activeFacetTarget: 'front',
  analyzing: false,
  synthesizing: false,

  // 卡通流状态
  createStyle: 'cartoon', // 'cartoon' | 'custom' | 'photo'
  clients: initCap.clients,
  selectedClientId: initCap.defaultClientId,
  cartoonMode: 'fast', // 'fast' | 'full'
  activeBatchIndex: 1, // 1 | 2 | 3
  completedBatches: [], // number[]
  activeSessionId: '',
  asymmetric: true,
  customStyleDataUrl: '',
  customStyleName: '',
  customStyleVariantKey: '', // 'packId::variantId' 或 ''
  customStyleText: '',
  promptManuallyEdited: false,
  cartoonBusy: false,
  bundlePrepared: false,
  cartoonSession: null, // { sessionId, detectedKind, sheetPreviewDataUrl, previews }

  // 动作帧与单行重绘状态
  benchPackId: '',
  benchVariantId: '',
  benchRowDefIdx: 0,
  benchRow: 0,
  benchCol: 0,
  benchActiveCols: [],
  benchPlaying: true,
  benchImage: null,
  benchTimer: 0,
  benchClientId: initCap.defaultClientId,
  rowRefDataUrl: '',
  rowBusy: false,
  rowBundlePrepared: false,
  rowRedrawSession: null, // { rowSessionId, previewDataUrl, framePreviews }
  draggingVariant: null, // { packId, variantId, name }
  movingVariant: false,
  movePopoverEl: null,
  syncSeq: 0,
};

const $ = (id) => document.getElementById(id);

function isWindowsPlatform() {
  return state.platform === 'windows';
}

function pasteShortcutLabel() {
  return isWindowsPlatform() ? 'Ctrl+V' : '⌘V';
}

function fileManagerSelectVerb() {
  return isWindowsPlatform() ? '在资源管理器选中' : '在访达选中';
}

async function api(path, options = {}) {
  let res;
  try {
    res = await fetch(path, {
      headers: options.body ? { 'Content-Type': 'application/json' } : undefined,
      ...options,
    });
  } catch (err) {
    throw new Error(translateFriendlyError(err?.message || 'networkerror', 0, path));
  }
  const data = await res.json().catch(() => ({ ok: false, error: `HTTP ${res.status}` }));
  if (!res.ok || data.ok === false) {
    throw new Error(translateFriendlyError(data.error || data.message || '', res.status, path));
  }
  return data;
}

function readFileAsDataURL(file, { allowSmartShrink = true, maxSheetEdge = 2400 } = {}) {
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => {
      const rawUrl = String(r.result || '');
      if (!allowSmartShrink || file.type === 'image/gif' || file.size < 1_800_000) {
        resolve(rawUrl);
        return;
      }
      const img = new Image();
      img.onload = () => {
        const w = img.naturalWidth || 0;
        const h = img.naturalHeight || 0;
        const looksLikeSheet = (w >= 1400 && h >= 1400) || (w / Math.max(1, h) >= 2.1);
        const maxEdge = looksLikeSheet ? maxSheetEdge : 1600;
        const scale = Math.min(1, maxEdge / Math.max(w, h, 1));
        const nw = Math.max(1, Math.round(w * scale));
        const nh = Math.max(1, Math.round(h * scale));
        const cv = document.createElement('canvas');
        cv.width = nw;
        cv.height = nh;
        const ctx = cv.getContext('2d');
        ctx.drawImage(img, 0, 0, nw, nh);
        const out = cv.toDataURL('image/webp', 0.92);
        resolve(out.startsWith('data:image/webp') ? out : cv.toDataURL('image/png'));
      };
      img.onerror = () => resolve(rawUrl);
      img.src = rawUrl;
    };
    r.onerror = () => reject(new Error('读取图片文件失败，请换一张图片重试'));
    r.readAsDataURL(file);
  });
}

function setStatus(text, tone = '') {
  const el = $('create-status');
  el.textContent = text || '';
  el.className = `status-msg${tone ? ` is-${tone}` : ''}`;
}

function setCartoonStatus(text, tone = '') {
  const el = $('cartoon-status');
  el.textContent = text || '';
  el.className = `status-msg${tone ? ` is-${tone}` : ''}`;
}

function setRowStatus(text, tone = '') {
  const el = $('row-redraw-status');
  el.textContent = text || '';
  el.className = `status-msg${tone ? ` is-${tone}` : ''}`;
}

function getClientById(clientId) {
  return state.clients.find((c) => c.id === clientId)
    || DEFAULT_CLIENTS.find((c) => c.id === clientId)
    || state.clients[0]
    || DEFAULT_CLIENTS[0];
}

// ── 顶部外观 & 四色主题（零紫色） ──────────────────────────────────────────

function initAppearance() {
  const savedPal = localStorage.getItem('meow-palette') || 'forest';
  applyPalette(savedPal);
  document.querySelectorAll('.tint-dot').forEach((btn) => {
    btn.addEventListener('click', () => applyPalette(btn.dataset.palette));
  });

  const themes = ['system', 'light', 'dark'];
  const labels = { system: '自动', light: '浅色', dark: '深色' };
  let curTheme = localStorage.getItem('meow-theme') || 'system';
  const applyTheme = (t) => {
    curTheme = t;
    if (t === 'system') {
      delete document.documentElement.dataset.theme;
      localStorage.removeItem('meow-theme');
    } else {
      document.documentElement.dataset.theme = t;
      localStorage.setItem('meow-theme', t);
    }
    $('btn-theme').textContent = labels[t];
  };
  applyTheme(curTheme);
  $('btn-theme').addEventListener('click', () => {
    applyTheme(themes[(themes.indexOf(curTheme) + 1) % themes.length]);
  });
}

function applyPalette(pal) {
  const valid = ['forest', 'graphite', 'amber', 'ocean'].includes(pal) ? pal : 'forest';
  document.documentElement.dataset.palette = valid;
  localStorage.setItem('meow-palette', valid);
  document.querySelectorAll('.tint-dot').forEach((b) => {
    b.classList.toggle('is-active', b.dataset.palette === valid);
  });
}

// ── 导航标签 ────────────────────────────────────────────────────────────

function switchTab(tab) {
  const valid = ['gallery', 'create', 'workbench', 'settings'].includes(tab) ? tab : 'gallery';
  document.querySelectorAll('[data-tab]').forEach((btn) => {
    const active = btn.dataset.tab === valid;
    btn.classList.toggle('is-active', active);
    btn.setAttribute('aria-selected', String(active));
  });
  ['gallery', 'create', 'workbench', 'settings'].forEach((id) => {
    $(`panel-${id}`).hidden = id !== valid;
  });
  if (location.hash !== `#${valid}`) history.replaceState(null, '', `#${valid}`);
  if (valid === 'workbench') refreshBenchSelector();
}

// ── 本机软件能力探测 & 接口配置记忆 ─────────────────────────────────────────

function initLocalApiControls() {
  const cfg = loadLocalAiSettings();
  $('sel-direct-provider').value = cfg.provider;
  $('inp-direct-key').value = cfg.apiKey;
  $('inp-direct-base-url').value = cfg.baseUrl;
  $('inp-direct-model').value = cfg.model;
  $('sel-row-provider').value = cfg.provider;
  $('inp-row-key').value = cfg.apiKey;
}

function persistApiControls(source = 'create') {
  const provider = source === 'bench' ? $('sel-row-provider').value : $('sel-direct-provider').value;
  const apiKey = source === 'bench' ? $('inp-row-key').value : $('inp-direct-key').value;
  const baseUrl = $('inp-direct-base-url').value;
  const model = $('inp-direct-model').value;

  $('sel-direct-provider').value = provider;
  $('sel-row-provider').value = provider;
  $('inp-direct-key').value = apiKey;
  $('inp-row-key').value = apiKey;

  return saveLocalAiSettings({ provider, apiKey, baseUrl, model });
}

function applyPlatformCopy() {
  const rowShort = $('row-relay-send-short');
  if (rowShort) rowShort.textContent = `拖入刚打开的参考图，按 ${pasteShortcutLabel()} 发送`;
  const lockLbl = $('lbl-click-lock');
  if (lockLbl) lockLbl.textContent = isWindowsPlatform() ? '穿透锁定（Alt+Shift+W）' : '穿透锁定（⌥⇧W）';
}

async function loadCapabilities() {
  try {
    const raw = await api('/api/workshop/capabilities');
    const norm = normalizeCapabilities(raw);
    state.platform = norm.platform;
    state.hasLocalAiClient = norm.hasLocalAiClient;
    state.capabilitiesLoaded = true;
    state.clients = norm.clients;
    state.selectedClientId = norm.defaultClientId;
    state.benchClientId = norm.defaultClientId;
  } catch {
    const norm = normalizeCapabilities(null);
    state.platform = norm.platform;
    state.hasLocalAiClient = norm.hasLocalAiClient;
    state.capabilitiesLoaded = true;
    state.clients = norm.clients;
    state.selectedClientId = norm.defaultClientId;
    state.benchClientId = norm.defaultClientId;
  }
  applyPlatformCopy();
  renderCreateClientUI();
  renderBenchClientUI();
  syncPromptBox(true);
}

function renderClientPillGroup(container, activeId, onSelect) {
  container.innerHTML = '';
  const seenIds = new Set();
  const seenNames = new Set();
  for (const client of state.clients) {
    const idKey = String(client?.id || '').trim().toLowerCase();
    const nameKey = String(client?.name || '').trim().toLowerCase();
    if (!idKey || seenIds.has(idKey) || (nameKey && seenNames.has(nameKey))) continue;
    seenIds.add(idKey);
    if (nameKey) seenNames.add(nameKey);
    const btn = document.createElement('button');
    btn.type = 'button';
    const active = client.id === activeId;
    btn.className = `client-pill${active ? ' is-active' : ''}`;
    btn.setAttribute('role', 'radio');
    btn.setAttribute('aria-checked', String(active));
    if (client.showReadyDot) {
      const dot = document.createElement('span');
      dot.className = 'ready-dot';
      dot.title = '本机已就绪';
      btn.appendChild(dot);
    }
    const label = document.createElement('span');
    label.textContent = client.name;
    btn.appendChild(label);
    btn.onclick = () => onSelect(client.id);
    container.appendChild(btn);
  }
}

function selectCreateClient(clientId) {
  const prev = state.selectedClientId;
  state.selectedClientId = clientId;
  // 若工作台尚未单独改动或仍保持同步，一并继承已选软件
  if (!state.benchClientId || state.benchClientId === prev) {
    state.benchClientId = clientId;
    renderBenchClientUI();
  }
  renderCreateClientUI();
  syncPromptBox(true);
}

function resetFineBatchState() {
  state.activeBatchIndex = 1;
  state.completedBatches = [];
  state.activeSessionId = '';
}

function renderFineBatchUI() {
  const bar = $('fine-batch-bar');
  const pills = $('fine-batch-pills');
  const hint = $('fine-batch-hint');
  const genBtn = $('btn-cartoon-generate');
  const isFull = state.cartoonMode === 'full';
  if (!bar || !pills) return;

  bar.hidden = !isFull;
  if (!isFull) {
    if (genBtn) genBtn.textContent = '生成卡通形象';
    return;
  }

  const client = getClientById(state.selectedClientId);
  const direct = isDirectClient(client);
  const doneSet = new Set(state.completedBatches);
  pills.innerHTML = '';
  for (const b of FINE_STAGE_BATCHES) {
    const btn = document.createElement('button');
    btn.type = 'button';
    const isActive = b.batchIndex === state.activeBatchIndex;
    const isDone = doneSet.has(b.batchIndex);
    btn.className = `fine-batch-pill${isActive ? ' is-active' : ''}${isDone ? ' is-done' : ''}`;
    btn.setAttribute('role', 'tab');
    btn.setAttribute('aria-selected', String(isActive));
    btn.disabled = state.cartoonBusy;
    const txt = document.createElement('span');
    txt.textContent = `${b.badge} ${b.title}`;
    btn.appendChild(txt);
    if (isDone) {
      const chk = document.createElement('span');
      chk.className = 'batch-check';
      chk.textContent = '✓';
      btn.appendChild(chk);
    }
    btn.onclick = () => {
      if (state.cartoonBusy) return;
      state.activeBatchIndex = b.batchIndex;
      renderFineBatchUI();
      updateRelayCopyByStyle();
      syncPromptBox(true);
    };
    pills.appendChild(btn);
  }

  const nextMissing = [1, 2, 3].find((i) => !doneSet.has(i));
  if (hint) {
    if (doneSet.size >= 3) {
      hint.textContent = '3 组 12 格全套精绘已齐活，确认满意即可送上桌面！';
    } else if (!direct && state.activeBatchIndex > 1 && !doneSet.has(1)) {
      hint.textContent = '建议先做第 1 组锁定角色画风（也可直接打包本组）';
    } else if (direct && doneSet.size > 0 && nextMissing) {
      hint.textContent = `已完成 ${doneSet.size}/3 组，再点一次直接从第 ${nextMissing} 组断点续画`;
    } else {
      hint.textContent = '分 3 组 2×2 绘制 12 个独立姿态，弱模型也稳出';
    }
  }

  if (genBtn) {
    genBtn.textContent = (doneSet.size > 0 && doneSet.size < 3 && nextMissing)
      ? `继续精绘第 ${nextMissing}/3 组`
      : '生成卡通形象';
  }
}

function renderCreateClientUI() {
  renderClientPillGroup($('create-client-pills'), state.selectedClientId, selectCreateClient);
  const client = getClientById(state.selectedClientId);
  const direct = isDirectClient(client);

  const noAiHint = $('no-local-ai-hint');
  if (noAiHint) {
    const showHint = state.capabilitiesLoaded && !state.hasLocalAiClient;
    noAiHint.hidden = !showHint;
    if (showHint) {
      noAiHint.textContent = '没装本地 AI？选上方「保留原照」可零 AI 直接做成会动的桌宠；或选「其他画图」打包参考图发给任意网页画图工具再拖回。';
    }
  }

  $('cartoon-direct-box').hidden = !direct;
  $('cartoon-relay-box').hidden = direct;
  $('direct-api-inline').hidden = client.id !== 'api';
  $('api-extra-fields').hidden = client.id !== 'api';

  $('btn-mode-full').disabled = false;
  $('btn-mode-full').title = '';
  document.querySelectorAll('#seg-cartoon-mode .seg-btn').forEach((b) => {
    b.classList.toggle('is-active', b.dataset.cartoonMode === state.cartoonMode);
  });

  const openBtn = $('btn-relay-open-app');
  openBtn.hidden = !client.canOpenApp;
  openBtn.textContent = `打开 ${client.name}`;
  renderFineBatchUI();
  updateRelayCopyByStyle();
}

function hasActiveStyleImage() {
  if (state.createStyle === 'cartoon') return true;
  if (state.createStyle === 'custom') {
    return Boolean(state.customStyleDataUrl || state.customStyleVariantKey);
  }
  return false;
}

function updateRelayCopyByStyle() {
  const hasImg = hasActiveStyleImage();
  const pasteKey = pasteShortcutLabel();
  const prepBtn = $('btn-relay-prepare');
  const sendShort = $('relay-send-short');
  const importHead = $('relay-import-head');
  if (state.cartoonMode === 'full') {
    const idx = state.activeBatchIndex;
    const b1Done = state.completedBatches.includes(1);
    if (prepBtn) {
      prepBtn.textContent = idx === 1
        ? '打包第 1 组图并复制指令'
        : `打包第 ${idx} 组图并复制指令（自动附带第 1 组角色锁定图）`;
    }
    if (sendShort) {
      const twoImgs = (idx > 1 && b1Done) || hasImg;
      sendShort.textContent = twoImgs
        ? `拖入刚打开的 2 张图，按 ${pasteKey} 发送`
        : `拖入刚打开的参考图，按 ${pasteKey} 发送`;
    }
    if (importHead) importHead.textContent = `3. 拖回第 ${idx} 组 2×2 图`;
  } else {
    if (prepBtn) prepBtn.textContent = hasImg ? '打包 2 张图并复制指令' : '打包猫咪参考图并复制指令';
    if (sendShort) sendShort.textContent = hasImg ? `拖入刚打开的 2 张图，按 ${pasteKey} 发送` : `拖入刚打开的参考图，按 ${pasteKey} 发送`;
    if (importHead) importHead.textContent = '3. 拖回这里变桌宠';
  }
  applyPlatformCopy();
}

function selectBenchClient(clientId) {
  state.benchClientId = clientId;
  renderBenchClientUI();
}

function renderBenchClientUI() {
  renderClientPillGroup($('bench-client-pills'), state.benchClientId, selectBenchClient);
  const client = getClientById(state.benchClientId);
  const direct = isDirectClient(client);

  $('row-direct-box').hidden = !direct;
  $('row-relay-box').hidden = direct;
  $('row-api-inline').hidden = client.id !== 'api';

  const openBtn = $('btn-row-open-app');
  openBtn.hidden = !client.canOpenApp;
  openBtn.textContent = `打开 ${client.name}`;
}

async function openExternalClientApp(clientId, onErr) {
  const client = getClientById(clientId);
  if (!client || !client.canOpenApp) return;
  try {
    await api('/api/workshop/open-app', {
      method: 'POST',
      body: JSON.stringify({ appId: client.id }),
    });
  } catch (err) {
    if (onErr) onErr(err.message);
  }
}

// ── 状态同步 ────────────────────────────────────────────────────────────

async function syncState({ forceGallery = false } = {}) {
  const seq = ++state.syncSeq;
  try {
    const data = await api('/api/state');
    if (seq < state.syncSeq) return; // 丢弃乱序晚到的旧轮询结果，避免展厅短暂闪回
    state.packs = Array.isArray(data.packs) ? data.packs : [];
    state.settings = data.settings || {};
    state.pendingApprovals = Array.isArray(data.pendingApprovals) ? data.pendingApprovals : [];
    $('live-dot').classList.add('is-online');
    renderTopbarState();
    if (forceGallery || (!state.draggingVariant && !state.movePopoverEl && !state.movingVariant)) {
      renderGallery();
    }
    renderTargetPackSelect();
    renderStyleRefSelect();
    renderSettings();
    renderApprovals();
    if (!$('panel-workbench').hidden && !state.benchPackId && state.packs.length > 0) {
      refreshBenchSelector();
    }
  } catch {
    if (seq >= state.syncSeq) $('live-dot').classList.remove('is-online');
  }
}

function renderTopbarState() {
  const s = state.settings;
  const activePack = state.packs.find((p) => p.id === s.packId) || state.packs[0];
  const activeVar = activePack?.variants?.find((v) => v.id === s.variantId) || activePack?.variants?.[0];
  if (activeVar?.thumbUrl) $('brand-avatar').src = activeVar.thumbUrl;
  $('btn-toggle-pet').textContent = s.petHidden ? '显示' : '隐藏';
  $('btn-toggle-pet').classList.toggle('is-active', Boolean(s.petHidden));
}

function renderApprovals() {
  const req = state.pendingApprovals[0];
  const bar = $('approval-bar');
  if (!req) {
    bar.hidden = true;
    return;
  }
  bar.hidden = false;
  $('approval-cmd').textContent = req.command || req.summary || '敏感命令待确认';
  $('btn-approve-allow').onclick = async () => {
    await api('/api/approval/respond', { method: 'POST', body: JSON.stringify({ id: req.id, decision: 'allow' }) });
    syncState();
  };
  $('btn-approve-deny').onclick = async () => {
    await api('/api/approval/respond', { method: 'POST', body: JSON.stringify({ id: req.id, decision: 'deny' }) });
    syncState();
  };
}

// ── 1. 形象展厅 ──────────────────────────────────────────────────────────

function closeMovePopover() {
  if (state.movePopoverEl) {
    state.movePopoverEl.remove();
    state.movePopoverEl = null;
  }
}

async function moveVariantToPack(packId, variantId, { targetPackId, targetPackName } = {}) {
  if (state.movingVariant) return;
  state.movingVariant = true;
  closeMovePopover();
  state.draggingVariant = null;
  try {
    const res = await api('/api/workshop/pack/move', {
      method: 'POST',
      body: JSON.stringify({ packId, variantId, targetPackId, targetPackName }),
    });
    if (res?.moved && state.benchPackId === packId && state.benchVariantId === variantId) {
      state.benchPackId = res.moved.toPackId;
      state.benchVariantId = res.moved.toVariantId;
    }
    await syncState({ forceGallery: true });
  } catch (err) {
    alert(err.message);
  } finally {
    state.movingVariant = false;
  }
}

function openMovePopover(anchorBtn, srcPack, variant, orderedPacks) {
  closeMovePopover();
  const pop = document.createElement('div');
  pop.className = 'move-popover';
  pop.setAttribute('role', 'menu');

  const others = orderedPacks.filter((p) => !p.isTemplate && p.id !== srcPack.id);
  for (const dst of others) {
    const item = document.createElement('button');
    item.type = 'button';
    item.className = 'move-popover-item';
    const nameEl = document.createElement('span');
    nameEl.textContent = dst.slotLabel || dst.name || dst.id;
    const cntEl = document.createElement('span');
    cntEl.className = 'move-popover-count';
    cntEl.textContent = String(dst.variants?.length || 0);
    item.append(nameEl, cntEl);
    item.onclick = (e) => {
      e.stopPropagation();
      moveVariantToPack(srcPack.id, variant.id, { targetPackId: dst.id });
    };
    pop.appendChild(item);
  }

  if (others.length > 0) {
    const sep = document.createElement('div');
    sep.className = 'move-popover-sep';
    pop.appendChild(sep);
  }

  const newItem = document.createElement('button');
  newItem.type = 'button';
  newItem.className = 'move-popover-item is-new';
  newItem.textContent = '+ 新建分组…';
  newItem.onclick = async (e) => {
    e.stopPropagation();
    closeMovePopover();
    const name = prompt('新建分组名称');
    if (!name || !name.trim()) return;
    await moveVariantToPack(srcPack.id, variant.id, { targetPackName: name.trim() });
  };
  pop.appendChild(newItem);

  document.body.appendChild(pop);
  state.movePopoverEl = pop;

  const rect = anchorBtn.getBoundingClientRect();
  const pw = pop.offsetWidth || 168;
  const ph = pop.offsetHeight || 96;
  const left = Math.min(window.innerWidth - pw - 10, Math.max(10, rect.right - pw));
  const top = (rect.bottom + ph + 10 <= window.innerHeight) ? rect.bottom + 6 : Math.max(10, rect.top - ph - 6);
  pop.style.left = `${left}px`;
  pop.style.top = `${top}px`;
}

function renderGallery() {
  closeMovePopover();
  const root = $('gallery-list');
  root.innerHTML = '';
  const ordered = [...state.packs].sort((a, b) => {
    const aInit = a.id === 'dahei';
    const bInit = b.id === 'dahei';
    if (aInit !== bInit) return Number(aInit) - Number(bInit);
    return (a.id || '').localeCompare(b.id || '');
  });
  const totalVariants = ordered.reduce((n, p) => n + (p.variants?.length || 0), 0);

  for (const pack of ordered) {
    const isReadonly = Boolean(pack.isTemplate);
    const card = document.createElement('div');
    card.className = 'card';
    card.dataset.packId = pack.id;

    if (!isReadonly) {
      card.addEventListener('dragover', (e) => {
        if (!state.draggingVariant || state.draggingVariant.packId === pack.id) return;
        e.preventDefault();
        if (e.dataTransfer) e.dataTransfer.dropEffect = 'move';
        card.classList.add('is-drop-target');
      });
      card.addEventListener('dragleave', (e) => {
        if (!card.contains(e.relatedTarget)) card.classList.remove('is-drop-target');
      });
      card.addEventListener('drop', (e) => {
        card.classList.remove('is-drop-target');
        const drag = state.draggingVariant;
        if (!drag || drag.packId === pack.id) return;
        e.preventDefault();
        moveVariantToPack(drag.packId, drag.variantId, { targetPackId: pack.id });
      });
    }

    const head = document.createElement('div');
    head.className = 'pack-head';

    const titleRow = document.createElement('div');
    titleRow.className = 'pack-title-row';
    const h = document.createElement('h2');
    h.className = 'pack-title';
    h.textContent = pack.slotLabel || pack.name || pack.id;
    const count = document.createElement('span');
    count.className = 'count-chip';
    count.textContent = `${pack.variants.length}`;
    titleRow.append(h, count);

    const actions = document.createElement('div');
    actions.className = 'row-inline';
    if (!isReadonly) {
      const addBtn = document.createElement('button');
      addBtn.type = 'button';
      addBtn.className = 'btn btn-ghost btn-sm';
      addBtn.textContent = '+ 添加';
      addBtn.onclick = () => {
        switchTab('create');
        $('sel-target-pack').value = pack.id;
        $('sel-target-pack').dataset.userPicked = '1';
        updatePackNameVisibility();
      };
      const renBtn = document.createElement('button');
      renBtn.type = 'button';
      renBtn.className = 'btn btn-ghost btn-sm';
      renBtn.textContent = '改名';
      renBtn.onclick = async () => {
        const next = prompt('分组名称', pack.name);
        if (!next || !next.trim()) return;
        await api('/api/workshop/pack/rename', {
          method: 'POST',
          body: JSON.stringify({ packId: pack.id, name: next.trim() }),
        });
        syncState({ forceGallery: true });
      };
      actions.append(addBtn, renBtn);
    }
    head.append(titleRow, actions);

    const grid = document.createElement('div');
    grid.className = 'variants-grid';
    for (const v of pack.variants) {
      const wrap = document.createElement('div');
      wrap.className = 'variant-wrap';

      if (!isReadonly) {
        wrap.draggable = true;
        wrap.addEventListener('dragstart', (e) => {
          if (e.target && e.target.closest && e.target.closest('.variant-tools')) {
            e.preventDefault();
            return;
          }
          closeMovePopover();
          state.draggingVariant = { packId: pack.id, variantId: v.id, name: v.name };
          wrap.classList.add('is-dragging');
          if (e.dataTransfer) {
            e.dataTransfer.effectAllowed = 'move';
            e.dataTransfer.setData('text/plain', `${pack.id}/${v.id}`);
          }
        });
        wrap.addEventListener('dragend', () => {
          state.draggingVariant = null;
          wrap.classList.remove('is-dragging');
          document.querySelectorAll('.card.is-drop-target').forEach((c) => c.classList.remove('is-drop-target'));
        });
      }

      const btn = document.createElement('button');
      btn.type = 'button';
      const selected = state.settings.packId === pack.id && state.settings.variantId === v.id;
      btn.className = `variant-btn${selected ? ' is-selected' : ''}`;
      btn.innerHTML = `<img src="${v.thumbUrl || v.assetUrl || ''}" alt="" draggable="false" /><span class="variant-name"></span>`;
      btn.querySelector('.variant-name').textContent = v.name;
      btn.onclick = async () => {
        await api('/api/settings', {
          method: 'POST',
          body: JSON.stringify({ packId: pack.id, variantId: v.id, petHidden: false }),
        });
        syncState({ forceGallery: true });
      };
      wrap.appendChild(btn);

      if (!isReadonly) {
        const tools = document.createElement('div');
        tools.className = 'variant-tools';
        const mBtn = document.createElement('button');
        mBtn.type = 'button';
        mBtn.draggable = false;
        mBtn.className = 'mini-act';
        mBtn.title = '移动到其他分组';
        mBtn.textContent = '⇄';
        mBtn.onclick = (e) => {
          e.stopPropagation();
          openMovePopover(mBtn, pack, v, ordered);
        };
        const rBtn = document.createElement('button');
        rBtn.type = 'button';
        rBtn.draggable = false;
        rBtn.className = 'mini-act';
        rBtn.title = '改名';
        rBtn.textContent = '✎';
        rBtn.onclick = async (e) => {
          e.stopPropagation();
          const next = prompt('角色名称', v.name);
          if (!next || !next.trim()) return;
          await api('/api/workshop/pack/rename', {
            method: 'POST',
            body: JSON.stringify({ packId: pack.id, variantId: v.id, variantName: next.trim() }),
          });
          syncState({ forceGallery: true });
        };
        const dBtn = document.createElement('button');
        dBtn.type = 'button';
        dBtn.draggable = false;
        dBtn.className = 'mini-act is-danger';
        const canDelete = totalVariants > 1;
        dBtn.disabled = !canDelete;
        dBtn.title = canDelete ? '删除' : '桌面至少需保留 1 只猫咪';
        dBtn.textContent = '×';
        dBtn.onclick = async (e) => {
          e.stopPropagation();
          if (totalVariants <= 1) return;
          if (!confirm(`删除「${v.name}」？`)) return;
          try {
            await api('/api/workshop/pack/delete', {
              method: 'POST',
              body: JSON.stringify({ packId: pack.id, variantId: v.id }),
            });
            syncState({ forceGallery: true });
          } catch (err) {
            alert(err.message);
          }
        };
        tools.append(mBtn, rBtn, dBtn);
        wrap.appendChild(tools);
      }

      grid.appendChild(wrap);
    }

    card.append(head, grid);
    root.appendChild(card);
  }

  // 若用户此前彻底删除了初始大黑，在展厅底部提供安静的一键恢复入口
  const hasDahei = ordered.some((p) => p.variants.some((v) => v.id === 'dahei'));
  if (!hasDahei) {
    const bar = document.createElement('div');
    bar.className = 'row-between';
    bar.style.padding = '2px 4px';
    const restoreBtn = document.createElement('button');
    restoreBtn.type = 'button';
    restoreBtn.className = 'btn btn-ghost btn-sm';
    restoreBtn.textContent = '+ 恢复初始「大黑」';
    restoreBtn.onclick = async () => {
      await api('/api/workshop/pack/restore-dahei', { method: 'POST', body: '{}' });
      syncState({ forceGallery: true });
    };
    bar.appendChild(restoreBtn);
    root.appendChild(bar);
  }
}

// ── 2. 添加页（3 步流程：照片与名字 → 选样子 → 选你用的软件） ─────────────

function renderTargetPackSelect() {
  const sel = $('sel-target-pack');
  const prev = sel.value;
  sel.innerHTML = '';
  const editablePacks = state.packs.filter((p) => !p.isTemplate);
  const sortedPacks = [...editablePacks].sort((a, b) => Number(a.id === 'dahei') - Number(b.id === 'dahei'));
  for (const p of sortedPacks) {
    const opt = document.createElement('option');
    opt.value = p.id;
    opt.textContent = p.slotLabel || p.name;
    sel.appendChild(opt);
  }
  const newOpt = document.createElement('option');
  newOpt.value = '__new__';
  newOpt.textContent = '+ 新建分组';
  sel.appendChild(newOpt);
  const userPicked = sel.dataset.userPicked === '1';
  if (userPicked && prev && [...sel.options].some((o) => o.value === prev)) sel.value = prev;
  else if (!userPicked && sortedPacks.length > 0) sel.value = sortedPacks[0].id;
  else if (prev && [...sel.options].some((o) => o.value === prev)) sel.value = prev;
  else sel.value = '__new__';
  updatePackNameVisibility();
}

function updatePackNameVisibility() {
  $('field-pack-name').hidden = $('sel-target-pack').value !== '__new__';
}

function renderStyleRefSelect() {
  const sel = $('sel-custom-variant');
  if (!sel) return;
  const prev = state.customStyleVariantKey || sel.value;
  sel.innerHTML = '';

  const noneOpt = document.createElement('option');
  noneOpt.value = '';
  noneOpt.textContent = '或参考已有猫咪…';
  sel.appendChild(noneOpt);

  for (const p of state.packs) {
    const isTpl = Boolean(p.isTemplate || p.id === 'dahei');
    for (const v of p.variants || []) {
      const opt = document.createElement('option');
      opt.value = `${isTpl ? 'template' : 'variant'}::${p.id}::${v.id}`;
      opt.dataset.label = v.name || v.id;
      opt.dataset.thumb = v.thumbUrl || v.assetUrl || '';
      opt.textContent = `${v.name}（${p.slotLabel || p.name}）`;
      sel.appendChild(opt);
    }
  }

  if (prev && [...sel.options].some((o) => o.value === prev)) {
    sel.value = prev;
    state.customStyleVariantKey = prev;
  } else {
    sel.value = '';
    state.customStyleVariantKey = '';
  }
  updateCustomStyleControls();
}

function updateCustomStyleControls() {
  const chip = $('custom-style-chip');
  const chipImg = $('img-custom-style');
  const chipLbl = $('lbl-custom-style');
  const cardImg = $('style-custom-thumb');
  const cardIcon = $('style-custom-icon');

  let previewSrc = '';
  let previewLabel = '';
  if (state.customStyleDataUrl) {
    previewSrc = state.customStyleDataUrl;
    previewLabel = state.customStyleName || '自定义风格图';
  } else if (state.customStyleVariantKey) {
    const sel = $('sel-custom-variant');
    const opt = [...(sel?.options || [])].find((o) => o.value === state.customStyleVariantKey);
    previewSrc = opt?.dataset?.thumb || '';
    previewLabel = opt?.dataset?.label ? `参考：${opt.dataset.label}` : '已有猫咪画风';
  }

  if (chip) chip.hidden = !previewSrc;
  if (previewSrc && chipImg) chipImg.src = previewSrc;
  if (chipLbl) chipLbl.textContent = previewLabel;

  if (cardImg && cardIcon) {
    if (previewSrc) {
      cardImg.src = previewSrc;
      cardImg.hidden = false;
      cardIcon.hidden = true;
    } else {
      cardImg.hidden = true;
      cardIcon.hidden = false;
    }
  }

  // 同步快捷画风词高亮
  const curText = (state.customStyleText || '').trim();
  document.querySelectorAll('#style-preset-chips .preset-chip').forEach((btn) => {
    btn.classList.toggle('is-active', curText === btn.dataset.stylePreset);
  });
  updateRelayCopyByStyle();
}

function getSelectedStyleContext() {
  if (state.createStyle === 'cartoon') {
    return { styleType: 'template', styleLabel: '大黑', styleText: '' };
  }
  const styleText = (state.customStyleText || '').trim();
  if (state.customStyleDataUrl) {
    return { styleType: 'custom', styleLabel: state.customStyleName || '自定义参考画风', styleText };
  }
  if (state.customStyleVariantKey) {
    const sel = $('sel-custom-variant');
    const opt = [...(sel?.options || [])].find((o) => o.value === state.customStyleVariantKey);
    return { styleType: 'variant', styleLabel: opt?.dataset?.label || '已有猫咪', styleText };
  }
  return { styleType: 'text-only', styleLabel: styleText || '自定义画风', styleText };
}

function getStyleRefPayload() {
  if (state.createStyle === 'cartoon') {
    return { type: 'template', packId: 'dahei', variantId: 'dahei', styleText: '' };
  }
  const styleText = (state.customStyleText || '').trim();
  if (state.customStyleDataUrl) {
    return { type: 'custom', dataUrl: state.customStyleDataUrl, styleText };
  }
  if (state.customStyleVariantKey) {
    const [kind, packId, variantId] = state.customStyleVariantKey.split('::');
    return {
      type: kind === 'variant' ? 'variant' : 'template',
      packId: packId || 'dahei',
      variantId: variantId || 'dahei',
      styleText,
    };
  }
  if (!styleText) {
    $('inp-custom-style-text')?.focus();
    throw new Error('请先上传风格参考图，或填写/点选画风描述');
  }
  return { type: 'text-only', styleText };
}

function syncPromptBox(force = false) {
  if (!force && state.promptManuallyEdited) return;
  const client = getClientById(state.selectedClientId);
  const ctx = getSelectedStyleContext();
  const text = buildCartoonPrompt({
    clientId: client.id,
    clientName: client.name,
    mode: state.cartoonMode,
    batchIndex: state.cartoonMode === 'full' ? state.activeBatchIndex : 1,
    catName: $('inp-cat-name').value.trim(),
    trait: $('inp-cartoon-trait').value.trim(),
    styleType: ctx.styleType,
    styleLabel: ctx.styleLabel,
    styleText: ctx.styleText,
    asymmetric: state.asymmetric,
  });
  $('txt-cartoon-prompt').value = text;
  if (force) {
    state.promptManuallyEdited = false;
    $('btn-reset-prompt').hidden = true;
  }
}

function setAsymmetric(checked) {
  state.asymmetric = Boolean(checked);
  $('chk-asymmetric').checked = state.asymmetric;
  $('chk-photo-asymmetric').checked = state.asymmetric;
  syncPromptBox(true);
}

function switchCreateStyle(style) {
  state.createStyle = ['cartoon', 'custom', 'photo'].includes(style) ? style : 'cartoon';
  document.querySelectorAll('[data-create-style]').forEach((card) => {
    const active = card.dataset.createStyle === state.createStyle;
    card.classList.toggle('is-selected', active);
    card.setAttribute('aria-checked', String(active));
  });
  $('custom-style-panel').hidden = state.createStyle !== 'custom';
  $('photo-direct-footer').hidden = state.createStyle !== 'photo';
  $('step-software').hidden = state.createStyle === 'photo';
  updateRelayCopyByStyle();
  syncPromptBox(true);
  updateSynthesizeButton();
}

function switchImportMode(mode) {
  state.importMode = mode === 'faceted' ? 'faceted' : 'auto';
  document.querySelectorAll('[data-import-mode]').forEach((b) => {
    const active = b.dataset.importMode === state.importMode;
    b.classList.toggle('is-active', active);
    b.setAttribute('aria-selected', String(active));
  });
  $('box-import-auto').hidden = state.importMode !== 'auto';
  $('box-import-faceted').hidden = state.importMode !== 'faceted';
  updateSynthesizeButton();
}

function collectInputFilesForCartoon() {
  const facetList = [];
  for (const r of ROLE_OPTIONS) {
    for (const it of state.facets[r.key] || []) {
      facetList.push({ name: it.name, dataUrl: it.dataUrl, roleHint: r.key });
    }
  }
  if (state.importMode === 'faceted' && facetList.length > 0) return facetList;
  if (state.smartFiles.length > 0) {
    return state.smartFiles.map((f) => ({
      name: f.name,
      dataUrl: f.dataUrl,
      roleHint: f.roleHint === 'auto' ? (f.autoRole || '') : f.roleHint,
    }));
  }
  return facetList;
}

function getFirstPhotoPreviewUrl() {
  if (state.smartFiles.length > 0) {
    return state.smartFiles[0].previewDataUrl || state.smartFiles[0].dataUrl;
  }
  for (const r of ROLE_OPTIONS) {
    if (state.facets[r.key]?.length) return state.facets[r.key][0].dataUrl;
  }
  return '';
}

function updateStylePhotoCardThumb() {
  const url = getFirstPhotoPreviewUrl();
  const img = $('style-photo-thumb');
  const icon = $('style-photo-icon');
  if (url) {
    img.src = url;
    img.hidden = false;
    icon.hidden = true;
  } else {
    img.removeAttribute('src');
    img.hidden = true;
    icon.hidden = false;
  }
}

async function addSmartFiles(fileList) {
  const files = Array.from(fileList || []).filter((f) => f.type.startsWith('image/'));
  if (!files.length) return;
  const remain = Math.max(0, 16 - state.smartFiles.length);
  for (const file of files.slice(0, remain)) {
    const dataUrl = await readFileAsDataURL(file);
    state.smartFiles.push({
      id: `${Date.now()}_${Math.random().toString(36).slice(2, 7)}`,
      name: file.name || `photo_${state.smartFiles.length + 1}.png`,
      dataUrl,
      roleHint: 'auto',
      autoRole: '',
      autoRoleLabel: '',
      previewDataUrl: dataUrl,
    });
    if (!$('inp-cat-name').value.trim()) {
      $('inp-cat-name').value = (file.name || '').replace(/\.[^.]+$/, '').slice(0, 16);
      syncPromptBox(true);
    }
  }
  renderSmartItems();
  updateStylePhotoCardThumb();
  updateSynthesizeButton();
  await runSmartAnalyze();
}

async function runSmartAnalyze() {
  if (!state.smartFiles.length) {
    state.smartAnalysis = null;
    $('analyze-quiet-note').textContent = '';
    $('smart-mode-label').textContent = '';
    renderSmartItems();
    renderSmartViews();
    updateStylePhotoCardThumb();
    return;
  }
  state.analyzing = true;
  $('analyze-quiet-note').textContent = '正在识别方向…';
  updateSynthesizeButton();
  try {
    const res = await api('/api/workshop/analyze', {
      method: 'POST',
      body: JSON.stringify({
        layout: 'auto',
        flipSide: state.smartFlipSide,
        files: state.smartFiles.map((f) => ({
          name: f.name,
          dataUrl: f.dataUrl,
          roleHint: f.roleHint === 'auto' ? '' : f.roleHint,
          manualRole: f.roleHint === 'auto' ? '' : f.roleHint,
        })),
      }),
    });
    state.smartAnalysis = res;
    if (Array.isArray(res.items)) {
      res.items.forEach((it, idx) => {
        if (!state.smartFiles[idx]) return;
        state.smartFiles[idx].autoRole = it.autoRole || it.role || '';
        state.smartFiles[idx].autoRoleLabel = it.autoRoleLabel || it.roleLabel || '正面';
        if (it.previewDataUrl) state.smartFiles[idx].previewDataUrl = it.previewDataUrl;
      });
    }
    if (res.suggestedColor && /^#[0-9a-fA-F]{6}$/.test(res.suggestedColor)) {
      $('inp-cat-color').value = res.suggestedColor;
    }
    $('smart-mode-label').textContent = res.modeLabel || '';
    $('analyze-quiet-note').textContent = '';
    if (state.createStyle === 'photo' && res.warnings?.length) {
      setStatus(res.warnings[0], 'error');
    }
  } catch (err) {
    $('analyze-quiet-note').textContent = '';
    if (state.createStyle === 'photo') setStatus(err.message, 'error');
  } finally {
    state.analyzing = false;
    renderSmartItems();
    renderSmartViews();
    updateStylePhotoCardThumb();
    updateSynthesizeButton();
  }
}

function removeSmartFileAt(idx) {
  state.smartFiles.splice(idx, 1);
  renderSmartItems();
  updateStylePhotoCardThumb();
  updateSynthesizeButton();
  runSmartAnalyze();
}

function renderSmartItems() {
  const has = state.smartFiles.length > 0;
  $('smart-workspace').hidden = !has;
  $('smart-empty-hint').hidden = has;
  $('btn-smart-clear').hidden = !has;
  $('step1-thumbs-strip').hidden = !has;
  $('smart-drop-label').textContent = has
    ? `已添加 ${state.smartFiles.length} 张猫咪照片 · 可继续拖放或粘贴追加`
    : '拖放、粘贴或选择 1–16 张猫咪照片';

  // 首屏极简缩略条
  const strip = $('step1-thumbs-strip');
  strip.innerHTML = '';
  if (has) {
    state.smartFiles.forEach((item, idx) => {
      const th = document.createElement('div');
      th.className = 'quick-thumb';
      const img = document.createElement('img');
      img.src = item.previewDataUrl || item.dataUrl;
      img.alt = item.name;
      const del = document.createElement('button');
      del.type = 'button';
      del.className = 'quick-thumb-del';
      del.title = '移除';
      del.textContent = '×';
      del.onclick = () => removeSmartFileAt(idx);
      th.append(img, del);
      strip.appendChild(th);
    });
    if (state.smartFiles.length < 16) {
      const addBtn = document.createElement('button');
      addBtn.type = 'button';
      addBtn.className = 'quick-thumb-add';
      addBtn.title = '继续添加照片';
      addBtn.textContent = '+';
      addBtn.onclick = () => $('inp-smart-files').click();
      strip.appendChild(addBtn);
    }
  }

  // 折叠内每张照片方向调整网格
  const grid = $('smart-items-grid');
  grid.innerHTML = '';
  state.smartFiles.forEach((item, idx) => {
    const card = document.createElement('div');
    card.className = 'photo-card';

    const del = document.createElement('button');
    del.type = 'button';
    del.className = 'photo-del';
    del.textContent = '×';
    del.title = '移除';
    del.onclick = () => removeSmartFileAt(idx);

    const box = document.createElement('div');
    box.className = 'photo-thumb-box';
    const img = document.createElement('img');
    img.src = item.previewDataUrl || item.dataUrl;
    img.alt = item.name;
    box.appendChild(img);

    const sel = document.createElement('select');
    sel.className = 'role-select';
    sel.setAttribute('aria-label', `${item.name} 方向标注`);
    const autoOpt = document.createElement('option');
    autoOpt.value = 'auto';
    autoOpt.textContent = item.autoRoleLabel ? `自动（${item.autoRoleLabel}）` : '自动识别';
    sel.appendChild(autoOpt);
    for (const r of ROLE_OPTIONS) {
      const o = document.createElement('option');
      o.value = r.key;
      o.textContent = r.label;
      sel.appendChild(o);
    }
    sel.value = item.roleHint || 'auto';
    sel.onchange = () => {
      item.roleHint = sel.value;
      runSmartAnalyze();
    };

    card.append(del, box, sel);
    grid.appendChild(card);
  });
}

function renderSmartViews() {
  const strip = $('smart-views-strip');
  strip.innerHTML = '';
  const raw = state.smartAnalysis?.views;
  const list = [];
  if (Array.isArray(raw)) {
    for (const v of raw) {
      if (v && v.dataUrl) list.push({ label: v.label || v.role || '预览', dataUrl: v.dataUrl });
    }
  } else if (raw && typeof raw === 'object') {
    const order = [
      ['front', '正面'], ['left_side', '左侧面'], ['right_side', '右侧面'],
      ['side', '侧面'], ['back', '背面'], ['top', '顶面'], ['face_closeup', '脸部特写'],
    ];
    for (const [key, label] of order) {
      if (raw[key]) list.push({ label, dataUrl: raw[key] });
    }
  }
  for (const item of list) {
    const card = document.createElement('div');
    card.className = 'view-card';
    card.innerHTML = `<div class="view-card-img"><img alt="" /></div><span class="view-card-label"></span>`;
    card.querySelector('img').src = item.dataUrl;
    card.querySelector('.view-card-label').textContent = item.label;
    strip.appendChild(card);
  }
}

function renderFacetedGrid() {
  const grid = $('facets-grid');
  grid.innerHTML = '';
  let total = 0;
  for (const role of ROLE_OPTIONS) {
    const items = state.facets[role.key] || [];
    total += items.length;
    const slot = document.createElement('div');
    slot.className = 'facet-slot';

    const head = document.createElement('div');
    head.className = 'facet-head';
    head.innerHTML = `<span>${role.label}</span><span class="count-chip">${items.length || ''}</span>`;
    if (!items.length) head.querySelector('.count-chip').hidden = true;

    const area = document.createElement('div');
    area.className = `facet-area${items.length ? '' : ' is-empty'}`;
    area.tabIndex = 0;
    area.setAttribute('role', 'button');
    area.setAttribute('aria-label', `上传${role.label}`);

    items.forEach((it, idx) => {
      const th = document.createElement('div');
      th.className = 'facet-thumb';
      th.innerHTML = `<img src="${it.dataUrl}" alt="" /><button type="button" title="移除">×</button>`;
      th.querySelector('button').onclick = (e) => {
        e.stopPropagation();
        items.splice(idx, 1);
        renderFacetedGrid();
        updateStylePhotoCardThumb();
        updateSynthesizeButton();
      };
      area.appendChild(th);
    });

    area.onclick = () => {
      state.activeFacetTarget = role.key;
      $('inp-facet-files').click();
    };
    area.ondragover = (e) => {
      e.preventDefault();
      area.classList.add('is-dragover');
    };
    area.ondragleave = () => area.classList.remove('is-dragover');
    area.ondrop = async (e) => {
      e.preventDefault();
      area.classList.remove('is-dragover');
      await addFacetFiles(role.key, e.dataTransfer?.files);
    };

    slot.append(head, area);
    grid.appendChild(slot);
  }
  $('btn-facet-clear').hidden = total === 0;
}

async function addFacetFiles(roleKey, fileList) {
  const files = Array.from(fileList || []).filter((f) => f.type.startsWith('image/'));
  if (!files.length) return;
  for (const f of files) {
    const dataUrl = await readFileAsDataURL(f);
    state.facets[roleKey].push({ name: f.name, dataUrl });
    if (!$('inp-cat-name').value.trim()) {
      $('inp-cat-name').value = (f.name || '').replace(/\.[^.]+$/, '').slice(0, 16);
      syncPromptBox(true);
    }
  }
  renderFacetedGrid();
  updateStylePhotoCardThumb();
  updateSynthesizeButton();
}

function updateSynthesizeButton() {
  const facetTotal = Object.values(state.facets).reduce((n, arr) => n + arr.length, 0);
  const ready = state.importMode === 'auto' ? state.smartFiles.length > 0 : facetTotal > 0;
  $('btn-synthesize').disabled = !ready || state.analyzing || state.synthesizing;
  $('btn-synthesize').textContent = state.synthesizing ? '合成中…' : '生成并启用';
}

async function runSynthesize() {
  state.synthesizing = true;
  updateSynthesizeButton();
  setStatus('正在自动抠图、对齐并合成全套动作…');
  try {
    const packId = $('sel-target-pack').value;
    const packName = packId === '__new__' ? ($('inp-pack-name').value.trim() || '我的猫咪') : '';
    const variantName = $('inp-cat-name').value.trim() || '新猫咪';
    const color = $('inp-cat-color').value || '#005b36';
    const asymmetric = state.asymmetric;

    const payload = {
      packId,
      packName,
      variantName,
      color,
      asymmetric,
      activate: true,
    };

    if (state.importMode === 'auto') {
      payload.layout = 'auto';
      payload.flipSide = state.smartFlipSide;
      payload.files = state.smartFiles.map((f) => ({
        name: f.name,
        dataUrl: f.dataUrl,
        roleHint: f.roleHint === 'auto' ? '' : f.roleHint,
        manualRole: f.roleHint === 'auto' ? '' : f.roleHint,
      }));
    } else {
      payload.layout = 'faceted';
      payload.flipSide = $('chk-facet-flip').checked;
      payload.facets = { flipSide: $('chk-facet-flip').checked };
      for (const r of ROLE_OPTIONS) {
        if (state.facets[r.key].length) payload.facets[r.key] = state.facets[r.key];
      }
    }

    const res = await api('/api/workshop/synthesize', { method: 'POST', body: JSON.stringify(payload) });
    setStatus(`已生成「${res.variant?.name || variantName}」并切换上桌`, 'ok');
    await syncState();
    switchTab('gallery');
  } catch (err) {
    setStatus(err.message, 'error');
  } finally {
    state.synthesizing = false;
    updateSynthesizeButton();
  }
}

// ── 第 3 步：卡通形象直出 / 3 格外部接力 / 预览上桌 ────────────────────────

function showCartoonProgress(active, text = '') {
  state.cartoonBusy = active;
  $('cartoon-progress-box').hidden = !active;
  if (text) $('cartoon-progress-text').textContent = text;
  $('btn-cartoon-generate').disabled = active;
  $('btn-relay-prepare').disabled = active;
  if ($('btn-cartoon-commit')) $('btn-cartoon-commit').disabled = active;
  if ($('btn-cartoon-retry')) $('btn-cartoon-retry').disabled = active;
  renderFineBatchUI();
}

function applyCompletedBatchesFromResponse(res, fallbackBatchIdx = 0) {
  if (res?.sessionId) state.activeSessionId = res.sessionId;
  if (Array.isArray(res?.completedBatches)) {
    state.completedBatches = [...new Set(res.completedBatches.map(Number).filter((n) => n >= 1 && n <= 3))].sort((a, b) => a - b);
  } else if (fallbackBatchIdx >= 1 && fallbackBatchIdx <= 3) {
    state.completedBatches = [...new Set([...state.completedBatches, fallbackBatchIdx])].sort((a, b) => a - b);
  }
}

function renderCartoonPreview(session) {
  state.cartoonSession = session;
  const box = $('cartoon-preview-box');
  if (!session || !session.sessionId) {
    box.hidden = true;
    return;
  }
  box.hidden = false;
  const grid = $('cartoon-preview-grid');
  grid.innerHTML = '';

  const previews = Array.isArray(session.previews) ? session.previews.filter((p) => p && p.dataUrl) : [];
  if (previews.length > 0) {
    for (const p of previews) {
      const card = document.createElement('div');
      card.className = 'cartoon-pose-card';
      card.innerHTML = `<div class="cartoon-pose-img"><img alt="" /></div><span class="cartoon-pose-label"></span>`;
      card.querySelector('img').src = p.dataUrl;
      card.querySelector('.cartoon-pose-label').textContent = p.label || '预览';
      grid.appendChild(card);
    }
  } else if (session.sheetPreviewDataUrl) {
    const card = document.createElement('div');
    card.className = 'cartoon-pose-card';
    card.innerHTML = `<div class="cartoon-pose-img" style="height:180px"><img alt="" /></div>`;
    card.querySelector('img').src = session.sheetPreviewDataUrl;
    grid.appendChild(card);
  }

  const batchNote = Array.isArray(session.completedBatches) && session.batchTotal === 3
    ? `已齐 ${session.completedBatches.length}/3 组（${session.completedBatches.length * 4} 格姿态）`
    : '';
  const elapsed = session.summary?.elapsedMs
    ? `耗时 ${Math.max(1, Math.round(session.summary.elapsedMs / 1000))} 秒`
    : '';
  $('cartoon-preview-note').textContent = [batchNote, elapsed].filter(Boolean).join(' · ');
}

async function runCartoonGenerate({ forceRestart = false } = {}) {
  const files = collectInputFilesForCartoon();
  if (!files.length) {
    setCartoonStatus('请先在第 1 步添加至少 1 张猫咪照片', 'error');
    $('smart-dropzone').focus();
    return;
  }

  const client = getClientById(state.selectedClientId);
  let styleRef;
  try {
    styleRef = getStyleRefPayload();
  } catch (err) {
    setCartoonStatus(err.message, 'error');
    return;
  }

  const savedApi = persistApiControls('create');
  const isApi = client.id === 'api';
  if (isApi && !savedApi.apiKey) {
    setCartoonStatus('请先填入接口密钥', 'error');
    $('inp-direct-key').focus();
    return;
  }

  const catName = $('inp-cat-name').value.trim() || '新猫咪';
  const trait = $('inp-cartoon-trait').value.trim();
  setCartoonStatus('');

  if (state.cartoonMode === 'full') {
    if (forceRestart || state.completedBatches.length >= 3 || !state.activeSessionId) {
      resetFineBatchState();
      state.cartoonSession = null;
    }
    const pending = [1, 2, 3].filter((idx) => !state.completedBatches.includes(idx));
    let currentIdx = pending[0] || 1;
    try {
      for (const bIdx of pending) {
        currentIdx = bIdx;
        state.activeBatchIndex = bIdx;
        const bMeta = getFineStageBatch(bIdx);
        showCartoonProgress(true, `正在精绘第 ${bIdx}/3 组：${bMeta.title}…`);
        const res = await api('/api/workshop/cartoon/generate', {
          method: 'POST',
          body: JSON.stringify({
            provider: isApi ? savedApi.provider : 'agy',
            clientId: client.id,
            mode: 'full',
            batchIndex: bIdx,
            batchTotal: 3,
            sessionId: state.activeSessionId || undefined,
            catName,
            trait,
            customPrompt: (state.promptManuallyEdited && bIdx === state.activeBatchIndex && pending.length === 1)
              ? $('txt-cartoon-prompt').value.trim()
              : '',
            asymmetric: state.asymmetric,
            styleRef,
            files,
            apiKey: isApi ? savedApi.apiKey : '',
            baseUrl: isApi ? savedApi.baseUrl : '',
            model: isApi ? savedApi.model : '',
          }),
        });
        applyCompletedBatchesFromResponse(res, bIdx);
        renderCartoonPreview(res);
      }
      setCartoonStatus('3 组 12 格全套精绘已齐活，确认满意即可送上桌面！', 'ok');
    } catch (err) {
      const msg = state.completedBatches.length > 0
        ? `第 ${currentIdx}/3 组中断（${err.message}），已保留前 ${state.completedBatches.length} 组成果，再点一次可直接断点续画`
        : err.message;
      setCartoonStatus(msg, 'error');
    } finally {
      showCartoonProgress(false);
      syncPromptBox(true);
    }
    return;
  }

  showCartoonProgress(true, '正在绘制卡通形象，大约需要十几秒…');
  try {
    const res = await api('/api/workshop/cartoon/generate', {
      method: 'POST',
      body: JSON.stringify({
        provider: isApi ? savedApi.provider : 'agy',
        clientId: client.id,
        mode: 'fast',
        catName,
        trait,
        customPrompt: state.promptManuallyEdited ? $('txt-cartoon-prompt').value.trim() : '',
        asymmetric: state.asymmetric,
        styleRef,
        files,
        apiKey: isApi ? savedApi.apiKey : '',
        baseUrl: isApi ? savedApi.baseUrl : '',
        model: isApi ? savedApi.model : '',
      }),
    });
    renderCartoonPreview(res);
    setCartoonStatus('卡通形象已生成，确认满意即可送上桌面', 'ok');
  } catch (err) {
    setCartoonStatus(err.message, 'error');
  } finally {
    showCartoonProgress(false);
  }
}

async function runPrepareCartoonBundle() {
  const files = collectInputFilesForCartoon();
  const msgEl = $('relay-prepare-msg');
  if (!files.length) {
    msgEl.textContent = '请先在第 1 步放入猫咪照片';
    msgEl.className = 'relay-state is-error';
    $('smart-dropzone').focus();
    return;
  }

  let styleRef;
  try {
    styleRef = getStyleRefPayload();
  } catch (err) {
    msgEl.textContent = err.message;
    msgEl.className = 'relay-state is-error';
    return;
  }

  const isFull = state.cartoonMode === 'full';
  const batchIndex = isFull ? state.activeBatchIndex : 1;
  const batchTotal = isFull ? 3 : 1;
  const curSessionId = isFull ? (state.activeSessionId || state.cartoonSession?.sessionId || '') : '';

  $('btn-relay-prepare').disabled = true;
  msgEl.textContent = isFull ? `正在打包第 ${batchIndex}/3 组参考图…` : '正在打包参考图…';
  msgEl.className = 'relay-state';

  try {
    const res = await api('/api/workshop/cartoon/prepare-bundle', {
      method: 'POST',
      body: JSON.stringify({
        clientId: state.selectedClientId,
        mode: state.cartoonMode,
        batchIndex,
        batchTotal,
        sessionId: curSessionId || undefined,
        catName: $('inp-cat-name').value.trim() || '新猫咪',
        trait: $('inp-cartoon-trait').value.trim(),
        customPrompt: state.promptManuallyEdited ? $('txt-cartoon-prompt').value.trim() : '',
        asymmetric: state.asymmetric,
        styleRef,
        files,
        revealInFinder: true,
      }),
    });

    if (isFull && res.sessionId) {
      state.activeSessionId = res.sessionId;
    }
    const finalPrompt = (state.promptManuallyEdited ? $('txt-cartoon-prompt').value.trim() : '')
      || res.prompt
      || $('txt-cartoon-prompt').value;
    if (!state.promptManuallyEdited && res.prompt) {
      $('txt-cartoon-prompt').value = res.prompt;
    }
    await copyTextSafe(finalPrompt);
    state.bundlePrepared = true;

    const thumbs = $('relay-packed-thumbs');
    thumbs.innerHTML = '';
    const pair = [res.stylePreviewDataUrl, res.subjectPreviewDataUrl].filter(Boolean);
    thumbs.classList.toggle('is-single', pair.length <= 1);
    if (pair.length > 0) {
      for (const url of pair) {
        const box = document.createElement('div');
        box.className = 'relay-thumb-item';
        const img = document.createElement('img');
        img.src = url;
        img.alt = '参考图';
        box.appendChild(img);
        thumbs.appendChild(box);
      }
      thumbs.hidden = false;
    }

    const picLabel = res.anchorFromBatch1
      ? '角色锁定图与动作参考图'
      : (pair.length >= 2 ? '2 张图' : '猫咪参考图');
    msgEl.textContent = res.revealed ? `已复制指令并${fileManagerSelectVerb()} ${picLabel}` : `已打包${picLabel}并复制指令`;
    msgEl.className = 'relay-state';
  } catch (err) {
    msgEl.textContent = err.message;
    msgEl.className = 'relay-state is-error';
  } finally {
    $('btn-relay-prepare').disabled = false;
  }
}

async function importCartoonResultFile(file) {
  if (!file || !file.type.startsWith('image/')) return;
  const importMsg = $('relay-import-msg');
  const isFull = state.cartoonMode === 'full';
  const targetBatch = isFull ? state.activeBatchIndex : 1;
  const curSessionId = isFull ? (state.activeSessionId || state.cartoonSession?.sessionId || '') : '';

  importMsg.textContent = isFull ? `正在识别第 ${targetBatch}/3 组并实时合成预览…` : '正在识别并切分预览…';
  showCartoonProgress(true, isFull ? `正在切分第 ${targetBatch}/3 组精绘姿态…` : '正在切分卡通动作预览…');
  try {
    const imageDataUrl = await readFileAsDataURL(file, {
      allowSmartShrink: file.size > 4_500_000,
      maxSheetEdge: 3200,
    });
    const payload = {
      imageDataUrl,
      name: file.name || 'cartoon-result.png',
      catName: $('inp-cat-name').value.trim() || '新猫咪',
      asymmetric: state.asymmetric,
    };
    if (isFull) {
      payload.mode = 'full';
      payload.batchIndex = targetBatch;
      payload.batchTotal = 3;
      if (curSessionId) payload.sessionId = curSessionId;
    }
    const res = await api('/api/workshop/cartoon/import-result', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
    if (isFull) {
      applyCompletedBatchesFromResponse(res, targetBatch);
      const nextMissing = [1, 2, 3].find((i) => !state.completedBatches.includes(i));
      if (nextMissing) {
        state.activeBatchIndex = nextMissing;
        importMsg.textContent = `第 ${targetBatch}/3 组已导入！请继续打包并拖回第 ${nextMissing}/3 组`;
      } else {
        importMsg.textContent = '3 组 12 格全套精绘已齐活，确认满意即可送上桌面！';
        setCartoonStatus('3 组 12 格全套精绘已齐活，确认满意即可送上桌面！', 'ok');
      }
      renderFineBatchUI();
      updateRelayCopyByStyle();
      syncPromptBox(true);
    } else {
      importMsg.textContent = '已导入！可继续拖入新图替换';
    }
    renderCartoonPreview(res);
  } catch (err) {
    importMsg.textContent = err.message;
  } finally {
    showCartoonProgress(false);
  }
}

async function runCartoonCommit() {
  if (!state.cartoonSession?.sessionId) return;
  const packId = $('sel-target-pack').value;
  const packName = packId === '__new__' ? ($('inp-pack-name').value.trim() || '我的猫咪') : '';
  const variantName = $('inp-cat-name').value.trim() || '新猫咪';
  const color = $('inp-cat-color').value || '#005b36';

  showCartoonProgress(true, '正在合成全套动作并送上桌面…');
  try {
    const res = await api('/api/workshop/cartoon/commit', {
      method: 'POST',
      body: JSON.stringify({
        sessionId: state.cartoonSession.sessionId,
        packId,
        packName,
        variantName,
        color,
        asymmetric: state.asymmetric,
        activate: true,
      }),
    });
    setCartoonStatus(`「${res.variant?.name || variantName}」已送上桌面`, 'ok');
    state.cartoonSession = null;
    resetFineBatchState();
    $('cartoon-preview-box').hidden = true;
    renderFineBatchUI();
    updateRelayCopyByStyle();
    await syncState();
    switchTab('gallery');
  } catch (err) {
    setCartoonStatus(err.message, 'error');
  } finally {
    showCartoonProgress(false);
  }
}

// ── 3. 动作帧工作台 & 单行重绘 ───────────────────────────────────────────

function refreshBenchSelector() {
  const sel = $('bench-cat-select');
  const prev = sel.value;
  sel.innerHTML = '';
  for (const p of state.packs) {
    for (const v of p.variants) {
      const opt = document.createElement('option');
      opt.value = `${p.id}::${v.id}`;
      opt.textContent = `${v.name}${p.isTemplate ? ' [模板]' : ''}`;
      sel.appendChild(opt);
    }
  }
  const preferredKey = (state.benchPackId && state.benchVariantId) ? `${state.benchPackId}::${state.benchVariantId}` : '';
  const curKey = `${state.settings.packId}::${state.settings.variantId}`;
  if (preferredKey && [...sel.options].some((o) => o.value === preferredKey)) sel.value = preferredKey;
  else if (prev && [...sel.options].some((o) => o.value === prev)) sel.value = prev;
  else if ([...sel.options].some((o) => o.value === curKey)) sel.value = curKey;
  loadBenchVariant();
}

function getBenchVariant() {
  const [pid, vid] = ($('bench-cat-select').value || '').split('::');
  const pack = state.packs.find((p) => p.id === pid);
  const variant = pack?.variants?.find((v) => v.id === vid);
  return { pack, variant };
}

function getBenchRowDefs(variant) {
  if (!variant) return [];
  if (variant.rows >= 11) return ROW_DEFS_8X11;
  const out = [];
  for (let r = 0; r < variant.rows; r++) {
    const cols = Array.from({ length: Math.max(1, variant.cols) }, (_, i) => i);
    const label = variant.rows === 3 ? (ROW_LABELS_4X3[r] || `R${r}`) : (variant.rows === 1 ? 'R00 单图' : `R${r}`);
    const code = `R${String(r).padStart(2, '0')}`;
    out.push({ row: r, code, cols, label });
  }
  return out;
}

function getCurrentBenchRowDef() {
  const { variant } = getBenchVariant();
  const defs = getBenchRowDefs(variant);
  return defs[state.benchRowDefIdx] || { row: 0, code: 'R00', cols: [0], label: 'R00 待机' };
}

function isCanvasNonEmpty(cv) {
  const ctx = cv.getContext('2d', { willReadFrequently: true });
  const data = ctx.getImageData(0, 0, cv.width, cv.height).data;
  let visible = 0;
  for (let i = 3; i < data.length; i += 8) {
    if (data[i] > 16) {
      visible += 1;
      if (visible >= 12) return true;
    }
  }
  return false;
}

function clearRowRedrawPreview() {
  state.rowRedrawSession = null;
  state.rowBundlePrepared = false;
  $('row-preview-box').hidden = true;
  $('row-preview-strip').innerHTML = '';
  $('row-prepare-msg').textContent = '';
  $('row-import-msg').textContent = '拖入、粘贴或点击画好的动作条';
  setRowStatus('');
}

function loadBenchVariant() {
  const { pack, variant } = getBenchVariant();
  if (!pack || !variant) return;
  const switchedCat = state.benchPackId !== pack.id || state.benchVariantId !== variant.id;
  state.benchPackId = pack.id;
  state.benchVariantId = variant.id;

  const isReadonly = Boolean(pack.isTemplate);
  $('bench-cell-actions').querySelectorAll('button').forEach((b) => {
    b.disabled = isReadonly;
  });
  if (isReadonly) $('bench-redraw-panel').hidden = true;
  if (switchedCat) clearRowRedrawPreview();

  const defs = getBenchRowDefs(variant);
  const rowSel = $('bench-row-select');
  rowSel.innerHTML = '';
  defs.forEach((def, idx) => {
    const o = document.createElement('option');
    o.value = String(idx);
    o.textContent = def.label;
    rowSel.appendChild(o);
  });
  state.benchRowDefIdx = Math.min(state.benchRowDefIdx, Math.max(0, defs.length - 1));
  state.benchRow = defs[state.benchRowDefIdx]?.row ?? 0;
  rowSel.value = String(state.benchRowDefIdx);

  const img = new Image();
  img.crossOrigin = 'anonymous';
  img.onload = () => {
    state.benchImage = img;
    renderBenchCells();
    startBenchLoop();
  };
  img.src = `${variant.assetUrl}${variant.assetUrl.includes('?') ? '&' : '?'}t=${Date.now()}`;
}

function renderBenchCells() {
  const { variant } = getBenchVariant();
  const img = state.benchImage;
  const grid = $('bench-cells-grid');
  grid.innerHTML = '';
  if (!variant || !img) return;
  const cw = Math.floor(img.naturalWidth / Math.max(1, variant.cols));
  const ch = Math.floor(img.naturalHeight / Math.max(1, variant.rows));
  const def = getCurrentBenchRowDef();
  state.benchRow = def.row;

  const nonEmptyCols = [];
  const cards = [];
  for (const c of def.cols) {
    if (c >= variant.cols) continue;
    const cv = document.createElement('canvas');
    cv.width = cw;
    cv.height = ch;
    cv.getContext('2d').drawImage(img, c * cw, def.row * ch, cw, ch, 0, 0, cw, ch);
    if (!isCanvasNonEmpty(cv)) continue;
    nonEmptyCols.push(c);
    cards.push({ col: c, canvas: cv });
  }

  state.benchActiveCols = nonEmptyCols;
  if (nonEmptyCols.length > 0 && !nonEmptyCols.includes(state.benchCol)) {
    state.benchCol = nonEmptyCols[0];
  }

  for (const entry of cards) {
    const card = document.createElement('div');
    card.className = `cell-card${entry.col === state.benchCol ? ' is-selected' : ''}`;
    const idx = document.createElement('span');
    idx.className = 'cell-idx';
    idx.textContent = `C${entry.col}`;
    card.append(entry.canvas, idx);
    card.onclick = () => {
      state.benchCol = entry.col;
      state.benchPlaying = false;
      $('btn-bench-play').textContent = '播放';
      renderBenchCells();
      drawBenchFrame(entry.col);
    };
    grid.appendChild(card);
  }
  if (nonEmptyCols.length > 0) drawBenchFrame(state.benchCol);
  else {
    const cv = $('bench-canvas');
    cv.getContext('2d').clearRect(0, 0, cv.width, cv.height);
  }
}

function drawBenchFrame(col) {
  const { variant } = getBenchVariant();
  const img = state.benchImage;
  const cv = $('bench-canvas');
  const ctx = cv.getContext('2d');
  ctx.clearRect(0, 0, cv.width, cv.height);
  if (!variant || !img) return;
  const cw = Math.floor(img.naturalWidth / Math.max(1, variant.cols));
  const ch = Math.floor(img.naturalHeight / Math.max(1, variant.rows));
  ctx.drawImage(img, col * cw, state.benchRow * ch, cw, ch, 0, 0, cv.width, cv.height);
}

function startBenchLoop() {
  clearInterval(state.benchTimer);
  let idx = 0;
  state.benchTimer = setInterval(() => {
    if (!state.benchPlaying || $('panel-workbench').hidden) return;
    const cols = state.benchActiveCols;
    if (!cols || cols.length === 0) return;
    idx = (idx + 1) % cols.length;
    drawBenchFrame(cols[idx]);
  }, 165);
}

async function runBenchEdit(action, extra = {}) {
  const { pack, variant } = getBenchVariant();
  if (!pack || !variant || pack.isTemplate) return;
  $('bench-status').textContent = '保存中…';
  try {
    await api('/api/workshop/frame/edit', {
      method: 'POST',
      body: JSON.stringify({
        packId: pack.id,
        variantId: variant.id,
        row: state.benchRow,
        col: state.benchCol,
        action,
        ...extra,
      }),
    });
    $('bench-status').textContent = '已更新';
    await syncState();
    loadBenchVariant();
  } catch (err) {
    $('bench-status').textContent = err.message;
  }
}

async function runRowRedrawGenerate() {
  const { pack, variant } = getBenchVariant();
  if (!pack || !variant || pack.isTemplate) return;
  const def = getCurrentBenchRowDef();
  const client = getClientById(state.benchClientId);
  const savedApi = persistApiControls('bench');
  const isApi = client.id === 'api';

  if (isApi && !savedApi.apiKey) {
    setRowStatus('请先填入接口密钥', 'error');
    $('inp-row-key').focus();
    return;
  }

  state.rowBusy = true;
  $('btn-row-generate').disabled = true;
  setRowStatus('正在重绘这一行动作…');

  try {
    const res = await api('/api/workshop/row-redraw/generate', {
      method: 'POST',
      body: JSON.stringify({
        packId: pack.id,
        variantId: variant.id,
        row: def.row,
        rowCode: def.code,
        provider: isApi ? savedApi.provider : 'agy',
        instruction: $('inp-row-instruction').value.trim(),
        refImageDataUrl: state.rowRefDataUrl || '',
        asymmetric: state.asymmetric,
        apiKey: isApi ? savedApi.apiKey : '',
        baseUrl: isApi ? savedApi.baseUrl : '',
        model: isApi ? savedApi.model : '',
      }),
    });

    state.rowRedrawSession = res;
    const strip = $('row-preview-strip');
    strip.innerHTML = '';
    const frames = Array.isArray(res.framePreviews) ? res.framePreviews.filter(Boolean) : [];
    if (frames.length > 0) {
      for (const url of frames) {
        const cell = document.createElement('div');
        cell.className = 'row-preview-frame';
        const img = document.createElement('img');
        img.src = url;
        img.alt = '';
        cell.appendChild(img);
        strip.appendChild(cell);
      }
    } else if (res.previewDataUrl) {
      const cell = document.createElement('div');
      cell.className = 'row-preview-frame';
      cell.style.minWidth = '220px';
      const img = document.createElement('img');
      img.src = res.previewDataUrl;
      img.alt = '';
      cell.appendChild(img);
      strip.appendChild(cell);
    }
    $('row-preview-box').hidden = false;
    setRowStatus('新帧已生成，确认无误后点击应用', 'ok');
  } catch (err) {
    setRowStatus(err.message, 'error');
  } finally {
    state.rowBusy = false;
    $('btn-row-generate').disabled = false;
  }
}

async function runRowRedrawApplySession() {
  const { pack, variant } = getBenchVariant();
  if (!pack || !variant || !state.rowRedrawSession?.rowSessionId) return;
  const def = getCurrentBenchRowDef();

  $('btn-row-apply').disabled = true;
  setRowStatus('正在写入并刷新桌宠…');
  try {
    const res = await api('/api/workshop/row-redraw/apply', {
      method: 'POST',
      body: JSON.stringify({
        packId: pack.id,
        variantId: variant.id,
        row: def.row,
        rowCode: def.code,
        rowSessionId: state.rowRedrawSession.rowSessionId,
      }),
    });
    clearRowRedrawPreview();
    const countText = res.updatedFrames ? `（已更新 ${res.updatedFrames} 帧）` : '';
    $('bench-status').textContent = `该行已重绘替换${countText}`;
    setRowStatus(`已应用到该行${countText}`, 'ok');
    await syncState();
    loadBenchVariant();
  } catch (err) {
    setRowStatus(err.message, 'error');
  } finally {
    $('btn-row-apply').disabled = false;
  }
}

async function runRowPrepareBundle() {
  const { pack, variant } = getBenchVariant();
  if (!pack || !variant || pack.isTemplate) return;
  const def = getCurrentBenchRowDef();
  const msgEl = $('row-prepare-msg');

  $('btn-row-prepare').disabled = true;
  msgEl.textContent = '正在打包参考图…';
  msgEl.className = 'relay-state';

  try {
    const instruction = $('inp-row-instruction').value.trim();
    const res = await api('/api/workshop/row-redraw/prepare-bundle', {
      method: 'POST',
      body: JSON.stringify({
        packId: pack.id,
        variantId: variant.id,
        row: def.row,
        rowCode: def.code,
        clientId: state.benchClientId,
        instruction,
        refImageDataUrl: state.rowRefDataUrl || '',
        revealInFinder: true,
      }),
    });
    const promptText = res.prompt || buildSingleRowPrompt({
      rowCode: def.code,
      rowIndex: def.row,
      catName: variant.name,
      extraHint: instruction,
    });
    await copyTextSafe(promptText);
    state.rowBundlePrepared = true;
    msgEl.textContent = res.revealed ? `已复制指令并${isWindowsPlatform() ? '在资源管理器选中' : '在访达打开'}参考图` : '已打包参考图并复制指令';
    msgEl.className = 'relay-state';
  } catch (err) {
    msgEl.textContent = err.message;
    msgEl.className = 'relay-state is-error';
  } finally {
    $('btn-row-prepare').disabled = false;
  }
}

async function importRowRedrawResultFile(file) {
  if (!file || !file.type.startsWith('image/')) return;
  const { pack, variant } = getBenchVariant();
  if (!pack || !variant || pack.isTemplate) return;
  const def = getCurrentBenchRowDef();
  const msgEl = $('row-import-msg');
  msgEl.textContent = '正在切帧替换该行…';

  try {
    const imageDataUrl = await readFileAsDataURL(file, {
      allowSmartShrink: file.size > 4_500_000,
      maxSheetEdge: 3200,
    });
    const res = await api('/api/workshop/row-redraw/apply', {
      method: 'POST',
      body: JSON.stringify({
        packId: pack.id,
        variantId: variant.id,
        row: def.row,
        rowCode: def.code,
        imageDataUrl,
      }),
    });
    const countText = res.updatedFrames ? `（共 ${res.updatedFrames} 帧）` : '';
    msgEl.textContent = `已替换该行动作${countText}`;
    $('bench-status').textContent = `该行已替换${countText}`;
    await syncState();
    loadBenchVariant();
  } catch (err) {
    msgEl.textContent = err.message;
  }
}

// ── 4. 设置 ──────────────────────────────────────────────────────────────

function renderSettings() {
  const s = state.settings;
  document.querySelectorAll('#seg-temperament .seg-btn').forEach((b) => {
    b.classList.toggle('is-active', b.dataset.temp === (s.temperament || 'daily'));
  });
  const ms = Number(s.mainScale ?? 0.85);
  const ss = Number(s.subagentScale ?? 0.75);
  $('rng-main-scale').value = String(ms);
  $('val-main-scale').textContent = `${Math.round(ms * 100)}%`;
  $('rng-sub-scale').value = String(ss);
  $('val-sub-scale').textContent = `${Math.round(ss * 100)}%`;

  $('chk-roam').checked = s.roam !== 'off';
  $('chk-sound').checked = Boolean(s.soundOn);
  $('chk-speech').checked = s.showSpeechBubble !== false;
  $('chk-status-pill').checked = s.showStatusPill !== false;
  $('chk-telemetry').checked = s.showTelemetryBar !== false;
  const subHudOn = s.showSubagentHud !== false;
  $('chk-sub-hud').checked = subHudOn;
  $('sub-hud-children').hidden = !subHudOn;
  $('chk-sub-name').checked = s.showSubagentName !== false;
  $('chk-sub-progress').checked = s.showSubagentProgress !== false;
  $('chk-sub-bar').checked = s.showSubagentBar !== false;
  $('chk-click-lock').checked = Boolean(s.clickThroughLocked);
  const gateMode = (!s.safetyGateEnabled || (!s.interceptAllCommands && !s.interceptRiskyOnly))
    ? 'off'
    : (s.interceptAllCommands ? 'all' : 'risky');
  document.querySelectorAll('#seg-safety-gate .seg-btn').forEach((b) => {
    b.classList.toggle('is-active', b.dataset.gate === gateMode);
  });
  $('chk-tray-hidden').checked = Boolean(s.trayHidden);
}

async function patchSettings(patch) {
  await api('/api/settings', { method: 'POST', body: JSON.stringify(patch) });
  await syncState();
}

// ── 事件绑定与初始化 ─────────────────────────────────────────────────────

function bindDropTarget(el, onFiles) {
  el.ondragover = (e) => {
    e.preventDefault();
    el.classList.add('is-dragover');
  };
  el.ondragleave = () => el.classList.remove('is-dragover');
  el.ondrop = (e) => {
    e.preventDefault();
    el.classList.remove('is-dragover');
    onFiles(e.dataTransfer?.files);
  };
}

function bindEvents() {
  document.querySelectorAll('[data-tab]').forEach((b) => {
    b.addEventListener('click', () => switchTab(b.dataset.tab));
  });
  $('btn-toggle-pet').onclick = () => patchSettings({ petHidden: !state.settings.petHidden });

  // 第 1 步：照片与名字 + 折叠方向/分面
  $('sel-target-pack').onchange = () => {
    $('sel-target-pack').dataset.userPicked = '1';
    updatePackNameVisibility();
  };
  $('inp-cat-name').oninput = () => syncPromptBox(true);

  document.querySelectorAll('[data-import-mode]').forEach((b) => {
    b.addEventListener('click', () => switchImportMode(b.dataset.importMode));
  });

  const dz = $('smart-dropzone');
  dz.onclick = () => $('inp-smart-files').click();
  dz.onkeydown = (e) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      $('inp-smart-files').click();
    }
  };
  bindDropTarget(dz, (files) => addSmartFiles(files));

  $('inp-smart-files').onchange = (e) => {
    addSmartFiles(e.target.files);
    e.target.value = '';
  };
  $('btn-smart-clear').onclick = () => {
    state.smartFiles = [];
    state.smartAnalysis = null;
    state.cartoonSession = null;
    resetFineBatchState();
    $('cartoon-preview-box').hidden = true;
    renderSmartItems();
    renderSmartViews();
    updateStylePhotoCardThumb();
    updateSynthesizeButton();
    renderFineBatchUI();
    updateRelayCopyByStyle();
    setStatus('');
    setCartoonStatus('');
  };
  $('btn-smart-flip-side').onclick = () => {
    state.smartFlipSide = !state.smartFlipSide;
    $('btn-smart-flip-side').classList.toggle('is-active', state.smartFlipSide);
    runSmartAnalyze();
  };

  // 7 面分面上传
  $('inp-facet-files').onchange = (e) => {
    addFacetFiles(state.activeFacetTarget, e.target.files);
    e.target.value = '';
  };
  $('btn-facet-clear').onclick = () => {
    for (const r of ROLE_OPTIONS) state.facets[r.key] = [];
    renderFacetedGrid();
    updateStylePhotoCardThumb();
    updateSynthesizeButton();
  };

  // 第 2 步：选样子
  document.querySelectorAll('[data-create-style]').forEach((card) => {
    card.onclick = () => switchCreateStyle(card.dataset.createStyle);
  });
  $('chk-photo-asymmetric').onchange = (e) => setAsymmetric(e.target.checked);
  $('chk-asymmetric').onchange = (e) => setAsymmetric(e.target.checked);
  $('btn-synthesize').onclick = runSynthesize;

  // 第 3 步：直出 / 外部接力 / 更多设置 / 预览上桌
  $('sel-direct-provider').onchange = () => persistApiControls('create');
  $('inp-direct-key').oninput = () => persistApiControls('create');
  $('inp-direct-base-url').oninput = () => persistApiControls('create');
  $('inp-direct-model').oninput = () => persistApiControls('create');
  $('btn-cartoon-generate').onclick = () => runCartoonGenerate();

  $('btn-relay-prepare').onclick = runPrepareCartoonBundle;
  $('btn-relay-open-app').onclick = () => {
    openExternalClientApp(state.selectedClientId, (msg) => {
      $('relay-prepare-msg').textContent = msg;
      $('relay-prepare-msg').className = 'relay-state is-error';
    });
  };

  const relayDrop = $('relay-import-drop');
  relayDrop.onclick = () => $('inp-relay-import').click();
  relayDrop.onkeydown = (e) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      $('inp-relay-import').click();
    }
  };
  bindDropTarget(relayDrop, (files) => {
    const first = Array.from(files || []).find((f) => f.type.startsWith('image/'));
    if (first) importCartoonResultFile(first);
  });
  $('inp-relay-import').onchange = (e) => {
    const f = e.target.files?.[0];
    e.target.value = '';
    if (f) importCartoonResultFile(f);
  };

  // 第 2 步自定义风格面板（上传风格图 / 选已有猫咪 / 文字画风 / 快捷画风词）
  $('btn-pick-custom-style').onclick = () => $('inp-custom-style').click();
  $('inp-custom-style').onchange = async (e) => {
    const f = e.target.files?.[0];
    e.target.value = '';
    if (!f) return;
    state.customStyleDataUrl = await readFileAsDataURL(f);
    state.customStyleName = (f.name || '自定义风格图').replace(/\.[^.]+$/, '').slice(0, 18);
    state.customStyleVariantKey = '';
    if ($('sel-custom-variant')) $('sel-custom-variant').value = '';
    updateCustomStyleControls();
    syncPromptBox(true);
  };
  $('sel-custom-variant').onchange = (e) => {
    state.customStyleVariantKey = e.target.value || '';
    if (state.customStyleVariantKey) {
      state.customStyleDataUrl = '';
      state.customStyleName = '';
    }
    updateCustomStyleControls();
    syncPromptBox(true);
  };
  $('btn-clear-custom-style').onclick = () => {
    state.customStyleDataUrl = '';
    state.customStyleName = '';
    state.customStyleVariantKey = '';
    if ($('sel-custom-variant')) $('sel-custom-variant').value = '';
    updateCustomStyleControls();
    syncPromptBox(true);
  };
  $('inp-custom-style-text').oninput = (e) => {
    state.customStyleText = e.target.value || '';
    updateCustomStyleControls();
    syncPromptBox(true);
  };
  document.querySelectorAll('#style-preset-chips .preset-chip').forEach((chip) => {
    chip.onclick = () => {
      const preset = chip.dataset.stylePreset || '';
      state.customStyleText = state.customStyleText.trim() === preset ? '' : preset;
      $('inp-custom-style-text').value = state.customStyleText;
      updateCustomStyleControls();
      syncPromptBox(true);
    };
  });

  // 更多设置：精细度、特征、指令框

  document.querySelectorAll('#seg-cartoon-mode .seg-btn').forEach((btn) => {
    btn.onclick = () => {
      if (btn.disabled || state.cartoonBusy) return;
      state.cartoonMode = btn.dataset.cartoonMode === 'full' ? 'full' : 'fast';
      document.querySelectorAll('#seg-cartoon-mode .seg-btn').forEach((b) => {
        b.classList.toggle('is-active', b.dataset.cartoonMode === state.cartoonMode);
      });
      renderFineBatchUI();
      updateRelayCopyByStyle();
      syncPromptBox(true);
    };
  });

  $('inp-cartoon-trait').oninput = () => syncPromptBox(true);
  $('btn-fill-trait-tpl').onclick = () => {
    const inp = $('inp-cartoon-trait');
    inp.value = DETAIL_TRAIT_TEMPLATE;
    inp.focus();
    syncPromptBox(true);
  };
  $('txt-cartoon-prompt').oninput = () => {
    state.promptManuallyEdited = true;
    $('btn-reset-prompt').hidden = false;
  };
  $('btn-reset-prompt').onclick = () => syncPromptBox(true);
  $('btn-copy-prompt').onclick = async () => {
    const ok = await copyTextSafe($('txt-cartoon-prompt').value);
    if (ok) setCartoonStatus('已复制绘画指令', 'ok');
  };

  $('btn-cartoon-commit').onclick = runCartoonCommit;
  $('btn-cartoon-retry').onclick = () => {
    const client = getClientById(state.selectedClientId);
    if (isDirectClient(client)) {
      runCartoonGenerate({ forceRestart: true });
    } else if (state.cartoonMode === 'full') {
      $('relay-import-msg').textContent = `可点上方胶囊选组重新打包，或拖入第 ${state.activeBatchIndex} 组新图替换`;
      $('relay-import-drop').focus();
    } else {
      state.cartoonSession = null;
      $('cartoon-preview-box').hidden = true;
      $('relay-import-msg').textContent = '可修改特征后重新打包，或直接拖入新画好的图';
      $('relay-import-drop').focus();
    }
  };

  // 全局粘贴分流（添加页猫照 / 外部接力第 3 格回传图 / 动作帧单行接力回传图）
  window.addEventListener('paste', (e) => {
    const files = Array.from(e.clipboardData?.files || []).filter((f) => f.type.startsWith('image/'));
    if (!files.length) return;

    if (!$('panel-create').hidden) {
      e.preventDefault();
      const activeEl = document.activeElement;
      const client = getClientById(state.selectedClientId);
      const relayVisible = state.createStyle !== 'photo' && !isDirectClient(client);
      const focusedRelay = activeEl && $('relay-import-drop').contains(activeEl);
      const focusedStep1 = activeEl && $('step-photos').contains(activeEl);

      if (relayVisible && (focusedRelay || (state.bundlePrepared && !focusedStep1))) {
        importCartoonResultFile(files[0]);
      } else if (state.importMode === 'auto') {
        addSmartFiles(files);
      } else {
        addFacetFiles(state.activeFacetTarget, files);
      }
      return;
    }

    if (!$('panel-workbench').hidden && !$('bench-redraw-panel').hidden) {
      const client = getClientById(state.benchClientId);
      if (!isDirectClient(client)) {
        e.preventDefault();
        importRowRedrawResultFile(files[0]);
      }
    }
  });

  // 动作帧工作台 + 重绘这一行
  $('bench-cat-select').onchange = loadBenchVariant;
  $('bench-row-select').onchange = (e) => {
    state.benchRowDefIdx = Number(e.target.value);
    state.benchCol = 0;
    clearRowRedrawPreview();
    renderBenchCells();
    startBenchLoop();
  };
  $('btn-bench-play').onclick = () => {
    state.benchPlaying = !state.benchPlaying;
    $('btn-bench-play').textContent = state.benchPlaying ? '暂停' : '播放';
  };
  document.querySelectorAll('[data-bench-bg]').forEach((b) => {
    b.onclick = () => {
      document.querySelectorAll('[data-bench-bg]').forEach((x) => x.classList.toggle('is-active', x === b));
      $('bench-stage-box').className = `stage-box bg-${b.dataset.benchBg}`;
    };
  });
  $('btn-cell-replace').onclick = () => $('inp-replace-frame').click();
  $('inp-replace-frame').onchange = async (e) => {
    const f = e.target.files?.[0];
    e.target.value = '';
    if (!f) return;
    const dataUrl = await readFileAsDataURL(f);
    await runBenchEdit('replace', { pngBase64: dataUrl });
  };
  document.querySelectorAll('[data-nudge]').forEach((b) => {
    b.onclick = () => {
      const [dx, dy] = b.dataset.nudge.split(',').map(Number);
      runBenchEdit('nudge', { dx, dy });
    };
  });
  $('btn-cell-clear').onclick = () => runBenchEdit('clear');

  $('btn-toggle-row-redraw').onclick = () => {
    const { pack } = getBenchVariant();
    if (!pack || pack.isTemplate) return;
    const panel = $('bench-redraw-panel');
    const opening = panel.hidden;
    panel.hidden = !opening;
    if (opening) {
      state.benchClientId = state.selectedClientId;
      renderBenchClientUI();
      $('inp-row-instruction').focus();
    }
  };
  $('btn-close-row-redraw').onclick = () => {
    $('bench-redraw-panel').hidden = true;
  };

  $('btn-row-ref').onclick = () => $('inp-row-ref').click();
  $('inp-row-ref').onchange = async (e) => {
    const f = e.target.files?.[0];
    e.target.value = '';
    if (!f) return;
    state.rowRefDataUrl = await readFileAsDataURL(f);
    $('img-row-ref').src = state.rowRefDataUrl;
    $('row-ref-chip').hidden = false;
  };
  $('btn-row-ref-clear').onclick = () => {
    state.rowRefDataUrl = '';
    $('img-row-ref').removeAttribute('src');
    $('row-ref-chip').hidden = true;
  };

  $('sel-row-provider').onchange = () => persistApiControls('bench');
  $('inp-row-key').oninput = () => persistApiControls('bench');
  $('btn-row-generate').onclick = runRowRedrawGenerate;
  $('btn-row-apply').onclick = runRowRedrawApplySession;
  $('btn-row-retry').onclick = runRowRedrawGenerate;

  $('btn-row-prepare').onclick = runRowPrepareBundle;
  $('btn-row-open-app').onclick = () => {
    openExternalClientApp(state.benchClientId, (msg) => {
      $('row-prepare-msg').textContent = msg;
      $('row-prepare-msg').className = 'relay-state is-error';
    });
  };

  const rowDrop = $('row-import-drop');
  rowDrop.onclick = () => $('inp-row-import').click();
  rowDrop.onkeydown = (e) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      $('inp-row-import').click();
    }
  };
  bindDropTarget(rowDrop, (files) => {
    const first = Array.from(files || []).find((f) => f.type.startsWith('image/'));
    if (first) importRowRedrawResultFile(first);
  });
  $('inp-row-import').onchange = (e) => {
    const f = e.target.files?.[0];
    e.target.value = '';
    if (f) importRowRedrawResultFile(f);
  };

  // 设置页全部控件
  document.querySelectorAll('#seg-temperament .seg-btn').forEach((b) => {
    b.onclick = () => patchSettings({ temperament: b.dataset.temp });
  });
  $('rng-main-scale').oninput = (e) => {
    $('val-main-scale').textContent = `${Math.round(Number(e.target.value) * 100)}%`;
  };
  $('rng-main-scale').onchange = (e) => patchSettings({ mainScale: Number(e.target.value) });
  $('rng-sub-scale').oninput = (e) => {
    $('val-sub-scale').textContent = `${Math.round(Number(e.target.value) * 100)}%`;
  };
  $('rng-sub-scale').onchange = (e) => patchSettings({ subagentScale: Number(e.target.value) });
  $('chk-roam').onchange = (e) => patchSettings({ roam: e.target.checked ? 'free' : 'off' });
  $('chk-sound').onchange = (e) => patchSettings({ soundOn: e.target.checked });
  $('chk-speech').onchange = (e) => patchSettings({ showSpeechBubble: e.target.checked });
  $('chk-status-pill').onchange = (e) => patchSettings({ showStatusPill: e.target.checked });
  $('chk-telemetry').onchange = (e) => patchSettings({ showTelemetryBar: e.target.checked });
  $('chk-sub-hud').onchange = (e) => {
    const on = e.target.checked;
    const patch = { showSubagentHud: on };
    if (on && state.settings.showSubagentName === false && state.settings.showSubagentProgress === false && state.settings.showSubagentBar === false) {
      patch.showSubagentName = true;
      patch.showSubagentProgress = true;
      patch.showSubagentBar = true;
    }
    patchSettings(patch);
  };
  const patchSubField = (field, checked) => {
    const nextName = field === 'showSubagentName' ? checked : $('chk-sub-name').checked;
    const nextProgress = field === 'showSubagentProgress' ? checked : $('chk-sub-progress').checked;
    const nextBar = field === 'showSubagentBar' ? checked : $('chk-sub-bar').checked;
    const patch = { [field]: checked };
    if (!nextName && !nextProgress && !nextBar) patch.showSubagentHud = false;
    patchSettings(patch);
  };
  $('chk-sub-name').onchange = (e) => patchSubField('showSubagentName', e.target.checked);
  $('chk-sub-progress').onchange = (e) => patchSubField('showSubagentProgress', e.target.checked);
  $('chk-sub-bar').onchange = (e) => patchSubField('showSubagentBar', e.target.checked);
  $('chk-click-lock').onchange = (e) => patchSettings({ clickThroughLocked: e.target.checked });
  document.querySelectorAll('#seg-safety-gate .seg-btn').forEach((b) => {
    b.onclick = () => {
      const mode = b.dataset.gate;
      if (mode === 'all') patchSettings({ safetyGateEnabled: true, interceptAllCommands: true, interceptRiskyOnly: true });
      else if (mode === 'risky') patchSettings({ safetyGateEnabled: true, interceptAllCommands: false, interceptRiskyOnly: true });
      else patchSettings({ safetyGateEnabled: false, interceptAllCommands: false, interceptRiskyOnly: false });
    };
  });
  $('chk-tray-hidden').onchange = (e) => patchSettings({ trayHidden: e.target.checked });
  $('btn-reload-packs').onclick = async () => {
    await api('/api/packs/reload', { method: 'POST', body: '{}' });
    await syncState({ forceGallery: true });
  };
  $('btn-open-packs-dir').onclick = () => api('/api/packs/open-dir', { method: 'POST', body: '{}' });
  $('btn-reset-pos').onclick = () => api('/api/reset-position', { method: 'POST' });
  $('btn-test-subs').onclick = () => api('/api/subagents/test', { method: 'POST' });
  $('btn-clear-subs').onclick = () => api('/api/subagents/clear', { method: 'POST' });

  document.addEventListener('click', (e) => {
    if (state.movePopoverEl && !state.movePopoverEl.contains(e.target)) closeMovePopover();
  });
  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') closeMovePopover();
  });
  window.addEventListener('scroll', (e) => {
    if (state.movePopoverEl && state.movePopoverEl.contains(e.target)) return;
    closeMovePopover();
  }, true);
}

initAppearance();
initLocalApiControls();
renderFacetedGrid();
renderCreateClientUI();
renderBenchClientUI();
syncPromptBox(true);
bindEvents();
const initHash = location.hash.replace(/^#/, '');
if (['gallery', 'create', 'workbench', 'settings'].includes(initHash)) switchTab(initHash);
loadCapabilities();
syncState();
setInterval(syncState, 5000);
