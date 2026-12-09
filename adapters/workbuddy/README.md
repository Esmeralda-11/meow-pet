# 喵宠（MeowPet）WorkBuddy 薄适配说明

## 一键接入（零脚本 · 原生单文件）

1. **内置工坊一键配置（推荐）**：直接双击运行原生单文件 `MeowPet`（macOS 为 `MeowPet.app`，Windows 为 `MeowPet.exe`），在猫咪工坊「设置 → AI 助手联动」中点击 WorkBuddy 右侧的 **「一键接入」**，即可自动备份并无损合并模型上下文协议配置 `~/.workbuddy/mcp.json`。
2. **手动配置**：只需将命令指向本机 `MeowPet` 可执行文件、参数填 `["mcp"]`（参考同目录 `mcp-snippet.json`）；如需生命周期钩子，命令同样调用 `MeowPet hook <事件名> --source workbuddy`。

## 免买密钥做自家猫宠

1. 把自家猫咪照片发给 WorkBuddy，告诉它「帮我做成桌面猫宠并换上桌」。
2. WorkBuddy 会参照内置示范猫「大黑」（标识 `dahei`）用自带生图额度绘制全身立绘或统一 `8×11` 精灵图，并调用精灵图入库工具 `meow_pet_import_sheet` 自动完成视觉抠图与桌面热加载。
3. 如需分批精绘补画扩展动作或一键统一动作大小，可让助手调用打开工坊工具 `meow_pet_open_workshop` 进入按需浏览器工坊操作。
