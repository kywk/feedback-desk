# T22／T23 自動驗證接點

管理命令建立原本的設定後呼叫一次。設定失敗應停止組裝，保留未配置 Whippet 的人工路徑。

```go
cfg := resolution.ConfigFromEnv(reader)
auto, err := resolutionauto.Bind(&cfg, resolutionauto.Options{
    DB: pool, Endpoint: origin, HTTP: restrictedClient,
    Check: checkLocal, Worker: leasedWorker,
})
if err != nil {
    return err
}
resolution.Register(mux, pool, cfg)
```

若命令未保留回收接點，可用 `_, err :=`。Bind 僅注入 Whippet、Published、ValidateRuns、QA、RecoverQA，不啟動排程。專用 HTTPS transport 必須限制出口、驗證憑證且不可重送 POST。HTTP 形狀沿用 [Whippet](../integration/whippet/README.md) 的替身契約。

## 必要信任來源

- Check 在傳入的交易內只查本地可信資料，依 Scope、Subject、Request.Action 重驗來源、工作區、共享與逐庫權限、政策、控制、租約、外送、環境及完整部署。授權必須涵蓋原操作綁定的外部工作區、環境、專案、計畫、版本、Run 和每個產物。無法證明即回錯。發送前須已有原操作綁定。禁止採用 HTTP 呼叫者提供的觀測或在交易內外連。
- Observation 帶完整 Scope、Subject、原 Session 綁定、GrantID、ProjectRef、TestPlanRef。一般授權依 V19 合成資料要求 resource_ref 等於專案且含 read、run。ObservedAt 採實際觀測時間，最多一分鐘，ExpiresAt 取各項授權及觀測最早到期時間。不得於讀取時展延。published 只需有序 Tests（每項僅 TestRef、TestVersion），不要求已有部署。其他動作提供 T23 原 DeploymentDigest。validate 及帶產物的 accept 須提供有權讀取的當前 Runs，含有序產物。僅 Whippet 動作需要短效 Token，禁止記錄。
- Engine 以 attempts 保留操作，轉接以同一筆 verification.whippet 的 lease_token 依序消耗啟動、取消權。結果不明只查原鍵。Reclaim 只許獨立回收身分沿原綁定查回、取消及確認。已下架時底層 Lookup 仍要求 Published，不能假造發布狀態。已知原 Run 可由 auto.ConfirmCancel 僅以 GET 確認已送出的取消。
- Worker 工廠依原輪提供[持租的 R6 Worker](../verificationagent/README.md)，不可自行派送。保留原 Proofs.Check 驗權、條件、收據和證明。RecoverQA 鎖原任務，缺件維持待對帳。回收程序先封鎖工作，再以原有序 Runs 呼叫 auto.StopQA。Engine.Stop 的 Reclaim、續租、監控和排程由工作程序負責。

## QA 綁定與驗證

首派、查回、回收與 Gate 共用 verification.QAKey(subject, runs)，綁定收件單、版本、方案、環境及有序的實測與產物。舊鍵不符時停止，不得補派。R6 輸出保留原始 evidence_refs。Store.Assess 在完成後建立指向收據的證明，結果採納與邀驗均重驗原收據及證明摘要。

從 services/collie 執行 `unset GOROOT; GOPROXY=off go test -count=1 ./internal/resolutionauto ./internal/verificationagent`。介接器使用記憶體交易與 RoundTripper。另用 `R9_PROOF_POSTGRES=1 GOPROXY=off go test -count=1 ./internal/verificationproof` 與 `sh internal/verification/test-postgres.sh` 分別驗證隔離 PostgreSQL 的建證與 Gate。均不實際外送。
