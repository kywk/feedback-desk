# RD 多來源唯讀快照

由部署者在領件前執行。沿用 collie-worker 的 DATABASE_URL、DB_MANIFEST、
COLLIE_ORG_ID、COLLIE_WORKSPACE_ID、COLLIE_WORKER_USER，並指定
COLLIE_REPOSITORY_ROOT 為部署者管控的絕對實體目錄。只使用受信任的本機
Collie 資料庫及核准的唯讀、檢查期間無人寫入的本機快照。
基底完整 OID 和檔案清單由部署者獨立確認，勿採用工單或模型提供的路徑。

local 沿用核准根目錄下的實體 locator。remote 和 external 只讀
`$COLLIE_REPOSITORY_ROOT/<repository UUID>` 下已簽出的 Git 工作目錄。
部署者須自行驗證來源、更新鏡像並以唯讀方式掛載。檢查器不連線或刷新，
無法知道上游是否已前進。部署者另以 COLLIE_REPOSITORY_MIRRORS 設定
JSON 陣列，每庫一筆，欄位須與當前設定及核准基底相符。

```json
[{"Repository":"<庫 UUID>","Mode":"remote","Locator":"https://git.invalid/team/demo","Authority":"<grant UUID>","Branch":"main","Base":"<完整 OID>"}]
```

HTTPS 須符合 Git 連線與 read 資源。SSH 須有同主機完整 ssh:// 資源。
external 的 Locator 為管理庫名稱，Authority 為 RD 首選路由的有效實例 UUID。
清單不得含憑證，部署者應隔離各庫，避免 local 設定與鏡像重疊。

```sh
collie-inspect "$ticket" "$version" "$policy" "$repository" "$ruleVersion" "$baseCommit" src/file.go
```

前四項為 UUIDv7，version 指 ticket_versions.id。只接受內建來源的首次待領
analyze 或 analysis。須有服務帳號 developer、來源 read、唯一啟用政策、
RD 首選路由與 read 工具、最新規則授權。支援精確路徑、** 和目錄尾端的 /**
規則。限定 1 至 64 個已追蹤的 ASCII 一般檔案，逐檔比對基底內容及執行位元。
支援 loose、packed-refs 和 v2 pack／idx，含 OFS_DELTA、REF_DELTA。
單一物件上限 4 MiB，樹與檔案合計 16 MiB，索引合計 64 MiB，
pack 目錄最多 1024 項，解包預算 128 MiB，差異鏈最多 64 層。
不執行 Git、掛鉤、過濾器或庫內程式。

成功後 stdout 為一筆可合入 RD.Proofs 的 JSON 對照，僅保留同單同版每庫一筆，
經部署者核准外送後更新設定並重啟 worker。收據為 internal，有效 30 分鐘。
未確認權限影響前保守設 PermissionChange=true、R3、Preauthorized=false，
政策上限低於 R3 即拒絕。失敗非零退出，不輸出對照。
同交易另寫 repository_origin，將來源設定、流程、writer epoch、RD 路由及
證據 ID 綁入摘要。只輸出原格式的 repository_inspection 對照。
repairworker 在 repair／review 的同一 RLS 交易呼叫
`inspection.Revalidate(ctx, tx, scope, request, runID, branch, evidenceID, pin)`。
傳入可信設定的原始證據 ID 與摘要及核准目標，路徑順序須完全一致。
成功回傳逐檔內容及執行位元。舊收據缺來源證據或任一過期即拒絕。
呼叫端仍須重驗整組核准、租約、修改權及外送限制。
證據只涵蓋列出的基底檔案，未檢查其他檔案、索引或未來補丁。
T19 CheckTarget 仍須傳入最新實測基底，T20 另驗隔離副本與完整實際差異。

在 services/collie 執行 `unset GOROOT; GOPROXY=off go test ./cmd/collie-inspect ./internal/inspection`。
另用 `sh internal/inspection/test-postgres.sh` 建立隔離資料庫執行合成驗證。
