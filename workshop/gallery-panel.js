// 无角标多猫画廊无状态纯函数模块：多猫上下桌归一化、伴读主猫切换、分组迁移与卡片菜单

import { h } from './prompt-kit.js';

export const SOFT_WARN_ACTIVE_CATS = 8;
const DESK_ANCHOR_X_SLOTS = [0.82, 0.66, 0.50, 0.34, 0.18, 0.74, 0.58, 0.42, 0.26, 0.88];

const resolveDom = (ctx) => ctx?.$ || ((id) => document.getElementById(id));

export function normalizeActiveCats(settings) {
  const rawList = settings?.activeCats;
  if (Array.isArray(rawList) && rawList.length > 0) {
    const out = [];
    const seen = new Map();
    for (const item of rawList) {
      if (!item || typeof item !== 'object') continue;
      const packId = String(item.packId || '').trim();
      const variantId = String(item.variantId || '').trim();
      if (!packId || !variantId) continue;
      const key = `${packId}/${variantId}`;
      if (seen.has(key)) {
        if (item.primary) seen.get(key).primary = true;
        continue;
      }
      const entry = { packId, variantId, primary: Boolean(item.primary) };
      if (typeof item.displayId === 'string' && item.displayId.trim()) entry.displayId = item.displayId.trim();
      if (typeof item.anchorX === 'number' && Number.isFinite(item.anchorX)) entry.anchorX = item.anchorX;
      if (typeof item.anchorY === 'number' && Number.isFinite(item.anchorY)) entry.anchorY = item.anchorY;
      seen.set(key, entry);
      out.push(entry);
    }
    if (out.length > 0) {
      let primaryIdx = out.findIndex((c) => c.primary);
      if (primaryIdx < 0) {
        const fbPack = String(settings?.packId || '').trim();
        const fbVar = String(settings?.variantId || '').trim();
        if (fbPack && fbVar) primaryIdx = out.findIndex((c) => c.packId === fbPack && c.variantId === fbVar);
        if (primaryIdx < 0) primaryIdx = 0;
      }
      out.forEach((c, idx) => { c.primary = idx === primaryIdx; });
      return out;
    }
  }
  const packId = String(settings?.packId || 'dahei').trim() || 'dahei';
  const variantId = String(settings?.variantId || 'dahei').trim() || 'dahei';
  return [{ packId, variantId, primary: true }];
}

function pickNextDeskAnchor(activeCats) {
  const usedX = activeCats
    .map((c) => (typeof c.anchorX === 'number' && Number.isFinite(c.anchorX) ? c.anchorX : null))
    .filter((v) => v !== null);
  let bestX = DESK_ANCHOR_X_SLOTS[activeCats.length % DESK_ANCHOR_X_SLOTS.length];
  if (usedX.length > 0) {
    let bestDist = -1;
    for (const cand of DESK_ANCHOR_X_SLOTS) {
      const minDist = Math.min(...usedX.map((x) => Math.abs(x - cand)));
      if (minDist > bestDist) [bestDist, bestX] = [minDist, cand];
    }
  }
  return { anchorX: bestX, anchorY: 0.88 };
}

export function closeFloatingMenu(ctx = {}) {
  const $ = resolveDom(ctx);
  const state = ctx.state;
  if (state?.menuEl) {
    state.menuEl.remove();
    state.menuEl = null;
  }
  if (typeof document !== 'undefined') {
    document.querySelectorAll('.cat-menu-btn.is-open').forEach((b) => b.classList.remove('is-open'));
  }
  const refBtn = $('btn-style-ref-cat');
  if (refBtn) {
    refBtn.classList.remove('is-open');
    refBtn.setAttribute('aria-expanded', 'false');
  }
}

export function openMoveCatDialog(ctx, pack, variant) {
  const $ = resolveDom(ctx);
  const { state, postJson, syncState, showToast } = ctx;
  const newInp = $('move-new-name');
  const [dlg, sel, newWrap, errEl] = [$('move-dialog'), $('sel-move-pack'), $('move-new-wrap'), $('move-dialog-err')];
  $('move-dialog-title').textContent = `将「${variant.name}」移动到分组`;
  sel.innerHTML = '';
  const candidates = (state.packs || []).filter((p) => p.id !== pack.id && !p.isTemplate);
  candidates.forEach((p) => sel.appendChild(h('option', { value: p.id }, p.slotLabel || p.name || p.id)));
  sel.appendChild(h('option', { value: '__new__' }, '+ 新建分组'));

  const syncNewField = () => {
    const isNew = sel.value === '__new__';
    newWrap.hidden = !isNew;
    errEl.hidden = true;
    if (isNew) newInp.focus();
  };
  sel.value = candidates.length > 0 ? candidates[0].id : '__new__';
  newInp.value = '';
  errEl.hidden = true;
  sel.onchange = syncNewField;
  $('btn-move-cancel').onclick = () => dlg.close();

  $('form-move').onsubmit = async (e) => {
    e.preventDefault();
    const isNew = sel.value === '__new__';
    const newPackName = isNew ? newInp.value.trim() : '';
    if (isNew && !newPackName) {
      errEl.textContent = '请输入新分组名称';
      errEl.hidden = false;
      newInp.focus();
      return;
    }
    const targetPack = !isNew ? candidates.find((p) => p.id === sel.value) : null;
    const targetPackId = isNew ? '' : sel.value;
    const destLabel = isNew ? newPackName : (targetPack?.slotLabel || targetPack?.name || targetPackId);
    $('btn-move-ok').disabled = true;
    try {
      const res = await postJson('/api/workshop/pack/move', {
        packId: pack.id,
        variantId: variant.id,
        targetPackId,
        targetPackName: isNew ? newPackName : destLabel,
      });
      if (state.editingCat?.packId === pack.id && state.editingCat?.variantId === variant.id && res.moved) {
        Object.assign(state.editingCat, {
          packId: res.moved.toPackId || state.editingCat.packId,
          variantId: res.moved.toVariantId || state.editingCat.variantId,
          packName: destLabel,
        });
      }
      dlg.close();
      await syncState?.();
      showToast?.(`已将「${variant.name}」移至「${destLabel}」`);
    } catch (err) {
      errEl.textContent = err.message;
      errEl.hidden = false;
    } finally {
      $('btn-move-ok').disabled = false;
    }
  };
  dlg.showModal();
  syncNewField();
}

export function openCatCardMenu(ctx, btnEl, pack, variant, totalVariants, hasDahei) {
  const { state, postJson, syncState, showToast, openDialog, openCatInRefiner, resetStudioToNewCat } = ctx;
  closeFloatingMenu(ctx);
  btnEl.classList.add('is-open');

  const activeCats = normalizeActiveCats(state?.settings);
  const deskEntry = activeCats.find((c) => c.packId === pack.id && c.variantId === variant.id);
  const canSetPrimary = Boolean(deskEntry) && !deskEntry.primary && activeCats.length >= 2;
  const canDelete = totalVariants > 1 && !pack.isTemplate;
  const isDaheiCard = pack.id === 'dahei' || variant.id === 'dahei';

  const menu = h('div', { className: 'floating-menu', role: 'menu' },
    canSetPrimary && h('button', {
      type: 'button', className: 'menu-item',
      onclick: async () => {
        closeFloatingMenu(ctx);
        const next = activeCats.map((c) => ({ ...c, primary: c.packId === pack.id && c.variantId === variant.id }));
        try {
          await postJson('/api/settings', { activeCats: next });
          await syncState?.();
          showToast?.(`已将「${variant.name}」设为伴读主猫`);
        } catch (err) {
          showToast?.(err.message);
        }
      },
    }, '设为伴读主猫'),
    openCatInRefiner && h('button', {
      type: 'button', className: 'menu-item',
      onclick: () => {
        closeFloatingMenu(ctx);
        openCatInRefiner(pack, variant);
      },
    }, '编辑动作'),
    !pack.isTemplate && h('button', {
      type: 'button', className: 'menu-item',
      onclick: async () => {
        closeFloatingMenu(ctx);
        const next = await openDialog({ title: '重命名猫咪', defaultValue: variant.name, okText: '保存' });
        if (!next || next === variant.name) return;
        try {
          await postJson('/api/workshop/pack/rename', { packId: pack.id, variantId: variant.id, name: next, variantName: next });
          await syncState?.();
          showToast?.(`已重命名为「${next}」`);
        } catch (err) {
          showToast?.(err.message);
        }
      },
    }, '重命名'),
    !pack.isTemplate && h('button', {
      type: 'button', className: 'menu-item',
      onclick: () => {
        closeFloatingMenu(ctx);
        openMoveCatDialog(ctx, pack, variant);
      },
    }, '移动到分组…'),
    !pack.isTemplate && h('button', {
      type: 'button', className: 'menu-item is-danger', disabled: !canDelete,
      onclick: async () => {
        closeFloatingMenu(ctx);
        if (!canDelete) return;
        const confirmed = await openDialog({ title: `删除「${variant.name}」？`, message: '删除后该猫咪将从本地陈列馆移除。', okText: '确认删除', danger: true });
        if (!confirmed) return;
        try {
          await postJson('/api/workshop/pack/delete', { packId: pack.id, variantId: variant.id });
          if (state.editingCat?.packId === pack.id && state.editingCat?.variantId === variant.id) resetStudioToNewCat?.();
          await syncState?.();
          showToast?.(`已删除「${variant.name}」`);
        } catch (err) {
          showToast?.(err.message);
        }
      },
    }, canDelete ? '删除' : '删除（至少留 1 只）'),
    (isDaheiCard || !hasDahei) && h('button', {
      type: 'button', className: 'menu-item',
      onclick: async () => {
        closeFloatingMenu(ctx);
        try {
          await postJson('/api/workshop/pack/restore-dahei');
          await syncState?.();
          showToast?.('已恢复默认「大黑」');
        } catch (err) {
          showToast?.(err.message);
        }
      },
    }, '恢复默认大黑')
  );

  document.body.appendChild(menu);
  if (state) state.menuEl = menu;
  const r = btnEl.getBoundingClientRect(), [mw, mh] = [menu.offsetWidth || 156, menu.offsetHeight || 136];
  menu.style.left = `${Math.min(window.innerWidth - mw - 12, Math.max(12, r.right - mw))}px`;
  menu.style.top = `${r.bottom + mh + 12 <= window.innerHeight ? r.bottom + 6 : Math.max(12, r.top - mh - 6)}px`;
}

async function toggleCatOnDesk(ctx, pack, variant) {
  const { state, postJson, syncState, showToast } = ctx;
  const activeCats = normalizeActiveCats(state?.settings);
  const idx = activeCats.findIndex((c) => c.packId === pack.id && c.variantId === variant.id);

  if (idx >= 0) {
    if (activeCats.length <= 1) {
      showToast?.('桌面至少保留 1 只猫咪，想清屏请点右上角「隐藏」');
      return;
    }
    const removed = activeCats[idx];
    const next = activeCats.filter((_, i) => i !== idx).map((c) => ({ ...c }));
    if (removed.primary || !next.some((c) => c.primary)) {
      next.forEach((c, i) => { c.primary = i === 0; });
    }
    try {
      await postJson('/api/settings', { activeCats: next });
      await syncState?.();
    } catch (err) {
      showToast?.(err.message);
    }
    return;
  }

  const { anchorX, anchorY } = pickNextDeskAnchor(activeCats);
  const next = [...activeCats.map((c) => ({ ...c })), { packId: pack.id, variantId: variant.id, primary: false, anchorX, anchorY }];
  try {
    await postJson('/api/settings', { activeCats: next });
    await syncState?.();
    if (next.length > SOFT_WARN_ACTIVE_CATS) {
      showToast?.(`当前同时陪伴 ${next.length} 只猫咪，数量较多可能会多占一些内存`);
    }
  } catch (err) { showToast?.(err.message); }
}

export function renderGalleryPanel(ctx = {}) {
  const $ = resolveDom(ctx);
  const { state = {}, postJson, syncState, openDialog, openCatInRefiner } = ctx;
  const root = $('gallery-list');
  if (!root) return;
  root.innerHTML = '';

  const activeCats = normalizeActiveCats(state.settings);
  const countEl = $('gallery-active-count');
  if (countEl) countEl.textContent = `桌面陪伴中 ${activeCats.length} 只`;

  const ordered = [...(state.packs || [])].sort((a, b) => (
    (a.id === 'dahei') !== (b.id === 'dahei') ? (a.id === 'dahei' ? 1 : -1) : (a.id || '').localeCompare(b.id || '')
  ));
  const totalVariants = ordered.reduce((acc, p) => acc + (p.variants?.length || 0), 0);
  const hasDahei = ordered.some((p) => (p.variants || []).some((v) => v.id === 'dahei'));
  const restoreBtn = $('btn-restore-dahei');
  if (restoreBtn) restoreBtn.hidden = hasDahei;

  for (const pack of ordered) {
    const renameBtn = !pack.isTemplate && h('button', {
      type: 'button', className: 'shelf-rename-btn', title: '修改分组名称',
      'aria-label': `修改分组「${pack.slotLabel || pack.name || pack.id}」名称`,
      onclick: async () => {
        const next = await openDialog({ title: '修改分组名称', defaultValue: pack.name, okText: '保存' });
        if (next && next !== pack.name) {
          await postJson('/api/workshop/pack/rename', { packId: pack.id, name: next });
          syncState?.();
        }
      },
    });
    if (renameBtn) {
      renameBtn.innerHTML = '<svg width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M11.6 2.4a1.6 1.6 0 0 1 2.2 2.2L5.6 12.8 2.4 13.6l.8-3.2 8.4-8Z"/></svg>';
    }
    const head = h('div', { className: 'shelf-head' },
      h('div', { className: 'shelf-title-wrap' },
        h('h2', { className: 'shelf-title' }, pack.slotLabel || pack.name || pack.id),
        renameBtn
      )
    );

    const grid = h('div', { className: 'cat-grid' });
    for (const v of pack.variants || []) {
      const deskEntry = activeCats.find((c) => c.packId === pack.id && c.variantId === v.id);
      const isOnDesk = Boolean(deskEntry);
      const showPrimaryTag = isOnDesk && Boolean(deskEntry?.primary) && activeCats.length >= 2;

      const card = h('div', { className: `cat-card${isOnDesk ? ' is-active' : ''}` },
        h('button', { type: 'button', className: 'cat-select-btn', onclick: () => toggleCatOnDesk(ctx, pack, v) },
          h('div', { className: 'cat-art-frame' }, h('img', { className: 'cat-thumb', src: v.thumbUrl || v.assetUrl || '', alt: v.name })),
          h('div', { className: 'cat-meta' },
            isOnDesk && h('span', { className: 'cat-desk-dot', 'aria-label': '桌面陪伴中' }),
            h('span', { className: 'cat-name' }, v.name),
            showPrimaryTag && h('span', { className: 'cat-primary-tag' }, '伴读')
          )
        ),
        h('div', { className: 'cat-card-foot' },
          h('button', {
            type: 'button', className: 'refine-jump-btn',
            onclick: (e) => {
              e.stopPropagation();
              openCatInRefiner?.(pack, v);
            },
          }, '编辑')
        )
      );
      const menuBtn = h('button', {
        type: 'button', className: 'cat-menu-btn', title: '更多操作', 'aria-label': `${v.name} 更多操作`,
        onclick: (e) => {
          e.stopPropagation();
          openCatCardMenu(ctx, menuBtn, pack, v, totalVariants, hasDahei);
        },
      }, '⋯');
      card.appendChild(menuBtn);
      grid.appendChild(card);
    }
    root.appendChild(h('section', { className: 'shelf-block' }, head, grid));
  }
}
