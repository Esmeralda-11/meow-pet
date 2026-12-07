# 喵宠（MeowPet）Qoder / QoderWake 薄适配说明

## 一键安装

在项目根目录运行安装器，自动将技能文件写入 `~/.qoder/skills/meow-pet/SKILL.md` 并无损合并模型上下文协议配置文件 `~/.qoder/mcp.json`：

```text
node cli/install.mjs --client qoder
```

## 免买密钥做自家猫宠

1. 在 Qoder 对话窗口直接上传一张自家猫咪清晰照片，发送「帮我把我家猫做成 4x3 桌面猫宠并放上桌面」。
2. Qoder 会按技能指令参照内置示范模板「大黑」（标识 `dahei`），直接用当前客户端自带额度生成整张精灵图，并调用精灵图入库工具 `meow_pet_import_sheet` 完成自动去背与桌面热加载。
3. 若当前会话模型未开启直出生图工具，也可打开按需浏览器工坊（调用打开工坊工具 `meow_pet_open_workshop`），将生成的图片拖入上传框一键切帧上桌。
