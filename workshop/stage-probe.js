// 活体试播舞台纯几何绘制与后端权威足底锚点辅助模块（零前端像素扫描）

import { detectAlphaBounds } from './prompt-kit.js';

export const DEFAULT_FOOT_ANCHOR = Object.freeze({ footY: 200 / 208, footL: 0.24, footR: 0.76 });
const DEMO_FOOT_Y = 0.98;
const demoBoundsCache = new WeakMap();

export function normalizeFootAnchor(raw, isStdCell = false) {
  const defY = isStdCell ? DEFAULT_FOOT_ANCHOR.footY : DEMO_FOOT_Y;
  if (!raw || typeof raw !== 'object') {
    return { footY: defY, footL: DEFAULT_FOOT_ANCHOR.footL, footR: DEFAULT_FOOT_ANCHOR.footR };
  }
  const fy = Number(raw.footY ?? raw.footYCore);
  const fl = Number(raw.footL);
  const fr = Number(raw.footR);
  const footY = Number.isFinite(fy) && fy > 0 && fy <= 1 ? fy : defY;
  const footL = Number.isFinite(fl) && fl >= 0 && fl <= 1 ? fl : DEFAULT_FOOT_ANCHOR.footL;
  const footR = Number.isFinite(fr) && fr >= footL && fr <= 1 ? fr : Math.max(footL, DEFAULT_FOOT_ANCHOR.footR);
  return { footY, footL, footR };
}

export function extractRawAnchor(src, isStdCell = true) {
  if (!src || typeof src !== 'object') return null;
  if (src.anchor && typeof src.anchor === 'object') return normalizeFootAnchor(src.anchor, isStdCell);
  if (src.footY !== undefined || src.footL !== undefined || src.footR !== undefined) {
    return normalizeFootAnchor(src, isStdCell);
  }
  return null;
}

export function flipFootAnchor(anchor, isStdCell = true) {
  const a = normalizeFootAnchor(anchor, isStdCell);
  return { footY: a.footY, footL: 1 - a.footR, footR: 1 - a.footL };
}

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

export function computeSpriteBox(img, bounds, anchor = null) {
  const [nw, nh] = [img?.naturalWidth || img?.width || 1, img?.naturalHeight || img?.height || 1];
  if (nw === 192 && nh === 208) {
    const sc = 132 / 208;
    const foot = normalizeFootAnchor(anchor, true);
    return {
      isStdCell: true, sx: 0, sy: 0, sw: 192, sh: 208,
      dw: 192 * sc, dh: 208 * sc,
      footYCore: foot.footY, footL: foot.footL, footR: foot.footR,
    };
  }
  const b = bounds || { sx: 0, sy: 0, sw: nw, sh: nh };
  const foot = normalizeFootAnchor(anchor, false);
  const coreH = Math.max(1, b.sh * foot.footY);
  const fit = Math.min(118 / Math.max(1, b.sw), 118 / coreH);
  return {
    isStdCell: false, sx: b.sx, sy: b.sy, sw: b.sw, sh: b.sh,
    dw: b.sw * fit, dh: b.sh * fit,
    footYCore: foot.footY, footL: foot.footL, footR: foot.footR,
  };
}

export function drawContactShadow(ctx, box, { cx, groundY, liftY = 0, scaleX = 1, flip = false, isDark = false }) {
  const footL = box.footL ?? DEFAULT_FOOT_ANCHOR.footL;
  const footR = box.footR ?? DEFAULT_FOOT_ANCHOR.footR;
  const effL = flip ? (1 - footR) : footL;
  const effR = flip ? (1 - footL) : footR;
  const spanRatio = Math.max(0.18, Math.min(0.92, effR - effL));
  const midOffset = (((effL + effR) / 2) - 0.5) * box.dw * scaleX * 0.82;
  const shSc = Math.max(0.42, 1 - liftY / 95);
  const footSpanPx = spanRatio * box.dw * Math.abs(scaleX);
  const rx = Math.max(17, (footSpanPx * 0.62 + 8) * shSc);
  const ry = Math.max(3.6, 6.8 * shSc);
  const alphaSc = Math.max(0.30, 1 - liftY / 110);

  ctx.save();
  ctx.translate(cx + midOffset, groundY - 4.5);
  ctx.scale(rx, ry);
  const grad = ctx.createRadialGradient(0, 0, 0, 0, 0, 1);
  const [rgb, a0, a1] = isDark ? ['0, 0, 0', 0.44, 0.22] : ['20, 22, 20', 0.22, 0.10];
  grad.addColorStop(0, `rgba(${rgb}, ${(a0 * alphaSc).toFixed(3)})`);
  grad.addColorStop(0.52, `rgba(${rgb}, ${(a1 * alphaSc).toFixed(3)})`);
  grad.addColorStop(1, `rgba(${rgb}, 0)`);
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
  const footYCore = box.footYCore ?? DEFAULT_FOOT_ANCHOR.footY;
  const topY = isHold ? -box.dh * 0.14 : (-box.dh * footYCore);
  ctx.drawImage(img, box.sx, box.sy, box.sw, box.sh, -box.dw / 2, topY, box.dw, box.dh);
  ctx.restore();
}
