---
name: meow-pet
description: Qoder / QoderWake IDE 宿主专属桌宠技能：基于 ~/.qoder/mcp.json 标准连接实现编码伴读、IDE 内图片快导与多猫同屏切换。
---

# MeowPet Qoder 宿主技能

通用生图构图规范、完整 MCP 工具定义与四节点状态定义统一遵循公共核心规范 `../SHARED-SKILL.md`，本文件仅说明 Qoder IDE 环境的宿主特性。

## 一、Qoder IDE 宿主接入与协同要点

1. **配置挂载与伴读节奏**：
   - Qoder 通过用户级配置文件 `~/.qoder/mcp.json`（Windows 为 `%USERPROFILE%\.qoder\mcp.json`）中的 `mcpServers.meowpet` 条目启动 `MeowPet mcp`（环境变量 `MEOW_PET_CLIENT="qoder"`）。
   - 若用户未在 Qoder 中额外绑定命令钩子 `MeowPet hook <事件名> --source qoder`，请在长编码任务的四个关键阶段（`THINKING` / `WORKING` / `ATTENTION` / `DONE`）按需调用 `meow_pet_notify` 同步进度；已绑定命令钩子时无需重复发送过程气泡。
2. **IDE 会话内工作区洁净原则**：
   - 用户在 IDE 聊天栏拖入猫咪照片时，优先读取原图路径；若需调用生图工具合成单张立绘，务必输出到系统临时目录后再调 `meow_pet_import_sheet`，避免在当前打开的工程目录留下未跟踪图片。

## 二、IDE 编码桌面多猫编排（`meow_pet_switch_cat`）

多只猫咪可同时停留在编辑器窗口顶边或副屏陪伴写代码（仅主猫显示 Qoder 编码气泡）：
- `mode: "primary"`（默认）：把指定昵称 `name` 的猫咪请上桌并切换为主伴读猫，原在桌猫咪继续保留。
- `mode: "add"`：在不打断当前主猫的前提下，把另一只猫咪追加到桌面同屏作伴。
- `mode: "replace"`：收起其他在桌猫咪，仅留目标猫咪单独在场。
- `mode: "remove"`：将指定猫咪撤下桌面（桌面至少保留 1 只在场猫）。
