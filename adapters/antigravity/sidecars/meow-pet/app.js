// 喵宠 Antigravity 侧栏前端控制器

const state = {
  online: false,
  busy: false,
  bridgePort: 17920,
  settings: { packId: 'dahei', variantId: 'dahei', petHidden: false, roam: 'free', mainScale: 1 },
  packs: [],
  pendingApprovals: []
};

const $ = (id) => document.getElementById(id);

function showNotice(msg) {
  $('toast').textContent = msg;
}

async function requestSidecar(urlPath, method = 'GET', body = null) {
  const fetcher = (window.sidecar && typeof window.sidecar.fetch === 'function')
    ? window.sidecar.fetch
    : window.fetch.bind(window);
  const res = await fetcher(urlPath, {
    method,
    headers: { Accept: 'application/json', ...(body ? { 'Content-Type': 'application/json' } : {}) },
    body: body ? JSON.stringify(body) : undefined
  });
  const data = await res.json().catch(() => ({ ok: false, error: `HTTP ${res.status}` }));
  if (!res.ok || data?.ok === false) {
    throw new Error(data?.error || `请求失败（HTTP ${res.status}）`);
  }
  return data;
}

function render() {
  $('online-dot').classList.toggle('online', Boolean(state.online));
  $('status-line').textContent = state.online
    ? (state.settings.petHidden ? '原生引擎在线 · 已进入 0% 耗电隐藏' : '原生引擎在线 · 桌面安静陪伴中')
    : '桌宠未启动 · 点击上方「启动桌宠」即可拉起';

  $('btn-power-start').disabled = state.busy || state.online;
  $('btn-power-restart').disabled = state.busy;
  $('btn-power-stop').disabled = state.busy || !state.online;

  const select = $('cat-select');
  select.innerHTML = '';
  for (const pack of state.packs) {
    for (const v of (pack.variants || [])) {
      const opt = document.createElement('option');
      opt.value = `${pack.id}::${v.id}`;
      opt.textContent = `${v.name}（${pack.slotLabel || pack.name || pack.id}）`;
      select.appendChild(opt);
    }
  }
  select.value = `${state.settings.packId || 'dahei'}::${state.settings.variantId || 'dahei'}`;

  $('btn-toggle-hide').textContent = state.settings.petHidden ? '唤醒现身' : '隐藏休眠';
  $('btn-toggle-roam').textContent = state.settings.roam === 'free' ? '改为定点' : '自由散步';
  const scale = Number(state.settings.mainScale || 1);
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
  try {
    const data = await requestSidecar('/api/state');
    state.online = Boolean(data.online);
    if (data.bridgePort) state.bridgePort = data.bridgePort;
    if (data.settings) Object.assign(state.settings, data.settings);
    if (Array.isArray(data.packs) && data.packs.length) state.packs = data.packs;
    state.pendingApprovals = Array.isArray(data.pendingApprovals) ? data.pendingApprovals : [];
    render();
  } catch (err) {
    showNotice(err?.message || '暂未连接到侧栏本地通道');
  }
}

async function updateSettings(patch, tip) {
  Object.assign(state.settings, patch);
  render();
  try {
    await requestSidecar('/api/settings', 'POST', patch);
    if (tip) showNotice(tip);
  } catch (err) {
    showNotice(`操作失败：${err.message}`);
    await syncState();
  }
}

async function runPower(action, tip) {
  if (state.busy) return;
  state.busy = true;
  render();
  showNotice(tip);
  try {
    const res = await requestSidecar('/api/power', 'POST', { action });
    if (action === 'stop') showNotice('已关闭喵宠进程');
    else showNotice(res.online ? '喵宠已启动并上线' : '启动未响应，请确认本机已安装喵宠');
  } catch (err) {
    showNotice(`启动控制失败：${err.message}`);
  } finally {
    state.busy = false;
    await syncState();
  }
}

$('btn-power-start').onclick = () => runPower('start', '正在启动原生喵宠…');
$('btn-power-restart').onclick = () => runPower('restart', '正在重启喵宠…');
$('btn-power-stop').onclick = () => runPower('stop', '正在关闭喵宠进程…');

$('cat-select').onchange = (e) => {
  const [packId, variantId] = String(e.target.value).split('::');
  updateSettings({ packId, variantId, petHidden: false }, '已切换桌面陪伴猫咪');
};
$('btn-toggle-hide').onclick = () => updateSettings({ petHidden: !state.settings.petHidden }, state.settings.petHidden ? '已唤醒猫咪现身' : '已进入零耗电隐藏');
$('btn-toggle-roam').onclick = () => updateSettings({ roam: state.settings.roam === 'free' ? 'off' : 'free' }, '已更新散步模式');
$('scale-range').oninput = (e) => { $('scale-val').textContent = `${Math.round(Number(e.target.value) * 100)}%`; };
$('scale-range').onchange = (e) => updateSettings({ mainScale: Number(e.target.value) }, '已同步猫咪尺寸');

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
    showNotice(res.opened ? '已在浏览器打开猫咪工坊' : '工坊已就绪');
    await syncState();
  } catch (err) {
    showNotice(`打开工坊失败：${err.message}`);
    window.open(`http://127.0.0.1:${state.bridgePort}/workshop`, '_blank', 'noopener');
  }
};

syncState();
setInterval(() => {
  if (!document.hidden) syncState();
}, 3000);
