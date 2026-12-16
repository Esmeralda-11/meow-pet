// MeowPet 2.0 猫咪工坊：3 档头身比（Q版大头/灵动萌系/自然实猫）与 8 套内置画风彻底解耦、核心 3 批 + 5 项扩展动作（40 格）、零毒丸定向参考路由、消歧拼合语义标签与 80px 清晰度短行分层提示词引擎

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
    id: 'chibi', label: 'Q版大头', demoUrl: '/workshop/style-demos/proportion-chibi.png',
    shortProportion: '含耳头部约占总高55%（去耳纯头约占48%），圆鼓鼓大头配软萌小身子与短圆爪、不收细脖颈，整体宽高比约0.74，软萌二头身Q版体态',
  },
  {
    id: 'balanced', label: '灵动萌系', demoUrl: '/workshop/style-demos/proportion-balanced.png',
    shortProportion: '含耳头部约占总高46%（去耳纯头约占40%），柔和脸颊配自然短颈与蓬松坐姿身躯，整体宽高比约0.63，灵动可爱的经典萌猫体态',
  },
  {
    id: 'natural', label: '自然实猫', demoUrl: '/workshop/style-demos/proportion-natural.png',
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
  if (isLocked) return '严格保持与参考图中已锁定2D猫咪完全一致的头身比、脸颊宽度与四肢长短，跨格体量统一';
  if (styleRefCat) return '严格沿用参考图左侧已生成小猫的头身比、脸颊宽度与四肢长短，保持体态一致';
  return `${getProportionPreset(proportionId).shortProportion}（严格对齐体型比例素模）`;
}

const buildProportionLine = (proportionId = DEFAULT_PROPORTION_ID, opts = {}) => (
  `比例：${resolveProportionText(proportionId, opts)}。`
);

export const STYLE_PRESETS = [
  {
    id: 'cartoon', label: '柔光卡通', tag: '柔和绒光',
    demoUrl: '/workshop/style-demos/cartoon.png', swatchUrl: '/workshop/style-demos/swatch-cartoon.png',
    shortStyle: '软萌精绘2D柔和绒光卡通角色立绘，清晰顺滑深色闭合外轮廓，内部为柔和绒毛渐变光影与通透亮泽大眼，轮廓与色块分明，缩至80px小尺寸依然清晰灵动',
  },
  {
    id: 'watercolor', label: '淡彩绘本', tag: '清透治愈',
    demoUrl: '/workshop/style-demos/watercolor.png', swatchUrl: '/workshop/style-demos/swatch-watercolor.png',
    shortStyle: '清新治愈2D日系淡彩绘本角色立绘，细腻流畅暖褐手绘笔触闭合勾边，内部以明亮清透的浅淡彩与轻柔彩铅毛流轻染、大面积亮白透气留白，缩至80px小尺寸保持清浅通透质感，不写实、不脏花出界',
  },
  {
    id: 'felt', label: '软萌毛毡', tag: '手工绒感',
    demoUrl: '/workshop/style-demos/felt.png', swatchUrl: '/workshop/style-demos/swatch-felt.png',
    shortStyle: '无黑线2D平面手工戳针羊毛毡玩偶立绘（非微距摄影），厚实蓬松羊毛绒质感仅在身体内部，亮黑玻璃珠光泽眼，外轮廓利落平整实心闭合，缩至80px小尺寸依然能一眼看出羊毛毡绒感，无散落飞毛',
  },
  {
    id: 'pixel', label: '复古像素', tag: '掌机颗粒',
    demoUrl: '/workshop/style-demos/pixel.png', swatchUrl: '/workshop/style-demos/swatch-pixel.png',
    shortStyle: '精致16位2D复古像素游戏精灵图，大颗粒硬朗方块像素与深色1像素清晰闭合外轮廓，无抗锯齿模糊，缩至80px小尺寸仍颗颗分明',
  },
  {
    id: 'realistic', label: '写实手绘', tag: '逼真毛发',
    demoUrl: '/workshop/style-demos/realistic.png', swatchUrl: '/workshop/style-demos/swatch-realistic.png',
    shortStyle: '细腻写实2D手绘宠物插画角色立绘，丰富层次暖色毛发笔触与立体自然光影，无黑色卡通粗描边，明暗对比清晰耐看，缩至80px小尺寸仍保留丝滑写实毛流质感，外边缘干净利落无杂毛与白边',
  },
  {
    id: 'anime', label: '日系动画', tag: '赛璐璐光',
    demoUrl: '/workshop/style-demos/anime.png', swatchUrl: '/workshop/style-demos/swatch-anime.png',
    shortStyle: '日系动画电影2D赛璐璐角色立绘，干净利落细线闭合勾边，硬边明暗二分色块光影与超大高光星光宝石眼，缩至80px小尺寸眼神与赛璐璐色块清晰利落',
  },
  {
    id: 'crayon', label: '童趣蜡笔', tag: '油画棒感',
    demoUrl: '/workshop/style-demos/crayon.png', swatchUrl: '/workshop/style-demos/swatch-crayon.png',
    shortStyle: '温暖童趣2D油画棒蜡笔绘本角色立绘，粗犷鲜明的厚涂蜡笔颗粒笔触与明快冷暖叠色仅限身体内部，柔和深色闭合外轮廓，缩至80px小尺寸仍能看出鲜明油画棒肌理，无散落粉尘',
  },
  {
    id: 'ink', label: '国风水墨', tag: '清雅写意',
    demoUrl: '/workshop/style-demos/ink.png', swatchUrl: '/workshop/style-demos/swatch-ink.png',
    shortStyle: '东方国风清雅工笔兼写意水墨2D角色立绘，流畅松烟浓淡墨韵与干笔韵律自然收边（无生硬粗黑死线），胸腹大片通透宣纸留白配淡雅浅赭石点彩与清雅青玉眼眸，缩至80px小尺寸水墨留白气韵分明，无墨点飞溅出界',
  },
  {
    id: 'custom', label: '自定义词', tag: '自由填写',
    demoUrl: '/workshop/style-demos/cartoon.png', swatchUrl: '/workshop/style-demos/swatch-cartoon.png',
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
  if (styleRefCat || getStylePreset(styleId).id !== 'custom') return false;
  return OUTLINE_BORDER_RE.test(String(customStyle || '').trim().slice(0, 36));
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

export const CHROMA_BG_RULE = '角色边缘直接接触纯品红底色（#FF00FF），无渐变，严禁白色外描边、外白边、发光光晕、阴影或品红反光';

function buildStyleLine(styleId = 'cartoon', customStyle = '', styleRefCat = null) {
  const styleText = resolveStyleText(styleId, customStyle, 36, styleRefCat);
  const borderClause = wantsOutlineBorder(styleId, customStyle, styleRefCat)
    ? '；按自定义要求保留均匀外描边，描边外直接接触纯平品红背景，无投影、无卡片框'
    : `；${CHROMA_BG_RULE}`;
  return `画风：${styleText}${borderClause}。`;
}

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
    index: 0, id: 'core-1', isCore: true, shortTitle: '第 1 批', subtitle: '静态陪伴',
    keys: ['idle_open', 'idle_blink', 'read', 'sleep'], actionHead: '四格同一只猫、体型比例一致',
    promptRule: '双耳四爪尾巴完整不裁切，不画Zzz、书本、坐垫、爱心或地板。',
  },
  {
    index: 1, id: 'core-2', isCore: true, shortTitle: '第 2 批', subtitle: '互动反馈',
    keys: ['wave', 'jump', 'hold', 'tilt'], actionHead: '四格同一只猫、体型比例一致',
    promptRule: '左下悬空格画面仅画单只小猫，不出现手部或任何悬吊外物；右上轻盈小跳保持紧凑圆润团身原地轻蹦（绝不竖直拉长仰身露大肚皮，与左下垂挂明显区分），左下拎起保持0°纯正面，不画爱心、速度线或地板。',
  },
  {
    index: 2, id: 'core-3', isCore: true, cols: 4, rows: 2, shortTitle: '第 3 批', subtitle: '追蝶轻跑',
    keys: ['walk_right_0', 'walk_right_1', 'walk_right_2', 'walk_right_3', 'walk_right_4', 'walk_right_5', 'walk_right_6', 'walk_right_7'],
    actionHead: '八帧无缝循环朝右流畅跑跃追逐明黄小蝴蝶，不直立站起，保持丝滑猫科跑跃节拍与自然3/4立体团身',
    promptRule: WALK_RIGHT_BATCH_RULE,
  },
  {
    index: 3, id: 'ext-yarn', isCore: false, shortTitle: '玩毛线', subtitle: '原地拨球 4 格', shortPill: '玩毛线',
    keys: ['yarn_0', 'yarn_1', 'yarn_2', 'yarn_3'],
    actionHead: '四格均0°正面居中端坐、微俯视盯球、后半身与尾巴原地不动，身前正下方略偏左紧贴一颗柠檬黄小毛线球（直径不超猫头1/3）',
    promptRule: YARN_BATCH_RULE,
  },
  {
    index: 4, id: 'ext-gaze-4', isCore: false, shortTitle: '跟鼠标4向', subtitle: '上下左右转头', shortPill: '跟鼠标4向',
    keys: ['gaze_up', 'gaze_right', 'gaze_down', 'gaze_left'],
    actionHead: '四格正面端坐身躯不动，仅头部大转角转向，左右以看图人画面为准',
    promptRule: GAZE_BATCH_RULE,
  },
  {
    index: 5, id: 'ext-gaze-8', isCore: false, shortTitle: '跟鼠标8向', subtitle: '四角斜向转头', shortPill: '跟鼠标8向',
    keys: ['gaze_ur', 'gaze_dr', 'gaze_dl', 'gaze_ul'],
    actionHead: '四格正面端坐身躯不动，仅头部向四角大转角斜转，左右以看图人画面为准',
    promptRule: GAZE_BATCH_RULE,
  },
  {
    index: 6, id: 'ext-walk-left', isCore: false, cols: 4, rows: 2, shortTitle: '独立左走', subtitle: '左侧追蝶 8 格', shortPill: '独立左走',
    keys: ['walk_left_0', 'walk_left_1', 'walk_left_2', 'walk_left_3', 'walk_left_4', 'walk_left_5', 'walk_left_6', 'walk_left_7'],
    actionHead: '八帧无缝循环朝左流畅跑跃追逐明黄小蝴蝶，不直立站起，保持丝滑猫科跑跃节拍与自然3/4立体团身',
    promptRule: WALK_LEFT_BATCH_RULE,
  },
  {
    index: 7, id: 'ext-jump-full', isCore: false, shortTitle: '完整跳跃', subtitle: '起跳滞空扑落落地', shortPill: '完整跳跃',
    keys: ['jump_rise', 'jump_apex', 'jump_fall', 'jump_land'],
    actionHead: '四格同一只猫、同体型，全程统一朝向画面右侧（每格头在右侧、尾在左侧，严禁任何一格掉头朝左），流畅呈现向右起跳上升、空中滞空、优雅扑落与稳健落地完整四段连贯跳跃弧线',
    promptRule: '四格全程保持一致朝右跳跃方向（左上、右上、左下、右下四格均为头在右侧、尾在左侧，绝不左右翻转或掉头朝左），动作连贯自然如连续动画帧，身躯舒展有动势（与悬空垂挂明显区分），四周留足边距不裁切双耳四爪与尾巴，无速度线或地板。',
  },
];

const BLINK_POSE_DESC = '正面端坐，双眼自然轻闭（眼皮平缓轻合为平静微弧闭眼线，不笑不上翘），嘴型、脸颊与耳位与端坐完全一致';
const WAVE_POSE_DESC = '正面端坐稳当，双前爪安稳落地不抬爪，微仰下巴惬意轻眯双眼（满足舒展而非咧嘴大笑），双耳微微放松，尾巴在身侧轻快微翘';
const JUMP_POSE_DESC = '原地轻巧小蹦离地，正面微三七保持紧凑圆润团身（绝不竖直拉长、不仰身露大肚皮），四爪自然微曲轻收于胸腹下方离地一小截，双耳欢快竖起、圆眼亮晶晶带笑意、尾巴在身后轻快微翘';
const HOLD_POSE_DESC = '严格正对镜头正面失重悬空垂挂（脸部、胸腹与四肢完全正朝前方，严禁侧身或斜身），身体自然垂展克制不拉细长，双耳微向两侧轻收，双前爪对称微垂胸前、双后爪自然并拢垂下、尾巴从身后轻轻垂露';
const IDLE_SINGLE_RULE = '双耳四爪尾巴完整居中不裁切，不画坐垫、爱心或地板。';

const makeSlot = (index, key, batch, isCore, corner, short, full, mode, desc, singleDesc, singleRule) => ({
  index, key, batch, isCore, corner, short, full, desc, singleDesc, singleRule, mode,
});

const WALK_STEP_SPECS = [
  ['上排1', '轻蓄势', '低伏轻蓄势', '左蓄势', '左向低伏轻蓄势', '胖圆低伏轻蓄势，前爪微收、尾高翘微卷，眼睛笑眯眯盯住鼻尖前低飞的小黄蝴蝶', '饱满3/4立体小猫低伏轻蓄势，前爪微收、尾高翘微卷，笑眯眯盯住鼻尖前低飞的明黄小蝴蝶'],
  ['上排2', '前探步', '轻快前迈起步', '左探步', '左向轻快前迈', '轻快前迈起步，一只前爪柔弯抬起向前探步、后腿推地，蝴蝶柔和微升', '饱满3/4立体小猫轻快前迈起步，一只前爪柔弯抬起向前探步、后腿推地，追向柔和微升的明黄小蝴蝶'],
  ['上排3', '顺蹬起', '后腿顺滑蹬出', '左蹬起', '左向后腿顺蹬', '后腿顺滑蹬出起跳，前爪交替向前轻伸够向蝴蝶，尾巴随势柔缓放平，蝴蝶流畅上升', '饱满3/4立体小猫后腿顺滑蹬出起跳，前爪交替向前轻伸够向明黄小蝴蝶、尾巴柔缓放平'],
  ['上排4', '轻腾跃', '低空轻盈腾跃', '左腾跃', '左向低空腾跃', '轻盈低空腾跃最高点，胖圆身躯优美微展悬空、双前爪轻伸向蝴蝶、后腿自然舒展，蝴蝶处于柔和高位', '饱满3/4立体小猫轻盈低空腾跃悬空，双前爪轻伸向柔和高位的明黄小蝴蝶、后腿自然舒展'],
  ['下排1', '轻拂蝶', '空中前扑轻拂', '左拂蝶', '左向空中轻拂', '空中柔顺前扑划过，一只前爪俏皮向前微探轻拂蝴蝶（微露粉嫩肉垫）、后腿开始顺势回收，蝴蝶轻盈微降', '饱满3/4立体小猫空中柔顺前扑，一只前爪俏皮前探微露粉嫩肉垫轻拂明黄小蝴蝶、后腿顺势回收'],
  ['下排2', '软着陆', '前爪软糯轻落', '左着陆', '左向前爪轻落', '前爪向前下软糯轻落着陆、胸口微收缓冲、尾重新柔顺上扬，蝴蝶降至鼻尖前中位', '饱满3/4立体小猫前爪软糯轻落着陆缓冲、胸口微收、尾重新柔顺上扬，盯住中位明黄小蝴蝶'],
  ['下排3', '轻小跑', '四爪轻快衔接', '左小跑', '左向四爪衔接', '四爪轻快小跑衔接，一前一后交错迈步、圆脸开心微倾紧追，高翘尾优雅轻晃', '饱满3/4立体小猫四爪轻快交错小跑、圆脸开心微倾紧追明黄小蝴蝶，高翘尾优雅轻晃'],
  ['下排4', '圆收步', '圆润收步闭环', '左收步', '左向圆润闭环', '圆润收步回稳，身躯轻柔聚拢衔接上排1，蝴蝶落回鼻尖前中低位完成丝滑闭环', '饱满3/4立体小猫圆润收步回稳、身躯轻柔聚拢，盯住鼻尖前中低位明黄小蝴蝶'],
];

const YARN_SPECS = [
  ['yarn_0', '左上', '抬爪', '微抬前爪', '微抬前爪悬在球上方，微俯视专注盯球', '0°正面居中端坐、后半身与尾巴原地不动，身前正下方略偏左紧贴一颗柠檬黄小毛线球（直径不超猫头1/3），微抬前爪悬在球上方微俯视专注盯球'],
  ['yarn_1', '右上', '轻点', '轻按球顶', '前爪轻按球顶，微俯视盯球', '0°正面居中端坐、后半身与尾巴原地不动，身前正下方略偏左紧贴一颗柠檬黄小毛线球（直径不超猫头1/3），前爪轻轻按在球顶微俯视盯球'],
  ['yarn_2', '左下', '轻拨', '轻拨微滚', '向身前另一侧轻拨微滚半个球身，视线随球微移', '0°正面居中端坐、后半身与尾巴原地不动，前爪将身前正下方的柠檬黄小毛线球向身前另一侧轻拨微滚半个球身，微俯视随球注视'],
  ['yarn_3', '右下', '勾回', '轻勾回位', '前爪将球轻勾回位，形成原地闭环', '0°正面居中端坐、后半身与尾巴原地不动，前爪将身前正下方的柠檬黄小毛线球轻巧勾回身前正下方略偏左原位'],
];

const GAZE_SPECS = [
  [4, 'gaze_up', '左上', '看上', '看上方', '上仰45°看正上，鼻尖抬露下巴、脸颊上扬、双瞳贴眼顶', '正面端坐，头部向上大角度仰起45°看正上方，鼻尖高抬露出下巴，两侧脸颊对称上扬，双瞳紧贴眼眶顶端'],
  [4, 'gaze_right', '右上', '看右', '看右侧', '右转45°看右侧，鼻尖下巴指右、露左脸颊、双瞳看右', '正面端坐，头部向画面右侧水平转动45°，鼻尖与下巴指向画面右侧，露出饱满左脸颊，双瞳紧看画面右侧'],
  [4, 'gaze_down', '左下', '看下', '看下方', '下俯45°视线看正下，鼻尖朝下、下巴贴胸、脸颊垂、双瞳沉底', '正面端坐，头部向下大角度俯视45°视线紧看正下方，鼻尖朝下、下巴内收贴近胸前绒毛，脸颊圆润微垂，双瞳沉至眼眶底端'],
  [4, 'gaze_left', '右下', '看左', '看左侧', '左转45°看左侧，鼻尖下巴指左、露右脸颊、双瞳看左', '正面端坐，头部向画面左侧水平转动45°，鼻尖与下巴指向画面左侧，露出饱满右脸颊，双瞳紧看画面左侧'],
  [5, 'gaze_ur', '左上', '看右上', '看右上', '斜仰45°看右上，鼻尖指右上露下巴左脸颊、双瞳看右上', '正面端坐，头部向画面右上角大角度斜仰45°，鼻尖指向右上角，露出下巴与饱满左脸颊，双瞳斜向上紧看画面右上角'],
  [5, 'gaze_dr', '右上', '看右下', '看右下', '斜俯45°看右下，鼻尖朝右下收下巴露左脸颊、双瞳看右下', '正面端坐，头部向画面右下角大角度斜俯45°，鼻尖朝右下角、下巴微收并露出左脸颊，双瞳斜向下紧看画面右下角'],
  [5, 'gaze_dl', '左下', '看左下', '看左下', '斜俯45°看左下，鼻尖朝左下收下巴露右脸颊、双瞳看左下', '正面端坐，头部向画面左下角大角度斜俯45°，鼻尖朝左下角、下巴微收并露出右脸颊，双瞳斜向下紧看画面左下角'],
  [5, 'gaze_ul', '右下', '看左上', '看左上', '斜仰45°看左上，鼻尖指左上露下巴右脸颊、双瞳看左上', '正面端坐，头部向画面左上角大角度斜仰45°，鼻尖指向左上角，露出下巴与饱满右脸颊，双瞳斜向上紧看画面左上角'],
];

const JUMP_ARC_SPECS = [
  ['jump_rise', '左上', '起跳', '起跳上升', '舒展斜三七侧身向右上方欢快蹬跃起跳（头在右侧、尾在左侧），后腿轻盈舒展蹬直离地、双前爪向右上方轻举扑出、双耳竖起、尾巴在左侧自然轻扬', '舒展斜三七侧身向右上方欢快蹬跃起跳（头在右侧、尾在左侧），后腿轻盈舒展蹬直离地、双前爪向右上方轻举扑出、双耳灵动竖起、尾巴在左侧自然轻扬'],
  ['jump_apex', '右上', '滞空', '空中滞空', '保持朝向画面右侧（头在右侧、尾在左侧，与左上同向不掉头），轻盈悬空跃至弧顶最高点，身躯舒展优美微弓、双前爪与后腿自然轻收腾空、圆眼亮晶晶看向右下方', '保持朝向画面右侧（头在右侧、尾在左侧，不掉头朝左），轻盈悬空跃至弧顶最高点，身躯舒展优美微弓、双前爪与后腿自然轻收腾空、圆眼亮晶晶看向右下方'],
  ['jump_fall', '左下', '扑落', '优雅扑落', '保持朝向画面右侧（头在右侧、尾在左侧），顺势向右下方轻巧俯冲扑落，双前爪向右下方舒展准备稳接、后腿在左侧自然微收、尾巴在左侧优雅高扬保持平衡', '保持朝向画面右侧（头在右侧、尾在左侧），顺势向右下方轻巧俯冲扑落，双前爪向右下方舒展准备稳接、后腿在左侧自然微收、尾巴在左侧优雅高扬保持平衡'],
  ['jump_land', '右下', '落地', '稳健落地', '保持朝向画面右侧（头在右侧、尾在左侧），四爪轻巧稳健落稳缓冲站定，身躯自然舒展微向右前倾承重、尾巴在左侧欢快微扬', '保持朝向画面右侧（头在右侧、尾在左侧），四爪轻巧稳健落稳缓冲站定，身躯自然舒展微向右前倾承重、尾巴在左侧欢快微扬保持平衡'],
];

export const POSE_SLOTS = [
  makeSlot(0, 'idle_open', 0, true, '左上', '端坐', '正面端坐', 'idle', '正面端坐，睁眼平视', '正面乖巧端坐，双眼明亮温柔平视前方', IDLE_SINGLE_RULE),
  makeSlot(1, 'idle_blink', 0, true, '右上', '眨眼', '自然眨眼', 'idle', BLINK_POSE_DESC, BLINK_POSE_DESC, IDLE_SINGLE_RULE),
  makeSlot(2, 'read', 0, true, '左下', '陪伴', '趴卧陪伴', 'read', '正面俯卧，双前爪收胸前微低头前看', '正面安静俯卧，双前爪自然收于胸前，微低头专注前看', '保持正面俯卧姿态，双耳与尾巴完整不裁切，不画书本、坐垫或地板。'),
  makeSlot(3, 'sleep', 0, true, '右下', '熟睡', '蜷缩熟睡', 'sleep', '平视侧蜷圆团熟睡，双耳清晰', '平视视角侧身蜷缩成软糯圆团闭眼安静熟睡，双耳完整清晰可见', '保持平视视角（勿画纯俯视），不画Zzz气泡、坐垫或地板。'),
  makeSlot(4, 'wave', 1, true, '左上', '呼噜', '眯眼呼噜', 'wave', WAVE_POSE_DESC, WAVE_POSE_DESC, '身躯端正坐稳不歪斜，双前爪安稳落地不抬爪，双耳四爪尾巴完整，不画爱心或地板。'),
  makeSlot(5, 'jump', 1, true, '右上', '小跳', '轻盈小跳', 'jump', JUMP_POSE_DESC, JUMP_POSE_DESC, '保持原地紧凑圆润团身轻蹦（绝不竖直拉长仰身露大肚皮，与悬空垂挂明显区分），四周留足边距不裁切双耳四爪与尾巴，不画速度线、阴影或地板。'),
  makeSlot(6, 'hold', 1, true, '左下', '拎起', '悬空拎起', 'hold', HOLD_POSE_DESC, HOLD_POSE_DESC, `${HOLD_NO_HAND_RULE}，严格保持0°纯正面悬空居中，四周留足边距不贴边，不画地板。`),
  makeSlot(7, 'tilt', 1, true, '右下', '歪头', '好奇歪头', 'idle', '正面端坐明显歪头，双耳一高一低好奇平视', '正面端坐，小脑袋明显歪向一侧使双耳一高一低，圆眼好奇灵动平视', '保持正面端坐稳当，头部侧歪角度明显，双耳四爪尾巴完整，不画问号或地板。'),
  ...WALK_STEP_SPECS.map(([corner, rShort, rFull, , , desc, sBody], i) => (
    makeSlot(8 + i, `walk_right_${i}`, 2, true, corner, rShort, rFull, 'walk', desc, `朝右${sBody}`, WALK_RIGHT_SINGLE_RULE)
  )),
  ...YARN_SPECS.map(([key, corner, short, full, desc, singleDesc], i) => (
    makeSlot(16 + i, key, 3, false, corner, short, full, 'yarn', desc, singleDesc, YARN_SINGLE_RULE)
  )),
  ...GAZE_SPECS.map(([batch, key, corner, short, full, desc, singleDesc], i) => (
    makeSlot(20 + i, key, batch, false, corner, short, full, 'gaze', desc, singleDesc, GAZE_SINGLE_RULE)
  )),
  ...WALK_STEP_SPECS.map(([corner, , , lShort, lFull, desc, sBody], i) => (
    makeSlot(28 + i, `walk_left_${i}`, 6, false, corner, lShort, lFull, 'walk', desc, `朝左${sBody}`, WALK_LEFT_SINGLE_RULE)
  )),
  ...JUMP_ARC_SPECS.map(([key, corner, short, full, desc, singleDesc], i) => (
    makeSlot(36 + i, key, 7, false, corner, short, full, 'jump', desc, singleDesc, JUMP_ARC_SINGLE_RULE)
  )),
];

export const POSE_INDEX_BY_KEY = Object.fromEntries(POSE_SLOTS.map((s) => [s.key, s.index]));

export const PREVIEW_MODES = [
  { id: 'idle', label: '端坐眨眼' }, { id: 'walk', label: '真步态散步' },
  { id: 'run', label: '小跑' }, { id: 'read', label: '趴卧陪伴' },
  { id: 'yarn', label: '玩毛线' }, { id: 'gaze', label: '鼠标跟随' },
  { id: 'jump', label: '跳跃' }, { id: 'hold', label: '拎起晃荡' },
  { id: 'wave', label: '呼噜享受' }, { id: 'sleep', label: '熟睡' },
];

export function normalizeAgentItem(it = {}) {
  const id = String(it.id || '').trim().toLowerCase();
  const name = String(it.name || id).trim() || id;
  const isGuide = String(it.mode || 'mcp').trim().toLowerCase() === 'guide';
  const [connected, pathDrift, managedByMagpie] = [Boolean(it.connected), Boolean(it.pathDrift), Boolean(it.managedByMagpie)];
  const installed = Boolean(it.installed || connected);
  const snippet = String(it.snippet || '').trim();
  const subNote = String(it.detail || '').trim()
    || (!isGuide && pathDrift ? '原程序位置已移动或删除，点右侧按钮更新即可恢复' : (!isGuide && connected ? '已正常联动，无需额外配置' : String(it.configPath || '')));
  let badge = { text: '未检测到', cls: 'is-missing', dot: false };
  if (!isGuide && pathDrift) badge = { text: '位置已变动', cls: 'is-drift', dot: false };
  else if (!isGuide && connected) badge = { text: '已接入', cls: 'is-connected', dot: true };
  else if (!isGuide && managedByMagpie) badge = { text: '由 Magpie 托管', cls: 'is-magpie', dot: false };
  else if (installed) badge = { text: '已安装', cls: 'is-installed', dot: false };
  return { id, name, isGuide, connected, pathDrift, managedByMagpie, installed, snippet, subNote, badge };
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
  const bIdx = Math.max(0, Math.min(BATCH_META.length - 1, Number(batchIndex) || 0));
  const plan = LOCKED_REF_PLANS[bIdx] || LOCKED_REF_PLANS[0];
  const resolveImg = (key) => {
    const found = typeof getFrameByKey === 'function' ? getFrameByKey(key) : null;
    return found ? (found.img || found) : null;
  };
  const out = [];
  for (const [k, label] of plan.primary) {
    const img = resolveImg(k);
    if (img) out.push({ key: k, img, label });
  }
  for (const [k, label] of (plan.altSecond || [])) {
    const img = resolveImg(k);
    if (img) {
      out.push({ key: k, img, label });
      break;
    }
  }
  if (out.length === 0) {
    for (const [k, label] of plan.fallbacks) {
      const img = resolveImg(k);
      if (img) {
        out.push({ key: k, img, label });
        break;
      }
    }
  }
  return plan.cap ? out.slice(0, plan.cap) : out;
}

function normalizePhotoEntryList(photos = [], legacySingle = null, requireImg = false) {
  const rawList = Array.isArray(photos) ? photos : [];
  const out = [];
  for (let i = 0; i < rawList.length && out.length < MAX_REF_PHOTOS; i++) {
    const it = rawList[i];
    if (!it || typeof it !== 'object' || (requireImg && !it.img)) continue;
    out.push({ ...it, tag: VALID_PHOTO_TAGS.has(it.tag) ? it.tag : '', _idx: i });
  }
  if (out.length === 0 && legacySingle && (!requireImg || typeof legacySingle === 'object')) {
    out.push({ img: typeof legacySingle === 'object' ? legacySingle : null, tag: '', _idx: 0 });
  }
  return out;
}

export function selectReferencePhotosForBatch({
  batchIndex = 0, refPhotos = [], userPhotos = [], userPhotoImg = null, hasLockedRef = false, requireImg = false,
} = {}) {
  const bIdx = Math.max(0, Math.min(BATCH_META.length - 1, Number(batchIndex) || 0));
  const source = (Array.isArray(userPhotos) && userPhotos.length > 0) ? userPhotos : refPhotos;
  const list = normalizePhotoEntryList(source, userPhotoImg, requireImg);
  if (list.length === 0) return [];

  if (bIdx === 0 && !hasLockedRef) {
    return [
      ...list.filter((p) => p.tag === 'front'),
      ...list.filter((p) => p.tag === 'closeup'),
      ...list.filter((p) => p.tag === ''),
    ].slice(0, 2);
  }
  if (bIdx === 2 || bIdx === 6) {
    const side = list.find((p) => p.tag === (bIdx === 2 ? 'right' : 'left'));
    if (side) return [side];
    if (hasLockedRef) return [];
    const fb = list.find((p) => p.tag === 'front' || p.tag === 'closeup' || p.tag === '');
    return fb ? [fb] : [];
  }
  if (bIdx === 7) {
    const rightPhoto = list.find((p) => p.tag === 'right');
    if (rightPhoto) return [rightPhoto];
  }
  const closeup = list.find((p) => p.tag === 'closeup');
  if (hasLockedRef) return closeup ? [closeup] : [];
  const fb = closeup || list.find((p) => p.tag === 'front' || p.tag === '');
  return fb ? [fb] : [];
}

const PHOTO_TAG_DESC = { front: '正面真照', closeup: '面部特写真照', right: '右侧真照', left: '左侧真照' };
const PHOTO_SHORT_LABEL = { front: '正面真照（正坐）', closeup: '面部特写', right: '右侧身花纹依据', left: '左侧身花纹依据' };
const PHOTO_RESTORE_TARGET = {
  closeup: '眼色与面部毛色斑块细节',
  right: '身体右侧毛色斑块、耳背、前后腿与尾巴花纹细节',
  left: '身体左侧毛色斑块、耳背、前后腿与尾巴花纹细节',
};

const describePhotoTag = (tag = '') => PHOTO_TAG_DESC[tag] || '猫咪真照';
const describePhotoRestoreTarget = (tag = '') => PHOTO_RESTORE_TARGET[tag] || '毛色斑块、眼色与四爪毛色细节';
export const formatPhotoShortLabel = (tag = '') => PHOTO_SHORT_LABEL[tag] || '猫咪真照';

function buildReferenceLine({
  pickedPhotos = [], isLocked = false, isBatch = false, batchIndex = 0, hasMirrorGuide = false, styleRefCat = null,
} = {}) {
  const dontCopy = '不要照搬附图底色、分栏或顶部文字。';
  const hasPicked = Array.isArray(pickedPhotos) && pickedPhotos.length > 0;
  const firstPhoto = hasPicked ? (pickedPhotos[0] || { tag: '' }) : null;

  if (batchIndex === 6 && hasMirrorGuide) {
    const mirrorClause = isBatch
      ? '按左侧已去色对称姿态轮廓一一对应八格朝左追蝴蝶轻跑（已去色仅留姿态与明黄小蝴蝶）'
      : '按第1栏已去色对称姿态轮廓还原朝左追蝴蝶轻跑姿态（已去色仅留姿态与明黄小蝴蝶）';
    const styleClause = isLocked
      ? (isBatch ? '右上图锁定画风、头身比与正面脸部特征' : '第2栏锁定画风、头身比与正面脸部特征')
      : (isBatch ? '右上图仅参考画风与头身比' : '第2栏仅参考画风与头身比');
    if (firstPhoto) {
      const posWord = isBatch ? '右下图' : '最右图';
      return `参考：${mirrorClause}；${styleClause}；${posWord}${describePhotoTag(firstPhoto.tag)}仅提取${describePhotoRestoreTarget(firstPhoto.tag)}（严禁照搬真照静态站姿，保持2D画风不写实），${dontCopy}`;
    }
    return `参考：${mirrorClause}；${styleClause}，${dontCopy}`;
  }

  if ((batchIndex === 2 || batchIndex === 6) && isLocked) {
    if (firstPhoto) {
      return `参考：左图2D成品严格锁定画风、头身比、圆润脸型与标志特征；右图${describePhotoTag(firstPhoto.tag)}仅提取${describePhotoRestoreTarget(firstPhoto.tag)}（严禁照搬真照静态站姿，保持精绘2D画风），${dontCopy}`;
    }
    return `参考：严格锁定参考图中同一只2D猫咪的画风、头身比、毛色与花纹，${dontCopy}`;
  }

  if (isLocked) {
    if (!firstPhoto) return `参考：严格锁定参考图中同一只2D猫咪的画风、头身比、毛色与花纹，${dontCopy}`;
    return `参考：参考图左侧2D成品锁定画风与头身比，仅参考最右图${describePhotoTag(firstPhoto.tag)}补充对应角度${describePhotoRestoreTarget(firstPhoto.tag)}（保持2D画风不写实），${dontCopy}`;
  }

  const subject = isBatch ? '同一只完整猫咪' : '一只完整猫咪';
  if (!styleRefCat) {
    if (!firstPhoto) {
      return `参考：左栏体型比例素模锁定全身头身比与胖瘦轮廓，右栏无猫画风材质球仅学习线条笔触与上色质感，画${subject}，${dontCopy}`;
    }
    const antiTemplate = '严格按照片逐部位还原头部、躯干与四肢的真实不对称毛色分布，不自行补全对称花纹或多余斑点';
    const closeupRule = '精准还原眼色与面部毛色斑块细节，不自行补全对称花纹或多余斑点';
    if (pickedPhotos.length >= 2) {
      const [mid, right] = pickedPhotos;
      const detail = (mid?.tag === 'closeup' && right?.tag === 'closeup') ? closeupRule : antiTemplate;
      return `参考：左栏上方体型比例素模锁定全身头身比、下方无猫画风材质球仅学习线条笔触与上色质感；综合中栏${describePhotoTag(mid?.tag)}与右栏${describePhotoTag(right?.tag)}，${detail}，${dontCopy}`;
    }
    const detail = firstPhoto.tag === 'closeup' ? closeupRule : antiTemplate;
    return `参考：左栏上方体型比例素模锁定全身头身比、下方无猫画风材质球仅学习线条笔触与上色质感；参考右栏${describePhotoTag(firstPhoto.tag)}，${detail}，${dontCopy}`;
  }

  if (!firstPhoto) {
    return `参考：仅参考附图中已生成小猫的画风、线条质感与头身比（勿照搬其毛色花纹），画${subject}，${dontCopy}`;
  }
  if (pickedPhotos.length >= 2) {
    const [mid, right] = pickedPhotos;
    const detail = (mid?.tag === 'closeup' && right?.tag === 'closeup')
      ? '眼色与面部毛色斑块细节'
      : '全身正面花纹、面部毛色斑块、眼色与四爪毛色细节';
    return `参考：左图仅参考画风与头身比（勿照搬左图毛色），综合中图${describePhotoTag(mid?.tag)}与右图${describePhotoTag(right?.tag)}还原猫咪${detail}，${dontCopy}`;
  }
  return `参考：左图仅参考画风与头身比（勿照搬左图毛色），严格按右图${describePhotoTag(firstPhoto.tag)}还原猫咪${describePhotoRestoreTarget(firstPhoto.tag)}，${dontCopy}`;
}

export function cleanTraitText(traits = '', maxLen = 60) {
  return String(traits || '').replace(/[【】「」①②③④！!]/g, ' ').trim().replace(/\s+/g, '，').slice(0, maxLen);
}

const formatTraitLine = (traits = '') => {
  const clean = cleanTraitText(traits, 60);
  return clean ? `特征：${clean}（按此保留真实不对称斑块与眼色，勿画成对称通用猫）。` : '';
};

const ensurePeriod = (text = '') => {
  const s = String(text || '').replace(/[！!]/g, '。').trim();
  return !s ? '' : (/。$/.test(s) ? s : `${s}。`);
};

const SINGLE_CANVAS_LINE = '画幅：1:1正方形单只猫咪居中全身图，纯平品红背景（#FF00FF），整图四周及四个边角留足宽阔纯色安全边距、猫咪远离画布边缘与四角不裁切，无边框、无文字、无多余道具。';

export function buildBatchPrompt({
  batchIndex = 0, proportionId = DEFAULT_PROPORTION_ID, styleId = 'cartoon', customStyle = '',
  styleRefCat = null, traits = '', hasPhoto = false, hasLockedRef = false,
  hasMirrorGuide = false, isEditingLocked = false, refPhotos = [],
} = {}) {
  const bIdx = Math.max(0, Math.min(BATCH_META.length - 1, Number(batchIndex) || 0));
  const meta = BATCH_META[bIdx] || BATCH_META[0];
  const isLocked = Boolean(hasLockedRef && (bIdx > 0 || isEditingLocked));
  const pickedPhotos = selectReferencePhotosForBatch({
    batchIndex: bIdx, refPhotos, userPhotoImg: (!refPhotos?.length && hasPhoto) ? true : null,
    hasLockedRef: isLocked, requireImg: false,
  });
  const slots = POSE_SLOTS.filter((p) => p.batch === bIdx);
  const isEightGrid = (meta.cols || 2) * (meta.rows || 2) >= 8 || slots.length >= 8;
  const canvasLine = isEightGrid
    ? '画幅：16:9横幅4列×2行均匀八格2D逐帧精灵表（上排1~4为第1~4帧，下排1~4为第5~8帧；每格1只独立完整小猫和1只明黄小蝴蝶），纯平品红背景（#FF00FF），整图四周及四个边角留足宽阔纯色安全边距、猫咪远离画布边缘与四角，格间留宽阔空白互不接触，严禁分割线、网格框、边框、编号或文字。'
    : '画幅：1:1正方形2×2均匀四格（每格1只独立完整小猫），纯平品红背景（#FF00FF），整图四周及四个边角留足宽阔纯色安全边距、猫咪远离画布边缘与四角，格间留宽阔空白互不接触，无分割线、无边框、无文字。';
  return [
    canvasLine,
    buildReferenceLine({ pickedPhotos, isLocked, isBatch: true, batchIndex: bIdx, hasMirrorGuide, styleRefCat }),
    buildStyleLine(styleId, customStyle, styleRefCat),
    buildProportionLine(proportionId, { isLocked, styleRefCat }),
    formatTraitLine(traits),
    `动作（${meta.actionHead || meta.subtitle}）：`,
    ...slots.map((c) => `${c.corner}：${c.desc}`),
    meta.promptRule ? `规则：${ensurePeriod(meta.promptRule)}` : '',
  ].filter(Boolean).join('\n');
}

export function buildSinglePosePrompt({
  proportionId = DEFAULT_PROPORTION_ID, styleId = 'cartoon', customStyle = '',
  styleRefCat = null, traits = '', hasPhoto = false, refPhotos = [],
} = {}) {
  const pickedPhotos = selectReferencePhotosForBatch({
    batchIndex: 0, refPhotos, userPhotoImg: (!refPhotos?.length && hasPhoto) ? true : null,
    hasLockedRef: false, requireImg: false,
  });
  return [
    SINGLE_CANVAS_LINE,
    buildReferenceLine({ pickedPhotos, isLocked: false, isBatch: false, styleRefCat }),
    buildStyleLine(styleId, customStyle, styleRefCat),
    buildProportionLine(proportionId, { isLocked: false, styleRefCat }),
    formatTraitLine(traits),
    '动作：正面乖巧端坐，双眼明亮温柔平视前方，双耳四爪尾巴完整露出。',
    '规则：画面仅画单只猫咪，不画坐垫、爱心或地板。',
  ].filter(Boolean).join('\n');
}

export function buildSingleCellPrompt({
  cellIndex = 0, proportionId = DEFAULT_PROPORTION_ID, styleId = 'cartoon', customStyle = '',
  styleRefCat = null, traits = '', hasPhoto = false, hasLockedRef = null,
  hasMirrorGuide = false, isEditingLocked = false, refPhotos = [],
} = {}) {
  const slot = POSE_SLOTS[Math.max(0, Math.min(POSE_SLOTS.length - 1, Number(cellIndex) || 0))] || POSE_SLOTS[0];
  const isLocked = (hasLockedRef === null || hasLockedRef === undefined)
    ? Boolean(slot.batch > 0 || isEditingLocked)
    : Boolean(hasLockedRef);
  const pickedPhotos = selectReferencePhotosForBatch({
    batchIndex: slot.batch, cellKey: slot.key, refPhotos,
    userPhotoImg: (!refPhotos?.length && hasPhoto) ? true : null,
    hasLockedRef: isLocked, requireImg: false,
  });
  return [
    SINGLE_CANVAS_LINE,
    buildReferenceLine({ pickedPhotos, isLocked, isBatch: false, batchIndex: slot.batch, hasMirrorGuide, styleRefCat }),
    buildStyleLine(styleId, customStyle, styleRefCat),
    buildProportionLine(proportionId, { isLocked, styleRefCat }),
    formatTraitLine(traits),
    `动作：${ensurePeriod(slot.singleDesc)}`,
    slot.singleRule ? `规则：${ensurePeriod(slot.singleRule)}` : '',
  ].filter(Boolean).join('\n');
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
  if (!s) return '';
  return /^(data:image\/|https?:\/\/|\/)/.test(s) ? s : `data:${mime};base64,${s}`;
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
  if (String(file.type || '').trim().toLowerCase().startsWith('image/')) return true;
  return SUPPORTED_IMAGE_EXT_RE.test(String(file.name || '').trim());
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
  return mime ? ['data:', mime, ';base64,', b64].join('') : s;
}

function isBackendNativeRasterDataUrl(raw) {
  const s = String(raw || '');
  const comma = s.indexOf(',');
  if (comma < 0) return false;
  const [header, b64] = [s.slice(0, comma).toLowerCase(), s.slice(comma + 1)];
  if (header.includes('image/png')) return b64.startsWith('iVBORw0KGgo');
  if (header.includes('image/jpeg') || header.includes('image/jpg')) return b64.startsWith('/9j/');
  if (header.includes('image/webp')) return b64.startsWith('UklGR');
  if (header.includes('image/gif')) return b64.startsWith('R0lGOD');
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
      const small = size >= 0 && size < 1_800_000;
      if (small && (mime === 'image/gif' || raw.slice(0, 15).toLowerCase() === 'data:image/gif;')) return resolve(raw);
      if (small && (mime === 'image/png' || (!mime && /\.png$/i.test(name))) && (!name || /\.png$/i.test(name)) && raw.startsWith('data:image/png') && raw.includes('iVBORw0KGgo')) {
        return resolve(raw);
      }
      if (typeof document === 'undefined' || typeof Image === 'undefined') return resolve(raw);
      try {
        const img = await loadImage(raw);
        const [iw, ih] = [Math.max(1, Number(img.naturalWidth || img.width || 1)), Math.max(1, Number(img.naturalHeight || img.height || 1))];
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
        if (x < minX) minX = x;
        if (x > maxX) maxX = x;
        if (y < minY) minY = y;
        if (y > maxY) maxY = y;
      }
    }
  }
  if (maxX < minX) return { empty: true, sx: 0, sy: 0, sw: w, sh: h };
  return {
    empty: false,
    sx: Math.max(0, Math.floor(minX / sc)),
    sy: Math.max(0, Math.floor(minY / sc)),
    sw: Math.min(w, Math.ceil((maxX - minX + 1) / sc)),
    sh: Math.min(h, Math.ceil((maxY - minY + 1) / sc)),
  };
}

function drawContain(ctx, img, x, y, w, h, pad = 18) {
  if (!img) return;
  const [iw, ih] = [img.naturalWidth || img.width || 1, img.naturalHeight || img.height || 1];
  const sc = Math.min(Math.max(1, w - pad * 2) / iw, Math.max(1, h - pad * 2) / ih);
  const [dw, dh] = [iw * sc, ih * sc];
  ctx.drawImage(img, x + (w - dw) / 2, y + (h - dh) / 2, dw, dh);
}

function drawFallbackProportionMannequin(ctx, proportionId, x, y, w, h) {
  const cx = x + w / 2;
  const baseBottom = y + h - 26;
  const totalH = Math.min(h - 52, 290);
  const headRatio = proportionId === 'chibi' ? 0.255 : (proportionId === 'natural' ? 0.175 : 0.215);
  const bodyRatio = (proportionId === 'chibi' || proportionId === 'natural') ? 0.235 : 0.275;
  const [headR, bodyR] = [totalH * headRatio, totalH * bodyRatio];
  ctx.save();
  ctx.fillStyle = '#E6DFD5';
  ctx.beginPath();
  ctx.arc(cx, baseBottom - totalH + headR + 22, headR, 0, Math.PI * 2);
  ctx.fill();
  ctx.beginPath();
  ctx.arc(cx, baseBottom - bodyR, bodyR, 0, Math.PI * 2);
  ctx.fill();
  ctx.restore();
}

const REF_CANVAS_BG = '#D8D6D0';
const REF_LABEL_COLOR = '#2C2B28';
const REF_FONT = '600 15px -apple-system, BlinkMacSystemFont, "PingFang SC", "Microsoft YaHei", sans-serif';

function initRefCanvas(cv, width, height) {
  [cv.width, cv.height] = [width, height];
  const ctx = cv.getContext('2d');
  ctx.imageSmoothingEnabled = true;
  ctx.imageSmoothingQuality = 'high';
  ctx.fillStyle = REF_CANVAS_BG;
  ctx.fillRect(0, 0, width, height);
  return ctx;
}

// 将已生成的右跑追蝶透明帧水平镜像并剥离右侧毛色（最大连通域平涂暖灰 + 独立明黄小蝴蝶 + 结构线）
function drawMirroredContourGuideCell(ctx, srcImg, x, y, w, h) {
  if (!srcImg || typeof document === 'undefined') return false;
  const [sw, sh] = [240, 240];
  const tmp = document.createElement('canvas');
  [tmp.width, tmp.height] = [sw, sh];
  const tctx = tmp.getContext('2d', { willReadFrequently: true });
  if (!tctx || typeof tctx.getImageData !== 'function' || typeof tctx.createImageData !== 'function') return false;

  const [iw, ih] = [srcImg.naturalWidth || srcImg.width || 1, srcImg.naturalHeight || srcImg.height || 1];
  const sc = Math.min((sw - 20) / iw, (sh - 20) / ih);
  const [dw, dh] = [iw * sc, ih * sc];
  tctx.save();
  tctx.translate(sw, 0);
  tctx.scale(-1, 1);
  tctx.drawImage(srcImg, (sw - dw) / 2, (sh - dh) / 2, dw, dh);
  tctx.restore();

  const d = tctx.getImageData(0, 0, sw, sh)?.data;
  if (!d || d.length < sw * sh * 4) return false;

  const total = sw * sh;
  const compId = new Int32Array(total);
  const queue = new Int32Array(total);
  let [curComp, mainComp, mainSize] = [0, 0, 0];
  for (let i = 0; i < total; i++) {
    if (compId[i] !== 0 || d[i * 4 + 3] < 32) continue;
    curComp++;
    let [head, tail] = [0, 0];
    queue[tail++] = i;
    compId[i] = curComp;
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
  const lumaAt = (px, py) => {
    const i = (py * sw + px) * 4;
    return 0.299 * d[i] + 0.587 * d[i + 1] + 0.114 * d[i + 2];
  };

  for (let py = 1; py < sh - 1; py++) {
    for (let px = 1; px < sw - 1; px++) {
      const pIdx = py * sw + px;
      const idx = pIdx * 4;
      if (d[idx + 3] < 32) continue;
      const [r, g, b] = [d[idx], d[idx + 1], d[idx + 2]];
      let nearTransparent = false;
      for (let oy = -2; oy <= 2 && !nearTransparent; oy++) {
        for (let ox = -2; ox <= 2; ox++) {
          if (ox * ox + oy * oy > 5) continue;
          const [nx, ny] = [px + ox, py + oy];
          if (nx < 0 || nx >= sw || ny < 0 || ny >= sh || d[(ny * sw + nx) * 4 + 3] < 32) {
            nearTransparent = true;
            break;
          }
        }
      }
      if (nearTransparent) {
        o.set([68, 64, 59, 255], idx);
        continue;
      }
      if (compId[pIdx] !== mainComp && r > 165 && g > 130 && b < 120 && (r - b) > 55) {
        o.set([255, 216, 59, 255], idx);
        continue;
      }
      const lum = lumaAt(px, py);
      let maxNbLum = lum;
      for (let oy = -2; oy <= 2; oy += 2) {
        for (let ox = -2; ox <= 2; ox += 2) {
          if (d[((py + oy) * sw + (px + ox)) * 4 + 3] > 60) {
            maxNbLum = Math.max(maxNbLum, lumaAt(px + ox, py + oy));
          }
        }
      }
      o.set(lum < 80 && (maxNbLum - lum) > 68 ? [76, 71, 66, 255] : [223, 220, 212, 255], idx);
    }
  }
  tctx.putImageData(out, 0, 0);
  ctx.drawImage(tmp, x, y, w, h);
  return true;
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
  ctx.fillStyle = REF_LABEL_COLOR;
  ctx.font = REF_FONT;
  ctx.fillText(isEight ? '左跑八格姿态轮廓（已去色仅留对称姿态）' : '左跑四格姿态轮廓（已去色仅留对称姿态）', 28, 32);

  const [rightX, rightW] = [gridW + 56, cv.width - (gridW + 56) - 24];
  ctx.fillText(styleCol.label, rightX, 32);
  if (photoCol?.img) {
    if (styleCol.img) drawContain(ctx, styleCol.img, rightX - 4, 46, rightW, 212, 14);
    ctx.fillStyle = REF_LABEL_COLOR;
    ctx.fillText(photoCol.label, rightX, 286);
    drawContain(ctx, photoCol.img, rightX - 4, 298, rightW, 212, 12);
  } else if (styleCol.img) {
    drawContain(ctx, styleCol.img, rightX - 4, 68, rightW, 400, 18);
  }
  return cv.toDataURL('image/png');
}

const REF_COL_LAYOUTS = [
  [440, 24, 392, 392, 4],
  [860, 28, 390, 414, 10],
  [1280, 28, 392, 416, 10],
  [1680, 24, 396, 412, 10],
];

function renderReferenceColumns(cv, cols) {
  const [width, startX, colW, stepX, labelOffsetX] = REF_COL_LAYOUTS[Math.min(3, Math.max(0, cols.length - 1))];
  const ctx = initRefCanvas(cv, width, 440);
  cols.slice(0, 4).forEach((col, idx) => {
    const bx = startX + idx * stepX;
    ctx.fillStyle = REF_LABEL_COLOR;
    ctx.font = REF_FONT;
    ctx.fillText(col.label, bx + labelOffsetX, 34);
    if (col.mirrorImg) {
      ctx.fillStyle = '#EAE8E2';
      ctx.fillRect(bx + 16, 62, colW - 32, 340);
      drawMirroredContourGuideCell(ctx, col.mirrorImg, bx + 16, 62, colW - 32, 340);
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
  const [leftW, photoW, gap, padX] = [340, 600, 24, 28];
  const ctx = initRefCanvas(cv, padX * 2 + leftW + photos.length * (gap + photoW), 640);

  ctx.fillStyle = REF_LABEL_COLOR;
  ctx.font = REF_FONT;
  ctx.fillText(propCol.label, padX + 8, 34);
  if (propCol.img) drawContain(ctx, propCol.img, padX, 46, leftW, 258, 12);
  else if (propCol.fallbackProportionId) drawFallbackProportionMannequin(ctx, propCol.fallbackProportionId, padX, 46, leftW, 258);

  ctx.fillStyle = REF_LABEL_COLOR;
  ctx.fillText(swatchCol.label, padX + 8, 342);
  if (swatchCol.img) drawContain(ctx, swatchCol.img, padX, 354, leftW, 258, 18);

  photos.forEach((pCol, idx) => {
    const px = padX + leftW + gap + idx * (photoW + gap);
    ctx.fillStyle = REF_LABEL_COLOR;
    ctx.fillText(pCol.label, px + 8, 34);
    if (pCol.img) drawContain(ctx, pCol.img, px, 48, photoW, 566, 12);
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
  const cv = document.createElement('canvas');

  const validMirrors = batchIndex === 6 && Array.isArray(mirrorGuideFrames) ? mirrorGuideFrames.filter(Boolean) : [];
  if (batchIndex === 6 && validMirrors.length >= 1) {
    const styleCol = hasLocked
      ? { img: normLocked[0].img, label: normLocked[0].label }
      : { img: !styleRefCat ? (swatchImg || demoImg) : demoImg, label: !styleRefCat ? '画风材质参考' : '画风与比例示范' };
    const supp = pickedPhotos[0] || null;
    const photoCol = supp ? { img: supp.img, label: formatPhotoShortLabel(supp.tag) } : null;
    const cellMatch = String(cellKey || '').match(/^walk_left_([0-7])$/);
    if (cellMatch) {
      const mirrorImg = mirrorGuideFrames[Number(cellMatch[1])] || null;
      if (mirrorImg) {
        const cols = [{ label: '左跑单格姿态轮廓（已去色）', mirrorImg }, { ...styleCol, pad: 20 }];
        if (photoCol) cols.push({ ...photoCol, pad: 14 });
        return renderReferenceColumns(cv, cols);
      }
    } else if (validMirrors.length >= 4) {
      return renderMirroredWalkLeftReferenceComposite(cv, { styleCol, photoCol, mirrorGuideFrames });
    }
  }

  if (hasLocked) {
    const cols = normLocked.slice(0, 2).map((f) => ({ img: f.img, label: f.label, pad: 20 }));
    if (pickedPhotos[0]) cols.push({ img: pickedPhotos[0].img, label: formatPhotoShortLabel(pickedPhotos[0].tag), pad: 14 });
    return renderReferenceColumns(cv, cols);
  }

  const photoCols = pickedPhotos.slice(0, 2).map((ph) => ({ img: ph.img, label: formatPhotoShortLabel(ph.tag), pad: 14 }));
  if (!styleRefCat) {
    const propCol = { img: proportionImg || null, fallbackProportionId: getProportionPreset(proportionId).id, label: '体型比例素模', pad: 20 };
    const swatchCol = { img: swatchImg || demoImg, label: '画风材质参考', pad: 20 };
    return photoCols.length > 0
      ? renderStackedSplitReference(cv, { propCol, swatchCol, photoCols })
      : renderReferenceColumns(cv, [propCol, swatchCol]);
  }
  return renderReferenceColumns(cv, [{ img: demoImg, label: '画风与比例示范', pad: 20 }, ...photoCols]);
}

export async function copyTextSafe(text) {
  const content = String(text || '');
  if (!content) return false;
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(content);
      return true;
    }
  } catch { /* fallback */ }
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

export function sampleDominantCatColor(imgEl, fallback = '#5A6B5C') {
  try {
    const sz = 28;
    const cv = document.createElement('canvas');
    [cv.width, cv.height] = [sz, sz];
    const ctx = cv.getContext('2d', { willReadFrequently: true });
    ctx.drawImage(imgEl, 0, 0, sz, sz);
    const { data } = ctx.getImageData(0, 0, sz, sz);
    let [rS, gS, bS, wS] = [0, 0, 0, 0];
    for (let y = 5; y < sz - 5; y++) {
      for (let x = 5; x < sz - 5; x++) {
        const i = (y * sz + x) * 4;
        const [r, g, b, a] = [data[i], data[i + 1], data[i + 2], data[i + 3]];
        if (a < 120 || (g > 205 && r < 95 && b < 95) || (r > 200 && b > 200 && g < 95) || (r > 242 && g > 242 && b > 242)) continue;
        const w = 1.4 - (Math.hypot(x - sz / 2, y - sz / 2) / sz);
        rS += r * w;
        gS += g * w;
        bS += b * w;
        wS += w;
      }
    }
    if (wS <= 0.1) return fallback;
    const hex = (n) => Math.max(24, Math.min(220, Math.round(n))).toString(16).padStart(2, '0');
    return `#${hex(rS / wS)}${hex(gS / wS)}${hex(bS / wS)}`;
  } catch {
    return fallback;
  }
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
  if (/timeout|timed out|aborted/i.test(msg)) return '等待响应超时，请稍后重试';
  return '操作暂未完成，请稍后重试';
}
