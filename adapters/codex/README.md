# 喵宠（MeowPet）Codex 薄适配说明

## 一键安装

在项目根目录执行按需安装命令，安装器仅写入 Codex 技能目录 `~/.codex/skills/meow-pet/SKILL.md` 并无损追加模型上下文协议配置 `~/.codex/config.toml`，绝不污染其他未安装客户端目录：

```text
node cli/install.mjs --client codex
```

## 核心联动能力

1. **免密钥照片做猫宠**：把自家猫咪照片拖进 Codex 对话框，说一句「帮我把这张照片做成桌面猫宠」，Codex 会自动参照内置示范猫「大黑」（标识 `dahei`）用自带额度生成极速 12 格布局 `compact-4x3` 或完整 88 格布局 `codex-v2-8x11` 精灵图，并调用精灵图入库工具 `meow_pet_import_sheet` 一键抠图上桌。
2. **原生会话与状态感知**：苹果原生引擎自动按需增量监听本地会话目录 `~/.codex/sessions`，在桌面猫咪旁轻量展示上下文用量环与子代理小猫陪伴，无需轮询全盘文件。
3. **跨平台钩子可选接入**：如需接入命令前安全门禁，可在客户端钩子中配置超轻转发脚本 `node cli/meow-hook.mjs PreToolUse --source codex`（常规事件 50ms 超时绝不阻塞）。
