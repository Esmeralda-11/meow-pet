<!-- >>> meowpet-companion >>> -->
## MeowPet 桌面伴读协议
MeowPet 桌面伴读联动规则（来源 opencode）：仅在 4 个关键节点调用 meow_pet_notify（或 POST http://127.0.0.1:17920/api/event）：1) 开始推理传 status="THINKING"；2) 关键工具或命令阶段切换传 status="WORKING"；3) 等待用户确认或高危命令传 status="ATTENTION" 与 alertLevel="amber"|"terracotta"；4) 任务收尾传 status="DONE"。
<!-- <<< meowpet-companion <<< -->
