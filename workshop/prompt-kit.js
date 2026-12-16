// MeowPet 2.0 猫咪工坊：3 档头身比与 8 套无猫材质画风解耦、声明式 450 字预算组合器、统一朝向算子与消歧参考拼合引擎

export const MAX_REF_PHOTOS = 4;
export const MAX_PROMPT_CHARS = 450;
export const DEFAULT_PROPORTION_ID = 'balanced';

const PHOTO_TAG_SPECS = [
  ['front', '正面', '正', '正面真照', '正面真照（正坐）', '真实不对称毛色斑块、眼色与四爪细节'],
  ['closeup', '特写', '特', '面部特写真照', '面部特写', '眼色与面部毛色斑块细节'],
  ['right', '右侧', '右', '右侧真照', '右侧身花纹依据', '右侧身、耳背、四肢与尾巴花纹'],
  ['left', '左侧', '左', '左侧真照', '左侧身花纹依据', '左侧身、耳背、四肢与尾巴花纹'],
];

export const PHOTO_TAG_OPTIONS = PHOTO_TAG_SPECS.map(([id, label, short]) => ({ id, label, short }));
const PHOTO_META = Object.fromEntries(PHOTO_TAG_SPECS.map(([id, , , desc, shortLabel, target]) => [id, { desc, shortLabel, target }]));
const VALID_PHOTO_TAGS = new Set(PHOTO_TAG_OPTIONS.map((t) => t.id));
const describePhotoTag = (tag = '') => PHOTO_META[tag]?.desc || '猫咪真照';
const describePhotoTarget = (tag = '') => PHOTO_META[tag]?.target || '真实不对称毛色斑块、眼色与四爪细节';
export const formatPhotoShortLabel = (tag = '') => PHOTO_META[tag]?.shortLabel || '猫咪真照';

const SANITIZE_PUNCT_RE = /[【】「」①②③④！!]/g;
const OUTLINE_BORDER_RE = /(白边|白色描边|白描边|白框|贴纸|模切|外发光|sticker|white\s*(?:outline|border))/i;

export const PROPORTION_PRESETS = [
  ['chibi', 'Q版大头', '含耳头占总高55%（纯头48%），圆头小身短爪，宽高比0.74二头身Q版'],
  ['balanced', '灵动萌系', '含耳头占总高46%（纯头40%），柔颊短颈蓬松身，宽高比0.63经典萌猫'],
  ['natural', '自然实猫', '含耳头占总高37%（纯头31%），巧脸修长腿匀称身，宽高比0.55自然体态'],
].map(([id, label, shortProportion]) => ({
  id, label, demoUrl: `/workshop/style-demos/proportion-${id}.png`, shortProportion,
}));

export function getProportionPreset(proportionId = DEFAULT_PROPORTION_ID) {
  const clean = String(proportionId || '').trim();
  return PROPORTION_PRESETS.find((p) => p.id === clean)
    || PROPORTION_PRESETS.find((p) => p.id === DEFAULT_PROPORTION_ID)
    || PROPORTION_PRESETS[1];
}

export function resolveProportionText(proportionId = DEFAULT_PROPORTION_ID, { isLocked = false, styleRefCat = null } = {}) {
  if (isLocked) return '严格保持与参考图已锁定2D猫咪完全一致的头身比、脸宽与四肢长短';
  if (styleRefCat) return '严格沿用附图左侧已生成小猫的头身比、脸宽与四肢长短';
  return `${getProportionPreset(proportionId).shortProportion}（严格对齐体型比例素模）`;
}

export const STYLE_PRESETS = [
  ...([
    ['cartoon', '柔光卡通', '柔和绒光', '精绘2D柔光卡通立绘，深色顺滑闭合轮廓与柔绒光影亮眼，缩至80px仍清晰'],
    ['watercolor', '淡彩绘本', '清透治愈', '日系2D淡彩绘本立绘，暖褐手绘闭合勾边与清透浅彩留白，缩至80px仍清透'],
    ['felt', '软萌毛毡', '手工绒感', '无黑线2D平面戳针羊毛毡立绘，蓬松绒感限体内且外缘平整闭合，缩至80px绒感清晰'],
    ['pixel', '复古像素', '掌机颗粒', '精致16位2D复古像素精灵图，硬朗方块像素与1px深色闭合轮廓，缩至80px颗颗分明'],
    ['realistic', '写实手绘', '逼真毛发', '细腻2D写实手绘插画立绘，层次毛流立体光影无粗黑边，缩至80px外缘干净利落'],
    ['anime', '日系动画', '赛璐璐光', '日系动画2D赛璐璐立绘，干净细线闭合勾边与明暗二分星光眼，缩至80px清晰利落'],
    ['crayon', '童趣蜡笔', '油画棒感', '童趣2D油画棒蜡笔立绘，鲜明厚涂颗粒叠色限体内与深色闭合轮廓，缩至80px肌理鲜明'],
    ['ink', '国风水墨', '清雅写意', '东方国风工笔写意水墨2D立绘，松烟墨韵收边与宣纸留白浅赭点彩，缩至80px气韵分明'],
  ].map(([id, label, tag, shortStyle]) => ({
    id, label, tag, demoUrl: `/workshop/style-demos/${id}.png`, swatchUrl: `/workshop/style-demos/swatch-${id}.png`, shortStyle,
  }))),
  {
    id: 'custom', label: '自定义词', tag: '自由填写',
    demoUrl: '/workshop/style-demos/cartoon.png', swatchUrl: '/workshop/style-demos/swatch-cartoon.png', shortStyle: '',
  },
];

export function getStylePreset(styleId = 'cartoon') {
  const clean = String(styleId || '').trim();
  return (!clean || clean === 'dahei') ? STYLE_PRESETS[0] : (STYLE_PRESETS.find((s) => s.id === clean) || STYLE_PRESETS[0]);
}

export function wantsOutlineBorder(styleId = 'cartoon', customStyle = '', styleRefCat = null) {
  if (styleRefCat || getStylePreset(styleId).id !== 'custom') return false;
  return OUTLINE_BORDER_RE.test(String(customStyle || '').trim().slice(0, 36));
}

const cleanCustomStyle = (raw = '', maxCustom = 36) => (
  String(raw || '').replace(SANITIZE_PUNCT_RE, ' ').trim().replace(/\s+/g, ' ').slice(0, maxCustom)
);

export function resolveStyleText(styleId = 'cartoon', customStyle = '', maxCustom = 36, styleRefCat = null) {
  if (styleRefCat) return '严格沿用附图左侧已生成小猫的画风、线条粗细与上色质感，仅学画风比例勿照搬其毛色';
  const preset = getStylePreset(styleId);
  if (preset.id === 'custom') {
    const clean = cleanCustomStyle(customStyle, maxCustom);
    return clean ? `${clean}（2D独立角色立绘，外轮廓清晰闭合）` : STYLE_PRESETS[0].shortStyle;
  }
  return preset.shortStyle || STYLE_PRESETS[0].shortStyle;
}

export const CHROMA_BG_RULE = '边缘紧贴纯品红底（#FF00FF），无渐变阴影光晕，严禁白色外描边与白边';
export const HOLD_NO_HAND_RULE = '画面仅画单只小猫，不出现手部或任何悬吊外物';

const FACING_LOCKS = {
  rightJump: ['四格全程统一朝右跳跃（每格头在右侧、尾在左侧，严禁掉头朝左）', '保持朝右跳跃（头在右侧、尾在左侧，严禁掉头朝左）'],
  right: ['每格统一朝右（头在右侧、尾在左侧，严禁朝左）', '保持朝向画面右侧（头在右侧、尾在左侧，严禁朝左）'],
  left: ['每格统一朝左（头在左侧、尾在右侧，严禁朝右）', '保持朝向画面左侧（头在左侧、尾在右侧，严禁朝右）'],
  front: ['各格保持0°纯正面朝前（严禁侧身偏转）', '保持0°纯正面朝前（严禁侧身或斜身）'],
};

export function facingLock(dir, opts = {}) {
  const { isGrid = false, isFullJump = false } = opts || {};
  const key = String(dir || '').trim().toLowerCase();
  const pair = FACING_LOCKS[key === 'right' && isFullJump ? 'rightJump' : key];
  return pair ? pair[isGrid ? 0 : 1] : '';
}

const CORE_TOKEN_RE = /#FF00FF|^画幅：|头在右侧|头在左侧|0°纯正面|不出现手部/;
const sec = (key, priority, text, compact = null, required = priority <= 0) => (
  text ? { key, priority, required, text, compact } : null
);

function trimClauseGracefully(text, targetSave) {
  let cur = text.replace(/（(?![^）]*#FF00FF)(?![^）]*头在[右左]侧)[^）]*）/g, '');
  if (text.length - cur.length >= targetSave) return cur;
  const [hadPeriod, body] = [/。$/.test(cur), cur.replace(/。$/, '')];
  const idx = body.indexOf('：');
  const [head, clauses] = [idx >= 0 ? body.slice(0, idx + 1) : '', (idx >= 0 ? body.slice(idx + 1) : body).split(/[；，]/).filter(Boolean)];
  while (clauses.length > 1 && text.length - cur.length < targetSave) {
    clauses.pop();
    cur = `${head}${clauses.join('，')}${hadPeriod ? '。' : ''}`;
  }
  return cur;
}

export function composePrompt(sections, maxChars = MAX_PROMPT_CHARS) {
  const limit = Math.max(1, Number(maxChars) || MAX_PROMPT_CHARS);
  const [seenKeys, seenTexts, items] = [new Set(), new Set(), []];
  for (const entry of (Array.isArray(sections) ? sections.flat() : [sections])) {
    if (!entry) continue;
    const isObj = typeof entry === 'object';
    const [text, key] = [String(isObj ? (entry.text ?? entry.line ?? '') : entry).trim(), isObj && entry.key ? String(entry.key) : ''];
    if (!text || (key && seenKeys.has(key)) || seenTexts.has(text)) continue;
    if (key) seenKeys.add(key);
    seenTexts.add(text);
    const rawCompact = isObj ? entry.compact : null;
    const variants = [rawCompact].flat().map((s) => String(s || '').trim()).filter(Boolean);
    const autoPrio = CORE_TOKEN_RE.test(text) ? 0 : (/^(动作|画风|规则|左上|右上|左下|右下|上排|下排)/.test(text) ? 1 : (/^(比例|参考)/.test(text) ? 2 : 3));
    const priority = isObj && Number.isFinite(entry.priority) ? entry.priority : autoPrio;
    items.push({ idx: items.length, current: text, variants, vIdx: -1, priority, required: Boolean((isObj && entry.required) || priority <= 0 || CORE_TOKEN_RE.test(text)) });
  }
  const joinActive = () => items.map((it) => it.current).filter(Boolean).join('\n');
  if (joinActive().length <= limit) return joinActive();
  const order = [...items].sort((a, b) => (b.priority - a.priority) || (b.idx - a.idx));
  for (let progressed = true; joinActive().length > limit && progressed;) {
    progressed = false;
    for (const it of order) {
      if (it.vIdx + 1 < it.variants.length) {
        it.current = it.variants[++it.vIdx];
        progressed = true;
        if (joinActive().length <= limit) return joinActive();
      }
    }
  }
  for (const it of order) {
    if (joinActive().length <= limit) return joinActive();
    if (!it.required) it.current = trimClauseGracefully(it.current, joinActive().length - limit);
  }
  for (const it of order) {
    if (joinActive().length <= limit) return joinActive();
    if (!it.required) it.current = '';
  }
  const out = joinActive();
  return out.length <= limit ? out : out.slice(0, limit);
}

const GAZE_BATCH_RULE = '胸腹肩线、四爪与尾巴位置重合，不探身不拉长脖颈，完整居中不裁切，无地板。';

export const BATCH_META = [
  [0, 'core-1', true, '第 1 批', '静态陪伴', ['idle_open', 'idle_blink', 'read', 'sleep'],
    '四格同一只猫、体型比例一致', '双耳四爪尾巴完整不裁切，不画Zzz、书本、坐垫、爱心或地板。', {}],
  [1, 'core-2', true, '第 2 批', '互动反馈', ['wave', 'jump', 'hold', 'tilt'],
    '四格同一只猫、体型比例一致', '右上小跳保持紧凑团身原地轻蹦（与左下悬空垂挂明显区分），不画爱心、速度线或地板。', { noHand: true }],
  [2, 'core-3', true, '第 3 批', '追蝶轻跑', ['walk_right_0', 'walk_right_1', 'walk_right_2', 'walk_right_3', 'walk_right_4', 'walk_right_5', 'walk_right_6', 'walk_right_7'],
    '八帧3/4立体轻跑追明黄小蝶，不直立', '蝶约猫耳大，还原右侧不对称花纹严禁对称照搬左侧，无速度线或地板。', { cols: 4, rows: 2, facing: 'right' }],
  [3, 'ext-yarn', false, '玩毛线', '原地拨球 4 格', ['yarn_0', 'yarn_1', 'yarn_2', 'yarn_3'],
    '四格微俯盯球、后半身与尾不动，身前偏左置柠檬黄小毛线球（不超猫头1/3）', '柠檬黄毛线球圆润整洁无散落长线头，双耳四爪尾巴完整不裁切，无地板。', { shortPill: '玩毛线', facing: 'front' }],
  [4, 'ext-gaze-4', false, '跟鼠标4向', '上下左右转头', ['gaze_up', 'gaze_right', 'gaze_down', 'gaze_left'],
    '四格正面端坐身躯不动，仅头部大角度转45°（左右以看图人画面为准）', GAZE_BATCH_RULE, { shortPill: '跟鼠标4向' }],
  [5, 'ext-gaze-8', false, '跟鼠标8向', '四角斜向转头', ['gaze_ur', 'gaze_dr', 'gaze_dl', 'gaze_ul'],
    '四格正面端坐身躯不动，仅头部向四角斜转45°（左右以看图人画面为准）', GAZE_BATCH_RULE, { shortPill: '跟鼠标8向' }],
  [6, 'ext-walk-left', false, '独立左走', '左侧追蝶 8 格', ['walk_left_0', 'walk_left_1', 'walk_left_2', 'walk_left_3', 'walk_left_4', 'walk_left_5', 'walk_left_6', 'walk_left_7'],
    '八帧3/4立体轻跑追明黄小蝶，不直立', '蝶约猫耳大，还原左侧不对称花纹严禁对称照搬右侧，无速度线或地板。', { cols: 4, rows: 2, shortPill: '独立左走', facing: 'left' }],
  [7, 'ext-jump-full', false, '完整跳跃', '起跳滞空扑落落地', ['jump_rise', 'jump_apex', 'jump_fall', 'jump_land'],
    '四格同一只猫连贯呈现起跳、滞空、扑落与落地四段跳跃弧线', '身躯舒展有连续跳跃动势（与悬空垂挂明显区分），四周留足边距不裁切，无速度线或地板。', { shortPill: '完整跳跃', facing: 'right', isFullJump: true }],
].map(([index, id, isCore, shortTitle, subtitle, keys, actionHead, promptRule, extra]) => ({
  index, id, isCore, shortTitle, subtitle, keys, actionHead, promptRule, ...extra,
}));

const CELL_RULES = {
  idle: '双耳四爪尾巴完整居中不裁切，不画坐垫、爱心或地板。',
  walkRight: '明黄蝶约猫耳大，准确还原右侧身与四肢不对称花纹严禁对称照搬左侧，无速度线或地板。',
  walkLeft: '明黄蝶约猫耳大，准确还原左侧身与四肢不对称花纹严禁对称照搬右侧，无速度线或地板。',
  yarn: '后半身与尾原地坐稳不动，柠檬黄毛线球整洁无散落长线头，无地板。',
  gaze: '左右以看图人画面为准；胸腹四爪与尾巴保持正面端坐不动，不探身不拉长脖颈，无地板。',
  jumpArc: '保持舒展灵动跳跃动势（与悬空垂挂明显区分），全身居中留足边距不裁切，无速度线或地板。',
};

const WALK_STEP_SPECS = [
  ['上排1', '轻蓄势', '低伏轻蓄势', '左蓄势', '左向低伏轻蓄势', '低伏蓄势，前爪微收尾高翘，笑盯鼻前低飞明黄小蝶', '低伏蓄势盯低蝶'],
  ['上排2', '前探步', '轻快前迈起步', '左探步', '左向轻快前迈', '轻快起步，单前爪柔抬探步、后腿推，小蝶微升', '抬前爪探步蝶微升'],
  ['上排3', '顺蹬起', '后腿顺滑蹬出', '左蹬起', '左向后腿顺蹬', '后腿顺蹬起跳，前爪前伸够蝶、尾放平，小蝶上升', '后腿蹬起伸爪够蝶'],
  ['上排4', '轻腾跃', '低空轻盈腾跃', '左腾跃', '左向低空腾跃', '低空腾跃悬空微展，双前爪轻伸向高位小蝶、后腿舒展', '低空腾跃够高蝶'],
  ['下排1', '轻拂蝶', '空中前扑轻拂', '左拂蝶', '左向空中轻拂', '空中柔顺前扑，单前爪前探微露粉肉垫拂蝶、后腿回收', '前扑露肉垫拂蝶'],
  ['下排2', '软着陆', '前爪软糯轻落', '左着陆', '左向前爪轻落', '前爪软落缓冲、胸微收、尾重新柔顺上扬，小蝶降中位', '前爪软落收胸扬尾'],
  ['下排3', '轻小跑', '四爪轻快衔接', '左小跑', '左向四爪衔接', '四爪交错轻快小跑紧追，圆脸开心微倾，高翘尾轻晃', '四爪小跑紧追晃尾'],
  ['下排4', '圆收步', '圆润收步闭环', '左收步', '左向圆润闭环', '圆润收步聚拢回稳衔接首帧，小蝶落回鼻前中低位闭环', '收步回稳盯低蝶'],
];

const RAW_POSE_ROWS = [
  [0, 'idle_open', '左上', '端坐', '正面端坐', 'idle', '正面乖巧端坐，睁眼温柔平视', '正面端坐睁眼平视', CELL_RULES.idle],
  [0, 'idle_blink', '右上', '眨眼', '自然眨眼', 'idle', '正面端坐，双眼平缓轻闭（平静微弧闭眼线，不笑不上翘），嘴型耳位与端坐一致', '正面端坐平缓闭眼不笑', CELL_RULES.idle],
  [0, 'read', '左下', '陪伴', '趴卧陪伴', 'read', '正面安静俯卧，双前爪收胸前微低头前看', '正面俯卧收前爪微低头', '保持正面俯卧姿态，双耳与尾巴完整不裁切，不画书本、坐垫或地板。'],
  [0, 'sleep', '右下', '熟睡', '蜷缩熟睡', 'sleep', '平视侧身蜷成圆团闭眼安静熟睡，双耳清晰', '平视侧蜷圆团闭眼熟睡', '保持平视视角（勿画纯俯视），不画Zzz气泡、坐垫或地板。'],
  [1, 'wave', '左上', '呼噜', '眯眼呼噜', 'wave', '正面坐稳双前爪安稳落地不抬爪，微仰下巴惬意轻眯眼（不咧嘴笑），尾轻翘', '正面坐稳前爪不抬惬意眯眼', '身躯端正坐稳双前爪不抬起，双耳四爪尾巴完整，不画爱心或地板。'],
  [1, 'jump', '右上', '小跳', '轻盈小跳', 'jump', '原地轻巧小蹦离地，正面微三七紧凑圆润团身（绝不竖直拉长露肚皮），四爪微收胸下', '原地紧凑团身轻蹦收四爪', '保持原地紧凑团身轻蹦（与悬空垂挂明显区分），四周留足边距不裁切，无速度线或地板。'],
  [1, 'hold', '左下', '拎起', '悬空拎起', 'hold', '失重悬空垂挂，身体自然克制不拉细长，双耳微收，双前爪微垂胸前、后爪并拢下垂露尾', '0°正面悬空垂挂四爪微垂', '四周留足边距不贴边，无地板。', { facing: 'front', noHand: true }],
  [1, 'tilt', '右下', '歪头', '好奇歪头', 'idle', '正面端坐小脑袋明显侧歪使双耳一高一低，圆眼好奇平视', '正面端坐歪头双耳高低', '保持正面端坐稳当，头部侧歪角度明显，双耳四爪尾巴完整，不画问号或地板。'],
  ...WALK_STEP_SPECS.map(([corner, short, full, , , desc, compactDesc], i) => [2, `walk_right_${i}`, corner, short, full, 'walk', desc, compactDesc, CELL_RULES.walkRight, { singleDesc: `饱满3/4立体轻跑追明黄小蝶（不直立），${desc}` }]),
  [3, 'yarn_0', '左上', '抬爪', '微抬前爪', 'yarn', '微抬前爪悬在球上方，微俯视专注盯球', '抬前爪悬球上盯球', CELL_RULES.yarn],
  [3, 'yarn_1', '右上', '轻点', '轻按球顶', 'yarn', '前爪轻按球顶，微俯视盯球', '前爪轻按球顶盯球', CELL_RULES.yarn],
  [3, 'yarn_2', '左下', '轻拨', '轻拨微滚', 'yarn', '向另一侧轻拨微滚半个球身，视线随球微移', '轻拨球微滚随球看', CELL_RULES.yarn],
  [3, 'yarn_3', '右下', '勾回', '轻勾回位', 'yarn', '前爪将球轻巧勾回原位闭环', '轻勾球回原位闭环', CELL_RULES.yarn],
  [4, 'gaze_up', '左上', '看上', '看上方', 'gaze', '上仰45°看正上，鼻尖抬露下巴、双瞳贴眼顶', '上仰45°露下巴看上', CELL_RULES.gaze],
  [4, 'gaze_right', '右上', '看右', '看右侧', 'gaze', '右转45°看右侧，鼻尖指右露左颊、双瞳看右', '右转45°露左颊看右', CELL_RULES.gaze],
  [4, 'gaze_down', '左下', '看下', '看下方', 'gaze', '下俯45°看正下，下巴贴胸脸微垂、双瞳沉底', '下俯45°收下巴看下', CELL_RULES.gaze],
  [4, 'gaze_left', '右下', '看左', '看左侧', 'gaze', '左转45°看左侧，鼻尖指左露右颊、双瞳看左', '左转45°露右颊看左', CELL_RULES.gaze],
  [5, 'gaze_ur', '左上', '看右上', '看右上', 'gaze', '斜仰45°看右上，鼻尖指右上露下巴左颊、双瞳看右上', '斜仰45°露左颊看右上', CELL_RULES.gaze],
  [5, 'gaze_dr', '右上', '看右下', '看右下', 'gaze', '斜俯45°看右下，鼻尖朝右下收下巴露左颊、双瞳看右下', '斜俯45°露左颊看右下', CELL_RULES.gaze],
  [5, 'gaze_dl', '左下', '看左下', '看左下', 'gaze', '斜俯45°看左下，鼻尖朝左下收下巴露右颊、双瞳看左下', '斜俯45°露右颊看左下', CELL_RULES.gaze],
  [5, 'gaze_ul', '右下', '看左上', '看左上', 'gaze', '斜仰45°看左上，鼻尖指左上露下巴右颊、双瞳看左上', '斜仰45°露右颊看左上', CELL_RULES.gaze],
  ...WALK_STEP_SPECS.map(([corner, , , short, full, desc, compactDesc], i) => [6, `walk_left_${i}`, corner, short, full, 'walk', desc, compactDesc, CELL_RULES.walkLeft, { singleDesc: `饱满3/4立体轻跑追明黄小蝶（不直立），${desc}` }]),
  [7, 'jump_rise', '左上', '起跳', '起跳上升', 'jump', '斜三七侧身向右上方轻快蹬跃起跳，后腿蹬直离地、双前爪右上轻扑、双耳竖起、尾自然轻扬', '斜侧向右上蹬跃起跳', CELL_RULES.jumpArc],
  [7, 'jump_apex', '右上', '滞空', '空中滞空', 'jump', '轻盈悬空跃至弧顶最高点，身躯舒展优美微弓、四肢自然轻收腾空、圆眼亮晶晶看右下方', '跃至弧顶悬空微弓看右下', CELL_RULES.jumpArc],
  [7, 'jump_fall', '左下', '扑落', '优雅扑落', 'jump', '顺势向右下方轻巧俯冲扑落，双前爪右下舒展准备稳接、后腿微收、尾优雅高扬平衡', '向右下轻巧俯冲扑落扬尾', CELL_RULES.jumpArc],
  [7, 'jump_land', '右下', '落地', '稳健落地', 'jump', '四爪轻巧稳健落稳缓冲站定，身躯自然舒展微向前倾承重、尾欢快微扬保持平衡', '四爪稳健落稳缓冲微扬尾', CELL_RULES.jumpArc],
];

export const POSE_SLOTS = RAW_POSE_ROWS.map(([batch, key, corner, short, full, mode, desc, compactDesc, singleRule, extra = {}], index) => {
  const bMeta = BATCH_META[batch];
  const autoSingleDesc = mode === 'yarn'
    ? `身前偏左置柠檬黄小毛线球（不超猫头1/3），${desc}`
    : (mode === 'gaze' ? `正面端坐身躯不动，头部${desc}` : desc);
  return {
    index, key, batch, isCore: bMeta.isCore, corner, short, full, mode, desc, compactDesc,
    singleDesc: extra.singleDesc || autoSingleDesc, singleRule,
    ...(bMeta.facing ? { facing: bMeta.facing } : {}),
    ...(bMeta.isFullJump ? { isFullJump: true } : {}),
    ...extra,
  };
});

export const POSE_INDEX_BY_KEY = Object.fromEntries(POSE_SLOTS.map((s) => [s.key, s.index]));

export const PREVIEW_MODES = [
  ['idle', '端坐眨眼'], ['walk', '真步态散步'], ['run', '小跑'], ['read', '趴卧陪伴'], ['yarn', '玩毛线'],
  ['gaze', '鼠标跟随'], ['jump', '跳跃'], ['hold', '拎起晃荡'], ['wave', '呼噜享受'], ['sleep', '熟睡'],
].map(([id, label]) => ({ id, label }));

export function normalizeAgentItem(it = {}) {
  const id = String(it.id || '').trim().toLowerCase();
  const name = String(it.name || id).trim() || id;
  const isGuide = String(it.mode || 'mcp').trim().toLowerCase() === 'guide';
  const [connected, pathDrift, managedByMagpie] = [Boolean(it.connected), Boolean(it.pathDrift), Boolean(it.managedByMagpie)];
  const installed = Boolean(it.installed || connected);
  const subNote = String(it.detail || '').trim()
    || (!isGuide && pathDrift ? '原程序位置已移动或删除，点右侧按钮更新即可恢复' : (!isGuide && connected ? '已正常联动，无需额外配置' : String(it.configPath || '')));
  const badge = (!isGuide && pathDrift) ? { text: '位置已变动', cls: 'is-drift', dot: false }
    : ((!isGuide && connected) ? { text: '已接入', cls: 'is-connected', dot: true }
      : ((!isGuide && managedByMagpie) ? { text: '由 Magpie 托管', cls: 'is-magpie', dot: false }
        : (installed ? { text: '已安装', cls: 'is-installed', dot: false } : { text: '未检测到', cls: 'is-missing', dot: false })));
  return { id, name, isGuide, connected, pathDrift, managedByMagpie, installed, snippet: String(it.snippet || '').trim(), subNote, badge };
}

const LOCKED_REF_PLANS = [
  { primary: [['idle_open', '画风与正面基准']], fallbacks: [['read', '体型与毛色参考'], ['idle_blink', '表情与脸型参考'], ['tilt', '头部转向参考'], ['wave', '正面端坐参考'], ['sleep', '蜷缩体量参考']] },
  { primary: [['idle_open', '画风与正面基准'], ['read', '体型与毛色参考']], fallbacks: [['idle_blink', '表情与脸型参考'], ['tilt', '头部转向参考'], ['wave', '正面端坐参考'], ['sleep', '蜷缩体量参考']] },
  { primary: [['idle_open', '画风与正面基准']], fallbacks: [['read', '体型与毛色参考'], ['wave', '正面端坐参考'], ['tilt', '头部转向参考'], ['walk_right_0', '右侧步态基准']], cap: 1 },
  { primary: [['idle_open', '画风与正面基准'], ['read', '低头俯视参考']], fallbacks: [['tilt', '头部转向参考'], ['wave', '正面端坐参考'], ['idle_blink', '表情与脸型参考']] },
  { primary: [['idle_open', '画风与正面基准'], ['tilt', '头部转向参考']], fallbacks: [['read', '体型与毛色参考'], ['wave', '正面端坐参考']] },
  { primary: [['idle_open', '画风与正面基准']], altSecond: [['gaze_up', '转头角度参考'], ['gaze_right', '转头角度参考']], fallbacks: [['tilt', '头部转向参考'], ['read', '体型与毛色参考']] },
  { primary: [['idle_open', '画风与正面基准']], fallbacks: [['read', '体型与毛色参考'], ['wave', '正面端坐参考'], ['tilt', '头部转向参考'], ['walk_left_0', '左侧步态基准']], cap: 1 },
  { primary: [['idle_open', '画风与正面基准'], ['jump', '正面跃起参考']], fallbacks: [['read', '体型与毛色参考'], ['tilt', '头部转向参考'], ['wave', '正面端坐参考']] },
];

export function selectLockedFramesForBatch(batchIndex = 0, getFrameByKey = () => null) {
  const plan = LOCKED_REF_PLANS[Math.max(0, Math.min(BATCH_META.length - 1, Number(batchIndex) || 0))] || LOCKED_REF_PLANS[0];
  const resolve = (k) => {
    const hit = typeof getFrameByKey === 'function' ? getFrameByKey(k) : null;
    return hit ? (hit.img || hit) : null;
  };
  const toEntries = (pairs = []) => pairs.map(([key, label]) => ({ key, img: resolve(key), label })).filter((x) => x.img);
  const out = [...toEntries(plan.primary), ...toEntries(plan.altSecond).slice(0, 1)];
  if (out.length === 0) out.push(...toEntries(plan.fallbacks).slice(0, 1));
  return plan.cap ? out.slice(0, plan.cap) : out;
}

export function selectReferencePhotosForBatch({
  batchIndex = 0, refPhotos = [], userPhotos = [], userPhotoImg = null, hasLockedRef = false, requireImg = false,
} = {}) {
  const bIdx = Math.max(0, Math.min(BATCH_META.length - 1, Number(batchIndex) || 0));
  const raw = Array.isArray(userPhotos) && userPhotos.length > 0 ? userPhotos : (Array.isArray(refPhotos) ? refPhotos : []);
  const list = raw.map((it, i) => (it && typeof it === 'object' && (!requireImg || it.img)
    ? { ...it, tag: VALID_PHOTO_TAGS.has(it.tag) ? it.tag : '', _idx: i } : null)).filter(Boolean).slice(0, MAX_REF_PHOTOS);
  if (list.length === 0 && userPhotoImg && (!requireImg || typeof userPhotoImg === 'object')) {
    list.push({ img: typeof userPhotoImg === 'object' ? userPhotoImg : null, tag: '', _idx: 0 });
  }
  if (list.length === 0) return [];
  const pickOne = (...tags) => tags.map((t) => list.find((p) => p.tag === t)).filter(Boolean).slice(0, 1);
  if (bIdx === 0 && !hasLockedRef) return ['front', 'closeup', ''].flatMap((t) => list.filter((p) => p.tag === t)).slice(0, 2);
  if (bIdx === 2 || bIdx === 6) {
    const side = pickOne(bIdx === 2 ? 'right' : 'left');
    return side.length > 0 ? side : (hasLockedRef ? [] : pickOne('front', 'closeup', ''));
  }
  if (bIdx === 7 && pickOne('right').length > 0) return pickOne('right');
  return hasLockedRef ? pickOne('closeup') : pickOne('closeup', 'front', '');
}

export function cleanTraitText(traits = '', maxLen = 60) {
  return String(traits || '').replace(SANITIZE_PUNCT_RE, ' ').trim().replace(/\s+/g, '，').slice(0, maxLen);
}

const ensurePeriod = (text = '') => {
  const s = String(text || '').replace(/[！!]/g, '。').trim();
  return !s ? '' : (/。$/.test(s) ? s : `${s}。`);
};

function buildReferenceSection({ pickedPhotos = [], isLocked = false, isBatch = false, batchIndex = 0, hasMirrorGuide = false, styleRefCat = null }) {
  const [tail, shortTail] = ['勿照搬附图底色分栏或文字。', '勿抄底色文字。'];
  const [first, second] = pickedPhotos;
  if (batchIndex === 6 && hasMirrorGuide) {
    const mirror = isBatch ? '按左栏去色对称姿态轮廓对应八格朝左追蝶轻跑' : '按第1栏去色对称姿态轮廓还原朝左追蝶姿态';
    const style = `${isBatch ? '右上图' : '第2栏'}${isLocked ? '锁定2D画风、头身比与面部特征' : '仅参考画风与头身比'}`;
    const photo = first ? `；${isBatch ? '右下图' : '最右图'}${describePhotoTag(first.tag)}仅提取${describePhotoTarget(first.tag)}（禁照搬真照静态站姿）` : '';
    return sec('ref', 2, `参考：${mirror}；${style}${photo}，${tail}`,
      `参考：左去色轮廓定左跑姿态，${isLocked ? '右上锁2D画风比例' : '右上学画风比例'}${first ? '，真照取左身花纹' : ''}，${shortTail}`);
  }
  if (isLocked) {
    const [full, short] = first
      ? [`左图2D成品锁定画风与头身比；右图${describePhotoTag(first.tag)}仅补充${describePhotoTarget(first.tag)}（禁照搬真照静态站姿，保持2D画风）`,
         `左2D成品锁画风比例，右${describePhotoTag(first.tag)}补对应角度花纹（禁照搬站姿）`]
      : ['严格锁定参考图中同一只2D猫咪的画风、头身比、毛色与花纹', '锁定附图2D猫咪画风、头身比与毛色花纹'];
    return sec('ref', 2, `参考：${full}，${tail}`, `参考：${short}，${shortTail}`);
  }
  const subject = isBatch ? '同一只完整猫咪' : '一只完整猫咪';
  if (!styleRefCat) {
    if (!first) {
      return sec('ref', 2, `参考：左栏体型比例素模锁头身比，右栏无猫画风材质球仅学线条笔触与上色质感，画${subject}，${tail}`,
        `参考：左素模锁比例、右无猫材质球学笔触，画${subject}，${shortTail}`);
    }
    const photoSrc = second ? `综合中栏${describePhotoTag(first.tag)}与右栏${describePhotoTag(second.tag)}` : `参考右栏${describePhotoTag(first.tag)}`;
    const rule = pickedPhotos.every((p) => p?.tag === 'closeup')
      ? '精准还原眼色与面部毛色斑块，不补对称花纹或多余斑点'
      : '严格按真照逐部位还原真实不对称毛色分布，不补对称花纹或多余斑点';
    return sec('ref', 2, `参考：左栏上方体型比例素模锁头身比、下方无猫画风材质球仅学笔触上色；${photoSrc}，${rule}，${tail}`,
      `参考：左素模锁比例、无猫材质球学笔触，按真照还原真实不对称毛色，${shortTail}`);
  }
  const full = !first
    ? `仅参考附图已生成小猫的画风与头身比（勿照搬其毛色），画${subject}`
    : `左图仅参考画风与头身比（勿照搬左图毛色），${second ? `综合中图${describePhotoTag(first.tag)}与右图${describePhotoTag(second.tag)}还原真实不对称毛色与眼色` : `按右图${describePhotoTag(first.tag)}还原${describePhotoTarget(first.tag)}`}`;
  const short = !first ? `仅学附图小猫画风比例（勿抄毛色），画${subject}` : '左图学画风比例（勿抄毛色），按右真照还原不对称毛色';
  return sec('ref', 2, `参考：${full}，${tail}`, `参考：${short}，${shortTail}`);
}

const SAFE_MARGIN_FULL = '整图四周及四个边角留足宽阔纯色安全边距、猫咪远离画布边缘与四角';
const CANVAS_SECTIONS = {
  single: sec('canvas', 0,
    `画幅：1:1正方形单只猫咪居中全身图，纯平品红底（#FF00FF），${SAFE_MARGIN_FULL}不裁切，无边框或文字。`,
    '画幅：1:1正方形单只猫咪居中全身图，纯品红底#FF00FF，四周留足边距不裁切，无边框文字。'),
  grid4: sec('canvas', 0,
    `画幅：1:1正方形2×2均匀四格（每格1只独立完整小猫），纯平品红底（#FF00FF），${SAFE_MARGIN_FULL}，格间留白无分割线边框文字。`,
    '画幅：1:1正方形2×2均匀四格（每格1只完整小猫），纯品红底#FF00FF，四周格间留白不裁切，无分割线边框文字。'),
  grid8: sec('canvas', 0,
    `画幅：16:9横幅4列×2行均匀八格2D精灵表（上排1-4、下排1-4，每格1猫1明黄小蝶），纯平品红底（#FF00FF），${SAFE_MARGIN_FULL}，格间留白无框线文字。`,
    '画幅：16:9横幅4×2八格精灵表（上排1-4、下排1-4，每格1猫1明黄小蝶），纯品红底#FF00FF，留足边距无框线文字。'),
};

function assembleCatPrompt({
  canvasSection, actionSection, ruleOpts, batchIndex = 0, cellKey = '',
  proportionId = DEFAULT_PROPORTION_ID, styleId = 'cartoon', customStyle = '',
  styleRefCat = null, traits = '', hasPhoto = false, isLocked = false,
  isBatch = false, hasMirrorGuide = false, refPhotos = [],
}) {
  const pickedPhotos = selectReferencePhotosForBatch({
    batchIndex, cellKey, refPhotos,
    userPhotoImg: (!refPhotos?.length && hasPhoto) ? true : null,
    hasLockedRef: isLocked, requireImg: false,
  });
  const [preset, hasBorder, cleanCustom] = [getStylePreset(styleId), wantsOutlineBorder(styleId, customStyle, styleRefCat), cleanCustomStyle(customStyle, 36)];
  const borderClause = hasBorder ? '；按自定义要求保留均匀外描边，描边外直接接触纯平品红背景，无投影、无卡片框' : `；${CHROMA_BG_RULE}`;
  const shortBorder = hasBorder ? '；按自定义要求保留均匀外描边，描边外直接接触纯平品红背景，无投影、无卡片框' : `；${CHROMA_BG_RULE}`;
  const compactStyle = styleRefCat ? '沿用左图小猫画风笔触（勿抄其毛色）'
    : (preset.id === 'custom' && cleanCustom ? `${cleanCustom}（2D立绘）` : `${(preset.shortStyle || STYLE_PRESETS[0].shortStyle).split('，')[0]}（80px清晰）`);
  const propFull = resolveProportionText(proportionId, { isLocked, styleRefCat });
  const propShort = isLocked ? '与锁定2D猫咪头身比四肢一致'
    : (styleRefCat ? '沿用左图小猫头身比与四肢' : `${getProportionPreset(proportionId).shortProportion.replace(/（纯头\d+%），[^，]+，/, '，')}对齐素模`);
  const cleanTraits = cleanTraitText(traits, 60);
  const ruleParts = [
    facingLock(ruleOpts.facing, { isGrid: ruleOpts.isGrid, isFullJump: ruleOpts.isFullJump }),
    ruleOpts.noHand ? `${ruleOpts.noHandPrefix || ''}${HOLD_NO_HAND_RULE}` : '',
    String(ruleOpts.ruleText || '').replace(/[。！!]+$/, '').trim(),
  ].filter(Boolean);
  return composePrompt([
    canvasSection,
    buildReferenceSection({ pickedPhotos, isLocked, isBatch, batchIndex, hasMirrorGuide, styleRefCat }),
    sec('style', 1, `画风：${resolveStyleText(styleId, customStyle, 36, styleRefCat)}${borderClause}。`, `画风：${compactStyle}${shortBorder}。`, true),
    sec('proportion', 2, `比例：${propFull}。`, `比例：${propShort}。`, true),
    cleanTraits ? sec('traits', 3, `特征：${cleanTraits}（保留真实不对称斑块与眼色，勿画成对称通用猫）。`, [`特征：${cleanTraits}（保留真实不对称毛色）。`, `特征：${cleanTraits}。`], true) : null,
    actionSection,
    ruleParts.length > 0 ? sec('rule', 0, `规则：${ensurePeriod(ruleParts.join('；'))}`) : null,
  ], MAX_PROMPT_CHARS);
}

export function buildBatchPrompt(opts = {}) {
  const bIdx = Math.max(0, Math.min(BATCH_META.length - 1, Number(opts.batchIndex) || 0));
  const [meta, slots] = [BATCH_META[bIdx] || BATCH_META[0], POSE_SLOTS.filter((p) => p.batch === bIdx)];
  const [isLocked, isEight, head] = [Boolean(opts.hasLockedRef && (bIdx > 0 || opts.isEditingLocked)), (meta.cols || 2) * (meta.rows || 2) >= 8 || slots.length >= 8, meta.actionHead || meta.subtitle];
  const actionSection = sec('action', 1, [`动作（${head}）：`, ...slots.map((c) => `${c.corner}：${c.desc}`)].join('\n'), `动作（${head}）：${slots.map((c) => `${c.corner}${c.compactDesc || c.desc}`).join('；')}。`, true);
  return assembleCatPrompt({
    ...opts, batchIndex: bIdx, isLocked, isBatch: true, canvasSection: isEight ? CANVAS_SECTIONS.grid8 : CANVAS_SECTIONS.grid4, actionSection,
    ruleOpts: { facing: meta.facing, isGrid: true, isFullJump: Boolean(meta.isFullJump), noHand: Boolean(meta.noHand), noHandPrefix: '左下悬空格', ruleText: meta.promptRule },
  });
}

export function buildSinglePosePrompt(opts = {}) {
  return assembleCatPrompt({
    ...opts, batchIndex: 0, isLocked: false, isBatch: false, canvasSection: CANVAS_SECTIONS.single,
    actionSection: sec('action', 0, '动作：正面乖巧端坐，双眼明亮温柔平视前方，双耳四爪尾巴完整露出。'),
    ruleOpts: { ruleText: '画面仅画单只猫咪，不画坐垫、爱心或地板。' },
  });
}

export function buildSingleCellPrompt(opts = {}) {
  const slot = POSE_SLOTS[Math.max(0, Math.min(POSE_SLOTS.length - 1, Number(opts.cellIndex) || 0))] || POSE_SLOTS[0];
  const isLocked = (opts.hasLockedRef === null || opts.hasLockedRef === undefined) ? Boolean(slot.batch > 0 || opts.isEditingLocked) : Boolean(opts.hasLockedRef);
  return assembleCatPrompt({
    ...opts, batchIndex: slot.batch, cellKey: slot.key, isLocked, isBatch: false, canvasSection: CANVAS_SECTIONS.single,
    actionSection: sec('action', 1, `动作：${ensurePeriod(slot.singleDesc)}`, slot.compactDesc ? `动作：${ensurePeriod(slot.compactDesc)}` : null, true),
    ruleOpts: { facing: slot.facing, isGrid: false, isFullJump: Boolean(slot.isFullJump), noHand: Boolean(slot.noHand), ruleText: slot.singleRule },
  });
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
  for (const ch of children) {
    if (ch !== null && ch !== undefined && ch !== false) el.append(ch);
  }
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

export const SUPPORTED_IMAGE_EXT_RE = /\.(png|jpe?g|jfif|webp|gif|bmp|avif|heic|heif)$/i;

export function isSupportedImageFile(file) {
  if (!file || typeof file !== 'object') return false;
  return String(file.type || '').trim().toLowerCase().startsWith('image/')
    || SUPPORTED_IMAGE_EXT_RE.test(String(file.name || '').trim());
}

export function loadImage(src, crossOrigin = false) {
  return new Promise((resolve, reject) => {
    const img = new Image();
    if (crossOrigin) img.crossOrigin = 'anonymous';
    img.onload = () => resolve(img);
    img.onerror = () => reject(new Error('无法读取该图片，请换一张清晰的 PNG、JPG 或 WebP 图片试试'));
    img.src = src;
  });
}

const MAGIC_MIMES = [
  ['/9j/', 'image/jpeg'], ['iVBORw0KGgo', 'image/png'],
  ['UklGR', 'image/webp'], ['R0lGOD', 'image/gif'], ['Qk', 'image/bmp'],
];
const EXT_MIMES = [
  [/\.(jpe?g|jfif)$/, 'image/jpeg'], [/\.png$/, 'image/png'], [/\.webp$/, 'image/webp'],
  [/\.gif$/, 'image/gif'], [/\.avif$/, 'image/avif'], [/\.heic$/, 'image/heic'],
  [/\.heif$/, 'image/heif'], [/\.bmp$/, 'image/bmp'],
];

function normalizeImageDataUrlMime(raw, fileName = '') {
  const s = String(raw || '');
  const comma = s.indexOf(',');
  if (!s.startsWith('data:') || comma < 0 || s.slice(0, comma).toLowerCase().startsWith('data:image/')) return s;
  const b64 = s.slice(comma + 1);
  const byMagic = MAGIC_MIMES.find(([prefix]) => b64.startsWith(prefix));
  const lower = String(fileName || '').toLowerCase();
  const byExt = !byMagic && EXT_MIMES.find(([re]) => re.test(lower));
  const mime = byMagic?.[1] || byExt?.[1] || '';
  return mime ? `data:${mime};base64,${b64}` : s;
}

function isBackendNativeRasterDataUrl(raw) {
  const s = String(raw || '');
  const comma = s.indexOf(',');
  if (comma < 0) return false;
  const [header, b64] = [s.slice(0, comma).toLowerCase().replace('image/jpg', 'image/jpeg'), s.slice(comma + 1)];
  return MAGIC_MIMES.slice(0, 4).some(([prefix, mime]) => header.includes(mime) && b64.startsWith(prefix));
}

function makeScratchCanvas(w, h, willReadFrequently = false) {
  const cv = document.createElement('canvas');
  if (!cv || typeof cv.getContext !== 'function') return [cv, null];
  [cv.width, cv.height] = [w, h];
  return [cv, willReadFrequently ? cv.getContext('2d', { willReadFrequently: true }) : cv.getContext('2d')];
}

export function readFileAsDataURL(file, maxEdge = 2200) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = async () => {
      const raw = normalizeImageDataUrlMime(String(reader.result || ''), file?.name || '');
      const [mime, name] = [String(file?.type || '').trim().toLowerCase(), String(file?.name || '').trim()];
      const small = Number(file?.size ?? 0) >= 0 && Number(file?.size ?? 0) < 1_800_000;
      if (small && (mime === 'image/gif' || raw.slice(0, 15).toLowerCase() === 'data:image/gif;')) return resolve(raw);
      if (small && (mime === 'image/png' || (!mime && /\.png$/i.test(name))) && (!name || /\.png$/i.test(name)) && raw.startsWith('data:image/png') && raw.includes('iVBORw0KGgo')) {
        return resolve(raw);
      }
      if (typeof document === 'undefined' || typeof Image === 'undefined') return resolve(raw);
      try {
        const img = await loadImage(raw);
        const [iw, ih] = [Math.max(1, Number(img.naturalWidth || img.width || 1)), Math.max(1, Number(img.naturalHeight || img.height || 1))];
        const sc = Math.min(1, maxEdge / Math.max(iw, ih));
        const [cv, ctx] = makeScratchCanvas(Math.max(1, Math.round(iw * sc)), Math.max(1, Math.round(ih * sc)));
        if (!ctx || typeof ctx.drawImage !== 'function' || typeof cv.toDataURL !== 'function') return resolve(raw);
        ctx.drawImage(img, 0, 0, cv.width, cv.height);
        const pngUrl = String(cv.toDataURL('image/png') || '');
        resolve(pngUrl.startsWith('data:image/png') ? pngUrl : raw);
      } catch {
        if (isBackendNativeRasterDataUrl(raw)) return resolve(raw);
        reject(new Error('当前浏览器暂不支持直接解析该图片格式（如 HEIC），请先转为 JPG 或 PNG 再试'));
      }
    };
    reader.onerror = () => reject(new Error('读取图片失败，请换一张图片再试'));
    reader.readAsDataURL(file);
  });
}

export function detectAlphaBounds(img) {
  const [w, h] = [img.naturalWidth || img.width || 1, img.naturalHeight || img.height || 1];
  const sc = Math.min(1, 220 / Math.max(w, h));
  const [sw, sh] = [Math.max(1, Math.round(w * sc)), Math.max(1, Math.round(h * sc))];
  const [, ctx] = makeScratchCanvas(sw, sh, true);
  ctx.drawImage(img, 0, 0, sw, sh);
  const { data } = ctx.getImageData(0, 0, sw, sh);
  let [minX, minY, maxX, maxY] = [sw, sh, -1, -1];
  for (let y = 0; y < sh; y++) {
    for (let x = 0; x < sw; x++) {
      if (data[(y * sw + x) * 4 + 3] > 20) [minX, maxX, minY, maxY] = [Math.min(minX, x), Math.max(maxX, x), Math.min(minY, y), Math.max(maxY, y)];
    }
  }
  if (maxX < minX) return { empty: true, sx: 0, sy: 0, sw: w, sh: h };
  return { empty: false, sx: Math.max(0, Math.floor(minX / sc)), sy: Math.max(0, Math.floor(minY / sc)), sw: Math.min(w, Math.ceil((maxX - minX + 1) / sc)), sh: Math.min(h, Math.ceil((maxY - minY + 1) / sc)) };
}

function drawContain(ctx, img, x, y, w, h, pad = 18) {
  if (!img) return;
  const [iw, ih] = [img.naturalWidth || img.width || 1, img.naturalHeight || img.height || 1];
  const sc = Math.min(Math.max(1, w - pad * 2) / iw, Math.max(1, h - pad * 2) / ih);
  ctx.drawImage(img, x + (w - iw * sc) / 2, y + (h - ih * sc) / 2, iw * sc, ih * sc);
}

function drawFallbackProportionMannequin(ctx, proportionId, x, y, w, h) {
  const [cx, baseBottom, totalH] = [x + w / 2, y + h - 26, Math.min(h - 52, 290)];
  const headR = totalH * (proportionId === 'chibi' ? 0.255 : (proportionId === 'natural' ? 0.175 : 0.215));
  const bodyR = totalH * ((proportionId === 'chibi' || proportionId === 'natural') ? 0.235 : 0.275);
  ctx.save();
  ctx.fillStyle = '#E6DFD5';
  for (const [cy, r] of [[baseBottom - totalH + headR + 22, headR], [baseBottom - bodyR, bodyR]]) {
    ctx.beginPath();
    ctx.arc(cx, cy, r, 0, Math.PI * 2);
    ctx.fill();
  }
  ctx.restore();
}

const REF_FONT = '600 15px -apple-system, BlinkMacSystemFont, "PingFang SC", "Microsoft YaHei", sans-serif';
const drawRefLabel = (ctx, text, x, y) => { ctx.fillStyle = '#2C2B28'; ctx.font = REF_FONT; ctx.fillText(text, x, y); };

function initRefCanvas(cv, width, height) {
  [cv.width, cv.height] = [width, height];
  const ctx = cv.getContext('2d');
  [ctx.imageSmoothingEnabled, ctx.imageSmoothingQuality, ctx.fillStyle] = [true, 'high', '#D8D6D0'];
  ctx.fillRect(0, 0, width, height);
  return ctx;
}

function drawMirroredContourGuideCell(ctx, srcImg, x, y, w, h) {
  if (!srcImg || typeof document === 'undefined') return false;
  const [sw, sh] = [240, 240];
  const [tmp, tctx] = makeScratchCanvas(sw, sh, true);
  if (!tctx || typeof tctx.getImageData !== 'function' || typeof tctx.createImageData !== 'function') return false;

  const [iw, ih] = [srcImg.naturalWidth || srcImg.width || 1, srcImg.naturalHeight || srcImg.height || 1];
  const sc = Math.min((sw - 20) / iw, (sh - 20) / ih);
  tctx.save();
  tctx.translate(sw, 0);
  tctx.scale(-1, 1);
  tctx.drawImage(srcImg, (sw - iw * sc) / 2, (sh - ih * sc) / 2, iw * sc, ih * sc);
  tctx.restore();

  const d = tctx.getImageData(0, 0, sw, sh)?.data;
  if (!d || d.length < sw * sh * 4) return false;
  const total = sw * sh;
  const [compId, queue] = [new Int32Array(total), new Int32Array(total)];
  let [curComp, mainComp, mainSize] = [0, 0, 0];
  for (let i = 0; i < total; i++) {
    if (compId[i] !== 0 || d[i * 4 + 3] < 32) continue;
    let [head, tail] = [0, 0];
    queue[tail++] = i;
    compId[i] = ++curComp;
    while (head < tail) {
      const p = queue[head++];
      const [px, py] = [p % sw, Math.trunc(p / sw)];
      for (const np of [px > 0 ? p - 1 : -1, px + 1 < sw ? p + 1 : -1, py > 0 ? p - sw : -1, py + 1 < sh ? p + sw : -1]) {
        if (np >= 0 && compId[np] === 0 && d[np * 4 + 3] >= 32) {
          compId[np] = curComp;
          queue[tail++] = np;
        }
      }
    }
    if (tail > mainSize) [mainSize, mainComp] = [tail, curComp];
  }
  if (mainSize < 80) return false;

  const out = tctx.createImageData(sw, sh);
  const o = out.data;
  const lumaAt = (px, py) => 0.299 * d[(py * sw + px) * 4] + 0.587 * d[(py * sw + px) * 4 + 1] + 0.114 * d[(py * sw + px) * 4 + 2];
  for (let py = 1; py < sh - 1; py++) {
    for (let px = 1; px < sw - 1; px++) {
      const [pIdx, idx] = [py * sw + px, (py * sw + px) * 4];
      if (d[idx + 3] < 32) continue;
      let [nearEdge, maxNbLum] = [false, lumaAt(px, py)];
      for (let oy = -2; oy <= 2; oy++) {
        for (let ox = -2; ox <= 2; ox++) {
          const [nx, ny] = [px + ox, py + oy];
          if (ox * ox + oy * oy <= 5 && (nx < 0 || nx >= sw || ny < 0 || ny >= sh || d[(ny * sw + nx) * 4 + 3] < 32)) nearEdge = true;
          if ((ox & 1) === 0 && (oy & 1) === 0 && nx >= 0 && nx < sw && ny >= 0 && ny < sh && d[(ny * sw + nx) * 4 + 3] > 60) {
            maxNbLum = Math.max(maxNbLum, lumaAt(nx, ny));
          }
        }
      }
      if (nearEdge) {
        o.set([68, 64, 59, 255], idx);
      } else if (compId[pIdx] !== mainComp && d[idx] > 165 && d[idx + 1] > 130 && d[idx + 2] < 120 && (d[idx] - d[idx + 2]) > 55) {
        o.set([255, 216, 59, 255], idx);
      } else {
        const lum = lumaAt(px, py);
        o.set(lum < 80 && (maxNbLum - lum) > 68 ? [76, 71, 66, 255] : [223, 220, 212, 255], idx);
      }
    }
  }
  tctx.putImageData(out, 0, 0);
  ctx.drawImage(tmp, x, y, w, h);
  return true;
}

function drawRefCell(ctx, col, x, y, w, h, defaultPad = 18) {
  if (col.mirrorImg) {
    ctx.fillStyle = '#EAE8E2';
    ctx.fillRect(x + 16, y + 14, w - 32, h - 28);
    drawMirroredContourGuideCell(ctx, col.mirrorImg, x + 16, y + 14, w - 32, h - 28);
  } else if (col.img) {
    drawContain(ctx, col.img, x, y, w, h, col.pad ?? defaultPad);
  } else if (col.fallbackProportionId) {
    drawFallbackProportionMannequin(ctx, col.fallbackProportionId, x, y, w, h);
  }
}

function renderMirroredWalkLeftReferenceComposite(cv, { styleCol, photoCol = null, mirrorGuideFrames = [] }) {
  const validFrames = (Array.isArray(mirrorGuideFrames) ? mirrorGuideFrames : []).filter(Boolean);
  const isEight = validFrames.length >= 5;
  const [cols, rows, cellW, cellH] = [isEight ? 4 : 2, 2, isEight ? 196 : 250, isEight ? 212 : 250];
  const [gridW, gridH] = [cols * cellW, rows * cellH];
  const ctx = initRefCanvas(cv, gridW + 460, Math.max(520, gridH + 72));
  ctx.fillStyle = '#EAE8E2';
  ctx.fillRect(24, 48, gridW, gridH);
  for (let i = 0; i < cols * rows; i++) {
    const srcImg = mirrorGuideFrames[i] || validFrames[i % validFrames.length];
    if (srcImg) drawMirroredContourGuideCell(ctx, srcImg, 24 + (i % cols) * cellW, 48 + Math.floor(i / cols) * cellH, cellW, cellH);
  }
  drawRefLabel(ctx, isEight ? '左跑八格姿态轮廓（已去色仅留对称姿态）' : '左跑四格姿态轮廓（已去色仅留对称姿态）', 28, 32);
  const [rightX, rightW] = [gridW + 56, cv.width - (gridW + 56) - 24];
  drawRefLabel(ctx, styleCol.label, rightX, 32);
  if (photoCol?.img) {
    drawRefCell(ctx, { ...styleCol, pad: 14 }, rightX - 4, 46, rightW, 212);
    drawRefLabel(ctx, photoCol.label, rightX, 286);
    drawRefCell(ctx, { ...photoCol, pad: 12 }, rightX - 4, 298, rightW, 212);
  } else {
    drawRefCell(ctx, { ...styleCol, pad: 18 }, rightX - 4, 68, rightW, 400);
  }
  return cv.toDataURL('image/png');
}

const REF_COL_LAYOUTS = [[440, 24, 392, 392, 4], [860, 28, 390, 414, 10], [1280, 28, 392, 416, 10], [1680, 24, 396, 412, 10]];

function renderReferenceColumns(cv, cols) {
  const [width, startX, colW, stepX, labelOffsetX] = REF_COL_LAYOUTS[Math.min(3, Math.max(0, cols.length - 1))];
  const ctx = initRefCanvas(cv, width, 440);
  cols.slice(0, 4).forEach((col, idx) => {
    const bx = startX + idx * stepX;
    drawRefLabel(ctx, col.label, bx + labelOffsetX, 34);
    drawRefCell(ctx, col, bx, 48, colW, 368);
  });
  return cv.toDataURL('image/png');
}

function renderStackedSplitReference(cv, { propCol, swatchCol, photoCols }) {
  const photos = photoCols.slice(0, 2);
  const [leftW, photoW, gap, padX] = [340, 600, 24, 28];
  const ctx = initRefCanvas(cv, padX * 2 + leftW + photos.length * (gap + photoW), 640);
  drawRefLabel(ctx, propCol.label, padX + 8, 34);
  drawRefCell(ctx, { ...propCol, pad: 12 }, padX, 46, leftW, 258);
  drawRefLabel(ctx, swatchCol.label, padX + 8, 342);
  drawRefCell(ctx, { ...swatchCol, pad: 18 }, padX, 354, leftW, 258);
  photos.forEach((pCol, idx) => {
    const px = padX + leftW + gap + idx * (photoW + gap);
    drawRefLabel(ctx, pCol.label, px + 8, 34);
    drawRefCell(ctx, { ...pCol, pad: 12 }, px, 48, photoW, 566);
  });
  return cv.toDataURL('image/png');
}

export function composeReferencePngDataUrl({
  batchIndex = 0, cellKey = '', proportionId = DEFAULT_PROPORTION_ID, proportionImg = null,
  styleRefCat = null, demoImg = null, swatchImg = null, userPhotoImg = null,
  userPhotos = [], refPhotos = [], lockedFrames = [], batch1Imgs = [],
  mirrorGuideFrames = [], isEditingLocked = false,
} = {}) {
  const fallbackLabels = ['画风与正面基准', '体型与毛色参考'];
  const normLocked = (lockedFrames.length > 0
    ? lockedFrames.map((it, i) => ({ img: it?.img || null, label: String(it?.label || '').trim() || fallbackLabels[i] || fallbackLabels[0] }))
    : batch1Imgs.map((img, i) => ({ img, label: fallbackLabels[i] || fallbackLabels[0] }))
  ).filter((x) => x?.img);

  const hasLocked = (batchIndex > 0 || Boolean(isEditingLocked)) && normLocked.length >= 1;
  const pickedPhotos = selectReferencePhotosForBatch({
    batchIndex, cellKey, userPhotos: userPhotos.length > 0 ? userPhotos : refPhotos,
    userPhotoImg, hasLockedRef: hasLocked, requireImg: true,
  });
  const toPhotoCol = (ph) => ({ img: ph.img, label: formatPhotoShortLabel(ph.tag), pad: 14 });
  const cv = document.createElement('canvas');

  const validMirrors = batchIndex === 6 && Array.isArray(mirrorGuideFrames) ? mirrorGuideFrames.filter(Boolean) : [];
  if (batchIndex === 6 && validMirrors.length >= 1) {
    const styleCol = hasLocked
      ? { img: normLocked[0].img, label: normLocked[0].label }
      : { img: !styleRefCat ? (swatchImg || demoImg) : demoImg, label: !styleRefCat ? '画风材质参考' : '画风与比例示范' };
    const photoCol = pickedPhotos[0] ? toPhotoCol(pickedPhotos[0]) : null;
    const cellMatch = String(cellKey || '').match(/^walk_left_([0-7])$/);
    if (cellMatch && mirrorGuideFrames[Number(cellMatch[1])]) {
      const cols = [{ label: '左跑单格姿态轮廓（已去色）', mirrorImg: mirrorGuideFrames[Number(cellMatch[1])] }, { ...styleCol, pad: 20 }];
      return renderReferenceColumns(cv, photoCol ? [...cols, photoCol] : cols);
    }
    if (!cellMatch && validMirrors.length >= 4) {
      return renderMirroredWalkLeftReferenceComposite(cv, { styleCol, photoCol, mirrorGuideFrames });
    }
  }
  if (hasLocked) {
    const cols = normLocked.slice(0, 2).map((f) => ({ img: f.img, label: f.label, pad: 20 }));
    return renderReferenceColumns(cv, pickedPhotos[0] ? [...cols, toPhotoCol(pickedPhotos[0])] : cols);
  }
  const photoCols = pickedPhotos.slice(0, 2).map(toPhotoCol);
  if (!styleRefCat) {
    const propCol = { img: proportionImg || null, fallbackProportionId: getProportionPreset(proportionId).id, label: '体型比例素模', pad: 20 };
    const swatchCol = { img: swatchImg || demoImg, label: '画风材质参考', pad: 20 };
    return photoCols.length > 0 ? renderStackedSplitReference(cv, { propCol, swatchCol, photoCols }) : renderReferenceColumns(cv, [propCol, swatchCol]);
  }
  return renderReferenceColumns(cv, [{ img: demoImg, label: '画风与比例示范', pad: 20 }, ...photoCols]);
}

export async function copyTextSafe(text) {
  const content = String(text || '');
  if (!content) return false;
  try {
    if (navigator.clipboard?.writeText) { await navigator.clipboard.writeText(content); return true; }
  } catch { /* fallback */ }
  try {
    const ta = h('textarea', { readonly: '', style: 'position:fixed;top:-9999px;opacity:0' });
    ta.value = content;
    document.body.appendChild(ta);
    ta.focus();
    ta.select();
    const ok = document.execCommand('copy');
    ta.remove();
    return ok;
  } catch { return false; }
}

export function sampleDominantCatColor(imgEl, fallback = '#5A6B5C') {
  try {
    const [sz, [, ctx]] = [28, makeScratchCanvas(28, 28, true)];
    ctx.drawImage(imgEl, 0, 0, sz, sz);
    const { data } = ctx.getImageData(0, 0, sz, sz);
    let [rS, gS, bS, wS] = [0, 0, 0, 0];
    for (let y = 5; y < sz - 5; y++) {
      for (let x = 5; x < sz - 5; x++) {
        const [r, g, b, a] = data.subarray((y * sz + x) * 4, (y * sz + x) * 4 + 4);
        if (a < 120 || (g > 205 && r < 95 && b < 95) || (r > 200 && b > 200 && g < 95) || (r > 242 && g > 242 && b > 242)) continue;
        const w = 1.4 - (Math.hypot(x - sz / 2, y - sz / 2) / sz);
        [rS, gS, bS, wS] = [rS + r * w, gS + g * w, bS + b * w, wS + w];
      }
    }
    if (wS <= 0.1) return fallback;
    const hex = (n) => Math.max(24, Math.min(220, Math.round(n))).toString(16).padStart(2, '0');
    return `#${hex(rS / wS)}${hex(gS / wS)}${hex(bS / wS)}`;
  } catch { return fallback; }
}

export function translateFriendlyError(rawMessage, httpStatus = 0) {
  const msg = String(rawMessage || '').trim();
  if (/failed to fetch|networkerror|load failed|network request failed|econnrefused/i.test(msg)) {
    return '暂未连接到桌面喵宠服务，请确认喵宠正在运行后再试';
  }
  if (httpStatus === 413 || /payload too large|entity too large/i.test(msg)) {
    return '图片体积较大，请换一张尺寸稍小的图片再试';
  }
  if (/[\u4e00-\u9fa5]/.test(msg) && !/Traceback|SyntaxError|TypeError|ReferenceError/i.test(msg) && msg.length <= 200) {
    return msg;
  }
  return /timeout|timed out|aborted/i.test(msg) ? '等待响应超时，请稍后重试' : '操作暂未完成，请稍后重试';
}
