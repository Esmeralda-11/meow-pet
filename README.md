# MeowPet（喵宠）

纯净、独立、MIT 开源的极轻自定义桌面猫宠。macOS 采用纯原生 Swift 6 渲染（单二进制实测 **`1.61 MB`**，冷启动 **`178 ms`**，常驻内存约 **`57 MB`**，隐藏态处理器占用实测 **`0.00%`**），Windows 采用纯原生 Win32 透明置顶与托盘架构（零 Node.js、零 Electron 浏览器套壳，单文件开箱即用）。

出厂预置初始纪念猫 **「大黑」**，你可以直接用你手头的 AI 客户端（**Antigravity / WorkBuddy / Qoder / Codex / 豆包** 或任意画图工具）把自家猫照片做成卡通或任意自定义风格的桌面猫宠；有了自己的猫咪后，初始「大黑」也可自由改名、加猫、改帧或移除（全站至少保留 1 只猫，且随时可一键恢复大黑）。

## 方式一：直接下载双击运行（推荐给朋友 · 零命令行 / 零环境依赖）

前往本仓库 **Releases** 页面下载对应系统的成品压缩包，解压即可直接使用：

- **macOS（Apple Silicon + Intel 通用版）**：下载 `MeowPet-macOS-universal.zip`，解压后将 `MeowPet.app` 拖入「应用程序」文件夹双击运行（无需 Xcode / Node.js）。首次打开如遇“未验证开发者”提示，按住 `Control` 键点击应用选择「打开」或在「系统设置 → 隐私与安全性」点击「仍要打开」。
- **Windows 10 / 11（64 位纯原生绿色版）**：下载 `MeowPet-Windows-x64.zip`，解压后直接双击 `MeowPet.exe` 即可召唤透明置顶桌面猫咪与右下角托盘菜单（零 Node.js、零 Electron）。首次打开如遇 SmartScreen 提示，点击「更多信息 → 仍要运行」即可。

## 方式二：给 AI 客户端一句话安装（自动接入侧栏、钩子与 MCP 工具）

如果你希望桌宠自动联动 Antigravity / Codex / Qoder / WorkBuddy 的思考状态、子代理分身与高危命令确认，直接把下面这句话发给你的 AI 助手：

```text
请帮我在电脑上安装并启动 MeowPet（喵宠）：先将 https://github.com/Esmeralda-11/meow-pet 克隆到本地目录，进入目录运行 node cli/install.mjs --client auto 完成当前客户端薄配置与初始猫「大黑」准备；若在 macOS 且已生成 ~/.meow-pet/bin/meow-pet 则后台启动 ~/.meow-pet/bin/meow-pet run（Windows 可直接下载 Release 中的 MeowPet.exe 或运行 powershell -ExecutionPolicy Bypass -File windows/launch.ps1），最后调用 meow_pet_notify 让桌面上的猫猫跟我打个招呼！
```

命令行快速安装与打包：

- **macOS 一键编译安装**：`bash scripts/install.sh`（自动生成纯英文桌面应用 `~/Applications/MeowPet.app`，退出后可在 Spotlight 搜索 `MeowPet` 直接重开，与 Antigravity 侧栏共享同一核心引擎；检测到 Magpie 统一管家时自动不向其他客户端散装文件）。
- **macOS 生成通用分发包**：`bash scripts/package-macos.sh`（输出含 `arm64 + x86_64` 的 `dist/MeowPet-macOS-universal.zip`）。
- **Windows 一键安装（源码/CLI 模式）**：`powershell -ExecutionPolicy Bypass -File scripts\install.ps1`。
- **纯独立桌面模式（不装任何 AI 插件）**：`node cli/install.mjs --client standalone`。

## 核心亮点

### 1. 小白 3 步照片变猫宠（浏览器按需工坊，关闭即零内存）

打开工坊（菜单栏点击「设置与猫咪工坊」，或调用 `meow_pet_open_workshop`），「添加」页只需 3 步：

1. **照片与名字**：拖放、粘贴或选择 `1~16` 张自家猫咪照片，自动后台识别朝向并紧裁居中展示预览，支持默认展开逐张改方向或 7 面分面上传。
2. **选样子（三选一）**：
   - **卡通画风（像大黑）**：参照内置「大黑」2D 治愈画风，把真实猫照转成同款卡通猫。
   - **自定义风格**：支持 **上传风格参考图、选择本机已有猫咪、手填画风描述、点选快捷画风词（水彩手绘 / 像素风 / 毛毡玩偶 / 日系动漫）** 自由组合；仅填画风文字时自动不混入大黑参考图，避免画风跑偏。
   - **保留原照**：零生图调用，直接原生抠图并合成为完整动作桌宠。
3. **选你用的软件（自动探测本机已装软件并亮绿点）**：
   - **直出模式（Antigravity 本机命令行 / 自填 Gemini 或 OpenAI 兼容接口）**：点一次「生成卡通形象」，默认走极速卡通（1 次出 4 格核心姿势 + 本地合成整套 8×11 动作，Antigravity 下可选「全套精绘」），出图先在原地预览全貌，点「满意，送上桌面」一键生效。
   - **外部接力模式（WorkBuddy / Qoder / Codex / 豆包 / 其他画图）**：极简横向 3 格接力——① 一键打包参考图、自动复制含「防画错特征核对铁律」的中文指令并在访达高亮选中图片；② 一键打开对应软件，拖图 + `⌘V` 发送；③ 把画好的图拖回第 3 格，自动兼容四宫格、单张图或完整精灵表，切分预览后一键上桌。

### 2. 防画错通用细节模板 & 动作帧单行重绘

- **防弱模型画对称铁律**：默认指令内置「有该特征则精准还原、无则保持原色」前置规则 + 5 项逐部位核对（破除左右对称、脸部小斑点与鼻头拼色、四爪独立高度、瞳色/耳尖/胸毛/尾巴、跨格位置锁定），并在「更多设置」提供一键 **「填入细节模板」** 按钮。
- **动作帧工作台**：自动过滤空帧预览、拆分「跳跃」与「拎起甩动」；任意一行不满意时直接点 **「重绘这一行」**，复用同一套直出/外部接力工具单行重画并原地热替换。

### 3. 全套 60fps 原生桌面物理互动

- 完整 8×11 动作编排：待机眨眼、左右独立奔跑（不镜像非对称花纹）、挥爪打招呼、跳跃与被拎起后颈垂挂摆动、投掷落地弹跳、歪头困惑、蜷缩趴睡、玩毛线球、低头审阅、顺时针 **16 方向眼神跟随** 与顺滑抚摸互动。
- 无感原生追踪：零全目录轮询、支持 Antigravity / Codex 对话与子代理/蜂群分身状态同步（支持子代理头顶信息总开关、名称/进度/进度条分项开关及单只右键独立隐藏）、8 项精简右键/状态栏菜单、工坊跨分组拖拽/点选互移猫咪、高危终端命令弹窗确认与全局快捷键穿透锁定（`⌥⇧W`）。

## 五大客户端按需薄适配

安装器 `cli/install.mjs` 遵循「装在哪显哪」原则（支持 `--client auto|antigravity|codex|qoder|workbuddy|doubao|standalone` 与 `--dry-run` 预演；检测到本机由 Magpie 统一管理技能时自动跳过向 Codex/Qoder/WorkBuddy 分散写入）：

| 客户端 | 安装参数 | 配置说明 |
|---|---|---|
| Antigravity | `antigravity` | 插件目录 `~/.gemini/config/plugins/meow-pet/`（钩子、MCP、极简侧栏、技能） |
| Codex | `codex` | 技能 `~/.codex/skills/meow-pet/SKILL.md` + 无损追加 `~/.codex/config.toml` |
| Qoder | `qoder` | 技能 `~/.qoder/skills/meow-pet/SKILL.md` + 无损合并 `~/.qoder/mcp.json` |
| WorkBuddy | `workbuddy` | 技能 `~/.workbuddy/skills/meow-pet/SKILL.md` + 无损合并 `~/.workbuddy/mcp.json` |
| 豆包 | `doubao` | 专属中文技能文件与工坊一键打包接力指引 |

## 实测性能（Apple Silicon macOS 实测）

| 维度 | 传统 Electron 浏览器套壳方案 | MeowPet（纯原生 Swift 6 实测） |
|---|---|---|
| 运行包体积 | 约 `250 MB` | **`1.61 MB`** 单二进制（缩小 **155 倍**） |
| 冷启动至服务就绪 | 数秒级 | **`178 ms`** |
| 常驻内存（RSS） | 约 `592 MB` | 约 **`57 MB`**（降低 **10 倍**） |
| 隐藏休眠 CPU 占用 | 约 `2%+` 空转 | **`0.00%`**（完全停表停监听） |
| 桌面待机 CPU 占用 | 30Hz 轮询 `2% ~ 8%` | 稳态 **`0.4% ~ 0.99%`**（按帧单次精准唤醒） |
| 工坊界面常驻内存 | 常驻隐藏浏览器窗口 | **`0 MB`**（按需打开、关页即释放） |

## 公私猫包隔离与初始「大黑」

1. **开源仓库 100% 纯净**：本仓库遵循 MIT 协议，仅含初始纪念猫「大黑」（`assets/templates/dahei/`）作为出厂种子与画风母版，零私人猫咪素材与个人路径信息。
2. **本地自由编辑 + 末猫保底**：运行后自动复制大黑到 `~/.meow-pet/packs/dahei/` 作为普通可编辑分组；你可随时添加自家猫咪、给大黑改名/改帧，并在存在其他猫咪时移除大黑（全站保底至少保留 1 只猫，且支持一键恢复初始大黑）。
3. **升级零覆盖**：私人猫咪统一保存在 `~/.meow-pet/packs/`（支持 `MEOW_PET_HOME` 自定义），重装或更新仓库绝不覆盖用户数据。

## 致谢与灵感来源

MeowPet 在桌面猫宠互动与 AI 助手联动的产品形态上，受到了开源社区优秀项目 [`hwt675217/hachimi-pet`](https://github.com/hwt675217/hachimi-pet) 与 [`Pal-AI-Lab/Coopanion`](https://github.com/Pal-AI-Lab/Coopanion) 的启发，谨向原作者与社区贡献者致以诚挚感谢。

为追求极致轻量化（彻底告别 Electron 常驻内存开销），并打造「3 步照片变专属猫宠」工坊与多端原生体验，MeowPet 采用纯原生 Swift 6（macOS）与纯原生 Go + Win32（Windows）从零独立实现，并以 MIT 协议开源。
