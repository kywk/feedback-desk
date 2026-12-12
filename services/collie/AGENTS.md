# Collie 開發規則

開發期遵循[單一版本規格](../../docs/requirements/clean-baseline.md)。禁止舊版本相容層及舊工作匯入，依 G3 維護唯一 Flyway 初始檔。同版恢復、失權拒絕與外部收據核對仍為必要驗收。

先讀 [目前交接](docs/tracking/handoff/current.md) 與 [Wave 計畫](docs/tracking/waves.md)，只載入當前任務卡、對應契約與驗收情境。併在 Airedale 開發期間一併遵循根目錄與 .agent-rules 規範。使用繁體中文與台灣用語。

- PM 鎖定基底、共用契約與檔案所有權，分派、整合及追蹤驗收。開發角色與產品內四個 Agent 分開。平行實作使用 ~/workspace/worktrees/ 下獨立 worktree。每次提交先讀 smart-commit 並完成掃描。
- 領域與政策查 [SPEC](SPEC.md) 及 [流程](docs/workflows/lifecycle.md)。跨來源行為查 [Adapter](contracts/ticket-adapter.md)，外部整合走 API，不直接查來源資料庫。只透過 Corgi 派工，保留實際觸發人與核准人。
- 異動跨服務格式先改 contracts 的 schema、正反例及相容性說明。以租戶、專案、身分、工單版本與授權核對每次寫入。不得將憑證、原始客戶證據或內部對話放入版控、前端或驗收紀錄。
- 畫面遵循 [DESIGN](DESIGN.md)。單選優先原生 select，按鈕文字不換行，同列控制項同高，雙瀏覽器驗 375、768、1280px。
- 每項執行受影響測試，整波依[驗收矩陣](docs/testing/acceptance.md)記錄實際結果。更新 docs/tracking/devlog 與 handoff。未取得實機證據須標為待驗收。

## 按任務讀取細則

| 細則 | 讀取時機 |
| --- | --- |
| [tech-stack.md](.agent-rules/tech-stack.md) | 服務、資料庫、工具與部署版本 |
| [project-structure.md](.agent-rules/project-structure.md) | 文件分工與目錄位置 |
| [tracking.md](.agent-rules/tracking.md) | 主責、相依、基準版本與紀錄 |
| [verification.md](.agent-rules/verification.md) | 驗收條件、測試證據與限制 |
