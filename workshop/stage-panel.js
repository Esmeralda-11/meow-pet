// 活体试播舞台面板模块：消费后端权威锚点、步态警告展示、动作帧调度与动画循环（窄依赖：{ studio, ui }）

import { getStylePreset, POSE_SLOTS, POSE_INDEX_BY_KEY, PREVIEW_MODES, h } from './prompt-kit.js';
import { getCachedDemoBounds, computeSpriteBox, drawContactShadow, drawStageCat } from './stage-probe.js';

const YARN_STAGE_DURATIONS = [0.28, 0.25, 0.26, 0.28];
const YARN_TOTAL_DUR = YARN_STAGE_DURATIONS.reduce((a, b) => a + b, 0);
const CLASS_B_PREVIEW_MODES = new Set(['hold', 'wave', 'jump']);
const LEAP_TILT_MAX_RAD = (5 * Math.PI) / 180;
const WALK_RIGHT_KEYS = ['walk_right_0', 'walk_right_1', 'walk_right_2', 'walk_right_3', 'walk_right_4', 'walk_right_5', 'walk_right_6', 'walk_right_7'];
const WALK_LEFT_KEYS = ['walk_left_0', 'walk_left_1', 'walk_left_2', 'walk_left_3', 'walk_left_4', 'walk_left_5', 'walk_left_6', 'walk_left_7'];
const YARN_KEYS = ['yarn_0', 'yarn_1', 'yarn_2', 'yarn_3'];
const GAZE_KEYS = ['gaze_up', 'gaze_right', 'gaze_down', 'gaze_left', 'gaze_ur', 'gaze_dr', 'gaze_dl', 'gaze_ul'];
const JUMP_EXT_KEYS = ['jump_rise', 'jump_apex', 'jump_fall', 'jump_land'];

const resolveDom = (deps) => deps?.ui?.$ || ((id) => document.getElementById(id));
const getCellByKey = (studio, key) => (POSE_INDEX_BY_KEY[key] !== undefined ? studio.cells[POSE_INDEX_BY_KEY[key]] : null);
const hasStageUserCat = (studio) => (
  studio.createMode === 'single' ? Boolean(studio.singleCat?.img) : studio.cells.some((c) => Boolean(c?.img))
);

export function formatWalkStageNote(walkWarning) {
  if (walkWarning === 'frozen') return '步态帧腿部未迈动';
  if (walkWarning === 'no_swap') return '步态帧缺少左右脚交替';
  return '';
}

export function isPreviewModeUploadedPanel(studio, modeId) {
  const hasPose = (k) => Boolean(getCellByKey(studio, k)?.img);
  const countKeys = (keys) => keys.reduce((n, k) => n + (hasPose(k) ? 1 : 0), 0);
  const anyFilled = studio.cells.some((c) => Boolean(c?.img));
  switch (modeId) {
    case 'idle': return anyFilled;
    case 'walk':
    case 'run': return countKeys(WALK_RIGHT_KEYS) >= 2 || countKeys(WALK_LEFT_KEYS) >= 2;
    case 'yarn': return countKeys(YARN_KEYS) >= 2;
    case 'gaze': return countKeys(GAZE_KEYS) >= 2 || hasPose('gaze_right') || hasPose('gaze_left');
    case 'read':
    case 'sleep':
    case 'wave':
    case 'hold': return hasPose(modeId);
    case 'jump': return hasPose('jump') || countKeys(JUMP_EXT_KEYS) >= 2;
    default: return anyFilled;
  }
}

export function triggerStageBouncePanel(studio) {
  studio.bounceAt = performance.now();
  studio.hearts.push({ x: 130 + (Math.random() - 0.5) * 34, y: 52, born: studio.bounceAt });
  if (studio.hearts.length > 6) studio.hearts.shift();
}

export function syncStageChromePanel(deps) {
  const $ = resolveDom(deps);
  const { studio } = deps;
  const hasUserCat = hasStageUserCat(studio);
  const preset = getStylePreset(studio.styleId);
  const demoImg = studio.getActiveStyleDemoImg?.(preset.id) || null;
  const emptyEl = $('stage-empty-hint');
  if (emptyEl) emptyEl.hidden = hasUserCat || Boolean(demoImg);

  const motionBar = $('stage-motion-bar');
  if (motionBar) {
    const hideMotion = !hasUserCat || studio.createMode === 'single';
    motionBar.hidden = hideMotion;
    if (!hideMotion && motionBar.children) {
      for (const btn of motionBar.children) {
        const mid = btn.dataset?.mode || btn.getAttribute?.('data-mode') || '';
        if (mid) btn.classList.toggle('is-unfilled', !isPreviewModeUploadedPanel(studio, mid));
      }
    }
  }
  const noteEl = $('stage-hint-note');
  if (noteEl) {
    const styleLabel = studio.styleRefCat ? `沿用：${studio.styleRefCat.name}` : preset.label;
    const walkNote = hasUserCat && studio.createMode === 'batches' ? formatWalkStageNote(studio.walkWarning) : '';
    const nextNote = !hasUserCat ? `画风示范 · ${styleLabel}` : walkNote;
    if (noteEl.textContent !== nextNote) noteEl.textContent = nextNote;
    noteEl.hidden = !nextNote;
  }
}

export function renderMotionPillsPanel(deps) {
  const $ = resolveDom(deps);
  const { studio } = deps;
  const wrap = $('stage-motion-bar');
  if (!wrap) return;
  wrap.innerHTML = '';
  const checkUnfilled = studio.createMode === 'batches' && hasStageUserCat(studio);
  for (const m of PREVIEW_MODES) {
    const unfilled = checkUnfilled && !isPreviewModeUploadedPanel(studio, m.id);
    const pill = h('button', {
      type: 'button', 'data-mode': m.id,
      className: `motion-pill${studio.previewMode === m.id ? ' is-active' : ''}${unfilled ? ' is-unfilled' : ''}`,
      onclick: () => {
        studio.previewMode = m.id;
        renderMotionPillsPanel(deps);
        triggerStageBouncePanel(studio);
      },
    }, m.label);
    if (pill.dataset) pill.dataset.mode = m.id;
    wrap.appendChild(pill);
  }
  syncStageChromePanel(deps);
}

const cellSprite = (cell, extra = {}) => ({
  img: cell.img, bounds: cell.bounds, anchor: cell.anchor || null, flip: false, isFallbackSingle: false, ...extra,
});

function pickGazeSprite(studio, base, angleRad) {
  const hasK = (k) => { const c = getCellByKey(studio, k); return c?.img ? c : null; };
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
    const hit = hasK(k);
    if (hit) return cellSprite(hit, { key: k });
    const mirrored = mk ? hasK(mk) : null;
    if (mirrored) return cellSprite(mirrored, { key: mk, flip: true });
  }
  return cellSprite(base, { isFallbackSingle: true });
}

export function pickStageSpritePanel(studio, now, t, W = 260) {
  if (studio.createMode === 'single') {
    return studio.singleCat?.img ? cellSprite(studio.singleCat, { isFallbackSingle: true, isSingleMode: true }) : null;
  }
  const hasK = (k) => { const c = getCellByKey(studio, k); return c?.img ? c : null; };
  const baseKey = hasK('idle_open') ? 'idle_open' : (POSE_SLOTS.find((s) => Boolean(studio.cells[s.index]?.img))?.key || '');
  const base = baseKey ? getCellByKey(studio, baseKey) : null;
  if (!base?.img) return null;

  const mode = studio.previewMode || 'idle';
  if (mode !== 'idle' && !isPreviewModeUploadedPanel(studio, mode)) {
    return cellSprite(base, { key: baseKey, isFallbackSingle: true, isUnuploaded: true, unuploadedClass: CLASS_B_PREVIEW_MODES.has(mode) ? 'B' : 'A' });
  }
  const pickK = (k, altK = 'idle_open') => (
    hasK(k) ? { cell: hasK(k), key: k } : (hasK(altK) ? { cell: hasK(altK), key: altK } : { cell: base, key: baseKey })
  );

  if (mode === 'walk' || mode === 'run') {
    const [freq, fps] = mode === 'run' ? [2.15, 11.2] : [1.20, 8.2];
    const [rightSeq, leftSeq] = [WALK_RIGHT_KEYS.map(hasK).filter(Boolean), WALK_LEFT_KEYS.map(hasK).filter(Boolean)];
    const [pri, sec] = Math.cos(t * freq) >= 0 ? [rightSeq, leftSeq] : [leftSeq, rightSeq];
    const stepIdx = Math.floor(t * fps);
    if (pri.length >= 2) return cellSprite(pri[stepIdx % pri.length], { multiStep: true });
    if (sec.length >= 2) return cellSprite(sec[stepIdx % sec.length], { flip: true, multiStep: true });
    return cellSprite(base, { key: baseKey, isFallbackSingle: true, isUnuploaded: true, unuploadedClass: 'A' });
  }
  if (mode === 'read' || mode === 'hold' || mode === 'sleep') {
    return cellSprite(hasK(mode) || base, { key: hasK(mode) ? mode : baseKey });
  }
  if (mode === 'yarn') {
    const yarnFrames = YARN_KEYS.map(hasK);
    let rem = ((t % YARN_TOTAL_DUR) + YARN_TOTAL_DUR) % YARN_TOTAL_DUR;
    let phaseIdx = 0;
    for (let i = 0; i < 4; i++) {
      if (rem < YARN_STAGE_DURATIONS[i]) { phaseIdx = i; break; }
      rem -= YARN_STAGE_DURATIONS[i];
    }
    let pickIdx = yarnFrames[phaseIdx] ? phaseIdx : -1;
    for (let j = phaseIdx - 1; pickIdx < 0 && j >= 0; j--) if (yarnFrames[j]) pickIdx = j;
    if (pickIdx < 0) pickIdx = yarnFrames.findIndex(Boolean);
    const hit = pickIdx >= 0 ? yarnFrames[pickIdx] : null;
    return cellSprite(hit || base, { key: hit ? YARN_KEYS[pickIdx] : baseKey, hasRealYarn: true, yarnPhase: phaseIdx });
  }
  if (mode === 'gaze') {
    const ptr = studio.stagePointer;
    const [tx, ty] = ptr.active ? [ptr.x, ptr.y] : [W / 2 + Math.cos(t * 1.25) * 76, 78 + Math.sin(t * 1.25) * 52];
    const [dx, dy] = [tx - W / 2, ty - 86];
    if (Math.hypot(dx, dy) < 10) return cellSprite(base, { key: baseKey, gazeTarget: { x: tx, y: ty } });
    return { ...pickGazeSprite(studio, base, Math.atan2(dy, dx)), gazeTarget: { x: tx, y: ty } };
  }
  if (mode === 'wave') {
    const cyc = ((t % 2.4) + 2.4) % 2.4;
    const idlePick = { cell: hasK('idle_open') || base, key: hasK('idle_open') ? 'idle_open' : baseKey };
    const [waveStage, p] = cyc < 0.42 ? ['start', idlePick]
      : cyc < 1.56 ? ['wave', pickK('wave')]
        : cyc < 1.84 ? ['blink', hasK('idle_blink') ? { cell: hasK('idle_blink'), key: 'idle_blink' } : pickK('wave')]
          : ['rest', idlePick];
    return cellSprite(p.cell, { key: p.key, waveStage });
  }
  if (mode === 'jump') {
    const cyc = ((t % 4.2) + 4.2) % 4.2;
    const coreJumpC = hasK('jump');
    const [riseC, riseKey] = [hasK('jump_rise') || coreJumpC, hasK('jump_rise') ? 'jump_rise' : (coreJumpC ? 'jump' : baseKey)];
    const [apexC, apexKey] = [hasK('jump_apex') || riseC, hasK('jump_apex') ? 'jump_apex' : riseKey];
    const [fallC, fallKey] = [hasK('jump_fall') || apexC, hasK('jump_fall') ? 'jump_fall' : apexKey];
    const landC = hasK('jump_land');
    const hasArcLeap = Boolean(hasK('jump_rise') || hasK('jump_apex') || hasK('jump_fall'));
    const isFirstHop = cyc < 0.85;
    const isRightLeap = cyc >= 0.85 && cyc < 2.10;
    const isSecondHop = cyc >= 2.10 && cyc < 2.95;

    if (isFirstHop || isSecondHop) {
      const u = (isFirstHop ? cyc : (cyc - 2.10)) / 0.85;
      const jumpStage = u < 0.14 ? 'prep' : (u < 0.68 ? 'hop' : 'rest');
      const [chosen, chosenKey] = (jumpStage === 'hop' && coreJumpC) ? [coreJumpC, 'jump'] : [base, baseKey];
      return cellSprite(chosen, {
        key: chosenKey, isFallbackSingle: !coreJumpC,
        jumpKind: 'hop', jumpStage, jumpProgress: u, jumpXOffset: isFirstHop ? -24 : 24, hasRealLand: false,
      });
    }
    const dir = isRightLeap ? 1 : -1;
    const u = (isRightLeap ? (cyc - 0.85) : (cyc - 2.95)) / 1.25;
    const [fromX, toX] = isRightLeap ? [-24, 24] : [24, -24];
    let [chosen, chosenKey, jumpStage, xOff] = [base, baseKey, 'rest', toX];
    if (u < 0.10) [jumpStage, xOff] = ['prep', fromX];
    else if (u < 0.72) {
      jumpStage = 'leap';
      const airT = (u - 0.10) / 0.62;
      xOff = fromX + (toX - fromX) * airT;
      if (airT < 0.34 && riseC) [chosen, chosenKey] = [riseC, riseKey];
      else if (airT < 0.68 && apexC) [chosen, chosenKey] = [apexC, apexKey];
      else if (fallC) [chosen, chosenKey] = [fallC, fallKey];
    } else if (u < 0.88) {
      jumpStage = 'land';
      if (landC) [chosen, chosenKey] = [landC, 'jump_land'];
    }
    return cellSprite(chosen, {
      key: chosenKey, flip: (jumpStage === 'prep' || jumpStage === 'rest') ? false : (hasArcLeap && dir < 0),
      isFallbackSingle: !riseC && !apexC, jumpKind: 'leap', jumpStage, jumpDir: dir,
      jumpProgress: u, jumpXOffset: xOff, hasRealLand: Boolean(landC), hasArcLeap,
    });
  }

  if (now < studio.blinkUntil && hasK('idle_blink')) return cellSprite(hasK('idle_blink'), { key: 'idle_blink' });
  const cyc = Math.floor(t / 3.8) % 5;
  if (cyc === 2 && hasK('tilt')) return cellSprite(hasK('tilt'), { key: 'tilt' });
  if (cyc === 4 && hasK('gaze_up')) return cellSprite(hasK('gaze_up'), { key: 'gaze_up' });
  return cellSprite(base, { key: baseKey, isFallbackSingle: !hasK('idle_blink') });
}

function applyBounceImpulse(studio, now, scaleX, scaleY, liftY, ampX, ampY, ampLift) {
  const dt = (now - studio.bounceAt) / 1000;
  if (studio.bounceAt <= 0 || dt < 0 || dt >= 0.75) return [scaleX, scaleY, liftY];
  const env = Math.exp(-6.2 * dt);
  const wv = Math.sin(dt * 21);
  return [scaleX - wv * env * ampX, scaleY + wv * env * ampY, liftY + Math.max(0, Math.sin(dt * 11)) * env * ampLift];
}

function drawFloatingHearts(canvasCtx, studio, now, isDark) {
  studio.hearts = studio.hearts.filter((p) => now - p.born < 850);
  for (const p of studio.hearts) {
    const age = (now - p.born) / 850;
    canvasCtx.globalAlpha = 1 - age;
    canvasCtx.fillStyle = isDark ? '#DF8B7C' : '#C46858';
    canvasCtx.font = '13px -apple-system, sans-serif';
    canvasCtx.fillText('♥', p.x, p.y - age * 22);
    canvasCtx.globalAlpha = 1;
  }
}

export function renderStageFramePanel(deps, canvasCtx, W, H, now, darkMq = null) {
  const { studio } = deps;
  canvasCtx.clearRect(0, 0, W, H);
  syncStageChromePanel(deps);
  if (now >= studio.blinkNextAt) {
    studio.blinkUntil = now + 170;
    studio.blinkNextAt = now + 2900 + Math.random() * 1700;
  }
  const t = now / 1000;
  const sp = pickStageSpritePanel(studio, now, t, W);
  const rootTheme = document.documentElement.dataset.theme;
  const isDark = rootTheme === 'dark' || (!rootTheme && Boolean(darkMq?.matches));

  if (!sp) {
    const preset = getStylePreset(studio.styleId);
    const demoImg = studio.getActiveStyleDemoImg?.(preset.id) || null;
    if (!demoImg) return false;
    const br = Math.sin(t * 2.1);
    const [scaleX, scaleY, liftY] = applyBounceImpulse(studio, now, 1 - br * 0.010, 1 + br * 0.016, 0, 0.09, 0.12, 10);
    const box = computeSpriteBox(demoImg, getCachedDemoBounds(demoImg));
    drawContactShadow(canvasCtx, box, { cx: W / 2, groundY: 156, liftY, scaleX, flip: false, isDark });
    const prevSmooth = canvasCtx.imageSmoothingEnabled;
    if (!studio.styleRefCat && preset.id === 'pixel') canvasCtx.imageSmoothingEnabled = false;
    try {
      drawStageCat(canvasCtx, box, demoImg, { cx: W / 2, groundY: 156, liftY, scaleX, scaleY, tilt: 0, flip: false, isHold: false });
    } finally {
      canvasCtx.imageSmoothingEnabled = prevSmooth;
    }
    drawFloatingHearts(canvasCtx, studio, now, isDark);
    return true;
  }

  let [cx, groundY, liftY, scaleX, scaleY, tilt] = [W / 2, 156, 0, 1, 1, 0];
  const mode = sp.isSingleMode ? 'single' : studio.previewMode;
  const breath = (phase, ax, ay) => { const b = Math.sin(phase); [scaleX, scaleY] = [1 + b * ax, 1 + b * ay]; };

  if (mode === 'single') {
    scaleY = 1 + Math.sin(t * 1.9) * 0.008;
  } else if (sp.isUnuploaded) {
    if (mode === 'hold') liftY = 22;
    else if (mode === 'wave') breath((t / 2.4) * Math.PI * 2, -0.006, 0.012);
    else if (mode === 'jump' && ((t % 1.6) + 1.6) % 1.6 < 0.55) {
      const s = Math.sin(((((t % 1.6) + 1.6) % 1.6) / 0.55) * Math.PI);
      [liftY, scaleY, scaleX] = [s * 10, 1 + s * 0.018, 1 - s * 0.014];
    } else breath(t * 2.1, mode === 'jump' ? -0.005 : -0.006, mode === 'jump' ? 0.010 : 0.012);
  } else if (mode === 'walk' || mode === 'run') {
    const isRun = mode === 'run';
    const [freq, stepFreq, span, hop] = isRun ? [2.15, 11.2, 66, sp.multiStep ? 0 : 10] : [1.20, 8.2, 54, sp.multiStep ? 0 : 5];
    cx = W / 2 + Math.sin(t * freq) * span;
    liftY = sp.multiStep ? 0 : Math.abs(Math.sin(t * stepFreq)) * hop;
    tilt = sp.multiStep ? 0 : Math.sin(t * stepFreq) * (isRun ? 0.05 : 0.035);
  } else if (mode === 'jump') {
    cx = W / 2 + (sp.jumpXOffset || 0);
    const u = sp.jumpProgress ?? 0;
    if (sp.jumpKind === 'hop') {
      if (u < 0.14) { const k = Math.sin((u / 0.14) * Math.PI); [scaleX, scaleY] = [1 + k * 0.05, 1 - k * 0.055]; }
      else if (u < 0.68) [liftY, scaleX, scaleY] = [Math.sin(((u - 0.14) / 0.54) * Math.PI) * 16, 0.98, 1.03];
      else if (u < 0.86) { const k = Math.sin(((u - 0.68) / 0.18) * Math.PI); [scaleX, scaleY] = [1 + k * 0.055, 1 - k * 0.055]; }
    } else if (u < 0.10) {
      const k = Math.sin((u / 0.10) * Math.PI);
      [scaleX, scaleY] = [1 + k * 0.09, 1 - k * 0.095];
    } else if (u < 0.72) {
      const airT = (u - 0.10) / 0.62;
      [liftY, scaleX, scaleY] = [Math.sin(airT * Math.PI) * 42, 0.95, 1.05];
      if (!sp.hasArcLeap) tilt = (sp.jumpDir || 0) * LEAP_TILT_MAX_RAD * Math.sin(airT * Math.PI);
    } else if (u < 0.88) {
      const landT = (u - 0.72) / 0.16;
      const k = Math.sin(landT * Math.PI) * Math.exp(-landT * 1.4);
      [scaleX, scaleY] = [1 + k * 0.11, 1 - k * 0.10];
    }
  } else if (mode === 'hold') [liftY, tilt, scaleY, scaleX] = [22, Math.sin(t * 3.1) * 0.13, 1.03, 0.97];
  else if (mode === 'wave') breath((t / 2.4) * Math.PI * 2, -0.008, 0.013);
  else if (mode === 'read') breath(t * 1.8, 0.012, -0.012);
  else if (mode === 'sleep') breath(t * 1.6, 0.014, -0.014);
  else if (mode === 'yarn') breath((t / YARN_TOTAL_DUR) * Math.PI * 2, -0.007, 0.01);
  else breath(t * 2.1, -0.006, 0.012);

  if (!sp.isSingleMode) [scaleX, scaleY, liftY] = applyBounceImpulse(studio, now, scaleX, scaleY, liftY, 0.11, 0.15, 13);
  const box = computeSpriteBox(sp.img, sp.bounds, sp.anchor);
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
  drawFloatingHearts(canvasCtx, studio, now, isDark);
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

export function redrawStageImmediatePanel(deps) {
  const $ = resolveDom(deps);
  const cv = $('live-cat-canvas');
  if (!cv || $('panel-create')?.hidden) return;
  const ready = prepareStageCanvas(cv, 260, 176);
  if (!ready) return;
  const darkMq = typeof window !== 'undefined' ? window.matchMedia?.('(prefers-color-scheme: dark)') : null;
  renderStageFramePanel(deps, ready.c2d, 260, 176, performance.now(), darkMq);
}

export function startLiveStageLoopPanel(deps) {
  const $ = resolveDom(deps);
  const { studio } = deps;
  cancelAnimationFrame(studio.stageRaf);
  const cv = $('live-cat-canvas');
  if (!cv) return;
  [cv.style.width, cv.style.height] = ['260px', '176px'];
  const darkMq = window.matchMedia?.('(prefers-color-scheme: dark)');
  let curDpr = prepareStageCanvas(cv, 260, 176)?.dpr || 0;
  studio.blinkNextAt = performance.now() + 2500;
  const tick = (now) => {
    studio.stageRaf = requestAnimationFrame(tick);
    if ($('panel-create')?.hidden) return;
    const ready = prepareStageCanvas(cv, 260, 176, curDpr);
    if (!ready) return;
    curDpr = ready.dpr;
    renderStageFramePanel(deps, ready.c2d, 260, 176, now, darkMq);
  };
  studio.stageRaf = requestAnimationFrame(tick);
}

export function bindStageEventsPanel(deps) {
  const $ = resolveDom(deps);
  const { studio } = deps;
  const pedestal = $('live-stage-pedestal');
  if (!pedestal) return;
  pedestal.onclick = () => triggerStageBouncePanel(studio);
  pedestal.addEventListener('pointermove', (e) => {
    const cvRect = $('live-cat-canvas')?.getBoundingClientRect();
    if (!cvRect || cvRect.width <= 0 || cvRect.height <= 0) return;
    studio.stagePointer = {
      active: true,
      x: Math.max(0, Math.min(260, ((e.clientX - cvRect.left) / cvRect.width) * 260)),
      y: Math.max(0, Math.min(176, ((e.clientY - cvRect.top) / cvRect.height) * 176)),
    };
  });
  pedestal.addEventListener('pointerleave', () => { studio.stagePointer.active = false; });
}
