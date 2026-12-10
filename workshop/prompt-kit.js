// MeowPet 2.0 猫咪工坊：核心 3 批 + 5 项扩展动作规格（32 格）、11 套高区分度内置画风示范、多真照按批无框拼合、短行分层高权重提示词与图像工具

export const MAX_REF_PHOTOS = 4;

export const PHOTO_TAG_OPTIONS = [
  { id: 'front', label: '正面', short: '正' },
  { id: 'closeup', label: '特写', short: '特' },
  { id: 'right', label: '右侧', short: '右' },
  { id: 'left', label: '左侧', short: '左' },
];

const VALID_PHOTO_TAGS = new Set(PHOTO_TAG_OPTIONS.map((t) => t.id));

export const STYLE_PRESETS = [
  {
    id: 'cartoon',
    label: 'Q萌卡通',
    tag: '清爽百搭',
    desc: '线条干净、色块清爽柔和，最百搭耐看',
    demoUrl: '/workshop/style-demos/cartoon.png',
    shortStyle: 'Q萌圆润2D扁平卡通角色立绘，均匀深色细线清晰闭合勾边，内部实色平涂',
  },
  {
    id: 'watercolor',
    label: '暖系水彩',
    tag: '童话绘本',
    desc: '圆润大头配通透淡彩水痕，轻盈治愈不写实',
    demoUrl: '/workshop/style-demos/watercolor.png',
    shortStyle: '轻盈治愈2D童话绘本水彩角色立绘，圆润大头绘本比例，柔和通透水彩淡晕仅限身体内部，细暖棕实心外轮廓清晰闭合，不写实、不晕染出界',
  },
  {
    id: 'felt',
    label: '软萌毛毡',
    tag: '手工绒感',
    desc: '无黑线手工羊毛毡玩偶质感，软糯暖呼呼',
    demoUrl: '/workshop/style-demos/felt.png',
    shortStyle: '无黑线2D平面手工羊毛毡角色立绘（非微距摄影），柔和短绒质感仅在身体内部，外轮廓利落平整实心闭合，无散落飞毛',
  },
  {
    id: 'pixel',
    label: '复古像素',
    tag: '掌机颗粒',
    desc: '16位经典掌机像素精灵，颗粒清晰超有辨识度',
    demoUrl: '/workshop/style-demos/pixel.png',
    shortStyle: '精致16位2D复古像素游戏精灵图，深色1像素清晰闭合外轮廓，像素颗粒统一，无抗锯齿模糊',
  },
  {
    id: 'realistic',
    label: '写实手绘',
    tag: '逼真毛发',
    desc: '真实猫咪比例与细腻手绘绒毛，高度还原自家猫',
    demoUrl: '/workshop/style-demos/realistic.png',
    shortStyle: '细腻写实2D手绘宠物肖像角色立绘，真实自然猫咪头身比例与柔和细腻毛发笔触，无黑色卡通粗描边，外边缘干净利落无杂毛与白边',
  },
  {
    id: 'anime',
    label: '日系动画',
    tag: '赛璐璐光',
    desc: '日系动画电影明暗二分与宝石眼，灵动有神',
    demoUrl: '/workshop/style-demos/anime.png',
    shortStyle: '日系动画电影2D赛璐璐角色立绘，干净利落细线闭合勾边，硬边明暗二分光影与通透宝石质感大眼，色块清澈利落',
  },
  {
    id: 'crayon',
    label: '童趣蜡笔',
    tag: '油画棒感',
    desc: '厚实温暖的油画棒与蜡笔颗粒笔触，童趣可爱',
    demoUrl: '/workshop/style-demos/crayon.png',
    shortStyle: '温暖童趣2D油画棒蜡笔绘本角色立绘，手绘蜡笔颗粒质感仅限身体内部，柔和深棕闭合外轮廓，无散落粉尘',
  },
  {
    id: 'papercut',
    label: '剪纸拼贴',
    tag: '手工卡纸',
    desc: '多层哑光手工卡纸剪裁叠拼，立体层次分明',
    demoUrl: '/workshop/style-demos/papercut.png',
    shortStyle: '2D现代绘本多层手工卡纸剪纸拼贴角色立绘，无黑色卡通描边，哑光纸纹与内部层叠微影，利落手剪实心外边缘',
  },
  {
    id: 'ink',
    label: '国风水墨',
    tag: '工笔淡墨',
    desc: '毛笔浓淡墨线配温润淡彩，东方清雅气韵',
    demoUrl: '/workshop/style-demos/ink.png',
    shortStyle: '东方国风工笔淡彩水墨2D角色立绘，富有粗细韵律的毛笔墨线闭合勾边，内部柔和松烟淡墨与暖赭色晕染，无墨点飞溅出界',
  },
  {
    id: 'clay',
    label: '软陶黏土',
    tag: '手作手办',
    desc: '哑光手工软陶捏塑微缩手办，圆润Q弹好捏',
    demoUrl: '/workshop/style-demos/clay.png',
    shortStyle: '哑光手工软陶黏土微缩手办角色立绘，圆润捏塑块面与温润玻璃眼珠，无卡通黑描边与塑料反光，外轮廓利落平整闭合',
  },
  {
    id: 'doodle',
    label: '手账简笔',
    tag: '钢笔彩签',
    desc: '暖纸底配钢笔简笔与马克笔轻涂，随性清新',
    demoUrl: '/workshop/style-demos/doodle.png',
    shortStyle: '日系手账钢笔与马克笔2D简笔角色立绘，极简圆润手绘暖棕细钢笔闭合轮廓，内部为柔和暖米纸底配平涂马克笔色块，无杂乱排线与写实厚涂',
  },
  {
    id: 'custom',
    label: '自定义词',
    tag: '自由填写',
    desc: '输入任意画风词（如厚涂油画、针织毛线），要白边可直接写明',
    demoUrl: '/workshop/style-demos/cartoon.png',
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
    return '严格沿用参考图左侧已生成小猫的画风、线条粗细、上色质感与头身比例，仅学习其画风与比例，勿照搬左侧小猫的毛色花纹';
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

const YARN_BATCH_RULE = '毛线球直径不超猫头1/3、整洁圆球无散落长线头，尾巴不碰右边界，无地板。';
const YARN_SINGLE_RULE = '猫咪后半身与尾巴原地坐稳不碰右边界；柠檬黄小毛线球小巧圆润（直径不超过猫头1/3、无散落长线头），无地板。';

const WALK_RIGHT_SINGLE_RULE = '纯正侧面朝右完整露出四条腿，背部平直、尾巴保持自然水平高度，全身居中不裁切，无速度线或地板。';
const WALK_LEFT_SINGLE_RULE = '纯正侧面朝左完整露出四条腿并还原身体左侧花纹，背部平直、尾巴保持自然水平高度，全身居中不裁切，无速度线或地板。';
const JUMP_FULL_SINGLE_RULE = '保持正面微侧偏右约15°~20°，全身居中四周留足边距不裁切，无速度线或地板。';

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
    promptRule: '左下悬空格画面仅画单只小猫，不出现手部或任何悬吊外物；不画爱心、速度线或地板。',
  },
  {
    index: 2, id: 'core-3', isCore: true, shortTitle: '第 3 批', subtitle: '走路步态', title: '第 3 批 · 走路步态',
    keys: ['walk_right_0', 'walk_right_1', 'walk_right_2', 'walk_right_3'],
    guideLocked: '已用已有成品锁定花纹 → 下载角色锁定图并复制步态指令 → 贴回四格图',
    guideUnlocked: '建议先完成第 1 批锁定花纹，或直接下载参考图生图 → 贴回四格图',
    subnote: '默认向右走 4 格完整迈步，左走自动镜像；三花等不对称花纹可点下方「独立左走」补画',
    actionHead: '四格纯正侧面朝右、四腿交替走路，体型与背高一致',
    promptRule: '每格清晰四条腿，尾巴全程保持相近水平高度自然轻摆，完整居中不裁切，无速度线或地板。',
  },
  {
    index: 3, id: 'ext-yarn', isCore: false, shortTitle: '玩毛线', subtitle: '原地拨球 4 格', shortPill: '玩毛线', title: '玩毛线 · 原地拨球 4 格',
    keys: ['yarn_0', 'yarn_1', 'yarn_2', 'yarn_3'],
    guideLocked: '下载角色锁定图并复制玩毛线指令 → 生图后贴回四格图',
    guideUnlocked: '建议先完成第 1 批锁定花纹，再按需补画「玩毛线」4 格 → 贴回四格图',
    subnote: '后半身原地锁定，仅左前爪与左前方柠檬黄小毛线球做微幅弹性 4 帧闭环',
    actionHead: '四格均坐定格内偏右朝左、后半身不动，左前方紧贴一颗柠檬黄小毛线球',
    promptRule: YARN_BATCH_RULE,
  },
  {
    index: 4, id: 'ext-gaze-4', isCore: false, shortTitle: '跟鼠标 4 向', subtitle: '上下左右转头', shortPill: '跟鼠标 4 向', title: '跟鼠标 4 向 · 上下左右转头',
    keys: ['gaze_up', 'gaze_right', 'gaze_down', 'gaze_left'],
    guideLocked: '下载角色锁定图并复制「跟鼠标 4 向」指令 → 生图后贴回四格图',
    guideUnlocked: '建议先完成第 1 批锁定花纹，再按需补画「跟鼠标 4 向」→ 贴回四格图',
    subnote: '45° 大角度转头拉开区分度，眼神与小脑袋随鼠标上、右、下、左实时转动',
    actionHead: '四格正面端坐身躯不动，仅头部大转角转向，左右以看图人画面为准',
    promptRule: GAZE_BATCH_RULE,
  },
  {
    index: 5, id: 'ext-gaze-8', isCore: false, shortTitle: '跟鼠标 8 向', subtitle: '四角斜向转头', shortPill: '跟鼠标 8 向', title: '跟鼠标 8 向 · 四角斜向转头',
    keys: ['gaze_ur', 'gaze_dr', 'gaze_dl', 'gaze_ul'],
    guideLocked: '下载角色锁定图并复制「跟鼠标 8 向」斜角指令 → 生图后贴回四格图',
    guideUnlocked: '建议先完成第 1 批与「跟鼠标 4 向」，再补画斜向 4 格升级完整 8 向跟随',
    subnote: '配合「跟鼠标 4 向」解锁完整 8 方向 45° 大转角丝滑视线跟随',
    actionHead: '四格正面端坐身躯不动，仅头部向四角大转角斜转，左右以看图人画面为准',
    promptRule: GAZE_BATCH_RULE,
  },
  {
    index: 6, id: 'ext-walk-left', isCore: false, shortTitle: '独立左走', subtitle: '左侧花纹步态', shortPill: '独立左走', title: '独立左走 · 左侧花纹步态',
    keys: ['walk_left_0', 'walk_left_1', 'walk_left_2', 'walk_left_3'],
    guideLocked: '下载角色锁定图并复制「独立左走」步态指令 → 生图后贴回四格图',
    guideUnlocked: '建议先完成第 1 批锁定花纹，再按需补画「独立左走」4 格 → 贴回四格图',
    subnote: '专为三花、玳瑁、阴阳脸等左右不对称花纹猫咪还原真实左侧迈步',
    actionHead: '四格纯正侧面朝左、还原左侧花纹四腿交替走路，体型与背高一致',
    promptRule: '每格清晰四条腿，尾巴全程保持相近水平高度自然轻摆，完整居中不裁切，无速度线或地板。',
  },
  {
    index: 7, id: 'ext-jump-full', isCore: false, shortTitle: '完整跳跃', subtitle: '蓄力小跳飞跃落地', shortPill: '完整跳跃', title: '完整跳跃 · 蓄力小跳飞跃落地',
    keys: ['jump_crouch', 'jump_hop', 'jump_leap', 'jump_land'],
    guideLocked: '下载角色锁定图并复制「完整跳跃」指令 → 生图后贴回四格图',
    guideUnlocked: '建议先完成第 1 批锁定花纹，再按需补画「完整跳跃」4 格 → 贴回四格图',
    subnote: '补齐蓄力下蹲、闲暇小跳轻蹦、舒展高弧飞跃与四爪稳健收势完整 4 段动态',
    actionHead: '四格正面略偏右微侧、同体型，呈现起跳到落地四阶段',
    promptRule: '四周留足边距不裁切双耳四爪与尾巴，无速度线或地板。',
  },
];

const WAVE_POSE_DESC = '正面端坐稳当，抬一前爪至脸颊旁轻弯挥手（爪不过头顶），双眼弯成温柔笑眼';
const JUMP_POSE_DESC = '正面微侧15°轻盈腾空跃起，前爪微举、后爪自然微收';
const HOLD_POSE_DESC = '自然失重悬空垂挂，身体舒展克制不拉细长，双耳微后收，前爪微垂胸前、后爪与尾巴轻弯垂收';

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
    index: 1, key: 'idle_blink', batch: 0, isCore: true, corner: '右上', short: '眨眼', full: '温柔眨眼',
    desc: '正面端坐，闭眼微笑',
    singleDesc: '正面乖巧端坐，双眼轻闭呈温柔弯月微笑',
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
    index: 4, key: 'wave', batch: 1, isCore: true, corner: '左上', short: '招手', full: '举爪招手',
    desc: WAVE_POSE_DESC,
    singleDesc: WAVE_POSE_DESC,
    singleRule: '身躯端正坐稳不歪斜，挥手前爪不过头顶，双耳四爪尾巴完整，不画爱心或地板。',
    mode: 'wave',
  },
  {
    index: 5, key: 'jump', batch: 1, isCore: true, corner: '右上', short: '跃起', full: '腾空跃起',
    desc: JUMP_POSE_DESC,
    singleDesc: JUMP_POSE_DESC,
    singleRule: '全身腾空居中且四周留足边距不裁切，不画速度线、阴影或地板。',
    mode: 'jump',
  },
  {
    index: 6, key: 'hold', batch: 1, isCore: true, corner: '左下', short: '拎起', full: '悬空拎起',
    desc: HOLD_POSE_DESC,
    singleDesc: HOLD_POSE_DESC,
    singleRule: `${HOLD_NO_HAND_RULE}，四周留足边距不贴边，不画地板。`,
    mode: 'hold',
  },
  {
    index: 7, key: 'tilt', batch: 1, isCore: true, corner: '右下', short: '歪头', full: '好奇歪头',
    desc: '正面端坐明显歪头，双耳一高一低好奇平视',
    singleDesc: '正面端坐，小脑袋明显歪向一侧使双耳一高一低，圆眼好奇灵动平视',
    singleRule: '保持正面端坐稳当，头部侧歪角度明显，双耳四爪尾巴完整，不画问号或地板。',
    mode: 'idle',
  },
  // 核心第 3 批：走路步态（默认向右 4 帧循环）
  {
    index: 8, key: 'walk_right_0', batch: 2, isCore: true, corner: '左上', short: '迈步1', full: '迈步1右爪伸',
    desc: '大步张开，靠镜头前腿前伸、里侧前腿后推',
    singleDesc: '纯正侧面朝右大步前后张开，靠镜头右侧前腿前伸、里侧左前腿后推，后腿前后交错分跨',
    singleRule: WALK_RIGHT_SINGLE_RULE,
    mode: 'walk',
  },
  {
    index: 9, key: 'walk_right_1', batch: 2, isCore: true, corner: '右上', short: '迈步2', full: '迈步2右爪撑',
    desc: '腹下收拢，靠镜头前腿垂直撑稳、里侧前腿微抬',
    singleDesc: '纯正侧面朝右四肢向腹下交错收拢，靠镜头右侧前腿垂直撑稳、里侧左前腿微抬前收',
    singleRule: WALK_RIGHT_SINGLE_RULE,
    mode: 'walk',
  },
  {
    index: 10, key: 'walk_right_2', batch: 2, isCore: true, corner: '左下', short: '迈步3', full: '迈步3左爪伸',
    desc: '换脚张开，改为里侧前腿前伸、靠镜头前腿后推',
    singleDesc: '纯正侧面朝右换脚大步前后张开，改为里侧左前腿向前迈伸、靠镜头右侧前腿向后舒展蹬推，后腿前后分跨',
    singleRule: WALK_RIGHT_SINGLE_RULE,
    mode: 'walk',
  },
  {
    index: 11, key: 'walk_right_3', batch: 2, isCore: true, corner: '右下', short: '迈步4', full: '迈步4左爪撑',
    desc: '换脚收拢，里侧前腿垂直撑稳、靠镜头前腿微抬',
    singleDesc: '纯正侧面朝右换脚向腹下交错收拢，里侧左前腿垂直撑稳、靠镜头右侧前腿微抬前收',
    singleRule: WALK_RIGHT_SINGLE_RULE,
    mode: 'walk',
  },
  // 扩展动作：玩毛线 4 格（柠檬黄小毛线球 + 后半身原地锁定微幅闭环）
  {
    index: 12, key: 'yarn_0', batch: 3, isCore: false, corner: '左上', short: '蓄力', full: '微抬左爪',
    desc: '微抬左前爪悬在球上方盯球',
    singleDesc: '猫咪坐定画面偏右朝左，左前方身前同一水平线上紧贴一颗柠檬黄小毛线球，微抬左前爪悬在球上方专注盯球',
    singleRule: YARN_SINGLE_RULE,
    mode: 'yarn',
  },
  {
    index: 13, key: 'yarn_1', batch: 3, isCore: false, corner: '右上', short: '轻点', full: '轻按球顶',
    desc: '左前爪轻按球顶',
    singleDesc: '猫咪坐定画面偏右朝左，左前方身前同一水平线上紧贴一颗柠檬黄小毛线球，左前爪轻轻按在球顶',
    singleRule: YARN_SINGLE_RULE,
    mode: 'yarn',
  },
  {
    index: 14, key: 'yarn_2', batch: 3, isCore: false, corner: '左下', short: '轻拨', full: '轻拨微推',
    desc: '左前爪轻拨微推半个球身',
    singleDesc: '猫咪坐定画面偏右朝左，左前爪轻拨身前同一水平线上的柠檬黄小毛线球向前微推半个球身',
    singleRule: YARN_SINGLE_RULE,
    mode: 'yarn',
  },
  {
    index: 15, key: 'yarn_3', batch: 3, isCore: false, corner: '右下', short: '勾回', full: '轻勾回位',
    desc: '左前爪轻勾回原位',
    singleDesc: '猫咪坐定画面偏右朝左，左前爪将身前同一水平线上的柠檬黄小毛线球轻巧勾回原位',
    singleRule: YARN_SINGLE_RULE,
    mode: 'yarn',
  },
  // 扩展动作：跟鼠标 4 向（去方括号防印字，45° 大转角 + 鼻尖/下巴/脸颊/双瞳区分）
  {
    index: 16, key: 'gaze_up', batch: 4, isCore: false, corner: '左上', short: '看上', full: '看上方',
    desc: '上仰45°看正上，鼻尖抬露下巴、脸颊上扬、双瞳贴眼顶',
    singleDesc: '正面端坐，头部向上大角度仰起45°看正上方，鼻尖高抬露出下巴，两侧脸颊对称上扬，双瞳紧贴眼眶顶端',
    singleRule: GAZE_SINGLE_RULE,
    mode: 'gaze',
  },
  {
    index: 17, key: 'gaze_right', batch: 4, isCore: false, corner: '右上', short: '看右', full: '看右侧',
    desc: '右转45°看右侧，鼻尖下巴指右、露左脸颊、双瞳看右',
    singleDesc: '正面端坐，头部向画面右侧水平转动45°，鼻尖与下巴指向画面右侧，露出饱满左脸颊，双瞳紧看画面右侧',
    singleRule: GAZE_SINGLE_RULE,
    mode: 'gaze',
  },
  {
    index: 18, key: 'gaze_down', batch: 4, isCore: false, corner: '左下', short: '看下', full: '看下方',
    desc: '下俯45°视线看正下，鼻尖朝下、下巴贴胸、脸颊垂、双瞳沉底',
    singleDesc: '正面端坐，头部向下大角度俯视45°视线紧看正下方，鼻尖朝下、下巴内收贴近胸前绒毛，脸颊圆润微垂，双瞳沉至眼眶底端',
    singleRule: GAZE_SINGLE_RULE,
    mode: 'gaze',
  },
  {
    index: 19, key: 'gaze_left', batch: 4, isCore: false, corner: '右下', short: '看左', full: '看左侧',
    desc: '左转45°看左侧，鼻尖下巴指左、露右脸颊、双瞳看左',
    singleDesc: '正面端坐，头部向画面左侧水平转动45°，鼻尖与下巴指向画面左侧，露出饱满右脸颊，双瞳紧看画面左侧',
    singleRule: GAZE_SINGLE_RULE,
    mode: 'gaze',
  },
  // 扩展动作：跟鼠标 8 向（四角斜向）
  {
    index: 20, key: 'gaze_ur', batch: 5, isCore: false, corner: '左上', short: '看右上', full: '看右上',
    desc: '斜仰45°看右上，鼻尖指右上露下巴左脸颊、双瞳看右上',
    singleDesc: '正面端坐，头部向画面右上角大角度斜仰45°，鼻尖指向右上角，露出下巴与饱满左脸颊，双瞳斜向上紧看画面右上角',
    singleRule: GAZE_SINGLE_RULE,
    mode: 'gaze',
  },
  {
    index: 21, key: 'gaze_dr', batch: 5, isCore: false, corner: '右上', short: '看右下', full: '看右下',
    desc: '斜俯45°看右下，鼻尖朝右下收下巴露左脸颊、双瞳看右下',
    singleDesc: '正面端坐，头部向画面右下角大角度斜俯45°，鼻尖朝右下角、下巴微收并露出左脸颊，双瞳斜向下紧看画面右下角',
    singleRule: GAZE_SINGLE_RULE,
    mode: 'gaze',
  },
  {
    index: 22, key: 'gaze_dl', batch: 5, isCore: false, corner: '左下', short: '看左下', full: '看左下',
    desc: '斜俯45°看左下，鼻尖朝左下收下巴露右脸颊、双瞳看左下',
    singleDesc: '正面端坐，头部向画面左下角大角度斜俯45°，鼻尖朝左下角、下巴微收并露出右脸颊，双瞳斜向下紧看画面左下角',
    singleRule: GAZE_SINGLE_RULE,
    mode: 'gaze',
  },
  {
    index: 23, key: 'gaze_ul', batch: 5, isCore: false, corner: '右下', short: '看左上', full: '看左上',
    desc: '斜仰45°看左上，鼻尖指左上露下巴右脸颊、双瞳看左上',
    singleDesc: '正面端坐，头部向画面左上角大角度斜仰45°，鼻尖指向左上角，露出下巴与饱满右脸颊，双瞳斜向上紧看画面左上角',
    singleRule: GAZE_SINGLE_RULE,
    mode: 'gaze',
  },
  // 扩展动作：独立左走 4 格
  {
    index: 24, key: 'walk_left_0', batch: 6, isCore: false, corner: '左上', short: '左走1', full: '左走1左爪伸',
    desc: '大步张开，靠镜头前腿前伸、里侧前腿后推',
    singleDesc: '纯正侧面朝左大步前后张开，靠镜头左侧前腿前伸、里侧右前腿后推，后腿前后交错分跨',
    singleRule: WALK_LEFT_SINGLE_RULE,
    mode: 'walk',
  },
  {
    index: 25, key: 'walk_left_1', batch: 6, isCore: false, corner: '右上', short: '左走2', full: '左走2左爪撑',
    desc: '腹下收拢，靠镜头前腿垂直撑稳、里侧前腿微抬',
    singleDesc: '纯正侧面朝左四肢向腹下交错收拢，靠镜头左侧前腿垂直撑稳、里侧右前腿微抬前收',
    singleRule: WALK_LEFT_SINGLE_RULE,
    mode: 'walk',
  },
  {
    index: 26, key: 'walk_left_2', batch: 6, isCore: false, corner: '左下', short: '左走3', full: '左走3右爪伸',
    desc: '换脚张开，改为里侧前腿前伸、靠镜头前腿后推',
    singleDesc: '纯正侧面朝左换脚大步前后张开，改为里侧右前腿向前迈伸、靠镜头左侧前腿向后舒展蹬推，后腿前后分跨',
    singleRule: WALK_LEFT_SINGLE_RULE,
    mode: 'walk',
  },
  {
    index: 27, key: 'walk_left_3', batch: 6, isCore: false, corner: '右下', short: '左走4', full: '左走4右爪撑',
    desc: '换脚收拢，里侧前腿垂直撑稳、靠镜头前腿微抬',
    singleDesc: '纯正侧面朝左换脚向腹下交错收拢，里侧右前腿垂直撑稳、靠镜头左侧前腿微抬前收',
    singleRule: WALK_LEFT_SINGLE_RULE,
    mode: 'walk',
  },
  // 扩展动作：完整跳跃 4 格（蓄力下蹲 → 小跳轻蹦 → 高弧飞跃 → 稳健收势）
  {
    index: 28, key: 'jump_crouch', batch: 7, isCore: false, corner: '左上', short: '下蹲', full: '蓄力下蹲',
    desc: '蓄力下蹲，重心压低，前腿微屈、后腿深蹲，双耳竖起',
    singleDesc: '正面微侧蓄力下蹲，身体重心明显压低，前腿微屈、后腿团身蓄力深蹲，双耳灵动竖起准备起跳',
    singleRule: JUMP_FULL_SINGLE_RULE,
    mode: 'jump',
  },
  {
    index: 29, key: 'jump_hop', batch: 7, isCore: false, corner: '右上', short: '小跳', full: '小跳轻蹦',
    desc: '小跳轻蹦，小幅垂直腾空，前爪收胸、后爪轻收',
    singleDesc: '正面微侧做小幅垂直腾空轻蹦，双前爪自然微收胸前、双后爪轻巧微收腾空，姿态圆润克制可爱',
    singleRule: JUMP_FULL_SINGLE_RULE,
    mode: 'jump',
  },
  {
    index: 30, key: 'jump_leap', batch: 7, isCore: false, corner: '左下', short: '飞跃', full: '大跳飞跃',
    desc: '高弧飞跃，向上腾空舒展，前爪前上伸、后腿后蹬推',
    singleDesc: '正面微侧约20°高弧跃起腾空飞跃，双前爪向前上方舒展前伸、双后腿向后自然舒展蹬推',
    singleRule: JUMP_FULL_SINGLE_RULE,
    mode: 'jump',
  },
  {
    index: 31, key: 'jump_land', batch: 7, isCore: false, corner: '右下', short: '落地', full: '稳健落地',
    desc: '稳健收势，四爪自然微屈缓冲站稳，尾巴微扬',
    singleDesc: '正面微侧四爪自然微屈缓冲站稳接住身体重心，尾巴微扬保持平衡',
    singleRule: JUMP_FULL_SINGLE_RULE,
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
  { id: 'wave', label: '招手' },
  { id: 'sleep', label: '熟睡' },
];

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

export function selectReferencePhotosForBatch({ batchIndex = 0, refPhotos = [], userPhotos = [], userPhotoImg = null, hasLockedRef = false, requireImg = false } = {}) {
  const bIdx = Math.max(0, Math.min(BATCH_META.length - 1, Number(batchIndex) || 0));
  const source = (Array.isArray(userPhotos) && userPhotos.length > 0) ? userPhotos : refPhotos;
  const list = normalizePhotoEntryList(source, userPhotoImg, requireImg);
  if (list.length === 0) return [];

  if (bIdx === 0) {
    const preferred = [
      ...list.filter((p) => p.tag === 'front'),
      ...list.filter((p) => p.tag === 'closeup'),
      ...list.filter((p) => p.tag === ''),
    ];
    const pool = preferred.length > 0 ? preferred : list;
    return pool.slice(0, hasLockedRef ? 1 : 2);
  }

  if (bIdx === 2) {
    const rightPhoto = list.find((p) => p.tag === 'right');
    if (rightPhoto) return [rightPhoto];
    if (!hasLockedRef) {
      const fb = list.find((p) => p.tag === 'front' || p.tag === 'closeup' || p.tag === '') || list[0];
      return fb ? [fb] : [];
    }
    return [];
  }

  if (bIdx === 6) {
    const leftPhoto = list.find((p) => p.tag === 'left');
    if (leftPhoto) return [leftPhoto];
    if (!hasLockedRef) {
      const fb = list.find((p) => p.tag === 'front' || p.tag === 'closeup' || p.tag === '') || list[0];
      return fb ? [fb] : [];
    }
    return [];
  }

  const closeupPhoto = list.find((p) => p.tag === 'closeup');
  if (hasLockedRef) {
    return closeupPhoto ? [closeupPhoto] : [];
  }
  const unlockedPick = closeupPhoto || list.find((p) => p.tag === 'front' || p.tag === '') || list[0];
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
  return tag === 'closeup' ? '眼色与面部毛色斑块细节' : '毛色斑块、眼色与四爪毛色细节';
}

function buildReferenceLine({ pickedPhotos = [], hasPhoto = false, isLocked = false, isBatch = false, styleRefCat = null } = {}) {
  const dontCopy = '不要照搬附图底色、分栏或顶部文字。';

  if (isLocked) {
    if (!Array.isArray(pickedPhotos) || pickedPhotos.length === 0) {
      return `参考：严格锁定参考图中同一只2D猫咪的画风、头身比、毛色与花纹，${dontCopy}`;
    }
    const ph = pickedPhotos[0] || { tag: '' };
    const photoDesc = describePhotoTag(ph.tag);
    const detail = describePhotoRestoreTarget(ph.tag);
    return `参考：参考图左侧2D成品锁定画风与头身比，仅参考最右图${photoDesc}补充对应角度${detail}（保持2D画风不写实），${dontCopy}`;
  }

  const effHasPhoto = Boolean(hasPhoto || pickedPhotos.length > 0);
  if (!effHasPhoto) {
    const subject = isBatch ? '同一只完整猫咪' : '一只完整猫咪';
    if (styleRefCat) {
      return `参考：仅参考附图中已生成小猫的画风、线条质感与头身比（勿照搬其毛色花纹），画${subject}，${dontCopy}`;
    }
    return `参考：仅参考附图的Q萌头身比与全身留白，画${subject}，${dontCopy}`;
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
  styleId = 'cartoon',
  customStyle = '',
  styleRefCat = null,
  traits = '',
  hasPhoto = false,
  hasLockedRef = false,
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
  const lines = [
    '画幅：1:1正方形2×2均匀四格（每格1只独立完整小猫），纯平品红背景（#FF00FF），格间留宽阔空白互不接触，无分割线、无边框、无文字。',
    buildReferenceLine({ pickedPhotos, hasPhoto, isLocked, isBatch: true, styleRefCat }),
    buildStyleLine(styleId, customStyle, styleRefCat),
    formatTraitLine(traits),
    `动作（${meta.actionHead || meta.subtitle}）：`,
    ...slots.map((c) => `${c.corner}：${c.desc}`),
    meta.promptRule ? `规则：${ensurePeriod(meta.promptRule)}` : '',
  ].filter(Boolean);
  return lines.join('\n');
}

export function buildSinglePosePrompt({
  catName = '',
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
    '画幅：1:1正方形单只猫咪居中全身图，纯平品红背景（#FF00FF），四周留足边距不裁切，无边框、无文字、无多余道具。',
    buildReferenceLine({ pickedPhotos, hasPhoto, isLocked: false, isBatch: false, styleRefCat }),
    buildStyleLine(styleId, customStyle, styleRefCat),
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
  styleId = 'cartoon',
  customStyle = '',
  styleRefCat = null,
  traits = '',
  hasPhoto = false,
  hasLockedRef = null,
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
    refPhotos,
    userPhotoImg: (!refPhotos?.length && hasPhoto) ? true : null,
    hasLockedRef: isLocked,
    requireImg: false,
  });
  const lines = [
    '画幅：1:1正方形单只猫咪居中全身图，纯平品红背景（#FF00FF），四周留足边距不裁切，无边框、无文字、无多余道具。',
    buildReferenceLine({ pickedPhotos, hasPhoto, isLocked, isBatch: false, styleRefCat }),
    buildStyleLine(styleId, customStyle, styleRefCat),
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

function drawContain(ctx, img, x, y, w, h, pad = 18) {
  if (!img) return;
  const [iw, ih] = [img.naturalWidth || img.width || 1, img.naturalHeight || img.height || 1];
  const sc = Math.min(Math.max(1, w - pad * 2) / iw, Math.max(1, h - pad * 2) / ih);
  const [dw, dh] = [iw * sc, ih * sc];
  ctx.drawImage(img, x + (w - dw) / 2, y + (h - dh) / 2, dw, dh);
}

function formatPhotoShortLabel(tag = '') {
  if (tag === 'front') return '正面真照（正坐）';
  if (tag === 'closeup') return '面部特写';
  if (tag === 'right') return '右侧真照';
  if (tag === 'left') return '左侧真照';
  return '猫咪真照';
}

const REF_CANVAS_BG = '#D8D6D0';
const REF_LABEL_COLOR = '#2C2B28';

export function composeReferencePngDataUrl({
  batchIndex = 0,
  catName = '',
  demoImg = null,
  userPhotoImg = null,
  userPhotos = [],
  refPhotos = [],
  lockedFrames = [],
  batch1Imgs = [],
  isEditingLocked = false,
} = {}) {
  void catName;
  const normLocked = (lockedFrames.length > 0
    ? lockedFrames
    : batch1Imgs.map((img) => ({ img, label: '角色锁定' }))
  ).filter((x) => x && x.img);
  const hasLocked = (batchIndex > 0 || Boolean(isEditingLocked)) && normLocked.length >= 1;
  const pickedPhotos = selectReferencePhotosForBatch({
    batchIndex,
    userPhotos: userPhotos.length > 0 ? userPhotos : refPhotos,
    userPhotoImg,
    hasLockedRef: hasLocked,
    requireImg: true,
  });
  const font = '-apple-system, BlinkMacSystemFont, "PingFang SC", "Microsoft YaHei", sans-serif';
  const cv = document.createElement('canvas');

  if (hasLocked && normLocked.length >= 2) {
    const supp = pickedPhotos[0] || null;
    const cols = supp
      ? [
        { img: normLocked[0].img, label: '角色锁定', pad: 20 },
        { img: normLocked[1].img, label: '角色锁定', pad: 20 },
        { img: supp.img, label: formatPhotoShortLabel(supp.tag), pad: 14 },
      ]
      : [
        { img: normLocked[0].img, label: '角色锁定', pad: 20 },
        { img: normLocked[1].img, label: '角色锁定', pad: 20 },
      ];
    cv.width = supp ? 1280 : 860;
    cv.height = 440;
    const ctx = cv.getContext('2d');
    ctx.imageSmoothingEnabled = true; ctx.imageSmoothingQuality = 'high';
    ctx.fillStyle = REF_CANVAS_BG; ctx.fillRect(0, 0, cv.width, cv.height);
    const colW = supp ? 392 : 390;
    const stepX = supp ? 416 : 414;
    cols.forEach((col, idx) => {
      const bx = 28 + idx * stepX;
      ctx.fillStyle = REF_LABEL_COLOR;
      ctx.font = `600 15px ${font}`;
      ctx.fillText(col.label, bx + 10, 34);
      drawContain(ctx, col.img, bx, 48, colW, 368, col.pad);
    });
    return cv.toDataURL('image/png');
  }

  const anchorImg = (hasLocked && normLocked[0]?.img) ? normLocked[0].img : demoImg;
  const anchorLabel = hasLocked ? '角色锁定' : '画风示范';

  if (pickedPhotos.length >= 2) {
    cv.width = 1280; cv.height = 440;
    const ctx = cv.getContext('2d');
    ctx.imageSmoothingEnabled = true; ctx.imageSmoothingQuality = 'high';
    ctx.fillStyle = REF_CANVAS_BG; ctx.fillRect(0, 0, cv.width, cv.height);
    const cols = [
      { img: anchorImg, label: anchorLabel, pad: 20 },
      { img: pickedPhotos[0].img, label: formatPhotoShortLabel(pickedPhotos[0].tag), pad: 14 },
      { img: pickedPhotos[1].img, label: formatPhotoShortLabel(pickedPhotos[1].tag), pad: 14 },
    ];
    cols.forEach((col, idx) => {
      const bx = 28 + idx * 416;
      ctx.fillStyle = REF_LABEL_COLOR;
      ctx.font = `600 15px ${font}`;
      ctx.fillText(col.label, bx + 10, 34);
      drawContain(ctx, col.img, bx, 48, 392, 368, col.pad);
    });
    return cv.toDataURL('image/png');
  }

  if (pickedPhotos.length === 1) {
    const ph = pickedPhotos[0];
    cv.width = 860; cv.height = 440;
    const ctx = cv.getContext('2d');
    ctx.imageSmoothingEnabled = true; ctx.imageSmoothingQuality = 'high';
    ctx.fillStyle = REF_CANVAS_BG; ctx.fillRect(0, 0, cv.width, cv.height);
    const cols = [
      { img: anchorImg, label: anchorLabel, pad: 20 },
      { img: ph.img, label: formatPhotoShortLabel(ph.tag), pad: 14 },
    ];
    cols.forEach((col, idx) => {
      const bx = 28 + idx * 414;
      ctx.fillStyle = REF_LABEL_COLOR;
      ctx.font = `600 15px ${font}`;
      ctx.fillText(col.label, bx + 10, 34);
      drawContain(ctx, col.img, bx, 48, 390, 368, col.pad);
    });
    return cv.toDataURL('image/png');
  }

  cv.width = 440; cv.height = 440;
  const ctx = cv.getContext('2d');
  ctx.imageSmoothingEnabled = true; ctx.imageSmoothingQuality = 'high';
  ctx.fillStyle = REF_CANVAS_BG; ctx.fillRect(0, 0, cv.width, cv.height);
  ctx.fillStyle = REF_LABEL_COLOR;
  ctx.font = `600 15px ${font}`;
  ctx.fillText(anchorLabel, 28, 34);
  drawContain(ctx, anchorImg, 24, 48, 392, 368, 20);
  return cv.toDataURL('image/png');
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
