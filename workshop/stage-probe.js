// 活体试播舞台脚底基线探测、画布几何绘制与步态崩塌检测纯函数模块（仅含以 DOM Image 为弱键的 WeakMap）

import { detectAlphaBounds } from './prompt-kit.js';

const footContactCache = new WeakMap();
const demoBoundsCache = new WeakMap();

export function getCachedDemoBounds(img) {
  if (!img || (typeof img !== 'object' && typeof img !== 'function')) return null;
  if (demoBoundsCache.has(img)) return demoBoundsCache.get(img);
  let bounds = null;
  try {
    const b = detectAlphaBounds(img);
    if (b && !b.empty) bounds = b;
  } catch {
    bounds = null;
  }
  demoBoundsCache.set(img, bounds);
  return bounds;
}

export function cropFirstSheetCellIfNeeded(img, refCat) {
  if (!img || !refCat || refCat.hasSeparateThumb || typeof document === 'undefined') return img;
  const cols = Math.max(1, Number(refCat.cols || 1));
  const rows = Math.max(1, Number(refCat.rows || 1));
  const nw = img.naturalWidth || img.width || 0;
  const nh = img.naturalHeight || img.height || 0;
  if ((cols <= 1 && rows <= 1) || nw < cols * 48 || nh < rows * 48) return img;
  try {
    const cw = refCat.frameWidth > 0 ? Math.min(nw, refCat.frameWidth) : Math.floor(nw / cols);
    const ch = refCat.frameHeight > 0 ? Math.min(nh, refCat.frameHeight) : Math.floor(nh / rows);
    const cv = document.createElement('canvas');
    cv.width = cw;
    cv.height = ch;
    const c2d = cv.getContext('2d');
    if (!c2d) return img;
    c2d.drawImage(img, 0, 0, cw, ch, 0, 0, cw, ch);
    return Object.assign(cv, { naturalWidth: cw, naturalHeight: ch, src: img.src });
  } catch {
    return img;
  }
}

export function probeFootContact(img, sx = 0, sy = 0, sw = 0, sh = 0, isStdCell = false) {
  const nw = img?.naturalWidth || img?.width || 1;
  const nh = img?.naturalHeight || img?.height || 1;
  const cropW = sw > 0 ? sw : nw;
  const cropH = sh > 0 ? sh : nh;
  const fallback = { footYCore: isStdCell ? (200 / 208) : 0.98, footL: 0.24, footR: 0.76 };
  if (typeof document === 'undefined') return fallback;
  try {
    const sc = Math.min(1, 96 / Math.max(1, cropW, cropH));
    const cw = Math.max(8, Math.round(cropW * sc));
    const ch = Math.max(8, Math.round(cropH * sc));
    const cv = document.createElement('canvas');
    cv.width = cw;
    cv.height = ch;
    const ctx = cv.getContext('2d', { willReadFrequently: true });
    if (!ctx) return fallback;
    ctx.drawImage(img, sx, sy, cropW, cropH, 0, 0, cw, ch);
    const { data } = ctx.getImageData(0, 0, cw, ch);
    if (!data || data.length < cw * ch * 4) return fallback;

    const ALPHA_MIN = 24;
    let minX = cw, maxX = -1, minY = ch, maxY = -1;
    for (let y = 0; y < ch; y++) {
      const rowOff = y * cw * 4;
      for (let x = 0; x < cw; x++) {
        if (data[rowOff + x * 4 + 3] > ALPHA_MIN) {
          if (x < minX) minX = x;
          if (x > maxX) maxX = x;
          if (y < minY) minY = y;
          if (y > maxY) maxY = y;
        }
      }
    }
    if (maxX < minX || maxY < minY) return fallback;

    const bodyW = Math.max(1, maxX - minX + 1);
    const bodyH = Math.max(1, maxY - minY + 1);
    const torsoY0 = minY + Math.floor(bodyH * 0.15);
    const torsoY1 = Math.max(torsoY0, minY + Math.floor(bodyH * 0.68));
    const colHist = new Int32Array(cw);
    let torsoMass = 0, torsoXSum = 0;
    for (let y = torsoY0; y <= torsoY1; y++) {
      const rowOff = y * cw * 4;
      for (let x = minX; x <= maxX; x++) {
        if (data[rowOff + x * 4 + 3] > ALPHA_MIN) {
          colHist[x]++;
          torsoMass++;
          torsoXSum += x;
        }
      }
    }
    const torsoCenterX = torsoMass > 0 ? (torsoXSum / torsoMass) : ((minX + maxX) / 2);
    let qLowX = minX, qHighX = maxX;
    if (torsoMass >= 10) {
      let acc = 0;
      for (let x = minX; x <= maxX; x++) {
        acc += colHist[x];
        if (acc >= torsoMass * 0.06) {
          qLowX = x;
          break;
        }
      }
      acc = 0;
      for (let x = maxX; x >= minX; x--) {
        acc += colHist[x];
        if (acc >= torsoMass * 0.06) {
          qHighX = x;
          break;
        }
      }
    }

    const rowCounts = new Int32Array(ch);
    const rowSegs = Array.from({ length: ch }, () => []);
    for (let y = minY; y <= maxY; y++) {
      const rowOff = y * cw * 4;
      const segs = [];
      let cur = null;
      let cnt = 0;
      for (let x = minX; x <= maxX; x++) {
        if (data[rowOff + x * 4 + 3] > ALPHA_MIN) {
          cnt++;
          if (!cur) cur = { x0: x, x1: x };
          else if (x - cur.x1 <= 2) cur.x1 = x;
          else {
            segs.push(cur);
            cur = { x0: x, x1: x };
          }
        }
      }
      if (cur) segs.push(cur);
      rowCounts[y] = cnt;
      rowSegs[y] = segs;
    }

    const maxTailSegW = Math.max(2, bodyW * 0.19);
    const maxCenterCurlW = Math.max(2, bodyW * 0.15);
    const flankPad = bodyW * 0.035;
    const lookUpRows = Math.max(2, Math.round(bodyH * 0.13));

    const isTailSegment = (y, seg, segsOnRow) => {
      const segW = seg.x1 - seg.x0 + 1;
      if (segW > maxTailSegW) return false;
      if (segsOnRow.length >= 2) {
        const rowSpan = segsOnRow[segsOnRow.length - 1].x1 - segsOnRow[0].x0 + 1;
        if (rowSpan >= bodyW * 0.24 && seg.x0 >= qLowX - flankPad && seg.x1 <= qHighX + flankPad) return false;
      }
      const segCx = (seg.x0 + seg.x1) / 2;
      const outsideCorridor = (segCx < qLowX - flankPad || segCx > qHighX + flankPad)
        && Math.abs(segCx - torsoCenterX) > bodyW * 0.25;
      if (outsideCorridor) return true;
      if (segsOnRow.length === 1 && segW <= maxCenterCurlW) {
        const checkTop = Math.max(minY, y - lookUpRows);
        for (let uy = y - 1; uy >= checkTop; uy--) {
          if (rowCounts[uy] >= Math.max(segW * 2.5, bodyW * 0.35)) return true;
        }
      }
      return false;
    };

    const scanStopY = minY + Math.floor(bodyH * 0.56);
    let footRow = maxY;
    for (let y = maxY; y >= scanStopY; y--) {
      const segs = rowSegs[y];
      if (segs.length === 0) continue;
      if (segs.some((sg) => !isTailSegment(y, sg, segs))) {
        footRow = y;
        break;
      }
    }

    const tailDropCols = new Uint8Array(cw);
    const dropStart = footRow + Math.max(1, Math.round(bodyH * 0.025));
    for (let y = dropStart; y <= maxY; y++) {
      for (const sg of rowSegs[y]) {
        if (isTailSegment(y, sg, rowSegs[y])) {
          for (let x = sg.x0; x <= sg.x1; x++) tailDropCols[x] = 1;
        }
      }
    }

    const bandTop = Math.max(minY, footRow - Math.max(1, Math.round(bodyH * 0.045)));
    let pawMinX = cw, pawMaxX = -1;
    for (let y = bandTop; y <= footRow; y++) {
      for (const sg of rowSegs[y]) {
        if (isTailSegment(y, sg, rowSegs[y])) continue;
        for (let x = sg.x0; x <= sg.x1; x++) {
          if (!tailDropCols[x]) {
            if (x < pawMinX) pawMinX = x;
            if (x > pawMaxX) pawMaxX = x;
          }
        }
      }
    }
    if (pawMaxX < pawMinX) {
      pawMinX = qLowX;
      pawMaxX = qHighX;
    }

    const footYCore = Math.max(0.55, Math.min(1.0, (footRow + 1) / ch));
    const footL = Math.max(0.02, Math.min(0.92, pawMinX / cw));
    const footR = Math.max(footL + 0.12, Math.min(0.98, (pawMaxX + 1) / cw));
    return { footYCore, footL, footR };
  } catch {
    return fallback;
  }
}

export function getCachedFootContact(img, sx = 0, sy = 0, sw = 0, sh = 0, isStdCell = false) {
  const fallback = { footYCore: isStdCell ? (200 / 208) : 0.98, footL: 0.24, footR: 0.76 };
  if (!img || (typeof img !== 'object' && typeof img !== 'function')) return fallback;
  const cacheKey = `${sx},${sy},${sw},${sh},${isStdCell ? 1 : 0}`;
  const hit = footContactCache.get(img);
  if (hit && hit.key === cacheKey) return hit.metrics;
  const metrics = probeFootContact(img, sx, sy, sw, sh, isStdCell);
  footContactCache.set(img, { key: cacheKey, metrics });
  return metrics;
}

export function computeSpriteBox(img, bounds) {
  const [nw, nh] = [img.naturalWidth || img.width || 1, img.naturalHeight || img.height || 1];
  if (nw === 192 && nh === 208) {
    const sc = 132 / 208;
    const foot = getCachedFootContact(img, 0, 0, 192, 208, true);
    return {
      isStdCell: true, sx: 0, sy: 0, sw: 192, sh: 208,
      dw: 192 * sc, dh: 208 * sc,
      footYCore: foot.footYCore, footL: foot.footL, footR: foot.footR,
    };
  }
  const b = bounds || { sx: 0, sy: 0, sw: nw, sh: nh };
  const foot = getCachedFootContact(img, b.sx, b.sy, b.sw, b.sh, false);
  const coreH = Math.max(1, b.sh * foot.footYCore);
  const fit = Math.min(118 / Math.max(1, b.sw), 118 / coreH);
  return {
    isStdCell: false, sx: b.sx, sy: b.sy, sw: b.sw, sh: b.sh,
    dw: b.sw * fit, dh: b.sh * fit,
    footYCore: foot.footYCore, footL: foot.footL, footR: foot.footR,
  };
}

export function drawContactShadow(ctx, box, { cx, groundY, liftY = 0, scaleX = 1, flip = false, isDark = false }) {
  const footL = box.footL ?? 0.24;
  const footR = box.footR ?? 0.76;
  const effL = flip ? (1 - footR) : footL;
  const effR = flip ? (1 - footL) : footR;
  const spanRatio = Math.max(0.18, Math.min(0.92, effR - effL));
  const midOffset = (((effL + effR) / 2) - 0.5) * box.dw * scaleX * 0.82;
  const shSc = Math.max(0.42, 1 - liftY / 95);
  const footSpanPx = spanRatio * box.dw * Math.abs(scaleX);
  const rx = Math.max(17, (footSpanPx * 0.62 + 8) * shSc);
  const ry = Math.max(3.6, 6.8 * shSc);
  const shadowCx = cx + midOffset;
  const shadowCy = groundY - 4.5;
  const alphaSc = Math.max(0.30, 1 - liftY / 110);

  ctx.save();
  ctx.translate(shadowCx, shadowCy);
  ctx.scale(rx, ry);
  const grad = ctx.createRadialGradient(0, 0, 0, 0, 0, 1);
  if (isDark) {
    grad.addColorStop(0, `rgba(0, 0, 0, ${(0.44 * alphaSc).toFixed(3)})`);
    grad.addColorStop(0.52, `rgba(0, 0, 0, ${(0.22 * alphaSc).toFixed(3)})`);
    grad.addColorStop(1, 'rgba(0, 0, 0, 0)');
  } else {
    grad.addColorStop(0, `rgba(20, 22, 20, ${(0.22 * alphaSc).toFixed(3)})`);
    grad.addColorStop(0.52, `rgba(20, 22, 20, ${(0.10 * alphaSc).toFixed(3)})`);
    grad.addColorStop(1, 'rgba(20, 22, 20, 0)');
  }
  ctx.fillStyle = grad;
  ctx.beginPath();
  ctx.arc(0, 0, 1, 0, Math.PI * 2);
  ctx.fill();
  ctx.restore();
}

export function drawStageCat(ctx, box, img, { cx, groundY, liftY = 0, scaleX = 1, scaleY = 1, tilt = 0, flip = false, isHold = false, alpha = 1 }) {
  ctx.save();
  ctx.globalAlpha = alpha;
  ctx.translate(cx, isHold ? groundY - liftY - box.dh * 0.86 : groundY - liftY);
  ctx.rotate(tilt);
  ctx.scale((flip ? -1 : 1) * scaleX, scaleY);
  const footYCore = box.footYCore ?? 0.96;
  const topY = isHold ? -box.dh * 0.14 : (-box.dh * footYCore);
  ctx.drawImage(img, box.sx, box.sy, box.sw, box.sh, -box.dw / 2, topY, box.dw, box.dh);
  ctx.restore();
}

export function detectWalkGaitCollapse(imgs = []) {
  if (!Array.isArray(imgs) || imgs.length < 4 || typeof document === 'undefined') {
    return { collapsed: false, maxDiff: 1 };
  }
  const valid = imgs.filter((im) => im && (im.naturalWidth || im.width) >= 32 && (im.naturalHeight || im.height) >= 32);
  if (valid.length < 4) return { collapsed: false, maxDiff: 1 };
  const [sw, sh] = [48, 24];
  const samples = [];
  for (const im of valid) {
    const nw = im.naturalWidth || im.width;
    const nh = im.naturalHeight || im.height;
    const cv = document.createElement('canvas');
    cv.width = sw;
    cv.height = sh;
    const ctx = cv.getContext('2d');
    if (!ctx) return { collapsed: false, maxDiff: 1 };
    ctx.drawImage(im, 0, Math.floor(nh * 0.54), nw, Math.max(1, Math.floor(nh * 0.44)), 0, 0, sw, sh);
    const data = ctx.getImageData(0, 0, sw, sh)?.data;
    if (!data || data.length < sw * sh * 4) return { collapsed: false, maxDiff: 1 };
    let active = 0;
    for (let i = 0; i < sw * sh; i++) {
      if (data[i * 4 + 3] > 30) active++;
    }
    if (active < 18) return { collapsed: false, maxDiff: 1 };
    samples.push(data);
  }
  const legDiff = (i, j) => {
    const a = samples[i], b = samples[j];
    let tot = 0, unionCnt = 0;
    for (let k = 0; k < sw * sh; k++) {
      const o = k * 4;
      if (a[o + 3] > 30 || b[o + 3] > 30) {
        unionCnt++;
        tot += (
          Math.abs(a[o] - b[o])
          + Math.abs(a[o + 1] - b[o + 1])
          + Math.abs(a[o + 2] - b[o + 2])
          + Math.abs(a[o + 3] - b[o + 3])
        ) / (4 * 255);
      }
    }
    return unionCnt > 0 ? tot / unionCnt : 0;
  };
  const pair02 = legDiff(0, 2);
  const pair13 = legDiff(1, 3);
  let maxDiff = 0;
  for (let i = 0; i < samples.length; i++) {
    for (let j = i + 1; j < samples.length; j++) {
      const r = legDiff(i, j);
      if (r > maxDiff) maxDiff = r;
    }
  }
  if (maxDiff < 0.04) return { collapsed: true, reason: 'frozen', maxDiff, pair02, pair13 };
  if (samples.length === 4 && pair02 < 0.042) return { collapsed: true, reason: 'no_swap', maxDiff, pair02, pair13 };
  return { collapsed: false, reason: '', maxDiff, pair02, pair13 };
}
