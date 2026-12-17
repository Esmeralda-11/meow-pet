// 设置、莫兰迪外观与版本更新面板模块（窄依赖：{ fleet, api, ui }）

const PALETTES = ['sage', 'clay', 'slate', 'pebble'];
const LEGACY_PALETTES = { forest: 'sage', amber: 'clay', ocean: 'slate', graphite: 'pebble' };
const THEMES = ['system', 'light', 'dark'];
const THEME_LABELS = { system: '自动', light: '浅色', dark: '深色' };
const resolveDom = (deps) => deps?.ui?.$ || ((id) => document.getElementById(id));

export function initAppearancePanel(deps = {}) {
  const $ = resolveDom(deps);
  const applyPalette = (rawPal) => {
    const migrated = LEGACY_PALETTES[rawPal] || rawPal;
    const valid = PALETTES.includes(migrated) ? migrated : 'sage';
    document.documentElement.dataset.palette = valid;
    localStorage.setItem('meow-palette', valid);
    document.querySelectorAll('.tint-dot').forEach((b) => b.classList.toggle('is-active', b.dataset.palette === valid));
  };
  applyPalette(localStorage.getItem('meow-palette') || 'sage');
  document.querySelectorAll('.tint-dot').forEach((b) => { b.onclick = () => applyPalette(b.dataset.palette); });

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
    if ($('btn-theme')) $('btn-theme').textContent = THEME_LABELS[cur];
  };
  applyTheme(cur);
  if ($('btn-theme')) $('btn-theme').onclick = () => applyTheme(THEMES[(THEMES.indexOf(cur) + 1) % THEMES.length]);
}

const setSegActive = (segId, attr, val) => {
  document.querySelectorAll(`#${segId} .seg-btn`).forEach((b) => b.classList.toggle('is-active', b.dataset[attr] === String(val)));
};

export function renderSettingsPanel(deps = {}) {
  const $ = resolveDom(deps);
  const s = deps?.fleet?.settings || {};
  const ms = Number(s.mainScale ?? 1.0);
  if ($('rng-main-scale')) $('rng-main-scale').value = String(ms);
  if ($('val-main-scale')) $('val-main-scale').textContent = `${Math.round(ms * 100)}%`;

  setSegActive('seg-temperament', 'temp', s.temperament || 'daily');
  setSegActive('seg-hydration', 'hydration', [60, 90].includes(Number(s.hydrationMinutes)) ? Number(s.hydrationMinutes) : 0);
  const rawBed = s.bedtimeHour;
  const normBed = (rawBed === null || rawBed === undefined || Number(rawBed) < 0) ? '-1' : (Number(rawBed) === 24 ? '0' : String(Number(rawBed)));
  setSegActive('seg-bedtime', 'bedtime', ['22', '23', '0'].includes(normBed) ? normBed : '-1');

  const checks = [
    ['chk-roam', s.roam !== 'off'],
    ['chk-perch-windows', Boolean(s.perchOnWindows)],
    ['chk-power-saver', Number(s.powerSaverFps) === 24],
    ['chk-sound', Boolean(s.soundOn)],
    ['chk-geek-enabled', Boolean(s.geekCompanionEnabled)],
    ['chk-speech', s.showSpeechBubble !== false],
    ['chk-status-pill', s.showStatusPill !== false],
    ['chk-click-lock', Boolean(s.clickThroughLocked)],
  ];
  for (const [id, val] of checks) if ($(id)) $(id).checked = val;
}

export function renderUpdateStatePanel(deps = {}) {
  const $ = resolveDom(deps);
  const { fleet = {} } = deps;
  const upd = fleet.update || {};
  const curVer = String(upd.currentVersion || fleet.version || '2.1.0').trim().replace(/^[vV]/, '') || '2.1.0';
  const latestVer = String(upd.latestVersion || '').trim().replace(/^[vV]/, '');
  const hasNew = Boolean(upd.hasUpdate && latestVer);
  const showAlert = Boolean(hasNew && !upd.dismissed);

  if ($('lbl-app-version')) $('lbl-app-version').textContent = `当前 v${curVer}`;
  if ($('nav-update-dot')) $('nav-update-dot').hidden = !showAlert;

  const banner = $('update-banner');
  if (banner) {
    banner.hidden = !showAlert;
    if (showAlert) {
      if ($('update-banner-title')) $('update-banner-title').textContent = `发现新版本 v${latestVer}`;
      const notesEl = $('update-banner-notes');
      if (notesEl) {
        const notes = String(upd.releaseNotes || '').trim();
        notesEl.textContent = notes;
        notesEl.hidden = !notes;
      }
    }
  }

  const [checkBtn, statusEl] = [$('btn-check-update'), $('lbl-update-status')];
  const isChecking = Boolean(fleet.checkingUpdate || upd.status === 'checking');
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

  let [statusText, statusCls] = ['', 'quiet-note'];
  if (hasNew) {
    if (upd.error) [statusText, statusCls] = [`发现新版本 v${latestVer}（${String(upd.error).trim()}）`, 'quiet-note update-status-err'];
    else {
      statusText = upd.dismissed ? `发现新版本 v${latestVer}（已忽略提醒）` : `发现新版本 v${latestVer}`;
      if (!upd.dismissed) statusCls = 'quiet-note update-status-ok';
    }
  } else if (upd.status === 'up_to_date') [statusText, statusCls] = ['已是最新版本', 'quiet-note update-status-ok'];
  else if (upd.status === 'no_release') statusText = String(upd.error || '暂未发布公开版本').trim();
  else if (upd.status === 'error') [statusText, statusCls] = [String(upd.error || '暂时无法连接更新服务，请稍后重试').trim(), 'quiet-note update-status-err'];

  statusEl.textContent = statusText;
  statusEl.className = statusCls;
  statusEl.hidden = !statusText;
}

async function checkAppUpdatePanel(deps) {
  const { fleet, api } = deps;
  if (fleet.checkingUpdate) return;
  fleet.checkingUpdate = true;
  fleet.nextSyncSeq?.();
  renderUpdateStatePanel(deps);
  try {
    const res = await api.checkUpdate();
    fleet.nextSyncSeq?.();
    if (res?.update && typeof res.update === 'object') fleet.setUpdate(res.update);
  } catch (err) {
    fleet.nextSyncSeq?.();
    const prev = (fleet.update && typeof fleet.update === 'object') ? fleet.update : {};
    const keepHasUpdate = Boolean(prev.hasUpdate && prev.latestVersion);
    fleet.update = {
      ...prev,
      currentVersion: fleet.version || '2.1.0',
      hasUpdate: keepHasUpdate,
      status: keepHasUpdate ? 'available' : 'error',
      error: err?.rawError || err?.message || '暂时无法连接更新服务，请稍后重试',
    };
  } finally {
    fleet.checkingUpdate = false;
    renderUpdateStatePanel(deps);
  }
}

async function openAppUpdateDownloadPanel(deps) {
  const $ = resolveDom(deps);
  const { api, ui } = deps;
  const btn = $('btn-update-download');
  if (btn) btn.disabled = true;
  try {
    const res = await api.openUpdateDownload();
    const targetUrl = String(res?.url || '').trim();
    if (res?.opened === false && targetUrl && typeof window !== 'undefined' && typeof window.open === 'function') {
      window.open(targetUrl, '_blank', 'noopener,noreferrer');
    }
    ui?.showToast?.(/\.zip(\?|$)/i.test(targetUrl) ? '已开始在浏览器下载新版压缩包' : '已在浏览器打开新版下载页面');
  } catch (err) {
    ui?.showToast?.(err.message || '打开下载链接失败');
  } finally {
    if (btn) btn.disabled = false;
  }
}

async function dismissAppUpdatePanel(deps) {
  const $ = resolveDom(deps);
  const { fleet, api, ui } = deps;
  const ver = String(fleet.update?.latestVersion || '').trim();
  const btn = $('btn-update-dismiss');
  if (btn) btn.disabled = true;
  try {
    const res = await api.dismissUpdate(ver ? { version: ver } : {});
    fleet.nextSyncSeq?.();
    if (res?.update && typeof res.update === 'object') fleet.setUpdate(res.update);
    else if (fleet.update) fleet.update = { ...fleet.update, dismissed: true };
    renderUpdateStatePanel(deps);
  } catch (err) {
    ui?.showToast?.(err.message || '操作未成功，请重试');
  } finally {
    if (btn) btn.disabled = false;
  }
}

export function bindSettingsEventsPanel(deps) {
  const $ = resolveDom(deps);
  const { api, ui, onPatchSettings, onRefreshAgents } = deps;

  const foldLab = $('fold-geek-lab');
  if (foldLab) foldLab.addEventListener('toggle', () => { if (foldLab.open) onRefreshAgents?.(); });
  if ($('btn-refresh-agents')) $('btn-refresh-agents').onclick = () => onRefreshAgents?.();
  if ($('rng-main-scale')) {
    $('rng-main-scale').oninput = (e) => { $('val-main-scale').textContent = `${Math.round(Number(e.target.value) * 100)}%`; };
    $('rng-main-scale').onchange = (e) => onPatchSettings?.({ mainScale: Number(e.target.value) });
  }
  document.querySelectorAll('#seg-temperament .seg-btn').forEach((b) => { b.onclick = () => onPatchSettings?.({ temperament: b.dataset.temp }); });
  document.querySelectorAll('#seg-hydration .seg-btn').forEach((b) => { b.onclick = () => onPatchSettings?.({ hydrationMinutes: Number(b.dataset.hydration) }); });
  document.querySelectorAll('#seg-bedtime .seg-btn').forEach((b) => { b.onclick = () => onPatchSettings?.({ bedtimeHour: Number(b.dataset.bedtime) }); });

  if ($('chk-roam')) $('chk-roam').onchange = (e) => onPatchSettings?.({ roam: e.target.checked ? 'free' : 'off' });
  if ($('chk-power-saver')) $('chk-power-saver').onchange = (e) => onPatchSettings?.({ powerSaverFps: e.target.checked ? 24 : 60 });
  if ($('btn-reset-pos')) $('btn-reset-pos').onclick = async () => { await api.resetPosition(); ui?.showToast?.('已把猫咪放回桌面角落'); };
  if ($('btn-open-packs-dir')) $('btn-open-packs-dir').onclick = () => api.openPacksDir();
  if ($('btn-check-update')) $('btn-check-update').onclick = () => checkAppUpdatePanel(deps);
  if ($('btn-update-download')) $('btn-update-download').onclick = () => openAppUpdateDownloadPanel(deps);
  if ($('btn-update-dismiss')) $('btn-update-dismiss').onclick = () => dismissAppUpdatePanel(deps);

  for (const [id, key] of [
    ['chk-perch-windows', 'perchOnWindows'], ['chk-sound', 'soundOn'], ['chk-geek-enabled', 'geekCompanionEnabled'],
    ['chk-speech', 'showSpeechBubble'], ['chk-status-pill', 'showStatusPill'], ['chk-click-lock', 'clickThroughLocked'],
  ]) {
    if ($(id)) $(id).onchange = (e) => onPatchSettings?.({ [key]: e.target.checked });
  }
}
