---
name: meow-pet
description: Codex CLI 终端宿主专属桌宠技能：基于 TOML MCP 与 AGENTS.md 四节点伴读锚点协同控制多猫同屏与本地图片快导。
---

# MeowPet Codex 宿主技能

通用照片制猫规范（`#FF00FF` 纯色底、单图 `single-image` vs 工坊 16 动作精绘）与 7 个 MCP 工具完整参数统一引用公共核心规范 `../SHARED-SKILL.md`，本文件仅约定 Codex 终端环境的宿主差异。

## 一、Codex 终端宿主差异

1. **配置与伴读触发机制**：
   - Codex 通过配置文件 `~/.codex/config.toml` 中的 `[mcp_servers.meowpet]` 表挂载子命令 `MeowPet mcp`，不依赖独立 JSON 钩子文件。
   - 状态同步由 `~/.codex/AGENTS.md` 中的 `meowpet-companion` 锚点驱动：仅在开始推理（`THINKING`）、关键命令切换（`WORKING`）、高危命令待确认（`ATTENTION` + `alertLevel: "amber"|"terracotta"`）与任务收尾（`DONE`）四个节点调用 `meow_pet_notify`，避免刷屏。
2. **命令行图片落盘与仓库隔离**：
   - 在终端工作区处理用户给出的猫咪图片时，中间产物一律写入操作系统临时目录（`$TMPDIR` 或 `%TEMP%`），调用 `meow_pet_import_sheet` 入库后立即清理临时文件，严禁污染当前 Git 工作树。

## 二、终端多猫同屏指令映射（`meow_pet_switch_cat`）

支持多只猫咪同屏或跨屏自由活动（仅主猫冒泡展示 Codex 任务进度），按用户指令选择 `meow_pet_switch_cat` 的编排模式 `mode`：
- 切换主伴读猫但保留同屏伙伴：`mode: "primary"`（默认）+ `name`
- 多叫一只副猫上桌陪写代码：`mode: "add"` + `name`
- 清退其他猫咪只留单猫专注办公：`mode: "replace"` + `name`
- 让某只副猫下桌或临时隐藏全员：`mode: "remove"`（保底留 1 只）或 `petHidden: true`
