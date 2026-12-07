// 喵宠工坊：多软件绘画指令生成、通用防画错特征核对、能力排序与通俗中文错误翻译（零紫色）

export const ROW_ACTION_HINTS = {
  R00: { title: '待机', usedCols: 6, totalCols: 8, hint: '正面端坐自然呼吸与眨眼过渡，前 6 格绘制连贯动作，后 2 格留白' },
  R01: { title: '右跑', usedCols: 8, totalCols: 8, hint: '侧面朝右轻快奔跑的 8 格连贯迈步循环' },
  R02: { title: '左跑', usedCols: 8, totalCols: 8, hint: '侧面朝左轻快奔跑的 8 格连贯迈步循环' },
  R03: { title: '挥手', usedCols: 4, totalCols: 8, hint: '正面坐姿开心抬爪挥手打招呼，前 4 格绘制动作，后 4 格留白' },
  R04: { title: '跳跃', usedCols: 5, totalCols: 5, hint: '蓄力蹲下、轻盈跃起与稳稳落地的 5 格连贯跳跃动作' },
  R04H: { title: '拎起甩动', usedCols: 3, totalCols: 3, hint: '被轻轻拎起后颈自然垂腿、向左微摆与向右微摆的 3 格连贯动作' },
  R05: { title: '异常', usedCols: 8, totalCols: 8, hint: '歪头困惑、耳朵微压的 8 格生动表情变化' },
  R06: { title: '睡眠', usedCols: 6, totalCols: 8, hint: '趴下蜷缩成团安静熟睡呼吸，前 6 格绘制动作，后 2 格留白' },
  R07: { title: '玩毛线', usedCols: 6, totalCols: 8, hint: '专注趴着双爪交替拨弄毛线球，前 6 格绘制动作，后 2 格留白' },
  R08: { title: '查阅', usedCols: 6, totalCols: 8, hint: '安静端坐低头认真阅读查阅，前 6 格绘制动作，后 2 格留白' },
  R09: { title: '环视上', usedCols: 8, totalCols: 8, hint: '正面坐姿身体不动，眼神顺时针注视上半圈 8 个方向' },
  R10: { title: '环视下', usedCols: 8, totalCols: 8, hint: '正面坐姿身体不动，眼神顺时针注视下半圈 8 个方向' },
};

const AI_CONFIG_STORAGE_KEY = 'meow_pet_workshop_ai_config_v1';
const LOCAL_APP_IDS = new Set(['antigravity', 'workbuddy', 'qoder', 'codex', 'doubao']);
const CANONICAL_CLIENT_ORDER = ['antigravity', 'workbuddy', 'qoder', 'codex', 'doubao', 'web', 'api'];

export const DEFAULT_CLIENTS = [
  { id: 'antigravity', name: 'Antigravity', mode: 'direct', installed: false, ready: false, canOpenApp: false },
  { id: 'workbuddy', name: 'WorkBuddy', mode: 'guided', installed: false, ready: false, canOpenApp: false },
  { id: 'qoder', name: 'Qoder', mode: 'guided', installed: false, ready: false, canOpenApp: false },
  { id: 'codex', name: 'Codex', mode: 'guided', installed: false, ready: false, canOpenApp: false },
  { id: 'doubao', name: '豆包', mode: 'guided', installed: false, ready: false, canOpenApp: false },
  { id: 'web', name: '其他画图', mode: 'guided', installed: true, ready: true, canOpenApp: false },
  { id: 'api', name: '自填接口', mode: 'direct', installed: true, ready: true, canOpenApp: false },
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
    label: 'OpenAI 兼容',
    defaultBaseUrl: 'https://api.openai.com/v1',
    defaultModel: 'gpt-image-1',
  },
};

export function isDirectClient(client) {
  if (!client) return false;
  if (client.id === 'api') return true;
  if (client.id === 'antigravity') return client.mode !== 'guided';
  return client.mode === 'direct';
}

export function normalizeCapabilities(raw) {
  const incoming = Array.isArray(raw?.clients) ? raw.clients : [];
  const byId = new Map();
  for (const base of DEFAULT_CLIENTS) byId.set(base.id, { ...base });
  for (const item of incoming) {
    if (!item || !item.id) continue;
    const prev = byId.get(item.id) || {
      id: item.id,
      name: item.name || item.id,
      mode: item.mode || 'guided',
      installed: false,
      ready: false,
      canOpenApp: false,
    };
    byId.set(item.id, {
      ...prev,
      name: item.name || prev.name,
      mode: item.mode || prev.mode,
      installed: Boolean(item.installed),
      ready: Boolean(item.ready),
      canOpenApp: Boolean(item.canOpenApp),
    });
  }

  // 若服务端明确标注 agyAvailable，同步校正 antigravity 就绪态
  if (raw && typeof raw.agyAvailable === 'boolean') {
    const agy = byId.get('antigravity');
    if (agy && agy.mode === 'direct') {
      agy.ready = Boolean(raw.agyAvailable && (incoming.length === 0 || agy.ready || raw.agyAvailable));
      if (raw.agyAvailable) agy.installed = true;
    }
  }

  const all = Array.from(byId.values()).map((c) => {
    const isLocalApp = LOCAL_APP_IDS.has(c.id);
    const showReadyDot = isLocalApp && Boolean(c.ready);
    const rankGroup = showReadyDot ? 0 : (!isLocalApp && c.ready ? 1 : (isLocalApp && c.installed ? 2 : 3));
    const orderIdx = CANONICAL_CLIENT_ORDER.indexOf(c.id);
    return {
      ...c,
      showReadyDot,
      _rankGroup: rankGroup,
      _orderIdx: orderIdx >= 0 ? orderIdx : 99,
    };
  });

  all.sort((a, b) => (a._rankGroup - b._rankGroup) || (a._orderIdx - b._orderIdx));

  // 默认选中规则：若 Antigravity 就绪默认选它，否则选第一个已装本机客户端，最后回退到首个可用项
  const agyClient = all.find((c) => c.id === 'antigravity');
  let defaultClientId = '';
  if (agyClient && agyClient.ready) {
    defaultClientId = 'antigravity';
  } else {
    const firstInstalledLocal = all.find(
      (c) => LOCAL_APP_IDS.has(c.id) && (c.ready || (c.installed && c.id !== 'antigravity'))
    );
    defaultClientId = firstInstalledLocal ? firstInstalledLocal.id : (all[0]?.id || 'web');
  }

  const clients = all.map(({ _rankGroup, _orderIdx, ...rest }) => rest);
  return {
    platform: raw?.platform || 'darwin',
    pythonReady: raw?.pythonReady !== false,
    agyAvailable: Boolean(raw?.agyAvailable || agyClient?.ready),
    clients,
    defaultClientId,
  };
}

export function loadLocalAiSettings() {
  const fallback = {
    provider: 'gemini',
    baseUrl: '',
    model: '',
    apiKey: '',
  };
  try {
    const raw = sessionStorage.getItem(AI_CONFIG_STORAGE_KEY) || localStorage.getItem(AI_CONFIG_STORAGE_KEY);
    if (!raw) return fallback;
    const parsed = JSON.parse(raw);
    const provider = AI_PROVIDERS[parsed.provider] ? parsed.provider : 'gemini';
    return {
      provider,
      baseUrl: String(parsed.baseUrl ?? ''),
      model: String(parsed.model ?? ''),
      apiKey: String(parsed.apiKey || ''),
    };
  } catch {
    return fallback;
  }
}

export function saveLocalAiSettings(cfg) {
  const provider = AI_PROVIDERS[cfg.provider] ? cfg.provider : 'gemini';
  const clean = {
    provider,
    baseUrl: String(cfg.baseUrl || '').trim(),
    model: String(cfg.model || '').trim(),
    apiKey: String(cfg.apiKey || '').trim(),
  };
  try {
    sessionStorage.setItem(AI_CONFIG_STORAGE_KEY, JSON.stringify(clean));
    localStorage.setItem(AI_CONFIG_STORAGE_KEY, JSON.stringify({ ...clean, apiKey: '' }));
  } catch {
    /* 无痕模式忽略 */
  }
  return clean;
}

export async function copyTextSafe(text) {
  const content = String(text || '');
  if (!content) return false;
  try {
    if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
      await navigator.clipboard.writeText(content);
      return true;
    }
  } catch {
    /* 回退到选区复制，兼容桌面内嵌网页视图 */
  }
  try {
    const ta = document.createElement('textarea');
    ta.value = content;
    ta.setAttribute('readonly', '');
    ta.style.position = 'fixed';
    ta.style.top = '-9999px';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.focus();
    ta.select();
    const ok = document.execCommand('copy');
    document.body.removeChild(ta);
    return ok;
  } catch {
    return false;
  }
}

export const DETAIL_TRAIT_TEMPLATE = '左/右脸斑点：；鼻头与下巴：；瞳色与耳朵：；左右侧身差异：；四爪白袜/斑块：；尾巴特征：';

export const PHOTO_DETAIL_AUDIT_ZH = '【特征核对铁律】下笔前须逐项比对猫咪照片，有该特征则精准还原、无则保持原色，严禁偷懒画成对称通用猫：1.破除对称：如实还原左右脸、双耳及躯干的不对称花纹与脸斑，禁止镜像复制；2.面部微距：保留额头、鼻梁、嘴角、下巴的小斑点及鼻头真实拼色，勿擅自抹平；3.四爪独立：逐只核对四爪的白手套或色斑高度，禁止画成同一高度；4.首尾特征：锁定真实瞳色、耳尖与耳内色、胸口白毛范围，以及尾巴环纹与尾尖色；5.跨格锁定：不同姿势间，所有花纹的左右归属、比例与位置须全程一致，严禁斑点漂移或换边。';

export function buildCartoonPrompt({
  clientId = 'antigravity',
  clientName = '',
  mode = 'fast',
  catName = '',
  trait = '',
  styleType = 'template',
  styleLabel = '大黑',
  styleText = '',
  asymmetric = true,
} = {}) {
  const targetName = (catName || '').trim() || '我家猫咪';
  const refLabel = (styleLabel || '').trim() || '大黑';
  const cleanStyleText = (styleText || '').trim();
  const isTextOnly = styleType === 'text-only';
  const softwareLabel = (clientName || DEFAULT_CLIENTS.find((c) => c.id === clientId)?.name || '画图工具').trim();
  const cleanTrait = (trait || '').trim();
  const traitLine = cleanTrait
    ? `- 用户重点强调的外貌细节（最高优先级，绝不可漏）：${cleanTrait}。`
    : '- 外貌还原：请仔细对照猫咪照片，逐项核对它的脸部斑点、左右花纹差异、眼色鼻头、四爪颜色与尾巴特征。';
  const asymLine = asymmetric
    ? `- ${PHOTO_DETAIL_AUDIT_ZH}`
    : '- 特征一致性：有斑点花纹则精准还原，纯色毛发则保持干净无杂斑，跨格不漂移。';
  const deliveryLine = ['workbuddy', 'qoder', 'codex'].includes(clientId)
    ? `- 输出方式（${softwareLabel}）：请直接输出高清无压缩的完整单张大图，方便我拖回喵宠工坊使用。`
    : '- 输出方式：请直接输出高清完整大图，不要拆成多张碎图，也不要加文字、边框线、阴影或水印。';

  if (isTextOnly) {
    const targetStyle = cleanStyleText || '清新可爱的 2D 手绘卡通插画风';
    const head = mode === 'full'
      ? `请参考上传的猫咪照片，按「${targetStyle}」的艺术画风，把「${targetName}」绘制成同风格桌面猫宠全套动作图：`
      : `请参考上传的猫咪照片，按「${targetStyle}」的艺术画风，把「${targetName}」绘制成同风格四格标准设定图（2 列 × 2 行，共 4 个姿势）：`;
    const body = mode === 'full'
      ? [
          `- 目标画风（最高优先级）：严格采用「${targetStyle}」的笔触、线条与材质质感，不要保留真实照片质感，纯白干净背景（#FFFFFF）。`,
          '- 动作编排：完整绘制端坐呼吸、左右轻快奔跑、开心挥爪、轻盈跳跃与拎起晃动、歪头疑惑、趴睡、拨弄毛线球、低头查阅及眼神环视动作。',
        ]
      : [
          `- 目标画风（最高优先级）：严格采用「${targetStyle}」的笔触、线条与材质质感，不要保留真实照片质感。`,
          '- 四个格子姿势安排（等分 2 列 × 2 行，纯白干净背景 #FFFFFF，不要画分割线或文字）：',
          '  1. 左上：正面端坐睁眼注视，神态自然乖巧；',
          '  2. 右上：侧面朝右轻快迈步；',
          '  3. 左下：蜷缩趴下闭眼安静熟睡；',
          '  4. 右下：被轻轻拎起后颈、四肢自然下垂的呆萌姿态（不要画人手和绳子）。',
        ];
    return [head, traitLine, asymLine, ...body, deliveryLine].join('\n');
  }

  const blendClause = cleanStyleText ? `并融入「${cleanStyleText}」的画风质感，` : '';
  if (mode === 'full') {
    return [
      `请参照图 1「${refLabel}」的画风与头身比例，${blendClause}把图 2「${targetName}」绘制成同风格桌面猫宠全套动作图：`,
      traitLine,
      asymLine,
      `- 画风锁定：线条利落、色块干净、头身比例与「${refLabel}」一致${cleanStyleText ? `（突出「${cleanStyleText}」风格表现）` : ''}，纯白干净背景（#FFFFFF）。`,
      '- 动作编排：按参考模板完整绘制日常端坐呼吸、左右轻快奔跑、开心挥爪、轻盈跳跃与拎起晃动、歪头疑惑、趴睡、拨弄毛线球、低头查阅及眼神环视动作，每格脚底对齐同一水平线并留出适当边距。',
      deliveryLine,
    ].join('\n');
  }

  return [
    `请参照图 1「${refLabel}」的画风与头身比例，${blendClause}把图 2「${targetName}」绘制成同风格猫宠四格标准图（2 列 × 2 行，共 4 个姿势）：`,
    traitLine,
    asymLine,
    '- 四个格子姿势安排（等分 2 列 × 2 行，纯白干净背景 #FFFFFF，不要画分割线或文字）：',
    '  1. 左上：正面端坐睁眼注视，神态自然乖巧；',
    '  2. 右上：侧面朝右轻快迈步；',
    '  3. 左下：蜷缩趴下闭眼安静熟睡；',
    '  4. 右下：被轻轻拎起后颈、四肢自然下垂的呆萌姿态（不要画人手和绳子）。',
    `- 画风要求：保持与「${refLabel}」一致的轮廓与表现力${cleanStyleText ? `并体现「${cleanStyleText}」画风` : ''}，每只猫居中完整、不压边裁切。`,
    deliveryLine,
  ].join('\n');
}

export function buildSingleRowPrompt({ rowCode = 'R00', rowIndex = 0, catName = '当前猫咪', extraHint = '' } = {}) {
  const code = ROW_ACTION_HINTS[rowCode] ? rowCode : `R${String(rowIndex).padStart(2, '0')}`;
  const info = ROW_ACTION_HINTS[code] || ROW_ACTION_HINTS.R00;
  const note = (extraHint || '').trim() ? `\n- 本次修改要求：${extraHint.trim()}。` : '';
  return [
    `请参照附上的「${catName}」基准形象图，单独重绘「${info.title}」这一行的横向连续动作条（共 ${info.totalCols} 格等宽横排）：`,
    `- 动作内容：${info.hint}。`,
    '- 画面规范：必须与基准图的猫咪毛色、左右不对称斑点、脸部花纹、头身比例与线条画风完全一致；纯白干净背景（#FFFFFF），不画网格线、阴影或文字，每格猫咪脚底对齐同一水平线。' + note,
  ].join('\n');
}

export function translateFriendlyError(rawMessage, httpStatus = 0) {
  const msg = String(rawMessage || '').trim();
  if (/failed to fetch|networkerror|load failed|network request failed|econnrefused/i.test(msg)) {
    return '连接不到本机喵宠服务，请确认喵宠桌面程序正在运行后再试';
  }
  if (httpStatus === 413 || /payload too large|entity too large|413/i.test(msg)) {
    return '上传的图片体积过大，请减少单次图片张数或换用尺寸稍小的照片';
  }
  if (httpStatus === 401 || httpStatus === 403 || /api[_\s-]?key|unauthor|invalid.*key|permission|401|403/i.test(msg)) {
    return '接口密钥未通过验证，请检查密钥是否填写完整，或确认该账号支持生图';
  }
  if (httpStatus === 429 || /quota|rate[_\s-]?limit|too many requests|429/i.test(msg)) {
    return '当前接口额度已用尽或请求太频繁，建议稍后再试，或改选其他画图软件接力';
  }
  if (/agy.*not found|no such file.*agy|antigravity.*not|command not found/i.test(msg)) {
    return '本机暂未就绪 Antigravity 直出环境，请改选其他画图软件或使用自填接口';
  }
  if (/python|pil|pillow|module not found/i.test(msg)) {
    return '本机图像处理组件暂未就绪，请重启喵宠桌面程序后再试';
  }
  if (httpStatus === 404 || /not found|404/i.test(msg)) {
    return '当前桌面服务暂不支持这项操作，请确认喵宠已更新到最新版本';
  }
  if (/至少需保留/.test(msg)) {
    return msg;
  }
  if (/timeout|timed out|超时|aborted/i.test(msg)) {
    return '等待出图超时了，建议在「更多设置」切到「极速卡通」或稍后重试';
  }
  if (/empty|no image|invalid image|未能识别|无法解析/i.test(msg)) {
    return '没有识别到有效的猫咪画面，请换一张清晰完整的图片再试';
  }
  if (
    /[\u4e00-\u9fa5]/.test(msg) &&
    !/\/api\/|Traceback|Exception|SyntaxError|TypeError|at\s+\w+|https?:\/\//i.test(msg) &&
    msg.length <= 96
  ) {
    return msg;
  }
  if (httpStatus >= 500) {
    return '处理图片时遇到一点问题，请稍后重试，或换一张清晰的猫咪照片';
  }
  return '操作未能完成，请确认桌面猫宠正在运行后重试';
}
