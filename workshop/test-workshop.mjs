// MeowPet 2.0 猫咪工坊离线回归测试：零紫色与反 AI Slop 门禁、3 档头身比（Q版大头/灵动萌系/自然实猫）与 8 套画风彻底解耦、全量提示词零违禁词与 80px 清晰度门禁、消歧拼合语义标签与 62% 材质裁切、8 批次零毒丸参考路由、旧猫包 jump_leap 兼容映射与活体舞台零镜像跳跃回归

import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import {
  MAX_REF_PHOTOS,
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
  buildSingleCatPrompt,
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
  click() {
    if (this.disabled) return;
    this.dispatchEvent('click');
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

// ── 测试 1：零紫色与反 AI Slop 门禁、3 档可爱头身比与画风解耦契约、32 格新动作命名规格 ──

test('工坊零紫色与反 AI Slop 门禁、3 档可爱头身比与画风解耦、零旧词残留及 32 格新动作命名契约', () => {
  const html = readWorkshopFile('index.html');
  const css = readWorkshopFile('styles.css');
  const appJs = readWorkshopFile('app.js');
  const promptJs = readWorkshopFile('prompt-kit.js');
  const readmePath = path.join(REPO_ROOT, 'README.md');
  const readme = fs.existsSync(readmePath) ? fs.readFileSync(readmePath, 'utf8') : '';

  const workshopSources = [
    ['index.html', html],
    ['styles.css', css],
    ['app.js', appJs],
    ['prompt-kit.js', promptJs],
  ];

  // 硬性红线：工坊源码必须零残留已移除控件与旧画风词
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
  ];

  for (const [name, content] of workshopSources) {
    for (const bad of strictZeroResidueTokens) {
      assert.equal(content.includes(bad), false, `工坊源码 ${name} 不应残留已裁撤或 AI Slop 标识: "${bad}"`);
    }
  }
  assert.equal(promptJs.includes(`'${legacyRoleLockLabel}'`), false, 'prompt-kit.js 必须彻底删除写死的「角色锁定」画布栏位标签');

  // 3 档头身比预设 PROPORTION_PRESETS 精确规格校验（Q版大头 / 灵动萌系[默认] / 自然实猫）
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

  // 8 套内置画风与头身比彻底解耦：画风文案严禁残留比例限定词，且内置画风均含 80px 小尺寸辨识度指令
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
  for (const preset of builtInStylePresets) {
    assert.equal(residualProportionRe.test(preset.desc), false, `画风 ${preset.id} desc 残留比例词: "${preset.desc}"`);
    assert.equal(residualProportionRe.test(preset.shortStyle), false, `画风 ${preset.id} shortStyle 残留比例词: "${preset.shortStyle}"`);
    assert.equal(preset.shortStyle.includes('80px'), true, `画风 ${preset.id} shortStyle 必须包含 80px 小尺寸清晰度提示`);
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

// ── 测试 2：全量提示词矩阵零违禁词门禁 + 全部 7 项定稿动作提示词逐条核验 ──────────

test('全量提示词（8 批次 × 3 档头身比 × 8 套画风 + 单图速成 + 32 格单格精修）零违禁词与 7 项定稿规则', () => {
  assert.equal(CHROMA_BG_RULE.includes('#FF00FF') && CHROMA_BG_RULE.includes('无白色外描边'), true);
  assert.equal(CHROMA_BG_RULE.includes('地面'), false);

  const builtInPresets = STYLE_PRESETS.filter((s) => s.id !== 'custom');
  assert.equal(builtInPresets.length, 8);

  const forbiddenPromptTokens = [
    '水印',
    '贴纸',
    '地面', '贴地', '着地', '蹬地', '撑地',
    '白袜',
    '【', '】', '「', '」', '①', '②', '③', '④', '！', '!',
    '招财', '镜像', '瘸腿', '衣架', '夹子', '人手', '手指', '手掌', '手臂', '绳子',
    '红色', '浅灰绿', '浅雾蓝',
    '大黑', '团子', '奥利奥',
  ];

  const assertCleanPrompt = (promptText, label) => {
    for (const bad of forbiddenPromptTokens) {
      assert.equal(promptText.includes(bad), false, `${label} 严禁出现违禁词/字符 "${bad}":\n${promptText}`);
    }
    assert.equal(promptText.includes('严禁白色外描边'), true, `${label} 必须包含「严禁白色外描边」`);
    assert.equal(
      promptText.includes('整图四周及四个边角留足宽阔纯色安全边距、猫咪远离画布边缘与四角'),
      true,
      `${label} 必须包含正向四角安全边距指令`
    );
  };

  // 全量组合扫描：8 批次 × 3 档头身比 × 11 套内置画风 + 单图速成 + 32 格单格精修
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
        catName: '大黑',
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
            catName: '大黑',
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
          catName: '大黑',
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

  // styleRefCat 为「大黑」时亦不得泄露猫名或任何违禁词
  for (let b = 0; b < BATCH_META.length; b++) {
    assertCleanPrompt(
      buildBatchPrompt({ batchIndex: b, catName: '大黑', styleRefCat: refCatDahei, refPhotos: photoMatrix[2] }),
      `styleRefCat 批次 ${b}`
    );
  }
  assertCleanPrompt(buildSingleCatPrompt({ catName: '团子', styleRefCat: refCatDahei }), 'styleRefCat 单图');
  for (let c = 0; c < POSE_SLOTS.length; c++) {
    assertCleanPrompt(
      buildSingleCellPrompt({ cellIndex: c, catName: '奥利奥', styleRefCat: refCatDahei, hasLockedRef: false }),
      `styleRefCat 单格 ${c}`
    );
  }

  // 自定义要求白边条件放行门禁
  for (const borderCustom of ['Q版贴纸白边', '柔和白色描边模切', 'cute die-cut sticker', 'white outline']) {
    assert.equal(wantsOutlineBorder('custom', borderCustom), true);
    const p = buildBatchPrompt({ batchIndex: 0, styleId: 'custom', customStyle: borderCustom });
    assert.equal(p.includes('严禁白色外描边'), false);
    assert.equal(p.includes('按自定义要求保留均匀外描边，描边外直接接触纯平品红背景，无投影、无卡片框'), true);
  }

  // 1. 头身比 3 档几何描述与消歧参考词映射校验（chibi / balanced / natural）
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
    assert.equal(splitPrompt.includes('第1栏体型比例素模锁定全身头身比'), true, `${splitPropId} 应包含第1栏体型比例素模映射`);
    assert.equal(splitPrompt.includes('第2栏画风材质参考仅学习线条笔触与眼部质感'), true, `${splitPropId} 应包含第2栏画风材质参考映射`);
    assert.equal(splitPrompt.includes('综合第3栏正面真照与第4栏面部特写真照'), true, `${splitPropId} 应包含第3/4栏真照映射`);
  }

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

  // 4. 原地紧凑核心小跳（绝不竖直拉长露大肚皮，与悬空垂挂明显区分）+ ext-jump-full 流畅四段大跳弧线（去多余蓄力）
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

  // 6. walk_right 与 walk_left 无火柴人素模 4×2 八格 16:9 流畅跑跃追蝶（1B 定稿）+ 四部位空间锚点 + 去色镜像左跑
  const walkRightPrompt = buildBatchPrompt({ batchIndex: 2, hasLockedRef: true, refPhotos: [{ tag: 'right' }] });
  const walkLeftPrompt = buildBatchPrompt({ batchIndex: 6, hasLockedRef: true, refPhotos: [{ tag: 'left' }] });
  const walkLeftMirrorPrompt = buildBatchPrompt({ batchIndex: 6, hasLockedRef: true, hasMirrorGuide: true, refPhotos: [{ tag: 'left' }] });
  assert.equal(walkRightPrompt.includes('16:9横幅4列×2行均匀八格2D逐帧精灵表'), true);
  assert.equal(walkRightPrompt.includes('朝右饱满圆润3/4立体轻跑追蝶'), true);
  assert.equal(walkRightPrompt.includes('不直立站起'), true);
  assert.equal(walkRightPrompt.includes('右侧脸与右耳背') && walkRightPrompt.includes('右肩背与躯干右侧色块边界') && walkRightPrompt.includes('前后腿毛色与短袜花纹') && walkRightPrompt.includes('尾巴右侧花纹'), true);
  assert.equal(walkRightPrompt.includes('明令禁止左右对称照搬左侧花纹'), true);
  assert.equal(walkRightPrompt.includes('浅灰近身、深灰里侧'), false, '无素模 1B 追蝶提示词不应再残留双灰火柴人素模描述');
  assert.equal(walkRightPrompt.includes('严禁照搬真照静态站姿'), true);
  assert.equal(walkRightPrompt.includes('上排1：') && walkRightPrompt.includes('下排4：'), true);

  assert.equal(walkLeftPrompt.includes('16:9横幅4列×2行均匀八格2D逐帧精灵表'), true);
  assert.equal(walkLeftPrompt.includes('朝左饱满圆润3/4立体轻跑追蝶'), true);
  assert.equal(walkLeftPrompt.includes('不直立站起'), true);
  assert.equal(walkLeftPrompt.includes('左侧脸与左耳背') && walkLeftPrompt.includes('左肩背与躯干左侧色块边界') && walkLeftPrompt.includes('前后腿毛色与短袜花纹') && walkLeftPrompt.includes('尾巴左侧花纹'), true);
  assert.equal(walkLeftPrompt.includes('明令禁止左右对称照搬右侧花纹'), true);
  assert.equal(walkLeftPrompt.includes('浅灰近身、深灰里侧'), false, '无素模 1B 左走提示词不应残留火柴人素模描述');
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

// ── 测试 3：头身比 UI 与 styleRefCat 锁定恢复、消歧参考图拼合、8 批次零毒丸路由、jump_leap 兼容与零镜像舞台回归 ──

test('头身比控件与 styleRefCat 协同、消歧参考图拼合（4 栏单排 1680 与 62% 材质裁切）、8 批次零毒丸路由与跳跃舞台零镜像', async () => {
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
      const list = Array.isArray(body.poses)
        ? body.poses.map((it) => ({ key: it.key, imageBase64: `${sampleDataUrl}#norm-${it.key}`, scaleApplied: 1 }))
        : Object.keys(body.frames || {}).map((k) => ({ key: k, imageBase64: `${sampleDataUrl}#norm-${k}`, scaleApplied: 1 }));
      return { ok: true, status: 200, async json() { return { ok: true, poses: list }; } };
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
      return { ok: true, status: 200, async json() { return { ok: true, inApplications: true, agents: [] }; } };
    }
    return { ok: true, status: 200, async json() { return { ok: true }; } };
  };

  const appMod = await import('./app.js');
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
  assert.equal(state.proportionId, 'balanced', '默认头身比必须为 balanced（灵动萌系）');
  assert.equal(propSeg.children.length, 3, '头身比分段控件应有 3 段');
  assert.deepEqual(propSeg.children.map((b) => b.textContent), ['Q版大头', '灵动萌系', '自然实猫']);
  const iconPaths = [];
  for (const btn of propSeg.children) {
    const svg = btn.querySelector('svg');
    assert.ok(svg, `头身比按钮 ${btn.textContent} 必须包含极简 SVG 剪影小图标`);
    assert.equal(svg.getAttribute('width'), '14');
    assert.equal(svg.getAttribute('height'), '14');
    const firstPath = svg.querySelector('path');
    assert.ok(firstPath?.getAttribute('d'), `头身比按钮 ${btn.textContent} 的 SVG 必须含矢量路径`);
    iconPaths.push(firstPath.getAttribute('d'));
  }
  assert.equal(new Set(iconPaths).size, 3, '3 档头身比 14px SVG 剪影小图标必须各自区分体型');
  assert.equal(propSeg.children[1].classList.contains('is-active'), true, '默认选中第 2 段 balanced（灵动萌系）');
  assert.equal(propNote.hidden, true);

  // 切换到 chibi（Q版大头），再勾选「大黑」作为画风参考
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
  assert.equal(propSeg.classList.contains('is-locked'), true, '勾选已有猫时 3 段头身比控件应置灰锁定');
  assert.equal(propSeg.children.every((b) => b.disabled === true), true, '勾选已有猫时 3 段按钮全部禁用');
  assert.equal(propNote.hidden, false);
  assert.equal(propNote.textContent, '随「大黑」比例', '轻态提示应显示「随「大黑」比例」');

  // 取消勾选已有猫后自动恢复之前选中的 chibi（Q版大头）档位
  doc.getElementById('btn-clear-style-ref').click();
  await new Promise((r) => setTimeout(r, 15));
  assert.equal(state.styleRefCat, null);
  assert.equal(propSeg.classList.contains('is-locked'), false);
  assert.equal(propSeg.children.every((b) => b.disabled === false), true);
  assert.equal(propNote.hidden, true);
  assert.equal(state.proportionId, 'chibi', '取消勾选已有猫后应自动恢复之前选中的 chibi 档位');
  assert.equal(propSeg.children[0].classList.contains('is-active'), true);

  // 切换到 natural（自然实猫）后勾选「团子」（同时验证当前桌面猫「大黑」排在列表首位），再通过点击画风胶囊解锁，亦自动恢复 natural
  propSeg.children[2].click();
  await new Promise((r) => setTimeout(r, 10));
  assert.equal(state.proportionId, 'natural');
  doc.getElementById('btn-style-ref-cat').click();
  const refOpts = doc.getElementById('style-ref-popover').querySelectorAll('.style-ref-opt');
  assert.equal(refOpts[0].dataset.refCatKey, 'dahei/dahei', '沿用当前下拉列表应将当前桌面陪伴猫置顶');
  const tuanziOpt = refOpts.find((b) => b.dataset.refCatKey === 'my-cats/tuanzi');
  assert.ok(tuanziOpt);
  tuanziOpt.click();
  await new Promise((r) => setTimeout(r, 15));
  assert.equal(propNote.textContent, '随「团子」比例');
  doc.getElementById('style-chips').children[1].click(); // 点击淡彩绘本解锁
  await new Promise((r) => setTimeout(r, 15));
  assert.equal(state.styleRefCat, null);
  assert.equal(state.proportionId, 'natural');
  assert.equal(propSeg.children[2].classList.contains('is-active'), true);

  // 切回默认 balanced 与 cartoon
  doc.getElementById('style-chips').children[0].click();
  propSeg.children[1].click();
  await new Promise((r) => setTimeout(r, 10));
  assert.equal(state.proportionId, 'balanced');

  // ── 2. composeReferencePngDataUrl 消歧拼合、语义栏位标签、4 栏 1680 单排与 62% 上部裁切校验 ──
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

  // (a) 第 1 批（未锁定）+ balanced（默认灵动萌系）：同样走消歧拼合 4 栏 1680×440（proportion-balanced.png + 画风材质参考[上部62%头像方卡] + 正面/特写真照），彻底避免全身示范花纹干扰
  const refBalancedB1 = await inspectRef(() => buildCurrentReferenceDataUrl(0, { singleMode: false }));
  assert.equal(refBalancedB1.cv.width, 1680, 'balanced 4 栏参考图必须扩展为水平单排 1680 宽度');
  assert.equal(refBalancedB1.cv.height, 440, 'balanced 4 栏参考图高度保持 440，严禁拼成 2×2');
  assert.deepEqual(refBalancedB1.texts, ['体型比例素模', '画风材质参考', '正面真照（正坐）', '面部特写']);
  assert.equal(refBalancedB1.draws.length, 4);
  assert.equal(refBalancedB1.draws[0].img.src, '/workshop/style-demos/proportion-balanced.png');
  assert.equal(refBalancedB1.draws[1].sy, 0);
  assert.equal(refBalancedB1.draws[1].sh, Math.round(256 * 0.62));
  assert.equal(refBalancedB1.draws[1].dw, refBalancedB1.draws[1].dh);

  // (b) 第 1 批（未锁定）+ chibi：4 栏水平单排 1680×440（proportion-chibi.png + 画风材质参考[上部62%方卡] + 2 张真照）
  propSeg.children[0].click(); // chibi
  await new Promise((r) => setTimeout(r, 15));
  const refChibiB1 = await inspectRef(() => buildCurrentReferenceDataUrl(0, { singleMode: false }));
  assert.equal(refChibiB1.cv.width, 1680, 'chibi 4 栏参考图必须扩展为水平单排 1680 宽度');
  assert.equal(refChibiB1.cv.height, 440, 'chibi 4 栏参考图高度保持 440，严禁拼成 2×2');
  assert.deepEqual(refChibiB1.texts, ['体型比例素模', '画风材质参考', '正面真照（正坐）', '面部特写']);
  assert.equal(refChibiB1.draws.length, 4);
  assert.equal(refChibiB1.draws[0].img.src, '/workshop/style-demos/proportion-chibi.png');
  assert.equal(refChibiB1.draws[1].sy, 0);
  assert.equal(refChibiB1.draws[1].sh, Math.round(256 * 0.62));
  assert.equal(refChibiB1.draws[1].dw, refChibiB1.draws[1].dh);

  // (c) 第 1 批（未锁定）+ natural：4 栏水平单排 1680×440（proportion-natural.png + 画风材质参考[上部62%方卡] + 2 张真照）
  propSeg.children[2].click(); // natural
  await new Promise((r) => setTimeout(r, 15));
  const refNaturalB1 = await inspectRef(() => buildCurrentReferenceDataUrl(0, { singleMode: false }));
  assert.equal(refNaturalB1.cv.width, 1680, '4 栏参考图必须扩展为水平单排 1680 宽度');
  assert.equal(refNaturalB1.cv.height, 440, '4 栏参考图高度保持 440，严禁拼成 2×2');
  assert.deepEqual(refNaturalB1.texts, ['体型比例素模', '画风材质参考', '正面真照（正坐）', '面部特写']);
  assert.equal(refNaturalB1.draws.length, 4);
  assert.equal(refNaturalB1.draws[0].img.src, '/workshop/style-demos/proportion-natural.png');
  const styleCropOp = refNaturalB1.draws[1];
  assert.equal(styleCropOp.sy, 0, '画风材质参考必须从顶部开始裁切');
  assert.equal(styleCropOp.sh, Math.round(256 * 0.62), '画风材质参考必须仅裁切上部约 62% 画面，不露腿长与全身比例');
  assert.equal(styleCropOp.dw, styleCropOp.dh, '画风材质参考必须裁切为方卡');

  // (d) 单图速成 + natural：同样启用消歧拼合（proportion-natural.png + 画风材质参考 + 真照）
  propSeg.children[2].click(); // natural
  await new Promise((r) => setTimeout(r, 15));
  const refNaturalSingle = await inspectRef(() => buildCurrentReferenceDataUrl(0, { singleMode: true }));
  assert.equal(refNaturalSingle.cv.width, 1680);
  assert.equal(refNaturalSingle.cv.height, 440);
  assert.deepEqual(refNaturalSingle.texts, ['体型比例素模', '画风材质参考', '正面真照（正坐）', '面部特写']);
  assert.equal(refNaturalSingle.draws[0].img.src, '/workshop/style-demos/proportion-natural.png');

  // (e) 勾选已有猫 styleRefCat 时，即使先前选了 chibi，也不插入素模栏，保持 3 栏「画风与比例示范」
  propSeg.children[0].click(); // chibi
  doc.getElementById('btn-style-ref-cat').click();
  doc.getElementById('style-ref-popover').querySelectorAll('.style-ref-opt')[0].click(); // 团子
  await new Promise((r) => setTimeout(r, 15));
  const refWithRefCat = await inspectRef(() => buildCurrentReferenceDataUrl(0, { singleMode: false }));
  assert.equal(refWithRefCat.cv.width, 1280);
  assert.deepEqual(refWithRefCat.texts, ['画风与比例示范', '正面真照（正坐）', '面部特写']);
  doc.getElementById('btn-clear-style-ref').click();
  await new Promise((r) => setTimeout(r, 10));

  // (f) 比例素模离线未就位（proportionImg=null）时，全部 3 档体型均可通过内置暖奶白几何素模兜底合成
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
  const cellImgs = {};
  for (const s of POSE_SLOTS) {
    const img = createSyntheticImage(192, 208);
    img._poseKey = s.key;
    cellImgs[s.key] = img;
    state.cells[s.index] = {
      dataUrl: `${sampleDataUrl}#cell-${s.key}`,
      img,
      bounds: { empty: false, sx: 0, sy: 0, sw: 192, sh: 208 },
    };
  }

  // 验证全部 8 批次的 pickLockedReferenceFrames(batchIndex) 与合成参考图零毒丸
  // 0: core-1（编辑锁定态）-> idle_open + closeup
  state.editingCat = { packId: 'my-cats', packName: '我的猫咪', variantId: 'tuanzi', name: '团子', isTemplate: false };
  assert.deepEqual(pickLockedReferenceFrames(0).map((f) => [f.key, f.label]), [['idle_open', '画风与正面基准']]);
  const lockedB0 = await inspectRef(() => buildCurrentReferenceDataUrl(0));
  assert.deepEqual(lockedB0.texts, ['画风与正面基准', '面部特写']);
  assert.equal(lockedB0.texts.includes('体型比例素模'), false, '锁定态绝不再放比例素模');
  state.editingCat = null;

  // 1: core-2 -> idle_open + read + closeup（禁 walk_* 与侧照）
  assert.deepEqual(
    pickLockedReferenceFrames(1).map((f) => [f.key, f.label]),
    [['idle_open', '画风与正面基准'], ['read', '体型与毛色参考']]
  );
  const lockedB1 = await inspectRef(() => buildCurrentReferenceDataUrl(1));
  assert.deepEqual(lockedB1.texts, ['画风与正面基准', '体型与毛色参考', '面部特写']);

  // 2: core-3 walk_right -> 纯净无火柴人素模双栏参考（idle_open + right 右侧真照，绝无 walk_left_* 或 left 照）
  assert.deepEqual(pickLockedReferenceFrames(2).map((f) => [f.key, f.label]), [['idle_open', '画风与正面基准']]);
  const lockedB2 = await inspectRef(() => buildCurrentReferenceDataUrl(2));
  assert.equal(lockedB2.cv.width, 860);
  assert.equal(lockedB2.cv.height, 440);
  assert.deepEqual(lockedB2.texts, ['画风与正面基准', '右侧身花纹依据']);
  assert.equal(lockedB2.draws[0].img._poseKey, 'idle_open');

  // 3: ext-yarn -> idle_open + read + closeup（严禁塞 walk_right_* 或 walk_left_*）
  assert.deepEqual(
    pickLockedReferenceFrames(3).map((f) => [f.key, f.label]),
    [['idle_open', '画风与正面基准'], ['read', '低头俯视参考']]
  );
  const lockedB3 = await inspectRef(() => buildCurrentReferenceDataUrl(3));
  assert.deepEqual(lockedB3.texts, ['画风与正面基准', '低头俯视参考', '面部特写']);

  // 4: ext-gaze-4 -> idle_open + tilt + closeup（禁 walk_*）
  assert.deepEqual(
    pickLockedReferenceFrames(4).map((f) => [f.key, f.label]),
    [['idle_open', '画风与正面基准'], ['tilt', '头部转向参考']]
  );
  const lockedB4 = await inspectRef(() => buildCurrentReferenceDataUrl(4));
  assert.deepEqual(lockedB4.texts, ['画风与正面基准', '头部转向参考', '面部特写']);

  // 5: ext-gaze-8 -> idle_open + gaze_up + closeup（禁 walk_*）
  assert.deepEqual(
    pickLockedReferenceFrames(5).map((f) => [f.key, f.label]),
    [['idle_open', '画风与正面基准'], ['gaze_up', '转头角度参考']]
  );
  const lockedB5 = await inspectRef(() => buildCurrentReferenceDataUrl(5));
  assert.deepEqual(lockedB5.texts, ['画风与正面基准', '转头角度参考', '面部特写']);

  // 6: ext-walk-left -> 严禁塞入任何未去色 walk_right_*；当已有 8 格右跑原画时自动提供 4×2 去色镜像轮廓，否则提供纯净无素模双栏参考
  const b6Frames = pickLockedReferenceFrames(6);
  assert.deepEqual(b6Frames.map((f) => [f.key, f.label]), [['idle_open', '画风与正面基准']]);
  assert.equal(b6Frames.some((f) => f.key.startsWith('walk_right')), false, 'ext-walk-left 严禁混入任何 walk_right_*');
  const lockedB6 = await inspectRef(() => buildCurrentReferenceDataUrl(6));
  assert.equal(lockedB6.cv.width, 1244);
  assert.equal(lockedB6.cv.height, 520);
  assert.deepEqual(lockedB6.texts, ['左跑八格姿态轮廓（已去色仅留对称姿态）', '画风与正面基准', '左侧身花纹依据']);
  const singleWalkLeftRef = await inspectRef(() => buildCurrentReferenceDataUrl(6, { cellKey: 'walk_left_2' }));
  assert.deepEqual(singleWalkLeftRef.texts, ['左跑单格姿态轮廓（已去色）', '画风与正面基准', '左侧身花纹依据']);

  // 7: ext-jump-full -> idle_open + jump + 优先匹配 right 侧照（无右侧照时回落 closeup）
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
  assert.deepEqual(jumpArcFallbackPhotos.map((p) => p.tag), ['closeup'], '无右侧照时 ext-jump-full 应平稳回落面部特写');
  assert.equal(
    selectLockedFramesForBatch(2, (k) => (k === 'walk_left_0' ? { img: true } : null)).length,
    0,
    '即使仅存在 walk_left_0，向右走批次也绝不能拿左侧步态充当锁定参考'
  );

  // 验证缺少 right / left 真照时批次引导区轻提示出现，补标后立即隐藏
  const photoHintEl = doc.getElementById('batch-photo-hint');
  doc.getElementById('batch-tabs').children[2].click(); // batch 2: walk_right
  assert.equal(photoHintEl.hidden, true, '已有 right 真照时不展示缺照提示');
  setRefPhotoTag(2, ''); // 取消 right 标签
  assert.equal(photoHintEl.hidden, false, '缺少 right 真照时引导区应轻提示补充右侧照');
  assert.equal(photoHintEl.textContent.includes('右侧'), true);
  setRefPhotoTag(2, 'right');
  assert.equal(photoHintEl.hidden, true, '补标 right 真照后提示立即收起');

  doc.getElementById('ext-batch-pills').children[3].click(); // batch 6: ext-walk-left
  assert.equal(photoHintEl.hidden, true);
  clearAllRefPhotos();
  assert.equal(photoHintEl.hidden, false, '缺少 left 真照时引导区应轻提示补充左侧照');
  assert.equal(photoHintEl.textContent.includes('左侧'), true);

  // ── 4. 旧猫包 jump_crouch / jump_leap / jump_right / jump_left 平滑兼容映射校验 ──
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
  assert.equal(legacyMapped.jump_rise, `${sampleDataUrl}#crouch`, '旧猫包 jump_crouch 应平滑映射到 jump_rise');
  assert.equal(legacyMapped.jump_apex, `${sampleDataUrl}#legacy-leap`, '旧猫包 jump_leap 必须自动兼容映射到 jump_apex');
  assert.equal(legacyMapped.jump_fall, `${sampleDataUrl}#legacy-left`, '旧猫包 jump_left 必须自动兼容映射到 jump_fall');
  assert.equal(legacyMapped.jump, `${sampleDataUrl}#hop`, '旧猫包缺少核心 jump 时可由 jump_hop 平滑兼容兜底');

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
  assert.equal(state.cells[POSE_INDEX_BY_KEY.jump_apex].dataUrl, `${sampleDataUrl}#old-leap`, '载入旧猫包时 jump_leap 应自动落入 jump_apex 槽位');
  mockCatPosesPayload = null;

  // ── 5. 工坊舞台跳跃：核心小跳独立触发无多余蓄力 + 4 段弧线大跳（起跳→滞空→扑落→落地）及玩毛线 cx - 10 兜底小球 ──
  const stageCv = doc.getElementById('live-cat-canvas');
  const stageCtx = stageCv.getContext('2d');
  state.bounceAt = 0;

  // (a) 仅核心 12 格（无 ext-jump-full、无 ext-yarn）
  doc.getElementById('btn-goto-create').click();
  for (let i = 0; i < 12; i++) {
    state.cells[i] = {
      dataUrl: `${sampleDataUrl}#core12-${POSE_SLOTS[i].key}`,
      img: createSyntheticImage(192, 208),
      bounds: { empty: false, sx: 0, sy: 0, sw: 192, sh: 208 },
    };
  }

  // 玩毛线未上传毛线帧时属于 A 类未上传回退：居中展示端坐原图轻呼吸，严禁绘制假黄毛线球
  state.previewMode = 'yarn';
  stageCtx._resetOps();
  renderStageFrame(stageCtx, 260, 176, 0);
  const yarnBallArc = stageCtx._ops.find((op) => op.type === 'arc' && op.r === 7);
  assert.equal(yarnBallArc, undefined, '未上传毛线帧时严禁绘制假柠檬黄毛线球');

  // 核心 12 格跳跃：小跳与左右大跳均使用核心 jump，全程禁止水平镜像（flip=false），并以 ±4°~6° 微倾角表达抛物线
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
  assert.equal(coreLeftLeap.flip, false, '核心 jump 向左跳严禁水平镜像');

  stageCtx._resetOps();
  renderStageFrame(stageCtx, 260, 176, 1363); // 向右大跳抛物线顶点
  const rightLeapDraw = stageCtx._ops.find((o) => o.type === 'drawImage');
  const rightDeg = (rightLeapDraw.rot * 180) / Math.PI;
  assert.ok(rightLeapDraw.scaleX > 0, '向右跳跃绘制 scaleX 必须为正（无镜像）');
  assert.ok(rightDeg >= 4 && rightDeg <= 6, `向右大跳顶点微倾角应在 +4°~+6° 之间，实测 ${rightDeg.toFixed(2)}°`);

  stageCtx._resetOps();
  renderStageFrame(stageCtx, 260, 176, 3463); // 向左大跳抛物线顶点
  const leftLeapDraw = stageCtx._ops.find((o) => o.type === 'drawImage');
  const leftDeg = (leftLeapDraw.rot * 180) / Math.PI;
  assert.ok(leftLeapDraw.scaleX > 0, '向左跳跃绘制 scaleX 必须为正（无镜像）');
  assert.ok(leftDeg <= -4 && leftDeg >= -6, `向左大跳顶点微倾角应在 -6°~-4° 之间，实测 ${leftDeg.toFixed(2)}°`);

  // (b) 填满 ext-jump-full 4 格（jump_rise / jump_apex / jump_fall / jump_land）：
  // 小跳仍独立触发核心 jump 且无多余蓄力蹲；大跳顺滑播放 4 段弧线（向左平滑镜像）
  for (const s of POSE_SLOTS.filter((p) => p.batch === 7)) {
    state.cells[s.index] = {
      dataUrl: `${sampleDataUrl}#ext-${s.key}`,
      img: createSyntheticImage(192, 208),
      bounds: { empty: false, sx: 0, sy: 0, sw: 192, sh: 208 },
    };
  }
  const extHopPrep = pickStageSprite(50, 0.05, 260);
  assert.equal(extHopPrep.key, 'idle_open', '小跳前摇应使用端坐微压弹性，不切静态蹲帧');
  const extHopAir = pickStageSprite(350, 0.35, 260);
  assert.equal(extHopAir.key, 'jump', '即使具备完整跳跃，小跳仍必须独立触发核心 jump');
  assert.equal(extHopAir.flip, false);

  const extLeapPrep = pickStageSprite(900, 0.90, 260);
  assert.equal(extLeapPrep.key, 'idle_open', '大跳起跳前摇不插入笨重静态蓄力帧');
  const extRise = pickStageSprite(1080, 1.08, 260);
  assert.equal(extRise.key, 'jump_rise');
  assert.equal(extRise.flip, false);

  const extApex = pickStageSprite(1363, 1.363, 260);
  assert.equal(extApex.key, 'jump_apex');
  assert.equal(extApex.flip, false);

  const extFall = pickStageSprite(1620, 1.62, 260);
  assert.equal(extFall.key, 'jump_fall');
  assert.equal(extFall.flip, false);

  const extLand = pickStageSprite(1840, 1.84, 260);
  assert.equal(extLand.key, 'jump_land');
  assert.equal(extLand.flip, false);

  const extLeftApex = pickStageSprite(3463, 3.463, 260);
  assert.equal(extLeftApex.key, 'jump_apex', '向左大跳弧顶使用 jump_apex 并平滑镜像');
  assert.equal(extLeftApex.flip, true);

  // ── 6. 步态崩塌检测（冻结 / 上下排未换脚 p02<0.05 / 正常交替）与速成单图极简预览回归 ──
  const makeLegPose = (legs) => createSyntheticImage(96, 104, ({ fillRect }) => {
    fillRect(20, 20, 56, 40, [90, 107, 92, 255]);
    for (const [lx, ly, lw, lh] of legs) fillRect(lx, ly, lw, lh, [90, 107, 92, 255]);
  });
  const legA = makeLegPose([[14, 60, 10, 40], [68, 60, 10, 40]]);
  const legB = makeLegPose([[34, 60, 10, 40], [48, 60, 10, 40]]);
  const legC = makeLegPose([[26, 60, 10, 40], [58, 60, 10, 40]]);
  const legD = makeLegPose([[40, 60, 10, 40], [52, 60, 10, 40]]);
  assert.equal(detectWalkGaitCollapse([legA, legA, legA, legA]).reason, 'frozen', '4 格完全相同应判为 frozen');
  assert.equal(detectWalkGaitCollapse([legA, legB, legA, legB]).reason, 'no_swap', '0 与 2 未换脚（A-B-A-B 瘸走）应判为 no_swap');
  assert.equal(detectWalkGaitCollapse([legA, legB, legC, legD]).collapsed, false, '4 格交替换脚应顺利通过');

  // 速成单图舞台预览：隐藏动作切换胶囊，仅极轻呼吸（scaleX===1、无压扁无歪头）
  doc.getElementById('btn-mode-single').click();
  state.singleCat = { dataUrl: sampleDataUrl, img: createSyntheticImage(192, 208), bounds: { empty: false, sx: 0, sy: 0, sw: 192, sh: 208 } };
  state.blinkUntil = 999999;
  stageCtx._resetOps();
  renderStageFrame(stageCtx, 260, 176, 500);
  const singleDraw = stageCtx._ops.find((o) => o.type === 'drawImage');
  assert.ok(singleDraw);
  assert.equal(singleDraw.rot, 0, '单图速成舞台预览严禁歪头旋转');
  assert.equal(doc.getElementById('stage-motion-bar').hidden, true, '单图速成模式下应隐藏多动作试播切换栏');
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
  assert.equal(
    selectLockedFramesForBatch(6, (k) => (k === 'walk_right_0' ? { img: true } : null)).length,
    0,
    '即使仅存在 walk_right_0，独立左走批次也绝不能拿右侧步态充当锁定参考'
  );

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
      normRound += 1;
      const r = normRound;
      const list = Array.isArray(body.poses)
        ? body.poses.map((it) => ({ key: it.key, imageBase64: `${sampleDataUrl}#norm-r${r}-${it.key}`, scaleApplied: 1 }))
        : Object.keys(body.frames || {}).map((k) => ({ key: k, imageBase64: `${sampleDataUrl}#norm-r${r}-${k}`, scaleApplied: 1 }));
      return { ok: true, status: 200, async json() { return { ok: true, poses: list }; } };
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

  // ── 1. 大黑卡片菜单常驻「恢复默认大黑」（即使 hasDahei === true） ──
  const galleryCards = doc.getElementById('gallery-list').querySelectorAll('.cat-card');
  const daheiCard = galleryCards.find((card) => card.querySelector('.cat-name')?.textContent === '大黑');
  assert.ok(daheiCard, '陈列馆应渲染内置大黑卡片');
  const daheiMenuBtn = daheiCard.querySelector('.cat-menu-btn');
  assert.ok(daheiMenuBtn, '即使大黑已存在，大黑卡片右上角也必须提供更多操作按钮 ⋯');
  apiCalls.length = 0;
  daheiMenuBtn.click({ stopPropagation() {} });
  assert.ok(state.menuEl, '点击大黑卡片 ⋯ 应弹出操作菜单');
  const restoreMenuItem = state.menuEl.querySelectorAll('.menu-item').find((b) => b.textContent === '恢复默认大黑');
  assert.ok(restoreMenuItem, '大黑卡片菜单必须常驻「恢复默认大黑」选项');
  await restoreMenuItem.onclick();
  await new Promise((r) => setTimeout(r, 20));
  assert.equal(apiCalls.some((c) => c.path === '/api/workshop/pack/restore-dahei' && c.method === 'POST'), true, '点击「恢复默认大黑」应调用 /api/workshop/pack/restore-dahei');

  // ── 2. rawDataUrl 跨多批归一化不覆写原图 + 清空槽位同步删除（replaceAllPoses: true） ──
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
  assert.equal(normCalls.length, 3, '连续上传 3 批应触发 3 次跨帧归一化');
  for (let i = 0; i < normCalls.length; i++) {
    assert.equal(
      normCalls[i].body.frames.idle_open,
      `${sampleDataUrl}#raw-sliced-idle_open`,
      `第 ${i + 1} 次归一化发送的 idle_open 必须始终是洁净原图 rawDataUrl，绝不能把上一轮归一化结果二次缩放`
    );
  }
  assert.equal(state.cells[0].rawDataUrl, `${sampleDataUrl}#raw-sliced-idle_open`, '槽位 rawDataUrl 严禁被归一化结果覆写');
  assert.equal(state.cells[0].dataUrl, `${sampleDataUrl}#norm-r3-idle_open`, '槽位显示用 dataUrl 应更新为最新归一化结果');

  // 选中 read（槽位 2）并点击清空，随后提交保存：验证 rawDataUrl 一并清空，且 commit-batches 携带 replaceAllPoses: true 与洁净原图
  doc.getElementById(`pose-cell-${POSE_INDEX_BY_KEY.read}`).click();
  await doc.getElementById('btn-cell-clear').onclick();
  assert.equal(state.cells[POSE_INDEX_BY_KEY.read].rawDataUrl, '');
  assert.equal(state.cells[POSE_INDEX_BY_KEY.read].dataUrl, '');

  doc.getElementById('inp-cat-name').value = '橘座';
  doc.getElementById('btn-commit-main').click();
  await new Promise((r) => setTimeout(r, 35));
  const batchCommit = apiCalls.filter((c) => c.path === '/api/workshop/commit-batches').pop();
  assert.ok(batchCommit, '多动作提交应调用 /api/workshop/commit-batches');
  assert.equal(batchCommit.body.replaceAllPoses, true, 'commitMainAction 必须携带 replaceAllPoses: true 以真正删除已清空槽位');
  assert.equal('read' in batchCommit.body.frames, false, '已清空的 read 槽位不得出现在提交 frames 中');
  assert.equal(batchCommit.body.frames.idle_open, `${sampleDataUrl}#raw-sliced-idle_open`, '最终保存也必须优先发送洁净原图 rawDataUrl');

  // ── 3. 单图速成猫点击「编辑」保留 single 纯净模式原地更新，手动点「动作精绘」仅填第 1 格 idle_open ──
  const refreshedCards = doc.getElementById('gallery-list').querySelectorAll('.cat-card');
  const mimiCard = refreshedCards.find((card) => card.querySelector('.cat-name')?.textContent === '咪咪');
  assert.ok(mimiCard, '陈列馆应存在单图速成猫「咪咪」');
  apiCalls.length = 0;
  mimiCard.querySelector('.refine-jump-btn').click({ stopPropagation() {} });
  await new Promise((r) => setTimeout(r, 30));

  assert.equal(state.createMode, 'single', '单图猫点击编辑必须默认进入 single 单图速成模式');
  assert.equal(state.singleCat.dataUrl, `${sampleDataUrl}#single-mimi-orig`, '单图猫原图应回显到 state.singleCat');
  assert.equal(state.cells.filter((c) => Boolean(c.img)).length, 0, '单图猫进入编辑时不应预填多动作网格');
  assert.equal(doc.getElementById('btn-commit-main').textContent, '保存修改', '单图猫编辑态主按钮文案应为「保存修改」');

  doc.getElementById('inp-cat-name').value = '咪咪改';
  doc.getElementById('btn-commit-main').click();
  await new Promise((r) => setTimeout(r, 30));
  const singleUpdateCall = apiCalls.find((c) => c.path === '/api/workshop/import-cat');
  assert.ok(singleUpdateCall, '单图猫原地保存应调用 /api/workshop/import-cat');
  assert.equal(singleUpdateCall.body.packId, 'my-cats');
  assert.equal(singleUpdateCall.body.packName, '我的猫咪');
  assert.equal(singleUpdateCall.body.variantId, 'mimi', '单图猫编辑保存必须携带原 variantId 实现原地更新，不新建重复猫');
  assert.equal(singleUpdateCall.body.name, '咪咪改');
  assert.equal(singleUpdateCall.body.imageBase64, `${sampleDataUrl}#single-mimi-orig`);

  // 再次点编辑「咪咪」，随后手动切换「动作精绘」标签升级为多动作猫：仅填 idle_open 第 1 格，其余 39 格保持为空
  const mimiCard2 = doc.getElementById('gallery-list').querySelectorAll('.cat-card').find((card) => card.querySelector('.cat-name')?.textContent === '咪咪');
  mimiCard2.querySelector('.refine-jump-btn').click({ stopPropagation() {} });
  await new Promise((r) => setTimeout(r, 30));
  assert.equal(state.createMode, 'single');
  doc.getElementById('btn-mode-batches').click();
  await new Promise((r) => setTimeout(r, 15));
  assert.equal(state.createMode, 'batches');
  assert.equal(state.cells[0].rawDataUrl, `${sampleDataUrl}#single-mimi-orig`, '手动切到动作精绘时第 1 格 idle_open 应自动填入单图猫原图');
  assert.equal(state.cells.filter((c) => Boolean(c.img)).length, 1, '严禁克隆填满 12 格，除 idle_open 外其余 39 格必须全部保持为空');

  // ── 4. 动作胶囊 .is-unfilled 与舞台未上传 A/B 类零废话对齐 + 仅传左走 ≥ 2 帧双向镜像 ──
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

  // 仅填 idle_open、idle_blink、tilt（故意放入 blink 与 tilt，验证未上传模式绝不拿它们凑数）
  putMockPose('idle_open');
  putMockPose('idle_blink');
  putMockPose('tilt');
  renderMotionPills();

  assert.equal(isPreviewModeUploaded('idle'), true);
  for (const mId of ['walk', 'run', 'read', 'yarn', 'gaze', 'jump', 'hold', 'wave', 'sleep']) {
    assert.equal(isPreviewModeUploaded(mId), false, `仅填端坐/眨眼/歪头时 ${mId} 应判定为未上传`);
  }

  const pillByMode = (mId) => doc.getElementById('stage-motion-bar').children.find((b) => b.getAttribute('data-mode') === mId);
  assert.equal(pillByMode('idle').classList.contains('is-unfilled'), false, '已满足的 idle 胶囊不应带 .is-unfilled');
  for (const mId of ['walk', 'run', 'read', 'yarn', 'gaze', 'jump', 'hold', 'wave', 'sleep']) {
    assert.equal(pillByMode(mId).classList.contains('is-unfilled'), true, `未上传动作胶囊 ${mId} 必须带 .is-unfilled`);
  }

  // A 类未上传（walk / run / yarn / gaze / read / sleep）：稳居中央 cx=130 展示 idle_open 轻呼吸，零平移、零假黄球、零睁眼 z Z、零借帧
  for (const classAMode of ['walk', 'run', 'yarn', 'gaze', 'read', 'sleep']) {
    state.previewMode = classAMode;
    for (const nowMs of [200, 680, 1250]) {
      const sp = pickStageSprite(nowMs, nowMs / 1000, 260);
      assert.equal(sp.key, 'idle_open', `未上传 ${classAMode} 时精灵必须严格锁定端坐原图 idle_open，严禁借帧凑数`);
      assert.equal(sp.flip, false);
      stageCtx._resetOps();
      renderStageFrame(stageCtx, 260, 176, nowMs);
      const catDraw = stageCtx._ops.find((o) => o.type === 'drawImage');
      assert.ok(catDraw);
      assert.equal(catDraw.tx, 130, `未上传 ${classAMode} 在 t=${nowMs}ms 时必须零水平平移（cx === 130）`);
      assert.equal(catDraw.rot, 0, `未上传 ${classAMode} 时严禁摇摆倾斜`);
      const fakeBall = stageCtx._ops.find((o) => o.type === 'arc' && o.r === 7);
      assert.equal(fakeBall, undefined, `未上传 ${classAMode} 时严禁绘制假黄毛线球`);
      const zText = stageCtx._ops.find((o) => o.type === 'fillText' && String(o.text).includes('z'));
      assert.equal(zText, undefined, `未上传 ${classAMode} 时严禁睁眼飘 z Z`);
    }
  }

  // B 类未上传（hold / wave / jump）：优雅回退（hold 平稳悬空 tilt=0，wave 端坐微呼吸不强压扁，jump 原地轻弹不横飞）
  state.previewMode = 'hold';
  stageCtx._resetOps();
  renderStageFrame(stageCtx, 260, 176, 520);
  const holdDraw = stageCtx._ops.find((o) => o.type === 'drawImage');
  assert.equal(holdDraw.tx, 130);
  assert.equal(holdDraw.rot, 0, '未上传 hold 回退必须平稳悬空无摇摆（tilt = 0）');

  state.previewMode = 'wave';
  stageCtx._resetOps();
  renderStageFrame(stageCtx, 260, 176, 1700); // 旧逻辑 blink 区间曾强压 scaleY*=0.975
  const waveDraw = stageCtx._ops.find((o) => o.type === 'drawImage');
  assert.equal(waveDraw.tx, 130);
  assert.equal(waveDraw.rot, 0);
  assert.ok(waveDraw.scaleY > 0.985, '未上传 wave 回退应仅保持端坐微呼吸，严禁强制压扁');

  state.previewMode = 'jump';
  for (const nowMs of [200, 1363, 3463]) {
    stageCtx._resetOps();
    renderStageFrame(stageCtx, 260, 176, nowMs);
    const jumpDraw = stageCtx._ops.find((o) => o.type === 'drawImage');
    assert.equal(jumpDraw.tx, 130, `未上传 jump 在 t=${nowMs}ms 必须原地端坐轻弹不横飞（cx === 130）`);
    assert.equal(jumpDraw.rot, 0);
  }

  // 仅上传 1 帧左走时 walk 仍属未上传；上传第 2 帧左走后 walk / run 胶囊立即点亮，且向右走自动镜像、向左走原向播放
  putMockPose('walk_left_0');
  renderMotionPills();
  assert.equal(isPreviewModeUploaded('walk'), false, '双侧步态均 < 2 帧时 walk 仍为未上传');
  assert.equal(pillByMode('walk').classList.contains('is-unfilled'), true);

  putMockPose('walk_left_1');
  renderMotionPills();
  assert.equal(isPreviewModeUploaded('walk'), true, '仅上传左走 ≥ 2 帧即可点亮 walk 胶囊');
  assert.equal(isPreviewModeUploaded('run'), true, '仅上传左走 ≥ 2 帧即可点亮 run 胶囊');
  assert.equal(pillByMode('walk').classList.contains('is-unfilled'), false);
  assert.equal(pillByMode('run').classList.contains('is-unfilled'), false);

  state.previewMode = 'walk';
  // t = 0.2s => Math.cos(0.2 * 1.2) > 0 => 向右移动，仅存在左走帧时应镜像播放（flip = true）
  const spRightFromLeft = pickStageSprite(200, 0.2, 260);
  assert.equal(spRightFromLeft.multiStep, true);
  assert.equal(spRightFromLeft.flip, true, '仅传左走 ≥ 2 帧时向右走必须水平镜像播放');
  assert.equal(spRightFromLeft.img._poseKey.startsWith('walk_left_'), true);

  // t = 2.5s => Math.cos(2.5 * 1.2) = Math.cos(3.0) < 0 => 向左移动，原向播放左走帧（flip = false）
  const spLeftDirect = pickStageSprite(2500, 2.5, 260);
  assert.equal(spLeftDirect.multiStep, true);
  assert.equal(spLeftDirect.flip, false, '仅传左走 ≥ 2 帧时向左走应直接原向播放');
  assert.equal(spLeftDirect.img._poseKey.startsWith('walk_left_'), true);

  stageCtx._resetOps();
  renderStageFrame(stageCtx, 260, 176, 800);
  const movingWalkDraw = stageCtx._ops.find((o) => o.type === 'drawImage');
  assert.notEqual(movingWalkDraw.tx, 130, '已满足左走 ≥ 2 帧后舞台 walk 应正常双向平移走动');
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
    assert.equal(acceptMatch[1], expectedAccept, `上传框 #${inputId} accept 属性必须覆盖 JPG/JFIF/HEIC/AVIF 与 image/*`);
    assert.equal(acceptMatch[1].includes('.jpg,.jpeg,.jfif') && acceptMatch[1].includes('image/*'), true);
  }

  // 空 MIME 或 application/octet-stream 下的常见及伪装图片后缀全面兼容
  assert.equal(SUPPORTED_IMAGE_EXT_RE.test('doubao_cat.jfif'), true);
  for (const ext of ['jpg', 'JPG', 'jpeg', 'JPEG', 'jfif', 'JFIF', 'png', 'webp', 'gif', 'bmp', 'avif', 'heic', 'heif']) {
    assert.equal(isSupportedImageFile({ name: `sample.${ext}`, type: '' }), true, `空 MIME 的 .${ext} 应识别为有效图片`);
    assert.equal(
      isSupportedImageFile({ name: `sample.${ext}`, type: 'application/octet-stream' }),
      true,
      `octet-stream 的 .${ext} 应识别为有效图片`
    );
  }
  assert.equal(isSupportedImageFile({ name: 'clipboard_blob', type: 'image/jpeg' }), true);
  assert.equal(isSupportedImageFile({ name: 'notes.txt', type: 'text/plain' }), false);
  assert.equal(isSupportedImageFile({ name: 'report.pdf', type: '' }), false);
  assert.equal(isSupportedImageFile(null), false);
  assert.equal(isSupportedImageFile({}), false);

  // 安装工坊离线 DOM/Canvas 环境，验证小体积 (< 1.8MB) JPG/空 MIME JPG/伪装后缀统一经 Canvas 导出 data:image/png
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
    assert.equal(smallJpgUrl.startsWith('data:image/png;base64,'), true, '小体积 JPG (< 1.8MB) 必须经 Canvas 统一转为 data:image/png');

    const emptyMimeJpgUrl = await readFileAsDataURL({
      name: 'WECHAT_DROP.JPG',
      type: '',
      size: 85_000,
      _rawDataUrl: 'data:octet-stream;base64,/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAAgGBgc=',
    });
    assert.equal(emptyMimeJpgUrl.startsWith('data:image/png;base64,'), true, '空 MIME 的 .JPG 必须经 Canvas 统一转为 data:image/png');

    const disguisedPngUrl = await readFileAsDataURL({
      name: 'disguised.png',
      type: 'image/png',
      size: 90_000,
      _rawDataUrl: 'data:image/png;base64,AAAA_NOT_REAL_PNG_HEADER',
    });
    assert.equal(disguisedPngUrl.startsWith('data:image/png;base64,iVBORw0KGgo'), true, '非标准 PNG 头伪装文件应走 Canvas 重编码为标准 PNG');

    const rawGifPayload = 'data:image/gif;base64,R0lGODlhAQABAIAAAP///wAAACH5BAEAAAAALAAAAAABAAEAAAICRAEAOw==';
    const smallGifUrl = await readFileAsDataURL({
      name: 'anim.gif',
      type: 'image/gif',
      size: 64_000,
      _rawDataUrl: rawGifPayload,
    });
    assert.equal(smallGifUrl, rawGifPayload, '小体积 GIF 应保留原始 GIF DataURL 不被压扁');

    const emptyMimeGifUrl = await readFileAsDataURL({
      name: 'empty_mime.gif',
      type: '',
      size: 32_000,
      _rawDataUrl: 'data:application/octet-stream;base64,R0lGODlhAQABAIAAAP///wAAACH5BAEAAAAALAAAAAABAAEAAAICRAEAOw==',
    });
    assert.equal(emptyMimeGifUrl, rawGifPayload, '空 MIME 的小体积 GIF 也应归一化 MIME 并保留原始动图');

    // 模拟 Chromium 无法解码 HEIC 的场景：readFileAsDataURL 应拒绝并给出清晰中文转码指引，而非把原始 HEIC 塞给后端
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

  // 验证剪贴板 items 兜底提取与拖入非图片文件时的中文提示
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
  assert.equal(toastEl.textContent.includes('请选择 PNG、JPG、WebP 或 GIF 等常见图片文件'), true, '拖入非图片文件必须弹出清晰中文提示');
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
  assert.equal(html.includes('覆盖替换程序即可，本地猫咪与设置不会丢失'), true, '更新横幅需包含覆盖升级安心提示');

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

  // 1) 发现未忽略新版本：导航小圆点与设置页横幅同时亮起
  assert.equal(navDot.hidden, false, '有未忽略新版时顶部设置小圆点应亮起');
  assert.equal(banner.hidden, false, '有未忽略新版时设置页更新横幅应显示');
  assert.equal(bannerTitle.textContent, '发现新版本 v2.1.0');
  assert.equal(bannerNotes.hidden, false);
  assert.equal(bannerNotes.textContent, '新增纯 Go 原生新版本检测与双端托盘同步');
  assert.equal(verLbl.textContent, '当前 v2.0.0');
  assert.equal(statusLbl.textContent, '发现新版本 v2.1.0');

  // 2) 点击「前往下载新版」触发 POST /api/update/open
  await dlBtn.onclick();
  assert.equal(calls.some((c) => c.url.endsWith('/api/update/open') && c.method === 'POST'), true);
  assert.equal(toastEl.textContent.includes('已在浏览器打开新版下载页面'), true);

  // 3) 点击「暂不提醒」触发 POST /api/update/dismiss，横幅与导航圆点立即收起
  await dismissBtn.onclick();
  const dismissCall = calls.find((c) => c.url.endsWith('/api/update/dismiss') && c.method === 'POST');
  assert.ok(dismissCall, '应调用 POST /api/update/dismiss');
  assert.equal(dismissCall.body?.version, '2.1.0');
  assert.equal(navDot.hidden, true, '忽略后导航圆点应隐藏');
  assert.equal(banner.hidden, true, '忽略后更新横幅应隐藏');
  assert.equal(statusLbl.textContent, '发现新版本 v2.1.0（已忽略提醒）');

  // 4) 点击「检查更新」期间按钮防连点显示「检查中…」，返回已是最新版本后更新文案
  blockNextCheck = true;
  const checkPromise = checkBtn.onclick();
  await Promise.resolve();
  assert.equal(checkBtn.disabled, true, '检查更新请求进行中按钮应禁用防连点');
  assert.equal(checkBtn.textContent, '检查中…');
  assert.equal(statusLbl.textContent, '检查中…');
  blockNextCheck = false;
  releaseInFlight();
  await checkPromise;

  assert.equal(checkBtn.disabled, false);
  assert.equal(checkBtn.textContent, '检查更新');
  assert.equal(statusLbl.textContent, '已是最新版本');

  // 5) 手动检查返回 no_release 与 error 时明确展示中文状态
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

  // 6) 已缓存新版时若手动检查返回带 error 的 available，横幅与圆点必须继续保留并显示附带错误说明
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
  assert.equal(banner.hidden, false, '已有缓存新版时暂态错误不应抹除更新横幅');
  assert.equal(navDot.hidden, false, '已有缓存新版时暂态错误不应抹除导航圆点');
  assert.equal(statusLbl.textContent.includes('发现新版本 v2.1.0'), true);
  assert.equal(statusLbl.textContent.includes('检查过于频繁'), true);

  // 7) 下载 .zip 直链时轻提示准确反馈“已开始在浏览器下载新版压缩包”，若后台打开失败则走 window.open 兜底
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
