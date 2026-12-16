// 制作工作台草稿、动作槽位、试播舞台、步态警告、单格撤销栈与封闭图像缓存存储

import {
  DEFAULT_PROPORTION_ID, getProportionPreset, getStylePreset,
  BATCH_META, POSE_SLOTS, POSE_INDEX_BY_KEY, loadImage,
} from './prompt-kit.js';
import { cropFirstSheetCellIfNeeded } from './stage-probe.js';

export const makeEmptyCell = () => ({ rawDataUrl: '', dataUrl: '', img: null, bounds: null, anchor: null });
export const styleRefCacheKey = (refCat) => (
  refCat ? `${refCat.packId || ''}/${refCat.variantId || ''}:${refCat.thumbUrl || refCat.assetUrl || ''}` : ''
);

export function createStudioStore() {
  const proportionDemoCache = new Map();
  const styleDemoCache = new Map();
  const styleSwatchCache = new Map();
  const styleRefCatCache = new Map();
  const inflightLoads = new Map();

  async function loadCached(cacheMap, ns, key, loaderFn) {
    if (!key) return null;
    if (cacheMap.has(key)) return cacheMap.get(key);
    const taskKey = `${ns}:${key}`;
    if (inflightLoads.has(taskKey)) return inflightLoads.get(taskKey);
    const task = (async () => {
      const img = await loaderFn();
      if (img) cacheMap.set(key, img);
      return img;
    })();
    inflightLoads.set(taskKey, task);
    try {
      return await task;
    } finally {
      inflightLoads.delete(taskKey);
    }
  }

  return {
    createMode: 'batches',
    editingCat: null,
    proportionId: DEFAULT_PROPORTION_ID,
    styleId: 'cartoon',
    colorTouched: false,
    styleRefCat: null,
    refPhotos: [],
    activeRefPhotoIndex: 0,
    refTagBarOpen: false,
    refPhotoSeq: 0,
    activeBatch: 0,
    activeExtBatch: 3,
    batchPromptEdited: Array(BATCH_META.length).fill(false),
    batchPromptDrafts: Array(BATCH_META.length).fill(''),
    singlePromptEdited: false,
    cells: Array.from({ length: POSE_SLOTS.length }, makeEmptyCell),
    selectedCell: -1,
    singleCellPasteArmedUntil: 0,
    eraserActive: false,
    cellUndoMap: new Map(),
    walkWarning: '',
    lastPoseScales: {},
    normalizingPoses: false,
    normalizingPromise: null,
    lastNormalizedSig: '',
    stagePointer: { active: false, x: 130, y: 88 },
    singleCat: makeEmptyCell(),
    previewMode: 'idle',
    stageRaf: 0,
    bounceAt: 0,
    blinkNextAt: 0,
    blinkUntil: 0,
    hearts: [],

    getCellByKey(key) {
      return POSE_INDEX_BY_KEY[key] !== undefined ? this.cells[POSE_INDEX_BY_KEY[key]] : null;
    },
    hasStageUserCat() {
      return this.createMode === 'single' ? Boolean(this.singleCat?.img) : this.cells.some((c) => Boolean(c?.img));
    },
    pushCellUndo(idx, maxDepth = 20) {
      const cell = this.cells[idx];
      if (!cell || (!cell.dataUrl && !cell.rawDataUrl)) return;
      const list = this.cellUndoMap.get(idx) || [];
      list.push({ rawDataUrl: cell.rawDataUrl || '', dataUrl: cell.dataUrl || '', anchor: cell.anchor ? { ...cell.anchor } : null });
      if (list.length > maxDepth) list.shift();
      this.cellUndoMap.set(idx, list);
    },
    canUndoCell(idx) {
      return Boolean(this.cellUndoMap.get(idx)?.length);
    },
    popCellUndo(idx) {
      const list = this.cellUndoMap.get(idx);
      if (!list?.length) return null;
      const snap = list.pop();
      if (list.length === 0) this.cellUndoMap.delete(idx);
      return snap;
    },
    clearCellUndo(idx) {
      this.cellUndoMap.delete(idx);
    },
    ensureProportionDemoLoaded(proportionId = this.proportionId) {
      const p = getProportionPreset(proportionId);
      return loadCached(proportionDemoCache, 'prop', p.id, () => loadImage(p.demoUrl, true).catch(() => null));
    },
    ensureStyleSwatchLoaded(styleId = this.styleId) {
      const p = getStylePreset(styleId);
      return loadCached(styleSwatchCache, 'swatch', p.id, () => loadImage(p.swatchUrl || '/workshop/style-demos/swatch-cartoon.png', true).catch(() => null));
    },
    ensureStyleDemoLoaded(styleId = this.styleId) {
      const p = getStylePreset(styleId);
      return loadCached(styleDemoCache, 'demo', p.id, async () => (
        (await loadImage(p.demoUrl, true).catch(() => null)) || (await loadImage('/templates/dahei/thumbs/dahei.png', true).catch(() => null))
      ));
    },
    ensureStyleRefCatLoaded(refCat = this.styleRefCat) {
      if (!refCat) return Promise.resolve(null);
      return loadCached(styleRefCatCache, 'refcat', styleRefCacheKey(refCat), async () => {
        const raw = await loadImage(refCat.thumbUrl || refCat.assetUrl, true).catch(() => null);
        return cropFirstSheetCellIfNeeded(raw, refCat);
      });
    },
    ensureDemoThumbLoaded(styleId = this.styleId) {
      return this.styleRefCat ? this.ensureStyleRefCatLoaded(this.styleRefCat) : this.ensureStyleDemoLoaded(styleId);
    },
    getActiveStyleDemoImg(styleId = this.styleId) {
      if (this.styleRefCat) return styleRefCatCache.get(styleRefCacheKey(this.styleRefCat)) || null;
      const p = getStylePreset(styleId);
      return styleDemoCache.get(p.id) || (p.id === 'custom' ? styleDemoCache.get('cartoon') : null) || null;
    },
    clearAssetCaches() {
      proportionDemoCache.clear();
      styleDemoCache.clear();
      styleSwatchCache.clear();
      styleRefCatCache.clear();
    },
    resetForNewCat() {
      this.cellUndoMap.clear();
      Object.assign(this, {
        createMode: 'batches', editingCat: null, styleRefCat: null, proportionId: DEFAULT_PROPORTION_ID, colorTouched: false,
        refPhotos: [], activeRefPhotoIndex: 0, refTagBarOpen: false,
        cells: Array.from({ length: POSE_SLOTS.length }, makeEmptyCell),
        singleCat: makeEmptyCell(), lastNormalizedSig: '', lastPoseScales: {}, walkWarning: '',
        selectedCell: -1, singleCellPasteArmedUntil: 0, eraserActive: false, previewMode: 'idle',
        activeBatch: 0, activeExtBatch: 3,
        batchPromptEdited: Array(BATCH_META.length).fill(false),
        batchPromptDrafts: Array(BATCH_META.length).fill(''),
        singlePromptEdited: false,
      });
    },
  };
}

export const studioStore = createStudioStore();
