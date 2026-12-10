// MeowPet 2.0 猫咪工坊离线回归测试：零紫色与瘦身门禁、11 套内置画风实时示范与参考图联动、短行分层零白边/零反噬/零水印提示词体系、无白卡横排参考图合成、跨批与老猫角色锁定、舞台渲染与全自动静默统一大小

import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import {
  MAX_REF_PHOTOS,
  PHOTO_TAG_OPTIONS,
  STYLE_PRESETS,
  getStylePreset,
  CHROMA_BG_RULE,
  BATCH_META,
  POSE_SLOTS,
  PREVIEW_MODES,
  wantsOutlineBorder,
  resolveStyleText,
  cleanTraitText,
  selectReferencePhotosForBatch,
  composeReferencePngDataUrl,
  buildBatchPrompt,
  buildSingleCellPrompt,
  buildSinglePosePrompt,
  buildSingleCatPrompt,
  sampleDominantCatColor,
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
    roundRect(x, y, w, h, r) { ops.push({ type: 'roundRect', x, y, w, h, r }); },
    arc(x, y, r) { curTransform._lastArc = { x, y, r }; },
    ellipse(x, y, rx, ry) { ops.push({ type: 'ellipse', x, y, rx, ry }); },
    fill() {
      ops.push({
        type: 'fill',
        tx: curTransform.tx,
        ty: curTransform.ty,
        sx: curTransform.sx,
        sy: curTransform.sy,
        fillStyle: curTransform.fillStyle,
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

// ── 测试 1：零紫色门禁、全库零旧词残留、长度上限对齐、无多余控件与 5 扩展胶囊 32 格契约 ──

test('工坊零紫色门禁、全库零旧词残留、画风速览结构、输入上限一致性与 5 平铺扩展胶囊 32 格规格', () => {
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
      assert.equal(content.includes(bad), false, `工坊源码 ${name} 不应残留已裁撤标识: "${bad}"`);
    }
  }

  // 全库源码零残留旧版标签词与旧画风文案校验，并确认首个标签定义为 { id: 'front', label: '正面', short: '正' }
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

  // 画风速览条节点与样式门禁校验
  for (const requiredId of [
    'style-preview-strip', 'img-style-demo', 'style-demo-name', 'style-demo-tag', 'style-demo-desc',
    'btn-style-ref-cat', 'lbl-style-ref-cat', 'btn-clear-style-ref',
    'poses-norm-note', 'btn-cell-replace', 'btn-cell-paste', 'btn-cell-copy-prompt', 'btn-cell-clear',
  ]) {
    assert.equal(html.includes(`id="${requiredId}"`), true, `index.html 缺少节点 #${requiredId}`);
  }
  assert.equal(css.includes('.style-demo-img.is-pixel'), true, 'styles.css 必须支持像素风 image-rendering: pixelated');
  assert.equal(css.includes('image-rendering: pixelated'), true);

  // 长度上限与文本框行数一致性门禁（index.html 与 prompt-kit.js 完全对齐）
  assert.equal(/<input[^>]*id="inp-custom-style"[^>]*\bmaxlength="36"/i.test(html), true, '#inp-custom-style maxlength 必须为 36');
  assert.equal(/<input[^>]*id="inp-cat-traits"[^>]*\bmaxlength="60"/i.test(html), true, '#inp-cat-traits maxlength 必须为 60');
  assert.equal(/<textarea[^>]*id="txt-batch-prompt"[^>]*\brows="6"/i.test(html), true, '#txt-batch-prompt rows 必须为 6');
  assert.equal(/<textarea[^>]*id="txt-single-prompt"[^>]*\brows="4"/i.test(html), true, '#txt-single-prompt rows 必须为 4');

  const over36Custom = '一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五六EXTRA999';
  const resolvedCustom = resolveStyleText('custom', over36Custom);
  assert.equal(resolvedCustom.includes('EXTRA999'), false, 'resolveStyleText 必须按 36 字上限截断');
  assert.equal(resolvedCustom.startsWith(over36Custom.slice(0, 36)), true, 'resolveStyleText 应完整保留前 36 字');

  const over60Traits = '一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十TAIL888';
  const cleanedTraits = cleanTraitText(over60Traits);
  assert.equal(cleanedTraits.length, 60, 'cleanTraitText 必须按 60 字上限截断');
  assert.equal(cleanedTraits.includes('TAIL888'), false);

  assert.equal(appJs.includes('0.46'), false, 'app.js 必须彻底移除玩毛线旧版 0.46 硬切节拍');
  assert.equal(appJs.includes('Math.floor(t * 3.6) % 3'), false, 'app.js 必须彻底移除招手旧版瞬移硬切');

  if (readme) {
    assert.equal(readme.includes('cli/meow-mcp.mjs'), false);
    assert.equal(readme.includes('cli/install.mjs'), false);
    assert.equal(readme.includes('cli/meow-hook.mjs'), false);
    assert.equal(readme.includes('scripts/install.sh'), false);
  }

  assert.equal(/<input[^>]*id="inp-ref-photo"[^>]*\bmultiple\b/i.test(html), true, '#inp-ref-photo 必须支持 multiple 多图选择');

  assert.equal(html.includes('id="ext-batch-bar"'), true);
  assert.equal(html.includes('>扩展动作<'), true);
  assert.equal(html.includes('id="ext-batch-pills"'), true);
  assert.equal(/<details[^>]*ext-batch/i.test(html), false);
  assert.equal(/<details[^>]*ext-poses/i.test(html), false);

  assert.equal(BATCH_META.length, 8);
  assert.equal(POSE_SLOTS.length, 32);
  assert.deepEqual(BATCH_META.filter((b) => b.isCore).map((b) => b.subtitle), ['静态陪伴', '互动反馈', '走路步态']);
  assert.deepEqual(
    BATCH_META.filter((b) => !b.isCore).map((b) => ({ id: b.id, index: b.index, pill: b.shortPill, keys: b.keys })),
    [
      { id: 'ext-yarn', index: 3, pill: '玩毛线', keys: ['yarn_0', 'yarn_1', 'yarn_2', 'yarn_3'] },
      { id: 'ext-gaze-4', index: 4, pill: '跟鼠标 4 向', keys: ['gaze_up', 'gaze_right', 'gaze_down', 'gaze_left'] },
      { id: 'ext-gaze-8', index: 5, pill: '跟鼠标 8 向', keys: ['gaze_ur', 'gaze_dr', 'gaze_dl', 'gaze_ul'] },
      { id: 'ext-walk-left', index: 6, pill: '独立左走', keys: ['walk_left_0', 'walk_left_1', 'walk_left_2', 'walk_left_3'] },
      { id: 'ext-jump-full', index: 7, pill: '完整跳跃', keys: ['jump_crouch', 'jump_hop', 'jump_leap', 'jump_land'] },
    ]
  );

  // 零紫色门禁：CSS / HTML / app.js 严禁任何紫色或 #FF00FF
  const purpleRe = /#ff00ff|#8b5cf6|#a855f7|#7c3aed|#6366f1|#9333ea|#c026d3|#d946ef|\bpurple\b|\bviolet\b|\bmagenta\b|\bindigo\b/i;
  assert.equal(purpleRe.test(css), false, 'workshop/styles.css 严禁包含任何紫色或 #FF00FF');
  assert.equal(purpleRe.test(html), false, 'workshop/index.html 严禁包含任何紫色或 #FF00FF');
  assert.equal(purpleRe.test(appJs), false, 'workshop/app.js 严禁包含任何紫色或 #FF00FF');
  assert.equal(promptJs.includes('#FF00FF'), true, 'prompt-kit.js 必须包含给生图模型的 #FF00FF 纯品红色键指令');

  for (const token of ['--l-bg', '--d-bg', '--l-accent: #5A6B5C', '--d-accent: #9EB5A1', 'data-palette="clay"', 'data-palette="slate"', 'data-palette="pebble"', 'data-theme="dark"', 'data-theme="light"']) {
    assert.equal(css.includes(token), true, `styles.css 缺少亮暗双模或莫兰迪配色定义: ${token}`);
  }
});

// ── 测试 2：11 套内置画风 + 自定义词、兼容映射、默认无白边门禁、零违禁词与参考图 1 对 1 文本映射门禁 ──

test('11 套内置画风 + 自定义词、dahei 兼容映射、默认无白边、零矛盾/零反噬/零水印与参考图 1 对 1 同步', () => {
  assert.equal(CHROMA_BG_RULE.includes('#FF00FF'), true);
  assert.equal(CHROMA_BG_RULE.includes('纯平纯品红背景'), true);
  assert.equal(CHROMA_BG_RULE.includes('无渐变'), true);
  assert.equal(CHROMA_BG_RULE.includes('无阴影与反光'), true);
  assert.equal(CHROMA_BG_RULE.includes('无白色外描边'), true);
  assert.equal(CHROMA_BG_RULE.includes('纯背景与角色干净分离'), true);
  assert.equal(CHROMA_BG_RULE.includes('地面'), false);

  // 1. 11 套内置预设 + 1 项自定义词规格（6×2 布局）与 getStylePreset 兼容校验
  assert.equal(STYLE_PRESETS.length, 12);
  assert.deepEqual(
    STYLE_PRESETS.map((s) => ({ id: s.id, label: s.label })),
    [
      { id: 'cartoon', label: 'Q萌卡通' },
      { id: 'watercolor', label: '暖系水彩' },
      { id: 'felt', label: '软萌毛毡' },
      { id: 'pixel', label: '复古像素' },
      { id: 'realistic', label: '写实手绘' },
      { id: 'anime', label: '日系动画' },
      { id: 'crayon', label: '童趣蜡笔' },
      { id: 'papercut', label: '剪纸拼贴' },
      { id: 'ink', label: '国风水墨' },
      { id: 'clay', label: '软陶黏土' },
      { id: 'doodle', label: '手账简笔' },
      { id: 'custom', label: '自定义词' },
    ]
  );

  assert.equal(getStylePreset().id, 'cartoon');
  assert.equal(getStylePreset('cartoon').id, 'cartoon');
  assert.equal(getStylePreset('dahei').id, 'cartoon', '旧标识 dahei 必须平滑映射到 cartoon');
  assert.equal(getStylePreset('unknown-style').id, 'cartoon', '未知标识必须平滑兜底到 cartoon');
  assert.equal(resolveStyleText('dahei'), STYLE_PRESETS[0].shortStyle);
  assert.equal(wantsOutlineBorder('dahei', '贴纸白边'), false);
  assert.equal(buildSinglePosePrompt(), buildSinglePosePrompt({ styleId: 'dahei' }));

  const builtInPresets = STYLE_PRESETS.filter((s) => s.id !== 'custom');
  assert.equal(builtInPresets.length, 11);
  const styleDemosDir = path.join(WORKSHOP_DIR, 'style-demos');
  const hasStyleDemosDir = fs.existsSync(styleDemosDir);

  for (const preset of builtInPresets) {
    assert.equal(preset.demoUrl, `/workshop/style-demos/${preset.id}.png`, `内置画风 ${preset.id} demoUrl 必须指向对应示范图`);
    if (hasStyleDemosDir) {
      assert.equal(fs.existsSync(path.join(styleDemosDir, `${preset.id}.png`)), true, `仓库缺少画风示范图 style-demos/${preset.id}.png`);
    }
    assert.ok(preset.tag && preset.desc && preset.shortStyle, `内置画风 ${preset.id} 字段必须完整`);
    assert.equal(preset.shortStyle.includes('贴纸'), false, `内置预设 ${preset.id} 严禁含「贴纸」`);
    assert.equal(wantsOutlineBorder(preset.id, '贴纸白边'), false, `非 custom 预设 ${preset.id} 即使残留 customStyle 也必须返回 false`);
  }
  assert.equal(getStylePreset('custom').demoUrl, '/workshop/style-demos/cartoon.png');

  assert.equal(resolveStyleText('custom', '').includes('贴纸'), false);
  assert.equal(resolveStyleText('custom', ''), STYLE_PRESETS[0].shortStyle, '空自定义词应兜底为 cartoon');
  const plainCustomText = resolveStyleText('custom', '吉卜力动画水墨淡彩风');
  assert.equal(plainCustomText, '吉卜力动画水墨淡彩风（2D独立角色立绘，外轮廓清晰闭合）');
  assert.equal(plainCustomText.includes('贴纸'), false);
  assert.equal(plainCustomText.includes('扁平'), false, '自定义词不应强塞 2D 扁平');
  assert.equal(wantsOutlineBorder('custom', '吉卜力动画水墨淡彩风'), false);

  for (const styleCase of [
    ...builtInPresets.map((p) => ({ styleId: p.id, customStyle: '' })),
    { styleId: 'dahei', customStyle: '' },
    { styleId: 'custom', customStyle: '吉卜力动画水墨淡彩风' },
    { styleId: 'cartoon', customStyle: '', styleRefCat: { key: 'my-cats/tuanzi', packId: 'my-cats', variantId: 'tuanzi', name: '团子', thumbUrl: '/local-packs/my-cats/thumbs/tuanzi.png' } },
  ]) {
    for (const p of [
      buildBatchPrompt({ batchIndex: 0, ...styleCase }),
      buildSinglePosePrompt({ ...styleCase }),
      buildSingleCellPrompt({ cellIndex: 0, ...styleCase }),
    ]) {
      const lines = p.split('\n');
      assert.ok(lines.length >= 5, '必须采用短行换行分层结构');
      assert.equal(lines[0].startsWith('画幅：'), true, '第 1 行必须前置画幅与背景');
      assert.equal(lines[0].includes('#FF00FF') && lines[0].includes('纯平品红背景'), true, '第 1 行必须包含 #FF00FF 纯平品红背景');
      assert.equal(lines[1].startsWith('参考：'), true, '第 2 行必须为参考映射');
      assert.equal(lines[2].startsWith('画风：'), true, '第 3 行必须为画风与描边门禁');
      assert.equal(p.includes('严禁白色外描边'), true, '默认分支必须包含「严禁白色外描边」');
      assert.equal(p.includes('贴纸'), false, '默认分支全篇严禁出现「贴纸」二字防止反噬');
    }
  }

  // 2. 自定义要求白边条件放行门禁
  for (const borderCustom of ['Q版贴纸白边', '柔和白色描边模切', 'cute die-cut sticker', 'white outline']) {
    assert.equal(wantsOutlineBorder('custom', borderCustom), true, `自定义词 "${borderCustom}" 应识别为需要外描边`);
    for (const p of [
      buildBatchPrompt({ batchIndex: 0, styleId: 'custom', customStyle: borderCustom }),
      buildSinglePosePrompt({ styleId: 'custom', customStyle: borderCustom }),
      buildSingleCellPrompt({ cellIndex: 4, styleId: 'custom', customStyle: borderCustom }),
    ]) {
      assert.equal(p.includes('严禁白色外描边'), false, '主动要求白边时必须自动撤除禁白边词');
      assert.equal(p.includes('外白边'), false, '主动要求白边时必须自动撤除禁外白边词');
      assert.equal(p.includes('按自定义要求保留均匀外描边，描边外直接接触纯平品红背景，无投影、无卡片框'), true);
    }
  }

  // 3. 零矛盾 / 零反噬 / 零水印 / 零猫名污染 / 单格零「四格」门禁（覆盖全部 11 套内置画风）
  const forbiddenPromptTokens = [
    '地面', '贴地', '着地', '蹬地', '撑地',
    '白袜',
    '【', '】', '「', '」', '①', '②', '③', '④', '！', '!',
    '招财', '镜像', '瘸腿', '衣架', '夹子', '人手', '手指', '手掌', '手臂', '绳子',
    '红色', '浅灰绿', '浅雾蓝',
    '奥利奥',
  ];
  const photoCombos = [
    [],
    [{ tag: '' }],
    [{ tag: 'front' }],
    [{ tag: 'closeup' }],
    [{ tag: 'right' }],
    [{ tag: 'left' }],
    [{ tag: 'front' }, { tag: 'closeup' }],
    [{ tag: '' }, { tag: '' }],
  ];

  const assertCleanPrompt = (promptText, label) => {
    for (const bad of forbiddenPromptTokens) {
      assert.equal(promptText.includes(bad), false, `${label} 严禁出现违禁词/字符 "${bad}":\n${promptText}`);
    }
  };

  for (const preset of builtInPresets) {
    assertCleanPrompt(
      buildSinglePosePrompt({ catName: '奥利奥', styleId: preset.id, refPhotos: [{ tag: 'front' }] }),
      `单图速成 (${preset.id})`
    );
    assertCleanPrompt(
      buildBatchPrompt({ batchIndex: 0, catName: '奥利奥', styleId: preset.id, refPhotos: [{ tag: 'front' }, { tag: 'closeup' }] }),
      `四格批次 (${preset.id})`
    );
    assertCleanPrompt(
      buildSingleCellPrompt({ cellIndex: 6, catName: '奥利奥', styleId: preset.id, hasLockedRef: true }),
      `单格重画 (${preset.id})`
    );
  }

  for (const refPhotos of photoCombos) {
    assertCleanPrompt(
      buildSinglePosePrompt({ catName: '奥利奥', styleId: 'cartoon', refPhotos }),
      `单图速成 (photos=${refPhotos.length})`
    );
    assertCleanPrompt(
      buildSingleCatPrompt({ catName: '奥利奥', styleId: 'felt', refPhotos }),
      `单图别名 (photos=${refPhotos.length})`
    );
    for (let b = 0; b < BATCH_META.length; b++) {
      for (const hasLockedRef of [false, true]) {
        const bp = buildBatchPrompt({
          batchIndex: b,
          catName: '奥利奥',
          styleId: builtInPresets[b % builtInPresets.length].id,
          hasLockedRef,
          isEditingLocked: hasLockedRef && b === 0,
          refPhotos,
        });
        assertCleanPrompt(bp, `第 ${b + 1} 批 (locked=${hasLockedRef}, photos=${refPhotos.length})`);
      }
    }
  }

  for (let c = 0; c < POSE_SLOTS.length; c++) {
    for (const hasLockedRef of [false, true, null]) {
      const cp = buildSingleCellPrompt({
        cellIndex: c,
        catName: '奥利奥',
        styleId: builtInPresets[c % builtInPresets.length].id,
        hasLockedRef,
        refPhotos: [{ tag: 'front' }, { tag: 'closeup' }],
      });
      assertCleanPrompt(cp, `单格 ${c} (${POSE_SLOTS[c].key}, locked=${hasLockedRef})`);
      assert.equal(cp.includes('四格'), false, `单格重画 ${c} (${POSE_SLOTS[c].key}) 严禁出现「四格」诱发四宫格误出图:\n${cp}`);
    }
  }

  const traitPrompt = buildBatchPrompt({ batchIndex: 0, traits: '左脸黑斑 右前爪白袜 绿眼' });
  assert.equal(traitPrompt.includes('特征：左脸黑斑，右前爪白袜，绿眼（按此保留真实不对称斑块与眼色，勿画成对称通用猫）。'), true);

  for (const gk of ['gaze_up', 'gaze_right', 'gaze_down', 'gaze_left', 'gaze_ur', 'gaze_dr', 'gaze_dl', 'gaze_ul']) {
    const slot = POSE_SLOTS.find((s) => s.key === gk);
    for (const part of ['45°', '鼻尖', '下巴', '脸颊', '双瞳']) {
      assert.equal(slot.desc.includes(part), true, `${gk} 缺少具象部位词: ${part}`);
      assert.equal(slot.singleDesc.includes(part), true, `${gk} singleDesc 缺少具象部位词: ${part}`);
    }
    assert.equal(buildSingleCellPrompt({ cellIndex: slot.index }).includes('左右以看图人画面为准'), true);
  }
  const yarnBatch = buildBatchPrompt({ batchIndex: 3, hasLockedRef: true });
  assert.equal(yarnBatch.includes('柠檬黄小毛线球'), true);
  assert.equal(yarnBatch.includes('左前身前'), false, '玩毛线提示词不应出现语病“左前身前”');
  assert.ok(yarnBatch.indexOf('柠檬黄小毛线球') < yarnBatch.indexOf('左上：'), '玩毛线应将朝向与毛线球前置到动作标题行');
  for (const step of ['微抬左前爪悬在球上方盯球', '左前爪轻按球顶', '左前爪轻拨微推半个球身', '左前爪轻勾回原位']) {
    assert.equal(yarnBatch.includes(step), true, `玩毛线缺少阶段: ${step}`);
  }
  const walkRightBatch = buildBatchPrompt({ batchIndex: 2, hasLockedRef: true });
  assert.ok(walkRightBatch.indexOf('纯正侧面朝右') < walkRightBatch.indexOf('左上：'), '走路步态应将朝向前置到动作标题行');
  const batch2 = buildBatchPrompt({ batchIndex: 1, hasLockedRef: true });
  assert.equal(batch2.includes('温柔笑眼'), true);
  assert.equal(batch2.includes('爪不过头顶'), true);
  assert.equal(batch2.includes('自然失重悬空垂挂'), true);
  assert.equal(batch2.includes('左下悬空格画面仅画单只小猫，不出现手部或任何悬吊外物'), true);

  // 4. 参考图与提示词 1 对 1 文本映射门禁
  const singleWithUntagged = buildSinglePosePrompt({ hasPhoto: true });
  assert.equal(singleWithUntagged.includes('左图仅参考画风'), true);
  assert.equal(singleWithUntagged.includes('勿照搬左图毛色'), true);
  assert.equal(singleWithUntagged.includes('右图猫咪真照'), true);
  assert.equal(singleWithUntagged.includes('毛色斑块、眼色与四爪毛色细节'), true);

  const singleWithCloseup = buildSinglePosePrompt({ refPhotos: [{ tag: 'closeup' }] });
  const closeupRefLine = singleWithCloseup.split('\n')[1];
  assert.equal(closeupRefLine.includes('左图仅参考画风'), true);
  assert.equal(closeupRefLine.includes('勿照搬左图毛色'), true);
  assert.equal(closeupRefLine.includes('右图面部特写真照'), true);
  assert.equal(closeupRefLine.includes('眼色与面部毛色斑块细节'), true);
  assert.equal(closeupRefLine.includes('四爪'), false, '仅面部特写真照参考行不应要求从真照还原四爪');

  const b1TwoUntagged = buildBatchPrompt({ batchIndex: 0, refPhotos: [{ tag: '' }, { tag: '' }] });
  assert.equal(b1TwoUntagged.includes('左图仅参考画风与头身比（勿照搬左图毛色）'), true);
  assert.equal(b1TwoUntagged.includes('综合中图猫咪真照与右图猫咪真照还原猫咪'), true);

  const b1FrontCloseup = buildBatchPrompt({ batchIndex: 0, refPhotos: [{ tag: 'front' }, { tag: 'closeup' }, { tag: 'right' }, { tag: 'left' }] });
  assert.equal(b1FrontCloseup.includes('综合中图正面真照与右图面部特写真照还原猫咪'), true);

  const lockedNoSupp = buildBatchPrompt({ batchIndex: 2, hasLockedRef: true, refPhotos: [] });
  assert.equal(lockedNoSupp.includes('严格锁定参考图中同一只2D猫咪的画风、头身比、毛色与花纹'), true);

  const lockedUntaggedPhoto = buildBatchPrompt({ batchIndex: 1, hasLockedRef: true, hasPhoto: true, refPhotos: [{ tag: '' }] });
  assert.equal(lockedUntaggedPhoto.includes('严格锁定参考图中同一只2D猫咪的画风、头身比、毛色与花纹'), true);
  assert.equal(lockedUntaggedPhoto.includes('最右图'), false);

  const lockedRightSupp = buildBatchPrompt({ batchIndex: 2, hasLockedRef: true, refPhotos: [{ tag: 'right' }] });
  assert.equal(lockedRightSupp.includes('参考图左侧2D成品锁定画风与头身比，仅参考最右图右侧真照补充对应角度毛色斑块、眼色与四爪毛色细节（保持2D画风不写实）'), true);

  const cellBatch2Unlocked = buildSingleCellPrompt({ cellIndex: 4, hasLockedRef: false });
  assert.equal(cellBatch2Unlocked.includes('严格锁定参考图中同一只2D猫咪'), false);
  assert.equal(cellBatch2Unlocked.includes('仅参考附图的Q萌头身比与全身留白'), true);

  const cellBatch1Locked = buildSingleCellPrompt({ cellIndex: 0, hasLockedRef: true });
  assert.equal(cellBatch1Locked.includes('严格锁定参考图中同一只2D猫咪'), true);

  const editOldCatBatch1 = buildBatchPrompt({ batchIndex: 0, hasLockedRef: true, isEditingLocked: true });
  assert.equal(editOldCatBatch1.includes('严格锁定参考图中同一只2D猫咪'), true);

  const newCatBatch1EvenWithCells = buildBatchPrompt({ batchIndex: 0, hasLockedRef: true, isEditingLocked: false });
  assert.equal(newCatBatch1EvenWithCells.includes('严格锁定参考图中同一只2D猫咪'), false);
});

// ── 测试 3：多画风速览联动、空舞台大黑原地换风、贴入成图自动切回用户猫、参考图随画风切换与全流程集成回归 ──

test('多画风速览条、空舞台大黑实时换风、参考图按画风拼合、跨批锁定与全自动静默统一大小', async () => {
  const html = readWorkshopFile('index.html');
  const doc = installWorkshopDomFromHtml(html);

  const apiCalls = [];
  const sampleDataUrl = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/iZk9HQAAAABJRU5ErkJggg==';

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
    YARN_STAGE_DURATIONS,
    ensureStyleDemoLoaded,
    ensureDemoThumbLoaded,
    handleRefPhotoFiles,
    setRefPhotoTag,
    removeRefPhotoAt,
    clearAllRefPhotos,
    buildCurrentReferenceDataUrl,
    getCachedFootContact,
    computeSpriteBox,
    pickStageSprite,
    renderStageFrame,
  } = appMod;

  await new Promise((r) => setTimeout(r, 20));

  // ── 0. 多画风胶囊、左栏画风速览条、空舞台大黑实时换风与未锁定参考图联动门禁 ──
  doc.getElementById('panel-create').hidden = false;
  assert.equal(state.styleId, 'cartoon', '默认初始画风必须为 cartoon');
  const styleChips = doc.getElementById('style-chips').children;
  assert.equal(styleChips.length, 12, '应渲染 12 枚画风胶囊（11 套内置 + 自定义词，6×2 布局）');
  assert.deepEqual(
    styleChips.map((b) => b.textContent),
    ['Q萌卡通', '暖系水彩', '软萌毛毡', '复古像素', '写实手绘', '日系动画', '童趣蜡笔', '剪纸拼贴', '国风水墨', '软陶黏土', '手账简笔', '自定义词']
  );

  const stageCv = doc.getElementById('live-cat-canvas');
  const stageCtx = stageCv.getContext('2d');

  // 空舞台默认态校验（cartoon 已加载）
  assert.equal(doc.getElementById('img-style-demo').src, '/workshop/style-demos/cartoon.png');
  assert.equal(doc.getElementById('img-style-demo').classList.contains('is-pixel'), false);
  assert.equal(doc.getElementById('style-demo-name').textContent, 'Q萌卡通');
  assert.equal(doc.getElementById('style-demo-tag').textContent, '清爽百搭');
  assert.equal(doc.getElementById('style-demo-desc').textContent, '线条干净、色块清爽柔和，最百搭耐看');
  assert.equal(doc.getElementById('stage-motion-bar').hidden, true, '空舞台示范态应隐藏底部动作试播条');
  assert.equal(doc.getElementById('stage-empty-hint').hidden, true, '示范图加载就绪后应隐藏空舞台遮罩');
  assert.equal(doc.getElementById('stage-hint-note').textContent, '画风示范（Q萌卡通）· 贴入成图后切换为你的猫');

  // 依次点击全部画风胶囊，验证左栏速览条、空舞台大黑换风、像素风锐利渲染及未锁定参考图同步切换
  for (const styleId of ['realistic', 'anime', 'clay', 'doodle', 'papercut', 'pixel', 'felt', 'ink', 'crayon', 'watercolor', 'custom', 'cartoon']) {
    const preset = getStylePreset(styleId);
    const chip = doc.getElementById('style-chips').children.find((b) => b.dataset.styleId === styleId);
    assert.ok(chip, `应能找到画风胶囊 ${styleId}`);
    chip.click();

    // 左栏速览条必须同步立即更新
    const demoThumbEl = doc.getElementById('img-style-demo');
    assert.equal(demoThumbEl.src, preset.demoUrl, `${styleId} 应更新 #img-style-demo.src`);
    assert.equal(demoThumbEl.classList.contains('is-pixel'), styleId === 'pixel', `${styleId} .is-pixel 状态应准确切换`);
    assert.equal(doc.getElementById('style-demo-name').textContent, preset.label);
    assert.equal(doc.getElementById('style-demo-tag').textContent, preset.tag);
    assert.equal(doc.getElementById('style-demo-desc').textContent, preset.desc);
    assert.equal(doc.getElementById('custom-style-wrap').hidden, styleId !== 'custom');

    // 等待示范图异步加载完成
    await new Promise((r) => setTimeout(r, 15));
    assert.ok(state.styleDemoImgs[preset.id], `state.styleDemoImgs[${preset.id}] 应缓存已加载示范图`);
    assert.equal(state.styleDemoImgs[preset.id].src, preset.demoUrl);

    // 空舞台应绘制当前画风示范大黑（先画接触柔影，再画大黑；pixel 临时关闭平滑并恢复）
    stageCtx.imageSmoothingEnabled = true;
    stageCtx._resetOps();
    assert.equal(renderStageFrame(stageCtx, 260, 176, 1200), true, `空舞台在 ${styleId} 下必须绘制大黑示范`);
    assert.equal(doc.getElementById('stage-motion-bar').hidden, true);
    assert.equal(doc.getElementById('stage-empty-hint').hidden, true);
    assert.equal(doc.getElementById('stage-hint-note').textContent, `画风示范（${preset.label}）· 贴入成图后切换为你的猫`);

    const shadowFillIdx = stageCtx._ops.findIndex((op) => op.type === 'fill' && op.fillStyle?.kind === 'radial-gradient');
    const demoDrawIdx = stageCtx._ops.findIndex((op) => op.type === 'drawImage');
    assert.ok(shadowFillIdx >= 0 && shadowFillIdx < demoDrawIdx, `${styleId} 空舞台大黑必须带脚底接触柔影`);
    const demoDrawOp = stageCtx._ops[demoDrawIdx];
    assert.equal(demoDrawOp.img.src, preset.demoUrl, `空舞台绘制的大黑必须为 ${preset.demoUrl}`);
    assert.equal(demoDrawOp.imageSmoothingEnabled, styleId !== 'pixel', `pixel 画风绘制时应临时设 imageSmoothingEnabled=false`);
    assert.equal(stageCtx.imageSmoothingEnabled, true, 'renderStageFrame 结束后必须恢复 ctx.imageSmoothingEnabled=true');

    // 未锁定参考图（新建第 1 批 & 单图模式）左侧「画风示范」自动使用当前选中画风的正面端坐大黑
    const refBatchCanvasIdx = doc._canvasContexts.length;
    await buildCurrentReferenceDataUrl(0, { singleMode: false });
    const refBatchCtx = doc._canvasContexts[refBatchCanvasIdx];
    const refBatchDraws = refBatchCtx._ops.filter((o) => o.type === 'drawImage');
    const refBatchTexts = refBatchCtx._ops.filter((o) => o.type === 'fillText').map((o) => o.text);
    assert.deepEqual(refBatchTexts, ['画风示范']);
    assert.equal(refBatchDraws[0].img.src, preset.demoUrl, `新建第 1 批参考图左侧示范图必须随 ${styleId} 切换为 ${preset.demoUrl}`);

    const refSingleCanvasIdx = doc._canvasContexts.length;
    await buildCurrentReferenceDataUrl(0, { singleMode: true });
    const refSingleCtx = doc._canvasContexts[refSingleCanvasIdx];
    const refSingleDraws = refSingleCtx._ops.filter((o) => o.type === 'drawImage');
    assert.equal(refSingleDraws[0].img.src, preset.demoUrl, `单图模式参考图左侧示范图必须随 ${styleId} 切换为 ${preset.demoUrl}`);
  }

  // 验证示范图加载失败时自动兜底到 /templates/dahei/thumbs/dahei.png，以及加载前 #stage-empty-hint 短暂兜底展示
  delete state.styleDemoImgs.ink;
  state.styleId = 'ink';
  stageCtx._resetOps();
  assert.equal(renderStageFrame(stageCtx, 260, 176, 1300), false, '示范图尚未加载前 renderStageFrame 返回 false');
  assert.equal(doc.getElementById('stage-empty-hint').hidden, false, '示范图加载完成前保留 #stage-empty-hint 兜底提示');
  globalThis.Image.failUrls.add('/workshop/style-demos/ink.png');
  const fallbackDemo = await ensureDemoThumbLoaded('ink');
  globalThis.Image.failUrls.delete('/workshop/style-demos/ink.png');
  assert.equal(fallbackDemo.src, '/templates/dahei/thumbs/dahei.png', '示范图加载失败应自动兜底至内置大黑缩略图');
  delete state.styleDemoImgs.ink;
  await ensureStyleDemoLoaded('ink');
  assert.equal(state.styleDemoImgs.ink.src, '/workshop/style-demos/ink.png');

  // 切回默认 cartoon，再验证「勾选已有猫咪作为画风参考」全链路联动
  doc.getElementById('style-chips').children[0].click();
  await new Promise((r) => setTimeout(r, 15));

  const styleRefBtn = doc.getElementById('btn-style-ref-cat');
  const styleRefClearBtn = doc.getElementById('btn-clear-style-ref');
  assert.equal(styleRefClearBtn.hidden, true, '未勾选已有猫时隐藏清除按钮');
  styleRefBtn.click();
  const pop = doc.getElementById('style-ref-popover');
  assert.ok(pop, '点击沿用已有猫按钮应打开勾选浮层');
  const popOpts = pop.querySelectorAll('.style-ref-opt');
  assert.equal(popOpts.length, 2, '浮层应列出已有猫（自建猫优先，内置猫在后）');
  assert.equal(popOpts[0].dataset.refCatKey, 'my-cats/tuanzi');
  assert.equal(popOpts[1].dataset.refCatKey, 'dahei/dahei');

  // 勾选「团子」作为画风参考
  popOpts[0].click();
  await new Promise((r) => setTimeout(r, 20));
  assert.equal(state.styleRefCat?.key, 'my-cats/tuanzi');
  assert.equal(doc.getElementById('style-ref-popover'), null, '勾选后自动收起浮层');
  assert.equal(doc.getElementById('style-chips').children.some((b) => b.classList.contains('is-active')), false, '勾选已有猫时 12 枚内置胶囊不应同时高亮冲突');
  assert.equal(doc.getElementById('img-style-demo').src, `${sampleDataUrl}#tuanzi-thumb`);
  assert.equal(doc.getElementById('style-demo-name').textContent, '沿用「团子」');
  assert.equal(doc.getElementById('style-demo-tag').textContent, '已有猫参考');
  assert.equal(doc.getElementById('lbl-style-ref-cat').textContent, '团子');
  assert.equal(styleRefClearBtn.hidden, false);
  assert.equal(doc.getElementById('txt-batch-prompt').value.includes('严格沿用参考图左侧已生成小猫的画风'), true);
  assert.equal(doc.getElementById('txt-batch-prompt').value.includes('团子'), false, '提示词严禁混入参考猫名字防止生图写字');

  stageCtx._resetOps();
  assert.equal(renderStageFrame(stageCtx, 260, 176, 1350), true);
  assert.equal(doc.getElementById('stage-hint-note').textContent, '画风示范（沿用：团子）· 贴入成图后切换为你的猫');
  const refCatStageDraw = stageCtx._ops.find((o) => o.type === 'drawImage');
  assert.equal(refCatStageDraw.img.src, `${sampleDataUrl}#tuanzi-thumb`, '空舞台应实时展示勾选的已有猫');

  const refCatCanvasIdx = doc._canvasContexts.length;
  await buildCurrentReferenceDataUrl(0, { singleMode: false });
  const refCatDraws = doc._canvasContexts[refCatCanvasIdx]._ops.filter((o) => o.type === 'drawImage');
  assert.equal(refCatDraws[0].img.src, `${sampleDataUrl}#tuanzi-thumb`, '下载参考图左侧应自动替换为勾选的已有猫');

  // 点击清除按钮恢复默认内置画风
  styleRefClearBtn.click();
  await new Promise((r) => setTimeout(r, 15));
  assert.equal(state.styleRefCat, null);
  assert.equal(styleRefClearBtn.hidden, true);
  assert.equal(doc.getElementById('lbl-style-ref-cat').textContent, '沿用已有猫');
  assert.equal(doc.getElementById('style-chips').children[0].classList.contains('is-active'), true);

  // ── 1. 多张真照参考交互与「正面」角标校验 ──
  assert.equal(MAX_REF_PHOTOS, 4);
  assert.deepEqual(PHOTO_TAG_OPTIONS.map((t) => t.id), ['front', 'closeup', 'right', 'left']);

  assert.equal(doc.getElementById('ref-dropzone').hidden, false);
  assert.equal(doc.getElementById('ref-multi-grid').hidden, true);
  assert.equal(doc.getElementById('ref-tag-bar').hidden, true);
  assert.equal(doc.getElementById('ref-corner-tools').hidden, true);

  await handleRefPhotoFiles([{ name: '三花正面.png', type: 'image/png', size: 1024 }]);
  assert.equal(state.refPhotos.length, 1);
  assert.equal(doc.getElementById('ref-dropzone').hidden, false);
  assert.equal(doc.getElementById('img-ref-preview').hidden, false);
  assert.equal(doc.getElementById('ref-multi-grid').hidden, true);
  assert.equal(doc.getElementById('ref-tag-bar').hidden, true, '1 张态默认收起标签栏');
  assert.equal(doc.getElementById('ref-corner-tools').hidden, false);

  doc.getElementById('btn-ref-tag-toggle').click();
  assert.equal(doc.getElementById('ref-tag-bar').hidden, false);
  doc.getElementById('btn-ref-tag-front').click();
  assert.equal(state.refPhotos[0].tag, 'front');
  assert.equal(doc.getElementById('ref-tag-bar').hidden, true);
  assert.equal(doc.getElementById('btn-ref-tag-toggle').textContent, '正面');

  await handleRefPhotoFiles([
    { name: 'closeup.png', type: 'image/png', size: 1024 },
    { name: 'right.png', type: 'image/png', size: 1024 },
    { name: 'left.png', type: 'image/png', size: 1024 },
    { name: 'overflow5.png', type: 'image/png', size: 1024 },
  ]);
  assert.equal(state.refPhotos.length, 4);
  assert.equal(doc.getElementById('ref-dropzone').hidden, true);
  assert.equal(doc.getElementById('ref-multi-grid').hidden, false);
  assert.equal(doc.getElementById('ref-tag-bar').hidden, false);

  setRefPhotoTag(1, 'closeup');
  setRefPhotoTag(2, 'right');
  setRefPhotoTag(3, 'left');
  assert.deepEqual(state.refPhotos.map((p) => p.tag), ['front', 'closeup', 'right', 'left']);

  // 有自家猫照时切换画风（如 papercut），未锁定第 1 批参考图左侧仍随画风切换为剪纸示范大黑，中右为自家猫照
  doc.getElementById('style-chips').children.find((b) => b.dataset.styleId === 'papercut').click();
  await new Promise((r) => setTimeout(r, 15));
  const papercutWithPhotosIdx = doc._canvasContexts.length;
  await buildCurrentReferenceDataUrl(0, { singleMode: false });
  const papercutWithPhotosCtx = doc._canvasContexts[papercutWithPhotosIdx];
  const papercutDraws = papercutWithPhotosCtx._ops.filter((o) => o.type === 'drawImage');
  assert.equal(papercutDraws.length, 3);
  assert.equal(papercutDraws[0].img.src, '/workshop/style-demos/papercut.png');
  doc.getElementById('style-chips').children[0].click();
  await new Promise((r) => setTimeout(r, 15));

  // ── 2. 验证 composeReferencePngDataUrl：#D8D6D0 中性浅暖灰 + 极简短标签 + 单行横排无重复贴图 ──
  const demoImg = createSyntheticImage(64, 64);
  const lockedImgs = [0, 1, 2, 3].map(() => ({ img: createSyntheticImage(64, 64), label: '角色锁定' }));

  const inspectLastRefCanvas = (fn) => {
    const idx = doc._canvasContexts.length;
    fn();
    const ctx = doc._canvasContexts[idx];
    assert.ok(ctx, '应创建参考图画布上下文');
    assert.equal(ctx._ops.some((o) => o.type === 'roundRect'), false, '严禁再绘制圆角白卡片');
    const fillRects = ctx._ops.filter((o) => o.type === 'fillRect');
    assert.ok(fillRects.length >= 1);
    for (const fr of fillRects) {
      assert.notEqual(String(fr.fillStyle).toUpperCase(), '#FFFFFF', '参考图严禁使用 #FFFFFF 纯白底或白卡片');
      assert.equal(String(fr.fillStyle).toUpperCase(), '#D8D6D0', '参考图底色必须为中性浅暖灰 #D8D6D0');
    }
    const texts = ctx._ops.filter((o) => o.type === 'fillText').map((o) => o.text);
    for (const t of texts) {
      assert.ok(t.length >= 2 && t.length <= 10, `参考图顶部标签 "${t}" 必须为极简短标签`);
    }
    const draws = ctx._ops.filter((o) => o.type === 'drawImage');
    assert.equal(new Set(draws.map((d) => d.img)).size, draws.length, '参考图严禁重复贴入同一张子图');
    return { ctx, cv: ctx._canvas, texts, draws };
  };

  const b1Ref = inspectLastRefCanvas(() => {
    composeReferencePngDataUrl({ batchIndex: 0, catName: '三花', demoImg, userPhotos: state.refPhotos, lockedFrames: [] });
  });
  assert.ok(b1Ref.cv.width > b1Ref.cv.height);
  assert.deepEqual(b1Ref.texts, ['画风示范', '正面真照（正坐）', '面部特写']);
  assert.equal(b1Ref.draws.length, 3);

  const rightWalkRef = inspectLastRefCanvas(() => {
    composeReferencePngDataUrl({ batchIndex: 2, catName: '三花', demoImg, userPhotos: state.refPhotos, lockedFrames: lockedImgs.slice(0, 2) });
  });
  assert.equal(rightWalkRef.cv.width, 1280);
  assert.equal(rightWalkRef.cv.height, 440);
  assert.deepEqual(rightWalkRef.texts, ['角色锁定', '角色锁定', '右侧真照']);
  assert.equal(rightWalkRef.draws.length, 3);

  const lockedTwoOnlyRef = inspectLastRefCanvas(() => {
    composeReferencePngDataUrl({ batchIndex: 1, catName: '三花', demoImg, userPhotos: [], lockedFrames: lockedImgs });
  });
  assert.equal(lockedTwoOnlyRef.cv.width, 860);
  assert.equal(lockedTwoOnlyRef.cv.height, 440);
  assert.deepEqual(lockedTwoOnlyRef.texts, ['角色锁定', '角色锁定']);
  assert.equal(lockedTwoOnlyRef.draws.length, 2);

  const leftWalkRef = inspectLastRefCanvas(() => {
    composeReferencePngDataUrl({ batchIndex: 6, catName: '三花', demoImg, userPhotos: state.refPhotos, lockedFrames: lockedImgs });
  });
  assert.deepEqual(leftWalkRef.texts, ['角色锁定', '角色锁定', '左侧真照']);

  const singleLockedFrameRef = inspectLastRefCanvas(() => {
    composeReferencePngDataUrl({ batchIndex: 1, demoImg, userPhotos: [], lockedFrames: [lockedImgs[0]] });
  });
  assert.deepEqual(singleLockedFrameRef.texts, ['角色锁定']);
  assert.equal(singleLockedFrameRef.draws.length, 1);

  const unlockedDemoOnlyRef = inspectLastRefCanvas(() => {
    composeReferencePngDataUrl({ batchIndex: 0, demoImg, userPhotos: [], lockedFrames: [] });
  });
  assert.deepEqual(unlockedDemoOnlyRef.texts, ['画风示范']);

  const editOldCatBatch0Ref = inspectLastRefCanvas(() => {
    composeReferencePngDataUrl({ batchIndex: 0, demoImg, userPhotos: [], lockedFrames: lockedImgs, isEditingLocked: true });
  });
  assert.deepEqual(editOldCatBatch0Ref.texts, ['角色锁定', '角色锁定']);

  removeRefPhotoAt(0);
  assert.equal(state.refPhotos.length, 3);
  clearAllRefPhotos();
  assert.equal(state.refPhotos.length, 0);
  const untaggedPick = selectReferencePhotosForBatch({
    batchIndex: 0,
    refPhotos: [{ id: 'a', tag: '' }, { id: 'b', tag: '' }, { id: 'c', tag: '' }],
  });
  assert.deepEqual(untaggedPick.map((p) => p.id), ['a', 'b']);

  // ── 3. 验证贴入自家成图后舞台自动切为用户猫、显示动作条，且切换画风绝不顶掉用户猫 ──
  const catWithDroopingFlankTail = createSyntheticImage(96, 104, ({ fillRect }) => {
    fillRect(26, 18, 38, 57, [90, 107, 92, 255]);
    fillRect(30, 75, 11, 7, [90, 107, 92, 255]);
    fillRect(48, 75, 11, 7, [90, 107, 92, 255]);
    fillRect(67, 72, 7, 28, [90, 107, 92, 255]);
  });

  const m1 = getCachedFootContact(catWithDroopingFlankTail, 0, 0, 96, 104, false);
  assert.equal(catWithDroopingFlankTail._probeDraws, 1);
  assert.deepEqual(getCachedFootContact(catWithDroopingFlankTail, 0, 0, 96, 104, false), m1);
  assert.ok(Math.abs(m1.footYCore - (82 / 104)) <= 0.025);

  doc.getElementById('panel-create').hidden = false;
  state.createMode = 'batches';
  state.previewMode = 'idle';
  state.bounceAt = 0;
  state.cells[0] = {
    dataUrl: sampleDataUrl,
    img: catWithDroopingFlankTail,
    bounds: { empty: false, sx: 0, sy: 0, sw: 96, sh: 104 },
  };

  for (const theme of ['light', 'dark']) {
    doc.documentElement.dataset.theme = theme;
    stageCtx._resetOps();
    assert.equal(renderStageFrame(stageCtx, 260, 176, 1000), true);
    assert.equal(doc.getElementById('stage-motion-bar').hidden, false, '有自家成图时必须显示动作试播条');
    assert.equal(doc.getElementById('stage-hint-note').textContent, '点猫咪可互动回弹');

    const gradIdx = stageCtx._ops.findIndex((op) => op.type === 'createRadialGradient');
    const shadowFillIdx = stageCtx._ops.findIndex((op) => op.type === 'fill' && op.fillStyle?.kind === 'radial-gradient');
    const catDrawIdx = stageCtx._ops.findIndex((op) => op.type === 'drawImage');

    assert.ok(gradIdx >= 0 && shadowFillIdx > gradIdx);
    assert.ok(shadowFillIdx < catDrawIdx, `${theme} 模式下必须先画接触阴影再画猫身`);
    assert.equal(stageCtx._ops.some((op) => op.type === 'ellipse'), false);

    const shadowOp = stageCtx._ops[shadowFillIdx];
    const groundY = 156;
    assert.ok(Math.abs(shadowOp.ty - (groundY - 4.5)) < 0.01);

    const drawOp = stageCtx._ops[catDrawIdx];
    assert.equal(drawOp.img, catWithDroopingFlankTail, '舞台应绘制用户自家成图');
    const box = computeSpriteBox(catWithDroopingFlankTail, state.cells[0].bounds);
    const worldPawBottomY = drawOp.ty + (drawOp.dy + drawOp.dh * box.footYCore) * drawOp.scaleY;
    assert.ok(Math.abs(worldPawBottomY - groundY) < 0.5);
    assert.ok(worldPawBottomY > shadowOp.ty);
  }

  // 已贴入用户猫咪后点击画风胶囊，只更新左栏速览条与提示词，舞台依旧保留用户的猫咪不顶掉
  doc.getElementById('style-chips').children.find((b) => b.dataset.styleId === 'felt').click();
  await new Promise((r) => setTimeout(r, 15));
  assert.equal(doc.getElementById('style-demo-name').textContent, '软萌毛毡');
  assert.equal(doc.getElementById('txt-batch-prompt').value.includes('羊毛毡'), true);
  stageCtx._resetOps();
  renderStageFrame(stageCtx, 260, 176, 1500);
  assert.equal(stageCtx._ops.find((o) => o.type === 'drawImage').img, catWithDroopingFlankTail, '已贴入成图后切换画风绝不能顶掉用户自己的猫');
  assert.equal(doc.getElementById('stage-motion-bar').hidden, false);

  // ── 4. 仅有核心 12 格时的跳跃舞台校验 + 新建未锁定态单格指令透传校验 ──
  doc.getElementById('btn-goto-create').click();
  assert.equal(doc.getElementById('stage-motion-bar').hidden, true, '重置为新猫咪后空舞台重新隐藏动作条并展示画风示范');
  doc.getElementById('pose-cell-4').click();
  doc.getElementById('btn-cell-copy-prompt').click();
  await new Promise((r) => setTimeout(r, 10));
  assert.equal(globalThis.navigator.clipboard.lastCopied.includes('严格锁定参考图中同一只2D猫咪'), false, '空猫未就位时复制第 2 批单格指令不得误走锁定态');

  for (let i = 0; i < 12; i++) {
    state.cells[i] = {
      dataUrl: `${sampleDataUrl}#core-${POSE_SLOTS[i].key}`,
      img: createSyntheticImage(192, 208),
      bounds: { empty: false, sx: 0, sy: 0, sw: 192, sh: 208 },
    };
  }
  state.previewMode = 'jump';
  const coreSmallHop = pickStageSprite(450, 0.45, 260);
  assert.equal(coreSmallHop.jumpKind, 'hop');
  assert.equal(coreSmallHop.jumpStage, 'hop');
  assert.equal(coreSmallHop.key, 'idle_open');
  const coreRightLeap = pickStageSprite(1550, 1.55, 260);
  assert.equal(coreRightLeap.jumpKind, 'leap');
  assert.equal(coreRightLeap.key, 'jump');
  assert.equal(coreRightLeap.flip, false);
  const coreLeftMirroredLeap = pickStageSprite(3750, 3.75, 260);
  assert.equal(coreLeftMirroredLeap.key, 'jump');
  assert.equal(coreLeftMirroredLeap.flip, true);

  // ── 5. 陈列馆载入老猫（openCatInRefiner）与 30 秒单图模式切换 ──
  doc.getElementById('btn-goto-create').click();
  const extPillsInit = doc.getElementById('ext-batch-pills').children;
  assert.equal(extPillsInit.length, 5);
  assert.deepEqual(extPillsInit.map((b) => b.textContent), ['玩毛线', '跟鼠标 4 向', '跟鼠标 8 向', '独立左走', '完整跳跃']);

  await new Promise((r) => setTimeout(r, 20));
  const galleryButtons = doc.getElementById('gallery-list').querySelectorAll('.refine-jump-btn');
  assert.ok(galleryButtons.length >= 1);
  galleryButtons[galleryButtons.length - 1].click();
  await new Promise((r) => setTimeout(r, 40));

  assert.equal(state.cells.filter((c) => Boolean(c.img)).length, 32, '32 格核心+扩展动作应全部载入就绪');
  assert.equal(state.activeBatch, 0, '32 格满载老猫默认停在第 1 批');
  assert.equal(doc.getElementById('stage-motion-bar').hidden, false);
  assert.equal(doc.getElementById('lbl-download-ref').textContent, '下载角色锁定图');
  assert.equal(doc.getElementById('txt-batch-prompt').value.includes('严格锁定参考图中同一只2D猫咪'), true);

  const editBatch0RefIdx = doc._canvasContexts.length;
  await buildCurrentReferenceDataUrl(0);
  const editBatch0Texts = doc._canvasContexts[editBatch0RefIdx]._ops.filter((o) => o.type === 'fillText').map((o) => o.text);
  assert.deepEqual(editBatch0Texts, ['角色锁定', '角色锁定']);

  // 切换到 30 秒单图模式时，参考图解耦为当前选中画风（felt）的画风示范
  doc.getElementById('btn-mode-single').click();
  const singleModeRefIdx = doc._canvasContexts.length;
  await buildCurrentReferenceDataUrl(0);
  const singleModeCtx = doc._canvasContexts[singleModeRefIdx];
  const singleModeTexts = singleModeCtx._ops.filter((o) => o.type === 'fillText').map((o) => o.text);
  const singleModeDraws = singleModeCtx._ops.filter((o) => o.type === 'drawImage');
  assert.deepEqual(singleModeTexts, ['画风示范'], '30 秒单图模式必须保持 isEditingLocked: false');
  assert.equal(singleModeDraws[0].img.src, '/workshop/style-demos/felt.png');
  doc.getElementById('btn-mode-batches').click();

  assert.deepEqual(
    doc.getElementById('ext-batch-pills').children.map((b) => b.textContent),
    ['玩毛线4/4', '跟鼠标 4 向4/4', '跟鼠标 8 向4/4', '独立左走4/4', '完整跳跃4/4']
  );

  state.previewMode = 'jump';
  assert.equal(pickStageSprite(450, 0.45, 260).key, 'jump_hop');
  assert.equal(pickStageSprite(1050, 1.05, 260).key, 'jump_crouch');
  assert.equal(pickStageSprite(1550, 1.55, 260).key, 'jump_leap');
  assert.equal(pickStageSprite(1980, 1.98, 260).key, 'jump_land');
  assert.equal(pickStageSprite(3750, 3.75, 260).flip, true);

  state.previewMode = 'wave';
  state.bounceAt = 0;
  assert.equal(pickStageSprite(200, 0.20, 260).key, 'idle_open');
  assert.equal(pickStageSprite(900, 0.90, 260).key, 'wave');
  assert.equal(pickStageSprite(1700, 1.70, 260).key, 'idle_blink');
  assert.equal(pickStageSprite(2100, 2.10, 260).key, 'idle_open');
  for (const sampleMs of [200, 900, 1300, 1700, 2100]) {
    stageCtx._resetOps();
    renderStageFrame(stageCtx, 260, 176, sampleMs);
    const catOp = stageCtx._ops.find((o) => o.type === 'drawImage');
    assert.equal(catOp.rot, 0);
  }

  assert.deepEqual(YARN_STAGE_DURATIONS, [0.28, 0.25, 0.26, 0.28]);
  state.previewMode = 'yarn';
  const yarnCenterXs = [];
  for (const sampleMs of [100, 380, 640, 920]) {
    stageCtx._resetOps();
    renderStageFrame(stageCtx, 260, 176, sampleMs);
    const catOp = stageCtx._ops.find((o) => o.type === 'drawImage');
    assert.equal(catOp.rot, 0);
    yarnCenterXs.push(catOp.tx);
  }
  assert.equal(new Set(yarnCenterXs).size, 1);

  for (let idx = 0; idx < POSE_SLOTS.length; idx++) {
    const slot = POSE_SLOTS[idx];
    if (!slot.isCore) doc.getElementById('ext-right-pills').children[slot.batch - 3].click();
    const cellBtn = doc.getElementById(`pose-cell-${idx}`);
    assert.ok(cellBtn);
    cellBtn.click();
    assert.equal(state.selectedCell, idx);
    assert.equal(doc.getElementById('refiner-title').textContent.includes(slot.full), true);
  }

  state.stagePointer = { active: true, x: 210, y: 36 };
  for (let i = 0; i < PREVIEW_MODES.length; i++) {
    doc.getElementById('stage-motion-bar').children[i].click();
    assert.equal(state.previewMode, PREVIEW_MODES[i].id);
    assert.equal(renderStageFrame(stageCtx, 260, 176, 2000 + i * 230), true);
  }

  // ── 6. 全自动静默统一大小与 commit-batches / import-cat 闭环 ──
  const fakePngFile = { name: 'single-pose.png', type: 'image/png', size: 1024 };
  apiCalls.length = 0;

  doc.getElementById('pose-cell-0').click();
  await doc.getElementById('pose-cell-0').ondrop({ preventDefault() {}, dataTransfer: { files: [fakePngFile] } });
  await new Promise((r) => setTimeout(r, 35));
  assert.equal(apiCalls.some((c) => c.path === '/api/workshop/cutout'), true);
  const singleCellNormCall = apiCalls.find((c) => c.path === '/api/workshop/normalize-poses');
  assert.ok(singleCellNormCall);
  assert.equal(singleCellNormCall.body.poses.length, 32);
  assert.equal(doc.getElementById('poses-norm-note').textContent, '已自动统一大小');

  apiCalls.length = 0;
  state.cells[4].dataUrl = `${sampleDataUrl}#unnormalized-wave`;
  doc.getElementById('inp-cat-name').value = '团子';
  doc.getElementById('btn-commit-main').click();
  await new Promise((r) => setTimeout(r, 45));

  const preCommitNormIdx = apiCalls.findIndex((c) => c.path === '/api/workshop/normalize-poses');
  const commitIdx = apiCalls.findIndex((c) => c.path === '/api/workshop/commit-batches');
  assert.ok(preCommitNormIdx >= 0 && preCommitNormIdx < commitIdx);
  const commitCall = apiCalls[commitIdx];
  assert.equal(Object.keys(commitCall.body.frames).length, 32);
  assert.equal(commitCall.body.frames.wave.includes('#norm-wave'), true);
  assert.equal('poses' in commitCall.body, false);

  doc.getElementById('btn-goto-create').click();
  apiCalls.length = 0;
  doc.getElementById('pose-cell-4').click();
  doc.getElementById('btn-cell-paste').click();
  await new Promise((r) => setTimeout(r, 10));
  for (const fn of globalThis.window.listeners.get('paste') || []) {
    fn({ preventDefault() {}, clipboardData: { files: [fakePngFile] } });
  }
  await new Promise((r) => setTimeout(r, 35));
  assert.equal(doc.getElementById('stage-motion-bar').hidden, false, '贴入单格后立即展示动作条并切回用户猫');
  const pasteNormCalls = apiCalls.filter((c) => c.path === '/api/workshop/normalize-poses');
  assert.equal(pasteNormCalls.length, 1);
  assert.equal(pasteNormCalls[0].body.poses.length, 1);

  doc.getElementById('btn-goto-create').click();
  apiCalls.length = 0;
  for (let b = 0; b < BATCH_META.length; b++) {
    if (b < 3) doc.getElementById('batch-tabs').children[b].click();
    else doc.getElementById('ext-batch-pills').children[b - 3].click();
    await doc.getElementById('batch-dropzone').ondrop({ preventDefault() {}, dataTransfer: { files: [fakePngFile] } });
    await new Promise((r) => setTimeout(r, 30));
  }
  assert.equal(state.cells.filter((c) => Boolean(c.img)).length, 32);
  const sliceNormCalls = apiCalls.filter((c) => c.path === '/api/workshop/normalize-poses');
  assert.equal(sliceNormCalls.length, 8);
  assert.equal(sliceNormCalls[7].body.poses.length, 32);

  doc.getElementById('btn-mode-single').click();
  assert.equal(state.createMode, 'single');
  assert.equal(doc.getElementById('stage-motion-bar').hidden, true, '单图模式未贴入单图前展示大黑示范并隐藏动作条');
  await doc.getElementById('single-dropzone').ondrop({ preventDefault() {}, dataTransfer: { files: [fakePngFile] } });
  await new Promise((r) => setTimeout(r, 25));
  assert.ok(state.singleCat.img);
  assert.equal(doc.getElementById('stage-motion-bar').hidden, false, '单图模式贴入成图后自动显示动作条');
  doc.getElementById('inp-cat-name').value = '奶糖';
  doc.getElementById('btn-commit-main').click();
  await new Promise((r) => setTimeout(r, 25));
  assert.equal(apiCalls.some((c) => c.path === '/api/workshop/import-cat' && c.body?.name === '奶糖'), true);

  const magentaBgOrangeCat = createSyntheticImage(28, 28, ({ fillRect }) => {
    fillRect(0, 0, 28, 28, [255, 0, 255, 255]);
    fillRect(9, 9, 10, 10, [216, 142, 78, 255]);
  });
  const sampledHex = sampleDominantCatColor(magentaBgOrangeCat, '#5A6B5C');
  assert.notEqual(sampledHex.toLowerCase(), '#ff00ff');
  const rVal = parseInt(sampledHex.slice(1, 3), 16);
  const gVal = parseInt(sampledHex.slice(3, 5), 16);
  const bVal = parseInt(sampledHex.slice(5, 7), 16);
  assert.ok(rVal > gVal && rVal > bVal);
});
