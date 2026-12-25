# MeowPet Antigravity 协同说明

1. **安静陪伴，关键节点强提醒**：日常读写、命令与交互工具（如 `ask_question`）状态已由配置 `hooks.json` 自动同步，不要在每一步都重复调用 `meow_pet_notify`；但当**需要用户审批方案、做选择，或以文字向用户提问并等待回复才能继续**（且未通过 `ask_question` 等交互工具提问）时，务必调用 `meow_pet_notify(status="ATTENTION", alertLevel="amber", text="简短说明待确认或待回答的问题")` 触发桌宠待确认提醒；长耗时任务完成或用户主动互动时发送简短中文气泡即可。
2. **多猫同屏与照片制猫**：多猫同屏编排（`meow_pet_switch_cat` 的编排模式 `mode`: `primary` / `add` / `replace` / `remove`）与照片制猫流程请读取 `skills/meow-pet/SKILL.md` 及仓库公共核心规范 `adapters/SHARED-SKILL.md`（若插件已独立复制至 `~/.gemini/config/plugins/meow-pet/`，则以内置 MCP `tools/list` 返回的 7 个工具定义及本目录技能文件为准）。生图务必遵循用户指定通道（不擅自消耗内置配额），背景优先纯品红 `#FF00FF`，对话直出优先走单图速成 `single-image`，多动作精绘引导打开「猫咪工坊」（`meow_pet_open_workshop`）。
3. **公私隔离与内置「大黑」**：开源仓库仅包含内置纪念猫「大黑」（标识 `dahei`）；所有用户自定义猫咪与运行设置仅保存在本机数据目录（macOS 为 `~/.meow-pet/`，Windows 为 `%USERPROFILE%\.meow-pet\`），严禁写入公共代码仓库目录。
