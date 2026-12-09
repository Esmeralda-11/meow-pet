// MeowPet 2.0 猫咪工坊：动作规格、防对称花纹短指令、客户端预设、本地参考图合成与通用图像 DOM 工具

export const STYLE_PRESETS = [
  { id: 'dahei', label: '像大黑卡通', shortStyle: 'Q萌圆润扁平卡通风，线条干净利落' },
  { id: 'watercolor', label: '暖系水彩', shortStyle: '治愈暖系绘本水彩风，笔触柔和温暖' },
  { id: 'felt', label: '软萌毛毡', shortStyle: '蓬松羊毛毡手作玩偶风，圆滚立体软萌' },
  { id: 'pixel', label: '复古像素', shortStyle: '精致16位复古像素贴纸风，轮廓清脆' },
  { id: 'custom', label: '自定义词', shortStyle: '' },
];

export const BATCH_META = [
  {
    index: 0, shortTitle: '第 1 批', subtitle: '端坐与左右走', title: '第 1 批 · 端坐与左右走',
    guideNew: '下载参考图并复制指令 → 发给豆包 / 即梦 / ChatGPT / Gemini → 贴回四格图',
  },
  {
    index: 1, shortTitle: '第 2 批', subtitle: '互动与动态', title: '第 2 批 · 互动与动态',
    guideLocked: '已用第 1 批成品锁定花纹 → 下载锁定图并复制指令生图 → 贴回四格图',
    guideUnlocked: '建议先完成第 1 批锁定花纹，或直接下载参考图生图 → 贴回四格图',
  },
  {
    index: 2, shortTitle: '第 3 批', subtitle: '陪伴与小憩', title: '第 3 批 · 陪伴与小憩',
    guideLocked: '已用第 1 批成品锁定花纹 → 下载锁定图并复制指令生图 → 贴回四格图',
    guideUnlocked: '建议先完成第 1 批锁定花纹，或直接下载参考图生图 → 贴回四格图',
  },
];

export const POSE_SLOTS = [
  { index: 0, key: 'idle_open', batch: 0, corner: '左上', short: '端坐', full: '正面端坐', desc: '正面乖巧端坐平视', singleDesc: '正面乖巧端坐，神态温柔自然', mode: 'idle' },
  { index: 1, key: 'idle_blink', batch: 0, corner: '右上', short: '眨眼', full: '温柔眨眼', desc: '正面端坐闭眼微笑', singleDesc: '正面乖巧端坐，双眼轻闭温柔眨眼', mode: 'idle' },
  { index: 2, key: 'walk_right', batch: 0, corner: '左下', short: '右走', full: '向右走', desc: '身体朝右轻快迈步', singleDesc: '侧面朝右轻快迈步，尾巴微翘', mode: 'walk' },
  { index: 3, key: 'walk_left', batch: 0, corner: '右下', short: '左走', full: '向左走', desc: '身体朝左轻快迈步', singleDesc: '侧面朝左轻快迈步，真实还原左侧花纹', mode: 'walk' },
  { index: 4, key: 'wave', batch: 1, corner: '左上', short: '招手', full: '举爪招手', desc: '正面开心举爪招手', singleDesc: '正面端坐开心举起一只前爪打招呼', mode: 'wave' },
  { index: 5, key: 'jump', batch: 1, corner: '右上', short: '跃起', full: '腾空跃起', desc: '四肢轻盈舒展向上跃起', singleDesc: '开心腾空向上跃起，四爪轻盈舒展', mode: 'jump' },
  { index: 6, key: 'hold', batch: 1, corner: '左下', short: '拎起', full: '拎起垂挂', desc: '被轻轻拎起自然垂挂露肉垫', singleDesc: '从腋下被无形拎起，身体乖巧修长自然下垂', mode: 'hold' },
  { index: 7, key: 'tilt', batch: 1, corner: '右下', short: '歪头', full: '好奇歪头', desc: '端坐微歪头好奇张望', singleDesc: '正面端坐脑袋歪向一侧，眼神好奇灵动', mode: 'idle' },
  { index: 8, key: 'sleep', batch: 2, corner: '左上', short: '熟睡', full: '蜷缩熟睡', desc: '团成一团安静闭眼熟睡', singleDesc: '身体蜷缩成软糯圆团，闭眼安静熟睡', mode: 'sleep' },
  { index: 9, key: 'yarn', batch: 2, corner: '右上', short: '毛线', full: '拨弄毛线', desc: '俯身伸爪拨弄小毛线球', singleDesc: '活泼俯身伸出前爪轻拨面前的小毛线球', mode: 'yarn' },
  { index: 10, key: 'read', batch: 2, corner: '左下', short: '陪伴', full: '低头陪伴', desc: '安静趴卧微低头专注陪伴', singleDesc: '乖巧趴卧前爪垫在胸前，微低头安静陪伴', mode: 'idle' },
  { index: 11, key: 'gaze', batch: 2, corner: '右下', short: '张望', full: '抬头好奇', desc: '端坐微仰头向上好奇看', singleDesc: '乖巧端坐微微仰起小脑袋向上好奇张望', mode: 'idle' },
];

export const PREVIEW_MODES = [
  { id: 'idle', label: '端坐眨眼' }, { id: 'walk', label: '散步' }, { id: 'run', label: '奔跑' },
  { id: 'jump', label: '跳跃' }, { id: 'hold', label: '拎起晃荡' }, { id: 'wave', label: '招手' }, { id: 'sleep', label: '熟睡' },
];

export const AI_PROVIDERS = {
  gemini: { id: 'gemini', label: 'Gemini 生图服务', defaultBaseUrl: 'https://generativelanguage.googleapis.com', defaultModel: 'gemini-2.5-flash-image-preview' },
  'openai-compatible': { id: 'openai-compatible', label: 'OpenAI 兼容（如 gpt-image-1）', defaultBaseUrl: 'https://api.openai.com/v1', defaultModel: 'gpt-image-1' },
};

export const AGENT_DEFAULTS = {
  antigravity: { name: 'Antigravity', mode: 'plugin', snippet: '{\n  "mcpServers": {\n    "meowpet": { "command": "MeowPet", "args": ["mcp"] }\n  }\n}' },
  codex: { name: 'Codex', mode: 'direct', snippet: '[mcp_servers.meowpet]\ncommand = "MeowPet"\nargs = ["mcp"]' },
  qoder: { name: 'Qoder', mode: 'direct', snippet: '{\n  "mcpServers": {\n    "meowpet": { "command": "MeowPet", "args": ["mcp"] }\n  }\n}' },
  workbuddy: { name: 'WorkBuddy', mode: 'direct', snippet: '{\n  "mcpServers": {\n    "meowpet": { "command": "MeowPet", "args": ["mcp"] }\n  }\n}' },
  doubao: {
    name: '豆包', mode: 'guide',
    note: '网页端与独立端暂无标准本地配置文件，不做静默写入',
    snippet: '豆包联动说明：\n1. 工坊生图联动：在工坊「制作猫咪」下载参考图并复制指令发给豆包，出图后粘贴回工坊自动去底上桌。\n2. 本地工具联动（支持自定义本地工具的桌面版）：命令填本机 MeowPet 可执行文件路径，参数填 mcp。',
  },
};

export function normalizeAgentItem(it = {}) {
  const id = String(it.id || it.client || it.agentId || '').toLowerCase();
  const def = AGENT_DEFAULTS[id] || {};
  const name = it.name || it.label || def.name || id;
  const rawMode = String(it.mode || def.mode || 'direct').toLowerCase();
  const isGuide = rawMode === 'guide' || rawMode === 'guided';
  const connected = Boolean(it.connected ?? (it.status === 'connected' || it.status === 'path_drift'));
  const pathDrift = Boolean(it.pathDrift ?? it.drift ?? it.status === 'path_drift');
  const managedByMagpie = Boolean(it.managedByMagpie ?? it.magpieManaged ?? it.status === 'magpie');
  const installed = Boolean(it.installed ?? it.detected ?? connected);
  const rawSnip = it.snippet ?? it.configSnippet ?? it.mcpSnippet ?? it.guideText ?? it.guide ?? it.copyText ?? '';
  const snippet = (typeof rawSnip === 'object' && rawSnip !== null ? JSON.stringify(rawSnip, null, 2) : String(rawSnip || '')).trim() || def.snippet || '';
  const rawNote = it.note || it.message || it.detail || it.description || it.hint || def.note || '';
  const subNote = rawNote || (!isGuide && pathDrift ? '原程序位置已移动或删除，点右侧按钮更新即可恢复' : (!isGuide && connected ? '已正常联动，无需额外配置' : (it.configPath || '')));
  let badge = { text: '未检测到', cls: 'is-missing', dot: false };
  if (!isGuide && pathDrift) badge = { text: '位置已变动', cls: 'is-drift', dot: false };
  else if (!isGuide && connected) badge = { text: '已接入', cls: 'is-connected', dot: true };
  else if (!isGuide && managedByMagpie) badge = { text: '由 Magpie 托管', cls: 'is-magpie', dot: false };
  else if (installed) badge = { text: '已安装', cls: 'is-installed', dot: false };
  return { id, name, isGuide, connected, pathDrift, managedByMagpie, installed, snippet, subNote, badge };
}

const SESSION_AI_KEY = 'meow_pet_v2_session_ai';

function resolveStyleText(styleId = 'dahei', customStyle = '', maxCustom = 14) {
  if (styleId === 'custom') return String(customStyle || '').trim().slice(0, maxCustom) || 'Q萌圆润扁平卡通风';
  return (STYLE_PRESETS.find((s) => s.id === styleId) || STYLE_PRESETS[0]).shortStyle;
}

function cleanTraitText(traits = '', maxLen = 44) {
  return String(traits || '').trim().replace(/\s+/g, '，').slice(0, maxLen);
}

function pickContrastSolidBg(traits = '') {
  const t = String(traits || '');
  if (/绿|青/.test(t)) return /白/.test(t) ? '均匀浅雾蓝纯色底（避开白毛与绿眼）' : '均匀纯白对比底（避开毛色与绿眼）';
  if (/白/.test(t)) return '均匀柔和浅灰绿纯色底（避开白毛与眼色）';
  return '均匀柔和浅灰绿纯色底（避开猫自身毛色与眼色）';
}

function formatTraitClause(traits = '') {
  const clean = cleanTraitText(traits);
  return clean ? `特征细节：${clean}（严格保留左右不对称斑块、眼色与四爪白袜高度，不要画成对称通用猫）。` : '';
}

export function buildBatchPrompt({ batchIndex = 0, catName = '', styleId = 'dahei', customStyle = '', traits = '', hasPhoto = false, hasLockedRef = false } = {}) {
  const bIdx = Math.max(0, Math.min(2, Number(batchIndex) || 0));
  const cleanName = String(catName || '').trim().slice(0, 6);
  const nameTag = cleanName ? `「${cleanName}」` : '';
  const style = resolveStyleText(styleId, customStyle, 14);
  const poseText = POSE_SLOTS.filter((p) => p.batch === bIdx).map((c) => `${c.corner}${c.desc}`).join('、');
  const lead = (bIdx > 0 && hasLockedRef)
    ? `严格按参考图锁定同一只猫${nameTag}的脸型毛色与左右花纹，画2×2四格全身图（${style}）：`
    : (hasPhoto
      ? `左图仅参考画风比例，按右图还原${nameTag || '猫咪'}毛色眼色与左右花纹，画2×2四格全身图（${style}）：`
      : `参考附图头身比例，画同一只${nameTag || '猫咪'}2×2四格全身动作图（${style}）：`);
  return `${lead}${poseText}。${formatTraitClause(traits)}${pickContrastSolidBg(traits)}，四格留宽间距防粘连，无分割线无阴影无文字，双耳四爪尾巴完整不裁切。`;
}

export function buildSinglePosePrompt({ catName = '', styleId = 'dahei', customStyle = '', traits = '', hasPhoto = false } = {}) {
  const cleanName = String(catName || '').trim().slice(0, 6);
  const subject = cleanName ? `「${cleanName}」猫咪` : '猫咪';
  const style = resolveStyleText(styleId, customStyle, 12);
  const head = hasPhoto
    ? `对照参考图还原${subject}毛色、眼色与花纹，${style}，只画1张正面乖巧端坐全身图。`
    : `只画1张${subject}正面乖巧端坐全身图：${style}。`;
  return `${head}${formatTraitClause(traits)}双耳四爪尾巴完整居中留白不裁切，${pickContrastSolidBg(traits)}防粘连，无阴影无文字。`;
}

export const buildSingleCatPrompt = buildSinglePosePrompt;

export function buildSingleCellPrompt({ cellIndex = 0, styleId = 'dahei', customStyle = '', traits = '' } = {}) {
  const slot = POSE_SLOTS[Math.max(0, Math.min(11, Number(cellIndex) || 0))] || POSE_SLOTS[0];
  const style = resolveStyleText(styleId, customStyle, 10).split('，')[0];
  return `锁定参考图同一只猫毛色花纹，${style}，只画1只全身「${slot.singleDesc}」。${formatTraitClause(traits)}双耳四爪尾巴完整不裁切，${pickContrastSolidBg(traits)}无阴影无文字。`;
}

export function h(tag, props = {}, ...children) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (v === null || v === undefined || v === false) continue;
    if (k === 'className') el.className = v;
    else if (k.startsWith('on') && typeof v === 'function') el[k] = v;
    else if (k === 'disabled') el.disabled = Boolean(v);
    else el.setAttribute(k, String(v));
  }
  for (const ch of children) if (ch !== null && ch !== undefined && ch !== false) el.append(ch);
  return el;
}

export const toDataUrl = (b64, mime = 'image/png') => {
  const s = String(b64 || '').trim();
  return !s ? '' : (/^(data:image\/|https?:\/\/|\/)/.test(s) ? s : `data:${mime};base64,${s}`);
};

export function extractPoseUrl(item) {
  if (!item) return '';
  if (typeof item === 'string') return toDataUrl(item);
  if (item.empty === true || item.hasImage === false || item.hasPose === false) return '';
  return toDataUrl(item.dataUrl || item.previewUrl || item.imageUrl || item.url || item.imageBase64 || item.pngBase64 || item.previewBase64 || '');
}

export function loadImage(src, crossOrigin = false) {
  return new Promise((resolve, reject) => {
    const img = new Image();
    if (crossOrigin) img.crossOrigin = 'anonymous';
    img.onload = () => resolve(img);
    img.onerror = () => reject(new Error('无法读取该图片，请换一张清晰的 PNG 或 WebP 图片试试'));
    img.src = src;
  });
}

export function readFileAsDataURL(file, maxEdge = 2200) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = async () => {
      const raw = String(reader.result || '');
      if (file.type === 'image/gif' || file.size < 1_800_000) return resolve(raw);
      try {
        const img = await loadImage(raw);
        const sc = Math.min(1, maxEdge / Math.max(img.naturalWidth || 1, img.naturalHeight || 1));
        if (sc >= 1) return resolve(raw);
        const cv = document.createElement('canvas');
        [cv.width, cv.height] = [Math.max(1, Math.round(img.naturalWidth * sc)), Math.max(1, Math.round(img.naturalHeight * sc))];
        cv.getContext('2d').drawImage(img, 0, 0, cv.width, cv.height);
        resolve(cv.toDataURL('image/png'));
      } catch { resolve(raw); }
    };
    reader.onerror = () => reject(new Error('读取图片失败，请换一张图片再试'));
    reader.readAsDataURL(file);
  });
}

export function detectAlphaBounds(img) {
  const [w, h] = [img.naturalWidth || img.width || 1, img.naturalHeight || img.height || 1];
  const sc = Math.min(1, 220 / Math.max(w, h));
  const [sw, sh] = [Math.max(1, Math.round(w * sc)), Math.max(1, Math.round(h * sc))];
  const cv = document.createElement('canvas');
  [cv.width, cv.height] = [sw, sh];
  const ctx = cv.getContext('2d', { willReadFrequently: true });
  ctx.drawImage(img, 0, 0, sw, sh);
  const { data } = ctx.getImageData(0, 0, sw, sh);
  let [minX, minY, maxX, maxY] = [sw, sh, -1, -1];
  for (let y = 0; y < sh; y++) {
    for (let x = 0; x < sw; x++) {
      if (data[(y * sw + x) * 4 + 3] > 20) {
        minX = Math.min(minX, x); maxX = Math.max(maxX, x);
        minY = Math.min(minY, y); maxY = Math.max(maxY, y);
      }
    }
  }
  if (maxX < minX) return { empty: true, sx: 0, sy: 0, sw: w, sh: h };
  return {
    empty: false, sx: Math.max(0, Math.floor(minX / sc)), sy: Math.max(0, Math.floor(minY / sc)),
    sw: Math.min(w, Math.ceil((maxX - minX + 1) / sc)), sh: Math.min(h, Math.ceil((maxY - minY + 1) / sc)),
  };
}

function drawCard(ctx, x, y, w, h, r) {
  ctx.beginPath(); ctx.roundRect(x, y, w, h, r);
  ctx.fillStyle = '#FFFFFF'; ctx.fill();
  ctx.strokeStyle = 'rgba(24,24,22,0.10)'; ctx.lineWidth = 1.5; ctx.stroke();
}

function drawContain(ctx, img, x, y, w, h, pad = 18) {
  if (!img) return;
  const [iw, ih] = [img.naturalWidth || img.width || 1, img.naturalHeight || img.height || 1];
  const sc = Math.min(Math.max(1, w - pad * 2) / iw, Math.max(1, h - pad * 2) / ih);
  const [dw, dh] = [iw * sc, ih * sc];
  ctx.drawImage(img, x + (w - dw) / 2, y + (h - dh) / 2, dw, dh);
}

export function composeReferencePngDataUrl({ batchIndex = 0, catName = '', demoImg = null, userPhotoImg = null, batch1Imgs = [] } = {}) {
  const validLocked = (batch1Imgs || []).filter(Boolean);
  const font = '-apple-system, BlinkMacSystemFont, "PingFang SC", "Microsoft YaHei", sans-serif';
  const cv = document.createElement('canvas');

  if (batchIndex > 0 && validLocked.length >= 2) {
    cv.width = 840; cv.height = 888;
    const ctx = cv.getContext('2d');
    ctx.imageSmoothingEnabled = true; ctx.imageSmoothingQuality = 'high';
    ctx.fillStyle = '#F6F5F1'; ctx.fillRect(0, 0, cv.width, cv.height);
    ctx.fillStyle = '#171715'; ctx.font = `600 20px ${font}`;
    ctx.fillText(`${String(catName || '').trim() || '当前猫咪'} · 角色花纹与比例锁定参考图（请保持同一只猫）`, 36, 44);
    const labels = ['正面端坐基准', '表情与脸型基准', '右侧花纹基准', '左侧花纹基准'];
    for (let i = 0; i < 4; i++) {
      const [bx, by, bw, bh] = [36 + (i % 2) * 396, 68 + Math.floor(i / 2) * 400, 372, 382];
      drawCard(ctx, bx, by, bw, bh, 18);
      drawContain(ctx, batch1Imgs[i] || validLocked[i % validLocked.length], bx, by + 10, bw, bh - 44, 22);
      ctx.fillStyle = '#52514B'; ctx.font = `500 14px ${font}`;
      ctx.fillText(labels[i], bx + 18, by + bh - 16);
    }
    return cv.toDataURL('image/png');
  }

  const leftPoseImg = (batchIndex > 0 && validLocked[0]) ? validLocked[0] : demoImg;
  const leftLabel = (batchIndex > 0 && validLocked[0]) ? '左：第 1 批坐姿成品（锁定画风与比例）' : '左：画风与坐姿比例示范（仅参考画风）';

  if (userPhotoImg) {
    cv.width = 920; cv.height = 520;
    const ctx = cv.getContext('2d');
    ctx.imageSmoothingEnabled = true; ctx.imageSmoothingQuality = 'high';
    ctx.fillStyle = '#F6F5F1'; ctx.fillRect(0, 0, cv.width, cv.height);
    drawCard(ctx, 32, 32, 412, 456, 18);
    ctx.fillStyle = '#52514B'; ctx.font = `600 16px ${font}`;
    ctx.fillText(leftLabel, 52, 66);
    drawContain(ctx, leftPoseImg, 44, 82, 388, 390, 24);
    drawCard(ctx, 476, 32, 412, 456, 18);
    ctx.fillStyle = '#171715'; ctx.font = `600 16px ${font}`;
    ctx.fillText('右：自家猫咪照片（还原不对称花纹与眼色）', 496, 66);
    drawContain(ctx, userPhotoImg, 488, 82, 388, 390, 18);
    return cv.toDataURL('image/png');
  }

  cv.width = 520; cv.height = 540;
  const ctx = cv.getContext('2d');
  ctx.imageSmoothingEnabled = true; ctx.imageSmoothingQuality = 'high';
  ctx.fillStyle = '#FFFFFF'; ctx.fillRect(0, 0, cv.width, cv.height);
  ctx.fillStyle = '#52514B'; ctx.font = `600 16px ${font}`;
  ctx.fillText('全身头身比示范（完整露出双耳四爪与尾巴）', 32, 42);
  drawContain(ctx, leftPoseImg, 28, 58, 464, 454, 24);
  return cv.toDataURL('image/png');
}

export function loadSessionAiConfig() {
  const fallback = { provider: 'gemini', apiKey: '', baseUrl: '', model: '' };
  try {
    const p = JSON.parse(sessionStorage.getItem(SESSION_AI_KEY) || 'null');
    if (!p) return fallback;
    return {
      provider: AI_PROVIDERS[p.provider] ? p.provider : 'gemini',
      apiKey: String(p.apiKey || ''), baseUrl: String(p.baseUrl || ''), model: String(p.model || ''),
    };
  } catch { return fallback; }
}

export function saveSessionAiConfig(cfg = {}) {
  const clean = {
    provider: AI_PROVIDERS[cfg.provider] ? cfg.provider : 'gemini',
    apiKey: String(cfg.apiKey || '').trim(), baseUrl: String(cfg.baseUrl || '').trim(), model: String(cfg.model || '').trim(),
  };
  try { sessionStorage.setItem(SESSION_AI_KEY, JSON.stringify(clean)); } catch { /* ignore */ }
  return clean;
}

export async function copyTextSafe(text) {
  const content = String(text || '');
  if (!content) return false;
  try { if (navigator.clipboard?.writeText) { await navigator.clipboard.writeText(content); return true; } } catch { /* fallback */ }
  try {
    const ta = document.createElement('textarea');
    ta.value = content; ta.setAttribute('readonly', ''); ta.style.cssText = 'position:fixed;top:-9999px;opacity:0';
    document.body.appendChild(ta); ta.focus(); ta.select();
    const ok = document.execCommand('copy'); ta.remove();
    return ok;
  } catch { return false; }
}

export function sampleDominantCatColor(imgEl, fallback = '#5A6B5C') {
  try {
    const sz = 28, cv = document.createElement('canvas');
    cv.width = sz; cv.height = sz;
    const ctx = cv.getContext('2d', { willReadFrequently: true });
    ctx.drawImage(imgEl, 0, 0, sz, sz);
    const { data } = ctx.getImageData(0, 0, sz, sz);
    let rS = 0, gS = 0, bS = 0, wS = 0;
    for (let y = 5; y < sz - 5; y++) {
      for (let x = 5; x < sz - 5; x++) {
        const i = (y * sz + x) * 4;
        const [r, g, b, a] = [data[i], data[i + 1], data[i + 2], data[i + 3]];
        if (a < 120 || (g > 205 && r < 95 && b < 95) || (r > 242 && g > 242 && b > 242)) continue;
        const w = 1.4 - (Math.hypot(x - sz / 2, y - sz / 2) / sz);
        rS += r * w; gS += g * w; bS += b * w; wS += w;
      }
    }
    if (wS <= 0.1) return fallback;
    const hex = (n) => Math.max(24, Math.min(220, Math.round(n))).toString(16).padStart(2, '0');
    return `#${hex(rS / wS)}${hex(gS / wS)}${hex(bS / wS)}`;
  } catch { return fallback; }
}

export function translateFriendlyError(rawMessage, httpStatus = 0, endpoint = '') {
  const msg = String(rawMessage || '').trim();
  const isAiGen = /\/ai-generate(?:$|\?)/i.test(String(endpoint || ''));
  if (/failed to fetch|networkerror|load failed|network request failed|econnrefused/i.test(msg)) return '暂未连接到桌面喵宠服务，请确认喵宠正在运行后再试';
  if (httpStatus === 413 || /payload too large|entity too large/i.test(msg)) return '图片体积较大，请换一张尺寸稍小的图片再试';
  if (isAiGen && (httpStatus === 401 || httpStatus === 403 || /unauthor|forbidden|api[_\s-]?key|invalid.*key/i.test(msg))) return '生图密钥未通过验证，请核对密钥是否正确或账号是否支持生图';
  if (isAiGen && (httpStatus === 429 || /quota|rate[_\s-]?limit|too many requests|resource_exhausted/i.test(msg))) return '当前请求较频繁或额度不足，推荐直接复制上方指令免费接力';
  if (/[\u4e00-\u9fa5]/.test(msg) && !/Traceback|SyntaxError|TypeError|ReferenceError/i.test(msg) && msg.length <= 200) return msg;
  if (/timeout|timed out|aborted/i.test(msg)) return '等待响应超时，请稍后重试';
  return '操作暂未完成，请稍后重试';
}
