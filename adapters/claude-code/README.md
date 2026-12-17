# MeowPet × Claude Code 联动说明（三层 Hooks 配置）

Claude Code 采用**三层钩子结构**（`hooks.<事件名> -> [{ matcher, hooks: [{ type, timeout, command }] }]`）上报会话、工具与权限确认生命周期事件。

## 一、在猫咪工坊一键接入（推荐）

1. 启动 `MeowPet`（macOS 为 `MeowPet.app`，Windows 为 `MeowPet.exe`）。
2. 打开「猫咪工坊 → 设置 → AI 助手联动」（`http://127.0.0.1:17920/workshop`），点击 **Claude Code** 右侧的 **「一键接入」**。
   - 程序会自动备份原有的用户配置文件 `~/.claude/settings.json`（Windows 为 `%USERPROFILE%\.claude\settings.json`），无损合并以下 6 个事件的三层钩子，随时可一键无损断开。
3. 确认同一面板下的 **「AI 伴读提醒」** 开关保持开启（默认已开启，可按需勾选「头顶气泡文字」或「待命时也常驻状态标签」）。

## 二、手动配置三层 Hooks（`~/.claude/settings.json`）

将同目录 `settings-hooks.json` 合并进 `~/.claude/settings.json`（Windows 为 `%USERPROFILE%\.claude\settings.json`），将 `/Applications/MeowPet.app/Contents/MacOS/MeowPet` 替换为本机可执行文件绝对路径（Windows 写入 JSON 时请转义双引号与双反斜杠，例如 `"\"D:\\Apps\\MeowPet\\MeowPet.exe\" hook PreToolUse --source claude-code"`）：

- 覆盖的 6 个生命周期事件：`SessionStart`、`PreToolUse`、`PostToolUse`、`PermissionRequest`、`Notification`、`Stop`。
- 每个事件均采用三层结构：顶层事件数组 → 匹配器对象 `{"matcher": ".*", "hooks": [...]}` → 命令对象 `{"type": "command", "timeout": 5, "command": "\"<MeowPet路径>\" hook <事件名> --source claude-code"}`。
- 桌宠未运行时钩子会在毫秒级静默退出并返回 `0`，绝不阻塞终端对话。

## 三、可选接入 MCP 工具（对话点名多猫同屏与照片制猫）

若还希望在 Claude Code 对话中直接点名编排多只桌面小猫（`meow_pet_switch_cat` 支持编排模式 `mode`: `primary` / `add` / `replace` / `remove`）或导入照片制猫，可在终端注册内置 MCP 服务：

```bash
claude mcp add meowpet -s user -e MEOW_PET_CLIENT=claude-code -e MEOW_PET_PORT=17920 -- "/Applications/MeowPet.app/Contents/MacOS/MeowPet" mcp
```

完整工具参数与多猫同屏玩法见上级目录 `adapters/SHARED-SKILL.md`。
