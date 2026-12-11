---
name: meow-pet
description: 控制 MeowPet 桌面小猫，并将猫咪照片生成纯色底全身图直接去底上桌，或引导打开工坊制作 16 动作精绘猫宠。
---

# MeowPet WorkBuddy 技能

当用户希望控制桌面小猫，或发来猫咪照片想定制专属桌面猫咪时，按以下步骤处理。

## 一、把猫咪照片做成桌面小猫

1. **确认方式与昵称**：
   - 对话内直出优先选 **单图速成（`layout: "single-image"`）**：1 张干净全身图即可上桌呼吸陪伴，支持拖拽换位、手动放上窗口顶边与摸头冒爱心（单图模式不会硬滑冰）。
   - 需要完整走路、玩毛线、跟鼠标转头与 4 段跳跃动作时，调用 `meow_pet_open_workshop` 打开本机「猫咪工坊」，走 16 动作分批精绘（核心 4+4+8 格 + 5 项可选扩展，未上传的动作不会触发）。
   - 记录猫咪中文昵称；临时图请保存在系统临时目录，入库后的猫咪由程序自动保存到本机 `~/.meow-pet/packs/`（不要在仓库目录内创建分组目录）。
2. **生图规范**：
   - 结合用户猫咪照片绘制全身坐姿立绘，背景优先干净纯品红 `#FF00FF`（或与毛色反差大的纯色底，避免浅色/白猫用白底被抠穿）；
   - 不要画网格线、白边贴纸框、编号文字、地面阴影或水印，四周留约 8% 空白。
3. **导入上桌**：
   - 落盘后调用 `meow_pet_import_sheet`（传入 `imagePath`、`name`、`layout: "single-image"` 与 `cutout: true`），自动去底、统一大小并换上桌面。

## 二、常用桌宠控制工具

- `meow_pet_start`、`meow_pet_state`、`meow_pet_list_cats`、`meow_pet_switch_cat`、`meow_pet_notify`、`meow_pet_import_sheet`、`meow_pet_open_workshop`。
