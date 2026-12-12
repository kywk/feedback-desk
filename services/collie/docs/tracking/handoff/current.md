# Collie PM 交接

**C1、C2 已驗收。C3-01～04 已整合，C3-05 本機通過，待 Corgi 實機驗收。C4～C11 尚未派工。** 本機 feature/collie，原始分支 main，未推送。先核對 git status、git log 與[波次](../waves.md)。每波以整合版執行根目錄 npm run typecheck、npm test，服務目錄 go test ./...，另驗該波情境。未通過前不放行下一波。

C3-01 59be51a → C3-02 a0ab84b、C3-03 85fd8d9 → b67cca6。C3-04 23bbc61、C3-05 5478025，租約修正 2a4a40f，整合版 c4e327153af2e4d2ba03482a316097cbb1e36798，複驗 f6aa29e。C3-04 另負責 V4 任務快照與平台版本清單。

見 [C3 任務卡](../tasks/C3.md)及[驗收日誌](../devlog/C3.md)。每次新增 Flyway 遷移須同步 internal/platform/schema.go 的版本清單。真實整合條件見[環境準備](../../research/readiness.md)。本輪子代理使用 Herdr 掛在專案父終端，GPT-6.3 Astra medium fast，收件後關閉。平行工作樹放在 ~/workspace/worktrees/airedale/。提交前載入 smart-commit，不推送、不操作正式資料。

## 接手先做 C3-05

1. 取得核准的隔離 Gateway、Workspace、Project、Project Key 譜系、原使用者與異人測試身分，確認無人值守核准、四角色發布版本及在線節點。依[實測入口](../../../test/corgi/README.md)注入設定，不將金鑰放進命令列、Git 或日誌。
2. 獨立 QA 執行 TestLivePM，核對原鍵重送、結果查回、異人拒絕、取消與節點回收。另驗 Gateway 失聯、重啟及受信回呼，將去敏收據補入 C3 日誌。測試跳過或替身結果不計實機。
3. 通過後由 PM 更新 C3 狀態，填入已驗收 SHA 再派 [C4](../tasks/C4.md)。全部波次通過並完成最終整合測試後才合回 main。

## 基準與範圍

- 工作區為 Airedale 儲存庫，服務根目錄為 `services/collie/`。C0 設計基準已推送至 `origin/main`，完整 SHA 為 `89b6d4d3816ba7f24127a4f36e2acbd443b02c9e`。此為基準版本，後續文件提交可位於其後。
- [C0 走查](../devlog/c0.md)涵蓋規格、契約及離線原型。[C1](../devlog/C1.md)與 [C2](../devlog/C2.md) 已有獨立驗收紀錄。Airedale W1～W4 是舊系統回歸基準，不能計入 Collie 的驗收。
- Airedale 與 Jira 持有工單及結案權。Collie 管理處理流程、授權與收據。AI 僅由 Corgi 提供，Whippet 管理驗證。禁止直接存取 Airedale D1 或繞過 Corgi 呼叫模型。
- 初次交接時有三個既有未追蹤檔案，分別為 `docs/screenshots/e2e-pm-pane.png`、`docs/tracking/devlog/README.md`、`herdr-shot.png`。保留使用者變更，不納入任務提交。
