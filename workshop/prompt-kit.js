// MeowPet 2.0 猫咪工坊：核心 3 批 + 5 项扩展动作规格（32 格）、多真照按批拼合、零黑话短指令与图像工具

export const MAX_REF_PHOTOS = 4;

export const PHOTO_TAG_OPTIONS = [
  { id: 'front', label: '正脸', short: '正' },
  { id: 'closeup', label: '特写', short: '特' },
  { id: 'right', label: '右侧', short: '右' },
  { id: 'left', label: '左侧', short: '左' },
];

const VALID_PHOTO_TAGS = new Set(PHOTO_TAG_OPTIONS.map((t) => t.id));

export const STYLE_PRESETS = [
  { id: 'dahei', label: '像大黑卡通', shortStyle: 'Q萌圆润2D扁平卡通贴纸风，线条干净闭合无投影' },
  { id: 'watercolor', label: '暖系水彩', shortStyle: '治愈暖系2D绘本水彩贴纸风，笔触柔和轮廓清晰闭合无投影' },
  { id: 'felt', label: '软萌毛毡', shortStyle: '2D扁平毛毡贴纸插画风，柔和短绒毛毡肌理、清晰闭合轮廓、纯平背景绝无地面与投影' },
  { id: 'pixel', label: '复古像素', shortStyle: '精致16位2D复古像素贴纸风，轮廓清脆闭合无投影' },
  { id: 'custom', label: '自定义词', shortStyle: '' },
];

export const CHROMA_BG_RULE = '纯平涂纯品红背景（精确色号 #FF00FF），整张画布背景完全均匀纯平，绝无渐变、绝无地面或桌面、绝无任何投影或阴影、绝无环境反光，猫咪边缘干净闭合';

export const HOLD_NO_HAND_RULE = '绝对不要画任何人手、手指、手掌、手臂、绳子、衣架或夹子，画面中只能有小猫自己！';

const GAZE_UNIFIED_RULE = '方位与姿态统一约束：所有左右方向均以看图人的画面左右为准！头部必须做出45°明显大转角以彻底拉开方向区分度，胸腹与四爪保持正面端坐不动、头身比例与四格大小完全一致。';

const YARN_LOOP_RULE = '原地闭环硬要求：四格中猫咪始终位于画面右侧面向画面左侧，后半身屁股、后腿、背部与尾巴原地锁定不动，仅左前爪、微点头与左前方地面同一颗明黄色/柠檬黄色小毛线球做极小幅弹性 4 帧闭环（绝不前扑位移、绝不掉头、绝不躺倒翻滚），四格体型比例与坐定位置完全一致且首尾自然循环。';

export const BATCH_META = [
  {
    index: 0, id: 'core-1', isCore: true, shortTitle: '第 1 批', subtitle: '静态陪伴', title: '第 1 批 · 静态陪伴',
    keys: ['idle_open', 'idle_blink', 'read', 'sleep'],
    guideNew: '下载参考图并复制指令 → 发给豆包 / 即梦 / ChatGPT / Gemini → 贴回四格图',
    guideLocked: '已锁定当前猫咪花纹 → 下载角色锁定图并复制指令 → 贴回四格图',
    subnote: '', promptRule: '',
  },
  {
    index: 1, id: 'core-2', isCore: true, shortTitle: '第 2 批', subtitle: '互动反馈', title: '第 2 批 · 互动反馈',
    keys: ['wave', 'jump', 'hold', 'tilt'],
    guideLocked: '已用已有成品锁定花纹 → 下载角色锁定图并复制指令 → 贴回四格图',
    guideUnlocked: '建议先完成第 1 批锁定花纹，或直接下载参考图生图 → 贴回四格图',
    subnote: '', promptRule: `左下悬空拎起格严禁外物：${HOLD_NO_HAND_RULE}`,
  },
  {
    index: 2, id: 'core-3', isCore: true, shortTitle: '第 3 批', subtitle: '走路步态', title: '第 3 批 · 走路步态',
    keys: ['walk_right_0', 'walk_right_1', 'walk_right_2', 'walk_right_3'],
    guideLocked: '已用已有成品锁定花纹 → 下载角色锁定图并复制步态指令 → 贴回四格图',
    guideUnlocked: '建议先完成第 1 批锁定花纹，或直接下载参考图生图 → 贴回四格图',
    subnote: '默认向右走 4 格完整迈步，左走自动镜像；三花等不对称花纹可点下方「独立左走」补画',
    promptRule: '步态硬要求：四格均为纯正侧面朝右、体型与头身比例完全一致、背部与尾巴全程保持同一水平高度仅微幅轻摆（严禁某一格突然高竖尾巴或压低）；严格按对角步态左右前爪交替迈步，绝不重复迈同一只前爪导致瘸腿！',
  },
  {
    index: 3, id: 'ext-yarn', isCore: false, shortTitle: '玩毛线', subtitle: '原地拨球 4 格', shortPill: '玩毛线', title: '玩毛线 · 原地拨球 4 格',
    keys: ['yarn_0', 'yarn_1', 'yarn_2', 'yarn_3'],
    guideLocked: '下载角色锁定图并复制玩毛线指令 → 生图后贴回四格图',
    guideUnlocked: '建议先完成第 1 批锁定花纹，再按需补画「玩毛线」4 格 → 贴回四格图',
    subnote: '后半身原地锁定，仅左前爪与左前方明黄/柠檬黄小毛线球做微幅弹性 4 帧闭环',
    promptRule: YARN_LOOP_RULE,
  },
  {
    index: 4, id: 'ext-gaze-4', isCore: false, shortTitle: '跟鼠标 4 向', subtitle: '上下左右转头', shortPill: '跟鼠标 4 向', title: '跟鼠标 4 向 · 上下左右转头',
    keys: ['gaze_up', 'gaze_right', 'gaze_down', 'gaze_left'],
    guideLocked: '下载角色锁定图并复制「跟鼠标 4 向」指令 → 生图后贴回四格图',
    guideUnlocked: '建议先完成第 1 批锁定花纹，再按需补画「跟鼠标 4 向」→ 贴回四格图',
    subnote: '45° 大角度转头拉开区分度，眼神与小脑袋随鼠标上、右、下、左实时转动',
    promptRule: GAZE_UNIFIED_RULE,
  },
  {
    index: 5, id: 'ext-gaze-8', isCore: false, shortTitle: '跟鼠标 8 向', subtitle: '四角斜向转头', shortPill: '跟鼠标 8 向', title: '跟鼠标 8 向 · 四角斜向转头',
    keys: ['gaze_ur', 'gaze_dr', 'gaze_dl', 'gaze_ul'],
    guideLocked: '下载角色锁定图并复制「跟鼠标 8 向」斜角指令 → 生图后贴回四格图',
    guideUnlocked: '建议先完成第 1 批与「跟鼠标 4 向」，再补画斜向 4 格升级完整 8 向跟随',
    subnote: '配合「跟鼠标 4 向」解锁完整 8 方向 45° 大转角丝滑视线跟随',
    promptRule: GAZE_UNIFIED_RULE,
  },
  {
    index: 6, id: 'ext-walk-left', isCore: false, shortTitle: '独立左走', subtitle: '左侧花纹步态', shortPill: '独立左走', title: '独立左走 · 左侧花纹步态',
    keys: ['walk_left_0', 'walk_left_1', 'walk_left_2', 'walk_left_3'],
    guideLocked: '下载角色锁定图并复制「独立左走」步态指令 → 生图后贴回四格图',
    guideUnlocked: '建议先完成第 1 批锁定花纹，再按需补画「独立左走」4 格 → 贴回四格图',
    subnote: '专为三花、玳瑁、阴阳脸等左右不对称花纹猫咪还原真实左侧迈步',
    promptRule: '步态硬要求：四格均为纯正侧面朝左、真实还原身体左侧不对称花纹、体型与头身比例完全一致、背部与尾巴全程保持同一水平高度仅微幅轻摆（严禁某一格突然高竖尾巴或压低）；严格按对角步态左右前爪交替迈步，绝不重复迈同一只前爪导致瘸腿！',
  },
  {
    index: 7, id: 'ext-jump-full', isCore: false, shortTitle: '完整跳跃', subtitle: '蓄力小跳飞跃落地', shortPill: '完整跳跃', title: '完整跳跃 · 蓄力小跳飞跃落地',
    keys: ['jump_crouch', 'jump_hop', 'jump_leap', 'jump_land'],
    guideLocked: '下载角色锁定图并复制「完整跳跃」指令 → 生图后贴回四格图',
    guideUnlocked: '建议先完成第 1 批锁定花纹，再按需补画「完整跳跃」4 格 → 贴回四格图',
    subnote: '补齐蓄力下蹲、闲暇小跳轻蹦、舒展高弧飞跃与四爪稳健落地完整 4 段动态',
    promptRule: '跳跃连贯硬要求：四格均为正面微侧（面向镜头略偏右侧约15°~25°，正向与左右镜像跳跃都自然协调），头身比例与毛色花纹完全一致，严格区分左上蓄力下蹲、右上克制小跳轻蹦、左下舒展高弧飞跃、右下四爪稳健落地四个阶段，四周留足边距不裁切。',
  },
];

const JUMP_POSE_DESC = '正面微侧向上轻盈跃起（面向镜头略偏右侧约15度，双前爪欢快举起、双后爪自然微收腾空，姿态圆润可爱，正向跃起与左右镜像都很自然）';
const WAVE_POSE_DESC = '正面端坐猫系轻招手：身躯端正坐稳不歪斜，一只前爪抬至脸颊旁自然微弯做猫系招财轻招手势，双眼弯成温柔笑眼';

export const POSE_SLOTS = [
  // 核心第 1 批：静态陪伴
  { index: 0, key: 'idle_open', batch: 0, isCore: true, corner: '左上', short: '端坐', full: '正面端坐', desc: '正面乖巧端坐平视睁眼', singleDesc: '正面乖巧端坐，神态温柔自然平视', mode: 'idle' },
  { index: 1, key: 'idle_blink', batch: 0, isCore: true, corner: '右上', short: '眨眼', full: '温柔眨眼', desc: '正面乖巧端坐闭眼微笑', singleDesc: '正面乖巧端坐，双眼轻闭温柔眨眼', mode: 'idle' },
  { index: 2, key: 'read', batch: 0, isCore: true, corner: '左下', short: '陪伴', full: '趴卧陪伴', desc: '安静趴卧前爪垫胸前微低头陪伴', singleDesc: '乖巧趴卧前爪垫在胸前，微低头安静陪伴', mode: 'read' },
  { index: 3, key: 'sleep', batch: 0, isCore: true, corner: '右下', short: '熟睡', full: '蜷缩熟睡', desc: '团成软糯圆团闭眼安静熟睡', singleDesc: '身体蜷缩成软糯圆团，闭眼安静熟睡', mode: 'sleep' },
  // 核心第 2 批：互动反馈
  { index: 4, key: 'wave', batch: 1, isCore: true, corner: '左上', short: '招手', full: '举爪招手', desc: WAVE_POSE_DESC, singleDesc: WAVE_POSE_DESC, mode: 'wave' },
  { index: 5, key: 'jump', batch: 1, isCore: true, corner: '右上', short: '跃起', full: '腾空跃起', desc: JUMP_POSE_DESC, singleDesc: JUMP_POSE_DESC, mode: 'jump' },
  {
    index: 6, key: 'hold', batch: 1, isCore: true, corner: '左下', short: '拎起', full: '悬空拎起',
    desc: '小猫悬空放松自然垂挂（后颈微提、双前爪自然微垂、双后爪与尾巴舒展下垂、四周留足边距不贴边）',
    singleDesc: '小猫悬空放松自然垂挂，后颈微提、双前爪自然微垂、双后爪与尾巴舒展下垂，四周留足边距不贴边',
    extraRule: HOLD_NO_HAND_RULE, mode: 'hold',
  },
  { index: 7, key: 'tilt', batch: 1, isCore: true, corner: '右下', short: '歪头', full: '好奇歪头', desc: '正面端坐微歪小脑袋好奇张望', singleDesc: '正面端坐脑袋歪向一侧，眼神好奇灵动', mode: 'idle' },
  // 核心第 3 批：走路步态（默认向右 4 帧循环）
  {
    index: 8, key: 'walk_right_0', batch: 2, isCore: true, corner: '左上', short: '迈步①', full: '迈步①右爪迈',
    desc: '纯侧面朝右迈步①：右前爪向前大步迈出着地、左后爪向前跨出，左前爪与右后爪向后蹬地（宽剪刀步），尾巴自然水平微翘',
    singleDesc: '纯侧面朝右迈步①：右前爪向前大步迈出着地、左后爪向前跨出，左前爪与右后爪向后蹬地（宽剪刀步），尾巴自然水平微翘',
    mode: 'walk',
  },
  {
    index: 9, key: 'walk_right_1', batch: 2, isCore: true, corner: '右上', short: '迈步②', full: '迈步②右爪撑',
    desc: '纯侧面朝右迈步②：右前爪垂直撑地承重，左前爪收于胸下准备前迈，后腿交错过渡，头身大小与尾巴高度与左上格完全一致',
    singleDesc: '纯侧面朝右迈步②：右前爪垂直撑地承重，左前爪收于胸下准备前迈，后腿交错过渡，头身大小与尾巴高度与左上格完全一致',
    mode: 'walk',
  },
  {
    index: 10, key: 'walk_right_2', batch: 2, isCore: true, corner: '左下', short: '迈步③', full: '迈步③换左爪',
    desc: '纯侧面朝右迈步③（必须换脚！）：换成左前爪向前大步迈出着地、右后爪向前跨出，右前爪与左后爪向后蹬地（与左上格严格左右互换），尾巴保持同一水平高度',
    singleDesc: '纯侧面朝右迈步③（必须换脚！）：换成左前爪向前大步迈出着地、右后爪向前跨出，右前爪与左后爪向后蹬地（与左上格严格左右互换），尾巴保持同一水平高度',
    mode: 'walk',
  },
  {
    index: 11, key: 'walk_right_3', batch: 2, isCore: true, corner: '右下', short: '迈步④', full: '迈步④左爪撑',
    desc: '纯侧面朝右迈步④：左前爪垂直撑地承重，右前爪收于胸下过渡回左上格，头身大小与尾巴高度与前三格完全一致',
    singleDesc: '纯侧面朝右迈步④：左前爪垂直撑地承重，右前爪收于胸下过渡回左上格，头身大小与尾巴高度与前三格完全一致',
    mode: 'walk',
  },
  // 扩展动作：玩毛线 4 格（明黄色/柠檬黄色毛线球 + 后半身原地锁定微幅闭环）
  {
    index: 12, key: 'yarn_0', batch: 3, isCore: false, corner: '左上', short: '蓄力', full: '微抬左爪',
    desc: '蓄力微抬左爪：猫咪在画面右侧面向左坐定，后半身屁股、后腿、背部与尾巴原地锁定不动，微点头盯住左前方地面明黄色/柠檬黄色小毛线球，仅左前爪原地微抬蓄力',
    singleDesc: '蓄力微抬左爪：猫咪在画面右侧面向左坐定，后半身屁股、后腿、背部与尾巴原地锁定不动，微点头盯住左前方地面明黄色/柠檬黄色小毛线球，仅左前爪原地微抬蓄力',
    extraRule: YARN_LOOP_RULE, mode: 'yarn',
  },
  {
    index: 13, key: 'yarn_1', batch: 3, isCore: false, corner: '右上', short: '轻点', full: '轻点黄球',
    desc: '轻点小黄球：后半身屁股、后腿、背部与尾巴原地锁定不动，仅微点头并用左前爪轻柔点触左前方地面的明黄色/柠檬黄色小毛线球（绝不前扑位移）',
    singleDesc: '轻点小黄球：后半身屁股、后腿、背部与尾巴原地锁定不动，仅微点头并用左前爪轻柔点触左前方地面的明黄色/柠檬黄色小毛线球（绝不前扑位移）',
    extraRule: YARN_LOOP_RULE, mode: 'yarn',
  },
  {
    index: 14, key: 'yarn_2', batch: 3, isCore: false, corner: '左下', short: '轻拨', full: '轻拨微滚',
    desc: '轻拨小幅滚动：后半身屁股、后腿、背部与尾巴原地锁定不动，仅左前爪手腕轻拨使明黄色/柠檬黄色小毛线球在左前方地面极小幅滚动（绝不前扑位移、绝不掉头）',
    singleDesc: '轻拨小幅滚动：后半身屁股、后腿、背部与尾巴原地锁定不动，仅左前爪手腕轻拨使明黄色/柠檬黄色小毛线球在左前方地面极小幅滚动（绝不前扑位移、绝不掉头）',
    extraRule: YARN_LOOP_RULE, mode: 'yarn',
  },
  {
    index: 15, key: 'yarn_3', batch: 3, isCore: false, corner: '右下', short: '勾回', full: '柔勾回位',
    desc: '柔勾回原位：后半身屁股、后腿、背部与尾巴原地锁定不动，仅左前爪将明黄色/柠檬黄色小毛线球轻巧柔勾回左前方原位，自然衔接左上格闭环（绝不掉头、绝不躺倒翻滚）',
    singleDesc: '柔勾回原位：后半身屁股、后腿、背部与尾巴原地锁定不动，仅左前爪将明黄色/柠檬黄色小毛线球轻巧柔勾回左前方原位，自然衔接左上格闭环（绝不掉头、绝不躺倒翻滚）',
    extraRule: YARN_LOOP_RULE, mode: 'yarn',
  },
  // 扩展动作：跟鼠标 4 向（每格方向置顶 + 45° 大转角 + 鼻尖/下巴/瞳孔/脸颊具象描述，端坐不动置后）
  {
    index: 16, key: 'gaze_up', batch: 4, isCore: false, corner: '左上', short: '看上', full: '看上方',
    desc: '【抬头仰望正上45°】头部大角度向上仰起45°，鼻尖高抬朝正上、明显露出下巴与颈前毛、两侧脸颊对称上扬、双瞳孔紧贴眼眶顶端看正上方',
    singleDesc: '【抬头仰望正上45°】头部大角度向上仰起45°，鼻尖高抬朝正上、明显露出下巴与颈前毛、两侧脸颊对称上扬、双瞳孔紧贴眼眶顶端看正上方',
    extraRule: GAZE_UNIFIED_RULE, mode: 'gaze',
  },
  {
    index: 17, key: 'gaze_right', batch: 4, isCore: false, corner: '右上', short: '看右', full: '看右侧',
    desc: '【转向画面右侧45°】头部大角度水平转向画面右侧45°，鼻尖与下巴明显指向画面右侧、完整露出饱满左侧脸颊而右侧脸颊收窄、双瞳孔紧看画面右边缘',
    singleDesc: '【转向画面右侧45°】头部大角度水平转向画面右侧45°，鼻尖与下巴明显指向画面右侧、完整露出饱满左侧脸颊而右侧脸颊收窄、双瞳孔紧看画面右边缘',
    extraRule: GAZE_UNIFIED_RULE, mode: 'gaze',
  },
  {
    index: 18, key: 'gaze_down', batch: 4, isCore: false, corner: '左下', short: '看下', full: '看下方',
    desc: '【低头俯视正下45°】头部大角度向下俯视45°，鼻尖明显朝正下方、下巴内收贴近胸前绒毛、两侧脸颊圆润下垂、双瞳孔沉至眼眶底端看地面正下方',
    singleDesc: '【低头俯视正下45°】头部大角度向下俯视45°，鼻尖明显朝正下方、下巴内收贴近胸前绒毛、两侧脸颊圆润下垂、双瞳孔沉至眼眶底端看地面正下方',
    extraRule: GAZE_UNIFIED_RULE, mode: 'gaze',
  },
  {
    index: 19, key: 'gaze_left', batch: 4, isCore: false, corner: '右下', short: '看左', full: '看左侧',
    desc: '【转向画面左侧45°】头部大角度水平转向画面左侧45°，鼻尖与下巴明显指向画面左侧、完整露出饱满右侧脸颊而左侧脸颊收窄、双瞳孔紧看画面左边缘',
    singleDesc: '【转向画面左侧45°】头部大角度水平转向画面左侧45°，鼻尖与下巴明显指向画面左侧、完整露出饱满右侧脸颊而左侧脸颊收窄、双瞳孔紧看画面左边缘',
    extraRule: GAZE_UNIFIED_RULE, mode: 'gaze',
  },
  // 扩展动作：跟鼠标 8 向（四角斜向，每格方向置顶 + 45° 大转角 + 鼻尖/下巴/瞳孔/脸颊具象描述）
  {
    index: 20, key: 'gaze_ur', batch: 5, isCore: false, corner: '左上', short: '看右上', full: '看右上',
    desc: '【斜仰画面右上角45°】头部向画面右上角大角度斜仰转动45°，鼻尖明显指向右上角、扬起露出下巴右侧与饱满左侧脸颊、双瞳孔斜向上紧看画面右上角',
    singleDesc: '【斜仰画面右上角45°】头部向画面右上角大角度斜仰转动45°，鼻尖明显指向右上角、扬起露出下巴右侧与饱满左侧脸颊、双瞳孔斜向上紧看画面右上角',
    extraRule: GAZE_UNIFIED_RULE, mode: 'gaze',
  },
  {
    index: 21, key: 'gaze_dr', batch: 5, isCore: false, corner: '右上', short: '看右下', full: '看右下',
    desc: '【斜俯画面右下角45°】头部向画面右下角大角度斜低转动45°，鼻尖明显朝向右下角、下巴微收偏向右下并露出左侧脸颊、双瞳孔斜向下紧看画面右下角',
    singleDesc: '【斜俯画面右下角45°】头部向画面右下角大角度斜低转动45°，鼻尖明显朝向右下角、下巴微收偏向右下并露出左侧脸颊、双瞳孔斜向下紧看画面右下角',
    extraRule: GAZE_UNIFIED_RULE, mode: 'gaze',
  },
  {
    index: 22, key: 'gaze_dl', batch: 5, isCore: false, corner: '左下', short: '看左下', full: '看左下',
    desc: '【斜俯画面左下角45°】头部向画面左下角大角度斜低转动45°，鼻尖明显朝向左下角、下巴微收偏向左下并露出右侧脸颊、双瞳孔斜向下紧看画面左下角',
    singleDesc: '【斜俯画面左下角45°】头部向画面左下角大角度斜低转动45°，鼻尖明显朝向左下角、下巴微收偏向左下并露出右侧脸颊、双瞳孔斜向下紧看画面左下角',
    extraRule: GAZE_UNIFIED_RULE, mode: 'gaze',
  },
  {
    index: 23, key: 'gaze_ul', batch: 5, isCore: false, corner: '右下', short: '看左上', full: '看左上',
    desc: '【斜仰画面左上角45°】头部向画面左上角大角度斜仰转动45°，鼻尖明显指向左上角、扬起露出下巴左侧与饱满右侧脸颊、双瞳孔斜向上紧看画面左上角',
    singleDesc: '【斜仰画面左上角45°】头部向画面左上角大角度斜仰转动45°，鼻尖明显指向左上角、扬起露出下巴左侧与饱满右侧脸颊、双瞳孔斜向上紧看画面左上角',
    extraRule: GAZE_UNIFIED_RULE, mode: 'gaze',
  },
  // 扩展动作：独立左走 4 格
  {
    index: 24, key: 'walk_left_0', batch: 6, isCore: false, corner: '左上', short: '左走①', full: '左走①左爪迈',
    desc: '纯侧面朝左迈步①：真实还原左侧不对称花纹，左前爪向前大步迈出着地、右后爪向前跨出，右前爪与左后爪向后蹬地（宽剪刀步），尾巴自然水平微翘',
    singleDesc: '纯侧面朝左迈步①：真实还原左侧不对称花纹，左前爪向前大步迈出着地、右后爪向前跨出，右前爪与左后爪向后蹬地（宽剪刀步），尾巴自然水平微翘',
    mode: 'walk',
  },
  {
    index: 25, key: 'walk_left_1', batch: 6, isCore: false, corner: '右上', short: '左走②', full: '左走②左爪撑',
    desc: '纯侧面朝左迈步②：真实还原左侧不对称花纹，左前爪垂直撑地承重，右前爪收于胸下准备前迈，后腿交错过渡，头身大小与尾巴高度与左上格完全一致',
    singleDesc: '纯侧面朝左迈步②：真实还原左侧不对称花纹，左前爪垂直撑地承重，右前爪收于胸下准备前迈，后腿交错过渡，头身大小与尾巴高度与左上格完全一致',
    mode: 'walk',
  },
  {
    index: 26, key: 'walk_left_2', batch: 6, isCore: false, corner: '左下', short: '左走③', full: '左走③换右爪',
    desc: '纯侧面朝左迈步③（必须换脚！）：真实还原左侧不对称花纹，换成右前爪向前大步迈出着地、左后爪向前跨出，左前爪与右后爪向后蹬地（与左上格严格左右互换），尾巴保持同一水平高度',
    singleDesc: '纯侧面朝左迈步③（必须换脚！）：真实还原左侧不对称花纹，换成右前爪向前大步迈出着地、左后爪向前跨出，左前爪与右后爪向后蹬地（与左上格严格左右互换），尾巴保持同一水平高度',
    mode: 'walk',
  },
  {
    index: 27, key: 'walk_left_3', batch: 6, isCore: false, corner: '右下', short: '左走④', full: '左走④右爪撑',
    desc: '纯侧面朝左迈步④：真实还原左侧不对称花纹，右前爪垂直撑地承重，左前爪收于胸下过渡回左上格，头身大小与尾巴高度与前三格完全一致',
    singleDesc: '纯侧面朝左迈步④：真实还原左侧不对称花纹，右前爪垂直撑地承重，左前爪收于胸下过渡回左上格，头身大小与尾巴高度与前三格完全一致',
    mode: 'walk',
  },
  // 扩展动作：完整跳跃 4 格（蓄力下蹲 → 小跳轻蹦 → 大跳飞跃 → 稳健落地）
  {
    index: 28, key: 'jump_crouch', batch: 7, isCore: false, corner: '左上', short: '下蹲', full: '蓄力下蹲',
    desc: '蓄力下蹲：正面微侧重心明显压低，前腿微屈、后腿蓄力微蹲贴地，双耳灵动竖起准备起跳',
    singleDesc: '蓄力下蹲：正面微侧重心明显压低，前腿微屈、后腿蓄力微蹲贴地，双耳灵动竖起准备起跳',
    mode: 'jump',
  },
  {
    index: 29, key: 'jump_hop', batch: 7, isCore: false, corner: '右上', short: '小跳', full: '小跳轻蹦',
    desc: '小跳轻蹦：正面微侧轻盈离地做小幅垂直轻蹦，前爪自然微收胸前、后爪轻巧离地，姿态圆润克制可爱',
    singleDesc: '小跳轻蹦：正面微侧轻盈离地做小幅垂直轻蹦，前爪自然微收胸前、后爪轻巧离地，姿态圆润克制可爱',
    mode: 'jump',
  },
  {
    index: 30, key: 'jump_leap', batch: 7, isCore: false, corner: '左下', short: '飞跃', full: '大跳飞跃',
    desc: '大跳飞跃：正面微侧约20°舒展高弧跃起腾空飞跃，前爪向前上方舒展前伸、后腿向后自然舒展腾空（按左右方向镜像都自然）',
    singleDesc: '大跳飞跃：正面微侧约20°舒展高弧跃起腾空飞跃，前爪向前上方舒展前伸、后腿向后自然舒展腾空（按左右方向镜像都自然）',
    mode: 'jump',
  },
  {
    index: 31, key: 'jump_land', batch: 7, isCore: false, corner: '右下', short: '落地', full: '稳健落地',
    desc: '稳健落地：正面微侧落地微屈四爪缓冲，四爪踏稳地面稳健接住身体重心，尾巴微扬保持平衡',
    singleDesc: '稳健落地：正面微侧落地微屈四爪缓冲，四爪踏稳地面稳健接住身体重心，尾巴微扬保持平衡',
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
    return pool.slice(0, 2);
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

function buildPhotoRestoreClause(picked = [], { batchIndex = 0, hasLockedRef = false } = {}) {
  if (!Array.isArray(picked) || picked.length === 0) return '';
  const tags = new Set(picked.map((p) => p.tag).filter(Boolean));
  const styleKeep = (batchIndex > 0 && hasLockedRef) ? '（仅参考真照花纹细节，画风与头身比严格保持2D成品一致）' : '';
  if (tags.has('right')) {
    return `真照还原要求：对照参考图中的右侧身真照真实还原对应侧毛色斑块、眼色与白袜细节${styleKeep}。`;
  }
  if (tags.has('left')) {
    return `真照还原要求：对照参考图中的左侧身真照真实还原对应侧毛色斑块、眼色与白袜细节${styleKeep}。`;
  }
  if (tags.has('front') && tags.has('closeup')) {
    return `真照还原要求：对照参考图中的正脸真照与面部特写真照真实还原面部及全身毛色斑块、眼色与白袜细节${styleKeep}。`;
  }
  if (tags.has('closeup')) {
    return `真照还原要求：对照参考图中的面部特写真照真实还原面部毛色斑块、眼色与白袜细节${styleKeep}。`;
  }
  if (tags.has('front')) {
    return `真照还原要求：对照参考图中的正脸真照真实还原正面毛色斑块、眼色与白袜细节${styleKeep}。`;
  }
  return '';
}

function resolveStyleText(styleId = 'dahei', customStyle = '', maxCustom = 16) {
  if (styleId === 'custom') return `${String(customStyle || '').trim().slice(0, maxCustom) || 'Q萌圆润2D扁平卡通贴纸风'}，2D扁平轮廓清晰闭合无投影`;
  return (STYLE_PRESETS.find((s) => s.id === styleId) || STYLE_PRESETS[0]).shortStyle;
}

function cleanTraitText(traits = '', maxLen = 44) {
  return String(traits || '').trim().replace(/\s+/g, '，').slice(0, maxLen);
}

function formatTraitClause(traits = '') {
  const clean = cleanTraitText(traits);
  return clean ? `特征细节：${clean}（严格保留左右不对称斑块、眼色与四爪白袜高度，不要画成对称通用猫）。` : '';
}

function ensurePeriod(text = '') {
  const s = String(text || '').trim();
  return !s ? '' : (/[。！!]$/.test(s) ? s : `${s}。`);
}

export function buildBatchPrompt({ batchIndex = 0, catName = '', styleId = 'dahei', customStyle = '', traits = '', hasPhoto = false, hasLockedRef = false, refPhotos = [] } = {}) {
  const bIdx = Math.max(0, Math.min(BATCH_META.length - 1, Number(batchIndex) || 0));
  const meta = BATCH_META[bIdx] || BATCH_META[0];
  const cleanName = String(catName || '').trim().slice(0, 6);
  const nameTag = cleanName ? `「${cleanName}」` : '';
  const style = resolveStyleText(styleId, customStyle, 16);
  const poseText = POSE_SLOTS.filter((p) => p.batch === bIdx).map((c) => `${c.corner}${c.desc}`).join('；');
  const pickedPhotos = selectReferencePhotosForBatch({
    batchIndex: bIdx,
    refPhotos,
    userPhotoImg: (!refPhotos?.length && hasPhoto) ? true : null,
    hasLockedRef,
    requireImg: false,
  });
  const effHasPhoto = Boolean(hasPhoto || pickedPhotos.length > 0);
  const lead = (bIdx > 0 && hasLockedRef)
    ? `严格按参考图锁定同一只猫${nameTag}的脸型毛色、头身比与左右花纹，画2×2四格全身图（${style}）：`
    : (effHasPhoto
      ? `左图仅参考画风比例，按右侧真照还原${nameTag || '猫咪'}毛色眼色与左右花纹，画2×2四格全身图（${style}）：`
      : `参考附图头身比例，画同一只${nameTag || '猫咪'}2×2四格全身动作图（${style}）：`);
  const ruleClause = ensurePeriod(meta.promptRule);
  const photoClause = buildPhotoRestoreClause(pickedPhotos, { batchIndex: bIdx, hasLockedRef });
  return `${lead}${poseText}。${ruleClause}${photoClause}${formatTraitClause(traits)}背景硬要求：${CHROMA_BG_RULE}，四格留宽间距防粘连，无分割线、无边框、无文字水印，双耳四爪尾巴完整不裁切。`;
}

export function buildSinglePosePrompt({ catName = '', styleId = 'dahei', customStyle = '', traits = '', hasPhoto = false, refPhotos = [] } = {}) {
  const cleanName = String(catName || '').trim().slice(0, 6);
  const subject = cleanName ? `「${cleanName}」猫咪` : '猫咪';
  const style = resolveStyleText(styleId, customStyle, 16);
  const pickedPhotos = selectReferencePhotosForBatch({
    batchIndex: 0,
    refPhotos,
    userPhotoImg: (!refPhotos?.length && hasPhoto) ? true : null,
    hasLockedRef: false,
    requireImg: false,
  });
  const effHasPhoto = Boolean(hasPhoto || pickedPhotos.length > 0);
  const head = effHasPhoto
    ? `对照参考图还原${subject}毛色、眼色与花纹，${style}，只画1张正面乖巧端坐全身图。`
    : `只画1张${subject}正面乖巧端坐全身图：${style}。`;
  const photoClause = buildPhotoRestoreClause(pickedPhotos, { batchIndex: 0, hasLockedRef: false });
  return `${head}${photoClause}${formatTraitClause(traits)}双耳四爪尾巴完整居中不裁切，背景硬要求：${CHROMA_BG_RULE}，无边框无文字水印。`;
}

export const buildSingleCatPrompt = buildSinglePosePrompt;

export function buildSingleCellPrompt({ cellIndex = 0, styleId = 'dahei', customStyle = '', traits = '', refPhotos = [] } = {}) {
  const slot = POSE_SLOTS[Math.max(0, Math.min(POSE_SLOTS.length - 1, Number(cellIndex) || 0))] || POSE_SLOTS[0];
  const style = resolveStyleText(styleId, customStyle, 16);
  const extra = ensurePeriod(slot.extraRule);
  const pickedPhotos = selectReferencePhotosForBatch({
    batchIndex: slot.batch,
    refPhotos,
    hasLockedRef: slot.batch > 0,
    requireImg: false,
  });
  const photoClause = buildPhotoRestoreClause(pickedPhotos, { batchIndex: slot.batch, hasLockedRef: slot.batch > 0 });
  return `锁定参考图同一只猫毛色花纹与头身比例，${style}，只画1只全身「${slot.singleDesc}」。${extra}${photoClause}${formatTraitClause(traits)}双耳四爪尾巴完整不裁切，背景硬要求：${CHROMA_BG_RULE}，无边框无文字水印。`;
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

function formatPhotoCardTitle(tag = '', posPrefix = '') {
  const prefix = posPrefix ? `${posPrefix}：` : '';
  if (tag === 'right') return `${prefix}右侧身真照参考（还原右侧毛色斑块）`;
  if (tag === 'left') return `${prefix}左侧身真照参考（还原左侧毛色斑块）`;
  if (tag === 'closeup') return `${prefix}面部特写真照参考（还原眼色与面部细节）`;
  if (tag === 'front') return `${prefix}正脸真照参考（还原脸型与正面花纹）`;
  return `${prefix}自家猫咪照片（还原不对称花纹与眼色）`;
}

export function composeReferencePngDataUrl({ batchIndex = 0, catName = '', demoImg = null, userPhotoImg = null, userPhotos = [], refPhotos = [], lockedFrames = [], batch1Imgs = [] } = {}) {
  const fallbackLabels = ['正面端坐基准', '神态脸型基准', '姿态比例基准', '花纹细节基准'];
  const normLocked = (lockedFrames.length > 0 ? lockedFrames : batch1Imgs.map((img, i) => ({ img, label: fallbackLabels[i] || '角色锁定基准' }))).filter((x) => x && x.img);
  const hasLocked = batchIndex > 0 && normLocked.length >= 1;
  const pickedPhotos = selectReferencePhotosForBatch({
    batchIndex,
    userPhotos: userPhotos.length > 0 ? userPhotos : refPhotos,
    userPhotoImg,
    hasLockedRef: hasLocked,
    requireImg: true,
  });
  const font = '-apple-system, BlinkMacSystemFont, "PingFang SC", "Microsoft YaHei", sans-serif';
  const cv = document.createElement('canvas');

  if (batchIndex > 0 && normLocked.length >= 2) {
    cv.width = 840; cv.height = 888;
    const ctx = cv.getContext('2d');
    ctx.imageSmoothingEnabled = true; ctx.imageSmoothingQuality = 'high';
    ctx.fillStyle = '#F6F5F1'; ctx.fillRect(0, 0, cv.width, cv.height);
    ctx.fillStyle = '#171715'; ctx.font = `600 20px ${font}`;
    const supp = pickedPhotos[0] || null;
    const titleSuffix = supp
      ? '角色花纹锁定与真照细节参考图（画风严格按2D成品）'
      : '角色花纹与比例锁定参考图（请保持同一只猫）';
    ctx.fillText(`${String(catName || '').trim() || '当前猫咪'} · ${titleSuffix}`, 36, 44);
    for (let i = 0; i < 4; i++) {
      const useSupp = Boolean(supp && i === 3);
      const item = useSupp
        ? { img: supp.img, label: formatPhotoCardTitle(supp.tag) }
        : (normLocked[i] || normLocked[i % normLocked.length]);
      const [bx, by, bw, bh] = [36 + (i % 2) * 396, 68 + Math.floor(i / 2) * 400, 372, 382];
      drawCard(ctx, bx, by, bw, bh, 18);
      drawContain(ctx, item.img, bx, by + 10, bw, bh - 44, useSupp ? 16 : 22);
      ctx.fillStyle = useSupp ? '#171715' : '#52514B';
      ctx.font = `${useSupp ? '600' : '500'} 14px ${font}`;
      ctx.fillText(item.label || fallbackLabels[i], bx + 18, by + bh - 16);
    }
    return cv.toDataURL('image/png');
  }

  const anchorImg = (batchIndex > 0 && normLocked[0]?.img) ? normLocked[0].img : demoImg;
  const leftLabel = (batchIndex > 0 && normLocked[0]?.img) ? '左：已就位成品（锁定画风与头身比）' : '左：画风与坐姿比例示范（仅参考画风）';

  if (pickedPhotos.length >= 2) {
    cv.width = 1260; cv.height = 520;
    const ctx = cv.getContext('2d');
    ctx.imageSmoothingEnabled = true; ctx.imageSmoothingQuality = 'high';
    ctx.fillStyle = '#F6F5F1'; ctx.fillRect(0, 0, cv.width, cv.height);
    drawCard(ctx, 28, 32, 388, 456, 18);
    ctx.fillStyle = '#52514B'; ctx.font = `600 15px ${font}`;
    ctx.fillText(leftLabel, 46, 66);
    drawContain(ctx, anchorImg, 40, 82, 364, 390, 22);

    const posNames = ['中', '右'];
    pickedPhotos.slice(0, 2).forEach((ph, idx) => {
      const bx = 436 + idx * 408;
      drawCard(ctx, bx, 32, 388, 456, 18);
      ctx.fillStyle = '#171715'; ctx.font = `600 15px ${font}`;
      ctx.fillText(formatPhotoCardTitle(ph.tag, posNames[idx]), bx + 18, 66);
      drawContain(ctx, ph.img, bx + 12, 82, 364, 390, 16);
    });
    return cv.toDataURL('image/png');
  }

  if (pickedPhotos.length === 1) {
    const ph = pickedPhotos[0];
    cv.width = 920; cv.height = 520;
    const ctx = cv.getContext('2d');
    ctx.imageSmoothingEnabled = true; ctx.imageSmoothingQuality = 'high';
    ctx.fillStyle = '#F6F5F1'; ctx.fillRect(0, 0, cv.width, cv.height);
    drawCard(ctx, 32, 32, 412, 456, 18);
    ctx.fillStyle = '#52514B'; ctx.font = `600 16px ${font}`;
    ctx.fillText(leftLabel, 52, 66);
    drawContain(ctx, anchorImg, 44, 82, 388, 390, 24);
    drawCard(ctx, 476, 32, 412, 456, 18);
    ctx.fillStyle = '#171715'; ctx.font = `600 16px ${font}`;
    ctx.fillText(formatPhotoCardTitle(ph.tag, '右'), 496, 66);
    drawContain(ctx, ph.img, 488, 82, 388, 390, 18);
    return cv.toDataURL('image/png');
  }

  cv.width = 520; cv.height = 540;
  const ctx = cv.getContext('2d');
  ctx.imageSmoothingEnabled = true; ctx.imageSmoothingQuality = 'high';
  ctx.fillStyle = '#FFFFFF'; ctx.fillRect(0, 0, cv.width, cv.height);
  ctx.fillStyle = '#52514B'; ctx.font = `600 16px ${font}`;
  ctx.fillText('全身头身比示范（完整露出双耳四爪与尾巴）', 32, 42);
  drawContain(ctx, anchorImg, 28, 58, 464, 454, 24);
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
