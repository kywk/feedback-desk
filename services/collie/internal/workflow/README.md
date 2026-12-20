# R7 T19 修復方案核准

依 [R7 1.0.0](../../../../contracts/agents/R7.md) 與 [T18 讀取格式](../policy/README.md)。所有接點使用呼叫端同一筆 RLS 交易。寫入前依序鎖工作區、工單與流程，失敗回滾。

## 管理服務

將 `workflow.Reviews{Inspect: inspect}` 放入 `ticket.Config.Reviews`，沿用 ticket.Register。缺接點不顯示核准動作，送出回 403。只有人員 session 且具 reviewer 角色可決定。GET T 取得強 ETag，POST T/actions 帶 If-Match、Idempotency-Key 及完整 analysis.Review。成功回 202 recorded，可用 GET W/operations/{operationId} 查回。重送沿用原收據，不代表目前仍可執行。

Inspect 必須以可信資料逐庫查核原審查人員對來源、證據、實例與工具的即時權限，按當版條件及路徑規則逐檔檢查 read、modify 和實體邊界。傳入 Target.BaseCommit 留空，須獨立確認目前基底並鎖住證據。無法確認回空字串或 false。不得用分支名、模型輸出或計畫值代填。禁止交易內外連。repository.Check 需要進行中的分析租約，無法直接用在此階段。

核准後工單轉 repair，流程仍 paused，未派工。退回或失效會停止舊版並轉 blocked／handoff，開發人員可用新 ETag 送 return_ai 建立新輸入與流程。

## analysisapi 與 R8

- 在 ticket.AnalysisHandler 內呼叫 `reviews.History(ctx, access, visible)`。visible 依目前讀者逐筆驗歷史輸入、理由、證據及整組庫的可見性。未提供時回空陣列。每組僅一筆，reviewerId 為使用者 ID。effective 僅表示目前可通過核准檢查。
- R8 先驗執行者與來源可見性，再以即時取得的來源版本呼叫 `reviews.CheckExecution(ctx, tx, scope, ticketID, runID, planID, digest, sourceRevision)`。Inspect 的 Run.Scope.UserID 為原核准人。成功只可採用回傳的完整方案，在同交易內切換狀態。執行時仍須驗 R6、工具與實體路徑，逐庫以預期基底做條件寫入。
- 讀取與再驗權不改資料。可信端發現基底異動或撤權時，須在工作區鎖下呼叫並提交 `reviews.Invalidate(ctx, tx, ticketID, runID, planID, digest)`，避免基底復原後舊決定再生效。過期事件回 412。原核准列保留。

在 services/collie 執行 `unset GOROOT; sh internal/ticket/test-postgres.sh review`。僅用快取映像、新建 PostgreSQL 與合成資料，Inspect 為替身。
