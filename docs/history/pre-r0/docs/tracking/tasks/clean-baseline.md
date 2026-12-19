# G1～G4 派工卡

[整合順序](../clean-baseline.md) · [驗收案例](../../guides/clean-baseline.md) · [基準盤點](../../research/clean-baseline.md)

所有路徑以儲存庫根目錄為準，SC 代表 services/collie。13 項均已交付，對照[交付紀錄](../clean-baseline.md)。以下為原始派工範圍。PM 先填完整前置 SHA，展開允許檔案並指定唯一寫入者。依賴欄的全部任務通過才可接手。平行工作用獨立 worktree，重疊檔案依表內順序整合。每卡同時負責對應測試，禁止只刪失敗案例。

| 任務 | 主責與前置 | 可修改範圍 | 交付條件 |
| --- | --- | --- | --- |
| G1-01 | 架構 · G0 | docs/research/clean-baseline.md | 列出所有正式入口、執行腳本、設定、外部使用者、產物及兩庫物件。逐項標記保留、移除或重寫，附責任卡和證據 |
| G1-02 | 來源契約 · G1-01 | docs/architecture/、SC/contracts/ | 固定現行輸入正反例、身分、來源版本、操作鍵及錯誤行為。逐一對應已移除的 API，分清來源責任和流程狀態 |
| G1-03 | QA · G1-01 | docs/tracking/devlog/、隔離測試目錄 | 在乾淨環境記錄既有測試、資料庫目錄與權限快照，安排人工主流程回歸。不得複製真實資料 |
| G2-01 | 自動化後端 · G1-02、G1-03 | scripts/agents/、.opencode/、opencode.json、src/worker/、src/shared/、migrations/、vitest.w1.config.ts、test/ | 拆除輪詢、舊派工、研判、修復、部署重測執行鏈、路由及專屬 SQL。核對共用授權、來源事件、附件上傳與測試設定，T3 |
| G2-02 | CLI 與部署 · G2-01 | src/cli/、src/shared/、src/worker/、client/、scripts/build.mjs、package*.json、docker-entrypoint.sh、wrangler*.jsonc、test/ | 移除舊命令、設定回退、參數、網址及相容處理。同步更新產物與部署模板，T1 |
| G2-03 | QA · G2-02 | docs/tracking/devlog/、test/ | 重建產物，實測人工報案至結案、權限及失效輸入。比對舊執行入口不再被註冊，回報 G2 SHA |
| G3-01 | 工單全端 · G2-03 | src/、client/、test/、migrations/ | 清除調整重點的處理、呈現和資料相依，保留一般留言與附件。與 G3-02 同一整合單位，T2 |
| G3-02 | D1 · G3-01 | migrations/、src/cli/、scripts/、docker-entrypoint.sh、package*.json、test/、vitest*.ts | 一份 0001，盤點所有執行入口，禁止錯版重用，檢查觸發器、外鍵、未讀及空庫重啟，T4、T5 |
| G3-03 | PostgreSQL · G2-03 | SC/db/、SC/deploy/、SC/internal/platform/、SC/test/、SC/internal/ 下相關測試 | 一份 V1，同步 CheckSchema、權限及測試。Flyway validate、錯版停領、重啟與佇列收據回歸，T4、T5 |
| G3-04 | QA · G3-02、G3-03 | docs/tracking/devlog/、SC/docs/tracking/devlog/ | 逐物件比對 G1 清冊、複驗 C1～C3 本機案例，交付同一 SHA 的兩庫驗證報告 |
| G4-01 | 維運與文件 · G3-04 | README.md、AGENTS.md、.agent-rules/、docs/、SC/ 對應文件 | 移除失效操作指南與安裝參數，更新開發守則和新安裝指令。加入可重跑的殘留檢查說明 |
| G4-02 | 獨立 QA · G4-01 | test/、SC/test/、兩端 devlog | 全套回歸、雙瀏覽器、打包、空庫、異常及殘留稽核。以 T1～T7 對應證據，缺項退回 |
| G4-03 | PM · G4-02 | 兩端 tracking/、docs/research/clean-baseline.md | 關閉清冊、記錄能力缺口與待授權清單，確認 C3-05 狀態，再決定 C4-01 放行 |

## 可直接派發的任務格式

```text
執行 <任務 ID>，基準 <完整 SHA>，獨立工作樹 <路徑>。
先讀 AGENTS.md、該任務、關聯的 B/T 編號與現行契約。
限改 <展開後的檔案>。發現新相依先回報 PM 調整所有權。
僅用本次建立的隔離資源。回報差異、測試命令、去敏結果、未驗風險與交接 SHA。
不得推送、部署、讀取真實工單或清除原有資料。提交前遵循 smart-commit。
```
