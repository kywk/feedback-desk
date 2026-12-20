# T21 獨立審查

依 [R8 1.0.0](../../../../contracts/agents/R8.md)。一筆 review 工作使用一個 R6 reviewer 任務。兩庫組裝與斷線重入範例見 [TestT21Delivery](delivery_test.go)。

## 可信 worker 組裝

1. 以同一 RLS 範圍組裝 `repair.Store` 的 Queue、Agents、Executor、Approval、Fetch。領取 review 租約 `job`，從可信流程取 `key`。在交易外呼叫 `store.Fetch(ctx, key)` 取得 `evidence`，在 `store.Queue.Within` 內以 `store.CheckReview(ctx, tx, key, evidence, job)` 取得整組 Passed。交易結束後依授權讀取各 DiffID、ReportID 的原始位元組，建唯讀 `objects map[string][]byte`，鍵為物件 ID。預載失敗即 Stop 並 CleanupReview。
2. 按下列方式注入同一份 Store、Key、Job。每次重入重新取得證據，交易內回呼禁止外連。保留 R6 Plan、Dispatch、Apply 的即時驗權與簽驗。reviewer 只讀原需求、按核准順序各自去重的差異和報告，不給工具、指令、其他證據或知識庫。

```go
v := review.Reviewer{
    Store: store, Key: key, Job: job, Evidence: evidence,
    Objects: objects, Authorize: authorizeMember,
}
d := repair.Delivery{
    Store: store, Git: gitAdapter, Reviewer: v,
    Authorize: authorizeDelivery,
}
err := d.ProcessReview(ctx, key, job)
```

3. `authorizeDelivery` 每次重驗全組來源、工作區、獨立路由、外送、實體路徑及 Git 條件推送與 MR 權限。預設 waiver 為空。僅整組 R1 且政策明許時，在此回呼中逐庫呼叫 `v.Skip(ctx, tx, scope, p.Execution, p.Output)`，全部成功才回傳去敏政策代碼。禁止派審後補免審。
4. `authorizeMember` 在同一交易以可信資料解析 RD 和 Reviewer 跨來源實際身分、隔離工作階段、即時權限、外送政策及必要檢查。權限變更須人工核准。只有免審時 reviewer 任務為 nil，須另回傳 Policy.SkipReason。無法確認即回錯。
5. Verify 成功只表示該庫證據與判決相符。Delivery 全組驗完才以首庫為錨寫一筆 reviews，逐庫事件綁定同一收據。僅 pass 且無 findings 放行。負判決先保存再轉人工，缺證回滾並交接。ErrReconciling 僅能持原有效租約重新組裝並呼叫 ProcessReview 對帳，不能重建 MR。無法續租時依 T20 停止與回收。

## 本機驗證

在 services/collie 執行 `unset GOROOT; go test ./internal/review`。執行 `sh internal/repair/test-postgres.sh t21` 分別建立兩個全新 PostgreSQL 16.11、Flyway V1 環境。可用 `review` 單跑真實 Reviewer 雙庫案例，或 `delivery` 單跑既有交付案例。腳本自行設定 T21_FRESH 與 T21_URL，成功回收，失敗保留。使用合成資料與真實 queue、workflow、agent.Store，權限來源、簽驗、模型、Runner、封存讀取與 Git 平台皆為替身。
