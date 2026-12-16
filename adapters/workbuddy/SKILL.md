---
name: meow-pet
description: WorkBuddy 桌面办公宿主专属桌宠技能：面向日常办公自然语言交互的多猫同屏点名、轻量提醒与零门槛工坊引导。
---

# MeowPet WorkBuddy 宿主技能

通用照片生图参数、7 个 MCP 工具底层字段与四节点伴读协议统一见公共核心规范 `../SHARED-SKILL.md`，本文件仅说明 WorkBuddy 办公助手环境的宿主差异。

## 一、WorkBuddy 办公宿主交互特点

1. **配置识别与多包名兼容**：
   - WorkBuddy（支持 `WorkBuddy.app` 与 `WorkBuddy AI.app`）读取 `~/.workbuddy/mcp.json`（Windows 为 `%USERPROFILE%\.workbuddy\mcp.json`）下的 `mcpServers.meowpet` 条目，默认携带 `MEOW_PET_CLIENT="workbuddy"`。
2. **面向非技术办公用户的无感引导**：
   - WorkBuddy 用户多为日常文档与办公人群，回复中避免暴露底层 JSON 字段或命令行术语：当用户想做走路、玩毛线等完整动作猫宠时，直接调用 `meow_pet_open_workshop`（`tab: "create"`）为其弹出浏览器工坊；当桌宠未启动时先调用 `meow_pet_start` 自动唤醒。
   - 处理长文档审阅或批量办公任务时，仅在开篇思考、阶段推进、需人工确认和完成收尾四个节点用通俗短句调用 `meow_pet_notify`。

## 二、自然语言多猫同屏点名（`meow_pet_switch_cat`）

当用户用日常口语调整桌角猫咪阵容时，先用 `meow_pet_list_cats` 核对已有昵称，再映射到 `meow_pet_switch_cat` 的 `mode` 参数：
- “让某只猫来当领头/主猫” → `mode: "primary"`（默认，增量上桌并接管气泡，老伙伴不退场）
- “把另一只猫也叫出来一起陪我办公” → `mode: "add"`（增量同屏多养一只副猫，主猫不变）
- “桌面上只留这一只猫” → `mode: "replace"`（清场替换，其余猫咪下桌）
- “让某只猫先回去睡觉” / “开会先藏一下猫” → 分别传 `mode: "remove"`（至少留 1 只）或 `petHidden: true`
