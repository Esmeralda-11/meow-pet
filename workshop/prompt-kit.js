// 喵宠 2.0 极简工坊：单张全身立绘指令生成、本地主色提取、会话密钥暂存与友好提示

export const STYLE_PRESETS = [
  { id: 'dahei', label: '像大黑卡通（推荐）', promptStyle: 'Q萌圆润2D扁平卡通插画风，线条干净利落' },
  { id: 'watercolor', label: '暖系绘本水彩', promptStyle: '柔和治愈暖系绘本水彩手绘风，笔触细腻温暖' },
  { id: 'felt', label: '软萌毛毡玩偶', promptStyle: '蓬松羊毛毡手作玩偶风，圆滚滚立体软萌' },
  { id: 'pixel', label: '复古像素', promptStyle: '精致16-bit复古像素艺术风，轮廓清脆可爱' },
  { id: 'custom', label: '自定义描述', promptStyle: '' },
];

export const AI_PROVIDERS = {
  gemini: {
    id: 'gemini',
    label: 'Gemini 接口',
    defaultBaseUrl: 'https://generativelanguage.googleapis.com',
    defaultModel: 'gemini-2.5-flash-image-preview',
  },
  'openai-compatible': {
    id: 'openai-compatible',
    label: 'OpenAI 兼容（如 gpt-image-1）',
    defaultBaseUrl: 'https://api.openai.com/v1',
    defaultModel: 'gpt-image-1',
  },
};

export const ROW_LABELS_8X11 = [
  '待机呼吸', '向右小跑', '向左小跑', '开心挥爪', '跳跃与拎起',
  '歪头好奇', '蜷缩熟睡', '拨弄毛线', '低头陪伴', '抬头环视', '低头环视',
];

export const ROW_LABELS_4X3 = ['待机与打招呼', '轻快小跑', '陪伴与熟睡'];

const SESSION_AI_KEY = 'meow_pet_v2_session_ai';

/** 生成短小精悍（严格 <= 130 字）的单张猫咪全身立绘正向绘画指令 */
export function buildSingleCatPrompt({ catName = '', styleId = 'dahei', customStyle = '', hasPhoto = false } = {}) {
  const cleanName = String(catName || '').trim().slice(0, 8);
  const subject = cleanName ? `「${cleanName}」猫咪` : '这只猫咪';
  const preset = STYLE_PRESETS.find((s) => s.id === styleId) || STYLE_PRESETS[0];
  const rawStyle = styleId === 'custom'
    ? (String(customStyle || '').trim().slice(0, 18) || '可爱Q萌2D卡通插画风')
    : preset.promptStyle;

  const lead = hasPhoto
    ? `对照照片还原毛色花纹、瞳色与左右特征，只画1张${subject}可爱全身立绘：`
    : `只画1张${subject}可爱全身立绘：`;
  const body = `${rawStyle}，正面乖巧端坐，耳朵四爪与尾巴完整居中留白不裁切，画面仅单只猫，纯平纯色底#00FF00，背景均匀无阴影无文字。`;
  return `${lead}${body}`.slice(0, 130);
}

/** 密钥仅存当前会话 sessionStorage，绝不写入 localStorage */
export function loadSessionAiConfig() {
  const fallback = { provider: 'gemini', apiKey: '', baseUrl: '', model: '' };
  try {
    const raw = sessionStorage.getItem(SESSION_AI_KEY);
    if (!raw) return fallback;
    const parsed = JSON.parse(raw);
    return {
      provider: AI_PROVIDERS[parsed?.provider] ? parsed.provider : 'gemini',
      apiKey: String(parsed?.apiKey || ''),
      baseUrl: String(parsed?.baseUrl || ''),
      model: String(parsed?.model || ''),
    };
  } catch {
    return fallback;
  }
}

export function saveSessionAiConfig(cfg = {}) {
  const clean = {
    provider: AI_PROVIDERS[cfg.provider] ? cfg.provider : 'gemini',
    apiKey: String(cfg.apiKey || '').trim(),
    baseUrl: String(cfg.baseUrl || '').trim(),
    model: String(cfg.model || '').trim(),
  };
  try { sessionStorage.setItem(SESSION_AI_KEY, JSON.stringify(clean)); } catch { /* 隐私模式忽略 */ }
  return clean;
}

export async function copyTextSafe(text) {
  const content = String(text || '');
  if (!content) return false;
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(content);
      return true;
    }
  } catch { /* 回退选区复制 */ }
  try {
    const ta = document.createElement('textarea');
    ta.value = content;
    ta.setAttribute('readonly', '');
    ta.style.cssText = 'position:fixed;top:-9999px;opacity:0';
    document.body.appendChild(ta);
    ta.focus();
    ta.select();
    const ok = document.execCommand('copy');
    ta.remove();
    return ok;
  } catch {
    return false;
  }
}

/** 在本地浏览器对参考猫照中心区域轻量取色，不上传服务端 */
export function sampleDominantCatColor(imgEl, fallback = '#005b36') {
  try {
    const size = 28;
    const cv = document.createElement('canvas');
    cv.width = size;
    cv.height = size;
    const ctx = cv.getContext('2d', { willReadFrequently: true });
    ctx.drawImage(imgEl, 0, 0, size, size);
    const { data } = ctx.getImageData(0, 0, size, size);
    let rS = 0, gS = 0, bS = 0, wS = 0;
    for (let y = 5; y < size - 5; y++) {
      for (let x = 5; x < size - 5; x++) {
        const i = (y * size + x) * 4;
        const [r, g, b, a] = [data[i], data[i + 1], data[i + 2], data[i + 3]];
        if (a < 120 || (g > 210 && r < 90 && b < 90) || (r > 242 && g > 242 && b > 242)) continue;
        const w = 1.4 - (Math.hypot(x - size / 2, y - size / 2) / size);
        rS += r * w; gS += g * w; bS += b * w; wS += w;
      }
    }
    if (wS <= 0.1) return fallback;
    const hex = (n) => Math.max(24, Math.min(220, Math.round(n))).toString(16).padStart(2, '0');
    return `#${hex(rS / wS)}${hex(gS / wS)}${hex(bS / wS)}`;
  } catch {
    return fallback;
  }
}

export function translateFriendlyError(rawMessage, httpStatus = 0, endpoint = '') {
  const msg = String(rawMessage || '').trim();
  const isAiGen = /\/ai-generate(?:$|\?)/i.test(String(endpoint || ''));
  if (/failed to fetch|networkerror|load failed|network request failed|econnrefused/i.test(msg)) {
    return '连接不到桌面喵宠服务，请确认喵宠正在运行后再试';
  }
  if (httpStatus === 413 || /payload too large|entity too large/i.test(msg)) {
    return '图片体积偏大，请换一张尺寸稍小的图片再试';
  }
  if (isAiGen && (httpStatus === 401 || httpStatus === 403 || /unauthor|forbidden|api[_\s-]?key|invalid.*key/i.test(msg))) {
    return '接口密钥未通过验证，请检查密钥是否正确或账号是否支持生图';
  }
  if (isAiGen && (httpStatus === 429 || /quota|rate[_\s-]?limit|too many requests|resource_exhausted/i.test(msg))) {
    return '当前接口调用太频繁或额度不足，建议直接使用上方免费复制指令接力';
  }
  if (/[\u4e00-\u9fa5]/.test(msg) && !/Traceback|SyntaxError|TypeError|ReferenceError/i.test(msg) && msg.length <= 200) {
    return msg;
  }
  if (httpStatus === 404) return '当前桌面端版本暂未开启此接口，请确认喵宠已更新至 2.0 版本';
  if (/timeout|timed out|aborted/i.test(msg)) return '等待响应超时了，请稍后重试';
  return '操作暂未完成，请稍后重试';
}
