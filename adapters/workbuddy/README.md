# 喵宠（MeowPet）WorkBuddy 薄适配说明

## 一键安装

在项目根目录运行按需安装器，自动将技能写入 `~/.workbuddy/skills/meow-pet/SKILL.md` 并无损合并模型上下文协议配置 `~/.workbuddy/mcp.json`：

```text
node cli/install.mjs --client workbuddy
```

## 免买密钥做自家猫宠

1. 把自家猫咪照片发给 WorkBuddy，告诉它「帮我做成桌面猫宠并换上桌」。
2. WorkBuddy 会参照内置示范猫「大黑」（标识 `dahei`）用自带生图额度绘制 `4×3` 或 `8×11` 精灵图，并调用精灵图入库工具 `meow_pet_import_sheet` 自动完成视觉抠图与桌面热加载。
3. 如需逐格微调动作，可让助手调用打开工坊工具 `meow_pet_open_workshop` 进入按需浏览器工坊操作。
