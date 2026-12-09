# 喵宠（MeowPet）Qoder / QoderWake 薄适配说明

## 一键接入（零脚本 · 原生单文件）

1. **内置工坊一键配置（推荐）**：直接双击运行原生单文件 `MeowPet`（macOS 为 `MeowPet.app`，Windows 为 `MeowPet.exe`），在猫咪工坊「设置 → AI 助手联动」中点击 Qoder 右侧的 **「一键接入」**，即可自动备份并无损合并模型上下文协议配置文件 `~/.qoder/mcp.json`。
2. **手动配置**：只需将命令指向本机 `MeowPet` 可执行文件、参数填 `["mcp"]`（参考同目录 `mcp-snippet.json`）；如需生命周期钩子，命令同样调用 `MeowPet hook <事件名> --source qoder`。

## 免买密钥做自家猫宠

1. 在 Qoder 对话窗口直接上传一张自家猫咪清晰照片，发送「帮我把我家猫做成 4x3 桌面猫宠并放上桌面」。
2. Qoder 会按技能指令参照内置示范模板「大黑」（标识 `dahei`），直接用当前客户端自带额度生成整张精灵图，并调用精灵图入库工具 `meow_pet_import_sheet` 完成自动去背与桌面热加载。
3. 若当前会话模型未开启直出生图工具，也可打开按需浏览器工坊（调用打开工坊工具 `meow_pet_open_workshop`），将生成的图片拖入或粘贴进上传框一键切分上桌。
