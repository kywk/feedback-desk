# 目前交接｜V1.0 重新設計

**[R1 工具鏈驗收通過](../devlog/R1.md)。下一批從 [R2 三庫、身分與工作區](r2-start.md)開始。** 先讀[派工手冊](dispatch.md)、[功能票及直接相依](tickets.md)與[接班提示詞](next-pm.md)。

- 原分支 main 包含 R0 規格 b6e4f08 與追蹤設定 6bb783b。整合分支為 feature/airedale-v1。從當前整合分支取得完整 SHA，勿使用原始 main 或 R1 的測試版本開新卡。
- R1 已完成兩站、雙 CLI 及共用套件的合成工單預覽與獨立建置，沒有接通正式服務。R2～R11 仍待開發。既有人工報案、資料、卷及憑證均保留。
- GitHub 目的地為公開的 kywk/feedback-desk。26 張功能票草案須依 to-tickets 確認後才可發布，不能直接套用 T 編號當作遠端 Issue ID。先查重及核對使用者最新指示。
- R1 子終端已回收。接班使用 hc 與 herdr-app 重查父節點，切勿沿用前一輪終端 ID。先核對 git worktree list、各樹狀態及合併基準，保留未合併工作。
- 從[文件入口](../../README.md)讀取產品規格、[契約](../../../contracts/README.md)和[驗收矩陣](../acceptance-matrix.md)。開工先核對[R0 核查紀錄](../devlog/R0.md)與 Git 工作區，未驗情境不得沿用舊版通過證據。
- 現行人工報案仍使用 Worker、D1 和 R2。正式服務、三庫 V1、網站與 CLI 的業務功能及執行器仍待分批實作。現有 PostgreSQL V1 不可當成新庫安裝腳本。
- 舊 C3-05 不阻擋 R1，未完成的 Corgi 授權、回收、取消及復原轉入 V14。未核准實機環境不發送任務。舊交接、測試與計畫見[歷史封存](../../history/README.md)。
