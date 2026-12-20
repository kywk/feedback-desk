# T20 單次修復程序

由可信部署端逐案啟動 `cmd/collie-repair`。沿用 `DATABASE_URL`、`DB_MANIFEST`（預設 db/manifest.json）、`COLLIE_ORG_ID`、`COLLIE_WORKSPACE_ID`、`COLLIE_WORKER_USER`（developer 服務帳號）、`COLLIE_REPOSITORY_ROOT`。限內建來源、本機庫與已綁定的 Corgi A2A，使用獨立的受控 RD 指引和外送摘要。

- `COLLIE_REPAIR_MODE=execute` 只處理設定指定的方案。paused 先交 T19 驗整組核准，running 只領尚未嘗試的 pending 工作。工作區容量 1，租約 30 秒，由 repair.Process 續租。未取得租約即退出，禁止重送已派送的任務。
- `recover` 只對原工作處理失租或取消，重啟仍使用同一份設定與 journal。尚有效的租約不可接管。已取消可再次呼叫 Cleanup 查證 RD 回收。缺少 Runner 回收證明時仍須依原 attemptId 人工對帳，程序成功退出也不表示已回收 Runner。

`COLLIE_REPAIR_CONFIG` 指向僅擁有者可讀的絕對路徑 JSON，欄位見 worker.go 的 config。禁止將設定入庫或由工單提供。

- Plan 為 Ticket、Run、Plan、Digest，Binding 固定內建來源。Proofs 沿用 T19 的證據 ID 與摘要對照。Targets 以庫 ID 為鍵，逐庫指定 Directory、Branch、Approval、已核准外送的 Summary 和預留給本庫的 DiffRefs（不可跨庫重用）。
- Provider、Version（供應者 row_version）、Definition、Alias、Instruction、InstructionRevision 固定 RD 路由。Origin、Parent、PublicKey、Key、Journal 對應 R6 Corgi 的 HTTPS 來源、父專案、驗章公鑰、該版憑證與私有目錄。部署須已完成專案綁定。Tokens、Cost（億分之一幣別單位）、Currency、Deadline（RFC3339）為本次上限，仍受工作與政策剩餘額度約束。

## 待接與驗證

cmd 的 run 同時注入 repairsandbox 提供的 repair.Sandbox（Stage、Inspect）和 repair.Runner。缺任一即拒絕 execute。Stage 必須把已驗收據的差異參照綁回該庫與本次嘗試，監督、封存與回收依 R8。基準 R6 仍限制同 work_id 的第二個 RD 任務。

在 services/collie 執行 `unset GOROOT; GOPROXY=off go test ./cmd/collie-repair ./internal/repairworker`。TestLeaseRecovery 僅供全新本機 V1 隔離庫，沿用 internal/repair/test-postgres.sh 的 T20_FRESH、T20_URL，將該腳本最後的測試目標換成 `go test -count=1 -v ./internal/repairworker`。只驗租約與交接，不送出 RD。
