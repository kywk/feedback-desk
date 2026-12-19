# 目前交接｜V1.0 重新設計

**R0 已提交，[R1 Monorepo 工具鏈](../tasks/R1.md) 已派工。** 先讀[派工規則](dispatch.md)、[功能票與直接相依](tickets.md)及[下一位 PM 提示詞](next-pm.md)。R1～R11 均未完成驗收。

- 原分支 main 已包含 R0 與追蹤設定，整合分支 feature/airedale-v1 從 6bb783b8c8a44144d0793ec01a94d2a875171cf4 建立。GitHub 跟蹤目標為 kywk/feedback-desk。功能票需核准後才正式發布，先按已核准的本機 R1 分工進行。
- R1-01 使用 work/air-r1-build，R1-02 使用 work/air-r1-apps，工作樹在 ~/workspace/worktrees/airedale/ 下。兩者先共用套件命名及腳本約定，待 R1-01 建置入口完成再整合 R1-02。由 PM 統一核對鎖檔，R1-03 同步文件後獨立驗收。交接先核對現存子終端與工作樹，禁止重派。
- 從[文件入口](../../README.md)讀取產品規格、[契約](../../../contracts/README.md)和[驗收矩陣](../acceptance-matrix.md)。開工先核對[R0 核查紀錄](../devlog/R0.md)與 Git 工作區，未驗情境不得沿用舊版通過證據。
- 現行人工報案仍使用 Worker、D1 和 R2。新服務、兩個 Vue 網站、三庫 V1、新 CLI 與執行器仍待分批實作。現有 PostgreSQL V1 不可當成新庫安裝腳本。
- 舊 C3-05 不阻擋 R1，未完成的 Corgi 授權、回收、取消及復原轉入 V14。未核准實機環境不發送任務。舊交接、測試與計畫見[歷史封存](../../history/README.md)。
