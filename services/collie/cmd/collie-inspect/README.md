# 本機 RD 唯讀證據

由部署者在領件前執行。沿用 collie-worker 的 DATABASE_URL、DB_MANIFEST、
COLLIE_ORG_ID、COLLIE_WORKSPACE_ID、COLLIE_WORKER_USER，並指定
COLLIE_REPOSITORY_ROOT 為部署者管控的絕對實體目錄。只使用受信任的本機
Collie 資料庫及核准的唯讀、檢查期間無人寫入的本機快照。
基底完整 OID 由部署者獨立確認，勿採用模型輸入。

```sh
collie-inspect "$ticket" "$version" "$policy" "$repository" "$ruleVersion" "$baseCommit" src/file.go
```

前四項為 UUIDv7，version 指 ticket_versions.id。只接受內建來源的首次待領
analyze 或 analysis。須有服務帳號 developer、來源 read、唯一啟用政策、
RD 首選路由與 read 工具、最新規則授權。支援精確路徑、** 和目錄尾端的 /**
規則。限定 1 至 64 個已追蹤的 ASCII 一般檔案，逐檔比對基底內容及執行位元。
只讀 loose ref 與 loose object，單一物件上限 4 MiB，樹與檔案合計 16 MiB。
不執行 Git、掛鉤、過濾器或庫內程式。

成功後 stdout 為一筆可合入 RD.Proofs 的 JSON 對照，僅保留同單同版每庫一筆，
經部署者核准外送後更新設定並重啟 worker。收據為 internal，有效 30 分鐘。
未確認權限影響前保守設 PermissionChange=true、R3、Preauthorized=false，
政策上限低於 R3 即拒絕。失敗非零退出，不輸出對照。
證據只涵蓋列出的基底檔案，未檢查其他檔案、索引或未來補丁。
T19 CheckTarget 仍須傳入最新實測基底，T20 另驗隔離副本與完整實際差異。

在 services/collie 執行 `unset GOROOT; GOPROXY=off go test ./cmd/collie-inspect ./internal/inspection`。
另用 `sh internal/inspection/test-postgres.sh` 建立隔離資料庫執行合成驗證。
