# Collie 工作區健康診斷（R10 T24）

> 已退役，不可照做。本頁的 Collie 程式與指令已移除，原始碼見 Git `17b4926`。

受控主機上的維運人員從 services/collie 建置 `go build ./cmd/collie-health`。由受控執行器注入 Collie 的 `DATABASE_URL`（collie_app）、`COLLIE_ORG_ID`、`COLLIE_WORKSPACE_ID`，以同版 `db/manifest.json` 驗庫，亦可用 `DB_MANIFEST` 指定受保護的同版檔。只支援 V1。

執行 `./collie-health`，透過受保護的標準輸入管線傳入人員工作階段 accessToken 原值後關閉管線。禁止把憑證放在命令列、紀錄、終端回顯或報告中。僅允許有效組織與工作區內的在職人員管理員。平台管理權、服務身分與日常 API Token 均不授權。外層執行器須限制主機和資料庫存取，記錄操作者、範圍、執行時間及結果，禁止收集輸入與原始輸出。

驗庫與本機身分檢查後，以唯讀交易、租戶 RLS 及同一查詢重新核對工作階段、成員與角色。失敗時僅回報 `health check unavailable`，退出碼 1。退出碼 0 表示成功取得 JSON 快照，仍須檢視各項指標。

| 欄位 | 判讀 |
| --- | --- |
| at、requests | 快照時間與最近 50 筆工作區稽核事件。trace_hash 為 trace_id 的 UTF-8 SHA-256 十六進位摘要，可在受控端比對。未列入白名單的結果統一為 other。未寫稽核的請求無法追蹤。 |
| receipts | 各狀態收據數與最早更新時間。還原後先比對 reconciling、pending 和 failed，交由原流程逐筆對帳，禁止依數量直接重送。 |
| queue | 依狀態統計工作數，earliest 是待辦最早可執行時間，expired 是租約已到期數。 |
| agents、tasks | 未撤銷實例的配對狀態、上次心跳與並行上限，以及任務狀態與逾期數。未見心跳不代表在線。 |
| sources | 已啟用且可讀的來源，列最近成功時間及有錯誤的游標數。外部來源另須有效連線、授權涵蓋全部綁定動作、種類一致及本人已驗證的外部帳號。內建來源可能沒有游標。 |
| connections | 工作區具有未撤銷且動作非空授權的啟用連線，依連線去重。只列 ID、已記錄健康狀態與檢查時間。連線可見不授予來源資料存取權。 |

空陣列代表沒有符合條件的紀錄。時間為 null 表示尚無紀錄。診斷不連外、不更新健康狀態、不取得秘密值、不觸發重試。快照含內部識別碼，僅限域內使用。

從 services/collie 執行 `sh internal/observability/test-postgres.sh`。使用本機固定映像、新建無外網 PostgreSQL 16.11、Flyway V1 與合成資料。成功移除本次測試容器，失敗保留現場。
