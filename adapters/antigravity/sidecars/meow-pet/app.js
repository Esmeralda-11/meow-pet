// MeowPet Antigravity 侧栏控制脚本（经典 IIFE，兼容 SafeContentFrame 且自动适配宿主深浅色）
(function () {
  'use strict';

  const state = {
    online: false,
    busy: false,
    syncSeq: 0,
    bridgePort: 17920,
    settings: {
      packId: 'dahei',
      variantId: 'dahei',
      petHidden: false,
      roam: 'free',
      mainScale: 1,
      clickThroughLocked: false,
      showSpeechBubble: true,
      showStatusPill: true,
      showTelemetryBar: true,
      showSubagentHud: true,
      safetyGateEnabled: true
    },
    packs: [],
    pendingApprovals: []
  };

  const $ = (id) => document.getElementById(id);

  // ── 1. 宿主深浅色主题自动同步（支持 Antigravity 黑色/浅色主题与浏览器独立预览） ──

  function parseColorLuminance(raw) {
    const s = String(raw || '').trim();
    if (!s) return null;
    let r, g, b;
    const hex = s.match(/^#([0-9a-f]{3}|[0-9a-f]{6})$/i);
    if (hex) {
      const h = hex[1].length === 3
        ? hex[1].split('').map((c) => c + c).join('')
        : hex[1];
      r = parseInt(h.slice(0, 2), 16);
      g = parseInt(h.slice(2, 4), 16);
      b = parseInt(h.slice(4, 6), 16);
    } else {
      const rgb = s.match(/rgba?\(\s*([\d.]+)\s*,\s*([\d.]+)\s*,\s*([\d.]+)/i);
      if (!rgb) return null;
      r = Number(rgb[1]);
      g = Number(rgb[2]);
      b = Number(rgb[3]);
    }
    return (0.2126 * r + 0.7152 * g + 0.0722 * b) / 255;
  }

  function applyThemeFromHost(explicitPolarity) {
    if (explicitPolarity === 'dark' || explicitPolarity === 'light') {
      document.documentElement.dataset.theme = explicitPolarity;
      return;
    }
    const cs = getComputedStyle(document.documentElement);
    const bgRaw = cs.getPropertyValue('--background').trim() || getComputedStyle(document.body).backgroundColor;
    const lum = parseColorLuminance(bgRaw);
    if (lum !== null) {
      document.documentElement.dataset.theme = lum < 0.45 ? 'dark' : 'light';
      return;
    }
    const sysDark = Boolean(window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches);
    document.documentElement.dataset.theme = sysDark ? 'dark' : 'light';
  }

  window.addEventListener('message', (event) => {
    const msg = event && event.data;
    if (!msg || typeof msg !== 'object') return;
    const body = (msg.payload && typeof msg.payload === 'object') ? msg.payload : msg;
    const isTheme = msg.type === 'theme-change' || msg.type === 'ag-sidecar-theme' || ('cssVariables' in body);
    if (!isTheme) return;

    const vars = body.cssVariables;
    if (vars && typeof vars === 'object') {
      for (const [k, v] of Object.entries(vars)) {
        if (k.startsWith('--') && v != null) {
          document.documentElement.style.setProperty(k, String(v));
        }
      }
    }
    const hint = String(body.themeType || body.theme || msg.themeType || '').toLowerCase();
    if (hint.includes('dark')) applyThemeFromHost('dark');
    else if (hint.includes('light')) applyThemeFromHost('light');
    else requestAnimationFrame(() => applyThemeFromHost());
  });

  if (window.matchMedia) {
    try {
      window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => applyThemeFromHost());
    } catch { /* ignore */ }
  }
  applyThemeFromHost();
  setTimeout(() => applyThemeFromHost(), 80);

  // ── 2. 侧栏鉴权请求封装（优先使用 window.sidecar.fetch 携带 X-Sidecar-Token） ──

  function showNotice(msg) {
    const el = $('toast');
    if (el) el.textContent = msg || '';
  }

  async function requestSidecar(urlPath, method = 'GET', body = null) {
    const fetcher = (window.sidecar && typeof window.sidecar.fetch === 'function')
      ? window.sidecar.fetch
      : window.fetch.bind(window);
    const headers = { Accept: 'application/json' };
    if (body !== null) headers['Content-Type'] = 'application/json';
    const res = await fetcher(urlPath, {
      method,
      headers,
      body: body !== null ? JSON.stringify(body) : undefined
    });
    const data = await res.json().catch(() => ({ ok: false, error: `HTTP ${res.status}` }));
    if (!res.ok || data?.ok === false) {
      throw new Error(data?.error || `请求失败（HTTP ${res.status}）`);
    }
    return data;
  }

  // ── 3. 状态渲染与实时同步 ────────────────────────────────────────────────

  function render() {
    const s = state.settings;
    $('online-dot').classList.toggle('online', Boolean(state.online));

    const activePack = state.packs.find((p) => p.id === s.packId) || state.packs[0];
    const activeCat = activePack && (activePack.variants || []).find((v) => v.id === s.variantId);
    const catLabel = activeCat ? activeCat.name : '';

    $('status-line').textContent = state.online
      ? (s.petHidden
        ? `已连接 MeowPet.app · ${catLabel || '桌宠'}隐藏休眠中`
        : `已连接 MeowPet.app · ${catLabel || '桌宠'}陪伴中`)
      : '未启动 · 点击「启动」即拉起共享引擎';

    $('btn-power-start').disabled = state.busy || state.online;
    $('btn-power-restart').disabled = state.busy;
    $('btn-power-stop').disabled = state.busy || !state.online;

    const allCats = [];
    for (const pack of state.packs) {
      for (const v of (pack.variants || [])) {
        allCats.push({ pack, v });
      }
    }
    $('cat-count').textContent = allCats.length ? `${allCats.length} 只` : '';

    const grid = $('cat-grid');
    grid.innerHTML = '';
    for (const { pack, v } of allCats) {
      const btn = document.createElement('button');
      btn.type = 'button';
      const selected = s.packId === pack.id && s.variantId === v.id;
      btn.className = `cat-item${selected ? ' is-selected' : ''}`;
      btn.title = `${v.name}（${pack.slotLabel || pack.name || pack.id}）`;

      const img = document.createElement('img');
      const rawUrl = v.thumbUrl || v.assetUrl || '';
      img.src = rawUrl ? `/api/asset?path=${encodeURIComponent(rawUrl)}` : '/logo.png';
      img.alt = v.name;
      img.onerror = () => { img.src = '/logo.png'; };

      const nameEl = document.createElement('span');
      nameEl.textContent = v.name;

      btn.append(img, nameEl);
      btn.onclick = () => switchCat(pack.id, v.id, v.name);
      grid.appendChild(btn);
    }

    $('btn-toggle-hide').textContent = s.petHidden ? '唤醒现身' : '隐藏桌宠';
    $('btn-toggle-hide').classList.toggle('is-on', Boolean(s.petHidden));

    const roamOn = s.roam !== 'off';
    $('btn-toggle-roam').textContent = roamOn ? '自由走动：开' : '自由走动：关';
    $('btn-toggle-roam').classList.toggle('is-on', roamOn);

    $('btn-toggle-lock').textContent = s.clickThroughLocked ? '穿透锁定：开' : '穿透锁定';
    $('btn-toggle-lock').classList.toggle('is-on', Boolean(s.clickThroughLocked));

    const mainHudOn = s.showSpeechBubble !== false || s.showStatusPill !== false || s.showTelemetryBar !== false;
    $('btn-toggle-main-hud').textContent = mainHudOn ? '主宠头顶：开' : '主宠头顶：关';
    $('btn-toggle-main-hud').classList.toggle('is-on', mainHudOn);

    const subHudOn = s.showSubagentHud !== false;
    $('btn-toggle-sub-hud').textContent = subHudOn ? '子代理头顶：开' : '子代理头顶：关';
    $('btn-toggle-sub-hud').classList.toggle('is-on', subHudOn);

    const scale = Number(s.mainScale || 1);
    $('scale-range').value = String(scale);
    $('scale-val').textContent = `${Math.round(scale * 100)}%`;

    const firstApproval = state.pendingApprovals[0];
    $('approval-box').hidden = !firstApproval;
    if (firstApproval) {
      $('approval-box').dataset.id = firstApproval.id || '';
      $('approval-cmd').textContent = firstApproval.command || firstApproval.summary || '待确认敏感命令';
    }
  }

  async function syncState() {
    const seq = ++state.syncSeq;
    try {
      const data = await requestSidecar('/api/state');
      if (seq < state.syncSeq) return;
      state.online = Boolean(data.online);
      if (data.bridgePort) state.bridgePort = data.bridgePort;
      if (data.settings) Object.assign(state.settings, data.settings);
      if (Array.isArray(data.packs) && data.packs.length) state.packs = data.packs;
      state.pendingApprovals = Array.isArray(data.pendingApprovals) ? data.pendingApprovals : [];
      render();
    } catch (err) {
      if (seq >= state.syncSeq) showNotice(err?.message || '暂未连接到侧栏通道');
    }
  }

  async function updateSettings(patch, tip) {
    Object.assign(state.settings, patch);
    render();
    try {
      await requestSidecar('/api/settings', 'POST', patch);
      if (tip) showNotice(tip);
      await syncState();
    } catch (err) {
      showNotice(`同步失败：${err.message}`);
      await syncState();
    }
  }

  async function switchCat(packId, variantId, catName) {
    if (!state.online) {
      await runPower('start', '正在拉起 MeowPet…');
    }
    await updateSettings({ packId, variantId, petHidden: false }, `已切换为「${catName}」`);
  }

  async function runPower(action, tip) {
    if (state.busy) return;
    state.busy = true;
    render();
    showNotice(tip);
    try {
      const res = await requestSidecar('/api/power', 'POST', { action });
      if (action === 'stop') showNotice('已关闭共享引擎');
      else showNotice(res.online ? 'MeowPet 共享引擎已上线' : '启动未响应，请检查本机安装');
    } catch (err) {
      showNotice(`控制失败：${err.message}`);
    } finally {
      state.busy = false;
      await syncState();
    }
  }

  // ── 4. 事件绑定 ──────────────────────────────────────────────────────────

  $('btn-power-start').onclick = () => runPower('start', '正在启动 MeowPet…');
  $('btn-power-restart').onclick = () => runPower('restart', '正在重启 MeowPet…');
  $('btn-power-stop').onclick = () => runPower('stop', '正在关闭 MeowPet…');

  $('btn-toggle-hide').onclick = () => updateSettings(
    { petHidden: !state.settings.petHidden },
    state.settings.petHidden ? '已唤醒桌宠现身' : '已进入 0% 耗电隐藏'
  );
  $('btn-toggle-roam').onclick = () => updateSettings(
    { roam: state.settings.roam === 'off' ? 'free' : 'off' },
    state.settings.roam === 'off' ? '已开启自由走动' : '已暂停走动'
  );
  $('btn-toggle-lock').onclick = () => updateSettings(
    { clickThroughLocked: !state.settings.clickThroughLocked },
    state.settings.clickThroughLocked ? '已取消穿透锁定' : '已开启穿透锁定'
  );
  $('btn-reset-pos').onclick = async () => {
    try {
      await requestSidecar('/api/reset-position', 'POST', {});
      showNotice('已回到屏幕右下角');
    } catch (err) {
      showNotice(`归位失败：${err.message}`);
    }
  };

  $('btn-toggle-main-hud').onclick = () => {
    const anyOn = state.settings.showSpeechBubble !== false
      || state.settings.showStatusPill !== false
      || state.settings.showTelemetryBar !== false;
    const next = !anyOn;
    updateSettings(
      { showSpeechBubble: next, showStatusPill: next, showTelemetryBar: next },
      next ? '已显示主宠头顶信息' : '已隐藏主宠头顶信息'
    );
  };
  $('btn-toggle-sub-hud').onclick = () => {
    const next = state.settings.showSubagentHud === false;
    const patch = { showSubagentHud: next };
    if (next) {
      patch.showSubagentName = true;
      patch.showSubagentProgress = true;
      patch.showSubagentBar = true;
    }
    updateSettings(patch, next ? '已显示子代理头顶信息' : '已隐藏子代理头顶信息');
  };

  $('scale-range').oninput = (e) => {
    $('scale-val').textContent = `${Math.round(Number(e.target.value) * 100)}%`;
  };
  $('scale-range').onchange = (e) => updateSettings({ mainScale: Number(e.target.value) }, '已同步主宠尺寸');

  async function handleApproval(decision) {
    const id = $('approval-box').dataset.id;
    if (!id) return;
    try {
      await requestSidecar('/api/approval/respond', 'POST', { id, decision });
      showNotice(decision === 'allow' ? '已允许执行该命令' : '已安全拦截该命令');
    } catch (err) {
      showNotice(`审批提交失败：${err.message}`);
    }
    syncState();
  }
  $('btn-allow').onclick = () => handleApproval('allow');
  $('btn-deny').onclick = () => handleApproval('deny');

  $('btn-open-workshop').onclick = async () => {
    showNotice('正在打开猫咪工坊…');
    try {
      const res = await requestSidecar('/api/open-workshop', 'POST', {});
      showNotice(res.opened ? '已在默认浏览器打开猫咪工坊' : '猫咪工坊已就绪');
      await syncState();
    } catch (err) {
      showNotice(`打开失败：${err.message}`);
    }
  };

  window.addEventListener('focus', () => syncState());
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden) syncState();
  });

  syncState();
  setInterval(() => {
    if (!document.hidden && !state.busy) syncState();
  }, 2500);
})();
