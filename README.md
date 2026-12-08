# MeowPet（喵宠 2.0）

纯净、独立、MIT 开源的超轻量跨平台桌面猫宠。采用 **单一 Go 核心引擎 + 极薄双端原生壳**（macOS 原生 Cocoa 透明面板 + Windows 原生 Win32 分层窗口），彻底告别 Electron 浏览器套壳与 Python 环境依赖——单文件开箱即用，默认 24 帧省电模式与静止 0Hz 停绘，4GB 老电脑流畅常驻。

出厂预置初始纪念猫 **「大黑」**。不需要懂「抠图」「容差」或「8×11 精灵图」——只需 **1 张 AI 全身立绘**（任意免费画图工具如豆包 / 即梦 / Gemini / ChatGPT 均可），拖进工坊或直接粘贴，后台 10ms 静默去纯色底并自动注入呼吸、眨眼、轻跳、拎起摇摆与窗口顶边趴着陪伴；有了自己的猫咪后，「大黑」也可自由改名或移除（全站保底保留 1 只猫，随时一键恢复）。

## 方式一：直接下载双击运行（推荐 · 零命令行 / 零环境依赖）

前往本仓库 **Releases** 页面下载对应系统的成品压缩包，解压双击即用：

- **macOS（Apple Silicon + Intel 通用原生版）**：下载 `MeowPet-macOS-universal.zip`，解压后将 `MeowPet.app` 拖入「应用程序」文件夹双击运行（无需 Xcode / Python / Node.js）。首次打开如遇“未验证开发者”提示，按住 `Control` 键点击选择「打开」，或在「系统设置 → 隐私与安全性」点击「仍要打开」。
- **Windows 10 / 11（64 位纯原生绿色单文件版）**：下载 `MeowPet-Windows-x64.zip`，解压后直接双击 `MeowPet.exe` 即可召唤透明置顶桌面猫咪与右下角托盘菜单（不弹黑框、零运行时依赖）。首次打开如遇 SmartScreen 提示，点击「更多信息 → 仍要运行」即可。

## 方式二：给 AI 客户端一句话安装（按需开启极客伴读插件）

如果你希望桌宠自动联动 Antigravity / Codex / Qoder / WorkBuddy 的思考状态、子代理分身与高危命令确认，直接把下面这句话发给你的 AI 助手：

```text
请帮我在电脑上安装并启动 MeowPet（喵宠）：先将 https://github.com/Esmeralda-11/meow-pet 克隆到本地目录，进入目录运行 node cli/install.mjs --client auto 完成当前客户端薄配置与初始猫「大黑」准备；若在 macOS 且已生成 ~/.meow-pet/bin/meow-pet 则后台启动 ~/.meow-pet/bin/meow-pet run（Windows 可直接下载 Release 中的 MeowPet.exe），最后调用 meow_pet_notify 让桌面上的猫猫跟我打个招呼！
```

命令行快速编译与打包：

- **macOS 通用分发包**：`bash scripts/package-macos.sh`（输出含 `arm64 + x86_64` 的 `dist/macos/MeowPet-macOS-universal.zip`）。
- **macOS 一键本地安装**：`bash scripts/install.sh`（自动构建统一 Go 引擎并安装 `~/Applications/MeowPet.app`）。
- **Windows 一键源码编译**：`node scripts/prepare-desktop-embed.mjs && cd desktop && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-H=windowsgui -s -w" -o ../dist/windows/MeowPet.exe .`。
- **纯独立桌面模式（不装任何 AI 插件）**：`node cli/install.mjs --client standalone`。

## 核心亮点

### 1. 零抠图 30 秒变出自家小猫（按需浏览器工坊，关闭即零内存）

打开工坊（状态栏/托盘点击「猫咪工坊」，或浏览器访问 `http://127.0.0.1:17920/workshop`），顶部仅 `我的猫咪`｜`变出一只猫`｜`设置` 三项：

1. **只画 1 张全身立绘**：选一个喜欢的画风（像大黑卡通 / 暖系水彩 / 软萌毛毡 / 复古像素 / 自定义），一键复制 120 字短指令发给豆包、即梦、Gemini 或 ChatGPT（也支持自填 Gemini / OpenAI `gpt-image-1` 密钥一键直出）。
2. **粘贴即活，全程零「抠图」操作**：把 AI 画好的 1 张图（或任意透明猫咪贴纸）直接 `⌘V` / `Ctrl+V` 粘贴进来，后台 10ms 自动静默去除纯色背景并保留猫眼细节，原地展示会呼吸、会眨眼、能 Q 弹互动的活体小猫预览；若误贴了杂乱实拍生活照，会温柔引导先转成 Q 萌立绘，绝不让小白调复杂滑块。
3. **兼容老猫包**：原生向下兼容内置 8×11 动作猫「大黑」、4×3 动作图及本机已有私有猫包。

### 2. 低打扰、高回应的桌角微陪伴

- **真实桌面寄生感**：开启「跳上窗口顶边趴着」后，小猫会跃上当前浏览器或文档窗口顶边安静陪你。
- **极致手感与摸鱼小道具**：摸头撸猫冒爱心、拎起后颈物理摆动并跨多块显示器自由拖动、右键一键放「激光红点」逗猫满屏跑、可选久坐喝水与深夜催睡柔和气泡提醒。
- **低配电脑友好**：默认开启 24 帧省电模式，深度静止自动进入 0Hz 停绘，空闲处理器占用极低。
- **极客伴读默认隐形**：所有 `MCP` / 子代理 / 高危命令拦截能力默认折叠在「设置 → 实验室：AI 编程伴读」中，普通养猫朋友零干扰。

## 公私猫包隔离与初始「大黑」

1. **开源仓库 100% 纯净**：本仓库遵循 MIT 协议，仅含初始纪念猫「大黑」（`assets/templates/dahei/`）作为出厂种子，零私人猫咪素材与个人路径信息。
2. **升级零覆盖**：私人猫咪与配置统一保存在本机 `~/.meow-pet/packs/`（支持 `MEOW_PET_HOME` 自定义），替换升级程序绝不丢失你的猫咪。

## 致谢与灵感来源

MeowPet 在桌面猫宠互动与 AI 助手联动的产品形态上，受到了开源社区优秀项目 [`hwt675217/hachimi-pet`](https://github.com/hwt675217/hachimi-pet) 与 [`Pal-AI-Lab/Coopanion`](https://github.com/Pal-AI-Lab/Coopanion) 的启发，谨向原作者与社区贡献者致以诚挚感谢。

为追求极致轻量化与双端单一代码库维护，MeowPet 2.0 采用单一 Go 核心引擎 + 极薄双端原生壳（macOS Cocoa + Windows Win32）独立实现，并以 MIT 协议开源。
