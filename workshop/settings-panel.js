// 设置、莫兰迪外观与版本更新无状态纯函数模块

const PALETTES = ['sage', 'clay', 'slate', 'pebble'];
const LEGACY_PALETTES = { forest: 'sage', amber: 'clay', ocean: 'slate', graphite: 'pebble' };
const THEMES = ['system', 'light', 'dark'];
const THEME_LABELS = { system: '自动', light: '浅色', dark: '深色' };

const resolveDom = (ctx) => ctx?.$ || ((id) => document.getElementById(id));

export function initAppearancePanel(ctx) {
  const $ = resolveDom(ctx);
  const applyPalette = (rawPal) => {
    const migrated = LEGACY_PALETTES[rawPal] || rawPal;
    const valid = PALETTES.includes(migrated) ? migrated : 'sage';
    document.documentElement.dataset.palette = valid;
    localStorage.setItem('meow-palette', valid);
    document.querySelectorAll('.tint-dot').forEach((b) => {
      b.classList.toggle('is-active', b.dataset.palette === valid);
    });
  };
  applyPalette(localStorage.getItem('meow-palette') || 'sage');
  document.querySelectorAll('.tint-dot').forEach((b) => {
    b.onclick = () => applyPalette(b.dataset.palette);
  });

  let cur = localStorage.getItem('meow-theme') || 'system';
  const applyTheme = (t) => {
    cur = THEMES.includes(t) ? t : 'system';
    if (cur === 'system') {
      delete document.documentElement.dataset.theme;
      localStorage.removeItem('meow-theme');
    } else {
      document.documentElement.dataset.theme = cur;
      localStorage.setItem('meow-theme', cur);
    }
    const themeBtn = $('btn-theme');
    if (themeBtn) themeBtn.textContent = THEME_LABELS[cur];
  };
  applyTheme(cur);
  const themeBtn = $('btn-theme');
  if (themeBtn) {
    themeBtn.onclick = () => applyTheme(THEMES[(THEMES.indexOf(cur) + 1) % THEMES.length]);
  }
}

function setSegActive(segId, attr, val) {
  document.querySelectorAll(`#${segId} .seg-btn`).forEach((b) => {
    b.classList.toggle('is-active', b.dataset[attr] === String(val));
  });
}

export function renderSettingsPanel(ctx) {
  const $ = resolveDom(ctx);
  const s = ctx?.state?.settings || {};
  const ms = Number(s.mainScale ?? 1.0);
  if ($('rng-main-scale')) $('rng-main-scale').value = String(ms);
  if ($('val-main-scale')) $('val-main-scale').textContent = `${Math.round(ms * 100)}%`;

  setSegActive('seg-temperament', 'temp', s.temperament || 'daily');
  setSegActive(
    'seg-hydration',
    'hydration',
    [60, 90].includes(Number(s.hydrationMinutes)) ? Number(s.hydrationMinutes) : 0
  );
  const rawBed = s.bedtimeHour;
  const normBed = (rawBed === null || rawBed === undefined || Number(rawBed) < 0)
    ? '-1'
    : (Number(rawBed) === 24 ? '0' : String(Number(rawBed)));
  setSegActive('seg-bedtime', 'bedtime', ['22', '23', '0'].includes(normBed) ? normBed : '-1');

  if ($('chk-roam')) $('chk-roam').checked = s.roam !== 'off';
  if ($('chk-perch-windows')) $('chk-perch-windows').checked = Boolean(s.perchOnWindows);
  if ($('chk-power-saver')) $('chk-power-saver').checked = Number(s.powerSaverFps) === 24;
  if ($('chk-sound')) $('chk-sound').checked = Boolean(s.soundOn);
  if ($('chk-geek-enabled')) $('chk-geek-enabled').checked = Boolean(s.geekCompanionEnabled);
  if ($('chk-speech')) $('chk-speech').checked = s.showSpeechBubble !== false;
  if ($('chk-status-pill')) $('chk-status-pill').checked = s.showStatusPill !== false;
  if ($('chk-click-lock')) $('chk-click-lock').checked = Boolean(s.clickThroughLocked);
}

export function renderUpdateStatePanel(ctx) {
  const $ = resolveDom(ctx);
  const { state } = ctx;
  const upd = state.update || {};
  const curVer = String(upd.currentVersion || state.version || '2.0.0').trim().replace(/^[vV]/, '') || '2.0.0';
  const latestVer = String(upd.latestVersion || '').trim().replace(/^[vV]/, '');
  const hasNew = Boolean(upd.hasUpdate && latestVer);
  const showAlert = Boolean(hasNew && !upd.dismissed);

  const verEl = $('lbl-app-version');
  if (verEl) verEl.textContent = `当前 v${curVer}`;

  const navDot = $('nav-update-dot');
  if (navDot) navDot.hidden = !showAlert;

  const banner = $('update-banner');
  if (banner) {
    banner.hidden = !showAlert;
    if (showAlert) {
      const titleEl = $('update-banner-title');
      if (titleEl) titleEl.textContent = `发现新版本 v${latestVer}`;
      const notesEl = $('update-banner-notes');
      if (notesEl) {
        const notes = String(upd.releaseNotes || '').trim();
        notesEl.textContent = notes;
        notesEl.hidden = !notes;
      }
    }
  }

  const checkBtn = $('btn-check-update');
  const statusEl = $('lbl-update-status');
  const isChecking = Boolean(state.checkingUpdate || upd.status === 'checking');
  if (checkBtn) {
    checkBtn.disabled = isChecking;
    checkBtn.textContent = isChecking ? '检查中…' : '检查更新';
  }
  if (!statusEl) return;
  if (isChecking) {
    statusEl.textContent = '检查中…';
    statusEl.className = 'quiet-note';
    statusEl.hidden = false;
    return;
  }

  let statusText = '';
  let statusCls = 'quiet-note';
  if (hasNew) {
    if (upd.error) {
      statusText = `发现新版本 v${latestVer}（${String(upd.error).trim()}）`;
      statusCls = 'quiet-note update-status-err';
    } else {
      statusText = upd.dismissed ? `发现新版本 v${latestVer}（已忽略提醒）` : `发现新版本 v${latestVer}`;
      if (!upd.dismissed) statusCls = 'quiet-note update-status-ok';
    }
  } else if (upd.status === 'up_to_date') {
    statusText = '已是最新版本';
    statusCls = 'quiet-note update-status-ok';
  } else if (upd.status === 'no_release') {
    statusText = String(upd.error || '暂未发布公开版本').trim();
  } else if (upd.status === 'error') {
    statusText = String(upd.error || '暂时无法连接更新服务，请稍后重试').trim();
    statusCls = 'quiet-note update-status-err';
  }
  statusEl.textContent = statusText;
  statusEl.className = statusCls;
  statusEl.hidden = !statusText;
}

export async function checkAppUpdatePanel(ctx) {
  const { state, postJson } = ctx;
  if (state.checkingUpdate) return;
  state.checkingUpdate = true;
  ++state.syncSeq;
  renderUpdateStatePanel(ctx);
  try {
    const res = await postJson('/api/update/check');
    ++state.syncSeq;
    if (res?.update && typeof res.update === 'object') {
      state.update = res.update;
      if (res.update.currentVersion) {
        state.version = String(res.update.currentVersion).trim().replace(/^[vV]/, '') || state.version;
      }
    }
  } catch (err) {
    ++state.syncSeq;
    const prev = (state.update && typeof state.update === 'object') ? state.update : {};
    const keepHasUpdate = Boolean(prev.hasUpdate && prev.latestVersion);
    state.update = {
      ...prev,
      currentVersion: state.version || '2.0.0',
      hasUpdate: keepHasUpdate,
      status: keepHasUpdate ? 'available' : 'error',
      error: err?.rawError || err?.message || '暂时无法连接更新服务，请稍后重试',
    };
  } finally {
    state.checkingUpdate = false;
    renderUpdateStatePanel(ctx);
  }
}

export async function openAppUpdateDownloadPanel(ctx) {
  const $ = resolveDom(ctx);
  const { postJson, showToast } = ctx;
  const btn = $('btn-update-download');
  if (btn) btn.disabled = true;
  try {
    const res = await postJson('/api/update/open');
    const targetUrl = String(res?.url || '').trim();
    if (res?.opened === false && targetUrl && typeof window !== 'undefined' && typeof window.open === 'function') {
      window.open(targetUrl, '_blank', 'noopener,noreferrer');
    }
    showToast(/\.zip(\?|$)/i.test(targetUrl) ? '已开始在浏览器下载新版压缩包' : '已在浏览器打开新版下载页面');
  } catch (err) {
    showToast(err.message || '打开下载链接失败');
  } finally {
    if (btn) btn.disabled = false;
  }
}

export async function dismissAppUpdatePanel(ctx) {
  const $ = resolveDom(ctx);
  const { state, postJson, showToast } = ctx;
  const ver = String(state.update?.latestVersion || '').trim();
  const btn = $('btn-update-dismiss');
  if (btn) btn.disabled = true;
  try {
    const res = await postJson('/api/update/dismiss', ver ? { version: ver } : {});
    ++state.syncSeq;
    if (res?.update && typeof res.update === 'object') state.update = res.update;
    else if (state.update) state.update = { ...state.update, dismissed: true };
    renderUpdateStatePanel(ctx);
  } catch (err) {
    showToast(err.message || '操作未成功，请重试');
  } finally {
    if (btn) btn.disabled = false;
  }
}

export function bindSettingsEventsPanel(ctx) {
  const $ = resolveDom(ctx);
  const { patchSettings, postJson, showToast, refreshAgentsStatus } = ctx;

  const foldLab = $('fold-geek-lab');
  if (foldLab) {
    foldLab.addEventListener('toggle', () => {
      if (foldLab.open) refreshAgentsStatus?.();
    });
  }
  if ($('btn-refresh-agents')) $('btn-refresh-agents').onclick = () => refreshAgentsStatus?.();

  if ($('rng-main-scale')) {
    $('rng-main-scale').oninput = (e) => {
      $('val-main-scale').textContent = `${Math.round(Number(e.target.value) * 100)}%`;
    };
    $('rng-main-scale').onchange = (e) => patchSettings({ mainScale: Number(e.target.value) });
  }
  document.querySelectorAll('#seg-temperament .seg-btn').forEach((b) => {
    b.onclick = () => patchSettings({ temperament: b.dataset.temp });
  });
  document.querySelectorAll('#seg-hydration .seg-btn').forEach((b) => {
    b.onclick = () => patchSettings({ hydrationMinutes: Number(b.dataset.hydration) });
  });
  document.querySelectorAll('#seg-bedtime .seg-btn').forEach((b) => {
    b.onclick = () => patchSettings({ bedtimeHour: Number(b.dataset.bedtime) });
  });

  if ($('chk-roam')) $('chk-roam').onchange = (e) => patchSettings({ roam: e.target.checked ? 'free' : 'off' });
  if ($('chk-power-saver')) $('chk-power-saver').onchange = (e) => patchSettings({ powerSaverFps: e.target.checked ? 24 : 60 });
  if ($('btn-reset-pos')) {
    $('btn-reset-pos').onclick = async () => {
      await postJson('/api/reset-position');
      showToast('已把猫咪放回桌面角落');
    };
  }
  if ($('btn-open-packs-dir')) $('btn-open-packs-dir').onclick = () => postJson('/api/packs/open-dir');
  if ($('btn-check-update')) $('btn-check-update').onclick = () => checkAppUpdatePanel(ctx);
  if ($('btn-update-download')) $('btn-update-download').onclick = () => openAppUpdateDownloadPanel(ctx);
  if ($('btn-update-dismiss')) $('btn-update-dismiss').onclick = () => dismissAppUpdatePanel(ctx);

  const switchPairs = [
    ['chk-perch-windows', 'perchOnWindows'],
    ['chk-sound', 'soundOn'],
    ['chk-geek-enabled', 'geekCompanionEnabled'],
    ['chk-speech', 'showSpeechBubble'],
    ['chk-status-pill', 'showStatusPill'],
    ['chk-click-lock', 'clickThroughLocked'],
  ];
  for (const [id, key] of switchPairs) {
    const el = $(id);
    if (el) el.onchange = (e) => patchSettings({ [key]: e.target.checked });
  }
}

export {
  initAppearancePanel as initAppearance,
  renderSettingsPanel as renderSettings,
  renderUpdateStatePanel as renderUpdateState,
  checkAppUpdatePanel as checkAppUpdate,
  openAppUpdateDownloadPanel as openAppUpdateDownload,
  dismissAppUpdatePanel as dismissAppUpdate,
  bindSettingsEventsPanel as bindSettingsEvents,
};

