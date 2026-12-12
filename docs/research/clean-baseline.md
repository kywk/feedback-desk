# 盤點起點與待查清單

基準 main@43022bc。G0 只查證代表性路徑，以下均待 G1 展開至符號、呼叫端、資料物件及測試，尚未代表完整稽核。

| 證據與影響 | 目標 | 任務 |
| --- | --- | --- |
| package.json 的 bin、src/cli/config.ts、src/cli/commands/admin.ts 與 reports.ts | 移除舊命令與目錄回退，保留現行登入 | G2-02 |
| src/shared/status.ts 的 LEGACY_STATUS_LABELS、src/worker/routes/web.tsx 的舊查詢 | 移除舊輸入，回歸現行篩選 | G2-02 |
| .opencode/、opencode.json、scripts/agents/、src/worker/routes/automation.ts、src/worker/lib/automation*.ts、src/shared/automation-analysis.* | 移除舊執行鏈，追蹤 index、上傳、授權及測試依賴 | G2-01 |
| test/w1～w4、vitest.w1.config.ts、test/cli 和 test/worker 中的 automation 測試 | 移除專屬替身與夾具，轉錄仍有效的權限、防重及人工操作案例 | G2-01 |
| migrations/0016～0020 的事件、佇列與部署表。0016 同時新增 report_revision、automation_manual_takeover | 分別決定來源版本與接手欄位的現行語意，避免刪除必要的條件寫入 | G2-01、G3-02 |
| 0001、0003、0004、0006 的 adjustment 欄位及事件，巡檢、MCP、詳情、已讀與附件 | 移除整條相依，另查草稿、對話面板與通知 | G3-01 |
| D1 共 20 檔。0005、0006、0018 等有資料轉換，0019 取代觸發器。部署見 package.json、docker-entrypoint.sh、src/cli/commands/deploy.ts | 以最終結構重建，禁止串接舊腳本 | G3-02 |
| services/collie/db/migrations/ 的 V1～V4、db/init/01-app.sh、internal/platform/schema.go、deploy/compose.yaml | 保留角色、資料完整性及讀取歷史的最小權限，重設預期版本 | G3-03 |
| README、AGENTS、規範、操作手冊、套件產物及本機狀態 | 分開盤點可執行入口、歷史證據和未納管資料。不得將敏感內容寫入清冊 | G4 |

G1 以 git ls-files 建立範圍清單，依入口反查命令註冊、路由、中介層、共用型別、SQL、測試、部署與消費者。另查沒有 legacy 字樣的預設值、雙寫、空值補舊資料、例外後重試另一格式與別名註冊。每筆補登「路徑與符號／觸發情境／保留或移除依據／消費者／責任卡／測試／結案 SHA」。僅在現行規格仍有用途時保留並說明理由。
