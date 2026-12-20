# T23 逐輪 QA 組裝

由 Collie 驗證工作程序在交易外建立一個 Worker，僅供已配置 Whippet 且實測完畢的該輪使用。人工路徑不呼叫 QA。

```go
auth, err := authority.New(check, authenticate)
if err != nil {
    return verification.Assessment{}, err
}
worker := verificationagent.Worker{
    Job: job, Proofs: proofs, Authority: auth, Executor: executor,
    Route: route, Deadline: deadline, Currency: currency,
    MaxTokens: tokens, MaxCost: cost,
}
var qa verification.QA = worker
return qa.Assess(ctx, scope, subject, runs)
```

- job 是目前持租的 verification 工作。scope 來自已驗證的服務身分，須有原單與工作區權限及 R6 Recovery。呼叫端負責續租、每 30 秒心跳及停止監控。route 只帶核准的 Definition、Source、Protocol，external 另帶 Instance。期限與額度取自政策，金額單位為幣別的一億分之一。
- proofs 使用 verificationproof.Store、collie_app 連線池及政策 ProofTTL。Check 在交易內以可信本機資料重驗來源、工作區、共享、每庫、部署摘要、整組已發布測試及當前 attempt、產物權限，回傳可揭露的完整驗收條件。收到 Task 和 ProofID 時另驗原始收據及證據。缺資料須拒絕。
- authority.Check 要在 Plan、Dispatch、領件與事件逐次驗證持租者、控制狀態、該輪輸入、憑證、目的地、資料外送及權限修訂。References 僅列獲准的部署摘要、Run ID 與必要證據，順序固定。只要求 text，拒絕工具操作。失權後只允許受信服務對帳及回收。Authenticate 核對原始收據、用量、停止鍵與回收證明。
- executor 綁定原提供者與嘗試，交易外執行。代管或 Corgi 首派僅 Send 一次，Lookup 依原 Handle 回 found、found_completed 或 found_failed。external 由已驗權的 MCP／Bridge 主動領件及回寫 R6，Worker 不主動送出。取消使用獨立穩定操作鍵。
- 保存原 Subject 與有序 runs（含產物順序）。ErrPending 表示待對帳，保留原租約，稍後以相同參數重入。併發衝突或提交結果不明也只能按原鍵查回，禁止自行補送。只有 Store.Assess 核對通過才回傳評估，仍須依結果及 Gate 決定邀驗。
- 停止時先封鎖新派送，再以獨立有效的清理 context 呼叫 worker.Stop(ctx, scope, subject, runs)。查無原鍵、缺停止或回收證明均不可宣告回收成功。保留原鍵待對帳。已完成任務不再取消，晚到結果不得推進舊輪。
