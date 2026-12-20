# R4 T09 接單 API

由 collie-management 啟動，使用 R2 的登入與連線授權。W 代表 `/api/v1/workspaces/{workspaceId}`，T 代表 `W/tickets/{ticketId}`。欄位、狀態碼和條件標頭依[共用契約](../../../../contracts/collie/openapi.yaml)。

| 範圍 | 已掛載 |
| --- | --- |
| 原單、查詢、補件 | GET、POST W/tickets，GET T，GET、POST T/messages |
| 來源 | GET、POST W/sources，GET、PUT、DELETE W/sources/{connectionId}，POST W/sources/{connectionId}/imports |
| 工作台 | GET W/workbench，GET W/workbench/sources |
| 附件 | POST W/attachments，POST W/attachments/{attachmentId}/complete，GET T/attachments，GET T/attachments/{attachmentId} |
| 收據 | GET T/receipts，GET W/operations/{operationId} |

來源管理限工作區管理員登入工作階段。工單令牌逐次核對 tickets:read 或 tickets:write 與當下角色。未配置外部服務仍可直接報案。單次查詢會逐單重讀外部來源，來源修訂不符時隱藏，等待同步。

## 本機設定

- COLLIE_PUBLIC_ORIGIN 為管理 API 對外 HTTPS 原點，供附件及 Webhook URL 使用。COLLIE_UPLOAD_DIR 指向預先建立的私有專用目錄。附件本機上限 16 MiB，限時 URL 的 PUT 和 GET 均帶原使用者 Bearer。代理層須停用這些路徑的網址記錄。尚未接 S3。
- Airedale 唯讀轉接器只接受與 COLLIE_AIREDALE_ORIGIN 一致的 HTTPS 原點。projectRef 是來源工作區 UUID。COLLIE_AIREDALE_TOKEN_DIR 為唯讀私有目錄，依 R2 connectionRef 分目錄，檔名為已驗證 external_user_id 的 SHA-256 小寫十六進位，內容為該帳號的來源委派令牌。缺設定或帳號拒絕查證。沒有 Jira、GitLab 轉接器或原生 query 查證時拒絕相關新單。
- 從 services/collie 執行 `sh internal/ticket/test-postgres.sh`，只用本機映像、新容器及合成資料。通過後移除本次容器與匿名卷，失敗保留。轉接器測試用記憶體 HTTP 替身。

## T10 接點

1. 綁定 ID 為 source_bindings.id，與連線 ID 分開。filters JSON 保存 mode、trigger、permissions、filters 等設定。軟刪除以 _deleted 標記。每次送出前重驗 enabled_at、writer_epoch、grant、來源帳號與即時權限。匯入請取 accepted 的 importSource 收據，result.range 是含起不含迄的區間，禁止觸發分析。
2. tickets.row_version 對應 vN 強 ETag，current_revision 對應 iN 和 ticket_versions.revision。補件推進有效版本，舊核准只對原 ticket_version_id 有效。內部留言只改本地版本。來源版本另存 source_revision。T10 須串接事件去重、租約、版本同步、接手與結案防護。
3. 外部公開留言僅落盤，outbox_events.topic 為 ticket.comment，event_key 與 ticket_comments.comment_ref 皆為操作 UUID。payload 只含識別碼與版本。送出前重驗來源控制、工作區角色及附件可見性，結果不明先對帳。完成後更新 operation_receipts 與 Outbox。result.ticketId 供列表，result.response 供重送。內部留言不進 Outbox。
4. 尚未掛載 T/events、T/jobs、T/actions、T/acceptance、W/tasks/{taskId} 和取消。Webhook URL 僅為設定值。後續接收端、任務控制和驗收須補上對應路由及能力。
