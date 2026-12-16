// MeowPet 2.0 猫咪工坊：3 档头身比（Q版大头/灵动萌系/自然实猫）与 8 套内置画风彻底解耦、核心 3 批 + 5 项扩展动作（32 格）、零毒丸定向参考路由、消歧拼合语义标签与 80px 清晰度短行分层提示词引擎

export const MAX_REF_PHOTOS = 4;

export const PHOTO_TAG_OPTIONS = [
  { id: 'front', label: '正面', short: '正' },
  { id: 'closeup', label: '特写', short: '特' },
  { id: 'right', label: '右侧', short: '右' },
  { id: 'left', label: '左侧', short: '左' },
];

const VALID_PHOTO_TAGS = new Set(PHOTO_TAG_OPTIONS.map((t) => t.id));

export const DEFAULT_PROPORTION_ID = 'balanced';

export const PROPORTION_PRESETS = [
  {
    id: 'chibi',
    label: 'Q版大头',
    demoUrl: '/workshop/style-demos/proportion-chibi.png',
    shortProportion: '含耳头部约占总高55%（去耳纯头约占48%），圆鼓鼓大头配软萌小身子与短圆爪、不收细脖颈，整体宽高比约0.74，软萌二头身Q版体态',
  },
  {
    id: 'balanced',
    label: '灵动萌系',
    demoUrl: '/workshop/style-demos/proportion-balanced.png',
    shortProportion: '含耳头部约占总高46%（去耳纯头约占40%），柔和脸颊配自然短颈与蓬松坐姿身躯，整体宽高比约0.63，灵动可爱的经典萌猫体态',
  },
  {
    id: 'natural',
    label: '自然实猫',
    demoUrl: '/workshop/style-demos/proportion-natural.png',
    shortProportion: '含耳头部约占总高37%（去耳纯头约占31%），优雅小巧脸型配纤细修长前腿与匀称自然坐姿身躯，整体宽高比约0.55，贴近真实比例的纤细优雅体态',
  },
];

export function getProportionPreset(proportionId = DEFAULT_PROPORTION_ID) {
  const clean = String(proportionId || '').trim();
  return PROPORTION_PRESETS.find((p) => p.id === clean)
    || PROPORTION_PRESETS.find((p) => p.id === DEFAULT_PROPORTION_ID)
    || PROPORTION_PRESETS[1];
}

export function resolveProportionText(proportionId = DEFAULT_PROPORTION_ID, { isLocked = false, styleRefCat = null } = {}) {
  if (isLocked) {
    return '严格保持与参考图中已锁定2D猫咪完全一致的头身比、脸颊宽度与四肢长短，跨格体量统一';
  }
  if (styleRefCat) {
    return '严格沿用参考图左侧已生成小猫的头身比、脸颊宽度与四肢长短，保持体态一致';
  }
  const preset = getProportionPreset(proportionId);
  return `${preset.shortProportion}（严格对齐体型比例素模）`;
}

function buildProportionLine(proportionId = DEFAULT_PROPORTION_ID, { isLocked = false, styleRefCat = null } = {}) {
  return `比例：${resolveProportionText(proportionId, { isLocked, styleRefCat })}。`;
}

export const STYLE_PRESETS = [
  {
    id: 'cartoon',
    label: '柔光卡通',
    tag: '柔和绒光',
    desc: '顺滑深色轮廓配丝绒柔光渐变与亮泽大眼，百搭耐看',
    demoUrl: '/workshop/style-demos/cartoon.png',
    swatchUrl: '/workshop/style-demos/swatch-cartoon.png',
    shortStyle: '软萌精绘2D柔和绒光卡通角色立绘，清晰顺滑深色闭合外轮廓，内部为柔和绒毛渐变光影与通透亮泽大眼，轮廓与色块分明，缩至80px小尺寸依然清晰灵动',
  },
  {
    id: 'watercolor',
    label: '淡彩绘本',
    tag: '清透治愈',
    desc: '细腻暖褐手绘线稿配轻盈通透淡彩与柔和笔触，清新不脏花',
    demoUrl: '/workshop/style-demos/watercolor.png',
    swatchUrl: '/workshop/style-demos/swatch-watercolor.png',
    shortStyle: '清新治愈2D日系淡彩绘本角色立绘，细腻流畅暖褐手绘笔触闭合勾边，内部以明亮清透的浅淡彩与轻柔彩铅毛流轻染、大面积亮白透气留白，缩至80px小尺寸保持清浅通透质感，不写实、不脏花出界',
  },
  {
    id: 'felt',
    label: '软萌毛毡',
    tag: '手工绒感',
    desc: '无黑线手工羊毛毡玩偶质感配亮黑玻璃珠眼，软糯暖呼呼',
    demoUrl: '/workshop/style-demos/felt.png',
    swatchUrl: '/workshop/style-demos/swatch-felt.png',
    shortStyle: '无黑线2D平面手工戳针羊毛毡玩偶立绘（非微距摄影），厚实蓬松羊毛绒质感仅在身体内部，亮黑玻璃珠光泽眼，外轮廓利落平整实心闭合，缩至80px小尺寸依然能一眼看出羊毛毡绒感，无散落飞毛',
  },
  {
    id: 'pixel',
    label: '复古像素',
    tag: '掌机颗粒',
    desc: '经典掌机硬朗像素精灵，大颗粒分明、小尺寸辨识度最高',
    demoUrl: '/workshop/style-demos/pixel.png',
    swatchUrl: '/workshop/style-demos/swatch-pixel.png',
    shortStyle: '精致16位2D复古像素游戏精灵图，大颗粒硬朗方块像素与深色1像素清晰闭合外轮廓，无抗锯齿模糊，缩至80px小尺寸仍颗颗分明',
  },
  {
    id: 'realistic',
    label: '写实手绘',
    tag: '逼真毛发',
    desc: '细腻手绘层次绒毛与温暖立体光影，高度还原毛发质感',
    demoUrl: '/workshop/style-demos/realistic.png',
    swatchUrl: '/workshop/style-demos/swatch-realistic.png',
    shortStyle: '细腻写实2D手绘宠物插画角色立绘，丰富层次暖色毛发笔触与立体自然光影，无黑色卡通粗描边，明暗对比清晰耐看，缩至80px小尺寸仍保留丝滑写实毛流质感，外边缘干净利落无杂毛与白边',
  },
  {
    id: 'anime',
    label: '日系动画',
    tag: '赛璐璐光',
    desc: '日系动画电影硬边明暗二分与星光宝石眼，灵动有神',
    demoUrl: '/workshop/style-demos/anime.png',
    swatchUrl: '/workshop/style-demos/swatch-anime.png',
    shortStyle: '日系动画电影2D赛璐璐角色立绘，干净利落细线闭合勾边，硬边明暗二分色块光影与超大高光星光宝石眼，缩至80px小尺寸眼神与赛璐璐色块清晰利落',
  },
  {
    id: 'crayon',
    label: '童趣蜡笔',
    tag: '油画棒感',
    desc: '粗犷鲜明的油画棒厚涂颗粒笔触，童趣手绘感十足',
    demoUrl: '/workshop/style-demos/crayon.png',
    swatchUrl: '/workshop/style-demos/swatch-crayon.png',
    shortStyle: '温暖童趣2D油画棒蜡笔绘本角色立绘，粗犷鲜明的厚涂蜡笔颗粒笔触与明快冷暖叠色仅限身体内部，柔和深色闭合外轮廓，缩至80px小尺寸仍能看出鲜明油画棒肌理，无散落粉尘',
  },
  {
    id: 'ink',
    label: '国风水墨',
    tag: '清雅写意',
    desc: '松烟浓淡晕染配宣纸留白与淡彩青玉眼，东方清雅气韵',
    demoUrl: '/workshop/style-demos/ink.png',
    swatchUrl: '/workshop/style-demos/swatch-ink.png',
    shortStyle: '东方国风清雅工笔兼写意水墨2D角色立绘，流畅松烟浓淡墨韵与干笔韵律自然收边（无生硬粗黑死线），胸腹大片通透宣纸留白配淡雅浅赭石点彩与清雅青玉眼眸，缩至80px小尺寸水墨留白气韵分明，无墨点飞溅出界',
  },
  {
    id: 'custom',
    label: '自定义词',
    tag: '自由填写',
    desc: '输入任意画风词（如厚涂油画、针织毛线），要白边可直接写明',
    demoUrl: '/workshop/style-demos/cartoon.png',
    swatchUrl: '/workshop/style-demos/swatch-cartoon.png',
    shortStyle: '',
  },
];

export function getStylePreset(styleId = 'cartoon') {
  const clean = String(styleId || '').trim();
  if (!clean || clean === 'dahei') return STYLE_PRESETS[0];
  return STYLE_PRESETS.find((s) => s.id === clean) || STYLE_PRESETS[0];
}

const OUTLINE_BORDER_RE = /(白边|白色描边|白描边|白框|贴纸|模切|外发光|sticker|white\s*(?:outline|border))/i;

export function wantsOutlineBorder(styleId = 'cartoon', customStyle = '', styleRefCat = null) {
  if (styleRefCat) return false;
  const preset = getStylePreset(styleId);
  if (preset.id !== 'custom') return false;
  const clean = String(customStyle || '').trim().slice(0, 36);
  return OUTLINE_BORDER_RE.test(clean);
}

export function resolveStyleText(styleId = 'cartoon', customStyle = '', maxCustom = 36, styleRefCat = null) {
  if (styleRefCat) {
    return '严格沿用参考图左侧已生成小猫的画风、线条粗细与上色材质质感，仅学习其画风与比例，勿照搬左侧小猫的毛色花纹';
  }
  const preset = getStylePreset(styleId);
  if (preset.id === 'custom') {
    const clean = String(customStyle || '').replace(/[【】「」①②③④！!]/g, ' ').trim().replace(/\s+/g, ' ').slice(0, maxCustom);
    return clean ? `${clean}（2D独立角色立绘，外轮廓清晰闭合）` : STYLE_PRESETS[0].shortStyle;
  }
  return preset.shortStyle || STYLE_PRESETS[0].shortStyle;
}

function buildStyleLine(styleId = 'cartoon', customStyle = '', styleRefCat = null) {
  const styleText = resolveStyleText(styleId, customStyle, 36, styleRefCat);
  const borderClause = wantsOutlineBorder(styleId, customStyle, styleRefCat)
    ? '；按自定义要求保留均匀外描边，描边外直接接触纯平品红背景，无投影、无卡片框'
    : '；角色边缘直接接触纯品红底色，严禁白色外描边、外白边、发光光晕、阴影或品红反光';
  return `画风：${styleText}${borderClause}。`;
}

export const CHROMA_BG_RULE = '纯平纯品红背景（精确色号 #FF00FF），无渐变、无阴影与反光、无白色外描边，纯背景与角色干净分离';

export const HOLD_NO_HAND_RULE = '画面仅画单只小猫，不出现手部或任何悬吊外物';

const GAZE_BATCH_RULE = '胸腹肩线、四爪与尾巴位置重合，不探身不拉长脖颈，完整居中不裁切，无地板。';
const GAZE_SINGLE_RULE = '左右以看图人画面为准；胸腹肩线、四爪与尾巴保持正面端坐稳当不动，仅头部大角度转向不探身不拉长脖颈，无地板。';

const YARN_BATCH_RULE = '全程保持0°正面居中端坐不侧身，毛线球直径不超猫头1/3、整洁圆球无散落长线头，双耳四爪尾巴完整不裁切，无地板。';
const YARN_SINGLE_RULE = '保持0°正面居中端坐、后半身与尾巴原地坐稳不动；身前正下方略偏左的柠檬黄小毛线球小巧圆润（直径不超过猫头1/3、无散落长线头），无地板。';

const WALK_RIGHT_BATCH_RULE = '朝右饱满圆润3/4立体轻跑追蝶（头与明黄小蝴蝶在每格右侧、尾在左侧，不直立站起，每帧有自然肩背起伏、偶尔微露粉嫩肉垫与灵动蓬松大尾巴，绝不画僵硬平面纸片）；明黄小蝴蝶约一只猫耳大小清晰醒目；逐一还原右侧脸与右耳背、右肩背与躯干右侧色块边界、前后腿毛色与短袜花纹、尾巴右侧花纹，明令禁止左右对称照搬左侧花纹；8帧头身比、开心微微笑意与毛色花纹完全统一，不裁切，无速度线、无地板或多余道具。';
const WALK_RIGHT_SINGLE_RULE = '朝右饱满圆润3/4立体轻跑追蝶（头与明黄小蝴蝶在画面右侧、尾在左侧，不直立站起，保持自然肩背起伏与灵动大尾巴，明黄小蝴蝶约一只猫耳大小）；准确还原右侧身毛色斑块与四爪花纹，严禁对称照搬左侧，无速度线或地板。';

const WALK_LEFT_BATCH_RULE = '朝左饱满圆润3/4立体轻跑追蝶（头与明黄小蝴蝶在每格左侧、尾在右侧，不直立站起，每帧有自然肩背起伏、偶尔微露粉嫩肉垫与灵动蓬松大尾巴，绝不画僵硬平面纸片）；明黄小蝴蝶约一只猫耳大小清晰醒目；逐一还原左侧脸与左耳背、左肩背与躯干左侧色块边界、前后腿毛色与短袜花纹、尾巴左侧花纹，明令禁止左右对称照搬右侧花纹；8帧头身比、开心微微笑意与毛色花纹完全统一，不裁切，无速度线、无地板或多余道具。';
const WALK_LEFT_SINGLE_RULE = '朝左饱满圆润3/4立体轻跑追蝶（头与明黄小蝴蝶在画面左侧、尾在右侧，不直立站起，保持自然肩背起伏与灵动大尾巴，明黄小蝴蝶约一只猫耳大小）；准确还原左侧身毛色斑块与四爪花纹，严禁对称照搬右侧，无速度线或地板。';

const JUMP_ARC_SINGLE_RULE = '全程保持朝向画面右侧（头在右侧、尾在左侧，严禁掉头朝左），保持舒展灵动的自然跳跃动势（与悬空垂挂明显区分），全身居中四周留足边距不裁切双耳四爪与尾巴，无速度线或地板。';

export const BATCH_META = [
  {
    index: 0, id: 'core-1', isCore: true, shortTitle: '第 1 批', subtitle: '静态陪伴', title: '第 1 批 · 静态陪伴',
    keys: ['idle_open', 'idle_blink', 'read', 'sleep'],
    guideNew: '下载参考图并复制指令 → 发给豆包 / 即梦 / ChatGPT / Gemini → 贴回四格图',
    guideLocked: '已锁定当前猫咪花纹 → 下载角色锁定图并复制指令 → 贴回四格图',
    subnote: '',
    actionHead: '四格同一只猫、体型比例一致',
    promptRule: '双耳四爪尾巴完整不裁切，不画Zzz、书本、坐垫、爱心或地板。',
  },
  {
    index: 1, id: 'core-2', isCore: true, shortTitle: '第 2 批', subtitle: '互动反馈', title: '第 2 批 · 互动反馈',
    keys: ['wave', 'jump', 'hold', 'tilt'],
    guideLocked: '已用已有成品锁定花纹 → 下载角色锁定图并复制指令 → 贴回四格图',
    guideUnlocked: '建议先完成第 1 批锁定花纹，或直接下载参考图生图 → 贴回四格图',
    subnote: '',
    actionHead: '四格同一只猫、体型比例一致',
    promptRule: '左下悬空格画面仅画单只小猫，不出现手部或任何悬吊外物；右上轻盈小跳保持紧凑圆润团身原地轻蹦（绝不竖直拉长仰身露大肚皮，与左下垂挂明显区分），左下拎起保持0°纯正面，不画爱心、速度线或地板。',
  },
  {
    index: 2, id: 'core-3', isCore: true, cols: 4, rows: 2, shortTitle: '第 3 批', subtitle: '追蝶轻跑', title: '第 3 批 · 追蝶轻跑（8 格）',
    keys: ['walk_right_0', 'walk_right_1', 'walk_right_2', 'walk_right_3', 'walk_right_4', 'walk_right_5', 'walk_right_6', 'walk_right_7'],
    guideLocked: '已用已有成品锁定花纹 → 下载角色锁定图并复制追蝶指令 → 贴回 16:9 八格图',
    guideUnlocked: '建议先完成第 1 批锁定花纹，或直接下载参考图生图 → 贴回 16:9 八格图',
    subnote: '默认向右追蝴蝶流畅跑跃 8 格（16:9 一张图直出），向左自动翻转；三花等不对称花纹可点下方「独立左走」补画左侧 8 格',
    actionHead: '八帧无缝循环朝右流畅跑跃追逐明黄小蝴蝶，不直立站起，保持丝滑猫科跑跃节拍与自然3/4立体团身',
    promptRule: WALK_RIGHT_BATCH_RULE,
  },
  {
    index: 3, id: 'ext-yarn', isCore: false, shortTitle: '玩毛线', subtitle: '原地拨球 4 格', shortPill: '玩毛线', title: '玩毛线 · 原地拨球 4 格',
    keys: ['yarn_0', 'yarn_1', 'yarn_2', 'yarn_3'],
    guideLocked: '下载角色锁定图并复制玩毛线指令 → 生图后贴回四格图',
    guideUnlocked: '建议先完成第 1 批锁定花纹，再按需补画「玩毛线」4 格 → 贴回四格图',
    subnote: '0° 正面居中端坐且后半身原地不动，仅前爪与身前正下方柠檬黄小毛线球做微幅 4 帧闭环',
    actionHead: '四格均0°正面居中端坐、微俯视盯球、后半身与尾巴原地不动，身前正下方略偏左紧贴一颗柠檬黄小毛线球（直径不超猫头1/3）',
    promptRule: YARN_BATCH_RULE,
  },
  {
    index: 4, id: 'ext-gaze-4', isCore: false, shortTitle: '跟鼠标4向', subtitle: '上下左右转头', shortPill: '跟鼠标4向', title: '跟鼠标 4 向 · 上下左右转头',
    keys: ['gaze_up', 'gaze_right', 'gaze_down', 'gaze_left'],
    guideLocked: '下载角色锁定图并复制「跟鼠标 4 向」指令 → 生图后贴回四格图',
    guideUnlocked: '建议先完成第 1 批锁定花纹，再按需补画「跟鼠标 4 向」→ 贴回四格图',
    subnote: '45° 大角度转头拉开区分度，眼神与小脑袋随鼠标上、右、下、左实时转动',
    actionHead: '四格正面端坐身躯不动，仅头部大转角转向，左右以看图人画面为准',
    promptRule: GAZE_BATCH_RULE,
  },
  {
    index: 5, id: 'ext-gaze-8', isCore: false, shortTitle: '跟鼠标8向', subtitle: '四角斜向转头', shortPill: '跟鼠标8向', title: '跟鼠标 8 向 · 四角斜向转头',
    keys: ['gaze_ur', 'gaze_dr', 'gaze_dl', 'gaze_ul'],
    guideLocked: '下载角色锁定图并复制「跟鼠标 8 向」斜角指令 → 生图后贴回四格图',
    guideUnlocked: '建议先完成第 1 批与「跟鼠标 4 向」，再补画斜向 4 格升级完整 8 向跟随',
    subnote: '配合「跟鼠标 4 向」解锁完整 8 方向 45° 大转角丝滑视线跟随',
    actionHead: '四格正面端坐身躯不动，仅头部向四角大转角斜转，左右以看图人画面为准',
    promptRule: GAZE_BATCH_RULE,
  },
  {
    index: 6, id: 'ext-walk-left', isCore: false, cols: 4, rows: 2, shortTitle: '独立左走', subtitle: '左侧追蝶 8 格', shortPill: '独立左走', title: '独立左走 · 左侧追蝶 8 格',
    keys: ['walk_left_0', 'walk_left_1', 'walk_left_2', 'walk_left_3', 'walk_left_4', 'walk_left_5', 'walk_left_6', 'walk_left_7'],
    guideLocked: '下载角色锁定图并复制「独立左走」追蝶指令 → 生图后贴回 16:9 八格图',
    guideUnlocked: '建议先完成第 1 批与第 3 批，再按需补画「独立左走」8 格 → 贴回 16:9 八格图',
    subnote: '专为三花、玳瑁、阴阳脸等左右不对称花纹猫咪还原真实左侧 8 格追蝴蝶轻跑',
    actionHead: '八帧无缝循环朝左流畅跑跃追逐明黄小蝴蝶，不直立站起，保持丝滑猫科跑跃节拍与自然3/4立体团身',
    promptRule: WALK_LEFT_BATCH_RULE,
  },
  {
    index: 7, id: 'ext-jump-full', isCore: false, shortTitle: '完整跳跃', subtitle: '起跳滞空扑落落地', shortPill: '完整跳跃', title: '完整跳跃 · 起跳滞空扑落落地',
    keys: ['jump_rise', 'jump_apex', 'jump_fall', 'jump_land'],
    guideLocked: '下载角色锁定图并复制「完整跳跃」指令 → 生图后贴回四格图',
    guideUnlocked: '建议先完成第 1 批锁定花纹，再按需补画「完整跳跃」4 格 → 贴回四格图',
    subnote: '流畅四段大跳弧线（起跳→滞空→扑落→落地，无多余蓄力蹲），核心小跳依然独立触发',
    actionHead: '四格同一只猫、同体型，全程统一朝向画面右侧（每格头在右侧、尾在左侧，严禁任何一格掉头朝左），流畅呈现向右起跳上升、空中滞空、优雅扑落与稳健落地完整四段连贯跳跃弧线',
    promptRule: '四格全程保持一致朝右跳跃方向（左上、右上、左下、右下四格均为头在右侧、尾在左侧，绝不左右翻转或掉头朝左），动作连贯自然如连续动画帧，身躯舒展有动势（与悬空垂挂明显区分），四周留足边距不裁切双耳四爪与尾巴，无速度线或地板。',
  },
];

const BLINK_POSE_DESC = '正面端坐，双眼自然轻闭（眼皮平缓轻合为平静微弧闭眼线，不笑不上翘），嘴型、脸颊与耳位与端坐完全一致';
const WAVE_POSE_DESC = '正面端坐稳当，双前爪安稳落地不抬爪，微仰下巴惬意轻眯双眼（满足舒展而非咧嘴大笑），双耳微微放松，尾巴在身侧轻快微翘';
const JUMP_POSE_DESC = '原地轻巧小蹦离地，正面微三七保持紧凑圆润团身（绝不竖直拉长、不仰身露大肚皮），四爪自然微曲轻收于胸腹下方离地一小截，双耳欢快竖起、圆眼亮晶晶带笑意、尾巴在身后轻快微翘';
const HOLD_POSE_DESC = '严格正对镜头正面失重悬空垂挂（脸部、胸腹与四肢完全正朝前方，严禁侧身或斜身），身体自然垂展克制不拉细长，双耳微向两侧轻收，双前爪对称微垂胸前、双后爪自然并拢垂下、尾巴从身后轻轻垂露';

export const POSE_SLOTS = [
  // 核心第 1 批：静态陪伴
  {
    index: 0, key: 'idle_open', batch: 0, isCore: true, corner: '左上', short: '端坐', full: '正面端坐',
    desc: '正面端坐，睁眼平视',
    singleDesc: '正面乖巧端坐，双眼明亮温柔平视前方',
    singleRule: '双耳四爪尾巴完整居中不裁切，不画坐垫、爱心或地板。',
    mode: 'idle',
  },
  {
    index: 1, key: 'idle_blink', batch: 0, isCore: true, corner: '右上', short: '眨眼', full: '自然眨眼',
    desc: BLINK_POSE_DESC,
    singleDesc: BLINK_POSE_DESC,
    singleRule: '双耳四爪尾巴完整居中不裁切，不画坐垫、爱心或地板。',
    mode: 'idle',
  },
  {
    index: 2, key: 'read', batch: 0, isCore: true, corner: '左下', short: '陪伴', full: '趴卧陪伴',
    desc: '正面俯卧，双前爪收胸前微低头前看',
    singleDesc: '正面安静俯卧，双前爪自然收于胸前，微低头专注前看',
    singleRule: '保持正面俯卧姿态，双耳与尾巴完整不裁切，不画书本、坐垫或地板。',
    mode: 'read',
  },
  {
    index: 3, key: 'sleep', batch: 0, isCore: true, corner: '右下', short: '熟睡', full: '蜷缩熟睡',
    desc: '平视侧蜷圆团熟睡，双耳清晰',
    singleDesc: '平视视角侧身蜷缩成软糯圆团闭眼安静熟睡，双耳完整清晰可见',
    singleRule: '保持平视视角（勿画纯俯视），不画Zzz气泡、坐垫或地板。',
    mode: 'sleep',
  },
  // 核心第 2 批：互动反馈
  {
    index: 4, key: 'wave', batch: 1, isCore: true, corner: '左上', short: '呼噜', full: '眯眼呼噜',
    desc: WAVE_POSE_DESC,
    singleDesc: WAVE_POSE_DESC,
    singleRule: '身躯端正坐稳不歪斜，双前爪安稳落地不抬爪，双耳四爪尾巴完整，不画爱心或地板。',
    mode: 'wave',
  },
  {
    index: 5, key: 'jump', batch: 1, isCore: true, corner: '右上', short: '小跳', full: '轻盈小跳',
    desc: JUMP_POSE_DESC,
    singleDesc: JUMP_POSE_DESC,
    singleRule: '保持原地紧凑圆润团身轻蹦（绝不竖直拉长仰身露大肚皮，与悬空垂挂明显区分），四周留足边距不裁切双耳四爪与尾巴，不画速度线、阴影或地板。',
    mode: 'jump',
  },
  {
    index: 6, key: 'hold', batch: 1, isCore: true, corner: '左下', short: '拎起', full: '悬空拎起',
    desc: HOLD_POSE_DESC,
    singleDesc: HOLD_POSE_DESC,
    singleRule: `${HOLD_NO_HAND_RULE}，严格保持0°纯正面悬空居中，四周留足边距不贴边，不画地板。`,
    mode: 'hold',
  },
  {
    index: 7, key: 'tilt', batch: 1, isCore: true, corner: '右下', short: '歪头', full: '好奇歪头',
    desc: '正面端坐明显歪头，双耳一高一低好奇平视',
    singleDesc: '正面端坐，小脑袋明显歪向一侧使双耳一高一低，圆眼好奇灵动平视',
    singleRule: '保持正面端坐稳当，头部侧歪角度明显，双耳四爪尾巴完整，不画问号或地板。',
    mode: 'idle',
  },
  // 核心第 3 批：无素模 4×2 八帧流畅跑跃追蝴蝶（1B 定稿：不直立高跳，丝滑猫科跑跃弧线 + 饱满 3/4 立体团身）
  {
    index: 8, key: 'walk_right_0', batch: 2, isCore: true, corner: '上排1', short: '轻蓄势', full: '低伏轻蓄势',
    desc: '胖圆低伏轻蓄势，前爪微收、尾高翘微卷，眼睛笑眯眯盯住鼻尖前低飞的小黄蝴蝶',
    singleDesc: '朝右饱满3/4立体小猫低伏轻蓄势，前爪微收、尾高翘微卷，笑眯眯盯住鼻尖前低飞的明黄小蝴蝶',
    singleRule: WALK_RIGHT_SINGLE_RULE,
    mode: 'walk',
  },
  {
    index: 9, key: 'walk_right_1', batch: 2, isCore: true, corner: '上排2', short: '前探步', full: '轻快前迈起步',
    desc: '轻快前迈起步，一只前爪柔弯抬起向前探步、后腿推地，蝴蝶柔和微升',
    singleDesc: '朝右饱满3/4立体小猫轻快前迈起步，一只前爪柔弯抬起向前探步、后腿推地，追向柔和微升的明黄小蝴蝶',
    singleRule: WALK_RIGHT_SINGLE_RULE,
    mode: 'walk',
  },
  {
    index: 10, key: 'walk_right_2', batch: 2, isCore: true, corner: '上排3', short: '顺蹬起', full: '后腿顺滑蹬出',
    desc: '后腿顺滑蹬出起跳，前爪交替向前轻伸够向蝴蝶，尾巴随势柔缓放平，蝴蝶流畅上升',
    singleDesc: '朝右饱满3/4立体小猫后腿顺滑蹬出起跳，前爪交替向前轻伸够向明黄小蝴蝶、尾巴柔缓放平',
    singleRule: WALK_RIGHT_SINGLE_RULE,
    mode: 'walk',
  },
  {
    index: 11, key: 'walk_right_3', batch: 2, isCore: true, corner: '上排4', short: '轻腾跃', full: '低空轻盈腾跃',
    desc: '轻盈低空腾跃最高点，胖圆身躯优美微展悬空、双前爪轻伸向蝴蝶、后腿自然舒展，蝴蝶处于柔和高位',
    singleDesc: '朝右饱满3/4立体小猫轻盈低空腾跃悬空，双前爪轻伸向柔和高位的明黄小蝴蝶、后腿自然舒展',
    singleRule: WALK_RIGHT_SINGLE_RULE,
    mode: 'walk',
  },
  {
    index: 12, key: 'walk_right_4', batch: 2, isCore: true, corner: '下排1', short: '轻拂蝶', full: '空中前扑轻拂',
    desc: '空中柔顺前扑划过，一只前爪俏皮向前微探轻拂蝴蝶（微露粉嫩肉垫）、后腿开始顺势回收，蝴蝶轻盈微降',
    singleDesc: '朝右饱满3/4立体小猫空中柔顺前扑，一只前爪俏皮前探微露粉嫩肉垫轻拂明黄小蝴蝶、后腿顺势回收',
    singleRule: WALK_RIGHT_SINGLE_RULE,
    mode: 'walk',
  },
  {
    index: 13, key: 'walk_right_5', batch: 2, isCore: true, corner: '下排2', short: '软着陆', full: '前爪软糯轻落',
    desc: '前爪向前下软糯轻落着陆、胸口微收缓冲、尾重新柔顺上扬，蝴蝶降至鼻尖前中位',
    singleDesc: '朝右饱满3/4立体小猫前爪软糯轻落着陆缓冲、胸口微收、尾重新柔顺上扬，盯住中位明黄小蝴蝶',
    singleRule: WALK_RIGHT_SINGLE_RULE,
    mode: 'walk',
  },
  {
    index: 14, key: 'walk_right_6', batch: 2, isCore: true, corner: '下排3', short: '轻小跑', full: '四爪轻快衔接',
    desc: '四爪轻快小跑衔接，一前一后交错迈步、圆脸开心微倾紧追，高翘尾优雅轻晃',
    singleDesc: '朝右饱满3/4立体小猫四爪轻快交错小跑、圆脸开心微倾紧追明黄小蝴蝶，高翘尾优雅轻晃',
    singleRule: WALK_RIGHT_SINGLE_RULE,
    mode: 'walk',
  },
  {
    index: 15, key: 'walk_right_7', batch: 2, isCore: true, corner: '下排4', short: '圆收步', full: '圆润收步闭环',
    desc: '圆润收步回稳，身躯轻柔聚拢衔接上排1，蝴蝶落回鼻尖前中低位完成丝滑闭环',
    singleDesc: '朝右饱满3/4立体小猫圆润收步回稳、身躯轻柔聚拢，盯住鼻尖前中低位明黄小蝴蝶',
    singleRule: WALK_RIGHT_SINGLE_RULE,
    mode: 'walk',
  },
  // 扩展动作：玩毛线 4 格（0° 正面居中端坐微俯 + 身前正下方略偏左柠檬黄小毛线球）
  {
    index: 16, key: 'yarn_0', batch: 3, isCore: false, corner: '左上', short: '抬爪', full: '微抬前爪',
    desc: '微抬前爪悬在球上方，微俯视专注盯球',
    singleDesc: '0°正面居中端坐、后半身与尾巴原地不动，身前正下方略偏左紧贴一颗柠檬黄小毛线球（直径不超猫头1/3），微抬前爪悬在球上方微俯视专注盯球',
    singleRule: YARN_SINGLE_RULE,
    mode: 'yarn',
  },
  {
    index: 17, key: 'yarn_1', batch: 3, isCore: false, corner: '右上', short: '轻点', full: '轻按球顶',
    desc: '前爪轻按球顶，微俯视盯球',
    singleDesc: '0°正面居中端坐、后半身与尾巴原地不动，身前正下方略偏左紧贴一颗柠檬黄小毛线球（直径不超猫头1/3），前爪轻轻按在球顶微俯视盯球',
    singleRule: YARN_SINGLE_RULE,
    mode: 'yarn',
  },
  {
    index: 18, key: 'yarn_2', batch: 3, isCore: false, corner: '左下', short: '轻拨', full: '轻拨微滚',
    desc: '向身前另一侧轻拨微滚半个球身，视线随球微移',
    singleDesc: '0°正面居中端坐、后半身与尾巴原地不动，前爪将身前正下方的柠檬黄小毛线球向身前另一侧轻拨微滚半个球身，微俯视随球注视',
    singleRule: YARN_SINGLE_RULE,
    mode: 'yarn',
  },
  {
    index: 19, key: 'yarn_3', batch: 3, isCore: false, corner: '右下', short: '勾回', full: '轻勾回位',
    desc: '前爪将球轻勾回位，形成原地闭环',
    singleDesc: '0°正面居中端坐、后半身与尾巴原地不动，前爪将身前正下方的柠檬黄小毛线球轻巧勾回身前正下方略偏左原位',
    singleRule: YARN_SINGLE_RULE,
    mode: 'yarn',
  },
  // 扩展动作：跟鼠标 4 向（去方括号防印字，45° 大转角 + 鼻尖/下巴/脸颊/双瞳区分）
  {
    index: 20, key: 'gaze_up', batch: 4, isCore: false, corner: '左上', short: '看上', full: '看上方',
    desc: '上仰45°看正上，鼻尖抬露下巴、脸颊上扬、双瞳贴眼顶',
    singleDesc: '正面端坐，头部向上大角度仰起45°看正上方，鼻尖高抬露出下巴，两侧脸颊对称上扬，双瞳紧贴眼眶顶端',
    singleRule: GAZE_SINGLE_RULE,
    mode: 'gaze',
  },
  {
    index: 21, key: 'gaze_right', batch: 4, isCore: false, corner: '右上', short: '看右', full: '看右侧',
    desc: '右转45°看右侧，鼻尖下巴指右、露左脸颊、双瞳看右',
    singleDesc: '正面端坐，头部向画面右侧水平转动45°，鼻尖与下巴指向画面右侧，露出饱满左脸颊，双瞳紧看画面右侧',
    singleRule: GAZE_SINGLE_RULE,
    mode: 'gaze',
  },
  {
    index: 22, key: 'gaze_down', batch: 4, isCore: false, corner: '左下', short: '看下', full: '看下方',
    desc: '下俯45°视线看正下，鼻尖朝下、下巴贴胸、脸颊垂、双瞳沉底',
    singleDesc: '正面端坐，头部向下大角度俯视45°视线紧看正下方，鼻尖朝下、下巴内收贴近胸前绒毛，脸颊圆润微垂，双瞳沉至眼眶底端',
    singleRule: GAZE_SINGLE_RULE,
    mode: 'gaze',
  },
  {
    index: 23, key: 'gaze_left', batch: 4, isCore: false, corner: '右下', short: '看左', full: '看左侧',
    desc: '左转45°看左侧，鼻尖下巴指左、露右脸颊、双瞳看左',
    singleDesc: '正面端坐，头部向画面左侧水平转动45°，鼻尖与下巴指向画面左侧，露出饱满右脸颊，双瞳紧看画面左侧',
    singleRule: GAZE_SINGLE_RULE,
    mode: 'gaze',
  },
  // 扩展动作：跟鼠标 8 向（四角斜向）
  {
    index: 24, key: 'gaze_ur', batch: 5, isCore: false, corner: '左上', short: '看右上', full: '看右上',
    desc: '斜仰45°看右上，鼻尖指右上露下巴左脸颊、双瞳看右上',
    singleDesc: '正面端坐，头部向画面右上角大角度斜仰45°，鼻尖指向右上角，露出下巴与饱满左脸颊，双瞳斜向上紧看画面右上角',
    singleRule: GAZE_SINGLE_RULE,
    mode: 'gaze',
  },
  {
    index: 25, key: 'gaze_dr', batch: 5, isCore: false, corner: '右上', short: '看右下', full: '看右下',
    desc: '斜俯45°看右下，鼻尖朝右下收下巴露左脸颊、双瞳看右下',
    singleDesc: '正面端坐，头部向画面右下角大角度斜俯45°，鼻尖朝右下角、下巴微收并露出左脸颊，双瞳斜向下紧看画面右下角',
    singleRule: GAZE_SINGLE_RULE,
    mode: 'gaze',
  },
  {
    index: 26, key: 'gaze_dl', batch: 5, isCore: false, corner: '左下', short: '看左下', full: '看左下',
    desc: '斜俯45°看左下，鼻尖朝左下收下巴露右脸颊、双瞳看左下',
    singleDesc: '正面端坐，头部向画面左下角大角度斜俯45°，鼻尖朝左下角、下巴微收并露出右脸颊，双瞳斜向下紧看画面左下角',
    singleRule: GAZE_SINGLE_RULE,
    mode: 'gaze',
  },
  {
    index: 27, key: 'gaze_ul', batch: 5, isCore: false, corner: '右下', short: '看左上', full: '看左上',
    desc: '斜仰45°看左上，鼻尖指左上露下巴右脸颊、双瞳看左上',
    singleDesc: '正面端坐，头部向画面左上角大角度斜仰45°，鼻尖指向左上角，露出下巴与饱满右脸颊，双瞳斜向上紧看画面左上角',
    singleRule: GAZE_SINGLE_RULE,
    mode: 'gaze',
  },
  // 扩展动作：独立左走 8 格（1B 流畅跑跃追蝶左侧镜像，已有右跑时自动去色镜像右跑原画轮廓）
  {
    index: 28, key: 'walk_left_0', batch: 6, isCore: false, corner: '上排1', short: '左蓄势', full: '左向低伏轻蓄势',
    desc: '胖圆低伏轻蓄势，前爪微收、尾高翘微卷，眼睛笑眯眯盯住鼻尖前低飞的小黄蝴蝶',
    singleDesc: '朝左饱满3/4立体小猫低伏轻蓄势，前爪微收、尾高翘微卷，笑眯眯盯住鼻尖前低飞的明黄小蝴蝶',
    singleRule: WALK_LEFT_SINGLE_RULE,
    mode: 'walk',
  },
  {
    index: 29, key: 'walk_left_1', batch: 6, isCore: false, corner: '上排2', short: '左探步', full: '左向轻快前迈',
    desc: '轻快前迈起步，一只前爪柔弯抬起向前探步、后腿推地，蝴蝶柔和微升',
    singleDesc: '朝左饱满3/4立体小猫轻快前迈起步，一只前爪柔弯抬起向前探步、后腿推地，追向柔和微升的明黄小蝴蝶',
    singleRule: WALK_LEFT_SINGLE_RULE,
    mode: 'walk',
  },
  {
    index: 30, key: 'walk_left_2', batch: 6, isCore: false, corner: '上排3', short: '左蹬起', full: '左向后腿顺蹬',
    desc: '后腿顺滑蹬出起跳，前爪交替向前轻伸够向蝴蝶，尾巴随势柔缓放平，蝴蝶流畅上升',
    singleDesc: '朝左饱满3/4立体小猫后腿顺滑蹬出起跳，前爪交替向前轻伸够向明黄小蝴蝶、尾巴柔缓放平',
    singleRule: WALK_LEFT_SINGLE_RULE,
    mode: 'walk',
  },
  {
    index: 31, key: 'walk_left_3', batch: 6, isCore: false, corner: '上排4', short: '左腾跃', full: '左向低空腾跃',
    desc: '轻盈低空腾跃最高点，胖圆身躯优美微展悬空、双前爪轻伸向蝴蝶、后腿自然舒展，蝴蝶处于柔和高位',
    singleDesc: '朝左饱满3/4立体小猫轻盈低空腾跃悬空，双前爪轻伸向柔和高位的明黄小蝴蝶、后腿自然舒展',
    singleRule: WALK_LEFT_SINGLE_RULE,
    mode: 'walk',
  },
  {
    index: 32, key: 'walk_left_4', batch: 6, isCore: false, corner: '下排1', short: '左拂蝶', full: '左向空中轻拂',
    desc: '空中柔顺前扑划过，一只前爪俏皮向前微探轻拂蝴蝶（微露粉嫩肉垫）、后腿开始顺势回收，蝴蝶轻盈微降',
    singleDesc: '朝左饱满3/4立体小猫空中柔顺前扑，一只前爪俏皮前探微露粉嫩肉垫轻拂明黄小蝴蝶、后腿顺势回收',
    singleRule: WALK_LEFT_SINGLE_RULE,
    mode: 'walk',
  },
  {
    index: 33, key: 'walk_left_5', batch: 6, isCore: false, corner: '下排2', short: '左着陆', full: '左向前爪轻落',
    desc: '前爪向前下软糯轻落着陆、胸口微收缓冲、尾重新柔顺上扬，蝴蝶降至鼻尖前中位',
    singleDesc: '朝左饱满3/4立体小猫前爪软糯轻落着陆缓冲、胸口微收、尾重新柔顺上扬，盯住中位明黄小蝴蝶',
    singleRule: WALK_LEFT_SINGLE_RULE,
    mode: 'walk',
  },
  {
    index: 34, key: 'walk_left_6', batch: 6, isCore: false, corner: '下排3', short: '左小跑', full: '左向四爪衔接',
    desc: '四爪轻快小跑衔接，一前一后交错迈步、圆脸开心微倾紧追，高翘尾优雅轻晃',
    singleDesc: '朝左饱满3/4立体小猫四爪轻快交错小跑、圆脸开心微倾紧追明黄小蝴蝶，高翘尾优雅轻晃',
    singleRule: WALK_LEFT_SINGLE_RULE,
    mode: 'walk',
  },
  {
    index: 35, key: 'walk_left_7', batch: 6, isCore: false, corner: '下排4', short: '左收步', full: '左向圆润闭环',
    desc: '圆润收步回稳，身躯轻柔聚拢衔接上排1，蝴蝶落回鼻尖前中低位完成丝滑闭环',
    singleDesc: '朝左饱满3/4立体小猫圆润收步回稳、身躯轻柔聚拢，盯住鼻尖前中低位明黄小蝴蝶',
    singleRule: WALK_LEFT_SINGLE_RULE,
    mode: 'walk',
  },
  // 扩展动作：完整跳跃 4 格（对标经典流畅弧线：全程统一朝右、头在右尾在左，起跳上升 → 空中滞空 → 优雅扑落 → 稳健落地，去多余蓄力）
  {
    index: 36, key: 'jump_rise', batch: 7, isCore: false, corner: '左上', short: '起跳', full: '起跳上升',
    desc: '舒展斜三七侧身向右上方欢快蹬跃起跳（头在右侧、尾在左侧），后腿轻盈舒展蹬直离地、双前爪向右上方轻举扑出、双耳竖起、尾巴在左侧自然轻扬',
    singleDesc: '舒展斜三七侧身向右上方欢快蹬跃起跳（头在右侧、尾在左侧），后腿轻盈舒展蹬直离地、双前爪向右上方轻举扑出、双耳灵动竖起、尾巴在左侧自然轻扬',
    singleRule: JUMP_ARC_SINGLE_RULE,
    mode: 'jump',
  },
  {
    index: 37, key: 'jump_apex', batch: 7, isCore: false, corner: '右上', short: '滞空', full: '空中滞空',
    desc: '保持朝向画面右侧（头在右侧、尾在左侧，与左上同向不掉头），轻盈悬空跃至弧顶最高点，身躯舒展优美微弓、双前爪与后腿自然轻收腾空、圆眼亮晶晶看向右下方',
    singleDesc: '保持朝向画面右侧（头在右侧、尾在左侧，不掉头朝左），轻盈悬空跃至弧顶最高点，身躯舒展优美微弓、双前爪与后腿自然轻收腾空、圆眼亮晶晶看向右下方',
    singleRule: JUMP_ARC_SINGLE_RULE,
    mode: 'jump',
  },
  {
    index: 38, key: 'jump_fall', batch: 7, isCore: false, corner: '左下', short: '扑落', full: '优雅扑落',
    desc: '保持朝向画面右侧（头在右侧、尾在左侧），顺势向右下方轻巧俯冲扑落，双前爪向右下方舒展准备稳接、后腿在左侧自然微收、尾巴在左侧优雅高扬保持平衡',
    singleDesc: '保持朝向画面右侧（头在右侧、尾在左侧），顺势向右下方轻巧俯冲扑落，双前爪向右下方舒展准备稳接、后腿在左侧自然微收、尾巴在左侧优雅高扬保持平衡',
    singleRule: JUMP_ARC_SINGLE_RULE,
    mode: 'jump',
  },
  {
    index: 39, key: 'jump_land', batch: 7, isCore: false, corner: '右下', short: '落地', full: '稳健落地',
    desc: '保持朝向画面右侧（头在右侧、尾在左侧），四爪轻巧稳健落稳缓冲站定，身躯自然舒展微向右前倾承重、尾巴在左侧欢快微扬',
    singleDesc: '保持朝向画面右侧（头在右侧、尾在左侧），四爪轻巧稳健落稳缓冲站定，身躯自然舒展微向右前倾承重、尾巴在左侧欢快微扬保持平衡',
    singleRule: JUMP_ARC_SINGLE_RULE,
    mode: 'jump',
  },
];

export const POSE_INDEX_BY_KEY = Object.fromEntries(POSE_SLOTS.map((s) => [s.key, s.index]));

export const PREVIEW_MODES = [
  { id: 'idle', label: '端坐眨眼' },
  { id: 'walk', label: '真步态散步' },
  { id: 'run', label: '小跑' },
  { id: 'read', label: '趴卧陪伴' },
  { id: 'yarn', label: '玩毛线' },
  { id: 'gaze', label: '鼠标跟随' },
  { id: 'jump', label: '跳跃' },
  { id: 'hold', label: '拎起晃荡' },
  { id: 'wave', label: '呼噜享受' },
  { id: 'sleep', label: '熟睡' },
];

export function normalizeAgentItem(it = {}) {
  const id = String(it.id || it.client || it.agentId || '').trim().toLowerCase();
  const name = String(it.name || it.displayName || it.label || id).trim() || id;
  const rawMode = String(it.mode || 'mcp').trim().toLowerCase();
  const isGuide = rawMode === 'guide' || rawMode === 'guided';
  const connected = Boolean(it.connected ?? (it.status === 'connected' || it.status === 'path_drift'));
  const pathDrift = Boolean(it.pathDrift ?? it.drift ?? it.status === 'path_drift');
  const managedByMagpie = Boolean(it.managedByMagpie ?? it.magpieManaged ?? it.status === 'magpie');
  const installed = Boolean(it.installed ?? it.detected ?? connected);
  const rawSnip = it.snippet ?? it.configSnippet ?? it.mcpSnippet ?? it.guideText ?? it.guide ?? it.copyText ?? '';
  const snippet = (typeof rawSnip === 'object' && rawSnip !== null ? JSON.stringify(rawSnip, null, 2) : String(rawSnip || '')).trim();
  const rawNote = it.note || it.message || it.detail || it.description || it.hint || '';
  const subNote = rawNote || (!isGuide && pathDrift ? '原程序位置已移动或删除，点右侧按钮更新即可恢复' : (!isGuide && connected ? '已正常联动，无需额外配置' : (it.configPath || '')));
  let badge = { text: '未检测到', cls: 'is-missing', dot: false };
  if (!isGuide && pathDrift) badge = { text: '位置已变动', cls: 'is-drift', dot: false };
  else if (!isGuide && connected) badge = { text: '已接入', cls: 'is-connected', dot: true };
  else if (!isGuide && managedByMagpie) badge = { text: '由 Magpie 托管', cls: 'is-magpie', dot: false };
  else if (installed) badge = { text: '已安装', cls: 'is-installed', dot: false };
  return { id, name, isGuide, connected, pathDrift, managedByMagpie, installed, snippet, subNote, badge };
}

export function selectLockedFramesForBatch(batchIndex = 0, getFrameByKey = () => null) {
  const bIdx = Math.max(0, Math.min(BATCH_META.length - 1, Number(batchIndex) || 0));
  const resolveImg = (key) => {
    const found = typeof getFrameByKey === 'function' ? getFrameByKey(key) : null;
    if (!found) return null;
    return found.img || found;
  };
  const out = [];
  const pushIf = (key, label) => {
    const img = resolveImg(key);
    if (img) out.push({ key, img, label });
  };
  const fallbackFrontal = (fallbacks) => {
    if (out.length > 0) return;
    for (const [k, lbl] of fallbacks) {
      pushIf(k, lbl);
      if (out.length >= 1) break;
    }
  };

  if (bIdx === 0) {
    pushIf('idle_open', '画风与正面基准');
    fallbackFrontal([['read', '体型与毛色参考'], ['idle_blink', '表情与脸型参考'], ['tilt', '头部转向参考'], ['wave', '正面端坐参考'], ['sleep', '蜷缩体量参考']]);
    return out;
  }
  if (bIdx === 1) {
    pushIf('idle_open', '画风与正面基准');
    pushIf('read', '体型与毛色参考');
    fallbackFrontal([['idle_blink', '表情与脸型参考'], ['tilt', '头部转向参考'], ['wave', '正面端坐参考'], ['sleep', '蜷缩体量参考']]);
    return out;
  }
  if (bIdx === 2) {
    pushIf('idle_open', '画风与正面基准');
    fallbackFrontal([['read', '体型与毛色参考'], ['wave', '正面端坐参考'], ['tilt', '头部转向参考'], ['walk_right_0', '右侧步态基准']]);
    return out.slice(0, 1);
  }
  if (bIdx === 3) {
    pushIf('idle_open', '画风与正面基准');
    pushIf('read', '低头俯视参考');
    fallbackFrontal([['tilt', '头部转向参考'], ['wave', '正面端坐参考'], ['idle_blink', '表情与脸型参考']]);
    return out;
  }
  if (bIdx === 4) {
    pushIf('idle_open', '画风与正面基准');
    pushIf('tilt', '头部转向参考');
    fallbackFrontal([['read', '体型与毛色参考'], ['wave', '正面端坐参考']]);
    return out;
  }
  if (bIdx === 5) {
    pushIf('idle_open', '画风与正面基准');
    if (resolveImg('gaze_up')) pushIf('gaze_up', '转头角度参考');
    else if (resolveImg('gaze_right')) pushIf('gaze_right', '转头角度参考');
    fallbackFrontal([['tilt', '头部转向参考'], ['read', '体型与毛色参考']]);
    return out;
  }
  if (bIdx === 6) {
    pushIf('idle_open', '画风与正面基准');
    fallbackFrontal([['read', '体型与毛色参考'], ['wave', '正面端坐参考'], ['tilt', '头部转向参考'], ['walk_left_0', '左侧步态基准']]);
    return out.slice(0, 1);
  }
  pushIf('idle_open', '画风与正面基准');
  pushIf('jump', '正面跃起参考');
  fallbackFrontal([['read', '体型与毛色参考'], ['tilt', '头部转向参考'], ['wave', '正面端坐参考']]);
  return out;
}

function normalizePhotoEntryList(photos = [], legacySingle = null, requireImg = false) {
  const rawList = Array.isArray(photos) ? photos : [];
  const out = [];
  for (let i = 0; i < rawList.length && out.length < MAX_REF_PHOTOS; i++) {
    const it = rawList[i];
    if (!it || typeof it !== 'object') continue;
    if (requireImg && !it.img) continue;
    const tag = VALID_PHOTO_TAGS.has(it.tag) ? it.tag : '';
    out.push({ ...it, tag, _idx: i });
  }
  if (out.length === 0 && legacySingle) {
    if (!requireImg || typeof legacySingle === 'object') {
      out.push({ img: typeof legacySingle === 'object' ? legacySingle : null, tag: '', _idx: 0 });
    }
  }
  return out;
}

export function selectReferencePhotosForBatch({
  batchIndex = 0,
  cellKey = '',
  refPhotos = [],
  userPhotos = [],
  userPhotoImg = null,
  hasLockedRef = false,
  requireImg = false,
} = {}) {
  const bIdx = Math.max(0, Math.min(BATCH_META.length - 1, Number(batchIndex) || 0));
  const source = (Array.isArray(userPhotos) && userPhotos.length > 0) ? userPhotos : refPhotos;
  const list = normalizePhotoEntryList(source, userPhotoImg, requireImg);
  if (list.length === 0) return [];

  if (bIdx === 7) {
    const rightPhoto = list.find((p) => p.tag === 'right');
    if (rightPhoto) return [rightPhoto];
    const closeupPhoto = list.find((p) => p.tag === 'closeup');
    if (hasLockedRef) return closeupPhoto ? [closeupPhoto] : [];
    const fb = closeupPhoto || list.find((p) => p.tag === 'front' || p.tag === '');
    return fb ? [fb] : [];
  }

  if (bIdx === 0) {
    if (hasLockedRef) {
      const closeup = list.find((p) => p.tag === 'closeup');
      return closeup ? [closeup] : [];
    }
    const preferred = [
      ...list.filter((p) => p.tag === 'front'),
      ...list.filter((p) => p.tag === 'closeup'),
      ...list.filter((p) => p.tag === ''),
    ];
    return preferred.slice(0, 2);
  }

  if (bIdx === 2) {
    const rightPhoto = list.find((p) => p.tag === 'right');
    if (rightPhoto) return [rightPhoto];
    if (!hasLockedRef) {
      const fb = list.find((p) => p.tag === 'front' || p.tag === 'closeup' || p.tag === '');
      return fb ? [fb] : [];
    }
    return [];
  }

  if (bIdx === 6) {
    const leftPhoto = list.find((p) => p.tag === 'left');
    if (leftPhoto) return [leftPhoto];
    if (!hasLockedRef) {
      const fb = list.find((p) => p.tag === 'front' || p.tag === 'closeup' || p.tag === '');
      return fb ? [fb] : [];
    }
    return [];
  }

  const closeupPhoto = list.find((p) => p.tag === 'closeup');
  if (hasLockedRef) {
    return closeupPhoto ? [closeupPhoto] : [];
  }
  const unlockedPick = closeupPhoto || list.find((p) => p.tag === 'front' || p.tag === '');
  return unlockedPick ? [unlockedPick] : [];
}

function describePhotoTag(tag = '') {
  if (tag === 'front') return '正面真照';
  if (tag === 'closeup') return '面部特写真照';
  if (tag === 'right') return '右侧真照';
  if (tag === 'left') return '左侧真照';
  return '猫咪真照';
}

function describePhotoRestoreTarget(tag = '') {
  if (tag === 'closeup') return '眼色与面部毛色斑块细节';
  if (tag === 'right') return '身体右侧毛色斑块、耳背、前后腿与尾巴花纹细节';
  if (tag === 'left') return '身体左侧毛色斑块、耳背、前后腿与尾巴花纹细节';
  return '毛色斑块、眼色与四爪毛色细节';
}

function buildReferenceLine({
  pickedPhotos = [],
  hasPhoto = false,
  isLocked = false,
  isBatch = false,
  batchIndex = 0,
  hasMirrorGuide = false,
  proportionId = DEFAULT_PROPORTION_ID,
  styleRefCat = null,
} = {}) {
  const dontCopy = '不要照搬附图底色、分栏或顶部文字。';
  const isWalkSide = batchIndex === 2 || batchIndex === 6;

  if (isWalkSide) {
    if (batchIndex === 6 && hasMirrorGuide) {
      const mirrorClause = isBatch
        ? '按左侧已去色对称姿态轮廓一一对应八格朝左追蝴蝶轻跑（已去色仅留姿态与明黄小蝴蝶）'
        : '按第1栏已去色对称姿态轮廓还原朝左追蝴蝶轻跑姿态（已去色仅留姿态与明黄小蝴蝶）';
      const styleClause = isLocked
        ? (isBatch ? '右上图锁定画风、头身比与正面脸部特征' : '第2栏锁定画风、头身比与正面脸部特征')
        : (isBatch ? '右上图仅参考画风与头身比' : '第2栏仅参考画风与头身比');
      if (Array.isArray(pickedPhotos) && pickedPhotos.length > 0) {
        const ph = pickedPhotos[0] || { tag: '' };
        const photoDesc = describePhotoTag(ph.tag);
        const detail = describePhotoRestoreTarget(ph.tag);
        const posWord = isBatch ? '右下图' : '最右图';
        return `参考：${mirrorClause}；${styleClause}；${posWord}${photoDesc}仅提取${detail}（严禁照搬真照静态站姿，保持2D画风不写实），${dontCopy}`;
      }
      return `参考：${mirrorClause}；${styleClause}，${dontCopy}`;
    }
    if (isLocked) {
      if (Array.isArray(pickedPhotos) && pickedPhotos.length > 0) {
        const ph = pickedPhotos[0] || { tag: '' };
        const photoDesc = describePhotoTag(ph.tag);
        const detail = describePhotoRestoreTarget(ph.tag);
        return `参考：左图2D成品严格锁定画风、头身比、圆润脸型与标志特征；右图${photoDesc}仅提取${detail}（严禁照搬真照静态站姿，保持精绘2D画风），${dontCopy}`;
      }
      return `参考：严格锁定参考图中同一只2D猫咪的画风、头身比、毛色与花纹，${dontCopy}`;
    }
  }

  if (isLocked) {
    if (!Array.isArray(pickedPhotos) || pickedPhotos.length === 0) {
      return `参考：严格锁定参考图中同一只2D猫咪的画风、头身比、毛色与花纹，${dontCopy}`;
    }
    const ph = pickedPhotos[0] || { tag: '' };
    const photoDesc = describePhotoTag(ph.tag);
    const detail = describePhotoRestoreTarget(ph.tag);
    return `参考：参考图左侧2D成品锁定画风与头身比，仅参考最右图${photoDesc}补充对应角度${detail}（保持2D画风不写实），${dontCopy}`;
  }

  const splitPropAndStyle = !styleRefCat;
  const effHasPhoto = pickedPhotos.length > 0;
  const subject = isBatch ? '同一只完整猫咪' : '一只完整猫咪';

  if (splitPropAndStyle) {
    if (!effHasPhoto) {
      return `参考：左栏体型比例素模锁定全身头身比与胖瘦轮廓，右栏无猫画风材质球仅学习线条笔触与上色质感，画${subject}，${dontCopy}`;
    }
    const antiTemplate = '逐部位还原真实额头毛色、嘴周下巴、胸腹白毛范围与左右前腿整条前肢（从肩到爪）及后腿毛色边界（严禁套用对称黑袖子、通天额头白条或凭空添痣）';
    if (pickedPhotos.length >= 2) {
      const [mid, right] = pickedPhotos;
      const midDesc = describePhotoTag(mid?.tag);
      const rightDesc = describePhotoTag(right?.tag);
      const bothCloseup = mid?.tag === 'closeup' && right?.tag === 'closeup';
      const detail = bothCloseup ? '眼色与面部毛色斑块细节（严禁凭空添痣或通天白条）' : antiTemplate;
      return `参考：左栏上方体型比例素模锁定全身头身比、下方无猫画风材质球仅学习线条笔触与上色质感；综合中栏${midDesc}与右栏${rightDesc}，${detail}，${dontCopy}`;
    }
    const ph = pickedPhotos[0] || { tag: '' };
    const photoDesc = describePhotoTag(ph.tag);
    const detail = ph.tag === 'closeup' ? '精准还原眼色与面部毛色斑块细节（严禁凭空添痣或通天白条）' : antiTemplate;
    return `参考：左栏上方体型比例素模锁定全身头身比、下方无猫画风材质球仅学习线条笔触与上色质感；严格按右栏${photoDesc}，${detail}，${dontCopy}`;
  }

  if (!effHasPhoto) {
    if (styleRefCat) {
      return `参考：仅参考附图中已生成小猫的画风、线条质感与头身比（勿照搬其毛色花纹），画${subject}，${dontCopy}`;
    }
    return `参考：仅参考附图的画风质感、头身比例与全身留白（勿照搬示范毛色），画${subject}，${dontCopy}`;
  }

  if (pickedPhotos.length >= 2) {
    const [mid, right] = pickedPhotos;
    const midDesc = describePhotoTag(mid?.tag);
    const rightDesc = describePhotoTag(right?.tag);
    const bothCloseup = mid?.tag === 'closeup' && right?.tag === 'closeup';
    const detail = bothCloseup ? '眼色与面部毛色斑块细节' : '全身正面花纹、面部毛色斑块、眼色与四爪毛色细节';
    return `参考：左图仅参考画风与头身比（勿照搬左图毛色），综合中图${midDesc}与右图${rightDesc}还原猫咪${detail}，${dontCopy}`;
  }

  const ph = pickedPhotos[0] || { tag: '' };
  const photoDesc = describePhotoTag(ph.tag);
  const detail = describePhotoRestoreTarget(ph.tag);
  return `参考：左图仅参考画风与头身比（勿照搬左图毛色），严格按右图${photoDesc}还原猫咪${detail}，${dontCopy}`;
}

export function cleanTraitText(traits = '', maxLen = 60) {
  return String(traits || '')
    .replace(/[【】「」①②③④！!]/g, ' ')
    .trim()
    .replace(/\s+/g, '，')
    .slice(0, maxLen);
}

function formatTraitLine(traits = '') {
  const clean = cleanTraitText(traits, 60);
  return clean ? `特征：${clean}（按此保留真实不对称斑块与眼色，勿画成对称通用猫）。` : '';
}

function ensurePeriod(text = '') {
  const s = String(text || '').replace(/[！!]/g, '。').trim();
  return !s ? '' : (/。$/.test(s) ? s : `${s}。`);
}

export function buildBatchPrompt({
  batchIndex = 0,
  catName = '',
  proportionId = DEFAULT_PROPORTION_ID,
  styleId = 'cartoon',
  customStyle = '',
  styleRefCat = null,
  traits = '',
  hasPhoto = false,
  hasLockedRef = false,
  hasMirrorGuide = false,
  isEditingLocked = false,
  refPhotos = [],
} = {}) {
  void catName;
  const bIdx = Math.max(0, Math.min(BATCH_META.length - 1, Number(batchIndex) || 0));
  const meta = BATCH_META[bIdx] || BATCH_META[0];
  const isLocked = Boolean(hasLockedRef && (bIdx > 0 || isEditingLocked));
  const pickedPhotos = selectReferencePhotosForBatch({
    batchIndex: bIdx,
    refPhotos,
    userPhotoImg: (!refPhotos?.length && hasPhoto) ? true : null,
    hasLockedRef: isLocked,
    requireImg: false,
  });
  const slots = POSE_SLOTS.filter((p) => p.batch === bIdx);
  const isEightGrid = (meta.cols || 2) * (meta.rows || 2) >= 8 || slots.length >= 8;
  const canvasLine = isEightGrid
    ? '画幅：16:9横幅4列×2行均匀八格2D逐帧精灵表（上排1~4为第1~4帧，下排1~4为第5~8帧；每格1只独立完整小猫和1只明黄小蝴蝶），纯平品红背景（#FF00FF），整图四周及四个边角留足宽阔纯色安全边距、猫咪远离画布边缘与四角，格间留宽阔空白互不接触，严禁分割线、网格框、边框、编号或文字。'
    : '画幅：1:1正方形2×2均匀四格（每格1只独立完整小猫），纯平品红背景（#FF00FF），整图四周及四个边角留足宽阔纯色安全边距、猫咪远离画布边缘与四角，格间留宽阔空白互不接触，无分割线、无边框、无文字。';
  const lines = [
    canvasLine,
    buildReferenceLine({ pickedPhotos, hasPhoto, isLocked, isBatch: true, batchIndex: bIdx, hasMirrorGuide, proportionId, styleRefCat }),
    buildStyleLine(styleId, customStyle, styleRefCat),
    buildProportionLine(proportionId, { isLocked, styleRefCat }),
    formatTraitLine(traits),
    `动作（${meta.actionHead || meta.subtitle}）：`,
    ...slots.map((c) => `${c.corner}：${c.desc}`),
    meta.promptRule ? `规则：${ensurePeriod(meta.promptRule)}` : '',
  ].filter(Boolean);
  return lines.join('\n');
}

export function buildSinglePosePrompt({
  catName = '',
  proportionId = DEFAULT_PROPORTION_ID,
  styleId = 'cartoon',
  customStyle = '',
  styleRefCat = null,
  traits = '',
  hasPhoto = false,
  refPhotos = [],
} = {}) {
  void catName;
  const pickedPhotos = selectReferencePhotosForBatch({
    batchIndex: 0,
    refPhotos,
    userPhotoImg: (!refPhotos?.length && hasPhoto) ? true : null,
    hasLockedRef: false,
    requireImg: false,
  });
  const lines = [
    '画幅：1:1正方形单只猫咪居中全身图，纯平品红背景（#FF00FF），整图四周及四个边角留足宽阔纯色安全边距、猫咪远离画布边缘与四角不裁切，无边框、无文字、无多余道具。',
    buildReferenceLine({ pickedPhotos, hasPhoto, isLocked: false, isBatch: false, proportionId, styleRefCat }),
    buildStyleLine(styleId, customStyle, styleRefCat),
    buildProportionLine(proportionId, { isLocked: false, styleRefCat }),
    formatTraitLine(traits),
    '动作：正面乖巧端坐，双眼明亮温柔平视前方，双耳四爪尾巴完整露出。',
    '规则：画面仅画单只猫咪，不画坐垫、爱心或地板。',
  ].filter(Boolean);
  return lines.join('\n');
}

export const buildSingleCatPrompt = buildSinglePosePrompt;

export function buildSingleCellPrompt({
  cellIndex = 0,
  catName = '',
  proportionId = DEFAULT_PROPORTION_ID,
  styleId = 'cartoon',
  customStyle = '',
  styleRefCat = null,
  traits = '',
  hasPhoto = false,
  hasLockedRef = null,
  hasMirrorGuide = false,
  isEditingLocked = false,
  refPhotos = [],
} = {}) {
  void catName;
  const slot = POSE_SLOTS[Math.max(0, Math.min(POSE_SLOTS.length - 1, Number(cellIndex) || 0))] || POSE_SLOTS[0];
  const isLocked = (hasLockedRef === null || hasLockedRef === undefined)
    ? Boolean(slot.batch > 0 || isEditingLocked)
    : Boolean(hasLockedRef);
  const pickedPhotos = selectReferencePhotosForBatch({
    batchIndex: slot.batch,
    cellKey: slot.key,
    refPhotos,
    userPhotoImg: (!refPhotos?.length && hasPhoto) ? true : null,
    hasLockedRef: isLocked,
    requireImg: false,
  });
  const lines = [
    '画幅：1:1正方形单只猫咪居中全身图，纯平品红背景（#FF00FF），整图四周及四个边角留足宽阔纯色安全边距、猫咪远离画布边缘与四角不裁切，无边框、无文字、无多余道具。',
    buildReferenceLine({ pickedPhotos, hasPhoto, isLocked, isBatch: false, batchIndex: slot.batch, hasMirrorGuide, proportionId, styleRefCat }),
    buildStyleLine(styleId, customStyle, styleRefCat),
    buildProportionLine(proportionId, { isLocked, styleRefCat }),
    formatTraitLine(traits),
    `动作：${ensurePeriod(slot.singleDesc)}`,
    slot.singleRule ? `规则：${ensurePeriod(slot.singleRule)}` : '',
  ].filter(Boolean);
  return lines.join('\n');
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

export const SUPPORTED_IMAGE_EXT_RE = /\.(png|jpe?g|jfif|webp|gif|bmp|avif|heic|heif)$/i;

export function isSupportedImageFile(file) {
  if (!file || typeof file !== 'object') return false;
  const mime = String(file.type || '').trim().toLowerCase();
  if (mime.startsWith('image/')) return true;
  const name = String(file.name || '').trim();
  return SUPPORTED_IMAGE_EXT_RE.test(name);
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

function normalizeImageDataUrlMime(raw, fileName = '') {
  const s = String(raw || '');
  const comma = s.indexOf(',');
  if (!s.startsWith('data:') || comma < 0) return s;
  const header = s.slice(0, comma).toLowerCase();
  if (header.startsWith('data:image/')) return s;
  const b64 = s.slice(comma + 1);
  let mime = '';
  if (b64.startsWith('/9j/')) mime = 'image/jpeg';
  else if (b64.startsWith('iVBORw0KGgo')) mime = 'image/png';
  else if (b64.startsWith('UklGR')) mime = 'image/webp';
  else if (b64.startsWith('R0lGOD')) mime = 'image/gif';
  else if (b64.startsWith('Qk')) mime = 'image/bmp';
  else {
    const lower = String(fileName || '').toLowerCase();
    if (/\.(jpe?g|jfif)$/.test(lower)) mime = 'image/jpeg';
    else if (/\.png$/.test(lower)) mime = 'image/png';
    else if (/\.webp$/.test(lower)) mime = 'image/webp';
    else if (/\.gif$/.test(lower)) mime = 'image/gif';
    else if (/\.avif$/.test(lower)) mime = 'image/avif';
    else if (/\.heic$/.test(lower)) mime = 'image/heic';
    else if (/\.heif$/.test(lower)) mime = 'image/heif';
    else if (/\.bmp$/.test(lower)) mime = 'image/bmp';
  }
  return mime ? `data:${mime};base64,${b64}` : s;
}

function isBackendNativeRasterDataUrl(raw) {
  const s = String(raw || '');
  const comma = s.indexOf(',');
  if (comma < 0) return false;
  const header = s.slice(0, comma).toLowerCase();
  const b64 = s.slice(comma + 1);
  if (header.startsWith('data:image/png;base64')) return b64.startsWith('iVBORw0KGgo');
  if (header.startsWith('data:image/jpeg;base64') || header.startsWith('data:image/jpg;base64')) return b64.startsWith('/9j/');
  if (header.startsWith('data:image/webp;base64')) return b64.startsWith('UklGR');
  if (header.startsWith('data:image/gif;base64')) return b64.startsWith('R0lGOD');
  return false;
}

export function readFileAsDataURL(file, maxEdge = 2200) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = async () => {
      const raw = normalizeImageDataUrlMime(String(reader.result || ''), file?.name || '');
      const mime = String(file?.type || '').trim().toLowerCase();
      const name = String(file?.name || '').trim();
      const size = Number(file?.size ?? 0);
      const isSmallGif = (mime === 'image/gif' || /^data:image\/gif;/i.test(raw)) && size >= 0 && size < 1_800_000;
      if (isSmallGif) return resolve(raw);
      const isStandardSmallPng = (mime === 'image/png' || (!mime && /\.png$/i.test(name)))
        && (!name || /\.png$/i.test(name))
        && size >= 0
        && size < 1_800_000
        && /^data:image\/png;base64,iVBORw0KGgo/.test(raw);
      if (isStandardSmallPng) return resolve(raw);
      if (typeof document === 'undefined' || typeof Image === 'undefined') return resolve(raw);
      try {
        const img = await loadImage(raw);
        const iw = Math.max(1, Number(img.naturalWidth || img.width || 1));
        const ih = Math.max(1, Number(img.naturalHeight || img.height || 1));
        const sc = Math.min(1, maxEdge / Math.max(iw, ih));
        const cv = document.createElement('canvas');
        if (!cv || typeof cv.getContext !== 'function' || typeof cv.toDataURL !== 'function') return resolve(raw);
        [cv.width, cv.height] = [Math.max(1, Math.round(iw * sc)), Math.max(1, Math.round(ih * sc))];
        const ctx = cv.getContext('2d');
        if (!ctx || typeof ctx.drawImage !== 'function') return resolve(raw);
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

function drawContain(ctx, img, x, y, w, h, pad = 18) {
  if (!img) return;
  const [iw, ih] = [img.naturalWidth || img.width || 1, img.naturalHeight || img.height || 1];
  const sc = Math.min(Math.max(1, w - pad * 2) / iw, Math.max(1, h - pad * 2) / ih);
  const [dw, dh] = [iw * sc, ih * sc];
  ctx.drawImage(img, x + (w - dw) / 2, y + (h - dh) / 2, dw, dh);
}

function drawUpperStyleSquareCard(ctx, img, x, y, w, h, pad = 20, keepRatio = 0.62) {
  if (!img) return;
  const [iw, ih] = [img.naturalWidth || img.width || 1, img.naturalHeight || img.height || 1];
  const cropH = Math.max(1, Math.round(ih * keepRatio));
  const cropW = Math.min(iw, cropH);
  const sx = Math.max(0, Math.round((iw - cropW) / 2));
  const sy = 0;
  const cardSide = Math.max(1, Math.min(w - pad * 2, h - pad * 2));
  const sc = Math.min(cardSide / cropW, cardSide / cropH);
  const [dw, dh] = [Math.round(cropW * sc), Math.round(cropH * sc)];
  ctx.drawImage(img, sx, sy, cropW, cropH, x + (w - dw) / 2, y + (h - dh) / 2, dw, dh);
}

function drawFallbackProportionMannequin(ctx, proportionId, x, y, w, h) {
  const cx = x + w / 2;
  const baseBottom = y + h - 26;
  const totalH = Math.min(h - 52, 290);
  let headR = totalH * 0.215;
  let bodyR = totalH * 0.275;
  if (proportionId === 'chibi') {
    headR = totalH * 0.255;
    bodyR = totalH * 0.235;
  } else if (proportionId === 'natural') {
    headR = totalH * 0.175;
    bodyR = totalH * 0.235;
  }
  const headCy = baseBottom - totalH + headR + 22;
  const bodyCy = baseBottom - bodyR;
  ctx.save();
  ctx.fillStyle = '#E6DFD5';
  ctx.beginPath();
  ctx.arc(cx, headCy, headR, 0, Math.PI * 2);
  ctx.fill();
  ctx.beginPath();
  ctx.arc(cx, bodyCy, bodyR, 0, Math.PI * 2);
  ctx.fill();
  ctx.restore();
}

export function formatPhotoShortLabel(tag = '') {
  if (tag === 'front') return '正面真照（正坐）';
  if (tag === 'closeup') return '面部特写';
  if (tag === 'right') return '右侧身花纹依据';
  if (tag === 'left') return '左侧身花纹依据';
  return '猫咪真照';
}

const REF_CANVAS_BG = '#D8D6D0';
const REF_LABEL_COLOR = '#2C2B28';
const STYLE_UPPER_CROP_RATIO = 0.62;

// 将已生成的右跑追蝶透明帧水平镜像并彻底剥离右侧毛色（通过最大连通域识别猫体并 100% 平涂中性暖灰 + 仅保留独立小蝴蝶明黄色 + 清晰结构线），确保独立左跑与右跑姿态 100% 严格镜像对称且绝无右色毒丸
export function drawMirroredContourGuideCell(ctx, srcImg, x, y, w, h) {
  if (!srcImg || typeof document === 'undefined') return false;
  const sw = 240, sh = 240;
  const tmp = document.createElement('canvas');
  tmp.width = sw; tmp.height = sh;
  const tctx = tmp.getContext('2d', { willReadFrequently: true });
  if (!tctx || typeof tctx.getImageData !== 'function' || typeof tctx.createImageData !== 'function') return false;

  const iw = srcImg.naturalWidth || srcImg.width || 1;
  const ih = srcImg.naturalHeight || srcImg.height || 1;
  const sc = Math.min((sw - 20) / iw, (sh - 20) / ih);
  const dw = iw * sc, dh = ih * sc;
  tctx.save();
  tctx.translate(sw, 0);
  tctx.scale(-1, 1);
  tctx.drawImage(srcImg, (sw - dw) / 2, (sh - dh) / 2, dw, dh);
  tctx.restore();

  const imgData = tctx.getImageData(0, 0, sw, sh);
  const d = imgData?.data;
  if (!d || d.length < sw * sh * 4) return false;

  // 连通域标记：找出最大连通块（猫咪主体），仅在独立小连通块上保留明黄小蝴蝶颜色，猫体内部 100% 彻底去色防橘毛/黄眼毒丸
  const total = sw * sh;
  const compId = new Int32Array(total);
  const compSizes = [0];
  const queue = new Int32Array(total);
  let curComp = 0;
  let mainComp = 0, mainSize = 0;
  for (let i = 0; i < total; i++) {
    if (compId[i] !== 0 || d[i * 4 + 3] < 32) continue;
    curComp++;
    let head = 0, tail = 0;
    queue[tail++] = i;
    compId[i] = curComp;
    while (head < tail) {
      const p = queue[head++];
      const px = p % sw, py = (p - px) / sw;
      const nbs = [
        px > 0 ? p - 1 : -1,
        px + 1 < sw ? p + 1 : -1,
        py > 0 ? p - sw : -1,
        py + 1 < sh ? p + sw : -1,
      ];
      for (let k = 0; k < 4; k++) {
        const np = nbs[k];
        if (np >= 0 && compId[np] === 0 && d[np * 4 + 3] >= 32) {
          compId[np] = curComp;
          queue[tail++] = np;
        }
      }
    }
    compSizes.push(tail);
    if (tail > mainSize) {
      mainSize = tail;
      mainComp = curComp;
    }
  }
  if (mainSize < 80) return false;

  const out = tctx.createImageData(sw, sh);
  const o = out.data;
  const lumaAt = (px, py) => {
    const i = (py * sw + px) * 4;
    return 0.299 * d[i] + 0.587 * d[i + 1] + 0.114 * d[i + 2];
  };

  for (let py = 1; py < sh - 1; py++) {
    for (let px = 1; px < sw - 1; px++) {
      const pIdx = py * sw + px;
      const idx = pIdx * 4;
      const a = d[idx + 3];
      if (a < 32) continue;
      const r = d[idx], g = d[idx + 1], b = d[idx + 2];
      const isMainCat = compId[pIdx] === mainComp;

      // 1. 外轮廓边界判定（2px 柔顺外框）
      let nearTransparent = false;
      for (let oy = -2; oy <= 2 && !nearTransparent; oy++) {
        for (let ox = -2; ox <= 2; ox++) {
          if (ox * ox + oy * oy > 5) continue;
          const nx = px + ox, ny = py + oy;
          if (nx < 0 || nx >= sw || ny < 0 || ny >= sh || d[(ny * sw + nx) * 4 + 3] < 32) {
            nearTransparent = true;
            break;
          }
        }
      }
      if (nearTransparent) {
        o[idx] = 68; o[idx + 1] = 64; o[idx + 2] = 59; o[idx + 3] = 255;
        continue;
      }

      // 仅对独立于猫体之外的小连通块（小蝴蝶）保留明黄颜色
      if (!isMainCat && r > 165 && g > 130 && b < 120 && (r - b) > 55) {
        o[idx] = 255; o[idx + 1] = 216; o[idx + 2] = 59; o[idx + 3] = 255;
        continue;
      }

      // 2. 猫体结构细线（眼眶、嘴线、耳线、四肢轮廓）：自身深且邻域有高亮对比（绝不保留右侧暗毛色块）
      const lum = lumaAt(px, py);
      let maxNbLum = lum;
      for (let oy = -2; oy <= 2; oy += 2) {
        for (let ox = -2; ox <= 2; ox += 2) {
          const nbIdx = ((py + oy) * sw + (px + ox)) * 4;
          if (d[nbIdx + 3] > 60) {
            const nl = lumaAt(px + ox, py + oy);
            if (nl > maxNbLum) maxNbLum = nl;
          }
        }
      }
      if (lum < 80 && (maxNbLum - lum) > 68) {
        o[idx] = 76; o[idx + 1] = 71; o[idx + 2] = 66; o[idx + 3] = 255;
      } else {
        // 统一平涂中性暖灰 #DFDCD4（100% 剥离右侧毛色花纹）
        o[idx] = 223; o[idx + 1] = 220; o[idx + 2] = 212; o[idx + 3] = 255;
      }
    }
  }
  tctx.putImageData(out, 0, 0);
  ctx.drawImage(tmp, x, y, w, h);
  return true;
}

function renderMirroredWalkLeftReferenceComposite(cv, { styleCol, photoCol = null, mirrorGuideFrames = [] }) {
  const validFrames = (Array.isArray(mirrorGuideFrames) ? mirrorGuideFrames : []).filter(Boolean);
  const isEight = validFrames.length >= 5;
  const cols = isEight ? 4 : 2;
  const rows = 2;
  const cellW = isEight ? 196 : 250;
  const cellH = isEight ? 212 : 250;
  const gridW = cols * cellW;
  const gridH = rows * cellH;
  cv.width = gridW + 460;
  cv.height = Math.max(520, gridH + 72);
  const font = '-apple-system, BlinkMacSystemFont, "PingFang SC", "Microsoft YaHei", sans-serif';
  const ctx = cv.getContext('2d');
  ctx.imageSmoothingEnabled = true;
  ctx.imageSmoothingQuality = 'high';
  ctx.fillStyle = REF_CANVAS_BG;
  ctx.fillRect(0, 0, cv.width, cv.height);

  // 左侧：基于用户自身有机右跑原画水平镜像 + 100% 去色后的纯净轮廓区（绝非死板火柴人素模）
  ctx.fillStyle = '#EAE8E2';
  ctx.fillRect(24, 48, gridW, gridH);
  for (let i = 0; i < cols * rows; i++) {
    const srcImg = mirrorGuideFrames[i] || validFrames[i % validFrames.length];
    const gx = 24 + (i % cols) * cellW;
    const gy = 48 + Math.floor(i / cols) * cellH;
    if (srcImg) drawMirroredContourGuideCell(ctx, srcImg, gx, gy, cellW, cellH);
  }

  ctx.fillStyle = REF_LABEL_COLOR;
  ctx.font = `600 15px ${font}`;
  ctx.fillText(isEight ? '左跑八格姿态轮廓（已去色仅留对称姿态）' : '左跑四格姿态轮廓（已去色仅留对称姿态）', 28, 32);

  const rightX = gridW + 56;
  const rightW = cv.width - rightX - 24;
  if (photoCol && photoCol.img) {
    ctx.fillText(styleCol.label, rightX, 32);
    if (styleCol.cropUpperRatio) {
      drawUpperStyleSquareCard(ctx, styleCol.img, rightX - 4, 46, rightW, 212, 14, styleCol.cropUpperRatio);
    } else if (styleCol.img) {
      drawContain(ctx, styleCol.img, rightX - 4, 46, rightW, 212, 14);
    }
    ctx.fillStyle = REF_LABEL_COLOR;
    ctx.fillText(photoCol.label, rightX, 286);
    drawContain(ctx, photoCol.img, rightX - 4, 298, rightW, 212, 12);
  } else {
    ctx.fillText(styleCol.label, rightX, 32);
    if (styleCol.cropUpperRatio) {
      drawUpperStyleSquareCard(ctx, styleCol.img, rightX - 4, 68, rightW, 400, 18, styleCol.cropUpperRatio);
    } else if (styleCol.img) {
      drawContain(ctx, styleCol.img, rightX - 4, 68, rightW, 400, 18);
    }
  }
  return cv.toDataURL('image/png');
}

function renderReferenceColumns(cv, cols) {
  const count = Math.max(1, cols.length);
  let width = 440, startX = 24, colW = 392, stepX = 392, labelOffsetX = 4;
  if (count === 2) {
    width = 860; startX = 28; colW = 390; stepX = 414; labelOffsetX = 10;
  } else if (count === 3) {
    width = 1280; startX = 28; colW = 392; stepX = 416; labelOffsetX = 10;
  } else if (count >= 4) {
    width = 1680; startX = 24; colW = 396; stepX = 412; labelOffsetX = 10;
  }
  cv.width = width;
  cv.height = 440;
  const font = '-apple-system, BlinkMacSystemFont, "PingFang SC", "Microsoft YaHei", sans-serif';
  const ctx = cv.getContext('2d');
  ctx.imageSmoothingEnabled = true;
  ctx.imageSmoothingQuality = 'high';
  ctx.fillStyle = REF_CANVAS_BG;
  ctx.fillRect(0, 0, cv.width, cv.height);
  cols.slice(0, 4).forEach((col, idx) => {
    const bx = startX + idx * stepX;
    ctx.fillStyle = REF_LABEL_COLOR;
    ctx.font = `600 15px ${font}`;
    ctx.fillText(col.label, bx + labelOffsetX, 34);
    if (col.mirrorImg) {
      ctx.fillStyle = '#EAE8E2';
      ctx.fillRect(bx + 16, 62, colW - 32, 340);
      drawMirroredContourGuideCell(ctx, col.mirrorImg, bx + 16, 62, colW - 32, 340);
    } else if (col.cropUpperRatio) {
      drawUpperStyleSquareCard(ctx, col.img, bx, 48, colW, 368, col.pad ?? 20, col.cropUpperRatio);
    } else if (col.img) {
      drawContain(ctx, col.img, bx, 48, colW, 368, col.pad ?? 18);
    } else if (col.fallbackProportionId) {
      drawFallbackProportionMannequin(ctx, col.fallbackProportionId, bx, 48, colW, 368);
    }
  });
  return cv.toDataURL('image/png');
}

function renderStackedSplitReference(cv, { propCol, swatchCol, photoCols }) {
  const photos = photoCols.slice(0, 2);
  const leftW = 340, photoW = 600, gap = 24, padX = 28;
  cv.width = padX * 2 + leftW + photos.length * (gap + photoW);
  cv.height = 640;
  const font = '-apple-system, BlinkMacSystemFont, "PingFang SC", "Microsoft YaHei", sans-serif';
  const ctx = cv.getContext('2d');
  ctx.imageSmoothingEnabled = true;
  ctx.imageSmoothingQuality = 'high';
  ctx.fillStyle = REF_CANVAS_BG;
  ctx.fillRect(0, 0, cv.width, cv.height);

  // 左侧辅助栏：上格奶白体型素模 + 下格无猫画风材质球，不抢占真照像素空间
  ctx.fillStyle = REF_LABEL_COLOR;
  ctx.font = `600 15px ${font}`;
  ctx.fillText(propCol.label, padX + 8, 34);
  if (propCol.img) {
    drawContain(ctx, propCol.img, padX, 46, leftW, 258, 12);
  } else if (propCol.fallbackProportionId) {
    drawFallbackProportionMannequin(ctx, propCol.fallbackProportionId, padX, 46, leftW, 258);
  }

  ctx.fillStyle = REF_LABEL_COLOR;
  ctx.fillText(swatchCol.label, padX + 8, 342);
  if (swatchCol.cropUpperRatio) {
    drawUpperStyleSquareCard(ctx, swatchCol.img, padX, 354, leftW, 258, 16, swatchCol.cropUpperRatio);
  } else if (swatchCol.img) {
    drawContain(ctx, swatchCol.img, padX, 354, leftW, 258, 18);
  }

  // 右侧超大真照区（每张 600×560，确保横屏猫照的前肢与面部毛色边界清晰可读）
  photos.forEach((pCol, idx) => {
    const px = padX + leftW + gap + idx * (photoW + gap);
    ctx.fillStyle = REF_LABEL_COLOR;
    ctx.fillText(pCol.label, px + 8, 34);
    if (pCol.img) drawContain(ctx, pCol.img, px, 48, photoW, 566, 12);
  });
  return cv.toDataURL('image/png');
}

export function composeReferencePngDataUrl({
  batchIndex = 0,
  cellKey = '',
  catName = '',
  proportionId = DEFAULT_PROPORTION_ID,
  proportionImg = null,
  styleRefCat = null,
  demoImg = null,
  swatchImg = null,
  userPhotoImg = null,
  userPhotos = [],
  refPhotos = [],
  lockedFrames = [],
  batch1Imgs = [],
  mirrorGuideFrames = [],
  isEditingLocked = false,
} = {}) {
  void catName;
  const fallbackSemanticLabels = ['画风与正面基准', '体型与毛色参考'];
  const normLocked = (lockedFrames.length > 0
    ? lockedFrames.map((item, i) => ({
      img: item?.img || null,
      label: String(item?.label || '').trim() || fallbackSemanticLabels[i] || '画风与正面基准',
    }))
    : batch1Imgs.map((img, i) => ({
      img,
      label: fallbackSemanticLabels[i] || '画风与正面基准',
    }))
  ).filter((x) => x && x.img);

  const hasLocked = (batchIndex > 0 || Boolean(isEditingLocked)) && normLocked.length >= 1;
  const pickedPhotos = selectReferencePhotosForBatch({
    batchIndex,
    cellKey,
    userPhotos: userPhotos.length > 0 ? userPhotos : refPhotos,
    userPhotoImg,
    hasLockedRef: hasLocked,
    requireImg: true,
  });
  const cv = document.createElement('canvas');

  // 独立左走（batch 6）若用户已有右跑原画，自动提供「去色镜像轮廓 + 正面锁定 + 左侧真照」，零火柴人素模且 100% 镜像同步
  const validMirrors = batchIndex === 6 && Array.isArray(mirrorGuideFrames) ? mirrorGuideFrames.filter(Boolean) : [];
  if (batchIndex === 6 && validMirrors.length >= 1) {
    const propPreset = getProportionPreset(proportionId);
    const styleCol = hasLocked
      ? { img: normLocked[0].img, label: normLocked[0].label }
      : {
        img: !styleRefCat ? (swatchImg || demoImg) : demoImg,
        label: !styleRefCat ? '画风材质参考' : '画风与比例示范',
        cropUpperRatio: (!styleRefCat && !swatchImg) ? STYLE_UPPER_CROP_RATIO : 0,
      };
    const supp = pickedPhotos[0] || null;
    const photoCol = supp ? { img: supp.img, label: formatPhotoShortLabel(supp.tag) } : null;
    const cellMatch = String(cellKey || '').match(/^walk_left_([0-7])$/);
    if (cellMatch) {
      const poseIdx = Number(cellMatch[1]);
      const mirrorImg = mirrorGuideFrames[poseIdx] || null;
      if (mirrorImg) {
        const cols = [
          { label: '左跑单格姿态轮廓（已去色）', mirrorImg },
          { ...styleCol, pad: 20 },
        ];
        if (photoCol) cols.push({ ...photoCol, pad: 14 });
        return renderReferenceColumns(cv, cols);
      }
    } else if (validMirrors.length >= 4) {
      return renderMirroredWalkLeftReferenceComposite(cv, {
        styleCol,
        photoCol,
        mirrorGuideFrames,
      });
    }
  }

  if (hasLocked) {
    const cols = normLocked.slice(0, 2).map((frame) => ({
      img: frame.img,
      label: frame.label,
      pad: 20,
    }));
    const supp = pickedPhotos[0] || null;
    if (supp) {
      cols.push({ img: supp.img, label: formatPhotoShortLabel(supp.tag), pad: 14 });
    }
    return renderReferenceColumns(cv, cols);
  }

  const propPreset = getProportionPreset(proportionId);
  const splitPropAndStyle = !styleRefCat;
  const photoCols = pickedPhotos.slice(0, 2).map((ph) => ({
    img: ph.img,
    label: formatPhotoShortLabel(ph.tag),
    pad: 14,
  }));

  if (splitPropAndStyle) {
    const propCol = {
      img: proportionImg || null,
      fallbackProportionId: propPreset.id,
      label: '体型比例素模',
      pad: 20,
    };
    const swatchCol = {
      img: swatchImg || demoImg,
      label: '画风材质参考',
      pad: 20,
      cropUpperRatio: swatchImg ? 0 : STYLE_UPPER_CROP_RATIO,
    };
    if (photoCols.length > 0) {
      return renderStackedSplitReference(cv, { propCol, swatchCol, photoCols });
    }
    return renderReferenceColumns(cv, [propCol, swatchCol]);
  }

  return renderReferenceColumns(cv, [
    { img: demoImg, label: '画风与比例示范', pad: 20 },
    ...photoCols,
  ]);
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
        if (a < 120 || (g > 205 && r < 95 && b < 95) || (r > 200 && b > 200 && g < 95) || (r > 242 && g > 242 && b > 242)) continue;
        const w = 1.4 - (Math.hypot(x - sz / 2, y - sz / 2) / sz);
        rS += r * w; gS += g * w; bS += b * w; wS += w;
      }
    }
    if (wS <= 0.1) return fallback;
    const hex = (n) => Math.max(24, Math.min(220, Math.round(n))).toString(16).padStart(2, '0');
    return `#${hex(rS / wS)}${hex(gS / wS)}${hex(bS / wS)}`;
  } catch { return fallback; }
}

export function translateFriendlyError(rawMessage, httpStatus = 0) {
  const msg = String(rawMessage || '').trim();
  if (/failed to fetch|networkerror|load failed|network request failed|econnrefused/i.test(msg)) return '暂未连接到桌面喵宠服务，请确认喵宠正在运行后再试';
  if (httpStatus === 413 || /payload too large|entity too large/i.test(msg)) return '图片体积较大，请换一张尺寸稍小的图片再试';
  if (/[\u4e00-\u9fa5]/.test(msg) && !/Traceback|SyntaxError|TypeError|ReferenceError/i.test(msg) && msg.length <= 200) return msg;
  if (/timeout|timed out|aborted/i.test(msg)) return '等待响应超时，请稍后重试';
  return '操作暂未完成，请稍后重试';
}
