# T20 修復與 T21 審查程序

由可信部署端逐案啟動 `cmd/collie-repair`。沿用 `DATABASE_URL`、`DB_MANIFEST`（預設 db/manifest.json）、`COLLIE_ORG_ID`、`COLLIE_WORKSPACE_ID`、`COLLIE_WORKER_USER`（developer 服務帳號）、`COLLIE_REPOSITORY_ROOT`。限內建來源與已綁定的 Corgi A2A。execute 和 recover 使用本機庫或[核准的唯讀鏡像](MIRRORS.md)、受控 RD 指引與外送摘要。需要交付的庫自 execute 起就須使用 remote 設定。

- `COLLIE_REPAIR_MODE=execute` 只處理設定指定的方案。paused 先交 T19 驗整組核准，running 只領尚未嘗試的 pending 工作。工作區容量 1，租約 30 秒，由 repair.Process 續租。未取得租約即退出，禁止重送已派送的任務。
- `recover` 只對原工作處理失租或取消，重啟仍使用同一份設定與 journal。尚有效的租約不可接管。已取消可再次呼叫 Cleanup 查證 RD 回收。缺少 Runner 回收證明時仍須依原 attemptId 人工對帳，程序成功退出也不表示已回收 Runner。

`COLLIE_REPAIR_CONFIG` 指向僅擁有者可讀的絕對路徑 JSON，欄位見 worker.go 的 config。禁止將設定入庫或由工單提供。

- Plan 為 Ticket、Run、Plan、Digest，Binding 固定內建來源。Proofs 沿用 T19 的證據 ID 與摘要對照。Targets 以庫 ID 為鍵，逐庫指定 Directory、Branch、Approval、已核准外送的 Summary 和預留給本庫的 DiffRefs（不可跨庫重用）。
- Provider、Version（供應者 row_version）、Definition、Alias、Instruction、InstructionRevision 固定 RD 路由。Origin、Parent、PublicKey、Key、Journal 對應 R6 Corgi 的 HTTPS 來源、父專案、驗章公鑰、該版憑證與私有目錄。部署須已完成專案綁定。Tokens、Cost（億分之一幣別單位）、Currency、Deadline（RFC3339）為本次上限，仍受工作與政策剩餘額度約束。

## T21 review

`COLLIE_REPAIR_MODE=review` 使用獨立的私有設定。保留 Plan、Binding 和 Proofs，路由、指引、憑證與額度指定獨立 reviewer。ReviewSummary 是整組核准外送摘要。ReviewerPrincipal 是可信部署端核實的跨別名、跨供應者帳號識別碼。程序每次取得證據都比對設定摘要，刪除或更換設定即停止。

Targets 每庫指定 Locator、Branch、Approval 與 Delivery。Delivery 必填以下欄位。

- Instance、Origin、ProjectID、ProjectPath、Token 對應 GitLab 實例、HTTPS 來源、數字專案 ID、完整專案路徑及專案憑證。Locator 必須是該專案 HTTPS 位址，可帶 .git。Git 連線須已設憑證及 read、push、merge_request 授權。
- AuthorDefinition、AuthorPrincipal 為 RD 定義 ID 與核實帳號。Checks 為按順序核准的必要檢查。部署端須逐庫確認 Egress（本次摘要、參照與交付外送）、IsolatedSession（獨立工作階段）、ConditionalPush（支援條件推送）後才可設為 true。不得由模型或工單提供。
- 基底取自可信部署端維持最新的 COLLIE_REPOSITORY_ROOT/<庫 ID> 唯讀副本。COLLIE_REPAIR_ROOT 指向原封存根。領租後先在交易內驗整組權限，再於交易外預載 diff、report 並核對摘要。Git 路由依各庫目的設定綁定。

只領 running 流程中未嘗試的 review 工作。Delivery.ProcessReview 續租、重驗整組核准並走 R6，固定送審，不豁免。只帶原需求版本及依序封存的差異與報告參照，禁止工具、指令及知識庫。MR 結果未明時，命令在同一租約內重新取證並重入一次。既有意圖僅查回，仍未確認即停止交人工對帳，不重建。

## 本機物件與回收

execute 另需 COLLIE_REPAIR_ROOT，指定專用節點上無連結的私有絕對路徑（0700），上層可信且無其他寫入者。將本機建置的 repair-runner 放在根下（同帳號、0500）。每節點同時限一個執行程序。recover 不啟動 Runner。SIGTERM、SIGINT 及 Process 失權取消沿用同一個 repairsandbox 實例，等待 Run 結束再 Inspect。缺回收證明時保留現場。

可信匯入端在 RD 完成通知前，以原子改名放入根下 input-<RD taskId>（0500）。內含唯讀 base/src、commit、patch，格式依 [隔離轉接器](../repairsandbox/README.md)，另放 0400 的 binding，內容為 repairobjects.Binding(org, execution, refs, patch) 原始位元組。綁定組織、工作區、庫、基底、repairId、RD taskId、依序完整 diff_refs 與補丁摘要。禁止由 RD 自行寫入。缺件或不符即停止。

diff 與 report 各以 UUIDv7 在根下獨占建立 0400 檔案，登錄 V1 objects。T21 先取得 CheckReview 通過的 p，交易外使用 repairobjects.New(scope, root) 後呼叫 Read(ctx, p.Execution, p.DiffID) 和 Read(ctx, p.Execution, p.ReportID)，再依契約核對 p.Output。物件讀取不取代即時驗權。

## 焦點驗證

在 services/collie 執行 `unset GOROOT; GOPROXY=off go test ./cmd/collie-repair ./internal/repairobjects ./internal/repairworker`。整合測試使用本機快取映像與全新 V1，僅用合成檔案，不呼叫 RD。

```sh
unset GOROOT
export GOWORK=off GOPROXY=off
private=$(mktemp -d)
export T20_RUNNER="$private/repair-runner"
(cd ../../runtimes/repair-runner && go build -o "$T20_RUNNER" .) &&
sed 's/-run "$pattern" .\/internal\/repair$/-run "^TestLeaseRecovery$" .\/internal\/repairworker/' internal/repair/test-postgres.sh | sh
```


review 領租案例須另開全新 V1，與 TestLeaseRecovery 分開執行。

```sh
unset GOROOT T20_RUNNER
export T21_REVIEW_LEASE=1
sed 's/-run "$pattern" .\/internal\/repair$/-run "^TestReviewLease$" .\/internal\/repairworker/' internal/repair/test-postgres.sh | sh
```
