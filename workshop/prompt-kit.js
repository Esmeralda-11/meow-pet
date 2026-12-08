// MeowPet 2.0 猫咪工坊：3 批 × 4 格动作规格、短指令生成、本地参考图合成与辅助工具

export const STYLE_PRESETS = [
  { id: 'dahei', label: '像大黑卡通', shortStyle: 'Q萌圆润扁平卡通风，黑线干净利落' },
  { id: 'watercolor', label: '暖系水彩', shortStyle: '治愈暖系绘本水彩风，笔触柔和温暖' },
  { id: 'felt', label: '软萌毛毡', shortStyle: '蓬松羊毛毡手作玩偶风，圆滚立体软萌' },
  { id: 'pixel', label: '复古像素', shortStyle: '精致16位复古像素贴纸风，轮廓清脆' },
  { id: 'custom', label: '自定义词', shortStyle: '' },
];

export const BATCH_META = [
  {
    index: 0, shortTitle: '第 1 批', subtitle: '端坐与左右走', title: '第 1 批 · 端坐与左右走',
    guideNew: '保存参考图并复制指令 → 发给豆包、即梦、ChatGPT 或 Gemini → 把画好的 2×2 四格图贴回下方',
  },
  {
    index: 1, shortTitle: '第 2 批', subtitle: '互动与动态', title: '第 2 批 · 互动与动态',
    guideLocked: '已自动用你满意的第 1 批成品锁死花纹 → 保存锁定图并复制指令发给任意 AI → 贴回下方',
    guideUnlocked: '建议先完成第 1 批自动锁定花纹；也可直接保存参考图并复制指令发给任意 AI → 贴回下方',
  },
  {
    index: 2, shortTitle: '第 3 批', subtitle: '陪伴与小憩', title: '第 3 批 · 陪伴与小憩',
    guideLocked: '已自动用你满意的第 1 批成品锁死花纹 → 保存锁定图并复制指令发给任意 AI → 贴回下方',
    guideUnlocked: '建议先完成第 1 批自动锁定花纹；也可直接保存参考图并复制指令发给任意 AI → 贴回下方',
  },
];

export const POSE_SLOTS = [
  { index: 0, key: 'idle_open', batch: 0, corner: '左上', short: '端坐', full: '正面端坐', desc: '正面乖巧端坐平视', singleDesc: '正面乖巧端坐，神态温柔自然', mode: 'idle' },
  { index: 1, key: 'idle_blink', batch: 0, corner: '右上', short: '眨眼', full: '温柔眨眼', desc: '正面端坐闭眼微笑', singleDesc: '正面乖巧端坐，双眼轻闭温柔眨眼', mode: 'idle' },
  { index: 2, key: 'walk_right', batch: 0, corner: '左下', short: '右走', full: '向右走', desc: '身体朝右轻快迈步', singleDesc: '侧面朝右轻快迈步小跑，尾巴微翘', mode: 'walk' },
  { index: 3, key: 'walk_left', batch: 0, corner: '右下', short: '左走', full: '向左走', desc: '身体朝左轻快迈步', singleDesc: '侧面朝左轻快迈步小跑，还原左侧花纹', mode: 'walk' },
  { index: 4, key: 'wave', batch: 1, corner: '左上', short: '招手', full: '举爪招手', desc: '正面开心举起前爪招手', singleDesc: '正面端坐开心举起一只前爪打招呼', mode: 'wave' },
  { index: 5, key: 'jump', batch: 1, corner: '右上', short: '跃起', full: '腾空跃起', desc: '四肢轻盈舒展向上跃起', singleDesc: '开心腾空向上跃起，四爪轻盈舒展', mode: 'jump' },
  { index: 6, key: 'hold', batch: 1, corner: '左下', short: '拎起', full: '拎起垂挂', desc: '被轻轻拎起自然垂挂露肉垫', singleDesc: '从腋下被无形拎起，身体乖巧修长自然下垂', mode: 'hold' },
  { index: 7, key: 'tilt', batch: 1, corner: '右下', short: '歪头', full: '好奇歪头', desc: '端坐微微歪头好奇张望', singleDesc: '正面端坐脑袋歪向一侧，眼神好奇灵动', mode: 'idle' },
  { index: 8, key: 'sleep', batch: 2, corner: '左上', short: '熟睡', full: '蜷缩熟睡', desc: '团成一团安静闭眼熟睡', singleDesc: '身体蜷缩成软糯圆团，闭眼安静熟睡', mode: 'sleep' },
  { index: 9, key: 'yarn', batch: 2, corner: '右上', short: '毛线', full: '拨弄毛线', desc: '俯身伸爪拨弄小毛线球', singleDesc: '活泼俯身伸出前爪轻拨面前的小毛线球', mode: 'yarn' },
  { index: 10, key: 'read', batch: 2, corner: '左下', short: '陪伴', full: '低头陪伴', desc: '安静趴卧微低头专注陪伴', singleDesc: '乖巧趴卧前爪垫在胸前，微微低头安静陪伴', mode: 'yarn' },
  { index: 11, key: 'gaze', batch: 2, corner: '右下', short: '张望', full: '抬头好奇', desc: '端坐微微仰头向上好奇看', singleDesc: '乖巧端坐微微仰起小脑袋向上好奇张望', mode: 'idle' },
];

export const PREVIEW_MODES = [
  { id: 'idle', label: '待机' }, { id: 'walk', label: '走路' }, { id: 'wave', label: '招手' },
  { id: 'jump', label: '跳跃' }, { id: 'hold', label: '拎起' }, { id: 'sleep', label: '熟睡' }, { id: 'yarn', label: '玩毛线' },
];

export const AI_PROVIDERS = {
  gemini: { id: 'gemini', label: 'Gemini 接口', defaultBaseUrl: 'https://generativelanguage.googleapis.com', defaultModel: 'gemini-2.5-flash-image-preview' },
  'openai-compatible': { id: 'openai-compatible', label: 'OpenAI 兼容（如 gpt-image-1）', defaultBaseUrl: 'https://api.openai.com/v1', defaultModel: 'gpt-image-1' },
};

const SESSION_AI_KEY = 'meow_pet_v2_session_ai';

function resolveStyleText(styleId = 'dahei', customStyle = '', maxCustom = 14) {
  if (styleId === 'custom') return String(customStyle || '').trim().slice(0, maxCustom) || 'Q萌圆润扁平卡通风';
  return (STYLE_PRESETS.find((s) => s.id === styleId) || STYLE_PRESETS[0]).shortStyle;
}

/** 生成 2×2 四格分批正向短指令（严格 <= 160 字） */
export function buildBatchPrompt({ batchIndex = 0, catName = '', styleId = 'dahei', customStyle = '', hasPhoto = false, hasLockedRef = false } = {}) {
  const bIdx = Math.max(0, Math.min(2, Number(batchIndex) || 0));
  const cleanName = String(catName || '').trim().slice(0, 6);
  const nameTag = cleanName ? `「${cleanName}」` : '';
  const style = resolveStyleText(styleId, customStyle, 14);
  const poseText = POSE_SLOTS.filter((p) => p.batch === bIdx).map((c) => `${c.corner}${c.desc}`).join('、');
  const lead = (bIdx > 0 && hasLockedRef)
    ? `严格锁定参考图猫咪的脸型毛色与左右花纹，画同一只猫${nameTag}2×2四格全身图（${style}）：`
    : (hasPhoto
      ? `左图仅参考画风比例，按右图还原毛色瞳色与左右独立花纹，画${nameTag}2×2四格全身图（${style}）：`
      : `参考附图头身比例，画同一只可爱的${nameTag || '猫咪'}2×2四格全身动作图（${style}）：`);
  const tail = '。纯平#00FF00荧光绿底，四格留宽间距，无分割线无阴影无文字，双耳四爪尾巴完整不裁切。';
  return `${lead}${poseText}${tail}`.slice(0, 160);
}

/** 生成单格重画极短指令（严格 <= 80 字） */
export function buildSingleCellPrompt({ cellIndex = 0, styleId = 'dahei', customStyle = '' } = {}) {
  const slot = POSE_SLOTS[Math.max(0, Math.min(11, Number(cellIndex) || 0))] || POSE_SLOTS[0];
  const style = resolveStyleText(styleId, customStyle, 10).split('，')[0];
  return `锁定参考图猫咪毛色花纹，${style}，只画1只全身「${slot.singleDesc}」，耳爪尾完整不裁切，纯平#00FF00绿底无阴影无文字。`.slice(0, 80);
}

/** 生成 30 秒单图全身立绘短指令（严格 <= 95 字） */
export function buildSingleCatPrompt({ catName = '', styleId = 'dahei', customStyle = '', hasPhoto = false } = {}) {
  const cleanName = String(catName || '').trim().slice(0, 6);
  const subject = cleanName ? `「${cleanName}」猫咪` : '猫咪';
  const style = resolveStyleText(styleId, customStyle, 12);
  if (hasPhoto) {
    return `对照参考图还原${subject}毛色瞳色与花纹，${style}，只画1张正面端坐全身立绘，双耳四爪尾巴完整居中不裁切，纯平#00FF00绿底无阴影无文字。`.slice(0, 95);
  }
  return `只画1张${subject}正面乖巧端坐全身立绘：${style}，双耳四爪尾巴完整居中留白不裁切，纯平#00FF00绿底均匀无阴影无文字。`.slice(0, 95);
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

/** 前端本地 Canvas 合成高清参考图 PNG（第 1 批示范拼图 / 第 2、3 批角色锁定四格图） */
export function composeReferencePngDataUrl({ batchIndex = 0, catName = '', demoImg = null, userPhotoImg = null, batch1Imgs = [] } = {}) {
  const validLocked = (batch1Imgs || []).filter(Boolean);
  const font = '-apple-system, BlinkMacSystemFont, "PingFang SC", "Microsoft YaHei", sans-serif';
  const cv = document.createElement('canvas');

  if (batchIndex > 0 && validLocked.length > 0) {
    cv.width = 840; cv.height = 888;
    const ctx = cv.getContext('2d');
    ctx.fillStyle = '#F6F5F1'; ctx.fillRect(0, 0, cv.width, cv.height);
    ctx.fillStyle = '#181816'; ctx.font = `600 20px ${font}`;
    ctx.fillText(`${String(catName || '').trim() || '当前猫咪'} · 角色花纹与比例锁定参考图（请保持同一只猫）`, 36, 44);
    const labels = ['正面端坐基准', '表情与脸型基准', '右侧花纹基准', '左侧花纹基准'];
    for (let i = 0; i < 4; i++) {
      const [bx, by, bw, bh] = [36 + (i % 2) * 396, 68 + Math.floor(i / 2) * 400, 372, 382];
      drawCard(ctx, bx, by, bw, bh, 18);
      drawContain(ctx, batch1Imgs[i] || validLocked[i % validLocked.length], bx, by + 10, bw, bh - 44, 22);
      ctx.fillStyle = '#61605A'; ctx.font = `500 14px ${font}`;
      ctx.fillText(labels[i], bx + 18, by + bh - 16);
    }
    return cv.toDataURL('image/png');
  }

  if (userPhotoImg) {
    cv.width = 920; cv.height = 520;
    const ctx = cv.getContext('2d');
    ctx.fillStyle = '#F6F5F1'; ctx.fillRect(0, 0, cv.width, cv.height);
    drawCard(ctx, 32, 32, 412, 456, 18);
    ctx.fillStyle = '#61605A'; ctx.font = `600 16px ${font}`;
    ctx.fillText('左：画风与头身比示范（仅参考画风）', 52, 66);
    drawContain(ctx, demoImg, 44, 82, 388, 390, 24);
    drawCard(ctx, 476, 32, 412, 456, 18);
    ctx.fillStyle = '#181816'; ctx.font = `600 16px ${font}`;
    ctx.fillText('右：自家猫咪照片（还原毛色花纹与瞳色）', 496, 66);
    drawContain(ctx, userPhotoImg, 488, 82, 388, 390, 18);
    return cv.toDataURL('image/png');
  }

  cv.width = 520; cv.height = 540;
  const ctx = cv.getContext('2d');
  ctx.fillStyle = '#FFFFFF'; ctx.fillRect(0, 0, cv.width, cv.height);
  ctx.fillStyle = '#61605A'; ctx.font = `600 16px ${font}`;
  ctx.fillText('画风与全身头身比示范（完整露出双耳四爪与尾巴）', 32, 42);
  drawContain(ctx, demoImg, 28, 58, 464, 454, 24);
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

export function sampleDominantCatColor(imgEl, fallback = '#005b36') {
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
  if (isAiGen && (httpStatus === 401 || httpStatus === 403 || /unauthor|forbidden|api[_\s-]?key|invalid.*key/i.test(msg))) return '接口密钥未通过验证，请核对密钥是否正确或账号是否支持生图';
  if (isAiGen && (httpStatus === 429 || /quota|rate[_\s-]?limit|too many requests|resource_exhausted/i.test(msg))) return '当前接口请求较频繁或额度不足，推荐直接用上方免费复制指令接力';
  if (/[\u4e00-\u9fa5]/.test(msg) && !/Traceback|SyntaxError|TypeError|ReferenceError/i.test(msg) && msg.length <= 200) return msg;
  if (/timeout|timed out|aborted/i.test(msg)) return '等待响应超时了，请稍后重试';
  return '操作暂未完成，请稍后重试';
}
