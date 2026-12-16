// MeowPet 2.0 猫咪工坊离线回归测试：零紫色与反 AI Slop 门禁、3 档头身比（Q版大头/灵动萌系/自然实猫）与 8 套画风解耦、无猫材质球左叠右大照拼合、全猫种通用毛色还原原则、单一 HTTP 载荷契约与活体舞台回归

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
  resolveProportionText,
  STYLE_PRESETS,
  getStylePreset,
  CHROMA_BG_RULE,
  HOLD_NO_HAND_RULE,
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

const WORKSHOP_DIR = path.dirname(fileURLToPath(import.meta.url));
const REPO_ROOT = path.resolve(WORKSHOP_DIR, '..');
const readWorkshopFile = (name) => fs.readFileSync(path.join(WORKSHOP_DIR, name), 'utf8');

// ── 轻量离线 DOM + RGBA 像素级 Canvas 2D 桩环境（零外部依赖运行 app.js） ────────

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

function resampleImageToBuffer(img, sx, sy, sw, sh, dw, dh) {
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
      const srcX = Math.min(srcW - 1, Math.max(0, Math.floor(sx + ((dx + 0.5) / dw) * sw)));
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
        type: 'fill',
        tx: curTransform.tx,
        ty: curTransform.ty,
        sx: curTransform.sx,
        sy: curTransform.sy,
        fillStyle: curTransform.fillStyle,
        arc: curTransform._lastArc || null,
      });
    },
    stroke() { ops.push({ type: 'stroke', strokeStyle: this.strokeStyle, lineWidth: this.lineWidth }); },
    fillRect(x, y, w, h) {
      ops.push({ type: 'fillRect', x, y, w, h, fillStyle: curTransform.fillStyle });
    },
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
        pixelBuf = resampleImageToBuffer(img, sx, sy, sw, sh, cw, ch);
      }
      ops.push({
        type: 'drawImage',
        img, sx, sy, sw, sh, dx, dy, dw, dh,
        tx: curTransform.tx, ty: curTransform.ty,
        scaleX: curTransform.sx, scaleY: curTransform.sy,
        rot: curTransform.rot,
        alpha: curTransform.alpha,
        imageSmoothingEnabled: this.imageSmoothingEnabled,
      });
    },
    getImageData(x, y, w, h) {
      const data = pixelBuf && pixelBuf.length === w * h * 4 ? pixelBuf : new Uint8ClampedArray(w * h * 4);
      return { data, width: w, height: h };
    },
    createImageData(w, h) {
      return { data: new Uint8ClampedArray(w * h * 4), width: w, height: h };
    },
    putImageData(imgData) {
      if (imgData?.data) pixelBuf = imgData.data;
    },
  };
  if (canvasRegistry) canvasRegistry.push(ctx);
  return ctx;
}

class MockClassList {
  constructor(owner) { this.owner = owner; this.set = new Set(); }
  _syncFromString(str) {
    this.set = new Set(String(str || '').split(/\s+/).filter(Boolean));
  }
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
  set textContent(v) {
    this._detachChildren();
    this._text = String(v ?? '');
  }
  set innerHTML(v) {
    this._detachChildren();
    this._text = String(v ?? '').replace(/<[^>]+>/g, '');
  }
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
  getBoundingClientRect() { return { left: 0, top: 0, right: 260, bottom: 176, width: 260, height: 176 }; }
  getContext(kind) {
    if (kind !== '2d') return null;
    if (!this._ctx2d) this._ctx2d = createCanvas2DMock(this, this.ownerDocument._canvasContexts);
    return this._ctx2d;
  }
  toDataURL() { return 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/iZk9HQAAAABJRU5ErkJggg=='; }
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
      if (this._src.startsWith('/workshop/style-demos/')) {
        this.width = 256;
        this.height = 256;
        this.naturalWidth = 256;
        this.naturalHeight = 256;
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

// ── 测试 1：零紫色与反 AI Slop 门禁、深色样式修复、死代码清创、3 档头身比与画风解耦契约 ──

test('工坊零紫色与反 AI Slop 门禁、深色 CSS 修复、死元数据/死选择器清创及 3 档头身比与画风解耦契约', () => {
  const html = readWorkshopFile('index.html');
  const css = readWorkshopFile('styles.css');
  const appJs = readWorkshopFile('app.js');
  const promptJs = readWorkshopFile('prompt-kit.js');
  const studioJs = readWorkshopFile('studio-panel.js');
  const galleryJs = readWorkshopFile('gallery-panel.js');
  const agentsJs = readWorkshopFile('agents-panel.js');
  const readmePath = path.join(REPO_ROOT, 'README.md');
  const readme = fs.existsSync(readmePath) ? fs.readFileSync(readmePath, 'utf8') : '';

  const workshopSources = [
    ['index.html', html],
    ['styles.css', css],
    ['app.js', appJs],
    ['prompt-kit.js', promptJs],
    ['studio-panel.js', studioJs],
    ['gallery-panel.js', galleryJs],
    ['agents-panel.js', agentsJs],
  ];

  const legacyDaheiStyleLabel = ['像大黑', '卡通'].join('');
  const legacyRoleLockLabel = ['角色', '锁定'].join('');
  const strictZeroResidueTokens = [
    legacyDaheiStyleLabel,
    'btn-normalize-poses',
    '一键统一大小',
    'inp-ai-key',
    'btn-ai-generate',
    'ai-generate',
    'refine-cell',
    '叠放端坐参考',
    '水平翻转',
    '-5%',
    '+5%',
    'cli/meow-mcp.mjs',
    'cli/meow-hook.mjs',
    'cli/install.mjs',
    'AI_PROVIDERS',
    'SESSION_AI_KEY',
    'loadSessionAiConfig',
    'saveSessionAiConfig',
    'runDirectAiGenerate',
    'fold-ai-gen',
    'fold-direct-ai',
    'sel-ai-provider',
    'inp-ai-base',
    'inp-ai-model',
    'ai-gen-status',
    'data-cell-nudge',
    'data-cell-scale',
    'btn-onion-ref',
    'LEGACY_12_POSE_ORDER',
    '鲜活进阶包',
    '进阶包 A',
    '进阶包 B',
    '进阶包 B+',
    '进阶包 C',
    '进阶包',
    'AI 驱动',
    'Tips',
    'opt-pill',
    'fold-adv-packs',
    'fold-adv-grid',
    'approval-bar',
    'btn-approve-allow',
    'btn-approve-deny',
    '/api/approval/',
    'chk-telemetry',
    'showTelemetryBar',
    'rng-sub-scale',
    'subagentScale',
    'chk-sub-hud',
    'showSubagentHud',
    'sub-hud-children',
    'btn-test-subs',
    'btn-clear-subs',
    '/api/subagents/',
    'seg-safety-gate',
    'safetyGateEnabled',
    'pendingApprovals',
    'STYLE_UPPER_CROP_RATIO',
    'drawUpperStyleSquareCard',
    'cropUpperRatio',
    'buildSingleCatPrompt',
    'fallbackClientCanvas',
    'syncLegacyRefPhotoState',
    'inp-move-new-pack',
  ];

  for (const [name, content] of workshopSources) {
    for (const bad of strictZeroResidueTokens) {
      assert.equal(content.includes(bad), false, `工坊源码 ${name} 不应残留已裁撤或 AI Slop 标识: "${bad}"`);
    }
  }
  assert.equal(promptJs.includes(`'${legacyRoleLockLabel}'`), false, 'prompt-kit.js 必须彻底删除写死的「角色锁定」画布栏位标签');
  assert.equal('buildSingleCatPrompt' in promptKitMod, false, 'prompt-kit.js 应删除零生产调用别名 buildSingleCatPrompt');
  assert.equal('STYLE_UPPER_CROP_RATIO' in promptKitMod, false, 'prompt-kit.js 应删除 62% 裁切历史常量');
  assert.equal(promptJs.includes('catName'), false, 'prompt-kit.js 应删除一进来就丢弃的死参数 catName');

  // 深色视觉 Bug 修复与死 CSS 选择器、冗余 id 清创校验
  assert.equal(css.includes('var(--accent-fg)'), false, 'styles.css 不得残留未定义颜色变量 --accent-fg');
  assert.equal(css.includes('color: var(--accent-ink);'), true, 'styles.css 高亮前景必须使用已定义的 --accent-ink');
  for (const deadSel of ['.cat-active-dot', '.poses-head-copy', '.set-note', '.set-children', '.set-row-sub', '.agent-boundary']) {
    assert.equal(css.includes(deadSel), false, `styles.css 应删除零引用死选择器 ${deadSel}`);
  }
  assert.equal(html.includes('id="ext-batch-bar"'), false, 'index.html 应移除冗余 id="ext-batch-bar"');
  assert.equal(html.includes('class="ext-batch-bar"'), true, 'index.html 应保留样式类 class="ext-batch-bar"');
  assert.equal(galleryJs.includes('shelf-rename-btn'), true, 'gallery-panel.js 必须保留画廊分组名右侧小铅笔改名图标');

  // 3 档头身比预设 PROPORTION_PRESETS 精确规格校验
  assert.equal(DEFAULT_PROPORTION_ID, 'balanced');
  assert.equal(PROPORTION_PRESETS.length, 3);
  assert.deepEqual(
    PROPORTION_PRESETS.map((p) => ({ id: p.id, label: p.label, demoUrl: p.demoUrl })),
    [
      { id: 'chibi', label: 'Q版大头', demoUrl: '/workshop/style-demos/proportion-chibi.png' },
      { id: 'balanced', label: '灵动萌系', demoUrl: '/workshop/style-demos/proportion-balanced.png' },
      { id: 'natural', label: '自然实猫', demoUrl: '/workshop/style-demos/proportion-natural.png' },
    ]
  );
  assert.equal(getProportionPreset().id, 'balanced');
  assert.equal(getProportionPreset('chibi').id, 'chibi');
  assert.equal(getProportionPreset('balanced').id, 'balanced');
  assert.equal(getProportionPreset('natural').id, 'natural');
  assert.equal(getProportionPreset('chubby').id, 'balanced');
  assert.equal(getProportionPreset('unknown').id, 'balanced');
  assert.equal(css.includes('grid-template-columns: repeat(3, minmax(0, 1fr))'), true, 'styles.css 头身比控件必须为 3 段布局');

  // 8 套内置画风与头身比彻底解耦、无猫材质球保留且零 desc 死字段
  const builtInStylePresets = STYLE_PRESETS.filter((s) => s.id !== 'custom');
  assert.equal(builtInStylePresets.length, 8);
  assert.deepEqual(
    builtInStylePresets.map((s) => ({ id: s.id, label: s.label })),
    [
      { id: 'cartoon', label: '柔光卡通' },
      { id: 'watercolor', label: '淡彩绘本' },
      { id: 'felt', label: '软萌毛毡' },
      { id: 'pixel', label: '复古像素' },
      { id: 'realistic', label: '写实手绘' },
      { id: 'anime', label: '日系动画' },
      { id: 'crayon', label: '童趣蜡笔' },
      { id: 'ink', label: '国风水墨' },
    ]
  );
  assert.equal(getStylePreset('papercut').id, 'cartoon');
  assert.equal(getStylePreset('clay').id, 'cartoon');
  assert.equal(getStylePreset('doodle').id, 'cartoon');
  const residualProportionRe = /(比例|头身|大头|圆润|胖身|短腿|修长|微缩手办)/;
  for (const preset of STYLE_PRESETS) {
    assert.equal('desc' in preset, false, `画风 ${preset.id} 不应保留零展示死字段 desc`);
  }
  for (const preset of builtInStylePresets) {
    assert.equal(preset.swatchUrl, `/workshop/style-demos/swatch-${preset.id}.png`, `画风 ${preset.id} 必须保留无猫材质球路径`);
    assert.equal(fs.existsSync(path.join(WORKSHOP_DIR, 'style-demos', `swatch-${preset.id}.png`)), true, `缺少无猫材质球 swatch-${preset.id}.png`);
    assert.equal(residualProportionRe.test(preset.shortStyle), false, `画风 ${preset.id} shortStyle 残留比例词: "${preset.shortStyle}"`);
    assert.equal(preset.shortStyle.includes('80px'), true, `画风 ${preset.id} shortStyle 必须包含 80px 小尺寸清晰度提示`);
  }

  for (const meta of BATCH_META) {
    for (const deadField of ['title', 'guideNew', 'guideLocked', 'guideUnlocked', 'subnote']) {
      assert.equal(deadField in meta, false, `BATCH_META[${meta.id}] 不应残留零读取死字段 ${deadField}`);
    }
  }

  // index.html 节点、5×2 风格栏布局与已移除冗余提示条校验
  for (const requiredId of [
    'proportion-row', 'seg-proportion', 'proportion-lock-note', 'batch-photo-hint',
    'ext-active-count', 'ext-right-pills',
    'btn-cell-replace', 'btn-cell-paste', 'btn-cell-copy-prompt', 'btn-cell-clear',
  ]) {
    assert.equal(html.includes(`id="${requiredId}"`), true, `index.html 缺少节点 #${requiredId}`);
  }
  for (const removedId of ['style-preview-strip', 'img-style-demo', 'poses-norm-note', 'batch-guide-text', 'batch-subnote']) {
    assert.equal(html.includes(`id="${removedId}"`), false, `index.html 应已移除冗余节点 #${removedId}`);
  }
  assert.equal(html.includes('可多图选角度'), true, '猫照投放位必须告知支持多张图选角度');
  assert.equal(html.includes('发给豆包 / 即梦 / Gemini 免费生图'), true, '必须保留面向小白的一行三步免费生图引导');
  for (const slopToken of ['仅本地合成', '已自动统一大小', 'mode-rec', 'mode-desc', 'paste-sub', 'set-note', '活体动态试播舞台', '点任意格替换']) {
    assert.equal(html.includes(slopToken), false, `index.html 不应残留多余次要标签或描述: ${slopToken}`);
  }
  assert.equal(appJs.includes('沿用当前'), true, '第 10 格画风按钮应使用简洁文案「沿用当前」');
  assert.equal(appJs.includes('沿用已有猫'), false, 'app.js 不应残留旧文案「沿用已有猫」');
  assert.equal(appJs.includes('已自动统一大小'), false, 'app.js 不应再展示多余的「已自动统一大小」提示');
  assert.equal(appJs.includes('正在自动统一大小'), false, 'app.js 不应再展示多余的「正在自动统一大小」提示');
  assert.equal(appJs.includes('meta-tag'), false, '陈列馆卡片不应堆砌多余动作数次要标签');
  assert.equal(appJs.includes('active-tag'), false, '陈列馆卡片不应堆砌多余状态胶囊标签');
  assert.equal(appJs.includes('getVariantBadgeText'), false, 'app.js 应已清理未使用的 getVariantBadgeText 死代码');
  assert.equal(html.includes('aria-label="核心动作槽位网格"'), true, 'index.html 核心动作网格无障碍标签应更新为「核心动作槽位网格」');
  assert.equal(html.includes(['核心', '十二', '动作槽位网格'].join('')), false, 'index.html 不应残留旧无障碍标签');
  assert.equal(css.includes('.motion-pill.is-unfilled'), true, 'styles.css 应定义未上传动作胶囊 .motion-pill.is-unfilled 虚线低饱和样式');
  assert.equal(css.includes('.chip-row { display: grid; grid-template-columns: repeat(5, minmax(0, 1fr));'), true, 'styles.css 画风选择区必须为 5×2 网格');
  assert.equal(css.includes('.ext-batch-pills { display: grid; grid-template-columns: repeat(5, minmax(0, 1fr));'), true, 'styles.css 左侧扩展动作区必须为 5 列等宽分段网格');
  assert.equal(css.includes('.ext-mini-pills { display: grid; grid-template-columns: repeat(5, minmax(0, 1fr));'), true, 'styles.css 右侧扩展动作槽位区必须为 5 列等宽分段网格');
  const traitsIdx = html.indexOf('class="traits-row"');
  const styleChipsIdx = html.indexOf('id="style-chips"');
  const propIdx = html.indexOf('id="proportion-row"');
  assert.ok(traitsIdx < styleChipsIdx && styleChipsIdx < propIdx, '画风选择区必须居主位在上方，头身比分段控件紧贴画风选择区下方');
  assert.equal(
    /<div id="style-chips"[\s\S]*?<\/div>\s*<div id="proportion-row"/m.test(html),
    true,
    '#style-chips 必须紧邻 #proportion-row 上方且中间无副文案或装饰徽章'
  );

  // 全库零残留旧版标签词校验
  const legacyFrontFaceTerm = ['正', '脸'].join('');
  const ignoredDirs = new Set(['.git', 'node_modules', 'dist', 'bin', '.build', '.swiftpm', 'local-packs', 'private', 'embedded', 'winres']);
  const textExtRe = /\.(js|mjs|cjs|ts|html|css|json|md|txt|go|m|h|sh|ps1|toml|yml|yaml|svg)$/i;
  const collectRepoTextFiles = (dir, acc = []) => {
    for (const ent of fs.readdirSync(dir, { withFileTypes: true })) {
      if (ignoredDirs.has(ent.name)) continue;
      const full = path.join(dir, ent.name);
      if (ent.isDirectory()) collectRepoTextFiles(full, acc);
      else if (ent.isFile() && textExtRe.test(ent.name)) acc.push(full);
    }
    return acc;
  };
  for (const filePath of collectRepoTextFiles(REPO_ROOT)) {
    const rel = path.relative(REPO_ROOT, filePath);
    const text = fs.readFileSync(filePath, 'utf8');
    assert.equal(text.includes(legacyFrontFaceTerm), false, `全库文件 ${rel} 不应残留旧标签词`);
    assert.equal(text.includes(legacyDaheiStyleLabel), false, `全库文件 ${rel} 不应残留旧画风文案`);
  }
  assert.deepEqual(PHOTO_TAG_OPTIONS[0], { id: 'front', label: '正面', short: '正' });

  // 长度上限与文本框行数一致性门禁
  assert.equal(/<input[^>]*id="inp-custom-style"[^>]*\bmaxlength="36"/i.test(html), true);
  assert.equal(/<input[^>]*id="inp-cat-traits"[^>]*\bmaxlength="60"/i.test(html), true);
  assert.equal(/<textarea[^>]*id="txt-batch-prompt"[^>]*\brows="6"/i.test(html), true);
  assert.equal(/<textarea[^>]*id="txt-single-prompt"[^>]*\brows="4"/i.test(html), true);

  const over36Custom = '一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五六EXTRA999';
  const resolvedCustom = resolveStyleText('custom', over36Custom);
  assert.equal(resolvedCustom.includes('EXTRA999'), false);
  assert.equal(resolvedCustom.startsWith(over36Custom.slice(0, 36)), true);

  const over60Traits = '一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十TAIL888';
  const cleanedTraits = cleanTraitText(over60Traits);
  assert.equal(cleanedTraits.length, 60);
  assert.equal(cleanedTraits.includes('TAIL888'), false);

  if (readme) {
    assert.equal(readme.includes('cli/meow-mcp.mjs'), false);
    assert.equal(readme.includes('cli/install.mjs'), false);
    assert.equal(readme.includes('cli/meow-hook.mjs'), false);
    assert.equal(readme.includes('scripts/install.sh'), false);
  }

  // 8 批次 40 格（核心 16 格含 8 格追蝶 + 扩展 24 格含 8 格独立左走）与新命名规格
  assert.equal(BATCH_META.length, 8);
  assert.equal(POSE_SLOTS.length, 40);
  assert.equal(POSE_SLOTS[1].key, 'idle_blink');
  assert.equal(POSE_SLOTS[1].short, '眨眼');
  assert.equal(POSE_SLOTS[1].full, '自然眨眼');
  assert.equal(POSE_SLOTS[4].key, 'wave');
  assert.equal(POSE_SLOTS[4].short, '呼噜');
  assert.equal(POSE_SLOTS[4].full, '眯眼呼噜');
  assert.equal(PREVIEW_MODES.find((m) => m.id === 'wave')?.label, '呼噜享受');

  assert.deepEqual(
    BATCH_META.filter((b) => !b.isCore).map((b) => ({ id: b.id, index: b.index, pill: b.shortPill, keys: b.keys })),
    [
      { id: 'ext-yarn', index: 3, pill: '玩毛线', keys: ['yarn_0', 'yarn_1', 'yarn_2', 'yarn_3'] },
      { id: 'ext-gaze-4', index: 4, pill: '跟鼠标4向', keys: ['gaze_up', 'gaze_right', 'gaze_down', 'gaze_left'] },
      { id: 'ext-gaze-8', index: 5, pill: '跟鼠标8向', keys: ['gaze_ur', 'gaze_dr', 'gaze_dl', 'gaze_ul'] },
      { id: 'ext-walk-left', index: 6, pill: '独立左走', keys: ['walk_left_0', 'walk_left_1', 'walk_left_2', 'walk_left_3', 'walk_left_4', 'walk_left_5', 'walk_left_6', 'walk_left_7'] },
      { id: 'ext-jump-full', index: 7, pill: '完整跳跃', keys: ['jump_rise', 'jump_apex', 'jump_fall', 'jump_land'] },
    ]
  );
  assert.deepEqual(
    POSE_SLOTS.filter((s) => s.batch === 7).map((s) => ({ key: s.key, short: s.short })),
    [
      { key: 'jump_rise', short: '起跳' },
      { key: 'jump_apex', short: '滞空' },
      { key: 'jump_fall', short: '扑落' },
      { key: 'jump_land', short: '落地' },
    ]
  );

  // 零紫色与双模 CSS 门禁
  const purpleRe = /#ff00ff|#8b5cf6|#a855f7|#7c3aed|#6366f1|#9333ea|#c026d3|#d946ef|\bpurple\b|\bviolet\b|\bmagenta\b|\bindigo\b/i;
  assert.equal(purpleRe.test(css), false, 'workshop/styles.css 严禁包含任何紫色或 #FF00FF');
  assert.equal(purpleRe.test(html), false, 'workshop/index.html 严禁包含任何紫色或 #FF00FF');
  assert.equal(purpleRe.test(appJs), false, 'workshop/app.js 严禁包含任何紫色或 #FF00FF');
  assert.equal(promptJs.includes('#FF00FF'), true, 'prompt-kit.js 必须包含给生图模型的 #FF00FF 纯品红色键指令');
  assert.equal(css.includes(':-webkit-autofill'), true, 'styles.css 必须处理输入框自动填充底色');

  for (const token of ['--l-bg', '--d-bg', '--l-accent: #5A6B5C', '--d-accent: #9EB5A1', 'data-palette="clay"', 'data-palette="slate"', 'data-palette="pebble"', 'data-theme="dark"', 'data-theme="light"']) {
    assert.equal(css.includes(token), true, `styles.css 缺少亮暗双模或莫兰迪配色定义: ${token}`);
  }
});

// ── 测试 2：全量提示词矩阵零违禁词门禁 + 全猫种正向毛色还原原则 + 7 项定稿动作提示词核验 ──

test('全量提示词（8 批次 × 3 档头身比 × 8 套画风 + 单图速成 + 40 格单格精修）零违禁词、全猫种通用毛色原则与 7 项定稿规则', () => {
  assert.equal(CHROMA_BG_RULE.includes('#FF00FF') && CHROMA_BG_RULE.includes('严禁白色外描边'), true);
  assert.equal(CHROMA_BG_RULE.includes('地面'), false);

  const builtInPresets = STYLE_PRESETS.filter((s) => s.id !== 'custom');
  assert.equal(builtInPresets.length, 8);

  const forbiddenPromptTokens = [
    '水印',
    '贴纸',
    '地面', '贴地', '着地', '蹬地', '撑地',
    '白袜',
    '黑袖子', '通天额头白条', '通天白条', '凭空添痣',
    '【', '】', '「', '」', '①', '②', '③', '④', '！', '!',
    '招财', '镜像', '瘸腿', '衣架', '夹子', '人手', '手指', '手掌', '手臂', '绳子',
    '红色', '浅灰绿', '浅雾蓝',
    '大黑', '团子', '奥利奥',
  ];

  const assertCleanPrompt = (promptText, label) => {
    for (const bad of forbiddenPromptTokens) {
      assert.equal(promptText.includes(bad), false, `${label} 严禁出现违禁词/个案禁令 "${bad}":\n${promptText}`);
    }
    assert.equal(promptText.includes(CHROMA_BG_RULE), true, `${label} 必须复用统一 CHROMA_BG_RULE`);
    assert.equal(
      promptText.includes('整图四周及四个边角留足宽阔纯色安全边距、猫咪远离画布边缘与四角'),
      true,
      `${label} 必须包含正向四角安全边距指令`
    );
  };

  const refCatDahei = { key: 'dahei/dahei', packId: 'dahei', variantId: 'dahei', name: '大黑', thumbUrl: '/templates/dahei/thumbs/dahei.png' };
  const photoMatrix = [
    [],
    [{ tag: '' }],
    [{ tag: 'front' }, { tag: 'closeup' }],
    [{ tag: 'right' }, { tag: 'left' }],
    [{ tag: 'front' }, { tag: 'closeup' }, { tag: 'right' }, { tag: 'left' }],
  ];

  for (const prop of PROPORTION_PRESETS) {
    for (const preset of builtInPresets) {
      const sp = buildSinglePosePrompt({
        proportionId: prop.id,
        styleId: preset.id,
        refPhotos: [{ tag: 'front' }, { tag: 'closeup' }],
      });
      assertCleanPrompt(sp, `单图速成 (${prop.id} × ${preset.id})`);
      const lines = sp.split('\n');
      assert.equal(lines[0].startsWith('画幅：') && lines[0].includes('#FF00FF'), true);
      assert.equal(lines[1].startsWith('参考：'), true);
      assert.equal(lines[2].startsWith('画风：'), true);
      assert.equal(lines[3].startsWith('比例：'), true);

      for (let b = 0; b < BATCH_META.length; b++) {
        for (const hasLockedRef of [false, true]) {
          const bp = buildBatchPrompt({
            batchIndex: b,
            proportionId: prop.id,
            styleId: preset.id,
            hasLockedRef,
            isEditingLocked: hasLockedRef && b === 0,
            refPhotos: photoMatrix[b % photoMatrix.length],
          });
          assertCleanPrompt(bp, `批次 ${b} (${prop.id} × ${preset.id}, locked=${hasLockedRef})`);
        }
      }
    }

    for (let c = 0; c < POSE_SLOTS.length; c++) {
      for (const preset of builtInPresets) {
        const cp = buildSingleCellPrompt({
          cellIndex: c,
          proportionId: prop.id,
          styleId: preset.id,
          hasLockedRef: c >= 4,
          refPhotos: [{ tag: 'front' }, { tag: 'closeup' }, { tag: 'right' }, { tag: 'left' }],
        });
        assertCleanPrompt(cp, `单格 ${c}:${POSE_SLOTS[c].key} (${prop.id} × ${preset.id})`);
        assert.equal(cp.includes('四格'), false, `单格精修 ${POSE_SLOTS[c].key} 严禁包含「四格」`);
      }
    }
  }

  for (let b = 0; b < BATCH_META.length; b++) {
    assertCleanPrompt(
      buildBatchPrompt({ batchIndex: b, styleRefCat: refCatDahei, refPhotos: photoMatrix[2] }),
      `styleRefCat 批次 ${b}`
    );
  }
  assertCleanPrompt(buildSinglePosePrompt({ styleRefCat: refCatDahei }), 'styleRefCat 单图');
  for (let c = 0; c < POSE_SLOTS.length; c++) {
    assertCleanPrompt(
      buildSingleCellPrompt({ cellIndex: c, styleRefCat: refCatDahei, hasLockedRef: false }),
      `styleRefCat 单格 ${c}`
    );
  }

  for (const borderCustom of ['Q版贴纸白边', '柔和白色描边模切', 'cute die-cut sticker', 'white outline']) {
    assert.equal(wantsOutlineBorder('custom', borderCustom), true);
    const p = buildBatchPrompt({ batchIndex: 0, styleId: 'custom', customStyle: borderCustom });
    assert.equal(p.includes('严禁白色外描边'), false);
    assert.equal(p.includes('按自定义要求保留均匀外描边，描边外直接接触纯平品红背景，无投影、无卡片框'), true);
  }

  // 1. 头身比 3 档几何描述与全猫种通用正向毛色还原原则校验
  assert.equal(
    resolveProportionText('chibi').includes('55%')
      && resolveProportionText('chibi').includes('48%')
      && resolveProportionText('chibi').includes('0.74')
      && resolveProportionText('chibi').includes('严格对齐体型比例素模'),
    true
  );
  assert.equal(
    resolveProportionText('balanced').includes('46%')
      && resolveProportionText('balanced').includes('40%')
      && resolveProportionText('balanced').includes('0.63')
      && resolveProportionText('balanced').includes('严格对齐体型比例素模'),
    true
  );
  assert.equal(
    resolveProportionText('natural').includes('37%')
      && resolveProportionText('natural').includes('31%')
      && resolveProportionText('natural').includes('0.55')
      && resolveProportionText('natural').includes('严格对齐体型比例素模'),
    true
  );
  assert.equal(resolveProportionText('chibi', { styleRefCat: refCatDahei }).includes('已生成小猫的头身比'), true);
  assert.equal(resolveProportionText('natural', { styleRefCat: refCatDahei }).includes('已生成小猫的头身比'), true);
  assert.equal(resolveProportionText('natural', { isLocked: true }).includes('已锁定2D猫咪完全一致的头身比'), true);

  for (const splitPropId of ['chibi', 'balanced', 'natural']) {
    const splitPrompt = buildBatchPrompt({
      batchIndex: 0,
      proportionId: splitPropId,
      styleId: 'watercolor',
      refPhotos: [{ tag: 'front' }, { tag: 'closeup' }],
    });
    assert.equal(splitPrompt.includes('左栏上方体型比例素模锁定全身头身比'), true, `${splitPropId} 应包含左栏上方体型比例素模映射`);
    assert.equal(splitPrompt.includes('下方无猫画风材质球仅学习线条笔触与上色质感'), true, `${splitPropId} 应包含无猫画风材质球映射`);
    assert.equal(splitPrompt.includes('综合中栏正面真照与右栏面部特写真照'), true, `${splitPropId} 应包含中/右栏超大真照映射`);
    assert.equal(
      splitPrompt.includes('严格按照片逐部位还原头部、躯干与四肢的真实不对称毛色分布，不自行补全对称花纹或多余斑点'),
      true,
      `${splitPropId} 应采用简洁、无粉红大象效应的全猫种通用正向毛色还原原则`
    );
  }
  const closeupOnlyPrompt = buildBatchPrompt({
    batchIndex: 0,
    proportionId: 'balanced',
    styleId: 'cartoon',
    refPhotos: [{ tag: 'closeup' }],
  });
  assert.equal(
    closeupOnlyPrompt.includes('精准还原眼色与面部毛色斑块细节，不自行补全对称花纹或多余斑点'),
    true,
    '仅传特写照时应使用通用正向特写还原原则'
  );

  // 2. 眨眼不要笑（idle_blink）
  const batch1Prompt = buildBatchPrompt({ batchIndex: 0 });
  const blinkCellPrompt = buildSingleCellPrompt({ cellIndex: POSE_INDEX_BY_KEY.idle_blink });
  for (const p of [batch1Prompt, blinkCellPrompt]) {
    assert.equal(p.includes('双眼自然轻闭（眼皮平缓轻合为平静微弧闭眼线，不笑不上翘），嘴型、脸颊与耳位与端坐完全一致'), true);
    assert.equal(/(微笑|弯月|笑眼)/.test(p), false, '眨眼提示词必须彻底去除微笑/弯月笑眼');
  }

  // 3. 招手改眯眼呼噜（wave）
  const batch2Prompt = buildBatchPrompt({ batchIndex: 1, hasLockedRef: true });
  const waveCellPrompt = buildSingleCellPrompt({ cellIndex: POSE_INDEX_BY_KEY.wave, hasLockedRef: true });
  for (const p of [batch2Prompt, waveCellPrompt]) {
    assert.equal(p.includes('正面端坐稳当，双前爪安稳落地不抬爪，微仰下巴惬意轻眯双眼（满足舒展而非咧嘴大笑），双耳微微放松，尾巴在身侧轻快微翘'), true);
    assert.equal(/(挥手|招手|抬一前爪)/.test(p), false, '呼噜动作不得再残留抬爪挥手词');
  }

  // 4. 原地紧凑核心小跳 + ext-jump-full 流畅四段大跳弧线
  const jumpCellPrompt = buildSingleCellPrompt({ cellIndex: POSE_INDEX_BY_KEY.jump, hasLockedRef: true });
  assert.equal(batch2Prompt.includes('原地轻巧小蹦离地'), true);
  assert.equal(batch2Prompt.includes('绝不竖直拉长、不仰身露大肚皮'), true);
  assert.equal(jumpCellPrompt.includes('原地轻巧小蹦离地'), true);
  assert.equal(jumpCellPrompt.includes('绝不竖直拉长仰身露大肚皮，与悬空垂挂明显区分'), true);

  const extJumpPrompt = buildBatchPrompt({ batchIndex: 7, hasLockedRef: true });
  assert.equal(extJumpPrompt.includes('全程统一朝向画面右侧（每格头在右侧、尾在左侧'), true);
  assert.equal(extJumpPrompt.includes('左上、右上、左下、右下四格均为头在右侧、尾在左侧'), true);
  assert.equal(extJumpPrompt.includes('舒展斜三七侧身向右上方欢快蹬跃起跳（头在右侧、尾在左侧）'), true);
  assert.equal(extJumpPrompt.includes('保持朝向画面右侧（头在右侧、尾在左侧，与左上同向不掉头），轻盈悬空跃至弧顶最高点'), true);
  assert.equal(extJumpPrompt.includes('顺势向右下方轻巧俯冲扑落'), true);
  assert.equal(extJumpPrompt.includes('四爪轻巧稳健落稳缓冲站定'), true);
  assert.equal(extJumpPrompt.includes('蓄力下蹲'), false, '完整跳跃提示词不得再残留笨重蓄力下蹲');
  const apexSinglePrompt = buildSingleCellPrompt({ cellIndex: POSE_INDEX_BY_KEY.jump_apex, hasLockedRef: true });
  assert.equal(apexSinglePrompt.includes('头在右侧、尾在左侧'), true, '单格滞空精修提示词也必须锁定头右尾左朝向');

  // 5. 拎起更正面（hold）
  const holdCellPrompt = buildSingleCellPrompt({ cellIndex: POSE_INDEX_BY_KEY.hold, hasLockedRef: true });
  for (const p of [batch2Prompt, holdCellPrompt]) {
    assert.equal(
      p.includes('严格正对镜头正面失重悬空垂挂（脸部、胸腹与四肢完全正朝前方，严禁侧身或斜身），身体自然垂展克制不拉细长，双耳微向两侧轻收，双前爪对称微垂胸前、双后爪自然并拢垂下、尾巴从身后轻轻垂露'),
      true
    );
  }
  assert.equal(holdCellPrompt.includes(HOLD_NO_HAND_RULE), true);

  // 6. walk_right 与 walk_left 4×2 八格 16:9 流畅跑跃追蝶 + 去色镜像左跑
  const walkRightPrompt = buildBatchPrompt({ batchIndex: 2, hasLockedRef: true, refPhotos: [{ tag: 'right' }] });
  const walkLeftPrompt = buildBatchPrompt({ batchIndex: 6, hasLockedRef: true, refPhotos: [{ tag: 'left' }] });
  const walkLeftMirrorPrompt = buildBatchPrompt({ batchIndex: 6, hasLockedRef: true, hasMirrorGuide: true, refPhotos: [{ tag: 'left' }] });
  assert.equal(walkRightPrompt.includes('16:9横幅4列×2行均匀八格2D逐帧精灵表'), true);
  assert.equal(walkRightPrompt.includes('朝右饱满圆润3/4立体轻跑追蝶'), true);
  assert.equal(walkRightPrompt.includes('不直立站起'), true);
  assert.equal(walkRightPrompt.includes('右侧脸与右耳背') && walkRightPrompt.includes('右肩背与躯干右侧色块边界') && walkRightPrompt.includes('前后腿毛色与短袜花纹') && walkRightPrompt.includes('尾巴右侧花纹'), true);
  assert.equal(walkRightPrompt.includes('明令禁止左右对称照搬左侧花纹'), true);
  assert.equal(walkRightPrompt.includes('浅灰近身、深灰里侧'), false);
  assert.equal(walkRightPrompt.includes('严禁照搬真照静态站姿'), true);
  assert.equal(walkRightPrompt.includes('上排1：') && walkRightPrompt.includes('下排4：'), true);

  assert.equal(walkLeftPrompt.includes('16:9横幅4列×2行均匀八格2D逐帧精灵表'), true);
  assert.equal(walkLeftPrompt.includes('朝左饱满圆润3/4立体轻跑追蝶'), true);
  assert.equal(walkLeftPrompt.includes('不直立站起'), true);
  assert.equal(walkLeftPrompt.includes('左侧脸与左耳背') && walkLeftPrompt.includes('左肩背与躯干左侧色块边界') && walkLeftPrompt.includes('前后腿毛色与短袜花纹') && walkLeftPrompt.includes('尾巴左侧花纹'), true);
  assert.equal(walkLeftPrompt.includes('明令禁止左右对称照搬右侧花纹'), true);
  assert.equal(walkLeftPrompt.includes('浅灰近身、深灰里侧'), false);
  assert.equal(walkLeftMirrorPrompt.includes('按左侧已去色对称姿态轮廓一一对应八格朝左追蝴蝶轻跑'), true);

  // 7. 玩毛线改 0° 正面居中微俯（ext-yarn）
  const yarnPrompt = buildBatchPrompt({ batchIndex: 3, hasLockedRef: true });
  assert.equal(yarnPrompt.includes('0°正面居中端坐') && yarnPrompt.includes('后半身与尾巴原地不动'), true);
  assert.equal(yarnPrompt.includes('身前正下方略偏左紧贴一颗柠檬黄小毛线球（直径不超猫头1/3）'), true);
  assert.equal(yarnPrompt.includes('偏右朝左'), false);
  for (const step of ['微抬前爪悬在球上方', '前爪轻按球顶', '向身前另一侧轻拨微滚半个球身', '前爪将球轻勾回位']) {
    assert.equal(yarnPrompt.includes(step), true, `玩毛线缺少阶段: ${step}`);
  }
});

// ── 测试 3：头身比 UI 与 styleRefCat 锁定恢复、1644×640 左叠右大照拼合、8 批次零毒丸路由与跳跃舞台零镜像 ──

test('头身比控件与 styleRefCat 协同、无猫材质球 1644×640 左叠右大照拼合、8 批次零毒丸路由与跳跃舞台零镜像', async () => {
  const html = readWorkshopFile('index.html');
  const doc = installWorkshopDomFromHtml(html);

  const apiCalls = [];
  const sampleDataUrl = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/iZk9HQAAAABJRU5ErkJggg==';
  let mockCatPosesPayload = null;

  globalThis.fetch = async (url, options = {}) => {
    const reqPath = String(url);
    const body = options.body ? JSON.parse(options.body) : null;
    apiCalls.push({ path: reqPath, method: options.method || 'GET', body });

    if (reqPath === '/api/state') {
      return {
        ok: true,
        status: 200,
        async json() {
          return {
            ok: true,
            settings: { packId: 'dahei', variantId: 'dahei', temperament: 'daily', mainScale: 1 },
            packs: [
              { id: 'dahei', name: '内置模板', isTemplate: true, variants: [{ id: 'dahei', name: '大黑', poseCount: 12, thumbUrl: `${sampleDataUrl}#dahei-thumb` }] },
              { id: 'my-cats', name: '我的猫咪', isTemplate: false, variants: [{ id: 'tuanzi', name: '团子', poseCount: 32, color: '#5A6B5C', thumbUrl: `${sampleDataUrl}#tuanzi-thumb` }] },
            ],
          };
        },
      };
    }
    if (reqPath === '/api/workshop/batch-slice') {
      assert.equal('batchId' in body, false, 'batch-slice 不得再发送死参数 batchId');
      const cells = (body.keys || []).map((k, idx) => ({
        slot: idx,
        key: k,
        previewBase64: `${sampleDataUrl}#sliced-${k}`,
      }));
      return { ok: true, status: 200, async json() { return { ok: true, batchIndex: body.batchIndex, dominantColor: '#5A6B5C', cells }; } };
    }
    if (reqPath === '/api/workshop/cutout') {
      return { ok: true, status: 200, async json() { return { ok: true, dataUrl: `${sampleDataUrl}#cutout` }; } };
    }
    if (reqPath === '/api/workshop/normalize-poses') {
      assert.deepEqual(Object.keys(body), ['frames'], 'normalize-poses 必须仅发送单一契约 { frames }');
      const keys = Object.keys(body.frames || {});
      const frames = Object.fromEntries(keys.map((k) => [k, `${sampleDataUrl}#norm-${k}`]));
      const scales = Object.fromEntries(keys.map((k) => [k, 1]));
      return { ok: true, status: 200, async json() { return { ok: true, frames, scales }; } };
    }
    if (reqPath === '/api/workshop/commit-batches' || reqPath === '/api/workshop/import-cat') {
      return { ok: true, status: 200, async json() { return { ok: true, packId: 'my-cats', variantId: 'tuanzi' }; } };
    }
    if (reqPath.startsWith('/api/workshop/cat-poses')) {
      if (mockCatPosesPayload) {
        const customPayload = mockCatPosesPayload;
        return { ok: true, status: 200, async json() { return customPayload; } };
      }
      const frames = Object.fromEntries(POSE_SLOTS.map((s) => [s.key, `${sampleDataUrl}#loaded-${s.key}`]));
      return { ok: true, status: 200, async json() { return { ok: true, color: '#6C806E', frames }; } };
    }
    if (reqPath === '/api/workshop/preview-cat') {
      return { ok: true, status: 200, async json() { return { ok: true, dominantColor: '#6C806E', previewUrl: sampleDataUrl }; } };
    }
    if (reqPath === '/api/agents/status') {
      return { ok: true, status: 200, async json() { return { ok: true, inApplications: true, universalSnippet: '', clients: [] }; } };
    }
    return { ok: true, status: 200, async json() { return { ok: true }; } };
  };

  const appMod = await import('./app.js');
  assert.equal('ensureStyleSwatchLoaded' in appMod, false, 'app.js 不应保留零外部调用导出 ensureStyleSwatchLoaded');
  const {
    state,
    extractKeyedPoseMap,
    pickLockedReferenceFrames,
    handleRefPhotoFiles,
    setRefPhotoTag,
    clearAllRefPhotos,
    buildCurrentReferenceDataUrl,
    getCachedFootContact,
    pickStageSprite,
    renderStageFrame,
    detectWalkGaitCollapse,
  } = appMod;

  for (const removedStateKey of ['demoThumbImg', 'refPhotoUrl', 'refPhotoImg']) {
    assert.equal(removedStateKey in state, false, `state 不应保留死状态字段 ${removedStateKey}`);
  }

  await new Promise((r) => setTimeout(r, 20));
  doc.getElementById('panel-create').hidden = false;

  // 5×2 风格栏检查：8 套内置画风 + 自定义词 + 沿用当前 = 10 格对称矩阵
  const styleChipsWrap = doc.getElementById('style-chips');
  assert.equal(styleChipsWrap.children.length, 10, '#style-chips 必须刚好渲染 10 个网格项（5×2：8套画风 + 自定义词 + 沿用当前）');
  assert.equal(styleChipsWrap.children[9].id, 'style-ref-slot', '第 10 格必须为沿用当前容器 #style-ref-slot');
  assert.equal(doc.getElementById('lbl-style-ref-cat').textContent, '沿用当前');
  assert.ok(doc.getElementById('btn-style-ref-cat'), '沿用当前按钮 #btn-style-ref-cat 必须位于 5×2 网格内');
  assert.ok(doc.getElementById('btn-clear-style-ref'), '取消沿用按钮 #btn-clear-style-ref 必须位于 #style-ref-slot 内');

  // ── 1. 3 段式头身比控件渲染、14px SVG 独特剪影小图标及与 styleRefCat 的锁定/恢复联动 ──
  const propSeg = doc.getElementById('seg-proportion');
  const propNote = doc.getElementById('proportion-lock-note');
  assert.equal(state.proportionId, 'balanced');
  assert.equal(propSeg.children.length, 3);
  assert.deepEqual(propSeg.children.map((b) => b.textContent), ['Q版大头', '灵动萌系', '自然实猫']);
  const iconPaths = [];
  for (const btn of propSeg.children) {
    const svg = btn.querySelector('svg');
    assert.ok(svg);
    assert.equal(svg.getAttribute('width'), '14');
    assert.equal(svg.getAttribute('height'), '14');
    const firstPath = svg.querySelector('path');
    assert.ok(firstPath?.getAttribute('d'));
    iconPaths.push(firstPath.getAttribute('d'));
  }
  assert.equal(new Set(iconPaths).size, 3);
  assert.equal(propSeg.children[1].classList.contains('is-active'), true);
  assert.equal(propNote.hidden, true);

  propSeg.children[0].click();
  await new Promise((r) => setTimeout(r, 15));
  assert.equal(state.proportionId, 'chibi');
  assert.equal(doc.getElementById('txt-batch-prompt').value.includes('55%'), true);

  doc.getElementById('btn-style-ref-cat').click();
  const pop = doc.getElementById('style-ref-popover');
  const daheiOpt = pop.querySelectorAll('.style-ref-opt').find((b) => b.dataset.refCatKey === 'dahei/dahei');
  assert.ok(daheiOpt);
  daheiOpt.click();
  await new Promise((r) => setTimeout(r, 15));

  assert.equal(state.styleRefCat?.name, '大黑');
  assert.equal(propSeg.classList.contains('is-locked'), true);
  assert.equal(propSeg.children.every((b) => b.disabled === true), true);
  assert.equal(propNote.hidden, false);
  assert.equal(propNote.textContent, '随「大黑」比例');

  doc.getElementById('btn-clear-style-ref').click();
  await new Promise((r) => setTimeout(r, 15));
  assert.equal(state.styleRefCat, null);
  assert.equal(propSeg.classList.contains('is-locked'), false);
  assert.equal(propSeg.children.every((b) => b.disabled === false), true);
  assert.equal(propNote.hidden, true);
  assert.equal(state.proportionId, 'chibi');
  assert.equal(propSeg.children[0].classList.contains('is-active'), true);

  propSeg.children[2].click();
  await new Promise((r) => setTimeout(r, 10));
  assert.equal(state.proportionId, 'natural');
  doc.getElementById('btn-style-ref-cat').click();
  const refOpts = doc.getElementById('style-ref-popover').querySelectorAll('.style-ref-opt');
  assert.equal(refOpts[0].dataset.refCatKey, 'dahei/dahei');
  const tuanziOpt = refOpts.find((b) => b.dataset.refCatKey === 'my-cats/tuanzi');
  assert.ok(tuanziOpt);
  tuanziOpt.click();
  await new Promise((r) => setTimeout(r, 15));
  assert.equal(propNote.textContent, '随「团子」比例');
  doc.getElementById('style-chips').children[1].click();
  await new Promise((r) => setTimeout(r, 15));
  assert.equal(state.styleRefCat, null);
  assert.equal(state.proportionId, 'natural');
  assert.equal(propSeg.children[2].classList.contains('is-active'), true);

  doc.getElementById('style-chips').children[0].click();
  propSeg.children[1].click();
  await new Promise((r) => setTimeout(r, 10));
  assert.equal(state.proportionId, 'balanced');

  // ── 2. composeReferencePngDataUrl 消歧拼合、1644×640 左叠右大照布局与语义栏位标签校验 ──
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

  const labelForbiddenRe = /(角色锁定|贴纸|地面|白袜|【|】|「|」|①|②|③|④|！|!|招财|镜像|瘸腿|衣架|夹子|人手|大黑)/;
  const inspectRef = async (fn) => {
    const idx = doc._canvasContexts.length;
    await fn();
    const ctx = doc._canvasContexts[idx];
    assert.ok(ctx);
    const texts = ctx._ops.filter((o) => o.type === 'fillText').map((o) => o.text);
    for (const t of texts) {
      assert.equal(labelForbiddenRe.test(t), false, `参考图栏位标签 "${t}" 含禁止词或旧笼统标签`);
    }
    const draws = ctx._ops.filter((o) => o.type === 'drawImage');
    return { ctx, cv: ctx._canvas, texts, draws };
  };

  const refBalancedB1 = await inspectRef(() => buildCurrentReferenceDataUrl(0, { singleMode: false }));
  assert.equal(refBalancedB1.cv.width, 1644);
  assert.equal(refBalancedB1.cv.height, 640);
  assert.deepEqual(refBalancedB1.texts, ['体型比例素模', '画风材质参考', '正面真照（正坐）', '面部特写']);
  assert.equal(refBalancedB1.draws.length, 4);
  assert.equal(refBalancedB1.draws[0].img.src, '/workshop/style-demos/proportion-balanced.png');
  assert.equal(refBalancedB1.draws[1].img.src, '/workshop/style-demos/swatch-cartoon.png');
  assert.equal(refBalancedB1.draws[2].dw > 500, true);

  propSeg.children[0].click();
  await new Promise((r) => setTimeout(r, 15));
  const refChibiB1 = await inspectRef(() => buildCurrentReferenceDataUrl(0, { singleMode: false }));
  assert.equal(refChibiB1.cv.width, 1644);
  assert.equal(refChibiB1.cv.height, 640);
  assert.deepEqual(refChibiB1.texts, ['体型比例素模', '画风材质参考', '正面真照（正坐）', '面部特写']);
  assert.equal(refChibiB1.draws[0].img.src, '/workshop/style-demos/proportion-chibi.png');
  assert.equal(refChibiB1.draws[1].img.src, '/workshop/style-demos/swatch-cartoon.png');

  propSeg.children[2].click();
  await new Promise((r) => setTimeout(r, 15));
  const refNaturalB1 = await inspectRef(() => buildCurrentReferenceDataUrl(0, { singleMode: false }));
  assert.equal(refNaturalB1.cv.width, 1644);
  assert.equal(refNaturalB1.cv.height, 640);
  assert.deepEqual(refNaturalB1.texts, ['体型比例素模', '画风材质参考', '正面真照（正坐）', '面部特写']);
  assert.equal(refNaturalB1.draws[0].img.src, '/workshop/style-demos/proportion-natural.png');
  assert.equal(refNaturalB1.draws[1].img.src, '/workshop/style-demos/swatch-cartoon.png');

  const refNaturalSingle = await inspectRef(() => buildCurrentReferenceDataUrl(0, { singleMode: true }));
  assert.equal(refNaturalSingle.cv.width, 1644);
  assert.equal(refNaturalSingle.cv.height, 640);
  assert.deepEqual(refNaturalSingle.texts, ['体型比例素模', '画风材质参考', '正面真照（正坐）', '面部特写']);
  assert.equal(refNaturalSingle.draws[0].img.src, '/workshop/style-demos/proportion-natural.png');
  assert.equal(refNaturalSingle.draws[1].img.src, '/workshop/style-demos/swatch-cartoon.png');

  propSeg.children[0].click();
  doc.getElementById('btn-style-ref-cat').click();
  doc.getElementById('style-ref-popover').querySelectorAll('.style-ref-opt')[0].click();
  await new Promise((r) => setTimeout(r, 15));
  const refWithRefCat = await inspectRef(() => buildCurrentReferenceDataUrl(0, { singleMode: false }));
  assert.equal(refWithRefCat.cv.width, 1280);
  assert.deepEqual(refWithRefCat.texts, ['画风与比例示范', '正面真照（正坐）', '面部特写']);
  doc.getElementById('btn-clear-style-ref').click();
  await new Promise((r) => setTimeout(r, 10));

  for (const fallbackPropId of ['chibi', 'balanced', 'natural']) {
    const fbRef = await inspectRef(() => composeReferencePngDataUrl({
      batchIndex: 0,
      proportionId: fallbackPropId,
      proportionImg: null,
      demoImg: createSyntheticImage(256, 256),
      userPhotos: [],
    }));
    assert.equal(fbRef.cv.width, 860);
    assert.deepEqual(fbRef.texts, ['体型比例素模', '画风材质参考']);
  }

  // ── 3. 全部 8 批次零毒丸参考路由与缺左右侧照轻提示校验 ──
  for (const s of POSE_SLOTS) {
    const img = createSyntheticImage(192, 208);
    img._poseKey = s.key;
    state.cells[s.index] = {
      dataUrl: `${sampleDataUrl}#cell-${s.key}`,
      img,
      bounds: { empty: false, sx: 0, sy: 0, sw: 192, sh: 208 },
    };
  }

  state.editingCat = { packId: 'my-cats', packName: '我的猫咪', variantId: 'tuanzi', name: '团子', isTemplate: false };
  assert.deepEqual(pickLockedReferenceFrames(0).map((f) => [f.key, f.label]), [['idle_open', '画风与正面基准']]);
  const lockedB0 = await inspectRef(() => buildCurrentReferenceDataUrl(0));
  assert.deepEqual(lockedB0.texts, ['画风与正面基准', '面部特写']);
  assert.equal(lockedB0.texts.includes('体型比例素模'), false);
  state.editingCat = null;

  assert.deepEqual(
    pickLockedReferenceFrames(1).map((f) => [f.key, f.label]),
    [['idle_open', '画风与正面基准'], ['read', '体型与毛色参考']]
  );
  const lockedB1 = await inspectRef(() => buildCurrentReferenceDataUrl(1));
  assert.deepEqual(lockedB1.texts, ['画风与正面基准', '体型与毛色参考', '面部特写']);

  assert.deepEqual(pickLockedReferenceFrames(2).map((f) => [f.key, f.label]), [['idle_open', '画风与正面基准']]);
  const lockedB2 = await inspectRef(() => buildCurrentReferenceDataUrl(2));
  assert.equal(lockedB2.cv.width, 860);
  assert.equal(lockedB2.cv.height, 440);
  assert.deepEqual(lockedB2.texts, ['画风与正面基准', '右侧身花纹依据']);
  assert.equal(lockedB2.draws[0].img._poseKey, 'idle_open');

  assert.deepEqual(
    pickLockedReferenceFrames(3).map((f) => [f.key, f.label]),
    [['idle_open', '画风与正面基准'], ['read', '低头俯视参考']]
  );
  const lockedB3 = await inspectRef(() => buildCurrentReferenceDataUrl(3));
  assert.deepEqual(lockedB3.texts, ['画风与正面基准', '低头俯视参考', '面部特写']);

  assert.deepEqual(
    pickLockedReferenceFrames(4).map((f) => [f.key, f.label]),
    [['idle_open', '画风与正面基准'], ['tilt', '头部转向参考']]
  );
  const lockedB4 = await inspectRef(() => buildCurrentReferenceDataUrl(4));
  assert.deepEqual(lockedB4.texts, ['画风与正面基准', '头部转向参考', '面部特写']);

  assert.deepEqual(
    pickLockedReferenceFrames(5).map((f) => [f.key, f.label]),
    [['idle_open', '画风与正面基准'], ['gaze_up', '转头角度参考']]
  );
  const lockedB5 = await inspectRef(() => buildCurrentReferenceDataUrl(5));
  assert.deepEqual(lockedB5.texts, ['画风与正面基准', '转头角度参考', '面部特写']);

  const b6Frames = pickLockedReferenceFrames(6);
  assert.deepEqual(b6Frames.map((f) => [f.key, f.label]), [['idle_open', '画风与正面基准']]);
  assert.equal(b6Frames.some((f) => f.key.startsWith('walk_right')), false);
  const lockedB6 = await inspectRef(() => buildCurrentReferenceDataUrl(6));
  assert.equal(lockedB6.cv.width, 1244);
  assert.equal(lockedB6.cv.height, 520);
  assert.deepEqual(lockedB6.texts, ['左跑八格姿态轮廓（已去色仅留对称姿态）', '画风与正面基准', '左侧身花纹依据']);
  const singleWalkLeftRef = await inspectRef(() => buildCurrentReferenceDataUrl(6, { cellKey: 'walk_left_2' }));
  assert.deepEqual(singleWalkLeftRef.texts, ['左跑单格姿态轮廓（已去色）', '画风与正面基准', '左侧身花纹依据']);

  assert.deepEqual(
    pickLockedReferenceFrames(7).map((f) => [f.key, f.label]),
    [['idle_open', '画风与正面基准'], ['jump', '正面跃起参考']]
  );
  const lockedB7 = await inspectRef(() => buildCurrentReferenceDataUrl(7));
  assert.deepEqual(lockedB7.texts, ['画风与正面基准', '正面跃起参考', '右侧身花纹依据']);

  const jumpArcFallbackPhotos = selectReferencePhotosForBatch({
    batchIndex: 7,
    cellKey: 'jump_apex',
    refPhotos: state.refPhotos.filter((p) => p.tag !== 'right'),
    hasLockedRef: true,
  });
  assert.deepEqual(jumpArcFallbackPhotos.map((p) => p.tag), ['closeup']);
  assert.equal(selectLockedFramesForBatch(2, (k) => (k === 'walk_left_0' ? { img: true } : null)).length, 0);

  const photoHintEl = doc.getElementById('batch-photo-hint');
  doc.getElementById('batch-tabs').children[2].click();
  assert.equal(photoHintEl.hidden, true);
  setRefPhotoTag(2, '');
  assert.equal(photoHintEl.hidden, false);
  assert.equal(photoHintEl.textContent.includes('右侧'), true);
  setRefPhotoTag(2, 'right');
  assert.equal(photoHintEl.hidden, true);

  doc.getElementById('ext-batch-pills').children[3].click();
  assert.equal(photoHintEl.hidden, true);
  clearAllRefPhotos();
  assert.equal(photoHintEl.hidden, false);
  assert.equal(photoHintEl.textContent.includes('左侧'), true);

  // ── 4. 旧猫包 jump_crouch / jump_leap / jump_left 平滑兼容映射校验 ──
  const legacyMapped = extractKeyedPoseMap({
    frames: {
      idle_open: `${sampleDataUrl}#idle`,
      jump_crouch: `${sampleDataUrl}#crouch`,
      jump_hop: `${sampleDataUrl}#hop`,
      jump_leap: `${sampleDataUrl}#legacy-leap`,
      jump_left: `${sampleDataUrl}#legacy-left`,
      jump_land: `${sampleDataUrl}#land`,
    },
  });
  assert.equal(legacyMapped.jump_rise, `${sampleDataUrl}#crouch`);
  assert.equal(legacyMapped.jump_apex, `${sampleDataUrl}#legacy-leap`);
  assert.equal(legacyMapped.jump_fall, `${sampleDataUrl}#legacy-left`);
  assert.equal(legacyMapped.jump, `${sampleDataUrl}#hop`);

  mockCatPosesPayload = {
    ok: true,
    color: '#6C806E',
    frames: {
      ...Object.fromEntries(POSE_SLOTS.filter((s) => s.isCore).map((s) => [s.key, `${sampleDataUrl}#core-${s.key}`])),
      jump_crouch: `${sampleDataUrl}#old-crouch`,
      jump_hop: `${sampleDataUrl}#old-hop`,
      jump_leap: `${sampleDataUrl}#old-leap`,
      jump_land: `${sampleDataUrl}#old-land`,
    },
  };
  const galleryButtons = doc.getElementById('gallery-list').querySelectorAll('.refine-jump-btn');
  galleryButtons[galleryButtons.length - 1].click();
  await new Promise((r) => setTimeout(r, 35));
  assert.equal(state.cells[POSE_INDEX_BY_KEY.jump_apex].dataUrl, `${sampleDataUrl}#old-leap`);
  mockCatPosesPayload = null;

  // ── 5. 工坊舞台跳跃与动作回退回归 ──
  const stageCv = doc.getElementById('live-cat-canvas');
  const stageCtx = stageCv.getContext('2d');
  state.bounceAt = 0;

  doc.getElementById('btn-goto-create').click();
  for (let i = 0; i < 12; i++) {
    state.cells[i] = {
      dataUrl: `${sampleDataUrl}#core12-${POSE_SLOTS[i].key}`,
      img: createSyntheticImage(192, 208),
      bounds: { empty: false, sx: 0, sy: 0, sw: 192, sh: 208 },
    };
  }

  state.previewMode = 'yarn';
  stageCtx._resetOps();
  renderStageFrame(stageCtx, 260, 176, 0);
  assert.equal(stageCtx._ops.find((op) => op.type === 'arc' && op.r === 7), undefined);

  state.previewMode = 'jump';
  const coreHop = pickStageSprite(350, 0.35, 260);
  assert.equal(coreHop.key, 'jump');
  assert.equal(coreHop.jumpKind, 'hop');
  assert.equal(coreHop.flip, false);

  const coreRightLeap = pickStageSprite(1363, 1.363, 260);
  assert.equal(coreRightLeap.key, 'jump');
  assert.equal(coreRightLeap.flip, false);

  const coreLeftLeap = pickStageSprite(3463, 3.463, 260);
  assert.equal(coreLeftLeap.key, 'jump');
  assert.equal(coreLeftLeap.flip, false);

  stageCtx._resetOps();
  renderStageFrame(stageCtx, 260, 176, 1363);
  const rightLeapDraw = stageCtx._ops.find((o) => o.type === 'drawImage');
  const rightDeg = (rightLeapDraw.rot * 180) / Math.PI;
  assert.ok(rightLeapDraw.scaleX > 0);
  assert.ok(rightDeg >= 4 && rightDeg <= 6);

  stageCtx._resetOps();
  renderStageFrame(stageCtx, 260, 176, 3463);
  const leftLeapDraw = stageCtx._ops.find((o) => o.type === 'drawImage');
  const leftDeg = (leftLeapDraw.rot * 180) / Math.PI;
  assert.ok(leftLeapDraw.scaleX > 0);
  assert.ok(leftDeg <= -4 && leftDeg >= -6);

  for (const s of POSE_SLOTS.filter((p) => p.batch === 7)) {
    state.cells[s.index] = {
      dataUrl: `${sampleDataUrl}#ext-${s.key}`,
      img: createSyntheticImage(192, 208),
      bounds: { empty: false, sx: 0, sy: 0, sw: 192, sh: 208 },
    };
  }
  assert.equal(pickStageSprite(50, 0.05, 260).key, 'idle_open');
  const extHopAir = pickStageSprite(350, 0.35, 260);
  assert.equal(extHopAir.key, 'jump');
  assert.equal(extHopAir.flip, false);
  assert.equal(pickStageSprite(900, 0.90, 260).key, 'idle_open');
  assert.equal(pickStageSprite(1080, 1.08, 260).key, 'jump_rise');
  assert.equal(pickStageSprite(1363, 1.363, 260).key, 'jump_apex');
  assert.equal(pickStageSprite(1620, 1.62, 260).key, 'jump_fall');
  assert.equal(pickStageSprite(1840, 1.84, 260).key, 'jump_land');
  const extLeftApex = pickStageSprite(3463, 3.463, 260);
  assert.equal(extLeftApex.key, 'jump_apex');
  assert.equal(extLeftApex.flip, true);

  // ── 6. 步态崩塌检测与速成单图极简预览回归 ──
  const makeLegPose = (legs) => createSyntheticImage(96, 104, ({ fillRect }) => {
    fillRect(20, 20, 56, 40, [90, 107, 92, 255]);
    for (const [lx, ly, lw, lh] of legs) fillRect(lx, ly, lw, lh, [90, 107, 92, 255]);
  });
  const legA = makeLegPose([[14, 60, 10, 40], [68, 60, 10, 40]]);
  const legB = makeLegPose([[34, 60, 10, 40], [48, 60, 10, 40]]);
  const legC = makeLegPose([[26, 60, 10, 40], [58, 60, 10, 40]]);
  const legD = makeLegPose([[40, 60, 10, 40], [52, 60, 10, 40]]);
  assert.equal(detectWalkGaitCollapse([legA, legA, legA, legA]).reason, 'frozen');
  assert.equal(detectWalkGaitCollapse([legA, legB, legA, legB]).reason, 'no_swap');
  assert.equal(detectWalkGaitCollapse([legA, legB, legC, legD]).collapsed, false);

  doc.getElementById('btn-mode-single').click();
  state.singleCat = { dataUrl: sampleDataUrl, img: createSyntheticImage(192, 208), bounds: { empty: false, sx: 0, sy: 0, sw: 192, sh: 208 } };
  state.blinkUntil = 999999;
  stageCtx._resetOps();
  renderStageFrame(stageCtx, 260, 176, 500);
  const singleDraw = stageCtx._ops.find((o) => o.type === 'drawImage');
  assert.ok(singleDraw);
  assert.equal(singleDraw.rot, 0);
  assert.equal(doc.getElementById('stage-motion-bar').hidden, true);
  doc.getElementById('btn-mode-batches').click();

  // ── 7. 爪底接触探测、全自动静默统一大小与提交流程回归 ──
  const catWithTail = createSyntheticImage(96, 104, ({ fillRect }) => {
    fillRect(26, 18, 38, 57, [90, 107, 92, 255]);
    fillRect(30, 75, 11, 7, [90, 107, 92, 255]);
    fillRect(48, 75, 11, 7, [90, 107, 92, 255]);
    fillRect(67, 72, 7, 28, [90, 107, 92, 255]);
  });
  const m1 = getCachedFootContact(catWithTail, 0, 0, 96, 104, false);
  assert.ok(Math.abs(m1.footYCore - (82 / 104)) <= 0.025);

  assert.equal(formatPhotoShortLabel('right'), '右侧身花纹依据');
  assert.equal(formatPhotoShortLabel('left'), '左侧身花纹依据');
  assert.equal(selectLockedFramesForBatch(6, (k) => (k === 'walk_right_0' ? { img: true } : null)).length, 0);

  const fakePngFile = { name: 'batch.png', type: 'image/png', size: 1024 };
  doc.getElementById('btn-goto-create').click();
  apiCalls.length = 0;
  for (let b = 0; b < BATCH_META.length; b++) {
    if (b < 3) doc.getElementById('batch-tabs').children[b].click();
    else doc.getElementById('ext-batch-pills').children[b - 3].click();
    await doc.getElementById('batch-dropzone').ondrop({ preventDefault() {}, dataTransfer: { files: [fakePngFile] } });
    await new Promise((r) => setTimeout(r, 25));
  }
  assert.equal(state.cells.filter((c) => Boolean(c.img)).length, 40);
  doc.getElementById('inp-cat-name').value = '奶糖';
  doc.getElementById('btn-commit-main').click();
  await new Promise((r) => setTimeout(r, 35));
  const commitCall = apiCalls.find((c) => c.path === '/api/workshop/commit-batches');
  assert.ok(commitCall);
  assert.equal('variantName' in commitCall.body, false, 'commit-batches 不应再冗余双发 variantName');
  assert.equal(Boolean(commitCall.body.frames.walk_right_7 && commitCall.body.frames.walk_left_7), true);
  assert.equal(Boolean(commitCall.body.frames.jump_rise && commitCall.body.frames.jump_apex && commitCall.body.frames.jump_fall && commitCall.body.frames.jump_land), true);

  const magentaBgOrangeCat = createSyntheticImage(28, 28, ({ fillRect }) => {
    fillRect(0, 0, 28, 28, [255, 0, 255, 255]);
    fillRect(9, 9, 10, 10, [216, 142, 78, 255]);
  });
  assert.notEqual(sampleDominantCatColor(magentaBgOrangeCat, '#5A6B5C').toLowerCase(), '#ff00ff');
});

// ── 测试 4：replaceAllPoses 同步删除、rawDataUrl 单次缩放保真、单图猫纯净编辑与手动升多批、大黑常驻恢复与舞台未上传零废话对齐 ──

test('replaceAllPoses 同步删除、rawDataUrl 跨多批归一化不覆写原图、单图猫纯净编辑与升多批、大黑菜单常驻恢复及动作胶囊/舞台所见即所得', async () => {
  const html = readWorkshopFile('index.html');
  const doc = installWorkshopDomFromHtml(html);

  const apiCalls = [];
  const sampleDataUrl = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/iZk9HQAAAABJRU5ErkJggg==';
  let normRound = 0;

  globalThis.fetch = async (url, options = {}) => {
    const reqPath = String(url);
    const body = options.body ? JSON.parse(options.body) : null;
    apiCalls.push({ path: reqPath, method: options.method || 'GET', body });

    if (reqPath === '/api/state') {
      return {
        ok: true,
        status: 200,
        async json() {
          return {
            ok: true,
            settings: { packId: 'dahei', variantId: 'dahei', temperament: 'daily', mainScale: 1 },
            packs: [
              { id: 'dahei', name: '内置模板', isTemplate: true, variants: [{ id: 'dahei', name: '大黑', poseCount: 8, thumbUrl: `${sampleDataUrl}#dahei-thumb` }] },
              {
                id: 'my-cats',
                name: '我的猫咪',
                isTemplate: false,
                variants: [
                  { id: 'mimi', name: '咪咪', singleImage: true, layout: 'single-image', cols: 1, rows: 1, color: '#7A6E63', thumbUrl: `${sampleDataUrl}#mimi-thumb` },
                  { id: 'tuanzi', name: '团子', poseCount: 8, color: '#5A6B5C', thumbUrl: `${sampleDataUrl}#tuanzi-thumb` },
                ],
              },
            ],
          };
        },
      };
    }
    if (reqPath === '/api/workshop/batch-slice') {
      const cells = (body.keys || []).map((k, idx) => ({
        slot: idx,
        key: k,
        previewBase64: `${sampleDataUrl}#raw-sliced-${k}`,
      }));
      return { ok: true, status: 200, async json() { return { ok: true, batchIndex: body.batchIndex, dominantColor: '#5A6B5C', cells }; } };
    }
    if (reqPath === '/api/workshop/normalize-poses') {
      assert.deepEqual(Object.keys(body), ['frames'], 'normalize-poses 请求仅允许 { frames }');
      normRound += 1;
      const r = normRound;
      const keys = Object.keys(body.frames || {});
      const frames = Object.fromEntries(keys.map((k) => [k, `${sampleDataUrl}#norm-r${r}-${k}`]));
      const scales = Object.fromEntries(keys.map((k) => [k, 1]));
      return { ok: true, status: 200, async json() { return { ok: true, frames, scales }; } };
    }
    if (reqPath.startsWith('/api/workshop/cat-poses')) {
      if (reqPath.includes('variantId=mimi')) {
        return {
          ok: true,
          status: 200,
          async json() {
            return {
              ok: true,
              packId: 'my-cats',
              variantId: 'mimi',
              name: '咪咪',
              color: '#7A6E63',
              layout: 'single-image',
              frames: { idle_open: `${sampleDataUrl}#single-mimi-orig` },
            };
          },
        };
      }
      return {
        ok: true,
        status: 200,
        async json() {
          return {
            ok: true,
            color: '#5A6B5C',
            frames: {
              idle_open: `${sampleDataUrl}#tuanzi-idle`,
              idle_blink: `${sampleDataUrl}#tuanzi-blink`,
              read: `${sampleDataUrl}#tuanzi-read`,
              sleep: `${sampleDataUrl}#tuanzi-sleep`,
            },
          };
        },
      };
    }
    if (reqPath === '/api/workshop/preview-cat') {
      return { ok: true, status: 200, async json() { return { ok: true, dominantColor: '#7A6E63', previewUrl: `${sampleDataUrl}#single-mimi-new` }; } };
    }
    if (reqPath === '/api/workshop/commit-batches' || reqPath === '/api/workshop/import-cat' || reqPath === '/api/workshop/pack/restore-dahei') {
      return { ok: true, status: 200, async json() { return { ok: true, packId: 'my-cats', variantId: 'mimi' }; } };
    }
    return { ok: true, status: 200, async json() { return { ok: true }; } };
  };

  const appMod = await import('./app.js');
  const {
    state,
    initWorkshop,
    isPreviewModeUploaded,
    renderMotionPills,
    pickStageSprite,
    renderStageFrame,
  } = appMod;

  initWorkshop();
  await new Promise((r) => setTimeout(r, 25));

  const galleryCards = doc.getElementById('gallery-list').querySelectorAll('.cat-card');
  const daheiCard = galleryCards.find((card) => card.querySelector('.cat-name')?.textContent === '大黑');
  assert.ok(daheiCard);
  const daheiMenuBtn = daheiCard.querySelector('.cat-menu-btn');
  assert.ok(daheiMenuBtn);
  apiCalls.length = 0;
  daheiMenuBtn.click({ stopPropagation() {} });
  assert.ok(state.menuEl);
  const restoreMenuItem = state.menuEl.querySelectorAll('.menu-item').find((b) => b.textContent === '恢复默认大黑');
  assert.ok(restoreMenuItem);
  await restoreMenuItem.onclick();
  await new Promise((r) => setTimeout(r, 20));
  assert.equal(apiCalls.some((c) => c.path === '/api/workshop/pack/restore-dahei' && c.method === 'POST'), true);

  doc.getElementById('btn-goto-create').click();
  await new Promise((r) => setTimeout(r, 15));
  apiCalls.length = 0;
  const fakePngFile = { name: 'batch.png', type: 'image/png', size: 1024 };

  for (let b = 0; b < 3; b++) {
    doc.getElementById('batch-tabs').children[b].click();
    await doc.getElementById('batch-dropzone').ondrop({ preventDefault() {}, dataTransfer: { files: [fakePngFile] } });
    await new Promise((r) => setTimeout(r, 25));
  }

  const normCalls = apiCalls.filter((c) => c.path === '/api/workshop/normalize-poses');
  assert.equal(normCalls.length, 3);
  for (let i = 0; i < normCalls.length; i++) {
    assert.equal(normCalls[i].body.frames.idle_open, `${sampleDataUrl}#raw-sliced-idle_open`);
  }
  assert.equal(state.cells[0].rawDataUrl, `${sampleDataUrl}#raw-sliced-idle_open`);
  assert.equal(state.cells[0].dataUrl, `${sampleDataUrl}#norm-r3-idle_open`);

  doc.getElementById(`pose-cell-${POSE_INDEX_BY_KEY.read}`).click();
  await doc.getElementById('btn-cell-clear').onclick();
  assert.equal(state.cells[POSE_INDEX_BY_KEY.read].rawDataUrl, '');
  assert.equal(state.cells[POSE_INDEX_BY_KEY.read].dataUrl, '');

  doc.getElementById('inp-cat-name').value = '橘座';
  doc.getElementById('btn-commit-main').click();
  await new Promise((r) => setTimeout(r, 35));
  const batchCommit = apiCalls.filter((c) => c.path === '/api/workshop/commit-batches').pop();
  assert.ok(batchCommit);
  assert.equal(batchCommit.body.replaceAllPoses, true);
  assert.equal('variantName' in batchCommit.body, false);
  assert.equal('read' in batchCommit.body.frames, false);
  assert.equal(batchCommit.body.frames.idle_open, `${sampleDataUrl}#raw-sliced-idle_open`);

  const refreshedCards = doc.getElementById('gallery-list').querySelectorAll('.cat-card');
  const mimiCard = refreshedCards.find((card) => card.querySelector('.cat-name')?.textContent === '咪咪');
  assert.ok(mimiCard);
  apiCalls.length = 0;
  mimiCard.querySelector('.refine-jump-btn').click({ stopPropagation() {} });
  await new Promise((r) => setTimeout(r, 30));

  assert.equal(state.createMode, 'single');
  assert.equal(state.singleCat.dataUrl, `${sampleDataUrl}#single-mimi-orig`);
  assert.equal(state.cells.filter((c) => Boolean(c.img)).length, 0);
  assert.equal(doc.getElementById('btn-commit-main').textContent, '保存修改');

  doc.getElementById('inp-cat-name').value = '咪咪改';
  doc.getElementById('btn-commit-main').click();
  await new Promise((r) => setTimeout(r, 30));
  const singleUpdateCall = apiCalls.find((c) => c.path === '/api/workshop/import-cat');
  assert.ok(singleUpdateCall);
  assert.equal(singleUpdateCall.body.packId, 'my-cats');
  assert.equal(singleUpdateCall.body.packName, '我的猫咪');
  assert.equal(singleUpdateCall.body.variantId, 'mimi');
  assert.equal(singleUpdateCall.body.name, '咪咪改');
  assert.equal(singleUpdateCall.body.imageBase64, `${sampleDataUrl}#single-mimi-orig`);

  const mimiCard2 = doc.getElementById('gallery-list').querySelectorAll('.cat-card').find((card) => card.querySelector('.cat-name')?.textContent === '咪咪');
  mimiCard2.querySelector('.refine-jump-btn').click({ stopPropagation() {} });
  await new Promise((r) => setTimeout(r, 30));
  assert.equal(state.createMode, 'single');
  doc.getElementById('btn-mode-batches').click();
  await new Promise((r) => setTimeout(r, 15));
  assert.equal(state.createMode, 'batches');
  assert.equal(state.cells[0].rawDataUrl, `${sampleDataUrl}#single-mimi-orig`);
  assert.equal(state.cells.filter((c) => Boolean(c.img)).length, 1);

  doc.getElementById('btn-goto-create').click();
  await new Promise((r) => setTimeout(r, 15));
  const stageCv = doc.getElementById('live-cat-canvas');
  const stageCtx = stageCv.getContext('2d');
  state.bounceAt = 0;

  const putMockPose = (key) => {
    const idx = POSE_INDEX_BY_KEY[key];
    const img = createSyntheticImage(192, 208);
    img._poseKey = key;
    state.cells[idx] = {
      rawDataUrl: `${sampleDataUrl}#mock-${key}`,
      dataUrl: `${sampleDataUrl}#mock-${key}`,
      img,
      bounds: { empty: false, sx: 0, sy: 0, sw: 192, sh: 208 },
    };
  };

  putMockPose('idle_open');
  putMockPose('idle_blink');
  putMockPose('tilt');
  renderMotionPills();

  assert.equal(isPreviewModeUploaded('idle'), true);
  for (const mId of ['walk', 'run', 'read', 'yarn', 'gaze', 'jump', 'hold', 'wave', 'sleep']) {
    assert.equal(isPreviewModeUploaded(mId), false);
  }

  const pillByMode = (mId) => doc.getElementById('stage-motion-bar').children.find((b) => b.getAttribute('data-mode') === mId);
  assert.equal(pillByMode('idle').classList.contains('is-unfilled'), false);
  for (const mId of ['walk', 'run', 'read', 'yarn', 'gaze', 'jump', 'hold', 'wave', 'sleep']) {
    assert.equal(pillByMode(mId).classList.contains('is-unfilled'), true);
  }

  for (const classAMode of ['walk', 'run', 'yarn', 'gaze', 'read', 'sleep']) {
    state.previewMode = classAMode;
    for (const nowMs of [200, 680, 1250]) {
      const sp = pickStageSprite(nowMs, nowMs / 1000, 260);
      assert.equal(sp.key, 'idle_open');
      assert.equal(sp.flip, false);
      stageCtx._resetOps();
      renderStageFrame(stageCtx, 260, 176, nowMs);
      const catDraw = stageCtx._ops.find((o) => o.type === 'drawImage');
      assert.ok(catDraw);
      assert.equal(catDraw.tx, 130);
      assert.equal(catDraw.rot, 0);
      assert.equal(stageCtx._ops.find((o) => o.type === 'arc' && o.r === 7), undefined);
      assert.equal(stageCtx._ops.find((o) => o.type === 'fillText' && String(o.text).includes('z')), undefined);
    }
  }

  state.previewMode = 'hold';
  stageCtx._resetOps();
  renderStageFrame(stageCtx, 260, 176, 520);
  const holdDraw = stageCtx._ops.find((o) => o.type === 'drawImage');
  assert.equal(holdDraw.tx, 130);
  assert.equal(holdDraw.rot, 0);

  state.previewMode = 'wave';
  stageCtx._resetOps();
  renderStageFrame(stageCtx, 260, 176, 1700);
  const waveDraw = stageCtx._ops.find((o) => o.type === 'drawImage');
  assert.equal(waveDraw.tx, 130);
  assert.equal(waveDraw.rot, 0);
  assert.ok(waveDraw.scaleY > 0.985);

  state.previewMode = 'jump';
  for (const nowMs of [200, 1363, 3463]) {
    stageCtx._resetOps();
    renderStageFrame(stageCtx, 260, 176, nowMs);
    const jumpDraw = stageCtx._ops.find((o) => o.type === 'drawImage');
    assert.equal(jumpDraw.tx, 130);
    assert.equal(jumpDraw.rot, 0);
  }

  putMockPose('walk_left_0');
  renderMotionPills();
  assert.equal(isPreviewModeUploaded('walk'), false);
  assert.equal(pillByMode('walk').classList.contains('is-unfilled'), true);

  putMockPose('walk_left_1');
  renderMotionPills();
  assert.equal(isPreviewModeUploaded('walk'), true);
  assert.equal(isPreviewModeUploaded('run'), true);
  assert.equal(pillByMode('walk').classList.contains('is-unfilled'), false);
  assert.equal(pillByMode('run').classList.contains('is-unfilled'), false);

  state.previewMode = 'walk';
  const spRightFromLeft = pickStageSprite(200, 0.2, 260);
  assert.equal(spRightFromLeft.multiStep, true);
  assert.equal(spRightFromLeft.flip, true);
  assert.equal(spRightFromLeft.img._poseKey.startsWith('walk_left_'), true);

  const spLeftDirect = pickStageSprite(2500, 2.5, 260);
  assert.equal(spLeftDirect.multiStep, true);
  assert.equal(spLeftDirect.flip, false);
  assert.equal(spLeftDirect.img._poseKey.startsWith('walk_left_'), true);

  stageCtx._resetOps();
  renderStageFrame(stageCtx, 260, 176, 800);
  const movingWalkDraw = stageCtx._ops.find((o) => o.type === 'drawImage');
  assert.notEqual(movingWalkDraw.tx, 130);
});

// ── 测试 5：全格式图片识别（空 MIME / JPG / JFIF / HEIC / AVIF）+ 小体积 JPG 统一转 PNG + 剪贴板与非图片提示 ──

test('isSupportedImageFile + readFileAsDataURL 小体积 JPG 转 PNG + 4 处 accept 属性与剪贴板兜底', async () => {
  const html = readWorkshopFile('index.html');
  const expectedAccept = 'image/*,.jpg,.jpeg,.jfif,.png,.webp,.gif,.heic,.heif,.avif,.bmp';
  for (const inputId of ['inp-ref-photo', 'inp-batch-image', 'inp-single-image', 'inp-cell-replace']) {
    const tagMatch = html.match(new RegExp(`<input\\b[^>]*\\bid="${inputId}"[^>]*>`));
    assert.ok(tagMatch, `index.html 缺少上传框 #${inputId}`);
    const acceptMatch = tagMatch[0].match(/\baccept="([^"]+)"/);
    assert.ok(acceptMatch, `上传框 #${inputId} 缺少 accept 属性`);
    assert.equal(acceptMatch[1], expectedAccept);
  }

  assert.equal(SUPPORTED_IMAGE_EXT_RE.test('doubao_cat.jfif'), true);
  for (const ext of ['jpg', 'JPG', 'jpeg', 'JPEG', 'jfif', 'JFIF', 'png', 'webp', 'gif', 'bmp', 'avif', 'heic', 'heif']) {
    assert.equal(isSupportedImageFile({ name: `sample.${ext}`, type: '' }), true);
    assert.equal(isSupportedImageFile({ name: `sample.${ext}`, type: 'application/octet-stream' }), true);
  }
  assert.equal(isSupportedImageFile({ name: 'clipboard_blob', type: 'image/jpeg' }), true);
  assert.equal(isSupportedImageFile({ name: 'notes.txt', type: 'text/plain' }), false);
  assert.equal(isSupportedImageFile({ name: 'report.pdf', type: '' }), false);
  assert.equal(isSupportedImageFile(null), false);
  assert.equal(isSupportedImageFile({}), false);

  installWorkshopDomFromHtml(html);
  const PrevFileReader = globalThis.FileReader;
  globalThis.FileReader = class CustomMockFileReader {
    readAsDataURL(file) {
      this.result = file._rawDataUrl || 'data:image/jpeg;base64,/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAAgGBgc=';
      queueMicrotask(() => this.onload?.());
    }
  };
  try {
    const smallJpgUrl = await readFileAsDataURL({
      name: 'doubao_small.jpg',
      type: 'image/jpeg',
      size: 120_000,
      _rawDataUrl: 'data:image/jpeg;base64,/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAAgGBgc=',
    });
    assert.equal(smallJpgUrl.startsWith('data:image/png;base64,'), true);

    const emptyMimeJpgUrl = await readFileAsDataURL({
      name: 'WECHAT_DROP.JPG',
      type: '',
      size: 85_000,
      _rawDataUrl: 'data:octet-stream;base64,/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAAgGBgc=',
    });
    assert.equal(emptyMimeJpgUrl.startsWith('data:image/png;base64,'), true);

    const disguisedPngUrl = await readFileAsDataURL({
      name: 'disguised.png',
      type: 'image/png',
      size: 90_000,
      _rawDataUrl: 'data:image/png;base64,AAAA_NOT_REAL_PNG_HEADER',
    });
    assert.equal(disguisedPngUrl.startsWith('data:image/png;base64,iVBORw0KGgo'), true);

    const rawGifPayload = 'data:image/gif;base64,R0lGODlhAQABAIAAAP///wAAACH5BAEAAAAALAAAAAABAAEAAAICRAEAOw==';
    const smallGifUrl = await readFileAsDataURL({
      name: 'anim.gif',
      type: 'image/gif',
      size: 64_000,
      _rawDataUrl: rawGifPayload,
    });
    assert.equal(smallGifUrl, rawGifPayload);

    const emptyMimeGifUrl = await readFileAsDataURL({
      name: 'empty_mime.gif',
      type: '',
      size: 32_000,
      _rawDataUrl: 'data:application/octet-stream;base64,R0lGODlhAQABAIAAAP///wAAACH5BAEAAAAALAAAAAABAAEAAAICRAEAOw==',
    });
    assert.equal(emptyMimeGifUrl, rawGifPayload);

    const PrevImage = globalThis.Image;
    globalThis.Image = class FailingMockImage {
      set src(_v) { queueMicrotask(() => this.onerror?.(new Error('decode failed'))); }
    };
    try {
      await assert.rejects(
        () => readFileAsDataURL({
          name: 'iphone_cat.heic',
          type: 'image/heic',
          size: 50_000,
          _rawDataUrl: 'data:image/heic;base64,AAAAFGZ0eXBoZWlj',
        }),
        /先转为 JPG 或 PNG/
      );
    } finally {
      globalThis.Image = PrevImage;
    }
  } finally {
    globalThis.FileReader = PrevFileReader;
  }

  const appMod = await import(`./app.js?compat=${Date.now()}`);
  const { extractClipboardImageFiles, initWorkshop } = appMod;
  const fromFiles = extractClipboardImageFiles({
    files: [{ name: 'a.jfif', type: '' }, { name: 'readme.txt', type: 'text/plain' }],
    items: [],
  });
  assert.equal(fromFiles.length, 1);
  assert.equal(fromFiles[0].name, 'a.jfif');

  const fallbackFile = { name: 'paste.heic', type: '' };
  const fromItems = extractClipboardImageFiles({
    files: [],
    items: [
      { kind: 'string', getAsFile: () => null },
      { kind: 'file', getAsFile: () => fallbackFile },
    ],
  });
  assert.equal(fromItems.length, 1);
  assert.equal(fromItems[0].name, 'paste.heic');

  globalThis.fetch = async () => ({
    ok: true,
    status: 200,
    headers: { get: () => 'application/json' },
    async json() { return { ok: true, packs: [], settings: {} }; },
  });
  await initWorkshop();
  const batchDrop = globalThis.document.getElementById('batch-dropzone');
  batchDrop.dispatchEvent('drop', {
    dataTransfer: { files: [{ name: 'invalid.txt', type: 'text/plain', size: 128 }] },
  });
  const toastEl = globalThis.document.getElementById('toast');
  assert.equal(toastEl.textContent.includes('请选择 PNG、JPG、WebP 或 GIF 等常见图片文件'), true);
});

// ── 测试 6：工坊「设置」页克制更新提示（导航圆点、更新横幅、暂不提醒、手动检查状态流转） ──

test('设置页克制更新提示：#nav-update-dot / #update-banner / 暂不提醒 / 手动检查中文状态流转', async () => {
  const html = readWorkshopFile('index.html');
  for (const id of [
    'nav-update-dot',
    'update-banner',
    'update-banner-title',
    'update-banner-notes',
    'btn-update-download',
    'btn-update-dismiss',
    'lbl-app-version',
    'lbl-update-status',
    'btn-check-update',
  ]) {
    assert.equal(html.includes(`id="${id}"`), true, `index.html 缺少更新控件 #${id}`);
  }
  assert.equal(html.includes('覆盖替换程序即可，本地猫咪与设置不会丢失'), true);

  installWorkshopDomFromHtml(html);
  const calls = [];
  const sampleReleaseUrl = ['https://github.com', 'Esmeralda-11', 'meow-pet', 'releases', 'latest'].join('/');
  let statePayload = {
    ok: true,
    version: '2.0.0',
    packs: [],
    settings: {},
    update: {
      currentVersion: '2.0.0',
      latestVersion: '2.1.0',
      hasUpdate: true,
      dismissed: false,
      releaseNotes: '新增纯 Go 原生新版本检测与双端托盘同步',
      downloadUrl: sampleReleaseUrl,
      status: 'available',
    },
  };
  let releaseInFlight = null;
  let blockNextCheck = false;
  let nextCheckResponse = {
    ok: true,
    update: {
      currentVersion: '2.0.0',
      hasUpdate: false,
      status: 'up_to_date',
    },
  };

  globalThis.fetch = async (reqUrl, opts = {}) => {
    const u = String(reqUrl);
    const method = (opts.method || 'GET').toUpperCase();
    const body = opts.body ? JSON.parse(opts.body) : null;
    calls.push({ url: u, method, body });

    if (u.endsWith('/api/state')) {
      return {
        ok: true,
        status: 200,
        headers: { get: () => 'application/json' },
        async json() { return statePayload; },
      };
    }
    if (u.endsWith('/api/update/open') && method === 'POST') {
      return {
        ok: true,
        status: 200,
        headers: { get: () => 'application/json' },
        async json() { return { ok: true, url: statePayload.update.downloadUrl }; },
      };
    }
    if (u.endsWith('/api/update/dismiss') && method === 'POST') {
      statePayload = {
        ...statePayload,
        update: { ...statePayload.update, dismissed: true },
      };
      return {
        ok: true,
        status: 200,
        headers: { get: () => 'application/json' },
        async json() { return { ok: true, update: statePayload.update }; },
      };
    }
    if (u.endsWith('/api/update/check') && method === 'POST') {
      if (blockNextCheck) {
        await new Promise((resolve) => { releaseInFlight = resolve; });
      }
      return {
        ok: true,
        status: 200,
        headers: { get: () => 'application/json' },
        async json() { return nextCheckResponse; },
      };
    }
    return {
      ok: true,
      status: 200,
      headers: { get: () => 'application/json' },
      async json() { return { ok: true }; },
    };
  };

  const appMod = await import(`./app.js?update=${Date.now()}`);
  await new Promise((r) => setTimeout(r, 20));
  await appMod.syncState();

  const doc = globalThis.document;
  const navDot = doc.getElementById('nav-update-dot');
  const banner = doc.getElementById('update-banner');
  const bannerTitle = doc.getElementById('update-banner-title');
  const bannerNotes = doc.getElementById('update-banner-notes');
  const verLbl = doc.getElementById('lbl-app-version');
  const statusLbl = doc.getElementById('lbl-update-status');
  const checkBtn = doc.getElementById('btn-check-update');
  const dlBtn = doc.getElementById('btn-update-download');
  const dismissBtn = doc.getElementById('btn-update-dismiss');
  const toastEl = doc.getElementById('toast');

  assert.equal(navDot.hidden, false);
  assert.equal(banner.hidden, false);
  assert.equal(bannerTitle.textContent, '发现新版本 v2.1.0');
  assert.equal(bannerNotes.hidden, false);
  assert.equal(bannerNotes.textContent, '新增纯 Go 原生新版本检测与双端托盘同步');
  assert.equal(verLbl.textContent, '当前 v2.0.0');
  assert.equal(statusLbl.textContent, '发现新版本 v2.1.0');

  await dlBtn.onclick();
  assert.equal(calls.some((c) => c.url.endsWith('/api/update/open') && c.method === 'POST'), true);
  assert.equal(toastEl.textContent.includes('已在浏览器打开新版下载页面'), true);

  await dismissBtn.onclick();
  const dismissCall = calls.find((c) => c.url.endsWith('/api/update/dismiss') && c.method === 'POST');
  assert.ok(dismissCall);
  assert.equal(dismissCall.body?.version, '2.1.0');
  assert.equal(navDot.hidden, true);
  assert.equal(banner.hidden, true);
  assert.equal(statusLbl.textContent, '发现新版本 v2.1.0（已忽略提醒）');

  blockNextCheck = true;
  const checkPromise = checkBtn.onclick();
  await Promise.resolve();
  assert.equal(checkBtn.disabled, true);
  assert.equal(checkBtn.textContent, '检查中…');
  assert.equal(statusLbl.textContent, '检查中…');
  blockNextCheck = false;
  releaseInFlight();
  await checkPromise;

  assert.equal(checkBtn.disabled, false);
  assert.equal(checkBtn.textContent, '检查更新');
  assert.equal(statusLbl.textContent, '已是最新版本');

  nextCheckResponse = {
    ok: true,
    update: { currentVersion: '2.0.0', hasUpdate: false, status: 'no_release', error: '暂未发布公开版本' },
  };
  await checkBtn.onclick();
  assert.equal(statusLbl.textContent, '暂未发布公开版本');

  nextCheckResponse = {
    ok: true,
    update: { currentVersion: '2.0.0', hasUpdate: false, status: 'error', error: '暂时无法连接更新服务，请稍后重试' },
  };
  await checkBtn.onclick();
  assert.equal(statusLbl.textContent, '暂时无法连接更新服务，请稍后重试');

  nextCheckResponse = {
    ok: true,
    update: {
      currentVersion: '2.0.0',
      latestVersion: '2.1.0',
      hasUpdate: true,
      dismissed: false,
      downloadUrl: 'https://github.com/Esmeralda-11/meow-pet/releases/download/v2.1.0/MeowPet-macOS-universal.zip',
      status: 'available',
      error: '检查过于频繁，请稍后再试',
    },
  };
  await checkBtn.onclick();
  assert.equal(banner.hidden, false);
  assert.equal(navDot.hidden, false);
  assert.equal(statusLbl.textContent.includes('发现新版本 v2.1.0'), true);
  assert.equal(statusLbl.textContent.includes('检查过于频繁'), true);

  const openedFallback = [];
  globalThis.window.open = (u) => { openedFallback.push(u); };
  statePayload = {
    ...statePayload,
    update: {
      ...statePayload.update,
      dismissed: false,
      downloadUrl: 'https://github.com/Esmeralda-11/meow-pet/releases/download/v2.1.0/MeowPet-macOS-universal.zip',
    },
  };
  const prevFetch = globalThis.fetch;
  globalThis.fetch = async (reqUrl, opts = {}) => {
    if (String(reqUrl).endsWith('/api/update/open')) {
      return {
        ok: true,
        status: 200,
        headers: { get: () => 'application/json' },
        async json() { return { ok: true, opened: false, url: statePayload.update.downloadUrl }; },
      };
    }
    return prevFetch(reqUrl, opts);
  };
  await dlBtn.onclick();
  assert.equal(toastEl.textContent.includes('已开始在浏览器下载新版压缩包'), true);
  assert.equal(openedFallback.length, 1);
  assert.equal(openedFallback[0].endsWith('MeowPet-macOS-universal.zip'), true);
  globalThis.fetch = prevFetch;
});

// ── 测试 7：单一 HTTP 载荷契约回归（cutout 失败正常报错不塞实心原图、pack/move 无死字段、agents 唯一契约与构建防污染） ──

test('单一 HTTP 载荷契约回归：cutout 失败正常报错不静默塞实心原图、pack/move 与 agents 唯一契约及嵌入排除规则', async () => {
  const embedScript = fs.readFileSync(path.join(REPO_ROOT, 'scripts', 'prepare-desktop-embed.mjs'), 'utf8');
  assert.equal(embedScript.includes('test-workshop.mjs'), true, 'prepare-desktop-embed.mjs 必须显式排除 test-workshop.mjs');
  assert.equal(embedScript.includes('.spec.'), true, 'prepare-desktop-embed.mjs 必须排除 *.spec.*');
  assert.equal(embedScript.includes('.md'), true, 'prepare-desktop-embed.mjs 必须排除 *.md');

  const html = readWorkshopFile('index.html');
  const doc = installWorkshopDomFromHtml(html);
  const calls = [];
  const sampleDataUrl = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/iZk9HQAAAABJRU5ErkJggg==';
  let cutoutShouldFailMissingDataUrl = true;

  globalThis.fetch = async (reqUrl, opts = {}) => {
    const u = String(reqUrl);
    const method = (opts.method || 'GET').toUpperCase();
    const body = opts.body ? JSON.parse(opts.body) : null;
    calls.push({ url: u, method, body });

    if (u === '/api/state') {
      return {
        ok: true,
        status: 200,
        async json() {
          return {
            ok: true,
            settings: { packId: 'my-cats', variantId: 'tuanzi' },
            packs: [
              { id: 'my-cats', name: '我的猫咪', isTemplate: false, variants: [{ id: 'tuanzi', name: '团子', thumbUrl: sampleDataUrl }] },
              { id: 'other-cats', name: '第二分组', isTemplate: false, variants: [{ id: 'huahua', name: '花花', thumbUrl: sampleDataUrl }] },
            ],
          };
        },
      };
    }
    if (u === '/api/workshop/cutout') {
      if (cutoutShouldFailMissingDataUrl) {
        return { ok: true, status: 200, async json() { return { ok: true }; } };
      }
      return { ok: true, status: 200, async json() { return { ok: true, dataUrl: `${sampleDataUrl}#cut-ok` }; } };
    }
    if (u === '/api/workshop/normalize-poses') {
      const keys = Object.keys(body.frames || {});
      return {
        ok: true,
        status: 200,
        async json() {
          return {
            ok: true,
            frames: Object.fromEntries(keys.map((k) => [k, `${sampleDataUrl}#norm-${k}`])),
            scales: Object.fromEntries(keys.map((k) => [k, 1])),
          };
        },
      };
    }
    if (u === '/api/workshop/pack/move') {
      return { ok: true, status: 200, async json() { return { ok: true, moved: { toPackId: 'other-cats', toVariantId: 'tuanzi' } }; } };
    }
    if (u === '/api/agents/status') {
      return {
        ok: true,
        status: 200,
        async json() {
          return {
            ok: true,
            inApplications: true,
            universalSnippet: '{"mcpServers":{"meow-pet":{"command":"MeowPet","args":["mcp"]}}}',
            clients: [
              { id: 'cursor', name: 'Cursor', mode: 'mcp', installed: true, connected: false, pathDrift: false },
            ],
          };
        },
      };
    }
    return { ok: true, status: 200, async json() { return { ok: true }; } };
  };

  const appMod = await import(`./app.js?contracts=${Date.now()}`);
  await new Promise((r) => setTimeout(r, 25));

  // 1) cutout 缺少 dataUrl 时正常提示错误，绝不静默把实心原图塞入动作槽位
  doc.getElementById('btn-goto-create').click();
  doc.getElementById('pose-cell-0').click();
  doc.getElementById('inp-cell-replace').dispatchEvent('change', {
    target: { files: [{ name: 'solid.png', type: 'image/png', size: 512 }], value: 'solid.png' },
  });
  await new Promise((r) => setTimeout(r, 25));
  assert.equal(Boolean(appMod.state.cells[0].img), false, 'cutout 失败时严禁静默塞入未抠底实心原图');
  assert.equal(doc.getElementById('refiner-status').classList.contains('is-error'), true);

  cutoutShouldFailMissingDataUrl = false;
  doc.getElementById('inp-cell-replace').dispatchEvent('change', {
    target: { files: [{ name: 'clean.png', type: 'image/png', size: 512 }], value: 'clean.png' },
  });
  await new Promise((r) => setTimeout(r, 30));
  assert.equal(Boolean(appMod.state.cells[0].img), true, 'cutout 返回 dataUrl 后应正常写入动作槽位');

  // 2) pack/move 仅发规范字段，不含 fromPackId / toPackId / newPackName
  const tuanziCard = doc.getElementById('gallery-list').querySelectorAll('.cat-card')
    .find((c) => c.querySelector('.cat-name')?.textContent === '团子');
  assert.ok(tuanziCard);
  tuanziCard.querySelector('.cat-menu-btn').click({ stopPropagation() {} });
  const moveItem = appMod.state.menuEl.querySelectorAll('.menu-item').find((b) => b.textContent.includes('移动到分组'));
  assert.ok(moveItem);
  moveItem.onclick();
  await doc.getElementById('form-move').onsubmit({ preventDefault() {} });
  const moveCall = calls.find((c) => c.url === '/api/workshop/pack/move');
  assert.ok(moveCall);
  assert.deepEqual(Object.keys(moveCall.body).sort(), ['packId', 'targetPackId', 'targetPackName', 'variantId']);

  // 3) agents 面板读取 clients + universalSnippet，连接请求仅发 { client, force }
  const settingsTab = doc.querySelectorAll('[data-tab]').find((b) => b.dataset.tab === 'settings');
  settingsTab.onclick();
  await new Promise((r) => setTimeout(r, 25));
  assert.equal(appMod.state.agentUniversalSnippet.includes('mcpServers'), true);
  const universalRow = doc.getElementById('agents-list').querySelector('.agent-row-universal');
  assert.ok(universalRow, '应渲染通用接入卡片行');
  const cursorRow = doc.getElementById('agents-list').querySelector('[data-agent-id="cursor"]');
  assert.ok(cursorRow, '应根据 clients 字段渲染客户端行');
  const connectBtn = cursorRow.querySelector('.btn');
  assert.ok(connectBtn, '应渲染客户端一键接入按钮');
  calls.length = 0;
  await connectBtn.onclick();
  const connectCall = calls.find((c) => c.url === '/api/agents/connect');
  assert.ok(connectCall);
  assert.deepEqual(connectCall.body, { client: 'cursor', force: false });
});
