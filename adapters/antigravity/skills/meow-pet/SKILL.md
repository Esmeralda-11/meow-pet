---
name: meow-pet
description: Antigravity 原生桌宠技能：控制桌面多猫同屏编排、按需发送气泡、打开猫咪工坊，并按用户指定通道将猫咪照片做成桌面猫宠。
---

# MeowPet Antigravity 技能

公共制猫底色红线、完整 MCP 工具契约与四节点伴读协议统一见仓库公共核心规范 `adapters/SHARED-SKILL.md`（仓库内相对路径 `../../../SHARED-SKILL.md`；若本插件已独立复制至 `~/.gemini/config/plugins/meow-pet/`，请直接以内置 MCP `tools/list` 返回的 7 个工具参数定义及本文件规则为准）。在 Antigravity 插件环境下执行时，遵循以下宿主专属规则：

## 一、Antigravity 宿主专属边界

1. **钩子已接管状态，克制调用气泡**：插件目录中的生命周期钩子 `hooks.json`（`meow-pet-lifecycle`）已自动同步会话与工具执行状态；对话过程中不要每一步重复调用气泡工具 `meow_pet_notify`，仅在长耗时任务完成、等待用户拍板或用户主动与桌宠互动时发送简短中文气泡。
2. **尊重生图通道配额**：用户发来猫咪照片制作桌宠时，优先按用户指定的生图方式处理（未明确要求时不要擅自消耗客户端内置生图额度）。
   - 对话直出首选单图速成（调用导入工具 `meow_pet_import_sheet`，传入布局 `layout: "single-image"`，内置自动抠底对齐无需额外传 `cutout`，纯品红 `#FF00FF` 或高反差纯色底，临时文件写系统临时目录）。
   - 需要流畅走路、玩毛线、跟鼠标转头或 4 段跳跃时，调用打开工坊工具 `meow_pet_open_workshop`（`tab: "create"`）引导分批完成 16 动作精绘（最高 40 格）。

## 二、多猫同屏编排玩法（`meow_pet_switch_cat`）

先调用清单工具 `meow_pet_list_cats` 核对本机猫咪的在桌状态 `onDesk` 与主猫标记 `isPrimary`，再按用户意图向编排工具 `meow_pet_switch_cat` 传入中文昵称 `name`（或 `packId` + `variantId`）与编排模式 `mode`：

- `mode: "primary"`（默认）：将目标猫请上桌并设为**主猫**（负责接收 Antigravity 伴读气泡），保留其余已在桌小猫继续同屏陪伴。
- `mode: "add"`：增量追加一只**副猫**上桌同屏走动或趴在窗口顶边，不改变当前主猫。
- `mode: "replace"`：清场替换，让其他在桌小猫下桌，仅留目标猫独自在桌并设为主猫。
- `mode: "remove"`：让指定小猫下桌休息（桌面保底至少保留 1 只猫）；如需整体隐藏或唤出全部桌面小猫，传入 `petHidden: true` / `false`。
