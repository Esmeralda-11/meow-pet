// AI 助手联动、通用接力与一键测试强提醒无状态纯函数模块

import { h, normalizeAgentItem, copyTextSafe } from './prompt-kit.js';

const resolveDom = (ctx) => ctx?.$ || ((id) => document.getElementById(id));
const UNIVERSAL_IDS = new Set(['universal', 'generic', 'other', 'general']);

function isUniversalClientItem(raw, norm) {
  const mode = String(raw?.mode || '').trim().toLowerCase();
  if (UNIVERSAL_IDS.has(norm.id) || mode === 'universal') return true;
  if (/^(universal|generic|other)[-_]/i.test(norm.id)) return true;
  return norm.name.includes('通用接入') || norm.name.includes('其他智能体');
}

function makeCopyActionBtn(ctx, text, cls, label, toastMsg) {
  const btn = h('button', {
    type: 'button',
    className: cls,
    onclick: async () => {
      const ok = await copyTextSafe(text);
      if (ok && ctx?.flashButtonLabel) ctx.flashButtonLabel(btn, '已复制 ✓', label);
      ctx?.showToast?.(ok ? toastMsg : '复制未成功，请重试');
    },
  }, label);
  return btn;
}

export async function triggerTestAttentionPanel(ctx = {}, btnEl = null) {
  const $ = resolveDom(ctx);
  const state = ctx.state || {};
  const btn = btnEl || $('btn-test-attention');
  if (btn?.disabled || state.testingAttention) return;
  state.testingAttention = true;
  if (btn) btn.disabled = true;
  try {
    await ctx.postJson('/api/companion/test-attention', { alertLevel: 'amber' });
    ctx.showToast?.('已向伴读主猫发送测试强提醒');
  } catch (err) {
    ctx.showToast?.(err?.message || '发送测试强提醒失败');
  } finally {
    state.testingAttention = false;
    if (btn) btn.disabled = false;
  }
}

export async function refreshAgentsStatusPanel(ctx = {}) {
  const $ = resolveDom(ctx);
  const state = ctx.state || {};
  if (state.agentsLoading) return;
  state.agentsLoading = true;
  const listEl = $('agents-list');
  if (!state.agentsLoaded && listEl) {
    listEl.innerHTML = '<div class="agent-row"><span class="quiet-note">正在检测本机 AI 客户端状态…</span></div>';
  }
  try {
    const data = await ctx.api('/api/agents/status');
    state.agentsLoaded = true;
    state.agentUniversalSnippet = String(
      data.universalSnippet || data.relayPrompt || data.selfConfigPrompt || ''
    ).trim();
    state.agentHonestBoundary = String(data.honestBoundary || '').trim();

    const noticeEl = $('agents-app-notice');
    if (noticeEl) {
      const isWinPlatform = String(data.platform || '').toLowerCase() === 'windows' || Boolean(ctx.isWin);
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

    const rawItems = Array.isArray(data.items)
      ? data.items
      : (Array.isArray(data.clients) ? data.clients : (Array.isArray(data.agents) ? data.agents : []));
    renderAgentsListPanel(ctx, rawItems);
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
    state.agentsLoading = false;
  }
}

export async function mutateAgentConnectionPanel(ctx = {}, action, id, name, force = false) {
  const { postJson, showToast, openDialog } = ctx;
  try {
    await postJson(`/api/agents/${action}`, {
      id,
      agentId: id,
      client: id,
      clientId: id,
      ...(action === 'connect' ? { force: Boolean(force) } : {}),
    });
    showToast?.(action === 'connect' ? `已接入 ${name}` : `已断开 ${name}`);
    await refreshAgentsStatusPanel(ctx);
  } catch (err) {
    const isMagpieConflict = action === 'connect' && !force && (
      err?.status === 409 || String(err?.code || '').toUpperCase() === 'MAGPIE_MANAGED'
    );
    if (isMagpieConflict) {
      const conflictMsg = err?.rawError || err?.message || `检测到 ${name} 当前由 Magpie 统一接管，已拦截双写`;
      showToast?.(conflictMsg);
      if (typeof openDialog === 'function') {
        const yes = await openDialog({
          title: `仍要直接写入 ${name} 配置？`,
          message: `${conflictMsg}。建议复制配置片段至 Magpie 注册，确定仍要强制直接写入吗？`,
          okText: '仍要写入',
        });
        if (yes) await mutateAgentConnectionPanel(ctx, 'connect', id, name, true);
      }
      return;
    }
    showToast?.(err?.message || '操作失败');
  }
}

function renderClientRow(ctx, raw, norm) {
  const { openDialog } = ctx;
  const { id, name, isGuide, connected, pathDrift, managedByMagpie, snippet, subNote, badge } = norm;
  const rawMode = String(raw?.mode || '').trim().toLowerCase();
  const isRelayOnly = isGuide || rawMode === 'relay';
  const relayPrompt = String(
    raw?.relayPrompt || raw?.selfConfigPrompt || (isRelayOnly ? snippet : '') || ''
  ).trim();
  const companionRule = String(raw?.companionRule || '').trim();
  const honestBoundary = String(raw?.honestBoundary || raw?.boundaryNote || '').trim();

  const actions = h('div', { className: 'agent-actions' });
  if (isRelayOnly) {
    if (relayPrompt) {
      actions.appendChild(makeCopyActionBtn(ctx, relayPrompt, 'btn btn-xs', '复制接力指令', `已复制 ${name} 接力指令`));
    }
  } else if (managedByMagpie && !connected) {
    if (snippet) {
      actions.appendChild(makeCopyActionBtn(ctx, snippet, 'btn btn-xs', '复制配置片段', `已复制 ${name} 配置片段`));
    }
    if (companionRule) {
      actions.appendChild(makeCopyActionBtn(ctx, companionRule, 'btn btn-ghost btn-xs', '复制伴读规则', `已复制 ${name} 伴读规则`));
    }
    actions.appendChild(h('button', {
      type: 'button',
      className: 'link-btn',
      onclick: async () => {
        const yes = typeof openDialog === 'function'
          ? await openDialog({
            title: `仍要直接写入 ${name} 配置？`,
            message: `检测到 ${name} 当前由 Magpie 统一托管，直接写入可能与托管配置重叠。确定仍要强制写入吗？`,
            okText: '仍要写入',
          })
          : true;
        if (yes) await mutateAgentConnectionPanel(ctx, 'connect', id, name, true);
      },
    }, '仍要写入'));
  } else {
    const labels = ctx.agentActionLabels || { connect: '一键接入', repair: '更新位置', disconnect: '断开' };
    if (!connected) {
      actions.appendChild(h('button', {
        type: 'button',
        className: 'btn btn-primary btn-xs',
        onclick: () => mutateAgentConnectionPanel(ctx, 'connect', id, name, false),
      }, labels.connect));
    } else if (pathDrift) {
      actions.append(
        h('button', {
          type: 'button',
          className: 'btn btn-primary btn-xs',
          onclick: () => mutateAgentConnectionPanel(ctx, 'connect', id, name, false),
        }, labels.repair),
        h('button', {
          type: 'button',
          className: 'btn btn-xs',
          onclick: () => mutateAgentConnectionPanel(ctx, 'disconnect', id, name, false),
        }, labels.disconnect)
      );
    } else {
      actions.appendChild(h('button', {
        type: 'button',
        className: 'btn btn-xs',
        onclick: () => mutateAgentConnectionPanel(ctx, 'disconnect', id, name, false),
      }, labels.disconnect));
    }
    if (snippet) {
      actions.appendChild(makeCopyActionBtn(ctx, snippet, 'btn btn-ghost btn-xs', '复制片段', `已复制 ${name} 配置片段`));
    }
    if (companionRule) {
      actions.appendChild(makeCopyActionBtn(ctx, companionRule, 'btn btn-ghost btn-xs', '复制伴读规则', `已复制 ${name} 伴读规则`));
    }
    if (relayPrompt) {
      actions.appendChild(makeCopyActionBtn(ctx, relayPrompt, 'btn btn-ghost btn-xs', '复制接力指令', `已复制 ${name} 接力指令`));
    }
  }

  const badgeText = (!isRelayOnly && pathDrift) ? '位置已变动' : badge.text;
  const showBoundary = Boolean(honestBoundary && honestBoundary !== subNote);
  return h('div', { className: 'agent-row', 'data-agent-id': id },
    h('div', { className: 'agent-info' },
      h('div', { className: 'agent-title-row' },
        h('span', { className: 'agent-name' }, name),
        !isRelayOnly && h('span', { className: `agent-badge ${badge.cls}` }, badge.dot && h('span', { className: 'badge-dot' }), badgeText)
      ),
      subNote && h('span', { className: 'agent-sub' }, subNote),
      showBoundary && h('span', { className: 'agent-boundary' }, honestBoundary)
    ),
    actions
  );
}

function renderUniversalCardRow(ctx, universalRaw = null) {
  const state = ctx.state || {};
  const norm = universalRaw ? normalizeAgentItem(universalRaw) : null;
  const title = (universalRaw && (universalRaw.name || universalRaw.displayName)) || '通用接入 / 其他智能体';
  const relayPrompt = String(
    universalRaw?.relayPrompt || universalRaw?.selfConfigPrompt || norm?.snippet || state.agentUniversalSnippet || ctx.universalSnippet || ''
  ).trim();
  const detailText = String(
    norm?.subNote || universalRaw?.honestBoundary || state.agentHonestBoundary
    || '支持本地 MCP 或终端命令的其他智能体可复制接力指令自动接通；纯网页端受浏览器沙盒隔离，无法自动回传对话状态'
  ).trim();
  const extraBoundary = String(universalRaw?.honestBoundary || '').trim();

  const actions = h('div', { className: 'agent-actions' });
  if (relayPrompt) {
    actions.appendChild(makeCopyActionBtn(ctx, relayPrompt, 'btn btn-xs', '复制接力指令', '已复制通用接力指令'));
  }
  const testBtn = h('button', {
    type: 'button',
    id: 'btn-test-attention',
    className: 'btn btn-xs btn-test-attention',
    disabled: Boolean(state.testingAttention),
    onclick: () => triggerTestAttentionPanel(ctx, testBtn),
  }, '发一条测试强提醒');
  actions.appendChild(testBtn);

  return h('div', { className: 'agent-row agent-row-universal', 'data-agent-id': norm?.id || 'universal' },
    h('div', { className: 'agent-info' },
      h('div', { className: 'agent-title-row' }, h('span', { className: 'agent-name' }, title)),
      detailText && h('span', { className: 'agent-sub' }, detailText),
      extraBoundary && extraBoundary !== detailText && h('span', { className: 'agent-boundary' }, extraBoundary)
    ),
    actions
  );
}

export function renderAgentsListPanel(ctx = {}, rawItems = []) {
  const $ = resolveDom(ctx);
  const listEl = $('agents-list');
  if (!listEl) return;
  listEl.innerHTML = '';

  const items = Array.isArray(rawItems) ? rawItems : [];
  let universalRaw = null;
  const clientRows = [];

  for (const raw of items) {
    if (!raw || typeof raw !== 'object') continue;
    const norm = normalizeAgentItem(raw);
    if (isUniversalClientItem(raw, norm)) {
      universalRaw = raw;
      continue;
    }
    clientRows.push(renderClientRow(ctx, raw, norm));
  }

  if (clientRows.length === 0 && !universalRaw) {
    listEl.appendChild(h('div', { className: 'agent-row' },
      h('span', { className: 'quiet-note' }, '暂未检测到可联动客户端，请点右上角刷新重试')
    ));
  } else {
    clientRows.forEach((row) => listEl.appendChild(row));
  }

  listEl.appendChild(renderUniversalCardRow(ctx, universalRaw));
  listEl.appendChild(h('div', { className: 'agent-foot-guide' },
    h('button', {
      type: 'button',
      id: 'btn-agents-goto-create',
      className: 'link-btn agents-create-link',
      onclick: () => ctx?.switchTab?.('create'),
    }, '需要用豆包/即梦给猫咪画动作图？前往「制作猫咪」复制生图指令 →')
  ));
}
