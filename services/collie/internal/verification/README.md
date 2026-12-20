# T23 接線與 V19

基準 `c4721d6131714f90988fdaa62fcb6bbaf75ef876`，沿用 [R9 1.0.0](../../../../contracts/agents/R9.md) 與 contract.go。這裡沒有路由、背景排程或網路端點。

## 組裝

- 將同一個 `*verification.Engine` 注入 Service 和 Gate。DB 使用頂層 pool，Sharing 由 T22 注入。HTTP 層驗證身分、UUID、欄位與強 ETag，使用原始 If-Match 和操作鍵。ErrRequired、ErrStale、ErrConflict／ErrBlocked、ErrInvalid、ErrDenied 分別映射 428、412、409、422、403。不可見由來源或 Sharing 回 404。遮蔽底層錯誤。
- Authorize 在鎖內依收件單、來源修訂、關聯雙方、政策、每庫讀取權、工具與外送限制、控制和有效租約重新授權。回傳和 T22 同源的 resolution ETag、條件識別清單、Binding（關聯、政策、授權與有效輸入的穩定版本摘要）及當前已發布測試的有序 TestRef、TestVersion。無設定回空清單。檢查 grant 的專案、動作與版本範圍。勿從此回呼再進 Status。
- Sources 以環境 deployment_source 索引。Current 只接受該環境現行發行證明，核實完整元件、唯一性、時間與新鮮度，按 PostgreSQL 微秒精度帶回實際提交。非同一提交需 Contains 驗證可信祖先證明。Validate 每次核對全組實際發行、來源、同單證據可見性、有效期限與用途。收到 Runs 時另驗當前 attempt 和授權產物，收到 Attestation 時驗執行者、版本、時間、實測及證明內容。空 Attestation 表示尚未有結果。
- 上述交易回呼及 CheckShare 只讀鎖內資料與事先取得的短效可信觀測。來源、授權或租約無法證實時拒絕。每次外部操作由介接器再次確認有效授權並受 context 取消控制。所有網路查詢在交易外。
- T22 在讀取、邀驗和送前各自先呼叫 Observe，隨即於 platform.WithScope 鎖定交易用同一 Subject 和新觀測呼叫 Status 或 Check。Status 供 resolution，只有 Check 成功才能比對邀驗摘要。失效即丟棄舊值。inspect 開新輪，manual 使用部署摘要，配置完整時只允許 whippet。
- verification.whippet Outbox 由 Resume 專用，禁止一般轉送器重送。以收據 ID、原 Scope 與 Subject 續查。Start 回應不明只 Lookup。Read 正規化為 running、pending、cancelling、cancelled、error、inconclusive、passed 或 failed。QA.Assess 透過 R6 verification 工作，以 verification.QAKey(subject, runs) 為 operation_key。輸出 evidence_refs 只能引用已獲准的既有證據，可為空陣列。Store.Assess 驗完原收據才建立 QA 證明，Gate 依收據 ID、原單版本、摘要與效期重驗。RecoverQA 僅依該鍵查回已派任務。未確認留 reconciling。
- 控制、撤權、漂移或租約中止時由回收工作呼叫 Stop，持續查回至 recorded。Reclaim 須鎖工作區、單、流程並驗回收權限及 QA 已停妥。只允許查回與取消原工作。取消未確認不得放行。產品失敗寫 analysis 階段，後續分析派工由流程層接續。

## 隔離重跑

從 services/collie 執行 `unset GOROOT; sh internal/verification/test-postgres.sh`，使用專案 Go、離線模組和快取映像。只建立新容器，Flyway V1、T21 disconnect 雙庫前置和 TestV19，成功回收本次容器，失敗保留。Go 測試預設跳過資料庫，勿指定其他資料庫。來源為合成 builtin，Sharing、授權、部署、Whippet 與 QA 回應使用替身，R6 透過 Dispatch、Apply 寫入真實收據。真實來源、實際派送及邀驗由整合驗收負責。
