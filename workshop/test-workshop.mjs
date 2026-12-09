// MeowPet 2.0 猫咪工坊离线回归测试：去尾爪底接触阴影压合、极简无框扩展动作栏、纯品红禁影提示词与 28 格全链路接口校验

import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import {
  STYLE_PRESETS,
  CHROMA_BG_RULE,
  BATCH_META,
  POSE_SLOTS,
  PREVIEW_MODES,
  buildBatchPrompt,
  buildSingleCellPrompt,
  buildSinglePosePrompt,
  buildSingleCatPrompt,
  sampleDominantCatColor,
} from './prompt-kit.js';

const WORKSHOP_DIR = path.dirname(fileURLToPath(import.meta.url));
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

function createCanvas2DMock(canvasEl) {
  let pixelBuf = null;
  const stack = [];
  let curTransform = { tx: 0, ty: 0, sx: 1, sy: 1, rot: 0, alpha: 1, fillStyle: '#000' };
  const ops = [];

  return {
    _ops: ops,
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
        alpha: curTransform.alpha,
      });
    },
    getImageData(x, y, w, h) {
      const data = pixelBuf && pixelBuf.length === w * h * 4 ? pixelBuf : new Uint8ClampedArray(w * h * 4);
      return { data, width: w, height: h };
    },
  };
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
    if (!this._ctx2d) this._ctx2d = createCanvas2DMock(this);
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

  // 从 index.html 提取所有带 id / data-tab / data-palette / data-temp / data-hydration / data-bedtime / data-gate / data-cell-* 的真实节点
  const tagRe = /<([a-zA-Z0-9]+)\s+([^>]*?)>/g;
  const parentBySeg = new Map();
  let currentContainer = doc.body;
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
    const valMatch = attrText.match(/\bvalue="([^"]*)"/);
    if (valMatch) el.value = valMatch[1];
    for (const dm of attrText.matchAll(/\b(data-[a-z-]+)="([^"]*)"/g)) {
      el.setAttribute(dm[1], dm[2]);
    }
    if (el._id && el._id.startsWith('seg-')) parentBySeg.set(el._id, el);
    if (el.dataset.temp && parentBySeg.has('seg-temperament')) parentBySeg.get('seg-temperament').appendChild(el);
    else if (el.dataset.hydration && parentBySeg.has('seg-hydration')) parentBySeg.get('seg-hydration').appendChild(el);
    else if (el.dataset.bedtime && parentBySeg.has('seg-bedtime')) parentBySeg.get('seg-bedtime').appendChild(el);
    else if (el.dataset.gate && parentBySeg.has('seg-safety-gate')) parentBySeg.get('seg-safety-gate').appendChild(el);
    else currentContainer.appendChild(el);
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
    addEventListener() {},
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
    readAsDataURL() {
      this.result = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/iZk9HQAAAABJRU5ErkJggg==';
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

// ── 测试 1：UI 去 AI Slop、无框单行扩展动作切换栏与全站零紫色门禁 ────────────

test('工坊 UI 去 AI Slop 与零紫色门禁：彻底移除“鲜活进阶包/进阶包 A..C”，保留莫兰迪亮暗双模', () => {
  const html = readWorkshopFile('index.html');
  const css = readWorkshopFile('styles.css');
  const appJs = readWorkshopFile('app.js');
  const promptJs = readWorkshopFile('prompt-kit.js');

  const bannedJargon = [
    '鲜活进阶包',
    '进阶包 A',
    '进阶包 B',
    '进阶包 B+',
    '进阶包 C',
    '进阶包',
    'opt-pill',
    'fold-adv-packs',
    'fold-adv-grid',
  ];

  for (const [name, content] of [['index.html', html], ['styles.css', css], ['app.js', appJs], ['prompt-kit.js', promptJs]]) {
    for (const bad of bannedJargon) {
      assert.equal(content.includes(bad), false, `${name} 仍残留禁用黑话或旧嵌套折叠盒标识: "${bad}"`);
    }
  }

  // 验证单行无外框扩展动作栏结构（非 <details> 卡片套卡片）
  assert.equal(html.includes('id="ext-batch-bar"'), true, 'index.html 缺少极简扩展动作切换栏 #ext-batch-bar');
  assert.equal(html.includes('>扩展动作<'), true, 'index.html 缺少左侧“扩展动作”小字标签');
  assert.equal(html.includes('id="ext-batch-pills"'), true, 'index.html 缺少扩展动作胶囊容器 #ext-batch-pills');
  assert.equal(/<details[^>]*ext-batch/i.test(html), false, '扩展动作栏严禁使用 <details> 折叠嵌套盒');
  assert.equal(/<details[^>]*ext-poses/i.test(html), false, '右侧扩展槽位区严禁使用 <details> 折叠嵌套盒');

  // 验证核心 3 批与右侧 4 枚扩展胶囊精确中文名
  assert.deepEqual(BATCH_META.filter((b) => b.isCore).map((b) => b.subtitle), ['静态陪伴', '互动反馈', '走路步态']);
  assert.deepEqual(BATCH_META.filter((b) => !b.isCore).map((b) => b.shortPill), ['玩毛线', '跟鼠标 4 向', '跟鼠标 8 向', '独立左走']);

  // 验证工坊界面 CSS / HTML / app.js 严禁任何紫色或 #FF00FF（#FF00FF 仅允许出现在 prompt-kit.js 的生图指令文本中）
  const purpleRe = /#ff00ff|#8b5cf6|#a855f7|#7c3aed|#6366f1|#9333ea|#c026d3|#d946ef|\bpurple\b|\bviolet\b|\bmagenta\b|\bindigo\b/i;
  assert.equal(purpleRe.test(css), false, 'workshop/styles.css 严禁包含任何紫色或 #FF00FF');
  assert.equal(purpleRe.test(html), false, 'workshop/index.html 严禁包含任何紫色或 #FF00FF');
  assert.equal(purpleRe.test(appJs), false, 'workshop/app.js 严禁包含任何紫色或 #FF00FF');
  assert.equal(promptJs.includes('#FF00FF'), true, 'prompt-kit.js 必须包含给生图模型的 #FF00FF 纯品红色键指令');

  // 验证浅色/深色双模与 4 套莫兰迪主题变量齐全
  for (const token of ['--l-bg', '--d-bg', '--l-accent: #5A6B5C', '--d-accent: #9EB5A1', 'data-palette="clay"', 'data-palette="slate"', 'data-palette="pebble"', 'data-theme="dark"', 'data-theme="light"']) {
    assert.equal(css.includes(token), true, `styles.css 缺少亮暗双模或莫兰迪配色定义: ${token}`);
  }
});

// ── 测试 2：生图提示词全面重写校验（#FF00FF 禁影、2D 毛毡、换脚走路、左向玩毛线、正面微侧跳跃） ──

test('生图提示词重写校验：纯品红 #FF00FF 禁阴影、2D 扁平毛毡、左右换脚步态、锁定左向玩毛线与正面微侧跳跃', () => {
  const expectedBgRule = '纯平涂纯品红背景（精确色号 #FF00FF），整张画布背景完全均匀纯平，绝无渐变、绝无地面或桌面、绝无任何投影或阴影、绝无环境反光，猫咪边缘干净闭合';
  assert.equal(CHROMA_BG_RULE, expectedBgRule);

  // (a) STYLE_PRESETS felt 必须为 2D 扁平毛毡贴纸插画风，防 3D 棚拍地面阴影
  const felt = STYLE_PRESETS.find((s) => s.id === 'felt');
  assert.ok(felt);
  assert.equal(felt.shortStyle, '2D扁平毛毡贴纸插画风，柔和短绒毛毡肌理、清晰闭合轮廓、纯平背景绝无地面与投影');

  // 所有 7 批四格指令、28 格单格重绘指令、单图速成指令均须包含 #FF00FF 禁影规范，且绝无旧浅灰绿背景词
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
      assert.equal(/浅灰绿|浅雾蓝/.test(p), false, `第 ${b} 批仍残留旧背景描述`);
    }
  }

  for (let c = 0; c < POSE_SLOTS.length; c++) {
    const cp = buildSingleCellPrompt({ cellIndex: c, styleId: 'felt', traits: '白毛绿眼' });
    assert.equal(cp.includes(expectedBgRule), true, `单格 ${c} (${POSE_SLOTS[c].key}) 缺少 #FF00FF 禁影规则`);
    assert.equal(cp.includes(felt.shortStyle), true, `单格 ${c} 未完整带入 2D 扁平毛毡防投影风格词`);
    assert.equal(/浅灰绿|浅雾蓝/.test(cp), false);
  }

  const sp1 = buildSinglePosePrompt({ catName: '年糕', styleId: 'felt', traits: '三花白爪', hasPhoto: true });
  const sp2 = buildSingleCatPrompt({ catName: '煤球', styleId: 'dahei', hasPhoto: false });
  assert.equal(sp1.includes(expectedBgRule), true);
  assert.equal(sp2.includes(expectedBgRule), true);
  assert.equal(/浅灰绿|浅雾蓝/.test(sp1), false);

  // (b) 第 3 批向右走与扩展动作独立左走：对角交替换脚 + 尾巴保持同一水平高度
  const walkRightPrompt = buildBatchPrompt({ batchIndex: 2, catName: '大黑', hasLockedRef: true });
  assert.equal(walkRightPrompt.includes('严格按对角步态左右前爪交替迈步，绝不重复迈同一只前爪导致瘸腿！'), true);
  assert.equal(walkRightPrompt.includes('背部与尾巴全程保持同一水平高度仅微幅轻摆（严禁某一格突然高竖尾巴或压低）'), true);
  assert.equal(walkRightPrompt.includes('左上纯侧面朝右迈步①：右前爪向前大步迈出着地、左后爪向前跨出，左前爪与右后爪向后蹬地（宽剪刀步），尾巴自然水平微翘'), true);
  assert.equal(walkRightPrompt.includes('右上纯侧面朝右迈步②：右前爪垂直撑地承重，左前爪收于胸下准备前迈，后腿交错过渡，头身大小与尾巴高度与左上格完全一致'), true);
  assert.equal(walkRightPrompt.includes('左下纯侧面朝右迈步③（必须换脚！）：换成左前爪向前大步迈出着地、右后爪向前跨出，右前爪与左后爪向后蹬地（与左上格严格左右互换），尾巴保持同一水平高度'), true);
  assert.equal(walkRightPrompt.includes('右下纯侧面朝右迈步④：左前爪垂直撑地承重，右前爪收于胸下过渡回左上格，头身大小与尾巴高度与前三格完全一致'), true);

  const walkLeftPrompt = buildBatchPrompt({ batchIndex: 6, catName: '三花', hasLockedRef: true });
  assert.equal(walkLeftPrompt.includes('四格均为纯正侧面朝左、真实还原身体左侧不对称花纹'), true);
  assert.equal(walkLeftPrompt.includes('严格按对角步态左右前爪交替迈步，绝不重复迈同一只前爪导致瘸腿！'), true);
  assert.equal(walkLeftPrompt.includes('背部与尾巴全程保持同一水平高度'), true);
  assert.equal(walkLeftPrompt.includes('左前爪向前大步迈出着地'), true);
  assert.equal(walkLeftPrompt.includes('必须换脚！'), true);
  assert.equal(walkLeftPrompt.includes('换成右前爪向前大步迈出着地'), true);

  // (c) 玩毛线：锁定画面右侧、始终面向左不掉头不躺倒、同一颗红毛线球循环
  const yarnPrompt = buildBatchPrompt({ batchIndex: 3, catName: '团子', hasLockedRef: true });
  assert.equal(yarnPrompt.includes('连贯硬要求：四格中猫咪始终位于画面右侧、身体朝向严格保持向左（绝不左右掉头、绝不突然躺倒翻滚！），同一颗红色小毛线球始终在猫咪左前方地面小幅来回移动，四格体型比例完全一致且首尾自然循环。'), true);
  assert.equal(yarnPrompt.includes('左上位于画面右侧面向左半伏坐定，低头盯紧左前方地面红色小毛线球，左前爪微抬蓄力准备轻拍'), true);
  assert.equal(yarnPrompt.includes('右上仍在画面右侧面向左微倾身，左前爪向前轻拍碰触左前方的红色小毛线球'), true);
  assert.equal(yarnPrompt.includes('左下仍在画面右侧面向左，左前爪拨动红色小毛线球向左滚出半个身位，身子前探伸爪追拨（仍面向左不离场）'), true);
  assert.equal(yarnPrompt.includes('右下仍在画面右侧面向左，用左前爪将红色小毛线球轻巧勾回左前方原位，准备衔接左上格循环（不躺倒不掉头）'), true);

  // (d) 跳跃动作：正面微侧向上轻盈跃起（兼容直跳与左右镜像）
  const expectedJump = '正面微侧向上轻盈跃起（面向镜头略偏右侧约15度，双前爪欢快举起、双后爪自然微收腾空，姿态圆润可爱，正向跃起与左右镜像都很自然）';
  const jumpSlot = POSE_SLOTS.find((s) => s.key === 'jump');
  assert.equal(jumpSlot.desc, expectedJump);
  assert.equal(jumpSlot.singleDesc, expectedJump);
  assert.equal(buildBatchPrompt({ batchIndex: 1 }).includes(expectedJump), true);
  assert.equal(buildSingleCellPrompt({ cellIndex: jumpSlot.index }).includes(expectedJump), true);
});

// ── 测试 3：去尾爪底基线探测 + 接触阴影压合前后层级校验 + 28 格全链路交互与接口测试 ──

test('去尾爪底探测、接触阴影压合（groundY - 4.5 先画阴影再画猫）与 28 格交互/接口全链路测试', async () => {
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
            settings: { packId: 'dahei', variantId: 'dahei', temperament: 'daily', mainScale: 1, subagentScale: 0.75 },
            pendingApprovals: [],
            packs: [
              { id: 'dahei', name: '内置模板', isTemplate: true, variants: [{ id: 'dahei', name: '大黑', poseCount: 12, thumbUrl: sampleDataUrl }] },
              { id: 'my-cats', name: '我的猫咪', isTemplate: false, variants: [{ id: 'tuanzi', name: '团子', poseCount: 28, color: '#5A6B5C', thumbUrl: sampleDataUrl }] },
            ],
          };
        },
      };
    }
    if (reqPath === '/api/workshop/batch-slice') {
      const cells = (body.keys || []).map((k, idx) => ({
        slot: idx,
        key: k,
        previewBase64: sampleDataUrl,
      }));
      return { ok: true, status: 200, async json() { return { ok: true, batchIndex: body.batchIndex, dominantColor: '#5A6B5C', cells }; } };
    }
    if (reqPath === '/api/workshop/refine-cell') {
      return { ok: true, status: 200, async json() { return { ok: true, previewBase64: sampleDataUrl }; } };
    }
    if (reqPath === '/api/workshop/normalize-poses') {
      const list = Array.isArray(body.poses)
        ? body.poses.map((it) => ({ key: it.key, imageBase64: sampleDataUrl, scaleApplied: 1 }))
        : Object.keys(body.frames || {}).map((k) => ({ key: k, imageBase64: sampleDataUrl, scaleApplied: 1 }));
      return { ok: true, status: 200, async json() { return { ok: true, poses: list }; } };
    }
    if (reqPath === '/api/workshop/commit-batches' || reqPath === '/api/workshop/import-cat') {
      return { ok: true, status: 200, async json() { return { ok: true, packId: 'my-cats', variantId: 'tuanzi' }; } };
    }
    if (reqPath.startsWith('/api/workshop/cat-poses')) {
      const frames = Object.fromEntries(POSE_SLOTS.map((s) => [s.key, sampleDataUrl]));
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
  const { state, probeFootContact, getCachedFootContact, computeSpriteBox, renderStageFrame } = appMod;

  // 1. 验证去尾爪底基线探测（含侧翼低垂长尾 + 身下细卷尾 + 一次性缓存）
  const catWithDroopingFlankTail = createSyntheticImage(96, 104, ({ fillRect }) => {
    // 头部与躯干：x=26..63, y=18..74；双爪：x=30..59, y=75..81（真实爪底应在 y=81 -> 82/104 ≈ 0.788）
    fillRect(26, 18, 38, 57, [90, 107, 92, 255]);
    fillRect(30, 75, 11, 7, [90, 107, 92, 255]);
    fillRect(48, 75, 11, 7, [90, 107, 92, 255]);
    // 右侧低垂细长尾巴一路垂到 y=99（比猫爪低 18px）
    fillRect(67, 72, 7, 28, [90, 107, 92, 255]);
  });

  const m1 = getCachedFootContact(catWithDroopingFlankTail, 0, 0, 96, 104, false);
  assert.equal(catWithDroopingFlankTail._probeDraws, 1, '首次探测应执行 1 次离线扫描');
  const m1Cached = getCachedFootContact(catWithDroopingFlankTail, 0, 0, 96, 104, false);
  assert.equal(catWithDroopingFlankTail._probeDraws, 1, '重复读取同一动作图必须命中一次性缓存，不重复扫描');
  assert.deepEqual(m1Cached, m1);

  // 真实爪底应在 82/104 ≈ 0.788（远小于尾巴尖 100/104 = 0.961），且 footR 排除右侧 x=67..73 垂尾
  assert.ok(Math.abs(m1.footYCore - (82 / 104)) <= 0.025, `去尾爪底 footYCore 应锁定猫爪 (~0.788)，实际=${m1.footYCore}`);
  assert.ok(m1.footL >= 0.25 && m1.footL <= 0.35, `footL 应贴合左爪起点 (~0.31)，实际=${m1.footL}`);
  assert.ok(m1.footR >= 0.56 && m1.footR <= 0.66, `footR 应排除右侧垂尾并贴合右爪终点 (~0.61)，实际=${m1.footR}`);

  // 对比宽卧姿猫咪（趴卧/熟睡）爪宽跨度明显大于窄端坐猫咪
  const wideSleepingCat = createSyntheticImage(192, 208, ({ fillRect }) => {
    fillRect(28, 96, 136, 82, [110, 120, 112, 255]); // y=96..177, x=28..163
  });
  const narrowSittingCat = createSyntheticImage(192, 208, ({ fillRect }) => {
    fillRect(68, 52, 56, 126, [110, 120, 112, 255]); // y=52..177, x=68..123
  });

  // 放入舞台并检验接触阴影中心 groundY - 4.5、径向渐变通透度及“先画阴影、后画猫咪贴图”层级
  doc.getElementById('panel-create').hidden = false;
  state.createMode = 'batches';
  state.previewMode = 'idle';
  state.bounceAt = 0;
  state.cells[0] = {
    baseUrl: sampleDataUrl, dataUrl: sampleDataUrl,
    img: catWithDroopingFlankTail, bounds: { empty: false, sx: 0, sy: 0, sw: 96, sh: 104 },
    dx: 0, dy: 0, scale: 1, flipX: false,
  };

  const stageCv = doc.getElementById('live-cat-canvas');
  const stageCtx = stageCv.getContext('2d');

  for (const theme of ['light', 'dark']) {
    doc.documentElement.dataset.theme = theme;
    stageCtx._resetOps();
    const rendered = renderStageFrame(stageCtx, 260, 176, 1000);
    assert.equal(rendered, true);

    const gradIdx = stageCtx._ops.findIndex((op) => op.type === 'createRadialGradient');
    const shadowFillIdx = stageCtx._ops.findIndex((op) => op.type === 'fill' && op.fillStyle?.kind === 'radial-gradient');
    const catDrawIdx = stageCtx._ops.findIndex((op) => op.type === 'drawImage');

    assert.ok(gradIdx >= 0 && shadowFillIdx > gradIdx, `${theme} 模式下必须使用 createRadialGradient 绘制柔化接触阴影`);
    assert.ok(shadowFillIdx < catDrawIdx, `${theme} 模式下接触阴影必须严格在 ctx.drawImage 之前绘制（主体压住阴影）`);
    assert.equal(stageCtx._ops.some((op) => op.type === 'ellipse'), false, '严禁再使用旧版生硬悬浮椭圆阴影');

    const shadowOp = stageCtx._ops[shadowFillIdx];
    const groundY = 156;
    assert.ok(Math.abs(shadowOp.ty - (groundY - 4.5)) < 0.01, `接触阴影中心应上收至 groundY - 4.5 (151.5)，实际=${shadowOp.ty}`);

    const drawOp = stageCtx._ops[catDrawIdx];
    const box = computeSpriteBox(catWithDroopingFlankTail, state.cells[0].bounds);
    // 在 drawStageCat 中，世界坐标爪底 Y = ty + (dy + dh * footYCore) * scaleY，当 liftY=0 时应精确落在 groundY=156
    const worldPawBottomY = drawOp.ty + (drawOp.dy + drawOp.dh * box.footYCore) * drawOp.scaleY;
    assert.ok(Math.abs(worldPawBottomY - groundY) < 0.5, `去尾后的真实爪底应稳稳落在 groundY (${groundY})，实际=${worldPawBottomY}`);
    assert.ok(worldPawBottomY > shadowOp.ty, '猫咪爪底必须压在接触阴影中心 (groundY - 4.5) 下方实现压合');
  }

  // 验证阴影宽度跟随 footL..footR 跨度动态变化
  state.cells[0].img = narrowSittingCat;
  state.cells[0].bounds = { empty: false, sx: 0, sy: 0, sw: 192, sh: 208 };
  stageCtx._resetOps();
  renderStageFrame(stageCtx, 260, 176, 1200);
  const narrowRx = stageCtx._ops.find((op) => op.type === 'fill' && op.fillStyle?.kind === 'radial-gradient').sx;

  state.cells[0].img = wideSleepingCat;
  stageCtx._resetOps();
  renderStageFrame(stageCtx, 260, 176, 1200);
  const wideRx = stageCtx._ops.find((op) => op.type === 'fill' && op.fillStyle?.kind === 'radial-gradient').sx;
  assert.ok(wideRx > narrowRx + 10, `宽卧姿阴影半径 (${wideRx.toFixed(1)}) 应明显宽于窄坐姿 (${narrowRx.toFixed(1)})`);

  // 2. 验证新 UI 扩展动作胶囊切换（未补画时极简无计数，补画后显示 4/4）与全部 28 格交互及接口闭环
  doc.getElementById('btn-goto-create').click();
  const extPillsInit = doc.getElementById('ext-batch-pills').children;
  assert.equal(extPillsInit.length, 4);
  assert.deepEqual(extPillsInit.map((b) => b.textContent), ['玩毛线', '跟鼠标 4 向', '跟鼠标 8 向', '独立左走']);

  // 模拟通过 /api/workshop/cat-poses 载入拥有全部 28 格动作的猫咪进入精修台
  await new Promise((r) => setTimeout(r, 20));
  const galleryButtons = doc.getElementById('gallery-list').querySelectorAll('.refine-jump-btn');
  assert.ok(galleryButtons.length >= 1, '陈列馆应渲染精修动作入口按钮');
  galleryButtons[galleryButtons.length - 1].click();
  await new Promise((r) => setTimeout(r, 40));

  const filledCount = state.cells.filter((c) => Boolean(c.img)).length;
  assert.equal(filledCount, 28, '28 格核心+扩展动作应全部载入就绪');

  // 补画满 4 格后，扩展胶囊仅显示极克制的 4/4 完成计数
  const extPillsLoaded = doc.getElementById('ext-batch-pills').children;
  assert.deepEqual(
    extPillsLoaded.map((b) => b.textContent),
    ['玩毛线4/4', '跟鼠标 4 向4/4', '跟鼠标 8 向4/4', '独立左走4/4']
  );

  // 逐一切换核心 3 批 + 4 个扩展动作胶囊，并逐格点选全部 28 个动作格校验标题零黑话
  const coreTabs = doc.getElementById('batch-tabs').children;
  assert.equal(coreTabs.length, 3);
  for (let b = 0; b < 3; b++) {
    coreTabs[b].click();
    assert.equal(state.activeBatch, b);
  }
  for (let eb = 0; eb < 4; eb++) {
    doc.getElementById('ext-batch-pills').children[eb].click();
    assert.equal(state.activeBatch, eb + 3);
    assert.equal(state.activeExtBatch, eb + 3);
  }

  for (let idx = 0; idx < POSE_SLOTS.length; idx++) {
    const slot = POSE_SLOTS[idx];
    if (!slot.isCore) {
      const extIdx = slot.batch - 3;
      doc.getElementById('ext-right-pills').children[extIdx].click();
    }
    const cellBtn = doc.getElementById(`pose-cell-${idx}`);
    assert.ok(cellBtn, `槽位按钮 #pose-cell-${idx} (${slot.key}) 必须可交互`);
    cellBtn.click();
    assert.equal(state.selectedCell, idx);
    const refTitle = doc.getElementById('refiner-title').textContent;
    assert.equal(refTitle.includes('进阶包'), false, `第 ${idx} 格精修标题不得包含黑话: ${refTitle}`);
    assert.equal(refTitle.includes(slot.full), true);
  }

  // 测试单格微调（平移、缩放、水平翻转、洋葱皮参考）与一键统一 28 格大小
  doc.getElementById('pose-cell-0').click();
  doc.getElementById('btn-onion-ref').click();
  assert.equal(state.showOnionRef, true);
  doc.querySelector('[data-cell-nudge]').click();
  doc.querySelector('[data-cell-scale]').click();
  doc.getElementById('btn-cell-flip').click();
  await new Promise((r) => setTimeout(r, 30));
  assert.equal(apiCalls.some((c) => c.path === '/api/workshop/refine-cell'), true);

  doc.getElementById('btn-normalize-poses').click();
  await new Promise((r) => setTimeout(r, 40));
  const normCall = apiCalls.find((c) => c.path === '/api/workshop/normalize-poses');
  assert.ok(normCall, '应成功调用 /api/workshop/normalize-poses');
  assert.equal(normCall.body.poses.length, 28, '一键统一大小应覆盖全部 28 个已就位动作格');

  // 遍历全部 10 种试播模式（含 8 向鼠标跟随、步态行走、玩毛线、跳跃、拎起、熟睡）验证渲染零报错
  state.stagePointer = { active: true, x: 210, y: 36 };
  for (let i = 0; i < PREVIEW_MODES.length; i++) {
    doc.getElementById('stage-motion-bar').children[i].click();
    assert.equal(state.previewMode, PREVIEW_MODES[i].id);
    assert.equal(renderStageFrame(stageCtx, 260, 176, 2000 + i * 230), true);
  }

  // 提交全部 28 格动作到桌面 (/api/workshop/commit-batches)
  doc.getElementById('inp-cat-name').value = '团子';
  doc.getElementById('btn-commit-main').click();
  await new Promise((r) => setTimeout(r, 40));
  const commitCall = apiCalls.find((c) => c.path === '/api/workshop/commit-batches');
  assert.ok(commitCall, '应成功提交 /api/workshop/commit-batches');
  assert.equal(Object.keys(commitCall.body.frames).length, 28, '提交载荷应完整包含 28 格动作帧');

  // 验证新建猫咪后逐批拖放切分全部 7 批（7 × 4 = 28 格，/api/workshop/batch-slice）及 30 秒单图速成模式（/api/workshop/preview-cat + import-cat）
  doc.getElementById('btn-goto-create').click();
  const fakePngFile = { name: 'sheet.png', type: 'image/png', size: 1024 };
  for (let b = 0; b < BATCH_META.length; b++) {
    if (b < 3) doc.getElementById('batch-tabs').children[b].click();
    else doc.getElementById('ext-batch-pills').children[b - 3].click();
    await doc.getElementById('batch-dropzone').ondrop({ preventDefault() {}, dataTransfer: { files: [fakePngFile] } });
    await new Promise((r) => setTimeout(r, 25));
  }
  assert.equal(state.cells.filter((c) => Boolean(c.img)).length, 28, '通过 batch-slice 逐批切分后 28 格必须全部填满');

  doc.getElementById('btn-mode-single').click();
  assert.equal(state.createMode, 'single');
  await doc.getElementById('single-dropzone').ondrop({ preventDefault() {}, dataTransfer: { files: [fakePngFile] } });
  await new Promise((r) => setTimeout(r, 25));
  assert.ok(state.singleCat.img, '单图速成模式应载入去底预览图');
  doc.getElementById('inp-cat-name').value = '奶糖';
  doc.getElementById('btn-commit-main').click();
  await new Promise((r) => setTimeout(r, 25));
  assert.equal(apiCalls.some((c) => c.path === '/api/workshop/import-cat' && c.body?.name === '奶糖'), true);

  // 采样代表色必须自动忽略 #FF00FF 纯品红背景像素
  const magentaBgOrangeCat = createSyntheticImage(28, 28, ({ fillRect }) => {
    fillRect(0, 0, 28, 28, [255, 0, 255, 255]);
    fillRect(9, 9, 10, 10, [216, 142, 78, 255]);
  });
  const sampledHex = sampleDominantCatColor(magentaBgOrangeCat, '#5A6B5C');
  assert.notEqual(sampledHex.toLowerCase(), '#ff00ff');
  const rVal = parseInt(sampledHex.slice(1, 3), 16);
  const gVal = parseInt(sampledHex.slice(3, 5), 16);
  const bVal = parseInt(sampledHex.slice(5, 7), 16);
  assert.ok(rVal > gVal && gVal > bVal, `主色采样应忽略 #FF00FF 背景并提取暖橘毛色，实际=${sampledHex}`);
});
