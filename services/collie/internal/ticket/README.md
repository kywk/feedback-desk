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
