# Airedale 暫存清理

六項操作由統一 API 掛在 `/api/v1/workspaces/{workspaceId}/retention`。只接受已切換到該工作區的有效真人工作階段。組織管理員可讀取及設定組織預設，工作區管理員可讀取、設定工作區政策、保留或解除內建工單、預覽和執行。寫入需附冪等鍵與 GET 的強 ETag。保留的 resourceId 是內建 ticketId。解除只影響本功能建立的保留。

工作區 upload 規則優先於組織預設，未設定時保留 1 天。設定範圍為 1～3650 天。每批最多 100 筆，只處理建立滿政策天數、已到期、到期時間早於 before（RFC3339）、未認領、無附件引用且無版本的 available 或 failed 上傳。既有附件一律保留。預覽只回 previewId 與 count，五分鐘內由同一成員確認一次。執行前重驗政策、保留歷程與候選版本。

排程預設關閉。啟用需成對指定 AIREDALE_RETENTION_WORKSPACE_ID 與 AIREDALE_RETENTION_SESSION_FILE，並已設定適用的政策。每小時重讀受控檔案內的真人工作階段權杖，重新驗權，啟動時不掃描。移除兩項設定後重啟即可停用排程，不影響人工操作。

沿用上傳的 AIREDALE_S3_ENDPOINT、REGION、BUCKET、ACCESS_KEY、SECRET_KEY（均有 AIREDALE_S3_ 前綴）。桶需允許 GetBucketVersioning、ListBucket 與工作區物件鍵的 DeleteObject。桶版本啟用、暫停、重新導向或無法確認均停止。禁止在清理期間改動桶設定。DELETE 204 後需 HEAD 404 才標記 deleted。失敗回 503，保留已確認項目及失敗稽核。S3 與 PostgreSQL 無跨系統交易，若連線中斷或提交失敗，先比對實體及稽核再重新預覽。

`sh services/airedale/internal/retention/test.sh` 執行無服務單測。統一登入、版本和收據另見 internal/api 的 TestUnifiedPostgres。實體 PostgreSQL 與 S3 由隔離 QA 驗證。
