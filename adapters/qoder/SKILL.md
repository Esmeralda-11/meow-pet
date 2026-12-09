---
name: meow-pet
description: 控制喵宠桌面伴侣，并用 Qoder / QoderWake 自带 AI 额度给猫咪照片生成全身立绘或 8x11 精灵图、一键抠图上桌。
---

# 喵宠（MeowPet）Qoder 专属技能

当用户需要管理桌面猫宠，或上传猫咪照片想制作专属桌宠时，按以下流程自动完成。

## 一、用 Qoder 自带额度给照片做猫宠并一键上桌

1. **确认布局与昵称**：
   - 默认推荐单张全身立绘速成布局 `single-image`（省额度且最稳）；需要全套 16 方向眼神跟随与左右独立奔跑整表直出时，选用完整 88 格布局 `codex-v2-8x11`（8 列 × 11 行，分辨率 `1536×2288`）。
   - 记录猫咪中文昵称（初始纪念猫「大黑」支持自由管理，新建猫咪建议存入 `my-cats` 分组）。
2. **参照内置「大黑」标准网格生图**：
   - 读取内置示范模板精灵图 `assets/templates/dahei/spritesheet.webp` 锁定动作排版，结合用户猫咪照片，使用 Qoder 当前会话自带的生图能力输出纯白背景（色值 `#FFFFFF`）立绘或整张精灵图：
     - 不画网格线、编号文字、地面阴影与水印，每格只画一只完整猫且脚底水平对齐；
     - 完整 88 格布局 `codex-v2-8x11`：严格对应内置示范猫 `dahei` 的 11 行全动作与顺时针 16 方向眼神。
3. **一键抠图入库上桌**：
   - 将生成图片落盘后，立即调用精灵图一键入库工具 `meow_pet_import_sheet`，传入图片路径参数 `imagePath`、猫咪昵称参数 `name`、布局参数 `layout` 与抠图开关参数 `cutout: true`，自动去底并热加载上桌。

## 二、标准控制工具

- 启动唤醒工具 `meow_pet_start`、状态查询工具 `meow_pet_state`、猫咪清单工具 `meow_pet_list_cats`、猫咪切换工具 `meow_pet_switch_cat`、气泡通知工具 `meow_pet_notify`、精灵图导入工具 `meow_pet_import_sheet`、打开工坊工具 `meow_pet_open_workshop`。
