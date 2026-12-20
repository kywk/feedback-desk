# R4 T09 接單 API

由 collie-management 啟動，使用 R2 的登入與連線授權。W 代表 `/api/v1/workspaces/{workspaceId}`，T 代表 `W/tickets/{ticketId}`。欄位、狀態碼和條件標頭依[共用契約](../../../../contracts/collie/openapi.yaml)。

| 範圍 | 已掛載 |
| --- | --- |
| 原單、查詢、補件 | GET、POST W/tickets，GET T，GET、POST T/messages |
| 來源 | GET、POST W/sources，GET、PUT、DELETE W/sources/{connectionId}，POST W/sources/{connectionId}/imports |
| 工作台 | GET W/workbench，GET W/workbench/sources |
| 附件 | POST W/attachments，POST W/attachments/{attachmentId}/complete，GET T/attachments，GET T/attachments/{attachmentId} |
| 追蹤與控制 | GET T/events、T/jobs、W/tasks/{taskId}，POST T/actions、T/acceptance、W/tasks/{taskId}/cancel |
| 收據 | GET T/receipts，GET W/operations/{operationId} |

來源管理限工作區管理員登入工作階段。工單令牌逐次核對 tickets:read 或 tickets:write 與當下角色。未配置外部服務仍可直接報案。單次查詢會逐單重讀外部來源，來源修訂不符時隱藏，等待同步。

## 本機設定

- COLLIE_PUBLIC_ORIGIN 為管理 API 對外 HTTPS 原點，供附件及 Webhook URL 使用。COLLIE_UPLOAD_DIR 指向預先建立的私有專用目錄。附件本機上限 16 MiB，限時 URL 的 PUT 和 GET 均帶原使用者 Bearer。代理層須停用這些路徑的網址記錄。檔名採物件 UUID，以 0600 排他建立，完成及下載均核對摘要。目錄權限與隔離由部署端保障，多副本不會自動共用。尚未接 S3 或跨站附件對應。
- Airedale 讀取與留言轉接器只接受與 COLLIE_AIREDALE_ORIGIN 一致的 HTTPS 原點。projectRef 是來源工作區 UUID。COLLIE_AIREDALE_TOKEN_DIR 為唯讀私有目錄，依 R2 connectionRef 分目錄，檔名為已驗證 external_user_id 的 SHA-256 小寫十六進位，內容為該帳號的來源委派令牌。缺設定或帳號拒絕查證。沒有 Jira、GitLab 轉接器或原生 query 查證時拒絕相關新單。
- 從 services/collie 執行 `sh internal/ticket/test-postgres.sh`，只用本機映像、新容器及合成資料。通過後移除本次容器與匿名卷，失敗保留。轉接器測試用記憶體 HTTP 替身。

## 整合邊界

- 來源綁定 ID 是 source_bindings.id。外部單分開保存來源版本、有效輸入 iN 與本機強 ETag vN。內部留言只改本機版本。外部公開留言先寫入 ticket.comment，使用操作 UUID 對帳。含附件時整筆拒送。
- 人工接手、暫停、取消、關單與有效補件在同一交易撤銷舊工作，尚未送出的留言收據轉 failed，結果不明者保留 reconciling。單一任務取消只撤銷對應工作。執行端未確認停止前維持 cancelling，交回會被拒絕。交回成功後用新輸入及新租約重新分析。
- R5 的 Receiver、Webhook 驗簽、Jira、GitLab 與原生查詢，R7 的實際派工、停止確認及人工對帳執行仍未接通。reconcile 目前只記收據。詳見[排程接點](../queue/README.md)。

- [T19 核准與退回](../workflow/README.md)沿用工單控制與收據，需由管理服務注入審查接點。

## R9 1.0.0 原單生命週期

1. 管理端在 Register 前把[已設定的 cases.Store](../cases/README.md) 注入 ticket.Config.Lifecycle。Access 逐單查驗當前身分，Current 重驗原送件授權及有效證據，Analyze 核對回收、AI 與歷史授權。回呼僅查交易內資料及事先取得的可信觀測。未注入時，驗收和已有前輪的重開回 409。從未分析的人工單可重開，不派工。
2. 內建驗收沿用報案人、寫入權、操作鍵及 If-Match。交易中先寫 recorded 收據，Accept 後補事件快照。重開限原有管理權限，停舊版後以新輸入、最近一輪和該輪邀驗摘要呼叫 Reopen。case.reclaim 由回收端確認停止後以原參數重試 Reopen。
3. 外部接點由 [管理程序的獨立 worker](../resolution/README.md) 呼叫 resolution.Config.Apply 與 RecordSourceResponse。交易外驗簽、重讀原站、核對報案人及結案結果。交易內鎖工作區、重驗來源與工作區授權、依綁定和事件鍵去重並比對摘要，失敗整筆回滾。驗收在邀驗版本上寫入以 Scope.UserID 為 actor 的本單 acceptTicket recorded 收據，result 含 eventId、versionId、request.outcome 及選填 request.comment，再呼叫 ticket.ExternalAccept。未解決依 case.reopen 取新快照，推進版本後以該筆 Reanalysis 補 NewVersionID 呼叫 Lifecycle.Reopen。
4. 外部 ticket.reopened 須先停舊輪、寫新版本與 open/active/intake、processed 事件及 intake 格式的 receiveEvent 收據，同交易呼叫 ticket.ExternalReopen。此路徑跳過 intake 的一般排程，已帶 jobId 的收據會被拒絕。重播直接回原收據。
5. 在 analysisworker.Worker.Run 前設定 AuthorizeComparison，以工作程式身分重驗本單、前輪方案、部署與驗證證據使用權。缺授權拒派。比較摘要綁定派工及採納授權。PM 一般回覆若遇已驗證但仍未解決，或已解決後原症狀重現（標題、描述及環境相同），改走技術分析，其餘比較輪的一般回覆轉人工。保留原追問與人工決策。比較內容只在本機使用，不加入模型輸入、公開回覆或另一份工作。

在 services/collie 執行 `unset GOROOT; sh internal/ticket/test-postgres.sh lifecycle`。全新本機 PostgreSQL 與合成邀驗收據，沿用 TestFreshV09 的授權及控制情境，TestComparison 讀取同庫新工作。來源、授權與 PM 結果為替身，未啟動外部傳輸。
