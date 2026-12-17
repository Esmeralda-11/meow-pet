# MeowPet × Codex 联动说明

## 接入方式

1. **在猫咪工坊一键接入（推荐）**：双击运行 `MeowPet`（macOS 为 `MeowPet.app`，Windows 为 `MeowPet.exe`），打开猫咪工坊（`http://127.0.0.1:17920/workshop`）进入「设置 → AI 助手联动」，点击 **Codex** 右侧的 **「一键接入」**。程序会自动备份并在 `~/.codex/config.toml` 写入带 `# >>> meowpet-mcp >>>` 锚点的服务配置，同时在 `~/.codex/AGENTS.md` 写入四节点伴读规则锚点；确认同一面板下的 **「AI 伴读提醒」** 开关保持开启即可（默认已开启）。
2. **手动配置**：参考同目录 `mcp-snippet.toml` 追加至 `~/.codex/config.toml`，将命令 `command` 指向本机 `MeowPet` 可执行文件绝对路径、参数设为 `["mcp"]`，并在 `~/.codex/AGENTS.md` 追加伴读规则（详见 `adapters/opencode/AGENTS.md` 同款锚点格式，来源改为 `codex`），确认工坊「AI 伴读提醒」开关处于开启状态。

## 支持的功能

1. **多猫同屏编排**：在对话中通过 `meow_pet_switch_cat` 点名猫咪中文昵称 `name` 并搭配编排模式 `mode`（`primary` 设为主伴读猫、`add` 增量追加同屏副猫、`replace` 清场只留单猫、`remove` 让指定猫下桌）。
2. **用照片做自家小猫与安静伴读**：发一张猫咪照片生成 `#FF00FF` 纯品红底全身图直接去底上桌，或进工坊按 16 动作（最高 40 格）分批精绘；伴读仅在思考、执行、待确认与完成四个关键节点轻量冒泡。详见 `adapters/SHARED-SKILL.md`。
