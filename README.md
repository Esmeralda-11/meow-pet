中文 | [English](./README.en.md)

# MeowPet

在电脑桌角养一只（或一窝同屏）陪你办公的小猫。你可以直接请出内置的小猫「大黑」，也可以把自家猫咪的照片变成会走、会跳、会蹭你鼠标的桌面伙伴。

不用会画画，也不用自己抠图或装 Python、Node.js 环境——支持 macOS 和 Windows，下载解压双击就能养。

## 它能做什么

- **单猫安静陪伴，或多猫同屏溜达**：默认 60 帧流畅显示，笔记本离电可一键切换 24 帧省电模式；猫咪静止或睡着时自动 0Hz 停绘，日常几乎不占资源。支持多只小猫同时在桌面或跨多块显示器各自走动、打盹；打开「跳上窗口顶边」后，它们还能趴到你正在看的浏览器或文档窗口顶边陪你。
- **顺手互动，不挡你干活**：摸摸头会眯眼冒爱心，按住后颈可以跨屏幕拎去任意位置，松手稳稳落地；可选 60 / 90 分钟喝水提醒、22–0 点催睡提醒。刚好挡住按钮时，按穿透快捷键 `⌥⇧W`（macOS）或 `Alt+Shift+W`（Windows）就能一键开启或解除鼠标穿透。
- **把自家小猫搬上桌面**：内置网页版「猫咪工坊」（关掉标签页即释放内存，不留多余后台），丰俭由人：
  - **30 秒单图速成**：贴进 1 张全身图就能直接上桌呼吸陪伴，支持拖拽换位、手动放上窗口顶边和摸头冒爱心（单图模式不会僵硬滑冰）。
  - **16 动作精绘（最高可扩展到 40 格）**：核心只需 3 批——静态陪伴 4 格、互动反馈 4 格、16:9 八格追蝶轻跑（共 16 格），就能拥有流畅的走动与陪伴动作；之后还能按需补画 5 项扩展（玩毛线 4 格、跟鼠标 4 向、斜角补齐 8 向张望、不对称花纹独立左走 8 格、4 段完整跳跃）。
- **用免费工具接力出图，贴回来全自动处理**：支持放入 `1–4` 张自家猫照并标记「正面 / 特写 / 右侧 / 左侧」角度参考（左走批次自动生成对称轮廓参考），内置 8 套画风（柔光卡通 / 淡彩绘本 / 软萌毛毡 / 复古像素 / 写实手绘 / 日系动画 / 童趣蜡笔 / 国风水墨）、自定义画风词，或直接沿用已做好猫咪的画风，并独立搭配 3 档头身比（Q 版大头 / 灵动萌系 / 自然实猫）。下载参考图、一键复制提示词发给豆包、即梦、Gemini 或 ChatGPT，把图粘贴回来，后台会自动去纯色底、切分并统一跨动作体型大小。
- **画多少用多少，绝不隐身**：没上传的动作不会触发——没画左右走绝不硬滑，没画毛线绝不凭空乱扑，没画张望不乱转头；只画单侧走路也会自动镜像成双向走。拖拽、抚摸和下落等基础互动一直可用，任意一格都支持单格替换/粘贴、水平翻转、点选补去残底（支持 20 步撤销）、单独重画或清空，并自动提醒步态异常。
- **内建克制新版本提醒**：双端后台静默检测 GitHub Releases 新版（启动 5 秒首检、24 小时冷却，可设环境变量 `MEOW_DISABLE_UPDATE_CHECK=1` 关闭），发现新版后在托盘菜单与工坊设置页展示摘要并一键打开浏览器下载新版压缩包；手动覆盖替换程序即可，不丢失本地猫咪与设置。

## 下载与使用

前往本仓库 [**Releases**](https://github.com/Esmeralda-11/meow-pet/releases) 页面下载对应版本：

- **macOS（Apple Silicon & Intel 通用）**：下载 `MeowPet-macOS-universal.zip`，解压后把 `MeowPet.app` 拖进「应用程序」双击运行。首次打开如遇“无法验证开发者”提示，按住 `Control` 键点击选择「打开」，或在「系统设置 → 隐私与安全性」里点「仍要打开」。
- **Windows 10 / 11（64 位）**：下载 `MeowPet-Windows-x64.zip`，解压后将 `MeowPet` 文件夹移至固定目录（如 `D:\MeowPet`，避免直接留在系统「下载」临时目录），进入文件夹双击 `MeowPet.exe` 即可，右下角托盘会出现猫咪图标。首次启动如弹出 SmartScreen 蓝色安全提示，点「更多信息 → 仍要运行」。

启动后，右键桌面小猫或点击菜单栏 / 托盘里的 **「打开猫咪工坊…」**（或浏览器访问 `http://127.0.0.1:17920/workshop`），就能切换或同屏勾选多只猫咪、制作新猫、调整体型与性格提醒。

## 关于内置的「大黑」

第一次打开 MeowPet 在桌角等你的小猫叫 **「大黑」**，内置了完整的 40 帧动作（8 帧步态、4 帧玩毛线、8 向张望、4 段大跳）。

大黑是我之前喂过的流浪猫，2021 年 7 月相识，2026 年 2 月 4 日去了喵星。把它做成默认陪在桌角的小猫，算是让它以另一种方式赛博永生——只要还有人记得，就不算真正的死亡。

有了自己的猫咪后，你可以随时在工坊里给大黑改名、编辑或移除（列表保底留 1 只猫，大黑卡片菜单和列表顶部随时可以一键恢复默认大黑）。

## 本地隐私与数据存放

- 你制作的所有猫咪和设置都只存在自己电脑上（macOS 位于本机数据目录 `~/.meow-pet/`，Windows 位于 `%USERPROFILE%\.meow-pet\`，支持环境变量 `MEOW_PET_HOME` 自定义路径），不会上传到任何服务器。
- 开源仓库里只包含内置纪念猫「大黑」，替换升级软件不会覆盖你的私人猫咪。

## 可选：AI 助手联动（支持 8 大客户端，默认折叠）

如果你平时使用 **Antigravity、Claude Code、Cursor、OpenCode、Codex、Qoder、WorkBuddy 或豆包**，可以让桌角主猫安静同步助手的思考、工具执行、待确认与任务完成状态——遇到审批或高危命令时会弹出琥珀 / 陶土双级强提醒卡（支持点击卡片直达对应 IDE 或终端窗口，穿透锁定时自动收起），也能在对话里点名编排多猫同屏或直接用照片做猫宠。普通养猫用户完全不需要关心这一项，相关选项默认折叠在工坊「设置 → AI 助手联动」里。

1. 打开工坊「设置 → AI 助手联动」，点击对应客户端右侧的 **「一键接入」**（会自动备份原配置文件，支持 Magpie 托管冲突检测，随时可一键无损断开；豆包及其他智能体提供一键复制零占位符接力指令，也可点击「发一条测试强提醒」现场试看效果）。
2. 确认同一面板下的 **「AI 伴读提醒」** 开关保持开启（默认已开启，可按需勾选「头顶气泡文字」或「待命时也常驻状态标签」）。

<details>
<summary>8 大客户端手动配置示例、多猫 MCP 工具与源码编译（开发者）</summary>

### 8 大 AI 客户端接入一览

主程序 `MeowPet` 单文件内置了标准输入输出 MCP 服务（子命令 `mcp`）与极速生命周期钩子（子命令 `hook <事件名> --source <客户端标识>`），无需 Node.js 或外部脚本。请将示例中的可执行文件路径替换为本机真实路径（macOS 默认 `/Applications/MeowPet.app/Contents/MacOS/MeowPet`，Windows 为 `D:\Apps\MeowPet\MeowPet.exe` 等实际存放路径）：

| 客户端 | 客户端标识 `source` | 配置文件路径（相对于用户主目录） | 接入结构摘要 | 参考目录 |
| :--- | :--- | :--- | :--- | :--- |
| **Antigravity** | `antigravity` | `.gemini/config/plugins/meow-pet/` | 原生插件清单 `plugin.json` + MCP + `hooks.json`（含三层工具钩子） | [`adapters/antigravity/`](./adapters/antigravity/) |
| **Claude Code** | `claude-code` | `.claude/settings.json` | 六事件三层结构 `hooks`（`Event -> matcher -> hooks`），可选注册 MCP | [`adapters/claude-code/`](./adapters/claude-code/) |
| **Cursor** | `cursor` | `.cursor/mcp.json` + `.cursor/hooks.json` | 标准 `mcpServers.meowpet` + `version: 1` 六事件扁平钩子 | [`adapters/cursor/`](./adapters/cursor/) |
| **OpenCode** | `opencode` | `.config/opencode/opencode.json` + `AGENTS.md` | JSONC 顶层 `"mcp"` 本地命令数组 + `AGENTS.md` 四节点伴读锚点 | [`adapters/opencode/`](./adapters/opencode/) |
| **Codex** | `codex` | `.codex/config.toml` + `.codex/AGENTS.md` | TOML `[mcp_servers.meowpet]` 锚点块 + `AGENTS.md` 四节点伴读锚点 | [`adapters/codex/`](./adapters/codex/) |
| **Qoder** | `qoder` | `.qoder/mcp.json` | 标准 JSON `mcpServers.meowpet` | [`adapters/qoder/`](./adapters/qoder/) |
| **WorkBuddy** | `workbuddy` | `.workbuddy/mcp.json` | 标准 JSON `mcpServers.meowpet` | [`adapters/workbuddy/`](./adapters/workbuddy/) |
| **豆包** | `doubao` | 工坊复制零占位符接力指令 | 桌面/办公版接通 MCP 或 `POST http://127.0.0.1:17920/api/event`；网页版生图贴回工坊 | [`adapters/doubao/`](./adapters/doubao/) |

### 重点客户端配置示例

1. **Claude Code（`~/.claude/settings.json` 三层 Hooks 配置）**
   覆盖 `SessionStart`、`PreToolUse`、`PostToolUse`、`PermissionRequest`、`Notification`、`Stop` 六类事件，每项均遵循「事件数组 → 匹配器 `matcher` → 命令钩子数组 `hooks`」三层结构（完整 6 事件见 `adapters/claude-code/settings-hooks.json`）：
   ```json
   {
     "hooks": {
       "PreToolUse": [
         {
           "matcher": ".*",
           "hooks": [
             {
               "type": "command",
               "timeout": 5,
               "command": "\"/Applications/MeowPet.app/Contents/MacOS/MeowPet\" hook PreToolUse --source claude-code"
             }
           ]
         }
       ],
       "PermissionRequest": [
         {
           "matcher": ".*",
           "hooks": [
             {
               "type": "command",
               "timeout": 5,
               "command": "\"/Applications/MeowPet.app/Contents/MacOS/MeowPet\" hook PermissionRequest --source claude-code"
             }
           ]
         }
       ],
       "Stop": [
         {
           "matcher": ".*",
           "hooks": [
             {
               "type": "command",
               "timeout": 5,
               "command": "\"/Applications/MeowPet.app/Contents/MacOS/MeowPet\" hook Stop --source claude-code"
             }
           ]
         }
       ]
     }
   }
   ```
   如需在 Claude Code 对话中点名编排多猫或导入照片，可再执行 `claude mcp add meowpet -s user -e MEOW_PET_CLIENT=claude-code -e MEOW_PET_PORT=17920 -- "/Applications/MeowPet.app/Contents/MacOS/MeowPet" mcp`。

2. **Cursor（`~/.cursor/mcp.json` + `~/.cursor/hooks.json` 双文件配置）**
   - MCP 工具配置 `~/.cursor/mcp.json`（Qoder `~/.qoder/mcp.json` 与 WorkBuddy `~/.workbuddy/mcp.json` 结构相同，仅需对应调整环境变量 `MEOW_PET_CLIENT`）：
     ```json
     {
       "mcpServers": {
         "meowpet": {
           "command": "/Applications/MeowPet.app/Contents/MacOS/MeowPet",
           "args": ["mcp"],
           "env": {
             "MEOW_PET_CLIENT": "cursor",
             "MEOW_PET_PORT": "17920"
           }
         }
       }
     }
     ```
   - 单文件扁平钩子 `~/.cursor/hooks.json`（覆盖 `preToolUse`、`postToolUse`、`postToolUseFailure`、`beforeShellExecution`、`afterShellExecution`、`stop` 六事件，完整示例见 `adapters/cursor/hooks.json`）：
     ```json
     {
       "version": 1,
       "hooks": {
         "preToolUse": [
           { "command": "\"/Applications/MeowPet.app/Contents/MacOS/MeowPet\" hook preToolUse --source cursor" }
         ],
         "beforeShellExecution": [
           { "command": "\"/Applications/MeowPet.app/Contents/MacOS/MeowPet\" hook beforeShellExecution --source cursor" }
         ],
         "stop": [
           { "command": "\"/Applications/MeowPet.app/Contents/MacOS/MeowPet\" hook stop --source cursor" }
         ]
       }
     }
     ```

3. **OpenCode（`~/.config/opencode/opencode.json` JSONC `mcp` + `AGENTS.md`）**
   OpenCode 顶层键名为 `"mcp"`（支持 JSONC 注释，使用 `"type": "local"`、命令数组 `"command"` 与环境变量 `"environment"`），并在同目录 `AGENTS.md` 写入四节点伴读协议锚点：
   ```jsonc
   {
     // ~/.config/opencode/opencode.json
     "mcp": {
       "meowpet": {
         "type": "local",
         "command": ["/Applications/MeowPet.app/Contents/MacOS/MeowPet", "mcp"],
         "enabled": true,
         "environment": {
           "MEOW_PET_CLIENT": "opencode",
           "MEOW_PET_PORT": "17920"
         }
       }
     }
   }
   ```
   同目录 `~/.config/opencode/AGENTS.md` 追加伴读锚点（Codex 的 `~/.codex/AGENTS.md` 采用相同锚点机制，配合 `~/.codex/config.toml` 中的 `[mcp_servers.meowpet]`）：
   ```markdown
   <!-- >>> meowpet-companion >>> -->
   ## MeowPet 桌面伴读协议
   MeowPet 桌面伴读联动规则（来源 opencode）：仅在 4 个关键节点调用 meow_pet_notify（或 POST http://127.0.0.1:17920/api/event）：1) 开始推理传 status="THINKING"；2) 关键工具或命令阶段切换传 status="WORKING"；3) 等待用户确认或高危命令传 status="ATTENTION" 与 alertLevel="amber"|"terracotta"；4) 任务收尾传 status="DONE"。
   <!-- <<< meowpet-companion <<< -->
   ```

4. **多猫同屏编排参数（`meow_pet_switch_cat`）**
   在任意已接入 MCP 的客户端对话中，调用 `meow_pet_switch_cat` 传入猫咪昵称 `name`（或 `packId` + `variantId`）与编排模式 `mode`：
   - `mode: "primary"`（默认）：请目标猫上桌并设为主伴读猫，保留已在桌伙伴同屏陪伴；
   - `mode: "add"`：增量追加一只副猫上桌同屏走动，不改变当前主猫；
   - `mode: "replace"`：清场替换，仅留目标猫独自在桌；
   - `mode: "remove"`：让指定猫下桌休息（保底至少留 1 只猫）。完整规范见 `adapters/SHARED-SKILL.md`。

### 技术架构与源码编译

MeowPet 采用统一 Go 核心搭配双端原生透明窗口（macOS Cocoa + Windows Win32）独立实现，单文件分发，无运行时依赖。猫包新格式采用紧凑稀疏图集 `sparse-v3`（仅打包实际上传的帧并预计算脚底锚点，100% 兼容存量 `codex-v2-8x11` 老包），全局配置采用 `settingsVersion: 4`（以 `activeCats` 为多猫唯一真源并自动单向迁移旧配置）。随包中文说明统一由单一模板 `scripts/README-CN.txt.tmpl` 按平台自动渲染。

- **源码构建前置依赖**：Go `1.23+`、Node.js `22+`（macOS 另需 Xcode Command Line Tools，Windows 需 PowerShell 5.1 / 7+）。
- **macOS 通用包一键打包（Apple Silicon + Intel）**：
  ```bash
  bash scripts/package-macos.sh
  ```
  产物输出至 `dist/macos/MeowPet-macOS-universal.zip`。
- **Windows 64 位纯原生绿色包一键打包（含紧裁切多分辨率图标与 Per-Monitor DPI v2 高分屏清单）**：
  ```powershell
  pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/package-windows.ps1
  ```
  打包脚本 `scripts/package-windows.ps1` 会自动调用 `scripts/prepare-desktop-embed.mjs` 生成紧裁切图标源图 `desktop/winres/app-icon-src.png` 与 `desktop/winres/winres.json`（声明 `dpi-awareness: "per monitor v2"` 高分屏跨屏清晰度清单），缩放生成 `256/64/48/32/16` 多尺寸图标，通过资源编译工具 `go-winres`（未安装时自动执行 `go install github.com/tc-hib/go-winres@v0.3.3`）生成 PE 资源对象 `.syso` 嵌入 `MeowPet.exe`，最后调用 `scripts/stage-windows-package.mjs` 组装并输出 `dist/windows/MeowPet-Windows-x64.zip`。
  > 若在全新克隆仓库手动进入 `desktop/` 执行 `go build` 调试，请先在仓库根目录运行 `node scripts/prepare-desktop-embed.mjs` 同步内嵌前端与大黑模板；Windows 下如需嵌入多尺寸图标与 `.syso` 清单，建议先跑一次 `scripts/package-windows.ps1` 生成 `desktop/winres/icon-*.png` 与 `.syso`。

</details>

## 致谢与灵感来源

MeowPet 在桌面猫宠互动与 AI 助手联动形态上，受到了开源项目 [`hwt675217/hachimi-pet`](https://github.com/hwt675217/hachimi-pet) 与 [`Pal-AI-Lab/Coopanion`](https://github.com/Pal-AI-Lab/Coopanion) 的启发，感谢原作者与社区贡献者的分享。

MeowPet 为独立实现的 MIT 开源项目。
