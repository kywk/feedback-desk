# Collie PM 交接

**C1 已驗收，接續 C2-01、C2-02。** 本機 feature/collie，原始分支 main，未推送。先核對 git status、git log 與[波次](../waves.md)。每波以整合版執行根目錄 npm run typecheck、npm test，服務目錄 go test ./...，另驗該波情境。未通過前不放行下一波。

C1-01 eeea074 → C1-02 239a268、C1-03 d7dc678。C1-04 ec37635 接續 C1-02，合併部署後為 a4795e4。C1-05 整合 460959b075b75ef80f218e989e7894bb252bcd10，C1-06 驗收 4ac9189。

見 [C1 任務卡](../tasks/C1.md)及[驗收日誌](../devlog/C1.md)。每次新增 Flyway 遷移須同步 internal/platform/schema.go 的版本清單。真實整合條件見[環境準備](../../research/readiness.md)。本輪子代理使用 Herdr 掛在專案父終端，GPT-6.3 Astra medium fast，收件後關閉。平行工作樹放在 ~/workspace/worktrees/airedale/。提交前載入 smart-commit，不推送、不操作正式資料。

## 基準與範圍

- 工作區為 Airedale 儲存庫，服務根目錄為 `services/collie/`。C0 設計基準已推送至 `origin/main`，完整 SHA 為 `89b6d4d3816ba7f24127a4f36e2acbd443b02c9e`。此為基準版本，後續文件提交可位於其後。
- [C0 走查](../devlog/c0.md)涵蓋規格、契約及離線原型。交接時 C1～C11 共 49 個子任務尚未開發。Airedale W1～W4 是舊系統回歸基準，不能計入 Collie 的驗收。
- Airedale 與 Jira 持有工單及結案權。Collie 管理處理流程、授權與收據。AI 僅由 Corgi 提供，Whippet 管理驗證。禁止直接存取 Airedale D1 或繞過 Corgi 呼叫模型。
- 初次交接時有三個既有未追蹤檔案，分別為 `docs/screenshots/e2e-pm-pane.png`、`docs/tracking/devlog/README.md`、`herdr-shot.png`。保留使用者變更，不納入任務提交。
