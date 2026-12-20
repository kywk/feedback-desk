# R9 1.0.0 接線

在 Collie 組裝層建立兩個服務後，對現有 ServeMux 註冊一次。此套件不啟動服務或執行外送。

```go
resolutionapi.Register(mux, resolutionapi.Config{
    Pool: pool, Reader: readerForScope,
    Cases: caseService, Verification: verificationService,
    Classify: classifyServiceError,
})
```

- `readerForScope` 依已驗證的 platform.Scope 提供 source.Reader。外部來源必須依目前操作者重讀，未配置即隱藏。內建來源沿用 source.Scope.Access 的 admin 或 developer 權限。限人員 Bearer session。
- T22 的 cases.Service 負責 Read、Link、Invite，T23 的 verification.Service 負責 Verify。組裝層把 cases 的 Sharing 交給驗證端，把 verification 的 Gate 交給邀驗端。保留請求 context，將 `resolutionapi.Recheck` 以函式注入兩端，在 platform.WithScope 依契約鎖定工作區及涉及的工單後、查收據前呼叫。失敗即停止。重驗函式只核對本單工作階段、成員、來源綁定及本地修訂。服務仍須逐單過濾可見資料、重驗即時來源與操作權、政策、證據和控制狀態。外部讀取在交易外。
- Read 產生含雙引號的強 ETag。POST 先依原條件比對收據，僅新操作檢查目前版本。服務原子保存收據後回傳本單 resourceId。202 後讀 resolution 查狀態。
- `classifyServiceError` 用 errors.Is 或 errors.As 對應 R7 code，例如 forbidden、idempotency_conflict、conflict、stale_version、invalid_input。未識別回 unavailable。請求限 1 MiB，格式錯誤回 400。
- [合成範例](../../../../contracts/agents/r9.examples.yaml)對應 GET resolution 及 POST case-links、verifications、invitations。可執行範例見 api_test.go。從根目錄執行 `unset GOROOT; go test ./services/collie/internal/resolutionapi`。測試使用記憶體替身，不需要資料庫或外部網路。
