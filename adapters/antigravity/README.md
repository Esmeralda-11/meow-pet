# MeowPet × Antigravity 原生插件说明

## 目录结构

- 插件清单 `plugin.json`：声明插件标识 `meow-pet`、MCP 配置路径 `./mcp_config.json` 与生命周期钩子 `./hooks.json`（无外部图标文件依赖，与桌面端一键写入器保持一致）。
- MCP 服务配置 `mcp_config.json`：通过子命令 `MeowPet mcp` 提供桌宠唤醒、多猫同屏编排、气泡通知与图片导入工具（工坊一键接入会同步写入 `.mcp.json`）。
- 生命周期钩子 `hooks.json`：通过 `meow-pet-lifecycle` 监听 `SessionStart`、`PreInvocation`、`PreToolUse`（三层 `matcher` 结构）、`PostToolUse`（三层 `matcher` 结构）、`PostInvocation` 与 `Stop` 六类事件。
- 协同规则 `rules/AGENTS.md` 与技能说明 `skills/meow-pet/SKILL.md`：约定安静伴读原则、照片制猫步骤与多猫同屏编排模式。

## 接入方式

1. **猫咪工坊一键接入（推荐）**：启动 `MeowPet`，打开「猫咪工坊 → 设置 → AI 助手联动」，点击 Antigravity 右侧的 **「一键接入」**，程序会自动将本机真实可执行文件路径写入 `~/.gemini/config/plugins/meow-pet/` 并备份原配置；确认同一面板下的 **「AI 伴读提醒」** 开关保持开启（默认已开启，可按需勾选「头顶气泡文字」或「待命时也常驻状态标签」）。
2. **手动配置**：将本目录复制到 `~/.gemini/config/plugins/meow-pet/`，把 `mcp_config.json` 与 `hooks.json` 中的 `MeowPet` 替换为本机可执行文件绝对路径（macOS 默认 `/Applications/MeowPet.app/Contents/MacOS/MeowPet`），并将替换好路径的 `mcp_config.json` 同步复制一份为 `.mcp.json`，同时确认工坊「AI 伴读提醒」开关处于开启状态。
