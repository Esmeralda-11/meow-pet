// AI 助手联动、通用接力与一键测试强提醒面板模块（窄依赖：{ fleet, api, ui }）

import { h, normalizeAgentItem, copyTextSafe } from './prompt-kit.js';

const resolveDom = (deps) => deps?.ui?.$ || ((id) => document.getElementById(id));
const UNIVERSAL_IDS = new Set(['universal', 'generic', 'other', 'general']);
const ACTION_LABELS = { connect: '一键接入', repair: '更新位置', disconnect: '断开' };

function isUniversalClientItem(raw, norm) {
  const mode = String(raw?.mode || '').trim().toLowerCase();
  if (UNIVERSAL_IDS.has(norm.id) || mode === 'universal') return true;
  if (/^(universal|generic|other)[-_]/i.test(norm.id)) return true;
  return norm.name.includes('通用接入') || norm.name.includes('其他智能体');
}

function makeCopyActionBtn(ui, text, cls, label, toastMsg) {
  const btn = h('button', {
    type: 'button', className: cls,
    onclick: async () => {
      const ok = await copyTextSafe(text);
      if (ok && ui?.flashButtonLabel) ui.flashButtonLabel(btn, '已复制 ✓', label);
      ui?.showToast?.(ok ? toastMsg : '复制未成功，请重试');
    },
  }, label);
  return btn;
}

export async function triggerTestAttentionPanel(deps = {}, btnEl = null) {
  const $ = resolveDom(deps);
  const { fleet = {}, api, ui } = deps;
  const btn = btnEl || $('btn-test-attention');
  if (btn?.disabled || fleet.testingAttention) return;
  fleet.testingAttention = true;
  if (btn) btn.disabled = true;
  try {
    if (api.testCompanionAttention) await api.testCompanionAttention('amber');
    else await api.postJson('/api/companion/test-attention', { alertLevel: 'amber' });
    ui?.showToast?.('已向伴读主猫发送测试强提醒');
  } catch (err) {
    ui?.showToast?.(err?.message || '发送测试强提醒失败');
  } finally {
    fleet.testingAttention = false;
    if (btn) btn.disabled = false;
  }
}

export async function refreshAgentsStatusPanel(deps = {}) {
  const $ = resolveDom(deps);
  const { fleet = {}, api, ui } = deps;
  if (fleet.agentsLoading) return;
  fleet.agentsLoading = true;
  const listEl = $('agents-list');
  if (!fleet.agentsLoaded && listEl) {
    listEl.innerHTML = '<div class="agent-row"><span class="quiet-note">正在检测本机 AI 客户端状态…</span></div>';
  }
  try {
    const data = await (api.getAgentsStatus ? api.getAgentsStatus() : api.api('/api/agents/status'));
    fleet.agentsLoaded = true;
    fleet.agentUniversalSnippet = String(data.universalSnippet || '').trim();

    const noticeEl = $('agents-app-notice');
    if (noticeEl) {
      const isWinPlatform = String(data.platform || '').toLowerCase() === 'windows' || Boolean(ui?.isWin);
      if (data.inApplications === false) {
        const exeStr = String(data.executablePath || '');
        if (isWinPlatform) {
          noticeEl.textContent = (exeStr.startsWith('\\\\') || exeStr.startsWith('//'))
            ? '当前正从共享网络路径运行，建议复制到本机固定目录（如 D:\\MeowPet）后再接入'
            : '当前正从临时或下载目录运行，建议移到本机固定目录（如 D:\\MeowPet）后再接入';
        } else {
          noticeEl.textContent = '当前正从临时目录运行，建议拖进「应用程序」后再接入';
        }
        noticeEl.hidden = false;
      } else {
        noticeEl.hidden = true;
      }
    }

    renderAgentsListPanel(deps, Array.isArray(data.clients) ? data.clients : []);
  } catch (err) {
    const noticeEl = $('agents-app-notice');
    if (noticeEl) noticeEl.hidden = true;
    if (listEl) {
      listEl.innerHTML = '';
      listEl.appendChild(h('div', { className: 'agent-row' },
        h('span', { className: 'quiet-note' }, err?.message || '暂无法读取本机客户端接入状态')
      ));
    }
  } finally {
    fleet.agentsLoading = false;
  }
}

export async function mutateAgentConnectionPanel(deps = {}, action, clientId, name, force = false) {
  const { api, ui } = deps;
  try {
    if (action === 'connect') {
      if (api.connectAgent) await api.connectAgent(clientId, force);
      else await api.postJson('/api/agents/connect', { client: clientId, force: Boolean(force) });
    } else if (api.disconnectAgent) {
      await api.disconnectAgent(clientId);
    } else {
      await api.postJson('/api/agents/disconnect', { client: clientId, force: false });
    }
    ui?.showToast?.(action === 'connect' ? `已接入 ${name}` : `已断开 ${name}`);
    await refreshAgentsStatusPanel(deps);
  } catch (err) {
    const isMagpieConflict = action === 'connect' && !force && (
      err?.status === 409 || String(err?.code || '').toUpperCase() === 'MAGPIE_MANAGED'
    );
    if (isMagpieConflict) {
      const conflictMsg = err?.rawError || err?.message || `检测到 ${name} 当前由 Magpie 统一接管，已拦截双写`;
      ui?.showToast?.(conflictMsg);
      if (typeof ui?.openDialog === 'function') {
        const yes = await ui.openDialog({
          title: `仍要直接写入 ${name} 配置？`,
          message: `${conflictMsg}。建议复制配置片段至 Magpie 注册，确定仍要强制直接写入吗？`,
          okText: '仍要写入',
        });
        if (yes) await mutateAgentConnectionPanel(deps, 'connect', clientId, name, true);
      }
      return;
    }
    ui?.showToast?.(err?.message || '操作失败');
  }
}

function renderClientRow(deps, norm, companionRule) {
  const { ui } = deps;
  const { id, name, isGuide, connected, pathDrift, managedByMagpie, snippet, subNote, badge } = norm;

  const actions = h('div', { className: 'agent-actions' });
  if (isGuide) {
    if (snippet) actions.appendChild(makeCopyActionBtn(ui, snippet, 'btn btn-xs', '复制接力指令', `已复制 ${name} 接力指令`));
  } else if (managedByMagpie && !connected) {
    if (snippet) actions.appendChild(makeCopyActionBtn(ui, snippet, 'btn btn-xs', '复制配置片段', `已复制 ${name} 配置片段`));
    if (companionRule) actions.appendChild(makeCopyActionBtn(ui, companionRule, 'btn btn-ghost btn-xs', '复制伴读规则', `已复制 ${name} 伴读规则`));
    actions.appendChild(h('button', {
      type: 'button', className: 'link-btn',
      onclick: async () => {
        const yes = typeof ui?.openDialog === 'function'
          ? await ui.openDialog({
            title: `仍要直接写入 ${name} 配置？`,
            message: `检测到 ${name} 当前由 Magpie 统一托管，直接写入可能与托管配置重叠。确定仍要强制写入吗？`,
            okText: '仍要写入',
          })
          : true;
        if (yes) await mutateAgentConnectionPanel(deps, 'connect', id, name, true);
      },
    }, '仍要写入'));
  } else {
    const mkMutBtn = (act, cls, lbl) => h('button', {
      type: 'button', className: cls, onclick: () => mutateAgentConnectionPanel(deps, act, id, name, false),
    }, lbl);
    if (!connected) actions.appendChild(mkMutBtn('connect', 'btn btn-primary btn-xs', ACTION_LABELS.connect));
    else if (pathDrift) actions.append(mkMutBtn('connect', 'btn btn-primary btn-xs', ACTION_LABELS.repair), mkMutBtn('disconnect', 'btn btn-xs', ACTION_LABELS.disconnect));
    else actions.appendChild(mkMutBtn('disconnect', 'btn btn-xs', ACTION_LABELS.disconnect));
    if (snippet) actions.appendChild(makeCopyActionBtn(ui, snippet, 'btn btn-ghost btn-xs', '复制片段', `已复制 ${name} 配置片段`));
    if (companionRule) actions.appendChild(makeCopyActionBtn(ui, companionRule, 'btn btn-ghost btn-xs', '复制伴读规则', `已复制 ${name} 伴读规则`));
  }

  const badgeText = (!isGuide && pathDrift) ? '位置已变动' : badge.text;
  return h('div', { className: 'agent-row', 'data-agent-id': id },
    h('div', { className: 'agent-info' },
      h('div', { className: 'agent-title-row' },
        h('span', { className: 'agent-name' }, name),
        !isGuide && h('span', { className: `agent-badge ${badge.cls}` }, badge.dot && h('span', { className: 'badge-dot' }), badgeText)
      ),
      subNote && h('span', { className: 'agent-sub' }, subNote)
    ),
    actions
  );
}

function renderUniversalCardRow(deps, universalRaw = null) {
  const { fleet = {}, ui } = deps;
  const norm = universalRaw ? normalizeAgentItem(universalRaw) : null;
  const title = (universalRaw && universalRaw.name) || '通用接入 / 其他智能体';
  const universalSnippet = String(norm?.snippet || fleet.agentUniversalSnippet || '').trim();
  const detailText = String(
    norm?.subNote
    || '支持本地 MCP 或终端命令的其他智能体可复制接力指令自动接通；纯网页端受浏览器沙盒隔离，无法自动回传对话状态'
  ).trim();

  const actions = h('div', { className: 'agent-actions' });
  if (universalSnippet) {
    actions.appendChild(makeCopyActionBtn(ui, universalSnippet, 'btn btn-xs', '复制接力指令', '已复制通用接力指令'));
  }
  const testBtn = h('button', {
    type: 'button',
    id: 'btn-test-attention',
    className: 'btn btn-xs btn-test-attention',
    disabled: Boolean(fleet.testingAttention),
    onclick: () => triggerTestAttentionPanel(deps, testBtn),
  }, '发一条测试强提醒');
  actions.appendChild(testBtn);

  return h('div', { className: 'agent-row agent-row-universal', 'data-agent-id': norm?.id || 'universal' },
    h('div', { className: 'agent-info' },
      h('div', { className: 'agent-title-row' }, h('span', { className: 'agent-name' }, title)),
      detailText && h('span', { className: 'agent-sub' }, detailText)
    ),
    actions
  );
}

export function renderAgentsListPanel(deps = {}, rawClients = []) {
  const $ = resolveDom(deps);
  const listEl = $('agents-list');
  if (!listEl) return;
  listEl.innerHTML = '';

  const clients = Array.isArray(rawClients) ? rawClients : [];
  let universalRaw = null;
  const clientRows = [];

  for (const raw of clients) {
    if (!raw || typeof raw !== 'object') continue;
    const norm = normalizeAgentItem(raw);
    if (isUniversalClientItem(raw, norm)) {
      universalRaw = raw;
      continue;
    }
    clientRows.push(renderClientRow(deps, norm, String(raw.companionRule || '').trim()));
  }

  if (clientRows.length === 0 && !universalRaw) {
    listEl.appendChild(h('div', { className: 'agent-row' },
      h('span', { className: 'quiet-note' }, '暂未检测到可联动客户端，请点右上角刷新重试')
    ));
  } else {
    clientRows.forEach((row) => listEl.appendChild(row));
  }

  listEl.appendChild(renderUniversalCardRow(deps, universalRaw));
  listEl.appendChild(h('div', { className: 'agent-foot-guide' },
    h('button', {
      type: 'button',
      id: 'btn-agents-goto-create',
      className: 'link-btn agents-create-link',
      onclick: () => deps?.onGotoCreate?.(),
    }, '需要用豆包/即梦给猫咪画动作图？前往「制作猫咪」复制生图指令 →')
  ));
}
