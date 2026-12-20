# R4 T10 接點

從 services/collie 執行 `unset GOROOT; sh internal/queue/test-postgres.sh`。只用本機 PostgreSQL 16.11 與 Flyway 13.13.0 映像，新容器採動態回環埠。成功移除本次容器與匿名卷，失敗保留。TestFreshWorker 以兩個 goroutine、pgxpool、collie_app、T09 HTTP handler 和記憶體 RoundTripper 驗證，沒有實際外送。

## R5

- 由可信任設定建立 source.Scope，包含 Pool、Org、Workspace、User。User 是本機執行帳號 UUID，必須有工作區 developer 或人員 admin 與已驗證的來源帳號。Sync.Binding 是 source_bindings.id。外部連線、站台、專案與委派帳號由資料庫解析。
- 驗簽後以 intake.Notification(raw, binding) 解析根契約。Sync.Receive(ctx, intake.Push, change, authorized) 成功提交後才用 Result.Receipt ACK。失聯可用 Sync.Lookup 傳同一通道和事件查回，查無時為 pgx.ErrNoRows。同鍵異內容回 intake.Conflict。authorized 僅供轉接器確認觸發權、指令與排除自身回聲後設定。原生 query 未證實時不收新單。
- 提供 source.Reader 或 source.Stream，按來源回傳權威快照與不透明游標。Sync.Pull(ctx, "") 同步一頁。傳入本人 accepted 的 importSource 操作 UUID 則按含起不含迄範圍匯入，空頁結束，不排分析。變更流缺留言作者，Airedale 只自動觸發建立與重開。讀不到原單時不確認、不推游標，待來源查證。
- Store.Deliver 每次競領一筆符合 Writer.Kind 的 ticket.comment。送出前標為 reconciling，失聯後只走 Writer.Lookup。Airedale 依根契約以原操作 UUID、同本文及原強版本重取收據。202 accepted 或 recorded 代表來源已持久受理。無法證實持續退避待對帳。尚無跨站附件 ID 對應，含附件整筆拒送。

## R7

- 以 scope.Within 建立 RLS 交易，queue.Schedule 接受 ticket_versions.id、階段、優先序與延遲。數值大者優先。去重鍵為 ticket:<版本 UUID>:<階段>。來源觸發與人工分析在工作區寫入鎖內呼叫 queue.ScheduleAnalysis，以操作收據 ID 作為 trigger_ref。無啟用政策時只同步，人工分析與交回另須 PM 路由可用。queue.Schedule 只追加至該輸入啟用中的流程。控制操作與來源改版同交易呼叫 StopVersion 或 CancelVersion。
- 在 Store.Complete 的交易中，將 Job 的 Ticket、Version、ID、Owner、Token、Epoch 依序對應至 ticket.Writer 的 TicketID、InputID、JobID、Owner、Token、Epoch，寫入前呼叫 CheckWrite，失敗即回滾。需保留原 RLS 執行帳號。CheckWrite 只查本機，外部即時權限仍由 Store 驗證。Complete 只完成工作項目，流程狀態由 R7 管理。
- 同工作區各 Store 設相同 Limit、MaxAttempts、TTL 及 Reader。Claim(ctx, owner) 無工作回 pgx.ErrNoRows。派送前 Validate，持續 Heartbeat，Complete 的 callback 只寫同一交易。R7 另驗 AI 身分、路由、政策與核准。
- Fail(ctx, job, false) 用於已知無副作用的失敗，指數退避至上限後隔離。未知傳 true。Claim 將過期工作轉待對帳。Recovery 取當前版本候選，原操作查明後 Resolve(ctx, job, recorded)，仍不明就留待對帳。舊版本不再提供執行權。

## 程序

cmd/collie-worker 啟動時用 DB_MANIFEST（預設 db/manifest.json）驗庫。指定 DATABASE_URL、COLLIE_ORG_ID、COLLIE_WORKSPACE_ID、COLLIE_WORKER_USER，以及 T09 的 COLLIE_AIREDALE_ORIGIN、COLLIE_AIREDALE_TOKEN_DIR。預設只處理工作區 Airedale Outbox，指定 COLLIE_BINDING_ID 才按設定間隔取變更與處理該主體的匯入。分析執行由 R7 呼叫 Store，控制路由由 collie-management 提供。未接 AI 或實機。
