// 多猫陈列馆面板：多猫上下桌归一化、伴读主猫切换、分组迁移与卡片菜单（窄依赖：{ fleet, api, ui }）

import { h } from './prompt-kit.js';

export const SOFT_WARN_ACTIVE_CATS = 8;
const DESK_ANCHOR_X_SLOTS = [0.82, 0.66, 0.50, 0.34, 0.18, 0.74, 0.58, 0.42, 0.26, 0.88];
const resolveDom = (deps) => deps?.ui?.$ || ((id) => document.getElementById(id));

export function normalizeActiveCats(settings) {
  const rawList = settings?.activeCats;
  if (Array.isArray(rawList) && rawList.length > 0) {
    const [out, seen] = [[], new Map()];
    for (const item of rawList) {
      if (!item || typeof item !== 'object') continue;
      const [packId, variantId] = [String(item.packId || '').trim(), String(item.variantId || '').trim()];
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
        const [fbPack, fbVar] = [String(settings?.packId || '').trim(), String(settings?.variantId || '').trim()];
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
  const usedX = activeCats.map((c) => (typeof c.anchorX === 'number' && Number.isFinite(c.anchorX) ? c.anchorX : null)).filter((v) => v !== null);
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

export const closeFloatingMenu = (fleet) => fleet?.closeMenu?.();

async function runGalleryMutation(deps, taskFn, toastText = '') {
  try {
    await taskFn();
    await deps.onSyncState?.();
    if (toastText) deps.ui?.showToast?.(toastText);
  } catch (err) {
    deps.ui?.showToast?.(err.message);
  }
}

export function openMoveCatDialog(deps, pack, variant) {
  const $ = resolveDom(deps);
  const { fleet, api, ui, onSyncState, onCatMoved } = deps;
  const [dlg, sel, newWrap, newInp, errEl] = [$('move-dialog'), $('sel-move-pack'), $('move-new-wrap'), $('move-new-name'), $('move-dialog-err')];
  $('move-dialog-title').textContent = `将「${variant.name}」移动到分组`;
  sel.innerHTML = '';
  const candidates = (fleet.packs || []).filter((p) => p.id !== pack.id && !p.isTemplate);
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
    const destLabel = isNew ? newPackName : (targetPack?.slotLabel || targetPack?.name || sel.value);
    $('btn-move-ok').disabled = true;
    try {
      const res = await api.moveCatToPack({
        packId: pack.id, variantId: variant.id, targetPackId: isNew ? '' : sel.value, targetPackName: destLabel,
      });
      if (res?.moved) onCatMoved?.(pack.id, variant.id, res.moved, destLabel);
      dlg.close();
      await onSyncState?.();
      ui?.showToast?.(`已将「${variant.name}」移至「${destLabel}」`);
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

export function openCatCardMenu(deps, btnEl, pack, variant, totalVariants, hasDahei) {
  const { fleet, api, ui, onEditCat, onNewCat } = deps;
  closeFloatingMenu(fleet);
  btnEl.classList.add('is-open');

  const activeCats = normalizeActiveCats(fleet?.settings);
  const deskEntry = activeCats.find((c) => c.packId === pack.id && c.variantId === variant.id);
  const canSetPrimary = Boolean(deskEntry) && !deskEntry.primary && activeCats.length >= 2;
  const canDelete = totalVariants > 1 && !pack.isTemplate;
  const isDaheiCard = pack.id === 'dahei' || variant.id === 'dahei';
  const item = (label, fn, extra = {}) => h('button', {
    type: 'button', className: `menu-item${extra.danger ? ' is-danger' : ''}`, disabled: Boolean(extra.disabled),
    onclick: () => {
      closeFloatingMenu(fleet);
      return fn();
    },
  }, label);

  const menu = h('div', { className: 'floating-menu', role: 'menu' },
    canSetPrimary && item('设为伴读主猫', () => {
      const next = activeCats.map((c) => ({ ...c, primary: c.packId === pack.id && c.variantId === variant.id }));
      return runGalleryMutation(deps, () => api.patchSettings({ activeCats: next }), `已将「${variant.name}」设为伴读主猫`);
    }),
    onEditCat && item('编辑动作', () => onEditCat(pack, variant)),
    !pack.isTemplate && item('重命名', async () => {
      const next = await ui?.openDialog?.({ title: '重命名猫咪', defaultValue: variant.name, okText: '保存' });
      if (!next || next === variant.name) return;
      await runGalleryMutation(deps, () => api.renamePackOrCat({ packId: pack.id, variantId: variant.id, name: next, variantName: next }), `已重命名为「${next}」`);
    }),
    !pack.isTemplate && item('移动到分组…', () => openMoveCatDialog(deps, pack, variant)),
    !pack.isTemplate && item(canDelete ? '删除' : '删除（至少留 1 只）', async () => {
      if (!canDelete) return;
      const ok = await ui?.openDialog?.({ title: `删除「${variant.name}」？`, message: '删除后该猫咪将从本地陈列馆移除。', okText: '确认删除', danger: true });
      if (!ok) return;
      await runGalleryMutation(deps, async () => {
        await api.deleteCatFromPack({ packId: pack.id, variantId: variant.id });
        onNewCat?.({ deletedPackId: pack.id, deletedVariantId: variant.id });
      }, `已删除「${variant.name}」`);
    }, { danger: true, disabled: !canDelete }),
    (isDaheiCard || !hasDahei) && item('恢复默认大黑', () => runGalleryMutation(deps, () => api.restoreDahei(), '已恢复默认「大黑」'))
  );

  document.body.appendChild(menu);
  fleet?.openMenu?.(menu, () => btnEl.classList.remove('is-open'));
  const r = btnEl.getBoundingClientRect();
  const [mw, mh] = [menu.offsetWidth || 156, menu.offsetHeight || 136];
  menu.style.left = `${Math.min(window.innerWidth - mw - 12, Math.max(12, r.right - mw))}px`;
  menu.style.top = `${r.bottom + mh + 12 <= window.innerHeight ? r.bottom + 6 : Math.max(12, r.top - mh - 6)}px`;
}

async function toggleCatOnDesk(deps, pack, variant) {
  const { fleet, api, ui } = deps;
  const activeCats = normalizeActiveCats(fleet?.settings);
  const idx = activeCats.findIndex((c) => c.packId === pack.id && c.variantId === variant.id);
  if (idx >= 0) {
    if (activeCats.length <= 1) {
      ui?.showToast?.('桌面至少保留 1 只猫咪，想清屏请点右上角「隐藏」');
      return;
    }
    const removed = activeCats[idx];
    const next = activeCats.filter((_, i) => i !== idx).map((c) => ({ ...c }));
    if (removed.primary || !next.some((c) => c.primary)) next.forEach((c, i) => { c.primary = i === 0; });
    await runGalleryMutation(deps, () => api.patchSettings({ activeCats: next }));
    return;
  }
  const next = [...activeCats.map((c) => ({ ...c })), { packId: pack.id, variantId: variant.id, primary: false, ...pickNextDeskAnchor(activeCats) }];
  const warnMsg = next.length > SOFT_WARN_ACTIVE_CATS ? `当前同时陪伴 ${next.length} 只猫咪，数量较多可能会多占一些内存` : '';
  await runGalleryMutation(deps, () => api.patchSettings({ activeCats: next }), warnMsg);
}

export function renderGalleryPanel(deps = {}) {
  const $ = resolveDom(deps);
  const { fleet = {}, api, ui, onSyncState, onEditCat } = deps;
  const root = $('gallery-list');
  if (!root) return;
  root.innerHTML = '';

  const activeCats = normalizeActiveCats(fleet.settings);
  if ($('gallery-active-count')) $('gallery-active-count').textContent = `桌面陪伴中 ${activeCats.length} 只`;

  const ordered = [...(fleet.packs || [])].sort((a, b) => (
    (a.id === 'dahei') !== (b.id === 'dahei') ? (a.id === 'dahei' ? 1 : -1) : (a.id || '').localeCompare(b.id || '')
  ));
  const totalVariants = ordered.reduce((acc, p) => acc + (p.variants?.length || 0), 0);
  const hasDahei = ordered.some((p) => (p.variants || []).some((v) => v.id === 'dahei'));
  if ($('btn-restore-dahei')) $('btn-restore-dahei').hidden = hasDahei;

  for (const pack of ordered) {
    const renameBtn = !pack.isTemplate && h('button', {
      type: 'button', className: 'shelf-rename-btn', title: '修改分组名称',
      'aria-label': `修改分组「${pack.slotLabel || pack.name || pack.id}」名称`,
      onclick: async () => {
        const next = await ui?.openDialog?.({ title: '修改分组名称', defaultValue: pack.name, okText: '保存' });
        if (next && next !== pack.name) {
          await api.renamePackOrCat({ packId: pack.id, name: next });
          onSyncState?.();
        }
      },
    });
    if (renameBtn) {
      renameBtn.innerHTML = '<svg width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M11.6 2.4a1.6 1.6 0 0 1 2.2 2.2L5.6 12.8 2.4 13.6l.8-3.2 8.4-8Z"/></svg>';
    }
    const head = h('div', { className: 'shelf-head' },
      h('div', { className: 'shelf-title-wrap' }, h('h2', { className: 'shelf-title' }, pack.slotLabel || pack.name || pack.id), renameBtn)
    );
    const grid = h('div', { className: 'cat-grid' });
    for (const v of pack.variants || []) {
      const deskEntry = activeCats.find((c) => c.packId === pack.id && c.variantId === v.id);
      const isOnDesk = Boolean(deskEntry);
      const showPrimaryTag = isOnDesk && Boolean(deskEntry?.primary) && activeCats.length >= 2;
      const card = h('div', { className: `cat-card${isOnDesk ? ' is-active' : ''}` },
        h('button', { type: 'button', className: 'cat-select-btn', onclick: () => toggleCatOnDesk(deps, pack, v) },
          h('div', { className: 'cat-art-frame' }, h('img', { className: 'cat-thumb', src: v.thumbUrl || v.assetUrl || '', alt: v.name })),
          h('div', { className: 'cat-meta' },
            isOnDesk && h('span', { className: 'cat-desk-dot', 'aria-label': '桌面陪伴中' }),
            h('span', { className: 'cat-name' }, v.name),
            showPrimaryTag && h('span', { className: 'cat-primary-tag' }, '伴读')
          )
        ),
        h('div', { className: 'cat-card-foot' },
          h('button', { type: 'button', className: 'refine-jump-btn', onclick: (e) => { e.stopPropagation(); onEditCat?.(pack, v); } }, '编辑')
        )
      );
      const menuBtn = h('button', {
        type: 'button', className: 'cat-menu-btn', title: '更多操作', 'aria-label': `${v.name} 更多操作`,
        onclick: (e) => { e.stopPropagation(); openCatCardMenu(deps, menuBtn, pack, v, totalVariants, hasDahei); },
      }, '⋯');
      card.appendChild(menuBtn);
      grid.appendChild(card);
    }
    root.appendChild(h('section', { className: 'shelf-block' }, head, grid));
  }
}
