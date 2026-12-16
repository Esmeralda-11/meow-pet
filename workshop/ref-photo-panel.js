// 多图猫照参考投放位面板模块：1-4 张真照预览、角度标签与主色采样（窄依赖：{ studio, ui }）

import {
  MAX_REF_PHOTOS, PHOTO_TAG_OPTIONS, h, isSupportedImageFile, loadImage, readFileAsDataURL, sampleDominantCatColor,
} from './prompt-kit.js';

const PHOTO_TAG_BY_ID = Object.fromEntries(PHOTO_TAG_OPTIONS.map((t) => [t.id, t]));
const resolveDom = (deps) => deps?.ui?.$ || ((id) => document.getElementById(id));
const hideAndClear = (el) => { if (el) { el.hidden = true; el.innerHTML = ''; } };

export function syncBatchSidePhotoHintPanel(deps) {
  const $ = resolveDom(deps);
  const { studio } = deps;
  const hintEl = $('batch-photo-hint');
  if (!hintEl) return;
  const hint = studio.activeBatch === 2 && !studio.refPhotos.some((p) => p.tag === 'right')
    ? '建议补充右侧猫照'
    : (studio.activeBatch === 6 && !studio.refPhotos.some((p) => p.tag === 'left') ? '建议补充左侧猫照' : '');
  hintEl.textContent = hint;
  hintEl.hidden = !hint;
}

function notifyPhotosMutated(deps) {
  renderRefPhotoSlotPanel(deps);
  syncBatchSidePhotoHintPanel(deps);
  deps.onPromptsSync?.(true);
}

function renderRefTagChips(deps, tagBar, visible) {
  const { studio } = deps;
  if (!tagBar) return;
  tagBar.innerHTML = '';
  if (!visible || studio.refPhotos.length === 0) {
    tagBar.hidden = true;
    return;
  }
  tagBar.hidden = false;
  const activePhoto = studio.refPhotos[studio.activeRefPhotoIndex] || studio.refPhotos[0];
  for (const opt of PHOTO_TAG_OPTIONS) {
    const isSel = activePhoto?.tag === opt.id;
    tagBar.appendChild(h('button', {
      type: 'button', id: `btn-ref-tag-${opt.id}`, 'data-ref-tag': opt.id,
      className: `photo-tag-chip${isSel ? ' is-active' : ''}`, 'aria-pressed': String(isSel),
      title: isSel ? `再次点击取消「${opt.label}」标签` : `标记为「${opt.label}」真照`,
      onclick: (e) => { e.stopPropagation(); setRefPhotoTagPanel(deps, studio.activeRefPhotoIndex, opt.id, { toggle: true }); },
    }, opt.label));
  }
}

export function renderRefPhotoSlotPanel(deps) {
  const $ = resolveDom(deps);
  const { studio } = deps;
  const count = studio.refPhotos.length;
  if (studio.activeRefPhotoIndex >= count) studio.activeRefPhotoIndex = Math.max(0, count - 1);

  const [dropEl, imgEl, emptyEl, clearBtn, multiGrid, cornerTools, tagToggleBtn, tagBar] = [
    $('ref-dropzone'), $('img-ref-preview'), $('ref-empty-copy'), $('btn-clear-ref'),
    $('ref-multi-grid'), $('ref-corner-tools'), $('btn-ref-tag-toggle'), $('ref-tag-bar'),
  ];
  if (!dropEl || !imgEl || !emptyEl) return;

  if (count === 0) {
    studio.refTagBarOpen = false;
    dropEl.hidden = false;
    imgEl.hidden = true;
    imgEl.removeAttribute('src');
    emptyEl.hidden = false;
    if (clearBtn) clearBtn.hidden = true;
    if (cornerTools) cornerTools.hidden = true;
    hideAndClear(multiGrid);
    hideAndClear(tagBar);
    return;
  }

  if (count === 1) {
    const p0 = studio.refPhotos[0];
    const tagMeta = PHOTO_TAG_BY_ID[p0.tag];
    dropEl.hidden = false;
    imgEl.src = p0.dataUrl;
    imgEl.hidden = false;
    emptyEl.hidden = true;
    if (clearBtn) clearBtn.hidden = false;
    hideAndClear(multiGrid);
    if (cornerTools) cornerTools.hidden = false;
    if (tagToggleBtn) {
      tagToggleBtn.textContent = tagMeta ? tagMeta.label : '角度';
      tagToggleBtn.classList.toggle('is-tagged', Boolean(tagMeta));
    }
    renderRefTagChips(deps, tagBar, Boolean(studio.refTagBarOpen));
    return;
  }

  dropEl.hidden = true;
  imgEl.hidden = true;
  if (clearBtn) clearBtn.hidden = true;
  if (cornerTools) cornerTools.hidden = true;
  if (multiGrid) {
    multiGrid.hidden = false;
    multiGrid.innerHTML = '';
    studio.refPhotos.forEach((ph, idx) => {
      const active = idx === studio.activeRefPhotoIndex;
      const tagMeta = PHOTO_TAG_BY_ID[ph.tag];
      multiGrid.appendChild(h('div', {
        id: `ref-mini-cell-${idx}`, className: `photo-mini-cell${active ? ' is-active' : ''}`,
        role: 'button', tabindex: '0',
        title: `第 ${idx + 1} 张猫照${tagMeta ? `（${tagMeta.label}）` : ''} · 点击可切换角度标签`,
        onclick: () => { studio.activeRefPhotoIndex = idx; renderRefPhotoSlotPanel(deps); },
      },
        h('img', { className: 'photo-mini-img', src: ph.dataUrl, alt: `猫照 ${idx + 1}` }),
        tagMeta && h('span', { className: 'photo-mini-tag' }, tagMeta.short),
        h('button', {
          type: 'button', id: `btn-ref-del-${idx}`, className: 'photo-mini-del',
          title: `移除第 ${idx + 1} 张猫照`, 'aria-label': `移除第 ${idx + 1} 张猫照`,
          onclick: (e) => { e.stopPropagation(); removeRefPhotoAtPanel(deps, idx); },
        }, '×')
      ));
    });
    if (count < MAX_REF_PHOTOS) {
      multiGrid.appendChild(h('button', {
        type: 'button', id: 'btn-ref-grid-add', className: 'photo-mini-add',
        title: `继续添加猫照（已放 ${count}/${MAX_REF_PHOTOS} 张）`, 'aria-label': '继续添加猫照',
        onclick: () => $('inp-ref-photo')?.click(),
      }, '+'));
    }
  }
  renderRefTagChips(deps, tagBar, true);
}

export function setRefPhotoTagPanel(deps, index, tag, { toggle = false } = {}) {
  const { studio } = deps;
  const item = studio.refPhotos[index];
  if (!item) return;
  const cleanTag = PHOTO_TAG_BY_ID[tag] ? tag : '';
  item.tag = (toggle && item.tag === cleanTag) ? '' : cleanTag;
  if (studio.refPhotos.length === 1) studio.refTagBarOpen = false;
  notifyPhotosMutated(deps);
}

export function removeRefPhotoAtPanel(deps, index) {
  const { studio } = deps;
  if (index < 0 || index >= studio.refPhotos.length) return;
  studio.refPhotos.splice(index, 1);
  if (studio.activeRefPhotoIndex >= studio.refPhotos.length) studio.activeRefPhotoIndex = Math.max(0, studio.refPhotos.length - 1);
  notifyPhotosMutated(deps);
}

export function clearAllRefPhotosPanel(deps) {
  Object.assign(deps.studio, { refPhotos: [], activeRefPhotoIndex: 0, refTagBarOpen: false });
  notifyPhotosMutated(deps);
}

export async function handleRefPhotoFilesPanel(deps, rawFiles) {
  const $ = resolveDom(deps);
  const { studio, ui } = deps;
  const allFiles = Array.from(rawFiles || []).filter(Boolean);
  const files = allFiles.filter((f) => isSupportedImageFile(f));
  if (files.length === 0) {
    if (allFiles.length > 0) ui?.showToast?.(ui.unsupportedFileToast);
    return;
  }

  let addedOrReplaced = false;
  try {
    const remaining = MAX_REF_PHOTOS - studio.refPhotos.length;
    if (remaining <= 0) {
      const f = files[0];
      const dataUrl = await readFileAsDataURL(f, 1024);
      const img = await loadImage(dataUrl);
      const targetIdx = Math.max(0, Math.min(MAX_REF_PHOTOS - 1, studio.activeRefPhotoIndex));
      studio.refPhotoSeq = (studio.refPhotoSeq || 0) + 1;
      studio.refPhotos[targetIdx] = { ...studio.refPhotos[targetIdx], id: `ref-${studio.refPhotoSeq}`, dataUrl, img, name: f.name || '' };
      addedOrReplaced = true;
      if (files.length > 1) ui?.showToast?.(`最多支持 ${MAX_REF_PHOTOS} 张猫照参考，已替换当前选中猫照`);
    } else {
      const accepted = files.slice(0, remaining);
      if (files.length > remaining) ui?.showToast?.(`最多支持放入 ${MAX_REF_PHOTOS} 张自家猫照`);
      for (const file of accepted) {
        const dataUrl = await readFileAsDataURL(file, 1024);
        const img = await loadImage(dataUrl);
        const wasEmpty = studio.refPhotos.length === 0;
        studio.refPhotoSeq = (studio.refPhotoSeq || 0) + 1;
        studio.refPhotos.push({ id: `ref-${studio.refPhotoSeq}`, dataUrl, img, tag: '', name: file.name || '' });
        addedOrReplaced = true;
        studio.activeRefPhotoIndex = studio.refPhotos.length - 1;
        if (wasEmpty) {
          if (!studio.colorTouched && $('inp-cat-color')) $('inp-cat-color').value = sampleDominantCatColor(img, '#5A6B5C');
          if ($('inp-cat-name') && !$('inp-cat-name').value.trim()) {
            const clean = (file.name || '').replace(/\.[^.]+$/, '').replace(/[-_0-9]+$/g, '').trim().slice(0, 10);
            if (clean && !/^(img|image|photo|screenshot|wechat|dsc)/i.test(clean)) $('inp-cat-name').value = clean;
          }
        }
      }
    }
  } catch (err) {
    ui?.showToast?.(err?.message || '无法读取该猫照，请先转为 JPG 或 PNG 再试');
  }
  if (addedOrReplaced) notifyPhotosMutated(deps);
}

export function bindRefPhotoSlotPanel(deps) {
  const $ = resolveDom(deps);
  const { studio } = deps;
  const [slotWrap, dropEl, multiGrid, inputEl] = [$('ref-photo-slot'), $('ref-dropzone'), $('ref-multi-grid'), $('inp-ref-photo')];
  if (!dropEl || !inputEl) return;
  dropEl.onclick = () => inputEl.click();
  dropEl.onkeydown = (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); inputEl.click(); } };
  for (const target of [dropEl, multiGrid, slotWrap].filter(Boolean)) {
    target.ondragover = (e) => { e.preventDefault(); target.classList.add('is-dragover'); };
    target.ondragleave = () => target.classList.remove('is-dragover');
    target.ondrop = async (e) => {
      e.preventDefault();
      e.stopPropagation?.();
      target.classList.remove('is-dragover');
      await handleRefPhotoFilesPanel(deps, e.dataTransfer?.files || []);
    };
  }
  inputEl.onchange = async (e) => {
    const picked = Array.from(e.target.files || []);
    e.target.value = '';
    await handleRefPhotoFilesPanel(deps, picked);
  };
  if ($('btn-ref-tag-toggle')) $('btn-ref-tag-toggle').onclick = (e) => { e.stopPropagation(); studio.refTagBarOpen = !studio.refTagBarOpen; renderRefPhotoSlotPanel(deps); };
  if ($('btn-ref-add-more')) $('btn-ref-add-more').onclick = (e) => { e.stopPropagation(); inputEl.click(); };
  if ($('btn-clear-ref')) $('btn-clear-ref').onclick = (e) => { e.stopPropagation(); clearAllRefPhotosPanel(deps); };
}
