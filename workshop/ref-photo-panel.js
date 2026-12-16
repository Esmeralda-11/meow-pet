// 多图猫照参考投放位无状态纯函数模块：1-4 张真照预览、角度标签与主色采样

import {
  MAX_REF_PHOTOS,
  PHOTO_TAG_OPTIONS,
  h,
  isSupportedImageFile,
  loadImage,
  readFileAsDataURL,
  sampleDominantCatColor,
} from './prompt-kit.js';

const PHOTO_TAG_BY_ID = Object.fromEntries(PHOTO_TAG_OPTIONS.map((t) => [t.id, t]));
const resolveDom = (ctx) => ctx?.$ || ((id) => document.getElementById(id));

function syncLegacyRefPhotoState(state) {
  const first = state.refPhotos[0] || null;
  state.refPhotoUrl = first ? first.dataUrl : '';
  state.refPhotoImg = first ? first.img : null;
}

export function syncBatchSidePhotoHintPanel(ctx) {
  const $ = resolveDom(ctx);
  const { state } = ctx;
  const hintEl = $('batch-photo-hint');
  if (!hintEl) return;
  let hint = '';
  if (state.activeBatch === 2 && !state.refPhotos.some((p) => p.tag === 'right')) {
    hint = '建议补充右侧猫照';
  } else if (state.activeBatch === 6 && !state.refPhotos.some((p) => p.tag === 'left')) {
    hint = '建议补充左侧猫照';
  }
  hintEl.textContent = hint;
  hintEl.hidden = !hint;
}

function renderRefTagChips(ctx, tagBar, visible) {
  const { state } = ctx;
  if (!tagBar) return;
  tagBar.innerHTML = '';
  if (!visible || state.refPhotos.length === 0) {
    tagBar.hidden = true;
    return;
  }
  tagBar.hidden = false;
  const activePhoto = state.refPhotos[state.activeRefPhotoIndex] || state.refPhotos[0];
  for (const opt of PHOTO_TAG_OPTIONS) {
    const isSel = activePhoto?.tag === opt.id;
    tagBar.appendChild(h('button', {
      type: 'button',
      id: `btn-ref-tag-${opt.id}`,
      'data-ref-tag': opt.id,
      className: `photo-tag-chip${isSel ? ' is-active' : ''}`,
      'aria-pressed': String(isSel),
      title: isSel ? `再次点击取消「${opt.label}」标签` : `标记为「${opt.label}」真照`,
      onclick: (e) => {
        e.stopPropagation();
        setRefPhotoTagPanel(ctx, state.activeRefPhotoIndex, opt.id, { toggle: true });
      },
    }, opt.label));
  }
}

export function renderRefPhotoSlotPanel(ctx) {
  const $ = resolveDom(ctx);
  const { state } = ctx;
  syncLegacyRefPhotoState(state);
  const count = state.refPhotos.length;
  if (state.activeRefPhotoIndex >= count) state.activeRefPhotoIndex = Math.max(0, count - 1);

  const [dropEl, imgEl, emptyEl, clearBtn, multiGrid, cornerTools, tagToggleBtn, tagBar] = [
    $('ref-dropzone'), $('img-ref-preview'), $('ref-empty-copy'), $('btn-clear-ref'),
    $('ref-multi-grid'), $('ref-corner-tools'), $('btn-ref-tag-toggle'), $('ref-tag-bar'),
  ];
  if (!dropEl || !imgEl || !emptyEl) return;

  if (count === 0) {
    state.refTagBarOpen = false;
    dropEl.hidden = false;
    imgEl.hidden = true;
    imgEl.removeAttribute('src');
    emptyEl.hidden = false;
    if (clearBtn) clearBtn.hidden = true;
    if (multiGrid) { multiGrid.hidden = true; multiGrid.innerHTML = ''; }
    if (cornerTools) cornerTools.hidden = true;
    if (tagBar) { tagBar.hidden = true; tagBar.innerHTML = ''; }
    return;
  }

  if (count === 1) {
    const p0 = state.refPhotos[0];
    const tagMeta = PHOTO_TAG_BY_ID[p0.tag];
    dropEl.hidden = false;
    imgEl.src = p0.dataUrl;
    imgEl.hidden = false;
    emptyEl.hidden = true;
    if (clearBtn) clearBtn.hidden = false;
    if (multiGrid) { multiGrid.hidden = true; multiGrid.innerHTML = ''; }
    if (cornerTools) cornerTools.hidden = false;
    if (tagToggleBtn) {
      tagToggleBtn.textContent = tagMeta ? tagMeta.label : '角度';
      tagToggleBtn.classList.toggle('is-tagged', Boolean(tagMeta));
    }
    renderRefTagChips(ctx, tagBar, Boolean(state.refTagBarOpen));
    return;
  }

  dropEl.hidden = true;
  imgEl.hidden = true;
  if (clearBtn) clearBtn.hidden = true;
  if (cornerTools) cornerTools.hidden = true;
  if (multiGrid) {
    multiGrid.hidden = false;
    multiGrid.innerHTML = '';
    state.refPhotos.forEach((ph, idx) => {
      const active = idx === state.activeRefPhotoIndex;
      const tagMeta = PHOTO_TAG_BY_ID[ph.tag];
      const cell = h('div', {
        id: `ref-mini-cell-${idx}`,
        className: `photo-mini-cell${active ? ' is-active' : ''}`,
        role: 'button',
        tabindex: '0',
        title: `第 ${idx + 1} 张猫照${tagMeta ? `（${tagMeta.label}）` : ''} · 点击可切换角度标签`,
        onclick: () => {
          state.activeRefPhotoIndex = idx;
          renderRefPhotoSlotPanel(ctx);
        },
      },
        h('img', { className: 'photo-mini-img', src: ph.dataUrl, alt: `猫照 ${idx + 1}` }),
        tagMeta && h('span', { className: 'photo-mini-tag' }, tagMeta.short),
        h('button', {
          type: 'button',
          id: `btn-ref-del-${idx}`,
          className: 'photo-mini-del',
          title: `移除第 ${idx + 1} 张猫照`,
          'aria-label': `移除第 ${idx + 1} 张猫照`,
          onclick: (e) => {
            e.stopPropagation();
            removeRefPhotoAtPanel(ctx, idx);
          },
        }, '×')
      );
      multiGrid.appendChild(cell);
    });
    if (count < MAX_REF_PHOTOS) {
      multiGrid.appendChild(h('button', {
        type: 'button',
        id: 'btn-ref-grid-add',
        className: 'photo-mini-add',
        title: `继续添加猫照（已放 ${count}/${MAX_REF_PHOTOS} 张）`,
        'aria-label': '继续添加猫照',
        onclick: () => $('inp-ref-photo')?.click(),
      }, '+'));
    }
  }
  renderRefTagChips(ctx, tagBar, true);
}

export function setRefPhotoTagPanel(ctx, index, tag, { toggle = false } = {}) {
  const { state, syncAllPrompts } = ctx;
  const item = state.refPhotos[index];
  if (!item) return;
  const cleanTag = PHOTO_TAG_BY_ID[tag] ? tag : '';
  item.tag = (toggle && item.tag === cleanTag) ? '' : cleanTag;
  if (state.refPhotos.length === 1) state.refTagBarOpen = false;
  renderRefPhotoSlotPanel(ctx);
  syncBatchSidePhotoHintPanel(ctx);
  syncAllPrompts?.(true);
}

export function removeRefPhotoAtPanel(ctx, index) {
  const { state, syncAllPrompts } = ctx;
  if (index < 0 || index >= state.refPhotos.length) return;
  state.refPhotos.splice(index, 1);
  if (state.activeRefPhotoIndex >= state.refPhotos.length) {
    state.activeRefPhotoIndex = Math.max(0, state.refPhotos.length - 1);
  }
  renderRefPhotoSlotPanel(ctx);
  syncBatchSidePhotoHintPanel(ctx);
  syncAllPrompts?.(true);
}

export function clearAllRefPhotosPanel(ctx) {
  const { state, syncAllPrompts } = ctx;
  state.refPhotos = [];
  state.activeRefPhotoIndex = 0;
  state.refTagBarOpen = false;
  renderRefPhotoSlotPanel(ctx);
  syncBatchSidePhotoHintPanel(ctx);
  syncAllPrompts?.(true);
}

export async function handleRefPhotoFilesPanel(ctx, rawFiles) {
  const $ = resolveDom(ctx);
  const { state, showToast, syncAllPrompts, unsupportedFileToast } = ctx;
  const allFiles = Array.from(rawFiles || []).filter(Boolean);
  const files = allFiles.filter((f) => isSupportedImageFile(f));
  if (files.length === 0) {
    if (allFiles.length > 0) showToast(unsupportedFileToast);
    return;
  }

  let addedOrReplaced = false;
  try {
    const remaining = MAX_REF_PHOTOS - state.refPhotos.length;
    if (remaining <= 0) {
      const f = files[0];
      const dataUrl = await readFileAsDataURL(f, 1024);
      const img = await loadImage(dataUrl);
      const targetIdx = Math.max(0, Math.min(MAX_REF_PHOTOS - 1, state.activeRefPhotoIndex));
      state.refPhotoSeq = (state.refPhotoSeq || 0) + 1;
      state.refPhotos[targetIdx] = {
        ...state.refPhotos[targetIdx],
        id: `ref-${state.refPhotoSeq}`,
        dataUrl,
        img,
        name: f.name || '',
      };
      addedOrReplaced = true;
      if (files.length > 1) showToast(`最多支持 ${MAX_REF_PHOTOS} 张猫照参考，已替换当前选中猫照`);
    } else {
      const accepted = files.slice(0, remaining);
      if (files.length > remaining) showToast(`最多支持放入 ${MAX_REF_PHOTOS} 张自家猫照`);
      for (const file of accepted) {
        const dataUrl = await readFileAsDataURL(file, 1024);
        const img = await loadImage(dataUrl);
        const wasEmpty = state.refPhotos.length === 0;
        state.refPhotoSeq = (state.refPhotoSeq || 0) + 1;
        state.refPhotos.push({
          id: `ref-${state.refPhotoSeq}`,
          dataUrl,
          img,
          tag: '',
          name: file.name || '',
        });
        addedOrReplaced = true;
        state.activeRefPhotoIndex = state.refPhotos.length - 1;
        if (wasEmpty) {
          if (!state.colorTouched && $('inp-cat-color')) {
            $('inp-cat-color').value = sampleDominantCatColor(img, '#5A6B5C');
          }
          if ($('inp-cat-name') && !$('inp-cat-name').value.trim()) {
            const clean = (file.name || '').replace(/\.[^.]+$/, '').replace(/[-_0-9]+$/g, '').trim().slice(0, 10);
            if (clean && !/^(img|image|photo|screenshot|wechat|dsc)/i.test(clean)) {
              $('inp-cat-name').value = clean;
            }
          }
        }
      }
    }
  } catch (err) {
    showToast(err?.message || '无法读取该猫照，请先转为 JPG 或 PNG 再试');
  }
  if (!addedOrReplaced) return;
  renderRefPhotoSlotPanel(ctx);
  syncBatchSidePhotoHintPanel(ctx);
  syncAllPrompts?.(true);
}

export function bindRefPhotoSlotPanel(ctx) {
  const $ = resolveDom(ctx);
  const { state } = ctx;
  const [slotWrap, dropEl, multiGrid, inputEl] = [
    $('ref-photo-slot'), $('ref-dropzone'), $('ref-multi-grid'), $('inp-ref-photo'),
  ];
  if (!dropEl || !inputEl) return;
  dropEl.onclick = () => inputEl.click();
  dropEl.onkeydown = (e) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      inputEl.click();
    }
  };
  for (const target of [dropEl, multiGrid, slotWrap].filter(Boolean)) {
    target.ondragover = (e) => { e.preventDefault(); target.classList.add('is-dragover'); };
    target.ondragleave = () => target.classList.remove('is-dragover');
    target.ondrop = async (e) => {
      e.preventDefault();
      e.stopPropagation?.();
      target.classList.remove('is-dragover');
      await handleRefPhotoFilesPanel(ctx, e.dataTransfer?.files || []);
    };
  }
  inputEl.onchange = async (e) => {
    const picked = Array.from(e.target.files || []);
    e.target.value = '';
    await handleRefPhotoFilesPanel(ctx, picked);
  };
  const tagToggle = $('btn-ref-tag-toggle');
  if (tagToggle) {
    tagToggle.onclick = (e) => {
      e.stopPropagation();
      state.refTagBarOpen = !state.refTagBarOpen;
      renderRefPhotoSlotPanel(ctx);
    };
  }
  const addMore = $('btn-ref-add-more');
  if (addMore) {
    addMore.onclick = (e) => {
      e.stopPropagation();
      inputEl.click();
    };
  }
  if ($('btn-clear-ref')) {
    $('btn-clear-ref').onclick = (e) => {
      e.stopPropagation();
      clearAllRefPhotosPanel(ctx);
    };
  }
}
