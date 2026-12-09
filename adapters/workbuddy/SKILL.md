---
name: meow-pet
description: 控制喵宠桌面伴侣，并用 WorkBuddy 自带生图额度将猫咪照片生成全身立绘或 8x11 精灵图、一键抠图入库上桌。
---

# 喵宠（MeowPet）WorkBuddy 专属技能

当用户希望操控桌面猫宠，或发来猫咪照片想定制专属桌面猫咪时，按以下流程执行。

## 一、用 WorkBuddy 自带额度给照片做猫宠并一键上桌

1. **确认布局与昵称**：
   - 默认采用单张全身立绘速成布局 `single-image`（省额度且单次出图最稳）；若用户需要 16 方向眼神注视与双向独立奔跑整表直出，采用完整 88 格布局 `codex-v2-8x11`（8 列 × 11 行，尺寸 `1536×2288`）。
   - 记录猫咪中文昵称（初始纪念猫「大黑」支持自由管理，新建猫咪建议存入 `my-cats` 分组）。
2. **参照内置「大黑」排版免费生图**：
   - 读取内置示范精灵图 `assets/templates/dahei/spritesheet.webp` 作为画风与网格基准，结合用户上传的猫咪照片，直接调用 WorkBuddy 自带生图能力输出纯白底（色值 `#FFFFFF`）动作图：
     - 严禁画网格线、文字编号、投影与水印，每格猫咪脚底对齐同一水平基准线并留出约 8% 留白；
     - 完整 88 格布局 `codex-v2-8x11`：严格对齐内置示范猫 `dahei` 的 11 行动作与顺时针 16 方向眼神。
3. **一键抠图入库上桌**：
   - 生图保存到本地后，立即调用精灵图一键入库工具 `meow_pet_import_sheet`（传入本地图片路径参数 `imagePath`、猫咪昵称参数 `name`、布局参数 `layout` 与抠图开关参数 `cutout: true`）热加载上桌。

## 二、标准控制工具

- 启动唤醒工具 `meow_pet_start`、状态查询工具 `meow_pet_state`、猫咪列表工具 `meow_pet_list_cats`、猫咪切换工具 `meow_pet_switch_cat`、气泡通知工具 `meow_pet_notify`、精灵图导入工具 `meow_pet_import_sheet`、打开工坊工具 `meow_pet_open_workshop`。
