# 任務派工與交接

[主規範](../AGENTS.md) · [G 任務卡](../docs/tracking/tasks/clean-baseline.md) · [Collie 波次](../services/collie/docs/tracking/waves.md)

- PM 以本次指定的整合分支與完整 SHA 為準，核對前置卡及驗收證據。歷史交接不能作為啟動指令。G4 與 C3-05 都通過才放行 C4。
- 每卡列出任務 ID、儲存庫、允許路徑、唯一寫入者、前置契約、驗收案例與交付格式。平行工作使用 `~/workspace/worktrees/airedale/` 下的獨立工作樹，先固定共用契約。依當次派工指定工具與模式，記錄實際差異。
- 開發者只做本卡必要驗證。依授權提交，回報完整 SHA、實際命令、去敏結果及未驗風險。範圍外相依交 PM 協調。PM 負責整合、兩端 tracking、驗收紀錄與下一卡交接。
