// MeowPet 2.0 猫咪工坊离线回归测试：零紫色与瘦身门禁、32 格 5 扩展胶囊、多真照按批拼图、8 向 45° 转头、明黄毛线球原地闭环、跳跃与招手舞台重构、全自动静默统一大小

import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import {
  MAX_REF_PHOTOS,
  PHOTO_TAG_OPTIONS,
  STYLE_PRESETS,
  CHROMA_BG_RULE,
  BATCH_META,
  POSE_SLOTS,
  PREVIEW_MODES,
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
    roundRect() {},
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
    stroke() {},
    fillRect() {},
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
    else if (k === 'multiple') this.multiple = true;
    else if (k.startsWith('data-')) {
      const camel = k.slice(5).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase());
      this.dataset[camel] = val;
    }
  }
  getAttribute(k) { return this.attributes.get(k) ?? null; }
  removeAttribute(k) { this.attributes.delete(k); if (k === 'src') this.src = ''; }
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
        const attr = sel.slice(1, -1).split('=')[0].trim();
        if (attr.startsWith('data-')) {
          const camel = attr.slice(5).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase());
          return camel in el.dataset || el.attributes.has(attr);
        }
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
      if (this._src) queueMicrotask(() => this.onload?.());
      else queueMicrotask(() => this.onerror?.(new Error('empty')));
    }
    get src() { return this._src || ''; }
  };
  return doc;
}

// ── 测试 1：零紫色门禁、移除手动统一大小按钮、无审批/遥测/子代理残留与 5 扩展胶囊 32 格契约 ──

test('工坊零紫色门禁、无 #btn-normalize-poses 手动按钮、无审批/遥测/子代理残留与 5 平铺扩展胶囊 32 格规格', () => {
  const html = readWorkshopFile('index.html');
  const css = readWorkshopFile('styles.css');
  const appJs = readWorkshopFile('app.js');
  const promptJs = readWorkshopFile('prompt-kit.js');
  const readme = fs.readFileSync(path.join(REPO_ROOT, 'README.md'), 'utf8');

  const workshopSources = [
    ['index.html', html],
    ['styles.css', css],
    ['app.js', appJs],
    ['prompt-kit.js', promptJs],
  ];

  // 硬性红线：工坊源码必须零残留已移除控件（含 #btn-normalize-poses 手动按钮、审批/遥测/子代理设置、旧生图与微调壳）
  const strictZeroResidueTokens = [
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

  // 验证玩毛线旧版忽慢忽急硬切节拍与招手旧版整身硬切已从 app.js 彻底移除
  assert.equal(appJs.includes('0.46'), false, 'app.js 必须彻底移除玩毛线旧版 0.46 硬切节拍');
  assert.equal(appJs.includes('Math.floor(t * 3.6) % 3'), false, 'app.js 必须彻底移除招手旧版瞬移硬切');

  assert.equal(readme.includes('cli/meow-mcp.mjs'), false);
  assert.equal(readme.includes('cli/install.mjs'), false);
  assert.equal(readme.includes('cli/meow-hook.mjs'), false);
  assert.equal(readme.includes('scripts/install.sh'), false);

  // 验证单格操作条保留 4 个干净按钮 + 轻量自动统一状态节点 + 多图上传 input[multiple]
  for (const requiredId of ['poses-norm-note', 'btn-cell-replace', 'btn-cell-paste', 'btn-cell-copy-prompt', 'btn-cell-clear']) {
    assert.equal(html.includes(`id="${requiredId}"`), true, `index.html 缺少节点 #${requiredId}`);
  }
  assert.equal(/<input[^>]*id="inp-ref-photo"[^>]*\bmultiple\b/i.test(html), true, '#inp-ref-photo 必须支持 multiple 多图选择');

  // 验证单行无外框扩展动作栏结构（非 <details> 折叠盒）
  assert.equal(html.includes('id="ext-batch-bar"'), true);
  assert.equal(html.includes('>扩展动作<'), true);
  assert.equal(html.includes('id="ext-batch-pills"'), true);
  assert.equal(/<details[^>]*ext-batch/i.test(html), false);
  assert.equal(/<details[^>]*ext-poses/i.test(html), false);

  // 验证核心 3 批 + 5 个平铺扩展动作胶囊与 32 格总槽位严格对齐前后端契约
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

  // 验证工坊界面 CSS / HTML / app.js 严禁任何紫色或 #FF00FF（#FF00FF 仅允许出现在 prompt-kit.js 的生图指令文本中）
  const purpleRe = /#ff00ff|#8b5cf6|#a855f7|#7c3aed|#6366f1|#9333ea|#c026d3|#d946ef|\bpurple\b|\bviolet\b|\bmagenta\b|\bindigo\b/i;
  assert.equal(purpleRe.test(css), false, 'workshop/styles.css 严禁包含任何紫色或 #FF00FF');
  assert.equal(purpleRe.test(html), false, 'workshop/index.html 严禁包含任何紫色或 #FF00FF');
  assert.equal(purpleRe.test(appJs), false, 'workshop/app.js 严禁包含任何紫色或 #FF00FF');
  assert.equal(promptJs.includes('#FF00FF'), true, 'prompt-kit.js 必须包含给生图模型的 #FF00FF 纯品红色键指令');

  for (const token of ['--l-bg', '--d-bg', '--l-accent: #5A6B5C', '--d-accent: #9EB5A1', 'data-palette="clay"', 'data-palette="slate"', 'data-palette="pebble"', 'data-theme="dark"', 'data-theme="light"']) {
    assert.equal(css.includes(token), true, `styles.css 缺少亮暗双模或莫兰迪配色定义: ${token}`);
  }
});

// ── 测试 2：提示词全量升级校验（8 向 45° 转头、明黄/柠檬黄毛线球原地闭环、完整跳跃 4 格、猫系笑眼招手、多真照指令补齐） ──

test('生图提示词全量升级校验：#FF00FF 禁影、8 向 45° 转头区分、明黄毛线球原地闭环、完整跳跃、猫系招手与多真照指令同步', () => {
  const expectedBgRule = '纯平涂纯品红背景（精确色号 #FF00FF），整张画布背景完全均匀纯平，绝无渐变、绝无地面或桌面、绝无任何投影或阴影、绝无环境反光，猫咪边缘干净闭合';
  assert.equal(CHROMA_BG_RULE, expectedBgRule);

  const felt = STYLE_PRESETS.find((s) => s.id === 'felt');
  assert.ok(felt);

  for (let b = 0; b < BATCH_META.length; b++) {
    for (const stylePreset of STYLE_PRESETS) {
      const p = buildBatchPrompt({
        batchIndex: b,
        catName: '团子',
        styleId: stylePreset.id,
        customStyle: '水墨淡彩',
        traits: '左脸黑斑 绿眼 白袜',
        hasPhoto: b === 0,
        hasLockedRef: b > 0,
      });
      assert.equal(p.includes(expectedBgRule), true, `第 ${b} 批 (${stylePreset.id}) 缺少 #FF00FF 禁影规则`);
      assert.equal(/浅灰绿|浅雾蓝/.test(p), false);
    }
  }

  for (let c = 0; c < POSE_SLOTS.length; c++) {
    const cp = buildSingleCellPrompt({ cellIndex: c, styleId: 'felt', traits: '白毛绿眼' });
    assert.equal(cp.includes(expectedBgRule), true, `单格 ${c} (${POSE_SLOTS[c].key}) 缺少 #FF00FF 禁影规则`);
    assert.equal(cp.includes(felt.shortStyle), true);
  }

  assert.equal(buildSinglePosePrompt({ catName: '年糕', styleId: 'felt', hasPhoto: true }).includes(expectedBgRule), true);
  assert.equal(buildSingleCatPrompt({ catName: '煤球', styleId: 'dahei', hasPhoto: false }).includes(expectedBgRule), true);

  // 1. 看方向 4 向 / 8 向提示词校验：方向置顶、45° 大转角、鼻尖/下巴/瞳孔/脸颊具象描述、「以看图人的画面左右为准」、端坐不动置后
  const gazeKeys = ['gaze_up', 'gaze_right', 'gaze_down', 'gaze_left', 'gaze_ur', 'gaze_dr', 'gaze_dl', 'gaze_ul'];
  for (const gk of gazeKeys) {
    const slot = POSE_SLOTS.find((s) => s.key === gk);
    assert.ok(slot, `缺少视线跟随槽位 ${gk}`);
    assert.equal(/^身体(保持)?正面/.test(slot.desc), false, `${gk} 描述开头严禁先写“身体正面端坐不动”`);
    assert.equal(/^身体(保持)?正面/.test(slot.singleDesc), false, `${gk} 单格描述开头严禁先写“身体正面端坐不动”`);
    assert.equal(slot.desc.startsWith('【'), true, `${gk} 应将方向标签置顶`);
    for (const part of ['45°', '鼻尖', '下巴', '瞳孔', '脸颊']) {
      assert.equal(slot.desc.includes(part), true, `${gk} 缺少具象部位或角度词: ${part}`);
      assert.equal(slot.singleDesc.includes(part), true, `${gk} 单格缺少具象部位或角度词: ${part}`);
    }
    const singlePrompt = buildSingleCellPrompt({ cellIndex: slot.index });
    assert.equal(singlePrompt.includes('所有左右方向均以看图人的画面左右为准'), true);
    const dirPos = singlePrompt.indexOf('45°');
    const bodyLockPos = singlePrompt.indexOf('胸腹与四爪保持正面端坐不动');
    assert.ok(dirPos > 0 && bodyLockPos > dirPos, `${gk} 单格指令必须将端坐不动约束置于方向描述之后`);
  }

  for (const gazeBatchIdx of [4, 5]) {
    const gp = buildBatchPrompt({ batchIndex: gazeBatchIdx, catName: '团子', hasLockedRef: true });
    assert.equal(gp.includes('所有左右方向均以看图人的画面左右为准'), true);
    assert.equal(gp.includes('胸腹与四爪保持正面端坐不动、头身比例与四格大小完全一致'), true);
    const lastCornerPos = gp.indexOf('右下【');
    const endConstraintPos = gp.indexOf('胸腹与四爪保持正面端坐不动');
    assert.ok(lastCornerPos > 0 && endConstraintPos > lastCornerPos, `第 ${gazeBatchIdx} 批整批指令必须将端坐不动约束置于四格方向之后`);
  }

  // 2. 玩毛线提示词校验：明黄色/柠檬黄色毛线球（零“红色”）、后半身原地锁定 4 帧微幅弹性闭环
  const yarnBatchPrompt = buildBatchPrompt({ batchIndex: 3, catName: '团子', hasLockedRef: true });
  assert.equal(yarnBatchPrompt.includes('红色'), false, '玩毛线整批提示词严禁再出现“红色”毛线球');
  assert.equal(yarnBatchPrompt.includes('明黄色/柠檬黄色小毛线球'), true);
  assert.equal(yarnBatchPrompt.includes('后半身屁股、后腿、背部与尾巴原地锁定不动'), true);
  assert.equal(yarnBatchPrompt.includes('绝不前扑位移、绝不掉头、绝不躺倒翻滚'), true);
  for (const stepLabel of ['蓄力微抬左爪', '轻点小黄球', '轻拨小幅滚动', '柔勾回原位']) {
    assert.equal(yarnBatchPrompt.includes(stepLabel), true, `玩毛线整批提示词缺少微幅闭环阶段: ${stepLabel}`);
  }
  for (const yk of ['yarn_0', 'yarn_1', 'yarn_2', 'yarn_3']) {
    const slot = POSE_SLOTS.find((s) => s.key === yk);
    const yp = buildSingleCellPrompt({ cellIndex: slot.index });
    assert.equal(yp.includes('红色'), false, `${yk} 单格提示词严禁残留“红色”`);
    assert.equal(yp.includes('明黄色/柠檬黄色小毛线球'), true);
    assert.equal(yp.includes('后半身屁股、后腿、背部与尾巴原地锁定不动'), true);
  }

  // 3. 完整跳跃 4 格与猫系笑眼招手提示词校验
  const fullJumpPrompt = buildBatchPrompt({ batchIndex: 7, catName: '团子', hasLockedRef: true });
  for (const [corner, phrase] of [
    ['左上蓄力下蹲', '重心明显压低'],
    ['右上小跳轻蹦', '小幅垂直轻蹦'],
    ['左下大跳飞跃', '舒展高弧跃起腾空飞跃'],
    ['右下稳健落地', '落地微屈四爪缓冲'],
  ]) {
    assert.equal(fullJumpPrompt.includes(corner), true, `完整跳跃提示词缺少 ${corner}`);
    assert.equal(fullJumpPrompt.includes(phrase), true, `完整跳跃提示词缺少关键姿态词 ${phrase}`);
  }

  const waveSlot = POSE_SLOTS.find((s) => s.key === 'wave');
  assert.equal(waveSlot.desc.includes('前爪抬至脸颊旁自然微弯'), true);
  assert.equal(waveSlot.desc.includes('温柔笑眼'), true);
  assert.equal(waveSlot.desc.includes('身躯端正坐稳不歪斜'), true);
  assert.equal(buildBatchPrompt({ batchIndex: 1 }).includes('温柔笑眼'), true);

  // 4. 多张真照参考按批指令同步补齐校验
  const fourTaggedPhotos = [
    { tag: 'front' },
    { tag: 'closeup' },
    { tag: 'right' },
    { tag: 'left' },
  ];
  const pBatch1 = buildBatchPrompt({ batchIndex: 0, catName: '三花', refPhotos: fourTaggedPhotos });
  assert.equal(pBatch1.includes('正脸真照与面部特写真照真实还原'), true);
  assert.equal(pBatch1.includes('毛色斑块、眼色与白袜细节'), true);

  const pSingle = buildSinglePosePrompt({ catName: '三花', refPhotos: [{ tag: 'closeup' }] });
  assert.equal(pSingle.includes('对照参考图中的面部特写真照真实还原面部毛色斑块、眼色与白袜细节'), true);

  const pWalkRight = buildBatchPrompt({ batchIndex: 2, catName: '三花', hasLockedRef: true, refPhotos: fourTaggedPhotos });
  assert.equal(pWalkRight.includes('对照参考图中的右侧身真照真实还原对应侧毛色斑块、眼色与白袜细节'), true);

  const pWalkLeft = buildBatchPrompt({ batchIndex: 6, catName: '三花', hasLockedRef: true, refPhotos: fourTaggedPhotos });
  assert.equal(pWalkLeft.includes('对照参考图中的左侧身真照真实还原对应侧毛色斑块、眼色与白袜细节'), true);
});

// ── 测试 3：多张真照按批拼图、32 格全自动静默统一大小、玩毛线/跳跃/招手舞台预览与接触阴影压合 ──

test('多张真照轻量单框与按批合成、全自动静默统一大小（提交前复核只发 frames）、舞台升级与接触阴影压合', async () => {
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
              { id: 'dahei', name: '内置模板', isTemplate: true, variants: [{ id: 'dahei', name: '大黑', poseCount: 12, thumbUrl: sampleDataUrl }] },
              { id: 'my-cats', name: '我的猫咪', isTemplate: false, variants: [{ id: 'tuanzi', name: '团子', poseCount: 32, color: '#5A6B5C', thumbUrl: sampleDataUrl }] },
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
    handleRefPhotoFiles,
    setRefPhotoTag,
    removeRefPhotoAt,
    clearAllRefPhotos,
    getCachedFootContact,
    computeSpriteBox,
    pickStageSprite,
    renderStageFrame,
  } = appMod;

  // 1. 验证多张真照参考（最多 4 张、4 种角度标签、1 张态单框零变重、2–4 张微缩图与按批参考图合成）
  assert.equal(MAX_REF_PHOTOS, 4);
  assert.deepEqual(PHOTO_TAG_OPTIONS.map((t) => t.id), ['front', 'closeup', 'right', 'left']);

  // 0 张态：单小框原样展示，微缩网格与标签栏全部隐藏
  assert.equal(doc.getElementById('ref-dropzone').hidden, false);
  assert.equal(doc.getElementById('ref-multi-grid').hidden, true);
  assert.equal(doc.getElementById('ref-tag-bar').hidden, true);
  assert.equal(doc.getElementById('ref-corner-tools').hidden, true);

  // 只传 1 张时：仍以原单小框清爽预览，标签栏默认收起（界面零变重），仅角落支持可选轻点设标签或补传
  await handleRefPhotoFiles([{ name: '三花正脸.png', type: 'image/png', size: 1024 }]);
  assert.equal(state.refPhotos.length, 1);
  assert.equal(doc.getElementById('ref-dropzone').hidden, false);
  assert.equal(doc.getElementById('img-ref-preview').hidden, false);
  assert.equal(doc.getElementById('ref-multi-grid').hidden, true);
  assert.equal(doc.getElementById('ref-tag-bar').hidden, true, '1 张态默认收起标签栏，绝不让界面变重');
  assert.equal(doc.getElementById('ref-corner-tools').hidden, false);

  // 点击角落轻标按钮展开标签，选“正脸”后自动收起并更新角标
  doc.getElementById('btn-ref-tag-toggle').click();
  assert.equal(doc.getElementById('ref-tag-bar').hidden, false);
  doc.getElementById('btn-ref-tag-front').click();
  assert.equal(state.refPhotos[0].tag, 'front');
  assert.equal(doc.getElementById('ref-tag-bar').hidden, true);
  assert.equal(doc.getElementById('btn-ref-tag-toggle').textContent, '正脸');

  // 再一次性补传 4 张（总计超出 4 张上限时自动截断至最多 4 张），紧凑展示 2×2 微缩图与标签栏
  await handleRefPhotoFiles([
    { name: 'closeup.png', type: 'image/png', size: 1024 },
    { name: 'right.png', type: 'image/png', size: 1024 },
    { name: 'left.png', type: 'image/png', size: 1024 },
    { name: 'overflow5.png', type: 'image/png', size: 1024 },
  ]);
  assert.equal(state.refPhotos.length, 4, '最多支持 4 张自家猫照');
  assert.equal(doc.getElementById('ref-dropzone').hidden, true);
  assert.equal(doc.getElementById('ref-multi-grid').hidden, false);
  assert.equal(doc.getElementById('ref-tag-bar').hidden, false);

  setRefPhotoTag(1, 'closeup');
  setRefPhotoTag(2, 'right');
  setRefPhotoTag(3, 'left');
  assert.deepEqual(state.refPhotos.map((p) => p.tag), ['front', 'closeup', 'right', 'left']);

  // 验证 composeReferencePngDataUrl 按批自动带入对应真照并写出准确卡片标题
  const demoImg = createSyntheticImage(64, 64);
  const lockedImgs = [0, 1, 2, 3].map(() => ({ img: createSyntheticImage(64, 64), label: '角色锁定基准' }));

  const beforeBatch1CtxCount = doc._canvasContexts.length;
  composeReferencePngDataUrl({ batchIndex: 0, catName: '三花', demoImg, userPhotos: state.refPhotos, lockedFrames: [] });
  const batch1RefCtx = doc._canvasContexts[beforeBatch1CtxCount];
  const batch1Texts = batch1RefCtx._ops.filter((o) => o.type === 'fillText').map((o) => o.text).join(' | ');
  assert.equal(batch1Texts.includes('正脸真照参考'), true, '第 1 批参考图应拼入正脸真照');
  assert.equal(batch1Texts.includes('面部特写真照参考'), true, '第 1 批参考图应拼入特写真照');
  assert.equal(batch1RefCtx._ops.filter((o) => o.type === 'drawImage').length, 3, '第 1 批应整洁拼入画风示范 + 2 张真照');

  const beforeRightCtxCount = doc._canvasContexts.length;
  composeReferencePngDataUrl({ batchIndex: 2, catName: '三花', demoImg, userPhotos: state.refPhotos, lockedFrames: lockedImgs });
  const rightWalkRefCtx = doc._canvasContexts[beforeRightCtxCount];
  const rightWalkTexts = rightWalkRefCtx._ops.filter((o) => o.type === 'fillText').map((o) => o.text).join(' | ');
  assert.equal(rightWalkTexts.includes('右侧身真照参考'), true, '第 3 批向右走应保留成品锁定并拼入右侧身真照参考');

  const beforeLeftCtxCount = doc._canvasContexts.length;
  composeReferencePngDataUrl({ batchIndex: 6, catName: '三花', demoImg, userPhotos: state.refPhotos, lockedFrames: lockedImgs });
  const leftWalkRefCtx = doc._canvasContexts[beforeLeftCtxCount];
  const leftWalkTexts = leftWalkRefCtx._ops.filter((o) => o.type === 'fillText').map((o) => o.text).join(' | ');
  assert.equal(leftWalkTexts.includes('左侧身真照参考'), true, '独立左走批次应保留成品锁定并拼入左侧身真照参考');

  // 单张移除与未标标签兜底校验
  removeRefPhotoAt(0);
  assert.equal(state.refPhotos.length, 3);
  clearAllRefPhotos();
  assert.equal(state.refPhotos.length, 0);
  const untaggedPick = selectReferencePhotosForBatch({
    batchIndex: 0,
    refPhotos: [{ id: 'a', tag: '' }, { id: 'b', tag: '' }, { id: 'c', tag: '' }],
  });
  assert.deepEqual(untaggedPick.map((p) => p.id), ['a', 'b'], '未标角度标签时按上传顺序兜底取前 2 张');

  // 2. 验证去尾爪底探测与地面接触阴影压合（groundY - 4.5 先画阴影再画猫身）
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

  const stageCv = doc.getElementById('live-cat-canvas');
  const stageCtx = stageCv.getContext('2d');

  for (const theme of ['light', 'dark']) {
    doc.documentElement.dataset.theme = theme;
    stageCtx._resetOps();
    assert.equal(renderStageFrame(stageCtx, 260, 176, 1000), true);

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
    const box = computeSpriteBox(catWithDroopingFlankTail, state.cells[0].bounds);
    const worldPawBottomY = drawOp.ty + (drawOp.dy + drawOp.dh * box.footYCore) * drawOp.scaleY;
    assert.ok(Math.abs(worldPawBottomY - groundY) < 0.5);
    assert.ok(worldPawBottomY > shadowOp.ty);
  }

  // 3. 验证仅有核心 12 格时的跳跃舞台：小跳绝不切大飞扑图 jump，大跳展示跃起与按方向镜像
  doc.getElementById('btn-goto-create').click();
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
  assert.equal(coreSmallHop.key, 'idle_open', '仅有核心 12 格时小跳轻蹦不得误切到大飞扑图 jump');
  const coreRightLeap = pickStageSprite(1550, 1.55, 260);
  assert.equal(coreRightLeap.jumpKind, 'leap');
  assert.equal(coreRightLeap.jumpStage, 'leap');
  assert.equal(coreRightLeap.key, 'jump');
  assert.equal(coreRightLeap.flip, false);
  const coreLeftMirroredLeap = pickStageSprite(3750, 3.75, 260);
  assert.equal(coreLeftMirroredLeap.jumpKind, 'leap');
  assert.equal(coreLeftMirroredLeap.jumpStage, 'leap');
  assert.equal(coreLeftMirroredLeap.key, 'jump');
  assert.equal(coreLeftMirroredLeap.flip, true, '向左大跳应按方向自动镜像');

  // 4. 验证 5 个平铺扩展动作胶囊、32 格全载入与舞台玩毛线/招手/完整跳跃丝滑试播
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
  assert.deepEqual(
    doc.getElementById('ext-batch-pills').children.map((b) => b.textContent),
    ['玩毛线4/4', '跟鼠标 4 向4/4', '跟鼠标 8 向4/4', '独立左走4/4', '完整跳跃4/4']
  );

  // 验证完整 32 格下跳跃舞台覆盖蓄力下蹲、小跳轻蹦、高弧飞跃（含镜像）、稳健落地 4 帧
  state.previewMode = 'jump';
  assert.equal(pickStageSprite(450, 0.45, 260).key, 'jump_hop', '有扩展跳跃帧时小跳应展示 jump_hop');
  assert.equal(pickStageSprite(1050, 1.05, 260).key, 'jump_crouch', '大跳起跳阶段应展示 jump_crouch');
  const extRightLeap = pickStageSprite(1550, 1.55, 260);
  assert.equal(extRightLeap.key, 'jump_leap');
  assert.equal(extRightLeap.flip, false);
  assert.equal(pickStageSprite(1980, 1.98, 260).key, 'jump_land', '大跳落地阶段应展示 jump_land');
  const extLeftLeap = pickStageSprite(3750, 3.75, 260);
  assert.equal(extLeftLeap.key, 'jump_leap');
  assert.equal(extLeftLeap.flip, true, '完整跳跃向左高弧飞跃应按方向镜像');

  // 验证招手舞台平滑 4 段（端坐起手 → 轻抬停留微呼吸 → 笑眼轻眨 → 柔和落回端坐），且全程零旋转摇摆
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
    assert.equal(catOp.rot, 0, `招手模式在 ${sampleMs}ms 严禁出现整身纸片摇摆旋转`);
  }

  // 验证玩毛线舞台均匀弹性 4 帧节拍，全程零旋转与零水平跳变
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
  assert.equal(new Set(yarnCenterXs).size, 1, '玩毛线原地锁定闭环期间猫身基准中心不得发生生硬水平跳变');

  // 遍历全部 32 个槽位与 10 种试播模式验证零报错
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

  // 5. 验证全自动静默统一大小：单格替换、逐批切分与提交前自动复核（且 commit-batches 只发 frames）
  const fakePngFile = { name: 'single-pose.png', type: 'image/png', size: 1024 };
  apiCalls.length = 0;

  doc.getElementById('pose-cell-0').click();
  await doc.getElementById('pose-cell-0').ondrop({ preventDefault() {}, dataTransfer: { files: [fakePngFile] } });
  await new Promise((r) => setTimeout(r, 35));
  assert.equal(apiCalls.some((c) => c.path === '/api/workshop/cutout'), true, '单格替换应调用 /api/workshop/cutout');
  const singleCellNormCall = apiCalls.find((c) => c.path === '/api/workshop/normalize-poses');
  assert.ok(singleCellNormCall, '单格替换后必须自动静默调用 /api/workshop/normalize-poses');
  assert.equal(singleCellNormCall.body.poses.length, 32, '单格替换自动统一大小应拉齐全部 32 个已就位帧');
  assert.equal(doc.getElementById('poses-norm-note').textContent, '已自动统一大小');

  // 模拟提交前存在未统一帧（直接写入未统一 dataUrl），点击主提交按钮应先自动复核 normalize-poses，再提交且只发 frames
  apiCalls.length = 0;
  state.cells[4].dataUrl = `${sampleDataUrl}#unnormalized-wave`;
  doc.getElementById('inp-cat-name').value = '团子';
  doc.getElementById('btn-commit-main').click();
  await new Promise((r) => setTimeout(r, 45));

  const preCommitNormIdx = apiCalls.findIndex((c) => c.path === '/api/workshop/normalize-poses');
  const commitIdx = apiCalls.findIndex((c) => c.path === '/api/workshop/commit-batches');
  assert.ok(preCommitNormIdx >= 0 && preCommitNormIdx < commitIdx, '提交前检测到未统一帧时必须先静默完成 normalize-poses 再提交');
  const commitCall = apiCalls[commitIdx];
  assert.equal(Object.keys(commitCall.body.frames).length, 32, '提交载荷应完整包含 32 格已统一动作帧');
  assert.equal(commitCall.body.frames.wave.includes('#norm-wave'), true, '提交的帧数据应为自动统一后的结果');
  assert.equal('poses' in commitCall.body, false, 'P0 门禁：commit-batches 只能发送 frames，绝不重复传 poses 数组');

  // 新建猫咪测试单格剪贴板粘贴（1 张帧也自动调用 normalize-poses），再逐批切分全部 8 批（3 核心 + 5 扩展）
  doc.getElementById('btn-goto-create').click();
  apiCalls.length = 0;
  doc.getElementById('pose-cell-4').click();
  doc.getElementById('btn-cell-paste').click();
  await new Promise((r) => setTimeout(r, 10));
  for (const fn of globalThis.window.listeners.get('paste') || []) {
    fn({ preventDefault() {}, clipboardData: { files: [fakePngFile] } });
  }
  await new Promise((r) => setTimeout(r, 35));
  const pasteNormCalls = apiCalls.filter((c) => c.path === '/api/workshop/normalize-poses');
  assert.equal(pasteNormCalls.length, 1, '单格粘贴（仅 1 张帧已就位时）也应自动静默调用 /api/workshop/normalize-poses');
  assert.equal(pasteNormCalls[0].body.poses.length, 1);

  doc.getElementById('btn-goto-create').click();
  apiCalls.length = 0;
  for (let b = 0; b < BATCH_META.length; b++) {
    if (b < 3) doc.getElementById('batch-tabs').children[b].click();
    else doc.getElementById('ext-batch-pills').children[b - 3].click();
    await doc.getElementById('batch-dropzone').ondrop({ preventDefault() {}, dataTransfer: { files: [fakePngFile] } });
    await new Promise((r) => setTimeout(r, 30));
  }
  assert.equal(state.cells.filter((c) => Boolean(c.img)).length, 32, '新建猫咪切完 8 批后 32 格应全部就位');
  const sliceNormCalls = apiCalls.filter((c) => c.path === '/api/workshop/normalize-poses');
  assert.equal(sliceNormCalls.length, 8, '每批贴完后均应自动静默调用 1 次 /api/workshop/normalize-poses');
  assert.equal(sliceNormCalls[7].body.poses.length, 32);

  // 30 秒单图速成链路不回归
  doc.getElementById('btn-mode-single').click();
  assert.equal(state.createMode, 'single');
  await doc.getElementById('single-dropzone').ondrop({ preventDefault() {}, dataTransfer: { files: [fakePngFile] } });
  await new Promise((r) => setTimeout(r, 25));
  assert.ok(state.singleCat.img);
  doc.getElementById('inp-cat-name').value = '奶糖';
  doc.getElementById('btn-commit-main').click();
  await new Promise((r) => setTimeout(r, 25));
  assert.equal(apiCalls.some((c) => c.path === '/api/workshop/import-cat' && c.body?.name === '奶糖'), true);

  // 采样代表色自动忽略 #FF00FF 纯品红背景像素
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
