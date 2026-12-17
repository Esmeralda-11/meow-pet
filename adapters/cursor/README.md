# MeowPet × Cursor 联动说明（MCP + 单文件 Hooks）

Cursor 同时支持**标准 MCP 工具**（`~/.cursor/mcp.json`）与**扁平生命周期钩子**（`~/.cursor/hooks.json`）：前者用于在对话中点名编排多猫同屏、发送气泡或用照片制猫，后者用于零打扰自动同步工具执行、终端命令与收尾状态。

## 一、在猫咪工坊一键接入（推荐）

1. 启动 `MeowPet`（macOS 为 `MeowPet.app`，Windows 为 `MeowPet.exe`）。
2. 打开「猫咪工坊 → 设置 → AI 助手联动」（`http://127.0.0.1:17920/workshop`），点击 **Cursor** 右侧的 **「一键接入」**。
   - 程序会自动备份并无损合并 `~/.cursor/mcp.json` 与 `~/.cursor/hooks.json`（Windows 为 `%USERPROFILE%\.cursor\` 下同名文件），保留原有其他服务与钩子，随时可一键无损移除。
3. 确认同一面板下的 **「AI 伴读提醒」** 开关保持开启（默认已开启，可按需勾选「头顶气泡文字」或「待命时也常驻状态标签」）。

## 二、手动配置（`mcp.json` + `hooks.json`）

1. **合并 MCP 配置（`~/.cursor/mcp.json`）**：参考同目录 `mcp-snippet.json`，将 `command` 指向本机 `MeowPet` 可执行文件绝对路径（macOS 默认 `/Applications/MeowPet.app/Contents/MacOS/MeowPet`）。
2. **合并生命周期钩子（`~/.cursor/hooks.json`）**：参考同目录 `hooks.json`，顶层包含版本号 `"version": 1` 与扁平钩子表 `"hooks"`，覆盖 `preToolUse`、`postToolUse`、`postToolUseFailure`、`beforeShellExecution`、`afterShellExecution` 与 `stop` 六个事件（注意与 Claude Code 的三层 `matcher` 结构不同，Cursor 钩子项直接为 `{"command": "..."}` 对象）。

## 三、支持的功能

- **多猫同屏编排**：在 Cursor 对话中调用 `meow_pet_switch_cat`（支持中文昵称 `name` 与编排模式 `mode`: `primary` 设为主猫、`add` 增量追加同屏副猫、`replace` 清场仅留单猫、`remove` 指定下桌）。
- **照片制猫与安静伴读**：发一张猫咪照片生成 `#FF00FF` 纯品红底全身图直接去底上桌，或进工坊制作 16 动作精绘（最高 40 格）。完整规范见 `adapters/SHARED-SKILL.md`。
