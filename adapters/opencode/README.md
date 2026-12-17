# MeowPet × OpenCode 联动说明（JSONC `mcp` + `AGENTS.md`）

OpenCode 的 MCP 配置结构与其他客户端有两处关键差异：
1. 配置文件 `~/.config/opencode/opencode.json`（支持带注释的 JSONC）顶层键名为 `"mcp"`（而非 `"mcpServers"`），服务项采用 `"type": "local"`、命令数组 `"command": ["<MeowPet路径>", "mcp"]`、启用开关 `"enabled": true` 与环境变量表 `"environment"`。
2. 状态同步由同目录下的全局规则文件 `~/.config/opencode/AGENTS.md` 中的锚点区块驱动，仅在 4 个关键节点调用 `meow_pet_notify`。

## 一、在猫咪工坊一键接入（推荐）

1. 启动 `MeowPet`（macOS 为 `MeowPet.app`，Windows 为 `MeowPet.exe`）。
2. 打开「猫咪工坊 → 设置 → AI 助手联动」（`http://127.0.0.1:17920/workshop`），点击 **OpenCode** 右侧的 **「一键接入」**。
   - 程序会自动备份并解析（支持保留已有字段、自动剥离 JSONC 注释后安全合并）`~/.config/opencode/opencode.json`，同时在 `~/.config/opencode/AGENTS.md` 写入带 `<!-- >>> meowpet-companion >>> -->` 锚点的四节点伴读协议；断开时仅清理对应锚点与 `mcp.meowpet` 条目。
3. 确认同一面板下的 **「AI 伴读提醒」** 开关保持开启（默认已开启，可按需勾选「头顶气泡文字」或「待命时也常驻状态标签」）。

## 二、手动配置（`opencode.json` + `AGENTS.md`）

1. **合并 MCP 配置**：参考同目录 `opencode.jsonc`，合并至 `~/.config/opencode/opencode.json`（Windows 为 `%USERPROFILE%\.config\opencode\opencode.json`），将 `command` 数组首项替换为本机 `MeowPet` 可执行文件绝对路径。
2. **追加伴读规则锚点**：将同目录 `AGENTS.md` 的锚点区块追加至 `~/.config/opencode/AGENTS.md`。

## 三、多猫同屏与照片制猫

接入后可在 OpenCode 对话中调用 `meow_pet_switch_cat`（支持中文昵称 `name` 与编排模式 `mode`: `primary` / `add` / `replace` / `remove`）实现多只小猫同屏陪伴，或调用 `meow_pet_import_sheet` 导入猫咪照片上桌。完整工具与生图规范见 `adapters/SHARED-SKILL.md`。
