# MeowPet（喵宠 2.0）

纯净、独立、MIT 开源的超轻量跨平台桌面猫宠。采用 **单一 Go 核心引擎 + 极薄双端原生壳**（macOS 原生 Cocoa 透明面板 + Windows 原生 Win32 分层窗口），彻底告别 Electron 浏览器套壳及 Python / Node.js 运行时依赖——唯一原生单文件 `MeowPet` 开箱即用，默认 24 帧省电模式与静止 0Hz 停绘，4GB 老电脑流畅常驻。

出厂预置初始纪念猫 **「大黑」**。无需懂复杂抠图或手拼大图——打开内置工坊，既支持用任意免费生图工具（豆包 / 即梦 / Gemini / ChatGPT）按 **核心 3 批 × 4 格** 制作完整走路步态与互动陪伴小猫（可按需补画玩毛线、鼠标跟随、独立左走扩展动作），也支持 **30 秒单图速成** 粘贴即活；有了自己的猫咪后，「大黑」也可自由改名或移除（全站保底保留 1 只猫，随时一键恢复）。

## 方式一：直接下载双击运行（推荐 · 零命令行 / 零环境依赖）

前往本仓库 **Releases** 页面下载对应系统的成品压缩包，解压双击即用：

- **macOS（Apple Silicon + Intel 通用原生版）**：下载 `MeowPet-macOS-universal.zip`，解压后将 `MeowPet.app` 拖入「应用程序」文件夹双击运行（无需 Xcode / Python / Node.js）。首次打开如遇“未验证开发者”提示，按住 `Control` 键点击选择「打开」，或在「系统设置 → 隐私与安全性」点击「仍要打开」。
- **Windows 10 / 11（64 位纯原生绿色单文件版）**：下载 `MeowPet-Windows-x64.zip`，解压后直接双击 `MeowPet.exe` 即可召唤透明置顶桌面猫咪与右下角托盘菜单（不弹黑框、零运行时依赖）。首次打开如遇 SmartScreen 提示，点击「更多信息 → 仍要运行」即可。

## 方式二：内置工坊一键接入 AI 客户端（按需开启极客伴读）

原生单文件 `MeowPet` 已内置标准输入输出模型上下文协议（`MeowPet mcp`）与超轻生命周期钩子（`MeowPet hook`），无需额外安装脚本或 Node.js：

1. **工坊一键无损配置**：双击运行 `MeowPet` 后，右键猫咪或点击状态栏/托盘图标打开「猫咪工坊」，进入「设置 → AI 助手联动」，点击对应客户端（Antigravity / Codex / Qoder / WorkBuddy）右侧的 **「一键接入」** 即可自动完成备份与配置写入（亦支持一键断开或复制配置片段）。
2. **手动配置命令约定**：若需在任意支持本地标准输入输出工具的 AI 客户端手动登记，可执行命令直接填写本机 `MeowPet` 二进制路径（macOS 为 `/Applications/MeowPet.app/Contents/MacOS/MeowPet`，Windows 为 `MeowPet.exe` 完整路径）：
   - 模型上下文协议服务：命令 `MeowPet`，参数 `mcp`
   - 生命周期与安全门禁钩子：命令 `MeowPet`，参数 `hook <事件名> --source <客户端标识>`

源码编译与打包：

- **macOS 通用分发包**：`bash scripts/package-macos.sh`（输出含 `arm64 + x86_64` 的 `dist/macos/MeowPet-macOS-universal.zip`）。
- **Windows 单文件源码编译**：`node scripts/prepare-desktop-embed.mjs && cd desktop && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-H=windowsgui -s -w" -o ../dist/windows/MeowPet.exe . && cd .. && node scripts/stage-windows-package.mjs`。

## 核心亮点

### 1. 免费生图接力，零抠图变出自家小猫（按需浏览器工坊，关闭即零内存）

打开工坊（状态栏/托盘点击「猫咪工坊」，或浏览器访问 `http://127.0.0.1:17920/workshop`），顶部仅 `我的猫咪`｜`制作猫咪`｜`设置` 三项：

1. **12 动作精绘 & 30 秒单图速成双模式**：选一个喜欢的画风（像大黑卡通 / 暖系水彩 / 软萌毛毡 / 复古像素 / 自定义词），下载参考图并一键复制零黑话短指令发给豆包、即梦、Gemini 或 ChatGPT 免费出图。
2. **粘贴即活，自动去底与跨动作统一大小**：把画好的 `2×2` 四格动作图或单张全身图拖入工坊或直接 `⌘V` / `Ctrl+V` 粘贴，后台自动去除纯色背景、切分对齐脚底基准并送入活体试播舞台，支持一键按端坐基准统一全部动作体量。
3. **统一动作模型与老猫包兼容**：单图速成与分批精绘在后端自动升格为统一动作精灵表，同时原生兼容内置 `8×11` 示范猫「大黑」与本机已有猫包。

### 2. 低打扰、高回应的桌角微陪伴

- **真实桌面寄生感**：开启「跳上窗口顶边」后，小猫会跃上当前浏览器或文档窗口顶边安静陪你。
- **极致手感与摸鱼小道具**：摸头撸猫冒爱心、拎起后颈物理摆动并跨多块显示器自由拖动、右键一键放「激光红点」逗猫满屏跑、可选久坐喝水与深夜催睡柔和气泡提醒。
- **低配电脑友好**：默认开启 24 帧省电模式，深度静止自动进入 0Hz 停绘，空闲处理器占用极低。
- **极客伴读默认隐形**：所有 `MCP` / 子代理 / 高危命令拦截能力默认折叠在「设置 → AI 助手联动」中，普通养猫用户零干扰。

## 公私猫包隔离与初始「大黑」

1. **开源仓库 100% 纯净**：本仓库遵循 MIT 协议，仅含初始纪念猫「大黑」（`assets/templates/dahei/`）作为出厂种子，零私人猫咪素材与个人路径信息。
2. **升级零覆盖**：私人猫咪与配置统一保存在本机 `~/.meow-pet/packs/`（支持 `MEOW_PET_HOME` 自定义），替换升级程序绝不丢失你的猫咪。

## 致谢与灵感来源

MeowPet 在桌面猫宠互动与 AI 助手联动的产品形态上，受到了开源社区优秀项目 [`hwt675217/hachimi-pet`](https://github.com/hwt675217/hachimi-pet) 与 [`Pal-AI-Lab/Coopanion`](https://github.com/Pal-AI-Lab/Coopanion) 的启发，谨向原作者与社区贡献者致以诚挚感谢。

为追求极致轻量化与双端单一代码库维护，MeowPet 2.0 采用单一 Go 核心引擎 + 极薄双端原生壳（macOS Cocoa + Windows Win32）独立实现，并以 MIT 协议开源。
