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
const LEGACY_CLIENT_ID_ALIASES = {
  other: 'web',
  'other-web': 'web',
  'custom-api': 'api',
  custom_api: 'api',
  customapi: 'api',
};

function detectRuntimePlatform(rawPlatform) {
  const explicit = String(rawPlatform || '').trim().toLowerCase();
  if (explicit.startsWith('win')) return 'windows';
  if (explicit === 'darwin' || explicit.startsWith('mac')) return 'darwin';
  if (explicit) return explicit;
  if (typeof navigator !== 'undefined') {
    const navPlat = String(navigator.platform || '').toLowerCase();
    const navUa = String(navigator.userAgent || '').toLowerCase();
    if (navPlat.includes('win') || navUa.includes('windows')) return 'windows';
  }
  return 'darwin';
}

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
    if (!item || (!item.id && !item.name)) continue;
    const rawId = String(item.id || '').trim().toLowerCase();
    let canonId = LEGACY_CLIENT_ID_ALIASES[rawId] || rawId;
    const normName = String(item.name || '').trim().toLowerCase();

    if (!byId.has(canonId) && normName) {
      for (const [existingId, existingVal] of byId.entries()) {
        if (String(existingVal.name || '').trim().toLowerCase() === normName) {
          canonId = existingId;
          break;
        }
      }
    }
    if (!canonId) continue;

    const prev = byId.get(canonId) || {
      id: canonId,
      name: item.name || canonId,
      mode: 'guided',
      installed: false,
      ready: false,
      canOpenApp: false,
    };
    const inferredMode = item.mode
      || (typeof item.direct === 'boolean' ? (item.direct ? 'direct' : 'guided') : prev.mode);
    const installed = typeof item.installed === 'boolean' ? item.installed : prev.installed;
    const ready = typeof item.ready === 'boolean'
      ? item.ready
      : (canonId === 'antigravity' && inferredMode === 'direct' ? Boolean(item.direct) : installed);
    const canOpenApp = typeof item.canOpenApp === 'boolean' ? item.canOpenApp : prev.canOpenApp;

    byId.set(canonId, {
      ...prev,
      id: canonId,
      name: prev.name || item.name || canonId,
      mode: inferredMode,
      installed: Boolean(installed),
      ready: Boolean(ready),
      canOpenApp: Boolean(canOpenApp),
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

  const ranked = Array.from(byId.values()).map((c) => {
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

  ranked.sort((a, b) => (a._rankGroup - b._rankGroup) || (a._orderIdx - b._orderIdx));

  // 按 id 与 name 双重去重兜底，确保任何平台绝不出现重复软件胶囊按钮
  const seenIds = new Set();
  const seenNames = new Set();
  const all = [];
  for (const c of ranked) {
    const idKey = String(c.id || '').trim().toLowerCase();
    const nameKey = String(c.name || '').trim().toLowerCase();
    if (!idKey || seenIds.has(idKey) || (nameKey && seenNames.has(nameKey))) continue;
    seenIds.add(idKey);
    if (nameKey) seenNames.add(nameKey);
    all.push(c);
  }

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

  const hasLocalAiClient = all.some(
    (c) => LOCAL_APP_IDS.has(c.id) && (Boolean(c.ready) || Boolean(c.installed))
  );

  const clients = all.map(({ _rankGroup, _orderIdx, ...rest }) => rest);
  return {
    platform: detectRuntimePlatform(raw?.platform),
    pythonReady: raw?.pythonReady !== false,
    agyAvailable: Boolean(raw?.agyAvailable || agyClient?.ready),
    hasLocalAiClient,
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

export const FINE_STAGE_BATCHES = [
  {
    batchIndex: 1,
    badge: '①',
    title: '基础与走动',
    poses: [
      { slot: '左上', key: 'idle_open', label: '正面端坐待机（睁眼）', desc: '正面端坐待机（睁眼注视，双前爪稳踩地面，尾巴自然低卷）' },
      { slot: '右上', key: 'idle_blink', label: '正面温柔眨眼（闭眼/半眯）', desc: '正面温柔眨眼（闭眼或半眯笑眼，端坐躯干与左上保持一致）' },
      { slot: '左下', key: 'walk_right', label: '向右走侧身（重点展示右侧花纹）', desc: '向右走侧身（面朝右方轻快迈步，重点如实展示右侧身花纹）' },
      { slot: '右下', key: 'walk_left', label: '向左走侧身（重点展示左侧花纹，严禁直接水平镜像！）', desc: '向左走侧身（面朝左方轻快迈步，重点如实展示左侧身花纹，严禁直接水平镜像翻转左下格！）' },
    ],
  },
  {
    batchIndex: 2,
    badge: '②',
    title: '互动与动态',
    poses: [
      { slot: '左上', key: 'wave', label: '举爪招手打招呼', desc: '正面端坐开心举爪招手打招呼' },
      { slot: '右上', key: 'jump', label: '蓄力跃起腾空跳', desc: '蓄力跃起四爪离地轻盈腾空跳' },
      { slot: '左下', key: 'hold', label: '被拎起后颈自然垂挂', desc: '被无形拎起后颈呈细长竖直自然垂挂（四肢自然下垂，严禁画人手、手指或绳子）' },
      { slot: '右下', key: 'tilt', label: '晕眩/困惑歪头', desc: '正面端坐晕眩或困惑好奇歪头（不要画问号气泡或文字）' },
    ],
  },
  {
    batchIndex: 3,
    badge: '③',
    title: '工作与小憩',
    poses: [
      { slot: '左上', key: 'sleep', label: '蜷缩安静趴睡（闭眼）', desc: '低伏地面团成紧凑椭圆形蜷缩安静趴睡（闭眼熟睡）' },
      { slot: '右上', key: 'yarn', label: '开心扑玩毛线球/工作', desc: '俯身双爪开心扑玩拨弄一颗亮粉色毛线球（工作态）' },
      { slot: '左下', key: 'read', label: '低头专注审阅', desc: '正面安静端坐微微低头专注审阅阅读' },
      { slot: '右下', key: 'gaze', label: '抬头向上/侧望好奇', desc: '正面端坐身体不动，抬头向上或侧望好奇注视' },
    ],
  },
];

export function getFineStageBatch(batchIndex = 1) {
  const idx = Number(batchIndex);
  return FINE_STAGE_BATCHES.find((b) => b.batchIndex === idx) || FINE_STAGE_BATCHES[0];
}

export function buildCartoonPrompt({
  clientId = 'antigravity',
  clientName = '',
  mode = 'fast',
  batchIndex = 1,
  anchorFromBatch1 = true,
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
    ? `- 输出方式（${softwareLabel}）：请直接输出高清无压缩的完整单张 2×2 四格大图，方便我拖回喵宠工坊使用。`
    : '- 输出方式：请直接输出高清完整单张 2×2 四格大图，不要拆成多张碎图，也不要加文字、边框线、阴影或水印。';
  const blendClause = cleanStyleText ? `并融入「${cleanStyleText}」的画风质感，` : '';
  const targetStyle = cleanStyleText || '清新可爱的 2D 手绘卡通插画风';

  if (mode === 'full') {
    const batch = getFineStageBatch(batchIndex);
    const poseLines = [
      `- 第 ${batch.batchIndex}/3 组（${batch.title}）四个格子姿势安排（1:1 正方形画布等分 2 列 × 2 行，纯白干净背景 #FFFFFF，四格间留足空白间距，不要画分割线或文字）：`,
      ...batch.poses.map((p, i) => `  ${i + 1}. ${p.slot}：${p.desc}；`),
    ];
    if (batch.batchIndex > 1 && anchorFromBatch1 !== false) {
      return [
        `请严格锁定图 1（第 1 组已定稿的「${targetName}」卡通猫）的画风、线条粗细、头身比、脸部斑点、左右花纹与瞳色，100% 保持同一只猫，动作姿势参照图 2，绘制「全套精绘 · 第 ${batch.batchIndex}/3 组：${batch.title}」四格图（2 列 × 2 行，共 4 个姿势）：`,
        '- 角色锁定（最高优先级）：严禁改变图 1 已定稿猫咪的画风笔触、头身比例、左右不对称斑块、鼻头拼色、四爪白袜高度与尾巴特征；图 2 仅作本组 4 个动作姿态参考，绝不要照抄图 2 的毛色！',
        traitLine,
        asymLine,
        ...poseLines,
        deliveryLine,
      ].join('\n');
    }
    const head = isTextOnly
      ? `请参考上传的猫咪照片，按「${targetStyle}」的艺术画风，为「${targetName}」绘制「全套精绘 · 第 ${batch.batchIndex}/3 组：${batch.title}」四格设定图（2 列 × 2 行，共 4 个姿势）：`
      : `请参照图 1「${refLabel}」的画风与头身比例，${blendClause}把图 2「${targetName}」绘制成同风格「全套精绘 · 第 ${batch.batchIndex}/3 组：${batch.title}」四格设定图（2 列 × 2 行，共 4 个姿势）：`;
    const styleRule = isTextOnly
      ? `- 目标画风（最高优先级）：严格采用「${targetStyle}」的笔触、线条与材质质感，不要保留真实照片质感。`
      : `- 画风要求：保持与「${refLabel}」一致的线条轮廓与头身比例${cleanStyleText ? `并体现「${cleanStyleText}」画风` : ''}，绝不要照抄图 1 的毛色花纹，每只猫居中完整、不压边裁切。`;
    return [head, traitLine, asymLine, styleRule, ...poseLines, deliveryLine].join('\n');
  }

  const fastPoses = [
    '- 四个格子姿势安排（等分 2 列 × 2 行，纯白干净背景 #FFFFFF，不要画分割线或文字）：',
    '  1. 左上：正面端坐睁眼注视，神态自然乖巧；',
    '  2. 右上：侧面朝右轻快迈步；',
    '  3. 左下：蜷缩趴下闭眼安静熟睡；',
    '  4. 右下：被轻轻拎起后颈、四肢自然下垂的呆萌姿态（不要画人手和绳子）。',
  ];
  if (isTextOnly) {
    return [
      `请参考上传的猫咪照片，按「${targetStyle}」的艺术画风，把「${targetName}」绘制成同风格四格标准设定图（2 列 × 2 行，共 4 个姿势）：`,
      traitLine,
      asymLine,
      `- 目标画风（最高优先级）：严格采用「${targetStyle}」的笔触、线条与材质质感，不要保留真实照片质感。`,
      ...fastPoses,
      deliveryLine,
    ].join('\n');
  }

  return [
    `请参照图 1「${refLabel}」的画风与头身比例，${blendClause}把图 2「${targetName}」绘制成同风格猫宠四格标准图（2 列 × 2 行，共 4 个姿势）：`,
    traitLine,
    asymLine,
    ...fastPoses,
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

function isRemoteAiGenerationEndpoint(endpoint) {
  const ep = String(endpoint || '').trim().toLowerCase();
  if (!ep) return false;
  return /\/(cartoon\/generate|row-redraw\/generate|ai-generate)(?:$|\?)/.test(ep);
}

export function translateFriendlyError(rawMessage, httpStatus = 0, endpoint = '') {
  const msg = String(rawMessage || '').trim();
  const isRemoteGen = isRemoteAiGenerationEndpoint(endpoint);
  const explicitKeyFailure = /invalid[_\s-]*api[_\s-]*key|api[_\s-]*key[_\s-]*(invalid|missing|incorrect|error|无效|错误)|incorrect[_\s-]*api[_\s-]*key|x-goog-api-key|missing_api_key|api_auth/i.test(msg);

  if (/failed to fetch|networkerror|load failed|network request failed|econnrefused/i.test(msg)) {
    return '连接不到本机喵宠服务，请确认喵宠桌面程序正在运行后再试';
  }
  if (httpStatus === 413 || /payload too large|entity too large/i.test(msg)) {
    return '上传的图片体积过大，请减少单次图片张数或换用尺寸稍小的照片';
  }

  // 仅当真正调用远端生图接口返回 401/403 或明确报 API 密钥鉴权失败时，才提示密钥未通过验证
  if (
    (isRemoteGen && (httpStatus === 401 || httpStatus === 403 || /unauthor|forbidden|api[_\s-]?key|invalid.*key|http\s*401|http\s*403/i.test(msg))) ||
    (!endpoint && (httpStatus === 401 || httpStatus === 403 || explicitKeyFailure))
  ) {
    if (/[\u4e00-\u9fa5]/.test(msg) && /密钥|权限|登录|授权/.test(msg) && !/Traceback|Exception/i.test(msg) && msg.length <= 160) {
      return msg;
    }
    return '接口密钥未通过验证，请检查密钥是否填写完整，或确认该账号支持生图';
  }

  if (isRemoteGen && (httpStatus === 429 || /quota|rate[_\s-]?limit|too many requests|resource_exhausted|http\s*429/i.test(msg))) {
    return '当前接口额度已用尽或请求太频繁，建议稍后再试，或改选其他画图软件接力';
  }
  if (/agy.*not found|no such file.*agy|未能启动本机\s*Antigravity|未找到本机\s*Antigravity/i.test(msg)) {
    return '本机暂未就绪 Antigravity 直出环境，请改选其他画图软件或使用自填接口';
  }
  if (/Traceback \(most recent call last\)|ModuleNotFoundError|ImportError|No module named\s+['"]?(PIL|numpy|scipy)/i.test(msg)) {
    return '本机图像处理组件暂未就绪，请重启喵宠桌面程序后再试';
  }

  // 后端已给出明确中文业务原因时优先原样透出，绝不误映射成密钥报错
  if (
    /[\u4e00-\u9fa5]/.test(msg) &&
    !/Traceback|SyntaxError|TypeError|ReferenceError|\bat\s+[A-Za-z0-9_.$]+\s*\(/i.test(msg) &&
    msg.length <= 240
  ) {
    return msg;
  }

  if (/permission denied|access is denied|eperm|eacces/i.test(msg)) {
    return '本地目录读写权限受限，请检查用户目录写入权限后重试';
  }
  if (httpStatus === 404) {
    return '当前桌面服务暂不支持这项操作，请确认喵宠已更新到最新版本';
  }
  if (/timeout|timed out|deadline exceeded|aborted/i.test(msg)) {
    return '处理等待超时了，请稍后重试';
  }
  if (/empty|no image|invalid image/i.test(msg)) {
    return '没有识别到有效的猫咪画面，请换一张清晰完整的图片再试';
  }
  if (httpStatus >= 500) {
    return '处理图片时遇到一点问题，请稍后重试，或换一张清晰的猫咪照片';
  }
  return '操作未能完成，请确认桌面猫宠正在运行后重试';
}
