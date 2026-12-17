# MeowPet AI 客户端适配器与接入总览（8 大客户端）

主程序 `MeowPet` 单文件内置了标准输入输出模型上下文协议服务（子命令 `MeowPet mcp`）与极速生命周期钩子处理器（子命令 `MeowPet hook <事件名> --source <客户端标识>`），零 Python / 零 Node.js 运行时依赖。

普通用户推荐直接在「猫咪工坊 → 设置 → AI 助手联动」（`http://127.0.0.1:17920/workshop`）点击对应客户端右侧的 **「一键接入」**（自动备份原配置，支持一键无损断开；同一面板下的 **「AI 伴读提醒」** 开关默认已开启，按需勾选头顶气泡或状态标签即可）。开发者或自定义路径环境可参照下表与对应子目录手动配置。

## 8 个受支持客户端配置对照表

| 客户端 | 客户端标识 `source` | 接入模式 | 默认配置文件路径（相对于用户主目录 `~` 或 `%USERPROFILE%`） | 状态同步与控制机制 | 说明目录 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **Antigravity** | `antigravity` | 原生插件 `plugin` | `.gemini/config/plugins/meow-pet/` | `plugin.json` + MCP 配置 + `hooks.json`（含三层工具钩子） | [`adapters/antigravity/`](./antigravity/) |
| **Claude Code** | `claude-code` | 三层钩子 `hook` | `.claude/settings.json` | 六事件三层结构 `hooks`（`Event -> matcher -> hooks`），可选配 MCP | [`adapters/claude-code/`](./claude-code/) |
| **Cursor** | `cursor` | MCP + 钩子 `mcp` | `.cursor/mcp.json` + `.cursor/hooks.json` | 标准 `mcpServers.meowpet` + `version: 1` 六事件扁平钩子 | [`adapters/cursor/`](./cursor/) |
| **OpenCode** | `opencode` | JSONC MCP `mcp` | `.config/opencode/opencode.json` + `AGENTS.md` | 顶层 `"mcp"` 本地命令数组（支持 JSONC）+ `AGENTS.md` 伴读锚点 | [`adapters/opencode/`](./opencode/) |
| **Codex** | `codex` | TOML MCP `mcp` | `.codex/config.toml` + `.codex/AGENTS.md` | `[mcp_servers.meowpet]` 锚点块 + `AGENTS.md` 四节点伴读锚点 | [`adapters/codex/`](./codex/) |
| **Qoder** | `qoder` | 标准 MCP `mcp` | `.qoder/mcp.json` | 标准 JSON `mcpServers.meowpet` + 四节点伴读通知 | [`adapters/qoder/`](./qoder/) |
| **WorkBuddy** | `workbuddy` | 标准 MCP `mcp` | `.workbuddy/mcp.json` | 标准 JSON `mcpServers.meowpet` + 自然语言多猫与制猫交互 | [`adapters/workbuddy/`](./workbuddy/) |
| **豆包** | `doubao` | 接力引导 `guide` | 工坊一键复制零占位符接力指令 | 桌面/办公版走 MCP 或本地 `/api/event`；网页版生图粘贴回工坊 | [`adapters/doubao/`](./doubao/) |

## 公共核心技能与多猫同屏规范

- 照片制猫底色红线、7 个内置 MCP 工具参数与多猫同屏编排工具 `meow_pet_switch_cat`（编排模式 `mode`: `primary` / `add` / `replace` / `remove`）统一维护于公共核心规范 `adapters/SHARED-SKILL.md`。
- 各客户端子目录下的技能文件 `SKILL.md` 仅聚焦对应宿主的配置差异、钩子边界与交互要点，避免跨目录重复维护。
