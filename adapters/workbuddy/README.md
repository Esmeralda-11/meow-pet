# MeowPet × WorkBuddy 联动说明

## 接入方式

1. **在猫咪工坊一键接入（推荐）**：双击运行 `MeowPet`（macOS 为 `MeowPet.app`，Windows 为 `MeowPet.exe`），打开猫咪工坊（`http://127.0.0.1:17920/workshop`）进入「设置 → AI 助手联动」，点击 **WorkBuddy** 右侧的 **「一键接入」**（会自动备份并合并 `~/.workbuddy/mcp.json`），并确认同一面板下的 **「AI 伴读提醒」** 开关保持开启（默认已开启）。
2. **手动配置**：在客户端配置中将 MCP 命令指向本机 `MeowPet` 可执行文件绝对路径、参数填 `["mcp"]`（参考同目录 `mcp-snippet.json`）；如需生命周期状态同步钩子，命令填 `MeowPet hook <事件名> --source workbuddy`，并确认工坊「AI 伴读提醒」开关处于开启状态。

## 支持的功能

1. **自然语言多猫同屏**：用日常口语让 WorkBuddy 调用 `meow_pet_switch_cat`（支持编排模式 `mode`: `primary` 切换主伴读猫、`add` 增量追加同屏副猫、`replace` 清场只留单猫、`remove` 让某只猫下桌）。
2. **用照片做自家小猫与安静伴读**：把猫咪照片发给 WorkBuddy 优先生成 `#FF00FF` 纯品红底全身图直接去底上桌，或调用 `meow_pet_open_workshop` 进工坊按 16 动作（最高 40 格）分批制作。详见 `adapters/SHARED-SKILL.md`。
