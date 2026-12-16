// 活体试播舞台无状态纯函数模块：多画风空态示范加载、动作帧选择、微倾角跳跃与动画循环

import { getProportionPreset, getStylePreset, POSE_SLOTS, POSE_INDEX_BY_KEY, loadImage } from './prompt-kit.js';
import {
  getCachedDemoBounds, cropFirstSheetCellIfNeeded, computeSpriteBox, drawContactShadow, drawStageCat,
} from './stage-probe.js';

const YARN_STAGE_DURATIONS = [0.28, 0.25, 0.26, 0.28];
const YARN_TOTAL_DUR = YARN_STAGE_DURATIONS.reduce((a, b) => a + b, 0);
const CLASS_B_PREVIEW_MODES = new Set(['hold', 'wave', 'jump']);
const LEAP_TILT_MAX_RAD = (5 * Math.PI) / 180;
const WALK_RIGHT_KEYS = ['walk_right_0', 'walk_right_1', 'walk_right_2', 'walk_right_3', 'walk_right_4', 'walk_right_5', 'walk_right_6', 'walk_right_7'];
const WALK_LEFT_KEYS = ['walk_left_0', 'walk_left_1', 'walk_left_2', 'walk_left_3', 'walk_left_4', 'walk_left_5', 'walk_left_6', 'walk_left_7'];
const YARN_KEYS = ['yarn_0', 'yarn_1', 'yarn_2', 'yarn_3'];
const GAZE_KEYS = ['gaze_up', 'gaze_right', 'gaze_down', 'gaze_left', 'gaze_ur', 'gaze_dr', 'gaze_dl', 'gaze_ul'];
const JUMP_EXT_KEYS = ['jump_rise', 'jump_apex', 'jump_fall', 'jump_land'];

const resolveDom = (ctx) => ctx?.$ || ((id) => document.getElementById(id));
export const getCellByKeyFromState = (state, key) => (POSE_INDEX_BY_KEY[key] !== undefined ? state.cells[POSE_INDEX_BY_KEY[key]] : null);
export const hasStageUserCatFromState = (state) => (
  state.createMode === 'single' ? Boolean(state.singleCat?.img) : state.cells.some((c) => Boolean(c?.img))
);
export const styleRefCacheKey = (refCat) => (
  refCat ? `${refCat.packId || ''}/${refCat.variantId || ''}:${refCat.thumbUrl || refCat.assetUrl || ''}` : ''
);

async function loadCachedAsset(state, cacheObj, mapField, cacheKey, loaderFn) {
  if (cacheObj[cacheKey]) return cacheObj[cacheKey];
  if (!state[mapField]) state[mapField] = new Map();
  const loadingMap = state[mapField];
  if (loadingMap.has(cacheKey)) return loadingMap.get(cacheKey);
  const task = (async () => {
    const img = await loaderFn();
    if (img) cacheObj[cacheKey] = img;
    return img;
  })();
  loadingMap.set(cacheKey, task);
  try {
    return await task;
  } finally {
    loadingMap.delete(cacheKey);
  }
}

export async function ensureStyleRefCatLoadedPanel(state, refCat = state.styleRefCat) {
  if (!refCat) return null;
  const cKey = styleRefCacheKey(refCat);
  return loadCachedAsset(state, state.styleRefCatImgs, '_styleRefLoadMap', cKey, async () => {
    const raw = await loadImage(refCat.thumbUrl || refCat.assetUrl, true).catch(() => null);
    return cropFirstSheetCellIfNeeded(raw, refCat);
  });
}

export async function ensureProportionDemoLoadedPanel(state, proportionId = state.proportionId) {
  const preset = getProportionPreset(proportionId);
  return loadCachedAsset(state, state.proportionDemoImgs, '_propLoadMap', preset.id, () => (
    loadImage(preset.demoUrl, true).catch(() => null)
  ));
}

export async function ensureStyleSwatchLoadedPanel(state, styleId = state.styleId) {
  const preset = getStylePreset(styleId);
  return loadCachedAsset(state, state.styleSwatchImgs, '_styleSwatchLoadMap', preset.id, () => (
    loadImage(preset.swatchUrl || '/workshop/style-demos/swatch-cartoon.png', true).catch(() => null)
  ));
}

export async function ensureStyleDemoLoadedPanel(state, styleId = state.styleId) {
  const preset = getStylePreset(styleId);
  return loadCachedAsset(state, state.styleDemoImgs, '_styleDemoLoadMap', preset.id, async () => (
    (await loadImage(preset.demoUrl, true).catch(() => null))
    || (await loadImage('/templates/dahei/thumbs/dahei.png', true).catch(() => null))
  ));
}

export const ensureDemoThumbLoadedPanel = (state, styleId = state.styleId) => (
  state.styleRefCat ? ensureStyleRefCatLoadedPanel(state, state.styleRefCat) : ensureStyleDemoLoadedPanel(state, styleId)
);

export function getActiveStyleDemoImg(state, styleId = state.styleId) {
  if (state.styleRefCat) return state.styleRefCatImgs[styleRefCacheKey(state.styleRefCat)] || null;
  const preset = getStylePreset(styleId);
  return state.styleDemoImgs[preset.id] || (preset.id === 'custom' ? state.styleDemoImgs.cartoon : null) || null;
}

export function isPreviewModeUploadedPanel(state, modeId) {
  const hasPose = (k) => Boolean(getCellByKeyFromState(state, k)?.img);
  const countKeys = (keys) => keys.reduce((n, k) => n + (hasPose(k) ? 1 : 0), 0);
  const anyFilled = state.cells.some((c) => Boolean(c?.img));
  switch (modeId) {
    case 'idle': return anyFilled;
    case 'walk':
    case 'run': return countKeys(WALK_RIGHT_KEYS) >= 2 || countKeys(WALK_LEFT_KEYS) >= 2;
    case 'yarn': return countKeys(YARN_KEYS) >= 2;
    case 'gaze': return countKeys(GAZE_KEYS) >= 2 || hasPose('gaze_right') || hasPose('gaze_left');
    case 'read': return hasPose('read');
    case 'sleep': return hasPose('sleep');
    case 'wave': return hasPose('wave');
    case 'jump': return hasPose('jump') || countKeys(JUMP_EXT_KEYS) >= 2;
    case 'hold': return hasPose('hold');
    default: return anyFilled;
  }
}

export function triggerStageBouncePanel(state) {
  state.bounceAt = performance.now();
  state.hearts.push({ x: 130 + (Math.random() - 0.5) * 34, y: 52, born: state.bounceAt });
  if (state.hearts.length > 6) state.hearts.shift();
}

function pickGazeSprite(state, base, angleRad) {
  const hasK = (k) => {
    const c = getCellByKeyFromState(state, k);
    return c?.img ? c : null;
  };
  const tryKey = (k, mirrorKey = '') => {
    const hit = hasK(k);
    if (hit) return { img: hit.img, bounds: hit.bounds, key: k, flip: false, isFallbackSingle: false };
    const mirrored = mirrorKey ? hasK(mirrorKey) : null;
    if (mirrored) return { img: mirrored.img, bounds: mirrored.bounds, key: mirrorKey, flip: true, isFallbackSingle: false };
    return null;
  };
  const oct = ((Math.round(angleRad / (Math.PI / 4)) % 8) + 8) % 8;
  const plans = [
    [['gaze_right', 'gaze_left'], ['gaze_ur', 'gaze_ul'], ['gaze_dr', 'gaze_dl']],
    [['gaze_dr', 'gaze_dl'], ['gaze_right', 'gaze_left'], ['gaze_down', '']],
    [['gaze_down', ''], ['gaze_dr', ''], ['gaze_dl', '']],
    [['gaze_dl', 'gaze_dr'], ['gaze_left', 'gaze_right'], ['gaze_down', '']],
    [['gaze_left', 'gaze_right'], ['gaze_ul', 'gaze_ur'], ['gaze_dl', 'gaze_dr']],
    [['gaze_ul', 'gaze_ur'], ['gaze_left', 'gaze_right'], ['gaze_up', '']],
    [['gaze_up', ''], ['gaze_ur', ''], ['gaze_ul', '']],
    [['gaze_ur', 'gaze_ul'], ['gaze_up', ''], ['gaze_right', 'gaze_left']],
  ];
  for (const [k, mk] of plans[oct]) {
    const found = tryKey(k, mk);
    if (found) return found;
  }
  return { img: base.img, bounds: base.bounds, flip: false, isFallbackSingle: true };
}

export function pickStageSpritePanel(state, now, t, W = 260) {
  if (state.createMode === 'single') {
    return state.singleCat.img
      ? { img: state.singleCat.img, bounds: state.singleCat.bounds, flip: false, isFallbackSingle: true, isSingleMode: true }
      : null;
  }
  const hasK = (k) => {
    const c = getCellByKeyFromState(state, k);
    return c?.img ? c : null;
  };
  const baseKey = hasK('idle_open') ? 'idle_open' : (POSE_SLOTS.find((s) => Boolean(state.cells[s.index]?.img))?.key || '');
  const base = baseKey ? getCellByKeyFromState(state, baseKey) : null;
  if (!base?.img) return null;

  const mode = state.previewMode || 'idle';
  if (mode !== 'idle' && !isPreviewModeUploadedPanel(state, mode)) {
    return {
      img: base.img, bounds: base.bounds, key: baseKey, flip: false,
      isFallbackSingle: true, isUnuploaded: true, unuploadedClass: CLASS_B_PREVIEW_MODES.has(mode) ? 'B' : 'A',
    };
  }
  const pickK = (k, altK = 'idle_open') => (
    hasK(k) ? { cell: hasK(k), key: k } : (hasK(altK) ? { cell: hasK(altK), key: altK } : { cell: base, key: baseKey })
  );

  if (mode === 'walk' || mode === 'run') {
    const [freq, fps] = mode === 'run' ? [2.15, 11.2] : [1.20, 8.2];
    const dirRight = Math.cos(t * freq) >= 0;
    const rightSeq = WALK_RIGHT_KEYS.map(hasK).filter(Boolean);
    const leftSeq = WALK_LEFT_KEYS.map(hasK).filter(Boolean);
    const stepIdx = Math.floor(t * fps);
    const [pri, sec] = dirRight ? [rightSeq, leftSeq] : [leftSeq, rightSeq];
    if (pri.length >= 2) {
      const c = pri[stepIdx % pri.length];
      return { img: c.img, bounds: c.bounds, flip: false, isFallbackSingle: false, multiStep: true };
    }
    if (sec.length >= 2) {
      const c = sec[stepIdx % sec.length];
      return { img: c.img, bounds: c.bounds, flip: true, isFallbackSingle: false, multiStep: true };
    }
    return {
      img: base.img, bounds: base.bounds, key: baseKey, flip: false,
      isFallbackSingle: true, isUnuploaded: true, unuploadedClass: 'A',
    };
  }
  if (mode === 'read' || mode === 'hold' || mode === 'sleep') {
    const c = hasK(mode) || base;
    return { img: c.img, bounds: c.bounds, key: hasK(mode) ? mode : baseKey, flip: false, isFallbackSingle: false };
  }
  if (mode === 'yarn') {
    const yarnFrames = YARN_KEYS.map(hasK);
    let rem = ((t % YARN_TOTAL_DUR) + YARN_TOTAL_DUR) % YARN_TOTAL_DUR;
    let phaseIdx = 0;
    for (let i = 0; i < 4; i++) {
      if (rem < YARN_STAGE_DURATIONS[i]) {
        phaseIdx = i;
        break;
      }
      rem -= YARN_STAGE_DURATIONS[i];
    }
    let pickIdx = yarnFrames[phaseIdx] ? phaseIdx : -1;
    for (let j = phaseIdx - 1; pickIdx < 0 && j >= 0; j--) {
      if (yarnFrames[j]) pickIdx = j;
    }
    if (pickIdx < 0) pickIdx = yarnFrames.findIndex(Boolean);
    const avail = (pickIdx >= 0 && yarnFrames[pickIdx]) || base;
    const usedKey = (pickIdx >= 0 && yarnFrames[pickIdx]) ? YARN_KEYS[pickIdx] : baseKey;
    return {
      img: avail.img, bounds: avail.bounds, key: usedKey, flip: false,
      isFallbackSingle: false, hasRealYarn: true, yarnPhase: phaseIdx,
    };
  }
  if (mode === 'gaze') {
    const ptr = state.stagePointer;
    const [tx, ty] = ptr.active ? [ptr.x, ptr.y] : [W / 2 + Math.cos(t * 1.25) * 76, 78 + Math.sin(t * 1.25) * 52];
    const [dx, dy] = [tx - W / 2, ty - 86];
    if (Math.hypot(dx, dy) < 10) {
      return { img: base.img, bounds: base.bounds, key: baseKey, flip: false, isFallbackSingle: false, gazeTarget: { x: tx, y: ty } };
    }
    return { ...pickGazeSprite(state, base, Math.atan2(dy, dx)), gazeTarget: { x: tx, y: ty } };
  }
  if (mode === 'wave') {
    const cyc = ((t % 2.4) + 2.4) % 2.4;
    let chosen = base;
    let chosenKey = baseKey;
    let waveStage = 'rest';
    if (cyc < 0.42) {
      waveStage = 'start';
      chosen = hasK('idle_open') || base;
      chosenKey = hasK('idle_open') ? 'idle_open' : baseKey;
    } else if (cyc < 1.56) {
      waveStage = 'wave';
      const p = pickK('wave');
      chosen = p.cell;
      chosenKey = p.key;
    } else if (cyc < 1.84) {
      waveStage = 'blink';
      const p = hasK('idle_blink') ? { cell: hasK('idle_blink'), key: 'idle_blink' } : pickK('wave');
      chosen = p.cell;
      chosenKey = p.key;
    } else {
      chosen = hasK('idle_open') || base;
      chosenKey = hasK('idle_open') ? 'idle_open' : baseKey;
    }
    return { img: chosen.img, bounds: chosen.bounds, key: chosenKey, flip: false, isFallbackSingle: false, waveStage };
  }
  if (mode === 'jump') {
    const cyc = ((t % 4.2) + 4.2) % 4.2;
    const coreJumpC = hasK('jump');
    const riseC = hasK('jump_rise') || coreJumpC;
    const riseKey = hasK('jump_rise') ? 'jump_rise' : (coreJumpC ? 'jump' : baseKey);
    const apexC = hasK('jump_apex') || riseC;
    const apexKey = hasK('jump_apex') ? 'jump_apex' : riseKey;
    const fallC = hasK('jump_fall') || apexC;
    const fallKey = hasK('jump_fall') ? 'jump_fall' : apexKey;
    const landC = hasK('jump_land');
    const hasArcLeap = Boolean(hasK('jump_rise') || hasK('jump_apex') || hasK('jump_fall'));
    const isFirstHop = cyc < 0.85;
    const isRightLeap = cyc >= 0.85 && cyc < 2.10;
    const isSecondHop = cyc >= 2.10 && cyc < 2.95;

    if (isFirstHop || isSecondHop) {
      const u = (isFirstHop ? cyc : (cyc - 2.10)) / 0.85;
      let chosen = base;
      let chosenKey = baseKey;
      let jumpStage = 'rest';
      if (u < 0.14) {
        jumpStage = 'prep';
      } else if (u < 0.68) {
        jumpStage = 'hop';
        if (coreJumpC) {
          chosen = coreJumpC;
          chosenKey = 'jump';
        }
      }
      return {
        img: chosen.img, bounds: chosen.bounds, key: chosenKey, flip: false, isFallbackSingle: !coreJumpC,
        jumpKind: 'hop', jumpStage, jumpProgress: u, jumpXOffset: isFirstHop ? -24 : 24, hasRealLand: false,
      };
    }
    const dir = isRightLeap ? 1 : -1;
    const u = (isRightLeap ? (cyc - 0.85) : (cyc - 2.95)) / 1.25;
    const [fromX, toX] = isRightLeap ? [-24, 24] : [24, -24];
    let chosen = base;
    let chosenKey = baseKey;
    let jumpStage = 'rest';
    let xOff = toX;
    if (u < 0.10) {
      jumpStage = 'prep';
      xOff = fromX;
    } else if (u < 0.72) {
      jumpStage = 'leap';
      const airT = (u - 0.10) / 0.62;
      xOff = fromX + (toX - fromX) * airT;
      if (airT < 0.34 && riseC) {
        chosen = riseC;
        chosenKey = riseKey;
      } else if (airT < 0.68 && apexC) {
        chosen = apexC;
        chosenKey = apexKey;
      } else if (fallC) {
        chosen = fallC;
        chosenKey = fallKey;
      }
    } else if (u < 0.88) {
      jumpStage = 'land';
      if (landC) {
        chosen = landC;
        chosenKey = 'jump_land';
      }
    }
    return {
      img: chosen.img, bounds: chosen.bounds, key: chosenKey,
      flip: (jumpStage === 'prep' || jumpStage === 'rest') ? false : (hasArcLeap && dir < 0),
      isFallbackSingle: !riseC && !apexC, jumpKind: 'leap', jumpStage, jumpDir: dir,
      jumpProgress: u, jumpXOffset: xOff, hasRealLand: Boolean(landC), hasArcLeap,
    };
  }

  if (now < state.blinkUntil && hasK('idle_blink')) {
    const bl = hasK('idle_blink');
    return { img: bl.img, bounds: bl.bounds, key: 'idle_blink', flip: false, isFallbackSingle: false };
  }
  const cyc = Math.floor(t / 3.8) % 5;
  if (cyc === 2 && hasK('tilt')) return { img: hasK('tilt').img, bounds: hasK('tilt').bounds, key: 'tilt', flip: false, isFallbackSingle: false };
  if (cyc === 4 && hasK('gaze_up')) return { img: hasK('gaze_up').img, bounds: hasK('gaze_up').bounds, key: 'gaze_up', flip: false, isFallbackSingle: false };
  return { img: base.img, bounds: base.bounds, key: baseKey, flip: false, isFallbackSingle: !hasK('idle_blink') };
}

function drawFloatingHearts(canvasCtx, state, now, isDark) {
  state.hearts = state.hearts.filter((p) => now - p.born < 850);
  for (const p of state.hearts) {
    const age = (now - p.born) / 850;
    canvasCtx.globalAlpha = 1 - age;
    canvasCtx.fillStyle = isDark ? '#DF8B7C' : '#C46858';
    canvasCtx.font = '13px -apple-system, sans-serif';
    canvasCtx.fillText('♥', p.x, p.y - age * 22);
    canvasCtx.globalAlpha = 1;
  }
}

export function renderStageFramePanel(ctx, canvasCtx, W, H, now, darkMq = null) {
  const { state } = ctx;
  canvasCtx.clearRect(0, 0, W, H);
  ctx.syncStageChrome?.();
  if (now >= state.blinkNextAt) {
    state.blinkUntil = now + 170;
    state.blinkNextAt = now + 2900 + Math.random() * 1700;
  }
  const t = now / 1000;
  const sp = pickStageSpritePanel(state, now, t, W);
  const rootTheme = document.documentElement.dataset.theme;
  const isDark = rootTheme === 'dark' || (!rootTheme && Boolean(darkMq?.matches));

  if (!sp) {
    const preset = getStylePreset(state.styleId);
    const demoImg = getActiveStyleDemoImg(state, preset.id);
    if (!demoImg) return false;
    const br = Math.sin(t * 2.1);
    let [scaleX, scaleY, liftY] = [1 - br * 0.010, 1 + br * 0.016, 0];
    const dt = (now - state.bounceAt) / 1000;
    if (state.bounceAt > 0 && dt >= 0 && dt < 0.75) {
      const env = Math.exp(-6.2 * dt);
      const wv = Math.sin(dt * 21);
      scaleY += wv * env * 0.12;
      scaleX -= wv * env * 0.09;
      liftY += Math.max(0, Math.sin(dt * 11)) * env * 10;
    }
    const box = computeSpriteBox(demoImg, getCachedDemoBounds(demoImg));
    drawContactShadow(canvasCtx, box, { cx: W / 2, groundY: 156, liftY, scaleX, flip: false, isDark });
    const prevSmooth = canvasCtx.imageSmoothingEnabled;
    if (!state.styleRefCat && preset.id === 'pixel') canvasCtx.imageSmoothingEnabled = false;
    try {
      drawStageCat(canvasCtx, box, demoImg, { cx: W / 2, groundY: 156, liftY, scaleX, scaleY, tilt: 0, flip: false, isHold: false });
    } finally {
      canvasCtx.imageSmoothingEnabled = prevSmooth;
    }
    drawFloatingHearts(canvasCtx, state, now, isDark);
    return true;
  }

  let [cx, groundY, liftY, scaleX, scaleY, tilt] = [W / 2, 156, 0, 1, 1, 0];
  const mode = sp.isSingleMode ? 'single' : state.previewMode;
  if (mode === 'single') {
    scaleY = 1 + Math.sin(t * 1.9) * 0.008;
    scaleX = 1;
  } else if (sp.isUnuploaded) {
    if (mode === 'hold') {
      liftY = 22;
    } else if (mode === 'wave') {
      const br = Math.sin((t / 2.4) * Math.PI * 2);
      scaleY = 1 + br * 0.012;
      scaleX = 1 - br * 0.006;
    } else if (mode === 'jump') {
      const cyc = ((t % 1.6) + 1.6) % 1.6;
      if (cyc < 0.55) {
        const s = Math.sin((cyc / 0.55) * Math.PI);
        liftY = s * 10;
        scaleY = 1 + s * 0.018;
        scaleX = 1 - s * 0.014;
      } else {
        const br = Math.sin(t * 2.1);
        scaleY = 1 + br * 0.010;
        scaleX = 1 - br * 0.005;
      }
    } else {
      const br = Math.sin(t * 2.1);
      scaleY = 1 + br * 0.012;
      scaleX = 1 - br * 0.006;
    }
  } else if (mode === 'walk' || mode === 'run') {
    const isRun = mode === 'run';
    const [freq, stepFreq, span, hop] = isRun
      ? [2.15, 11.2, 66, sp.multiStep ? 0 : 10]
      : [1.20, 8.2, 54, sp.multiStep ? 0 : 5];
    cx = W / 2 + Math.sin(t * freq) * span;
    liftY = sp.multiStep ? 0 : Math.abs(Math.sin(t * stepFreq)) * hop;
    tilt = sp.multiStep ? 0 : Math.sin(t * stepFreq) * (isRun ? 0.05 : 0.035);
  } else if (mode === 'jump') {
    cx = W / 2 + (sp.jumpXOffset || 0);
    const u = sp.jumpProgress ?? 0;
    if (sp.jumpKind === 'hop') {
      if (u < 0.14) {
        const k = Math.sin((u / 0.14) * Math.PI);
        scaleX = 1 + k * 0.05;
        scaleY = 1 - k * 0.055;
      } else if (u < 0.68) {
        liftY = Math.sin(((u - 0.14) / 0.54) * Math.PI) * 16;
        scaleX = 0.98;
        scaleY = 1.03;
      } else if (u < 0.86) {
        const k = Math.sin(((u - 0.68) / 0.18) * Math.PI);
        scaleX = 1 + k * 0.055;
        scaleY = 1 - k * 0.055;
      }
    } else if (u < 0.10) {
      const k = Math.sin((u / 0.10) * Math.PI);
      scaleX = 1 + k * 0.09;
      scaleY = 1 - k * 0.095;
    } else if (u < 0.72) {
      const airT = (u - 0.10) / 0.62;
      liftY = Math.sin(airT * Math.PI) * 42;
      scaleX = 0.95;
      scaleY = 1.05;
      if (!sp.hasArcLeap) tilt = (sp.jumpDir || 0) * LEAP_TILT_MAX_RAD * Math.sin(airT * Math.PI);
    } else if (u < 0.88) {
      const landT = (u - 0.72) / 0.16;
      const k = Math.sin(landT * Math.PI) * Math.exp(-landT * 1.4);
      scaleX = 1 + k * 0.11;
      scaleY = 1 - k * 0.10;
    }
  } else if (mode === 'hold') {
    liftY = 22;
    tilt = Math.sin(t * 3.1) * 0.13;
    scaleY = 1.03;
    scaleX = 0.97;
  } else if (mode === 'wave') {
    const br = Math.sin((t / 2.4) * Math.PI * 2);
    scaleY = 1 + br * 0.013;
    scaleX = 1 - br * 0.008;
  } else if (mode === 'read') {
    const br = Math.sin(t * 1.8);
    scaleX = 1 + br * 0.012;
    scaleY = 1 - br * 0.012;
  } else if (mode === 'sleep') {
    const br = Math.sin(t * 1.6);
    scaleX = 1 + br * 0.014;
    scaleY = 1 - br * 0.014;
  } else if (mode === 'yarn') {
    const br = Math.sin((t / YARN_TOTAL_DUR) * Math.PI * 2);
    scaleY = 1 + br * 0.01;
    scaleX = 1 - br * 0.007;
  } else {
    const br = Math.sin(t * 2.1);
    scaleY = 1 + br * 0.012;
    scaleX = 1 - br * 0.006;
  }

  const dt = (now - state.bounceAt) / 1000;
  if (!sp.isSingleMode && state.bounceAt > 0 && dt >= 0 && dt < 0.75) {
    const env = Math.exp(-6.2 * dt);
    const wv = Math.sin(dt * 21);
    scaleY += wv * env * 0.15;
    scaleX -= wv * env * 0.11;
    liftY += Math.max(0, Math.sin(dt * 11)) * env * 13;
  }
  const box = computeSpriteBox(sp.img, sp.bounds);
  drawContactShadow(canvasCtx, box, { cx, groundY, liftY, scaleX, flip: sp.flip, isDark });
  drawStageCat(canvasCtx, box, sp.img, { cx, groundY, liftY, scaleX, scaleY, tilt, flip: sp.flip, isHold: mode === 'hold' });

  if (mode === 'gaze' && sp.gazeTarget && !sp.isUnuploaded) {
    canvasCtx.save();
    canvasCtx.strokeStyle = isDark ? 'rgba(189, 210, 191, 0.65)' : 'rgba(90, 107, 92, 0.55)';
    canvasCtx.fillStyle = isDark ? 'rgba(189, 210, 191, 0.22)' : 'rgba(90, 107, 92, 0.18)';
    canvasCtx.lineWidth = 1.4;
    canvasCtx.beginPath();
    canvasCtx.arc(sp.gazeTarget.x, sp.gazeTarget.y, 5, 0, Math.PI * 2);
    canvasCtx.fill();
    canvasCtx.stroke();
    canvasCtx.restore();
  }
  if (mode === 'sleep' && !sp.isUnuploaded) {
    const zp = (t * 0.7) % 1;
    canvasCtx.fillStyle = isDark ? 'rgba(210, 224, 212, 0.88)' : 'rgba(80, 96, 83, 0.82)';
    canvasCtx.font = '600 12px -apple-system, system-ui, sans-serif';
    canvasCtx.globalAlpha = Math.sin(zp * Math.PI);
    canvasCtx.fillText('z Z', cx + 32 + zp * 10, groundY - 96 - zp * 18);
    canvasCtx.globalAlpha = 1;
  }
  drawFloatingHearts(canvasCtx, state, now, isDark);
  return true;
}

function prepareStageCanvas(cv, W, H, prevDpr = 0) {
  const c2d = cv?.getContext('2d');
  if (!c2d) return null;
  const dpr = Math.min(3, Math.max(1, (typeof window !== 'undefined' && window.devicePixelRatio) || 1));
  const [pw, ph] = [Math.round(W * dpr), Math.round(H * dpr)];
  if (dpr !== prevDpr || cv.width !== pw || cv.height !== ph) [cv.width, cv.height] = [pw, ph];
  c2d.setTransform(dpr, 0, 0, dpr, 0, 0);
  c2d.imageSmoothingEnabled = true;
  c2d.imageSmoothingQuality = 'high';
  return { c2d, dpr };
}

export function redrawStageImmediatePanel(ctx) {
  const $ = resolveDom(ctx);
  const cv = $('live-cat-canvas');
  if (!cv || $('panel-create')?.hidden) return;
  const ready = prepareStageCanvas(cv, 260, 176);
  if (!ready) return;
  const darkMq = typeof window !== 'undefined' ? window.matchMedia?.('(prefers-color-scheme: dark)') : null;
  renderStageFramePanel(ctx, ready.c2d, 260, 176, performance.now(), darkMq);
}

export function startLiveStageLoopPanel(ctx) {
  const $ = resolveDom(ctx);
  const { state } = ctx;
  cancelAnimationFrame(state.stageRaf);
  const cv = $('live-cat-canvas');
  if (!cv) return;
  cv.style.width = '260px';
  cv.style.height = '176px';
  const darkMq = window.matchMedia?.('(prefers-color-scheme: dark)');
  let curDpr = prepareStageCanvas(cv, 260, 176)?.dpr || 0;
  state.blinkNextAt = performance.now() + 2500;
  const tick = (now) => {
    state.stageRaf = requestAnimationFrame(tick);
    if ($('panel-create')?.hidden) return;
    const ready = prepareStageCanvas(cv, 260, 176, curDpr);
    if (!ready) return;
    curDpr = ready.dpr;
    renderStageFramePanel(ctx, ready.c2d, 260, 176, now, darkMq);
  };
  state.stageRaf = requestAnimationFrame(tick);
}
