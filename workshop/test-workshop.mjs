// MeowPet 2.0 猫咪工坊契约与模块单测：窄边界三模块、零紫色与行数门禁、结构化提示词契约、后端权威锚点消费、单格微工具像素校验与智能体联动面板全覆盖

import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import * as promptKitMod from './prompt-kit.js';
import {
  PHOTO_TAG_OPTIONS,
  DEFAULT_PROPORTION_ID,
  PROPORTION_PRESETS,
  getProportionPreset,
  STYLE_PRESETS,
  getStylePreset,
  BATCH_META,
  POSE_SLOTS,
  POSE_INDEX_BY_KEY,
  PREVIEW_MODES,
  wantsOutlineBorder,
  resolveStyleText,
  cleanTraitText,
  selectLockedFramesForBatch,
  selectReferencePhotosForBatch,
  formatPhotoShortLabel,
  composeReferencePngDataUrl,
  buildBatchPrompt,
  buildSingleCellPrompt,
  buildSinglePosePrompt,
  sampleDominantCatColor,
  SUPPORTED_IMAGE_EXT_RE,
  isSupportedImageFile,
  readFileAsDataURL,
} from './prompt-kit.js';
import * as stageProbeMod from './stage-probe.js';
import {
  DEFAULT_FOOT_ANCHOR,
  normalizeFootAnchor,
  flipFootAnchor,
  computeSpriteBox,
  drawContactShadow,
} from './stage-probe.js';
import { createWorkshopApi, workshopApi } from './workshop-api.js';
import { createFleetStore } from './fleet-store.js';
import { createStudioStore } from './studio-store.js';
import {
  flipImageCanvasDataUrl,
  eraseConnectedBgAtPoint,
} from './studio-panel.js';
import {
  refreshAgentsStatusPanel,
  mutateAgentConnectionPanel,
  triggerTestAttentionPanel,
} from './agents-panel.js';

const WORKSHOP_DIR = path.dirname(fileURLToPath(import.meta.url));
const REPO_ROOT = path.resolve(WORKSHOP_DIR, '..');
const readWorkshopFile = (name) => fs.readFileSync(path.join(WORKSHOP_DIR, name), 'utf8');

// ── 轻量离线 DOM + 支持真实 RGBA 像素往返（含镜像与泛洪读写）的 Canvas 2D 桩 ────────

const mockCanvasUrlRegistry = new Map();
let mockCanvasUrlSeq = 0;

function createSyntheticImage(width, height, paintFn) {
  const rgba = new Uint8ClampedArray(width * height * 4);
  const setPixel = (x, y, r, g, b, a = 255) => {
    if (x < 0 || x >= width || y < 0 || y >= height) return;
    const o = (y * width + x) * 4;
    rgba[o] = r; rgba[o + 1] = g; rgba[o + 2] = b; rgba[o + 3] = a;
  };
  const fillRect = (x0, y0, w, h, [r, g, b, a = 255]) => {
    for (let y = y0; y < y0 + h; y++) {
      for (let x = x0; x < x0 + w; x++) setPixel(x, y, r, g, b, a);
    }
  };
  if (paintFn) paintFn({ setPixel, fillRect, rgba, width, height });
  return { width, height, naturalWidth: width, naturalHeight: height, _rgba: rgba, _probeDraws: 0 };
}

function getPixelAt(img, x, y) {
  const w = img.naturalWidth || img.width;
  const o = (y * w + x) * 4;
  return [img._rgba[o], img._rgba[o + 1], img._rgba[o + 2], img._rgba[o + 3]];
}

function resampleImageToBuffer(img, sx, sy, sw, sh, dw, dh, flipX = false) {
  const out = new Uint8ClampedArray(dw * dh * 4);
  const srcW = img.naturalWidth || img.width || 1;
  const srcH = img.naturalHeight || img.height || 1;
  const src = img._rgba;
  if (!src) {
    for (let y = Math.floor(dh * 0.15); y < Math.floor(dh * 0.90); y++) {
      for (let x = Math.floor(dw * 0.25); x < Math.floor(dw * 0.75); x++) {
        const o = (y * dw + x) * 4;
        out[o] = 90; out[o + 1] = 107; out[o + 2] = 92; out[o + 3] = 255;
      }
    }
    return out;
  }
  img._probeDraws = (img._probeDraws || 0) + 1;
  for (let dy = 0; dy < dh; dy++) {
    const srcY = Math.min(srcH - 1, Math.max(0, Math.floor(sy + ((dy + 0.5) / dh) * sh)));
    for (let dx = 0; dx < dw; dx++) {
      const sampleDx = flipX ? (dw - 1 - dx) : dx;
      const srcX = Math.min(srcW - 1, Math.max(0, Math.floor(sx + ((sampleDx + 0.5) / dw) * sw)));
      const so = (srcY * srcW + srcX) * 4;
      const doff = (dy * dw + dx) * 4;
      out[doff] = src[so]; out[doff + 1] = src[so + 1]; out[doff + 2] = src[so + 2]; out[doff + 3] = src[so + 3];
    }
  }
  return out;
}

function createCanvas2DMock(canvasEl, canvasRegistry = null) {
  let pixelBuf = null;
  const stack = [];
  let curTransform = { tx: 0, ty: 0, sx: 1, sy: 1, rot: 0, alpha: 1, fillStyle: '#000' };
  const ops = [];

  const ctx = {
    _ops: ops,
    _canvas: canvasEl,
    _resetOps() { ops.length = 0; },
    _getPixels() { return pixelBuf ? new Uint8ClampedArray(pixelBuf) : null; },
    imageSmoothingEnabled: true,
    imageSmoothingQuality: 'high',
    lineWidth: 1,
    lineCap: 'butt',
    lineJoin: 'miter',
    font: '',
    strokeStyle: '#000',
    get fillStyle() { return curTransform.fillStyle; },
    set fillStyle(v) { curTransform.fillStyle = v; },
    get globalAlpha() { return curTransform.alpha; },
    set globalAlpha(v) { curTransform.alpha = Number(v); },
    save() { stack.push({ ...curTransform }); },
    restore() { if (stack.length > 0) curTransform = stack.pop(); },
    setTransform() { curTransform = { tx: 0, ty: 0, sx: 1, sy: 1, rot: 0, alpha: 1, fillStyle: curTransform.fillStyle }; },
    clearRect() { pixelBuf = null; ops.push({ type: 'clearRect' }); },
    translate(x, y) {
      curTransform.tx += x * curTransform.sx;
      curTransform.ty += y * curTransform.sy;
    },
    rotate(rad) { curTransform.rot += rad; },
    scale(x, y) { curTransform.sx *= x; curTransform.sy *= y; },
    beginPath() {},
    closePath() {},
    moveTo() {},
    lineTo() {},
    quadraticCurveTo() {},
    roundRect(x, y, w, h, r) { ops.push({ type: 'roundRect', x, y, w, h, r }); },
    arc(x, y, r) { curTransform._lastArc = { x, y, r }; ops.push({ type: 'arc', x, y, r, tx: curTransform.tx, ty: curTransform.ty }); },
    ellipse(x, y, rx, ry) { ops.push({ type: 'ellipse', x, y, rx, ry }); },
    fill() {
      ops.push({
        type: 'fill', tx: curTransform.tx, ty: curTransform.ty,
        sx: curTransform.sx, sy: curTransform.sy, fillStyle: curTransform.fillStyle,
        arc: curTransform._lastArc || null,
      });
    },
    stroke() { ops.push({ type: 'stroke', strokeStyle: this.strokeStyle, lineWidth: this.lineWidth }); },
    fillRect(x, y, w, h) { ops.push({ type: 'fillRect', x, y, w, h, fillStyle: curTransform.fillStyle }); },
    fillText(text, x, y) { ops.push({ type: 'fillText', text, x, y }); },
    createRadialGradient(x0, y0, r0, x1, y1, r1) {
      const stops = [];
      const grad = {
        kind: 'radial-gradient', x0, y0, r0, x1, y1, r1, stops,
        addColorStop(offset, color) { stops.push({ offset, color }); },
      };
      ops.push({ type: 'createRadialGradient', tx: curTransform.tx, ty: curTransform.ty, sx: curTransform.sx, sy: curTransform.sy, grad });
      return grad;
    },
    drawImage(img, ...args) {
      const cw = canvasEl.width || 1, ch = canvasEl.height || 1;
      let [sx, sy, sw, sh, dx, dy, dw, dh] = [0, 0, img?.naturalWidth || img?.width || cw, img?.naturalHeight || img?.height || ch, 0, 0, cw, ch];
      if (args.length === 2) { [dx, dy] = args; dw = sw; dh = sh; }
      else if (args.length === 4) { [dx, dy, dw, dh] = args; }
      else if (args.length >= 8) { [sx, sy, sw, sh, dx, dy, dw, dh] = args; }
      if (dx === 0 && dy === 0 && dw === cw && dh === ch) {
        pixelBuf = resampleImageToBuffer(img, sx, sy, sw, sh, cw, ch, curTransform.sx < 0);
      }
      ops.push({
        type: 'drawImage', img, sx, sy, sw, sh, dx, dy, dw, dh,
        tx: curTransform.tx, ty: curTransform.ty,
        scaleX: curTransform.sx, scaleY: curTransform.sy,
        rot: curTransform.rot, alpha: curTransform.alpha,
        imageSmoothingEnabled: this.imageSmoothingEnabled,
      });
    },
    getImageData(_x, _y, w, h) {
      const data = pixelBuf && pixelBuf.length === w * h * 4
        ? new Uint8ClampedArray(pixelBuf)
        : new Uint8ClampedArray(w * h * 4);
      return { data, width: w, height: h };
    },
    createImageData(w, h) {
      return { data: new Uint8ClampedArray(w * h * 4), width: w, height: h };
    },
    putImageData(imgData) {
      if (imgData?.data) pixelBuf = new Uint8ClampedArray(imgData.data);
    },
  };
  if (canvasRegistry) canvasRegistry.push(ctx);
  return ctx;
}

class MockClassList {
  constructor(owner) { this.owner = owner; this.set = new Set(); }
  _syncFromString(str) { this.set = new Set(String(str || '').split(/\s+/).filter(Boolean)); }
  _commit() { this.owner._className = [...this.set].join(' '); }
  add(...tokens) { tokens.forEach((t) => t && this.set.add(t)); this._commit(); }
  remove(...tokens) { tokens.forEach((t) => this.set.delete(t)); this._commit(); }
  toggle(token, force) {
    const shouldHave = force !== undefined ? Boolean(force) : !this.set.has(token);
    if (shouldHave) this.set.add(token); else this.set.delete(token);
    this._commit();
    return shouldHave;
  }
  contains(token) { return this.set.has(token); }
}

class MockElement {
  constructor(tag, doc) {
    this.tagName = String(tag || 'DIV').toUpperCase();
    this.ownerDocument = doc;
    this._id = '';
    this._className = '';
    this.classList = new MockClassList(this);
    this.dataset = {};
    this.attributes = new Map();
    this.style = {};
    this.children = [];
    this.parentNode = null;
    this.hidden = false;
    this.disabled = false;
    this.checked = false;
    this.multiple = false;
    this.open = false;
    this.value = '';
    this.src = '';
    this.alt = '';
    this._text = '';
    this.listeners = new Map();
    this.width = 260;
    this.height = 176;
    this._ctx2d = null;
  }
  get id() { return this._id; }
  set id(v) {
    if (this._id && this.ownerDocument.byId.get(this._id) === this) this.ownerDocument.byId.delete(this._id);
    this._id = String(v || '');
    if (this._id) this.ownerDocument.byId.set(this._id, this);
  }
  get className() { return this._className; }
  set className(v) { this._className = String(v || ''); this.classList._syncFromString(this._className); }
  get textContent() {
    if (this.children.length === 0) return this._text;
    return this._text + this.children.map((c) => (typeof c === 'string' ? c : c.textContent)).join('');
  }
  set textContent(v) { this._detachChildren(); this._text = String(v ?? ''); }
  set innerHTML(v) { this._detachChildren(); this._text = String(v ?? '').replace(/<[^>]+>/g, ''); }
  get innerHTML() { return this.textContent; }
  _detachChildren() {
    const unregister = (node) => {
      if (!node || typeof node === 'string') return;
      if (node._id && this.ownerDocument.byId.get(node._id) === node) this.ownerDocument.byId.delete(node._id);
      node.children.forEach(unregister);
    };
    this.children.forEach(unregister);
    this.children = [];
  }
  setAttribute(k, v) {
    const val = String(v);
    this.attributes.set(k, val);
    if (k === 'id') this.id = val;
    else if (k === 'class') this.className = val;
    else if (k === 'src') this.src = val;
    else if (k === 'alt') this.alt = val;
    else if (k === 'multiple') this.multiple = true;
    else if (k.startsWith('data-')) {
      const camel = k.slice(5).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase());
      this.dataset[camel] = val;
    }
  }
  getAttribute(k) { return this.attributes.get(k) ?? null; }
  removeAttribute(k) { this.attributes.delete(k); if (k === 'src') this.src = ''; if (k === 'alt') this.alt = ''; }
  appendChild(child) {
    if (child === null || child === undefined || child === false) return child;
    if (typeof child === 'string' || typeof child === 'number') {
      const span = new MockElement('#text', this.ownerDocument);
      span._text = String(child);
      span.parentNode = this;
      this.children.push(span);
      return span;
    }
    child.parentNode = this;
    this.children.push(child);
    const registerTree = (node) => {
      if (node._id) this.ownerDocument.byId.set(node._id, node);
      node.children?.forEach(registerTree);
    };
    registerTree(child);
    return child;
  }
  append(...nodes) { nodes.forEach((n) => this.appendChild(n)); }
  remove() {
    if (this.parentNode) {
      this.parentNode.children = this.parentNode.children.filter((c) => c !== this);
      this.parentNode = null;
    }
    if (this._id && this.ownerDocument.byId.get(this._id) === this) this.ownerDocument.byId.delete(this._id);
  }
  contains(target) {
    let cur = target;
    while (cur) { if (cur === this) return true; cur = cur.parentNode; }
    return false;
  }
  addEventListener(type, fn) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(fn);
  }
  dispatchEvent(type, ev = {}) {
    const eventObj = { target: this, preventDefault() {}, stopPropagation() {}, ...ev };
    if (typeof this[`on${type}`] === 'function') this[`on${type}`](eventObj);
    for (const fn of this.listeners.get(type) || []) fn(eventObj);
  }
  click(extra = {}) {
    if (this.disabled) return;
    this.dispatchEvent('click', extra);
  }
  focus() { this.ownerDocument.activeElement = this; }
  select() {}
  showModal() { this.open = true; }
  close() { this.open = false; }
  getBoundingClientRect() { return { left: 0, top: 0, right: this.width || 260, bottom: this.height || 176, width: this.width || 260, height: this.height || 176 }; }
  getContext(kind) {
    if (kind !== '2d') return null;
    if (!this._ctx2d) this._ctx2d = createCanvas2DMock(this, this.ownerDocument._canvasContexts);
    return this._ctx2d;
  }
  toDataURL() {
    const px = this._ctx2d?._getPixels?.();
    if (px) {
      const url = `data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/iZk9HQAAAABJRU5ErkJggg==#cv-${++mockCanvasUrlSeq}`;
      mockCanvasUrlRegistry.set(url, { width: this.width || 1, height: this.height || 1, rgba: px });
      return url;
    }
    return 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/iZk9HQAAAABJRU5ErkJggg==';
  }
  querySelectorAll(selector) {
    const out = [];
    const matchOne = (el, sel) => {
      if (!el || el.tagName === '#TEXT') return false;
      if (sel.startsWith('#')) return el._id === sel.slice(1);
      if (sel.startsWith('.')) return el.classList.contains(sel.slice(1));
      if (sel.startsWith('[') && sel.endsWith(']')) {
        const raw = sel.slice(1, -1);
        const eqIdx = raw.indexOf('=');
        const attr = (eqIdx >= 0 ? raw.slice(0, eqIdx) : raw).trim();
        const expected = eqIdx >= 0 ? raw.slice(eqIdx + 1).trim().replace(/^['"]|['"]$/g, '') : null;
        if (attr.startsWith('data-')) {
          const camel = attr.slice(5).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase());
          const actual = el.dataset[camel] ?? el.attributes.get(attr);
          return expected !== null ? actual === expected : (camel in el.dataset || el.attributes.has(attr));
        }
        if (expected !== null) return el.attributes.get(attr) === expected;
        return el.attributes.has(attr);
      }
      return el.tagName === sel.toUpperCase();
    };
    const parts = selector.split(',').map((s) => s.trim()).filter(Boolean);
    const walk = (node) => {
      for (const child of node.children || []) {
        if (child.tagName === '#TEXT') continue;
        for (const part of parts) {
          const tokens = part.split(/\s+/);
          if (tokens.length === 1 && matchOne(child, tokens[0])) { out.push(child); break; }
          if (tokens.length === 2 && matchOne(child, tokens[1])) {
            let p = child.parentNode;
            while (p) { if (matchOne(p, tokens[0])) { out.push(child); break; } p = p.parentNode; }
          }
        }
        walk(child);
      }
    };
    walk(this);
    return out;
  }
  querySelector(selector) { return this.querySelectorAll(selector)[0] || null; }
}

function installWorkshopDomFromHtml(htmlText) {
  const doc = {
    byId: new Map(),
    _canvasContexts: [],
    activeElement: null,
    documentElement: null,
    body: null,
    listeners: new Map(),
    createElement(tag) { return new MockElement(tag, doc); },
    createElementNS(_ns, tag) { return new MockElement(tag, doc); },
    getElementById(id) { return doc.byId.get(id) || null; },
    querySelectorAll(sel) { return doc.body.querySelectorAll(sel); },
    querySelector(sel) { return doc.body.querySelector(sel); },
    addEventListener(type, fn) {
      if (!doc.listeners.has(type)) doc.listeners.set(type, []);
      doc.listeners.get(type).push(fn);
    },
    execCommand() { return true; },
  };
  doc.documentElement = new MockElement('html', doc);
  doc.body = new MockElement('body', doc);
  doc.documentElement.appendChild(doc.body);

  const tagRe = /<([a-zA-Z0-9]+)\s+([^>]*?)>/g;
  const parentBySeg = new Map();
  let m;
  while ((m = tagRe.exec(htmlText)) !== null) {
    const [, tag, attrText] = m;
    const idMatch = attrText.match(/\bid="([^"]+)"/);
    const clsMatch = attrText.match(/\bclass="([^"]+)"/);
    const hasData = /\bdata-[a-z-]+="[^"]*"/.test(attrText);
    if (!idMatch && !hasData) continue;
    const el = new MockElement(tag, doc);
    if (idMatch) el.id = idMatch[1];
    if (clsMatch) el.className = clsMatch[1];
    if (/\bhidden\b/.test(attrText)) el.hidden = true;
    if (/\bdisabled\b/.test(attrText)) el.disabled = true;
    if (/\bchecked\b/.test(attrText)) el.checked = true;
    if (/\bmultiple\b/.test(attrText)) el.multiple = true;
    const valMatch = attrText.match(/\bvalue="([^"]*)"/);
    if (valMatch) el.value = valMatch[1];
    const srcMatch = attrText.match(/\bsrc="([^"]*)"/);
    if (srcMatch) el.setAttribute('src', srcMatch[1]);
    const altMatch = attrText.match(/\balt="([^"]*)"/);
    if (altMatch) el.setAttribute('alt', altMatch[1]);
    const wMatch = attrText.match(/\bwidth="(\d+)"/);
    if (wMatch) el.width = Number(wMatch[1]);
    const hMatch = attrText.match(/\bheight="(\d+)"/);
    if (hMatch) el.height = Number(hMatch[1]);
    for (const attrM of attrText.matchAll(/\b(maxlength|rows)="([^"]*)"/g)) {
      el.setAttribute(attrM[1], attrM[2]);
    }
    for (const dm of attrText.matchAll(/\b(data-[a-z-]+)="([^"]*)"/g)) {
      el.setAttribute(dm[1], dm[2]);
    }
    if (el._id && el._id.startsWith('seg-')) parentBySeg.set(el._id, el);
    if (el.dataset.temp && parentBySeg.has('seg-temperament')) parentBySeg.get('seg-temperament').appendChild(el);
    else if (el.dataset.hydration && parentBySeg.has('seg-hydration')) parentBySeg.get('seg-hydration').appendChild(el);
    else if (el.dataset.bedtime && parentBySeg.has('seg-bedtime')) parentBySeg.get('seg-bedtime').appendChild(el);
    else doc.body.appendChild(el);
  }

  const makeStorage = () => {
    const map = new Map();
    return {
      getItem: (k) => (map.has(k) ? map.get(k) : null),
      setItem: (k, v) => map.set(k, String(v)),
      removeItem: (k) => map.delete(k),
    };
  };

  globalThis.document = doc;
  globalThis.localStorage = makeStorage();
  globalThis.sessionStorage = makeStorage();
  globalThis.location = { hash: '#create' };
  globalThis.history = { replaceState(_s, _t, url) { if (String(url).startsWith('#')) globalThis.location.hash = String(url); } };
  globalThis.requestAnimationFrame = () => 1;
  globalThis.cancelAnimationFrame = () => {};
  globalThis.window = {
    devicePixelRatio: 2,
    innerWidth: 1280,
    innerHeight: 820,
    listeners: new Map(),
    addEventListener(type, fn) {
      if (!this.listeners.has(type)) this.listeners.set(type, []);
      this.listeners.get(type).push(fn);
    },
    matchMedia: () => ({ matches: false }),
  };
  Object.defineProperty(globalThis, 'navigator', {
    configurable: true,
    value: {
      platform: 'MacIntel',
      userAgent: 'Mac OS X',
      clipboard: {
        lastCopied: '',
        async writeText(txt) { this.lastCopied = String(txt); },
      },
    },
  });
  globalThis.FileReader = class MockFileReader {
    readAsDataURL(file) {
      const tagSeed = String(file?.name || 'cat').replace(/[^a-zA-Z0-9]/g, '').slice(0, 8) || 'cat';
      this.result = `data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/iZk9HQAAAABJRU5ErkJggg==#${tagSeed}`;
      queueMicrotask(() => this.onload?.());
    }
  };
  globalThis.Image = class MockImage {
    constructor() {
      this.width = 192;
      this.height = 208;
      this.naturalWidth = 192;
      this.naturalHeight = 208;
    }
    set src(v) {
      this._src = String(v || '');
      if (mockCanvasUrlRegistry.has(this._src)) {
        const rec = mockCanvasUrlRegistry.get(this._src);
        this.width = this.naturalWidth = rec.width;
        this.height = this.naturalHeight = rec.height;
        this._rgba = new Uint8ClampedArray(rec.rgba);
      } else if (this._src.startsWith('/workshop/style-demos/')) {
        this.width = this.naturalWidth = 256;
        this.height = this.naturalHeight = 256;
      }
      if (this._src && !MockImage.failUrls?.has(this._src)) {
        queueMicrotask(() => this.onload?.());
      } else {
        queueMicrotask(() => this.onerror?.(new Error('failed')));
      }
    }
    get src() { return this._src || ''; }
  };
  globalThis.Image.failUrls = new Set();
  return doc;
}

// ── 测试 1：零紫色与行数总预算门禁、反 AI Slop 静态契约、3 档头身比与 8 套画风解耦 ──

test('工坊零紫色（含注释）与 <= 4250 行预算门禁、死代码清创、单格微工具节点及头身比/画风预设结构契约', () => {
  const nonPromptUiFiles = fs.readdirSync(WORKSHOP_DIR)
    .filter((f) => /\.(js|html|css)$/.test(f) && f !== 'prompt-kit.js')
    .sort();

  const purpleRe = /#(?:ff00ff|8b5cf6|a855f7|7c3aed|6366f1|9333ea|c026d3|d946ef)\b|\b(?:purple|violet|magenta|indigo)\b/i;
  let totalUiLines = 0;
  for (const name of nonPromptUiFiles) {
    const content = readWorkshopFile(name);
    const lineCount = content.split('\n').length - (content.endsWith('\n') ? 1 : 0);
    totalUiLines += lineCount;
    assert.equal(purpleRe.test(content), false, `工坊 UI 文件 ${name}（含注释）严禁出现紫色色值或紫色英文词`);
  }
  assert.ok(totalUiLines <= 4250, `除 prompt-kit.js 与单测外，工坊生产代码总行数必须 <= 4250，当前为 ${totalUiLines}`);

  const html = readWorkshopFile('index.html');
  const css = readWorkshopFile('styles.css');
  const appJs = readWorkshopFile('app.js');
  const promptJs = readWorkshopFile('prompt-kit.js');
  const galleryJs = readWorkshopFile('gallery-panel.js');

  assert.equal(promptJs.includes('#FF00FF'), true, 'prompt-kit.js 必须保留 #FF00FF 色键指令');
  assert.equal(galleryJs.includes('btn-style-ref-cat'), false, 'gallery-panel.js 严禁跨面板直查工作台内部 DOM ID');

  const strictZeroResidueTokens = [
    ['像大黑', '卡通'].join(''),
    'btn-normalize-poses',
    '一键统一大小',
    'inp-ai-key',
    'btn-ai-generate',
    '叠放端坐参考',
    '水平翻转',
    'probeFootContact',
    'getCachedFootContact',
    'detectWalkGaitCollapse',
    '_styleSwatchLoadMap',
    '_styleDemoLoadMap',
    '_proportionDemoLoadMap',
    '_styleRefCatLoadMap',
    '_propLoadMap',
    '_styleRefLoadMap',
    'buildSingleCatPrompt',
    'STYLE_UPPER_CROP_RATIO',
  ];
  for (const name of nonPromptUiFiles) {
    const content = readWorkshopFile(name);
    for (const bad of strictZeroResidueTokens) {
      assert.equal(content.includes(bad), false, `工坊文件 ${name} 不应残留已裁撤符号或暗字段: "${bad}"`);
    }
  }

  for (const requiredId of [
    'proportion-row', 'seg-proportion', 'proportion-lock-note', 'batch-photo-hint',
    'ext-active-count', 'ext-right-pills',
    'btn-cell-replace', 'btn-cell-paste', 'btn-cell-flip', 'btn-cell-erase-bg', 'btn-cell-undo',
    'cell-refiner-stage', 'cell-refiner-canvas', 'btn-cell-copy-prompt', 'btn-cell-clear',
  ]) {
    assert.equal(html.includes(`id="${requiredId}"`), true, `index.html 缺少节点 #${requiredId}`);
  }
  assert.equal(/>翻转<\/button>/.test(html), true, '#btn-cell-flip 按钮短名应为「翻转」');
  assert.equal(/>补去残底<\/button>/.test(html), true, '#btn-cell-erase-bg 按钮短名应为「补去残底」');
  assert.equal(/>撤销<\/button>/.test(html), true, '#btn-cell-undo 按钮短名应为「撤销」');

  assert.equal(css.includes('color: var(--accent-ink);'), true);
  assert.equal(css.includes('cursor: crosshair'), true, '单格补去残底画布应使用十字准星光标');
  assert.equal(css.includes(':-webkit-autofill'), true);
  for (const token of ['--l-bg', '--d-bg', '--l-accent: #5A6B5C', '--d-accent: #9EB5A1', 'data-palette="clay"', 'data-palette="slate"', 'data-palette="pebble"', 'data-theme="dark"', 'data-theme="light"']) {
    assert.equal(css.includes(token), true, `styles.css 缺少亮暗双模或莫兰迪变量: ${token}`);
  }

  assert.equal(DEFAULT_PROPORTION_ID, 'balanced');
  assert.equal(PROPORTION_PRESETS.length, 3);
  assert.deepEqual(PROPORTION_PRESETS.map((p) => p.id), ['chibi', 'balanced', 'natural']);
  assert.equal(getProportionPreset('unknown').id, 'balanced');

  const builtInStylePresets = STYLE_PRESETS.filter((s) => s.id !== 'custom');
  assert.equal(builtInStylePresets.length, 8);
  for (const preset of builtInStylePresets) {
    assert.equal(preset.swatchUrl, `/workshop/style-demos/swatch-${preset.id}.png`);
    assert.equal(fs.existsSync(path.join(WORKSHOP_DIR, 'style-demos', `swatch-${preset.id}.png`)), true);
  }

  assert.equal(BATCH_META.length, 8);
  assert.equal(POSE_SLOTS.length, 40);
  assert.deepEqual(PHOTO_TAG_OPTIONS[0], { id: 'front', label: '正面', short: '正' });
  assert.equal(appJs.includes('沿用当前'), true);

  const over36 = '一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五六EXTRA999';
  assert.equal(resolveStyleText('custom', over36).includes('EXTRA999'), false);
  const over60 = '一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十TAIL888';
  assert.equal(cleanTraitText(over60).length, 60);
});

// ── 测试 2：提示词结构不变量与契约测试（兼容槽位 B 的 MAX_PROMPT_CHARS <= 450 升级） ──

test('提示词结构不变量契约：#FF00FF 色键、无矛盾贴纸/白边词、批次画幅区分与 MAX_PROMPT_CHARS 动态门禁', () => {
  assert.equal(promptKitMod.MAX_PROMPT_CHARS, 450, 'MAX_PROMPT_CHARS 必须显式导出且等于 450');
  assert.equal(typeof promptKitMod.facingLock, 'function', 'prompt-kit.js 必须导出 facingLock 朝向算子');
  assert.equal(typeof promptKitMod.composePrompt, 'function', 'prompt-kit.js 必须导出 composePrompt 声明式组合器');
  const promptLines = readWorkshopFile('prompt-kit.js').split('\n').length - 1;
  assert.ok(promptLines <= 950, `prompt-kit.js 必须 <= 950 行，当前为 ${promptLines}`);
  assert.ok(promptKitMod.facingLock('right', { isGrid: true, isFullJump: true }).length > 0);
  const hasMaxCharsExport = true;

  const builtInPresets = STYLE_PRESETS.filter((s) => s.id !== 'custom');
  const forbiddenTokens = ['水印', '贴纸', '人手', '手指', '衣架', '夹子', '大黑', '团子', '奥利奥'];
  const refCatSample = { key: 'my-cats/mimi', packId: 'my-cats', variantId: 'mimi', name: '雪球', thumbUrl: '/templates/dahei/thumbs/dahei.png' };
  const photoMatrix = [
    [],
    [{ tag: 'front' }, { tag: 'closeup' }],
    [{ tag: 'right' }, { tag: 'left' }],
    [{ tag: 'front' }, { tag: 'closeup' }, { tag: 'right' }, { tag: 'left' }],
  ];

  const assertPromptContract = (text, label, { allowOutline = false, expectGrid = 'none' } = {}) => {
    assert.equal(typeof text === 'string' && text.trim().length > 20, true, `${label} 不能为空`);
    assert.equal(/#ff00ff/i.test(text), true, `${label} 必须包含 #FF00FF 色键背景约束`);
    if (!allowOutline) {
      for (const bad of forbiddenTokens) {
        assert.equal(text.includes(bad), false, `${label} 不应包含冲突或硬编码词 "${bad}"`);
      }
    }
    if (expectGrid === 'quad') {
      assert.equal(/(2×2|2x2|四格)/i.test(text), true, `${label} 必须声明 2×2 / 四格结构`);
    } else if (expectGrid === 'oct') {
      assert.equal(/(16:9|4×2|4x2|八格)/i.test(text), true, `${label} 必须声明 16:9 / 4×2 / 八格结构`);
    } else if (expectGrid === 'single') {
      assert.equal(/(2×2|4×2|四格|八格)/.test(text), false, `${label} 单猫模式严禁混入多格排版词`);
    }
    if (hasMaxCharsExport) {
      assert.ok(
        text.length <= promptKitMod.MAX_PROMPT_CHARS,
        `${label} 字数 ${text.length} 超出 MAX_PROMPT_CHARS (${promptKitMod.MAX_PROMPT_CHARS})`
      );
    }
  };

  for (const prop of PROPORTION_PRESETS) {
    for (const preset of builtInPresets) {
      const sp = buildSinglePosePrompt({ proportionId: prop.id, styleId: preset.id, refPhotos: photoMatrix[1] });
      assertPromptContract(sp, `单图速成 (${prop.id}×${preset.id})`, { expectGrid: 'single' });

      for (let b = 0; b < BATCH_META.length; b++) {
        const gridKind = BATCH_META[b].keys.length === 8 ? 'oct' : 'quad';
        for (const hasLockedRef of [false, true]) {
          const bp = buildBatchPrompt({
            batchIndex: b,
            proportionId: prop.id,
            styleId: preset.id,
            hasLockedRef,
            isEditingLocked: hasLockedRef && b === 0,
            hasMirrorGuide: b === 6 && hasLockedRef,
            refPhotos: photoMatrix[b % photoMatrix.length],
          });
          assertPromptContract(bp, `批次 ${b} (${prop.id}×${preset.id}, locked=${hasLockedRef})`, { expectGrid: gridKind });
        }
      }
    }

    for (let c = 0; c < POSE_SLOTS.length; c++) {
      const cp = buildSingleCellPrompt({
        cellIndex: c,
        proportionId: prop.id,
        styleId: 'cartoon',
        hasLockedRef: c >= 4,
        refPhotos: photoMatrix[3],
      });
      assertPromptContract(cp, `单格 ${c}:${POSE_SLOTS[c].key} (${prop.id})`, { expectGrid: 'single' });
    }
  }

  for (let b = 0; b < BATCH_META.length; b++) {
    const gridKind = BATCH_META[b].keys.length === 8 ? 'oct' : 'quad';
    assertPromptContract(buildBatchPrompt({ batchIndex: b, styleRefCat: refCatSample }), `styleRefCat 批次 ${b}`, { expectGrid: gridKind });
  }
  assertPromptContract(buildSinglePosePrompt({ styleRefCat: refCatSample }), 'styleRefCat 单图', { expectGrid: 'single' });

  // 各批次、各比例与花纹特征必须具备真实区分度
  assert.equal(new Set(BATCH_META.map((_, b) => buildBatchPrompt({ batchIndex: b, hasLockedRef: b > 0 }))).size, 8);
  assert.equal(new Set(PROPORTION_PRESETS.map((p) => buildSinglePosePrompt({ proportionId: p.id }))).size, 3);
  const withTraits = buildSinglePosePrompt({ traits: '左耳小缺角与琥珀异瞳' });
  assert.equal(withTraits.includes('左耳小缺角与琥珀异瞳'), true);

  // 自定义画风显式要求白边/贴纸时不应再输出反白边禁令
  for (const borderCustom of ['Q版贴纸白边', 'cute die-cut sticker', 'white outline']) {
    assert.equal(wantsOutlineBorder('custom', borderCustom), true);
    const customPrompt = buildBatchPrompt({ batchIndex: 0, styleId: 'custom', customStyle: borderCustom });
    assertPromptContract(customPrompt, `自定义描边 (${borderCustom})`, { allowOutline: true, expectGrid: 'quad' });
    assert.equal(customPrompt.includes('严禁白色外描边'), false);
  }
});

// ── 测试 3：窄边界三模块（workshopApi / fleetStore / studioStore 零暗字段）独立单测 ──

test('workshopApi、fleetStore 与 studioStore 窄边界单测（断言彻底零 _*LoadMap 暗字段）', async () => {
  installWorkshopDomFromHtml(readWorkshopFile('index.html'));

  // 1) workshopApi 正常返回完整 JSON、错误码透传与友好中文错误翻译
  const seenRequests = [];
  const customApi = createWorkshopApi(async (reqPath, init = {}) => {
    seenRequests.push({ path: reqPath, method: init.method || 'GET', body: init.body ? JSON.parse(init.body) : null });
    if (reqPath === '/api/fail-network') throw new TypeError('Failed to fetch');
    if (reqPath === '/api/fail-biz') {
      return {
        ok: false,
        status: 422,
        async json() { return { ok: false, code: 'messy_photo', error: 'background too complex' }; },
      };
    }
    return {
      ok: true,
      status: 200,
      async json() { return { ok: true, echoed: reqPath }; },
    };
  });

  const okState = await customApi.getState();
  assert.equal(okState.ok, true);
  assert.equal(okState.echoed, '/api/state');
  await customApi.connectAgent('cursor', false);
  assert.deepEqual(seenRequests.at(-1), { path: '/api/agents/connect', method: 'POST', body: { client: 'cursor', force: false } });
  await customApi.getCatPoses('pack a', 'cat/1');
  assert.equal(seenRequests.at(-1).path, '/api/workshop/cat-poses?packId=pack%20a&variantId=cat%2F1');

  await assert.rejects(() => customApi.api('/api/fail-network'), (err) => err.status === 0 && err.message.length > 0);
  await assert.rejects(() => customApi.postJson('/api/fail-biz', {}), (err) => err.status === 422 && err.code === 'messy_photo');
  assert.equal(typeof workshopApi.sliceBatch, 'function');
  assert.equal(typeof workshopApi.normalizePoses, 'function');

  // 2) fleetStore 状态同步、checkingUpdate 并发保护与菜单关闭钩子
  const fleet = createFleetStore();
  const initialVersion = fleet.version;
  assert.match(initialVersion, /^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$/);
  assert.equal(fleet.nextSyncSeq(), 1);
  fleet.applyServerState({
    version: 'v2.3.0',
    packs: [{ id: 'dahei' }],
    settings: { petHidden: true },
    update: { latestVersion: '2.4.0', hasUpdate: true },
  });
  assert.equal(fleet.version, '2.3.0');
  assert.equal(fleet.packs.length, 1);
  assert.equal(fleet.update.latestVersion, '2.4.0');

  fleet.checkingUpdate = true;
  fleet.applyServerState({ packs: [], settings: {}, update: null });
  assert.equal(fleet.update.latestVersion, '2.4.0', 'checkingUpdate 期间不应被轮询覆盖 update');
  fleet.checkingUpdate = false;

  let closedHookCount = 0;
  let removedNode = false;
  fleet.openMenu({ remove() { removedNode = true; } }, () => { closedHookCount += 1; });
  fleet.closeMenu();
  assert.equal(removedNode, true);
  assert.equal(closedHookCount, 1);
  assert.equal(fleet.menuEl, null);
  fleet.reset();
  assert.equal(fleet.version, initialVersion);
  assert.equal(fleet.syncSeq, 0);

  // 3) studioStore 封闭图像缓存与彻底零 _*LoadMap 暗字段校验
  const studio = createStudioStore();
  const assertZeroDarkFields = (obj) => {
    for (const k of [...Object.keys(obj), ...Object.getOwnPropertyNames(obj)]) {
      assert.equal(k.startsWith('_'), false, `studioStore 严禁出现下划线暗字段: ${k}`);
      assert.equal(/LoadMap|Imgs$/.test(k), false, `studioStore 严禁暴露旧缓存字典字段: ${k}`);
    }
  };
  assertZeroDarkFields(studio);

  const [pImg, dImg, sImg, rImg] = await Promise.all([
    studio.ensureProportionDemoLoaded('chibi'),
    studio.ensureStyleDemoLoaded('watercolor'),
    studio.ensureStyleSwatchLoaded('watercolor'),
    studio.ensureStyleRefCatLoaded({
      packId: 'my-cats',
      variantId: 'tuanzi',
      thumbUrl: '/templates/dahei/thumbs/dahei.png',
      hasSeparateThumb: true,
    }),
  ]);
  assert.ok(pImg && dImg && sImg && rImg);
  assert.equal(studio.getActiveStyleDemoImg('watercolor'), dImg);
  assertZeroDarkFields(studio);

  // 单格撤销栈与重置行为
  studio.cells[0] = {
    rawDataUrl: 'data:image/png;base64,AAA',
    dataUrl: 'data:image/png;base64,BBB',
    img: createSyntheticImage(16, 16),
    bounds: { empty: false, sx: 0, sy: 0, sw: 16, sh: 16 },
    anchor: { footY: 0.94, footL: 0.22, footR: 0.74 },
  };
  assert.equal(studio.canUndoCell(0), false);
  studio.pushCellUndo(0);
  assert.equal(studio.canUndoCell(0), true);
  const popped = studio.popCellUndo(0);
  assert.deepEqual(popped, {
    rawDataUrl: 'data:image/png;base64,AAA',
    dataUrl: 'data:image/png;base64,BBB',
    anchor: { footY: 0.94, footL: 0.22, footR: 0.74 },
  });
  assert.equal(studio.canUndoCell(0), false);

  studio.eraserActive = true;
  studio.walkWarning = 'frozen';
  studio.pushCellUndo(0);
  studio.resetForNewCat();
  assert.equal(studio.eraserActive, false);
  assert.equal(studio.walkWarning, '');
  assert.equal(studio.cellUndoMap.size, 0);
  assertZeroDarkFields(studio);
});

// ── 测试 4：stage-probe 消费权威锚点、flipFootAnchor、旧探测彻底移除及 4 大接口锚点契约 ──

test('stage-probe 消费后端权威锚点、flipFootAnchor 镜像、旧像素探测彻底移除与 4 接口锚点/walkWarning 联动', async () => {
  const html = readWorkshopFile('index.html');
  const doc = installWorkshopDomFromHtml(html);

  assert.equal('probeFootContact' in stageProbeMod, false, 'probeFootContact 必须已彻底删除');
  assert.equal('getCachedFootContact' in stageProbeMod, false, 'getCachedFootContact 必须已彻底删除');
  assert.equal('detectWalkGaitCollapse' in stageProbeMod, false, 'detectWalkGaitCollapse 必须已彻底删除');

  // 1) flipFootAnchor 与 computeSpriteBox 零像素扫描直接消费权威锚点
  const authAnchor = { footY: 0.92, footL: 0.20, footR: 0.68 };
  const flipped = flipFootAnchor(authAnchor);
  assert.equal(flipped.footY, 0.92);
  assert.ok(Math.abs(flipped.footL - 0.32) < 1e-6);
  assert.ok(Math.abs(flipped.footR - 0.80) < 1e-6);

  const stdImg = createSyntheticImage(192, 208, ({ fillRect }) => fillRect(40, 30, 100, 160, [80, 90, 84, 255]));
  const boxWithAnchor = computeSpriteBox(stdImg, null, authAnchor);
  assert.equal(stdImg._probeDraws, 0, 'computeSpriteBox 绝不能再扫描图像像素');
  assert.equal(boxWithAnchor.footYCore, 0.92);
  assert.equal(boxWithAnchor.footL, 0.20);
  assert.equal(boxWithAnchor.footR, 0.68);

  const boxDefault = computeSpriteBox(stdImg, null, null);
  assert.equal(stdImg._probeDraws, 0);
  assert.equal(boxDefault.footYCore, DEFAULT_FOOT_ANCHOR.footY);
  assert.equal(boxDefault.footL, DEFAULT_FOOT_ANCHOR.footL);
  assert.equal(boxDefault.footR, DEFAULT_FOOT_ANCHOR.footR);

  assert.equal(normalizeFootAnchor(null, false).footY, 0.98);

  const shadowCv = doc.createElement('canvas');
  const shadowCtx = shadowCv.getContext('2d');
  drawContactShadow(shadowCtx, boxWithAnchor, { cx: 130, groundY: 156, isDark: false });
  const gradOpA = shadowCtx._ops.find((o) => o.type === 'createRadialGradient');
  shadowCtx._resetOps();
  drawContactShadow(shadowCtx, computeSpriteBox(stdImg, null, flipped), { cx: 130, groundY: 156, isDark: false });
  const gradOpB = shadowCtx._ops.find((o) => o.type === 'createRadialGradient');
  assert.ok(Math.abs((gradOpA.tx - 130) + (gradOpB.tx - 130)) < 1e-4, '翻转锚点后的接触阴影水平偏移应严格对称镜像');

  // 2) 4 个后端接口（batch-slice / normalize-poses / preview-cat / cat-poses）权威锚点与 walkWarning 契约
  const sampleDataUrl = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/iZk9HQAAAABJRU5ErkJggg==';
  let normWalkWarning = '';
  let normAnchors = {};
  let catPosesWalkWarning = 'no_swap';

  globalThis.fetch = async (url, options = {}) => {
    const reqPath = String(url);
    const body = options.body ? JSON.parse(options.body) : null;
    if (reqPath === '/api/state') {
      return {
        ok: true, status: 200,
        async json() {
          return {
            ok: true,
            settings: { settingsVersion: 4, activeCats: [{ packId: 'my-cats', variantId: 'walker', primary: true }] },
            packs: [{
              id: 'my-cats', name: '我的猫咪', isTemplate: false,
              variants: [
                { id: 'walker', name: '迈步猫', poseCount: 16, thumbUrl: sampleDataUrl },
                { id: 'solo', name: '单图猫', singleImage: true, layout: 'single-image', cols: 1, rows: 1, thumbUrl: sampleDataUrl },
              ],
            }],
          };
        },
      };
    }
    if (reqPath === '/api/workshop/batch-slice') {
      const cells = (body.keys || []).map((k, idx) => ({
        slot: idx,
        key: k,
        previewBase64: `${sampleDataUrl}#slice-${k}`,
        footY: 0.91,
        footL: 0.21,
        footR: 0.69,
      }));
      return {
        ok: true, status: 200,
        async json() { return { ok: true, batchIndex: body.batchIndex, cells, walkWarning: 'frozen' }; },
      };
    }
    if (reqPath === '/api/workshop/normalize-poses') {
      const keys = Object.keys(body.frames || {});
      return {
        ok: true, status: 200,
        async json() {
          return {
            ok: true,
            frames: Object.fromEntries(keys.map((k) => [k, `${sampleDataUrl}#norm-${k}`])),
            scales: Object.fromEntries(keys.map((k) => [k, 1])),
            anchors: normAnchors,
            ...(normWalkWarning ? { walkWarning: normWalkWarning } : {}),
          };
        },
      };
    }
    if (reqPath === '/api/workshop/preview-cat') {
      return {
        ok: true, status: 200,
        async json() {
          return { ok: true, previewUrl: `${sampleDataUrl}#preview`, anchor: { footY: 0.93, footL: 0.26, footR: 0.74 } };
        },
      };
    }
    if (reqPath.startsWith('/api/workshop/cat-poses')) {
      if (reqPath.includes('variantId=solo')) {
        return {
          ok: true, status: 200,
          async json() {
            return {
              ok: true,
              frames: { idle_open: `${sampleDataUrl}#solo` },
              anchors: { idle_open: { footY: 0.95, footL: 0.25, footR: 0.75 } },
            };
          },
        };
      }
      return {
        ok: true, status: 200,
        async json() {
          return {
            ok: true,
            frames: { idle_open: `${sampleDataUrl}#w0`, walk_right_0: `${sampleDataUrl}#wr0`, walk_right_1: `${sampleDataUrl}#wr1` },
            anchors: {
              idle_open: { footY: 0.94, footL: 0.23, footR: 0.73 },
              walk_right_0: { footY: 0.90, footL: 0.19, footR: 0.71 },
              walk_right_1: { footY: 0.91, footL: 0.28, footR: 0.78 },
            },
            walkWarning: catPosesWalkWarning,
          };
        },
      };
    }
    return { ok: true, status: 200, async json() { return { ok: true }; } };
  };

  const appMod = await import(`./app.js?anchors=${Date.now()}`);
  assert.equal('getCachedFootContact' in appMod, false);
  assert.equal('detectWalkGaitCollapse' in appMod, false);
  await new Promise((r) => setTimeout(r, 25));

  const { studioStore } = appMod;

  // batch-slice 锚点与 frozen 步态警告同步
  doc.getElementById('btn-goto-create').click();
  doc.getElementById('batch-tabs').children[2].click();
  normAnchors = { walk_right_0: { footY: 0.89, footL: 0.18, footR: 0.67 } };
  normWalkWarning = 'frozen';
  await doc.getElementById('batch-dropzone').ondrop({
    preventDefault() {},
    dataTransfer: { files: [{ name: 'walk8.png', type: 'image/png', size: 1024 }] },
  });
  await new Promise((r) => setTimeout(r, 25));

  const wr0Idx = POSE_INDEX_BY_KEY.walk_right_0;
  const wr1Idx = POSE_INDEX_BY_KEY.walk_right_1;
  assert.deepEqual(studioStore.cells[wr0Idx].anchor, { footY: 0.89, footL: 0.18, footR: 0.67 }, 'normalize-poses 返回的锚点应覆盖更新 cell.anchor');
  assert.deepEqual(studioStore.cells[wr1Idx].anchor, { footY: 0.91, footL: 0.21, footR: 0.69 }, 'batch-slice 返回的 cell 级 footY/L/R 应保留在 cell.anchor');
  assert.equal(studioStore.walkWarning, 'frozen');
  assert.equal(doc.getElementById('batch-status-msg').textContent.includes('腿部未迈动'), true);
  assert.equal(doc.getElementById('stage-hint-note').textContent.includes('腿部未迈动'), true);

  // preview-cat 写入 singleCat.anchor
  doc.getElementById('btn-mode-single').click();
  await doc.getElementById('single-dropzone').ondrop({
    preventDefault() {},
    dataTransfer: { files: [{ name: 'single.png', type: 'image/png', size: 1024 }] },
  });
  await new Promise((r) => setTimeout(r, 25));
  assert.deepEqual(studioStore.singleCat.anchor, { footY: 0.93, footL: 0.26, footR: 0.74 });

  // cat-poses 写入各 cell.anchor 与 no_swap 步态警告，单图猫写入 singleCat.anchor
  const cards = doc.getElementById('gallery-list').querySelectorAll('.cat-card');
  const walkerCard = cards.find((c) => c.querySelector('.cat-name')?.textContent === '迈步猫');
  walkerCard.querySelector('.refine-jump-btn').click({ stopPropagation() {} });
  await new Promise((r) => setTimeout(r, 30));
  assert.equal(studioStore.walkWarning, 'no_swap');
  assert.deepEqual(studioStore.cells[POSE_INDEX_BY_KEY.walk_right_0].anchor, { footY: 0.90, footL: 0.19, footR: 0.71 });
  assert.equal(doc.getElementById('stage-hint-note').textContent.includes('左右脚交替'), true);

  const soloCard = doc.getElementById('gallery-list').querySelectorAll('.cat-card')
    .find((c) => c.querySelector('.cat-name')?.textContent === '单图猫');
  soloCard.querySelector('.refine-jump-btn').click({ stopPropagation() {} });
  await new Promise((r) => setTimeout(r, 30));
  assert.deepEqual(studioStore.singleCat.anchor, { footY: 0.95, footL: 0.25, footR: 0.75 });
});

// ── 测试 5：单格精修纯前端微工具（翻转像素镜像+锚点镜像、局部 4 邻域容差去残底、一键撤销） ──

test('单格微工具像素级校验：翻转镜像与锚点翻转、局部连通域去残底（保护非连通同色与邻近猫体）、多步撤销与自动退出', async () => {
  const html = readWorkshopFile('index.html');
  const doc = installWorkshopDomFromHtml(html);

  globalThis.fetch = async () => ({
    ok: true, status: 200,
    async json() { return { ok: true, packs: [], settings: {} }; },
  });

  const appMod = await import(`./app.js?microtools=${Date.now()}`);
  const { studioStore } = appMod;
  await new Promise((r) => setTimeout(r, 20));

  doc.getElementById('btn-goto-create').click();

  // 构造 16×16 合成单格图像：
  // - 左上角 (0..3, 0..3) 为连通残底块 A [240, 24, 176, 255]，其中 (3, 1) 为容差 <= 46 的噪点像素 [225, 36, 162, 255]
  // - 中部猫体躯干 (4..11, 2..13) 为猫身深灰绿 [68, 86, 72, 255]，左侧特征耳斑 (4, 3) 为暖橘色 [226, 142, 68, 255]
  // - 猫体内部不连通同色小块 B (7..8, 7..8) 同样为 [240, 24, 176, 255]（四周被猫体完全隔离，不与外部残底连通）
  const RESIDUAL_COLOR = [240, 24, 176, 255];
  const NOISY_RESIDUAL = [225, 36, 162, 255];
  const CAT_BODY = [68, 86, 72, 255];
  const LEFT_SPOT = [226, 142, 68, 255];

  const origImg = createSyntheticImage(16, 16, ({ fillRect, setPixel }) => {
    fillRect(0, 0, 4, 4, RESIDUAL_COLOR);
    setPixel(3, 1, ...NOISY_RESIDUAL);
    fillRect(4, 2, 8, 12, CAT_BODY);
    setPixel(4, 3, ...LEFT_SPOT);
    fillRect(7, 7, 2, 2, RESIDUAL_COLOR);
  });

  // 先直接验证导出的纯 Canvas 工具函数
  const directErasedUrl = eraseConnectedBgAtPoint(origImg, 1, 1, 46);
  assert.ok(directErasedUrl.startsWith('data:image/png;base64,'));
  const directErasedImg = new globalThis.Image();
  directErasedImg.src = directErasedUrl;
  assert.equal(getPixelAt(directErasedImg, 0, 0)[3], 0, '点击连通块内的残底像素应设 alpha=0');
  assert.equal(getPixelAt(directErasedImg, 3, 1)[3], 0, '容差 <= 46 的连通噪点残底像素也应一并清除');
  assert.deepEqual(getPixelAt(directErasedImg, 7, 7), RESIDUAL_COLOR, '被猫体隔开的不连通同色像素必须完好保护');
  assert.deepEqual(getPixelAt(directErasedImg, 4, 3), LEFT_SPOT, '紧邻残底但色差 > 46 的猫体像素必须完好保护');

  const directFlippedUrl = flipImageCanvasDataUrl(origImg);
  const directFlippedImg = new globalThis.Image();
  directFlippedImg.src = directFlippedUrl;
  assert.deepEqual(getPixelAt(directFlippedImg, 15 - 4, 3), LEFT_SPOT, '水平翻转后原 x=4 暖橘斑应精确镜像到 x=11');
  assert.deepEqual(getPixelAt(directFlippedImg, 15, 0), RESIDUAL_COLOR, '原 x=0 残底应镜像到 x=15');

  // 再验证工坊完整 DOM 交互链路（翻转 -> 开启补去残底 -> 点击画布擦除 -> 两步一键撤销 -> 切格自动退出）
  const origUrl = (() => {
    const cv = doc.createElement('canvas');
    cv.width = 16;
    cv.height = 16;
    cv.getContext('2d').drawImage(origImg, 0, 0, 16, 16);
    return cv.toDataURL();
  })();

  studioStore.cells[0] = {
    rawDataUrl: `${origUrl}#raw0`,
    dataUrl: origUrl,
    img: origImg,
    bounds: { empty: false, sx: 0, sy: 0, sw: 16, sh: 16 },
    anchor: { footY: 0.94, footL: 0.20, footR: 0.70 },
  };
  doc.getElementById('pose-cell-0').click();

  const flipBtn = doc.getElementById('btn-cell-flip');
  const eraseBtn = doc.getElementById('btn-cell-erase-bg');
  const undoBtn = doc.getElementById('btn-cell-undo');
  const stageWrap = doc.getElementById('cell-refiner-stage');
  const refinerCv = doc.getElementById('cell-refiner-canvas');

  assert.equal(undoBtn.hidden, true);
  assert.equal(undoBtn.disabled, true);
  assert.equal(stageWrap.hidden, true);

  // 1) 点击「翻转」
  await flipBtn.onclick();
  assert.equal(undoBtn.hidden, false);
  assert.equal(undoBtn.disabled, false);
  assert.equal(studioStore.cells[0].anchor.footY, 0.94);
  assert.ok(Math.abs(studioStore.cells[0].anchor.footL - 0.30) < 1e-6);
  assert.ok(Math.abs(studioStore.cells[0].anchor.footR - 0.80) < 1e-6);
  assert.deepEqual(getPixelAt(studioStore.cells[0].img, 11, 3), LEFT_SPOT);

  // 2) 点击「补去残底」进入精修画布态，并在右上角镜像后的残底区域 (x=14, y=1) 点击清除
  eraseBtn.onclick();
  assert.equal(studioStore.eraserActive, true);
  assert.equal(stageWrap.hidden, false);
  assert.equal(eraseBtn.classList.contains('is-active'), true);

  refinerCv.width = 16;
  refinerCv.height = 16;
  await refinerCv.onclick({ clientX: 14.5, clientY: 1.5 });
  await new Promise((r) => setTimeout(r, 15));

  assert.equal(getPixelAt(studioStore.cells[0].img, 15, 0)[3], 0, '镜像到右上角的连通残底应被擦除为透明');
  assert.equal(getPixelAt(studioStore.cells[0].img, 12, 1)[3], 0, '容差内邻接残底像素也应擦除');
  assert.deepEqual(getPixelAt(studioStore.cells[0].img, 8, 7), RESIDUAL_COLOR, '猫体内部隔离的同色像素保持不透明');
  assert.deepEqual(getPixelAt(studioStore.cells[0].img, 11, 3), LEFT_SPOT, '猫体暖橘斑保持完好');

  // 3) 第一次点击「撤销」：恢复到翻转后、擦除前
  await undoBtn.onclick();
  assert.equal(getPixelAt(studioStore.cells[0].img, 15, 0)[3], 255, '撤销第 1 步应恢复被擦除的右上角像素');
  assert.deepEqual(getPixelAt(studioStore.cells[0].img, 11, 3), LEFT_SPOT);
  assert.equal(undoBtn.hidden, false);

  // 4) 第二次点击「撤销」：恢复到翻转前原始图像、原始 rawDataUrl 与原始锚点，且撤销按钮自动隐藏禁用
  await undoBtn.onclick();
  assert.equal(studioStore.cells[0].rawDataUrl, `${origUrl}#raw0`);
  assert.deepEqual(studioStore.cells[0].anchor, { footY: 0.94, footL: 0.20, footR: 0.70 });
  assert.deepEqual(getPixelAt(studioStore.cells[0].img, 4, 3), LEFT_SPOT);
  assert.equal(undoBtn.hidden, true);
  assert.equal(undoBtn.disabled, true);

  // 5) 切换选中格自动退出补去残底态
  assert.equal(studioStore.eraserActive, true);
  doc.getElementById('pose-cell-1').click();
  assert.equal(studioStore.eraserActive, false);
  assert.equal(stageWrap.hidden, true);
});

// ── 测试 6：agents-panel.js 完整独立单测（列表渲染、接入/修复/断开/Magpie 冲突、复制指令与异常容错） ──

test('agents-panel.js 完整单测：客户端列表渲染、连接/更新位置/断开与 Magpie 409 强制重试、通用指令复制、测试强提醒与异常容错', async () => {
  const html = readWorkshopFile('index.html');
  const doc = installWorkshopDomFromHtml(html);

  const fleet = createFleetStore();
  const toasts = [];
  let dialogConfirmResult = true;
  let gotoCreateCalled = 0;
  const apiLog = [];

  let statusPayload = {
    ok: true,
    platform: 'windows',
    inApplications: false,
    executablePath: '\\\\nas\\share\\MeowPet.exe',
    universalSnippet: '{"mcpServers":{"meow":{"command":"MeowPet","args":["mcp"]}}}',
    clients: [
      { id: 'cursor', name: 'Cursor', mode: 'mcp', installed: true, connected: false, pathDrift: false, snippet: 'cursor-mcp-json', companionRule: 'cursor-rule' },
      { id: 'claude', name: 'Claude Desktop', mode: 'mcp', installed: true, connected: true, pathDrift: true },
      { id: 'codex', name: 'Codex CLI', mode: 'hook', installed: true, connected: true, pathDrift: false },
      { id: 'windsurf', name: 'Windsurf', mode: 'mcp', installed: true, connected: false, managedByMagpie: true, snippet: 'magpie-snippet', companionRule: 'magpie-rule' },
      { id: 'web-guide', name: '豆包网页指引', mode: 'guide', isGuide: true, snippet: 'guide-copy-text' },
    ],
  };
  let failNextStatus = false;
  let conflictOnceOnCursor = true;

  const mockApi = createWorkshopApi(async (reqPath, init = {}) => {
    const body = init.body ? JSON.parse(init.body) : null;
    apiLog.push({ path: reqPath, method: init.method || 'GET', body });
    if (reqPath === '/api/agents/status') {
      if (failNextStatus) throw new Error('本地服务暂不可达');
      return { ok: true, status: 200, async json() { return statusPayload; } };
    }
    if (reqPath === '/api/agents/connect') {
      if (body.client === 'cursor' && !body.force && conflictOnceOnCursor) {
        conflictOnceOnCursor = false;
        return {
          ok: false,
          status: 409,
          async json() { return { ok: false, code: 'MAGPIE_MANAGED', error: 'Cursor 已由 Magpie 托管' }; },
        };
      }
      statusPayload = {
        ...statusPayload,
        clients: statusPayload.clients.map((c) => (c.id === body.client ? { ...c, connected: true, pathDrift: false } : c)),
      };
      return { ok: true, status: 200, async json() { return { ok: true }; } };
    }
    if (reqPath === '/api/agents/disconnect') {
      statusPayload = {
        ...statusPayload,
        clients: statusPayload.clients.map((c) => (c.id === body.client ? { ...c, connected: false, pathDrift: false } : c)),
      };
      return { ok: true, status: 200, async json() { return { ok: true }; } };
    }
    if (reqPath === '/api/companion/test-attention') {
      return { ok: true, status: 200, async json() { return { ok: true }; } };
    }
    return { ok: true, status: 200, async json() { return { ok: true }; } };
  });

  const deps = {
    fleet,
    api: mockApi,
    ui: {
      $: (id) => doc.getElementById(id),
      isWin: false,
      showToast: (msg) => toasts.push(msg),
      flashButtonLabel: (el, tmp) => { el.textContent = tmp; },
      openDialog: async () => dialogConfirmResult,
    },
    onGotoCreate: () => { gotoCreateCalled += 1; },
  };

  // 1) 初次加载渲染客户端行、Windows UNC 共享路径提醒与通用接入卡片
  await refreshAgentsStatusPanel(deps);
  assert.equal(fleet.agentsLoaded, true);
  assert.equal(doc.getElementById('agents-app-notice').hidden, false);
  assert.equal(doc.getElementById('agents-app-notice').textContent.includes('共享网络路径'), true);

  const listEl = doc.getElementById('agents-list');
  const cursorRow = listEl.querySelector('[data-agent-id="cursor"]');
  const claudeRow = listEl.querySelector('[data-agent-id="claude"]');
  const codexRow = listEl.querySelector('[data-agent-id="codex"]');
  const windsurfRow = listEl.querySelector('[data-agent-id="windsurf"]');
  const universalRow = listEl.querySelector('.agent-row-universal');
  assert.ok(cursorRow && claudeRow && codexRow && windsurfRow && universalRow);
  assert.equal(claudeRow.textContent.includes('位置已变动'), true);

  // 2) Cursor 首次接入触发 409 MAGPIE_MANAGED -> 弹窗确认后自动以 force: true 重试并刷新为已接入
  const cursorConnectBtn = cursorRow.querySelectorAll('button').find((b) => b.textContent === '一键接入');
  await cursorConnectBtn.onclick();
  const cursorConnectCalls = apiLog.filter((c) => c.path === '/api/agents/connect' && c.body.client === 'cursor');
  assert.deepEqual(cursorConnectCalls.map((c) => c.body), [
    { client: 'cursor', force: false },
    { client: 'cursor', force: true },
  ]);

  // 3) Claude 路径漂移修复（「更新位置」）与 Codex「断开」
  const claudeRepairBtn = doc.getElementById('agents-list').querySelector('[data-agent-id="claude"]')
    .querySelectorAll('button').find((b) => b.textContent === '更新位置');
  assert.ok(claudeRepairBtn);
  await claudeRepairBtn.onclick();
  assert.equal(apiLog.some((c) => c.path === '/api/agents/connect' && c.body.client === 'claude'), true);

  const codexDisconnectBtn = doc.getElementById('agents-list').querySelector('[data-agent-id="codex"]')
    .querySelectorAll('button').find((b) => b.textContent === '断开');
  assert.ok(codexDisconnectBtn);
  await codexDisconnectBtn.onclick();
  assert.equal(apiLog.some((c) => c.path === '/api/agents/disconnect' && c.body.client === 'codex'), true);

  // 4) 通用接力指令复制、测试强提醒请求与跳转制作页
  const universalCopyBtn = doc.getElementById('agents-list').querySelector('.agent-row-universal')
    .querySelectorAll('button').find((b) => b.textContent.includes('复制接力指令'));
  await universalCopyBtn.onclick();
  assert.equal(globalThis.navigator.clipboard.lastCopied.includes('mcpServers'), true);

  await triggerTestAttentionPanel(deps, doc.getElementById('btn-test-attention'));
  assert.equal(apiLog.some((c) => c.path === '/api/companion/test-attention' && c.body.alertLevel === 'amber'), true);
  assert.equal(toasts.some((m) => m.includes('测试强提醒')), true);

  doc.getElementById('btn-agents-goto-create').onclick();
  assert.equal(gotoCreateCalled, 1);

  // 5) 异常容错：状态接口报错时隐藏路径提示并在列表内展示友好降级说明，不抛未捕获异常
  failNextStatus = true;
  await refreshAgentsStatusPanel(deps);
  assert.equal(fleet.agentsLoading, false);
  assert.equal(doc.getElementById('agents-app-notice').hidden, true);
  assert.equal(doc.getElementById('agents-list').textContent.length > 0, true);

  // 断开报错时同样优雅提示
  failNextStatus = false;
  dialogConfirmResult = false;
  await mutateAgentConnectionPanel({
    ...deps,
    api: createWorkshopApi(async () => ({ ok: false, status: 500, async json() { return { ok: false, error: 'write failed' }; } })),
  }, 'disconnect', 'codex', 'Codex CLI');
  assert.equal(toasts.length > 0, true);
});

// ── 测试 7：头身比 × styleRefCat、1644×640 参考图拼合、8 批次零毒丸路由、舞台动作、更新横幅与全格式图片兼容 ──

test('工坊全链路集成回归：1644×640 参考图拼合、8 批次零毒丸路由、replaceAllPoses 提交、单图升多批、更新提示与图片格式兜底', async () => {
  const html = readWorkshopFile('index.html');
  const doc = installWorkshopDomFromHtml(html);

  const apiCalls = [];
  const sampleDataUrl = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/iZk9HQAAAABJRU5ErkJggg==';
  let normRound = 0;
  let cutoutMissingUrl = false;
  let statePayload = {
    ok: true,
    version: '2.0.0',
    settings: { settingsVersion: 4, activeCats: [{ packId: 'dahei', variantId: 'dahei', primary: true }], temperament: 'daily', mainScale: 1 },
    update: {
      currentVersion: '2.0.0',
      latestVersion: '2.1.0',
      hasUpdate: true,
      dismissed: false,
      releaseNotes: '新增后端权威足底锚点',
      downloadUrl: 'https://example.com/releases/latest',
      status: 'available',
    },
    packs: [
      { id: 'dahei', name: '内置模板', isTemplate: true, variants: [{ id: 'dahei', name: '大黑', poseCount: 8, thumbUrl: `${sampleDataUrl}#dahei-thumb` }] },
      {
        id: 'my-cats', name: '我的猫咪', isTemplate: false,
        variants: [
          { id: 'mimi', name: '咪咪', singleImage: true, layout: 'single-image', cols: 1, rows: 1, color: '#7A6E63', thumbUrl: `${sampleDataUrl}#mimi-thumb` },
          { id: 'tuanzi', name: '团子', poseCount: 8, color: '#5A6B5C', thumbUrl: `${sampleDataUrl}#tuanzi-thumb` },
        ],
      },
      { id: 'second-pack', name: '第二分组', isTemplate: false, variants: [{ id: 'huahua', name: '花花', thumbUrl: sampleDataUrl }] },
    ],
  };

  globalThis.fetch = async (url, options = {}) => {
    const reqPath = String(url);
    const body = options.body ? JSON.parse(options.body) : null;
    apiCalls.push({ path: reqPath, method: options.method || 'GET', body });

    if (reqPath === '/api/state') {
      return { ok: true, status: 200, async json() { return statePayload; } };
    }
    if (reqPath === '/api/workshop/batch-slice') {
      assert.equal('batchId' in body, false);
      const cells = (body.keys || []).map((k, idx) => ({ slot: idx, key: k, previewBase64: `${sampleDataUrl}#raw-sliced-${k}` }));
      return { ok: true, status: 200, async json() { return { ok: true, batchIndex: body.batchIndex, dominantColor: '#5A6B5C', cells }; } };
    }
    if (reqPath === '/api/workshop/cutout') {
      if (cutoutMissingUrl) return { ok: true, status: 200, async json() { return { ok: true }; } };
      return { ok: true, status: 200, async json() { return { ok: true, dataUrl: `${sampleDataUrl}#cutout-ok` }; } };
    }
    if (reqPath === '/api/workshop/normalize-poses') {
      assert.deepEqual(Object.keys(body), ['frames']);
      const r = ++normRound;
      const keys = Object.keys(body.frames || {});
      return {
        ok: true, status: 200,
        async json() {
          return {
            ok: true,
            frames: Object.fromEntries(keys.map((k) => [k, `${sampleDataUrl}#norm-r${r}-${k}`])),
            scales: Object.fromEntries(keys.map((k) => [k, 1])),
          };
        },
      };
    }
    if (reqPath.startsWith('/api/workshop/cat-poses')) {
      if (reqPath.includes('variantId=mimi')) {
        return {
          ok: true, status: 200,
          async json() { return { ok: true, packId: 'my-cats', variantId: 'mimi', name: '咪咪', color: '#7A6E63', layout: 'single-image', frames: { idle_open: `${sampleDataUrl}#single-mimi-orig` } }; },
        };
      }
      return {
        ok: true, status: 200,
        async json() {
          return {
            ok: true, color: '#6C806E',
            frames: {
              ...Object.fromEntries(POSE_SLOTS.filter((s) => s.isCore).map((s) => [s.key, `${sampleDataUrl}#core-${s.key}`])),
              jump_crouch: `${sampleDataUrl}#old-crouch`,
              jump_leap: `${sampleDataUrl}#old-leap`,
            },
          };
        },
      };
    }
    if (reqPath === '/api/workshop/pack/move') {
      return { ok: true, status: 200, async json() { return { ok: true, moved: { toPackId: 'second-pack', toVariantId: 'tuanzi' } }; } };
    }
    if (reqPath === '/api/update/dismiss') {
      statePayload = { ...statePayload, update: { ...statePayload.update, dismissed: true } };
      return { ok: true, status: 200, async json() { return { ok: true, update: statePayload.update }; } };
    }
    if (reqPath === '/api/update/check') {
      return { ok: true, status: 200, async json() { return { ok: true, update: { currentVersion: '2.0.0', hasUpdate: false, status: 'up_to_date' } }; } };
    }
    return { ok: true, status: 200, async json() { return { ok: true }; } };
  };

  const appMod = await import(`./app.js?e2e=${Date.now()}`);
  const {
    studioStore,
    extractClipboardImageFiles,
    extractKeyedPoseMap,
    pickLockedReferenceFrames,
    handleRefPhotoFiles,
    setRefPhotoTag,
    clearAllRefPhotos,
    buildCurrentReferenceDataUrl,
    isPreviewModeUploaded,
    renderMotionPills,
    pickStageSprite,
    renderStageFrame,
  } = appMod;
  await new Promise((r) => setTimeout(r, 25));

  // 1) 更新提示横幅与忽略/手动检查流转
  assert.equal(doc.getElementById('nav-update-dot').hidden, false);
  assert.equal(doc.getElementById('update-banner').hidden, false);
  await doc.getElementById('btn-update-dismiss').onclick();
  assert.equal(doc.getElementById('nav-update-dot').hidden, true);
  assert.equal(doc.getElementById('update-banner').hidden, true);
  await doc.getElementById('btn-check-update').onclick();
  assert.equal(doc.getElementById('lbl-update-status').textContent, '已是最新版本');

  // 2) 头身比 × styleRefCat 锁定恢复与 1644×640 左叠右大照参考图拼合
  doc.getElementById('panel-create').hidden = false;
  const propSeg = doc.getElementById('seg-proportion');
  propSeg.children[0].click();
  assert.equal(studioStore.proportionId, 'chibi');

  doc.getElementById('btn-style-ref-cat').click();
  const daheiOpt = doc.getElementById('style-ref-popover').querySelectorAll('.style-ref-opt')
    .find((b) => b.dataset.refCatKey === 'dahei/dahei');
  daheiOpt.click();
  assert.equal(propSeg.classList.contains('is-locked'), true);
  assert.equal(doc.getElementById('proportion-lock-note').textContent, '随「大黑」比例');
  doc.getElementById('btn-clear-style-ref').click();
  assert.equal(propSeg.classList.contains('is-locked'), false);
  assert.equal(studioStore.proportionId, 'chibi');

  await handleRefPhotoFiles([
    { name: 'front.png', type: 'image/png', size: 1024 },
    { name: 'closeup.png', type: 'image/png', size: 1024 },
    { name: 'right.png', type: 'image/png', size: 1024 },
    { name: 'left.png', type: 'image/png', size: 1024 },
  ]);
  setRefPhotoTag(0, 'front');
  setRefPhotoTag(1, 'closeup');
  setRefPhotoTag(2, 'right');
  setRefPhotoTag(3, 'left');

  const inspectRef = async (fn) => {
    const idx = doc._canvasContexts.length;
    await fn();
    const ctx = doc._canvasContexts[idx];
    return {
      cv: ctx._canvas,
      texts: ctx._ops.filter((o) => o.type === 'fillText').map((o) => o.text),
      draws: ctx._ops.filter((o) => o.type === 'drawImage'),
    };
  };

  const refB0 = await inspectRef(() => buildCurrentReferenceDataUrl(0, { singleMode: false }));
  assert.equal(refB0.cv.width, 1644);
  assert.equal(refB0.cv.height, 640);
  assert.equal(refB0.draws.length, 4);
  assert.equal(refB0.draws[0].img.src, '/workshop/style-demos/proportion-chibi.png');
  assert.equal(refB0.draws[1].img.src, '/workshop/style-demos/swatch-cartoon.png');
  assert.equal(refB0.draws[2].dw > 500, true);

  // 8 批次零毒丸锁定参考路由
  for (const s of POSE_SLOTS) {
    const img = createSyntheticImage(192, 208);
    img._poseKey = s.key;
    studioStore.cells[s.index] = {
      rawDataUrl: `${sampleDataUrl}#c-${s.key}`,
      dataUrl: `${sampleDataUrl}#c-${s.key}`,
      img,
      bounds: { empty: false, sx: 0, sy: 0, sw: 192, sh: 208 },
      anchor: null,
    };
  }
  assert.equal(pickLockedReferenceFrames(6).some((f) => f.key.startsWith('walk_right')), false);
  const lockedB6 = await inspectRef(() => buildCurrentReferenceDataUrl(6));
  assert.equal(lockedB6.cv.width, 1244);
  assert.equal(lockedB6.cv.height, 520);
  assert.equal(formatPhotoShortLabel('right'), '右侧身花纹依据');
  assert.deepEqual(
    selectReferencePhotosForBatch({ batchIndex: 7, cellKey: 'jump_apex', refPhotos: studioStore.refPhotos.filter((p) => p.tag !== 'right'), hasLockedRef: true }).map((p) => p.tag),
    ['closeup']
  );
  clearAllRefPhotos();

  // 3) 多批切分 rawDataUrl 保真、清空单格与 replaceAllPoses 提交
  doc.getElementById('btn-goto-create').click();
  apiCalls.length = 0;
  const fakePngFile = { name: 'batch.png', type: 'image/png', size: 1024 };
  for (let b = 0; b < 3; b++) {
    doc.getElementById('batch-tabs').children[b].click();
    await doc.getElementById('batch-dropzone').ondrop({ preventDefault() {}, dataTransfer: { files: [fakePngFile] } });
    await new Promise((r) => setTimeout(r, 20));
  }
  assert.equal(studioStore.cells[0].rawDataUrl, `${sampleDataUrl}#raw-sliced-idle_open`);
  doc.getElementById(`pose-cell-${POSE_INDEX_BY_KEY.read}`).click();
  await doc.getElementById('btn-cell-clear').onclick();
  doc.getElementById('inp-cat-name').value = '橘座';
  doc.getElementById('btn-commit-main').click();
  await new Promise((r) => setTimeout(r, 30));
  const batchCommit = apiCalls.filter((c) => c.path === '/api/workshop/commit-batches').pop();
  assert.ok(batchCommit);
  assert.equal(batchCommit.body.replaceAllPoses, true);
  assert.equal('read' in batchCommit.body.frames, false);

  // 4) 单图猫编辑、手动升级多批、旧跳跃键映射与分组移动单一载荷
  const mimiCard = doc.getElementById('gallery-list').querySelectorAll('.cat-card')
    .find((card) => card.querySelector('.cat-name')?.textContent === '咪咪');
  mimiCard.querySelector('.refine-jump-btn').click({ stopPropagation() {} });
  await new Promise((r) => setTimeout(r, 25));
  assert.equal(studioStore.createMode, 'single');
  doc.getElementById('btn-mode-batches').click();
  assert.equal(studioStore.createMode, 'batches');
  assert.equal(studioStore.cells[0].rawDataUrl, `${sampleDataUrl}#single-mimi-orig`);

  const legacyMapped = extractKeyedPoseMap({ frames: { jump_crouch: '/p/u1.png', jump_leap: '/p/u2.png', jump_left: '/p/u3.png', jump_hop: '/p/u4.png' } });
  assert.deepEqual(legacyMapped, {
    jump_crouch: '/p/u1.png', jump_leap: '/p/u2.png', jump_left: '/p/u3.png', jump_hop: '/p/u4.png',
    jump_rise: '/p/u1.png', jump_apex: '/p/u2.png', jump_fall: '/p/u3.png', jump: '/p/u4.png',
  });

  const tuanziCard = doc.getElementById('gallery-list').querySelectorAll('.cat-card')
    .find((c) => c.querySelector('.cat-name')?.textContent === '团子');
  tuanziCard.querySelector('.cat-menu-btn').click({ stopPropagation() {} });
  const moveItem = appMod.fleetStore.menuEl.querySelectorAll('.menu-item').find((b) => b.textContent.includes('移动到分组'));
  moveItem.onclick();
  await doc.getElementById('form-move').onsubmit({ preventDefault() {} });
  const moveCall = apiCalls.find((c) => c.path === '/api/workshop/pack/move');
  assert.deepEqual(Object.keys(moveCall.body).sort(), ['packId', 'targetPackId', 'targetPackName', 'variantId']);

  // 5) cutout 缺少 dataUrl 时报错不塞实心图 + 舞台跳跃与未上传胶囊回退
  doc.getElementById('btn-goto-create').click();
  doc.getElementById('pose-cell-0').click();
  cutoutMissingUrl = true;
  doc.getElementById('inp-cell-replace').dispatchEvent('change', {
    target: { files: [{ name: 'solid.png', type: 'image/png', size: 512 }], value: 'solid.png' },
  });
  await new Promise((r) => setTimeout(r, 20));
  assert.equal(Boolean(studioStore.cells[0].img), false);
  assert.equal(doc.getElementById('refiner-status').classList.contains('is-error'), true);
  cutoutMissingUrl = false;

  studioStore.cells[0] = {
    rawDataUrl: sampleDataUrl, dataUrl: sampleDataUrl,
    img: createSyntheticImage(192, 208), bounds: { empty: false, sx: 0, sy: 0, sw: 192, sh: 208 }, anchor: null,
  };
  renderMotionPills();
  assert.equal(isPreviewModeUploaded('idle'), true);
  assert.equal(isPreviewModeUploaded('jump'), false);
  studioStore.previewMode = 'jump';
  assert.equal(pickStageSprite(1363, 1.363, 260).isUnuploaded, true);
  const stageCtx = doc.getElementById('live-cat-canvas').getContext('2d');
  stageCtx._resetOps();
  assert.equal(renderStageFrame(stageCtx, 260, 176, 1363), true);

  // 6) 全格式图片后缀识别、剪贴板提取与主色采样过滤色键背景
  assert.equal(SUPPORTED_IMAGE_EXT_RE.test('doubao.jfif'), true);
  assert.equal(isSupportedImageFile({ name: 'a.heic', type: '' }), true);
  assert.equal(isSupportedImageFile({ name: 'note.txt', type: 'text/plain' }), false);
  assert.equal(extractClipboardImageFiles({ files: [{ name: 'x.jfif', type: '' }], items: [] }).length, 1);
  const smallPng = await readFileAsDataURL({ name: 'cat.png', type: 'image/png', size: 2048 });
  assert.equal(smallPng.startsWith('data:image/png;base64,'), true);

  const keyBgOrangeCat = createSyntheticImage(28, 28, ({ fillRect }) => {
    fillRect(0, 0, 28, 28, [255, 0, 255, 255]);
    fillRect(9, 9, 10, 10, [216, 142, 78, 255]);
  });
  assert.notEqual(sampleDominantCatColor(keyBgOrangeCat, '#5A6B5C'), '#5A6B5C');

  // 7) v4 单轨化设置消费：normalizeActiveCats 仅消费 activeCats，忽略已废弃的顶层 packId/variantId
  const { normalizeActiveCats } = await import('./gallery-panel.js');
  assert.deepEqual(
    normalizeActiveCats({ packId: 'legacy-pack', variantId: 'legacy-cat' }),
    [{ packId: 'dahei', variantId: 'dahei', primary: true }],
  );
  assert.deepEqual(
    normalizeActiveCats({
      packId: 'legacy-pack',
      variantId: 'cat-b',
      activeCats: [{ packId: 'my-cats', variantId: 'cat-a' }, { packId: 'my-cats', variantId: 'cat-b' }],
    }),
    [{ packId: 'my-cats', variantId: 'cat-a', primary: true }, { packId: 'my-cats', variantId: 'cat-b', primary: false }],
  );
});
