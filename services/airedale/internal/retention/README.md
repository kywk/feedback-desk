# Airedale 暫存清理

正式 API 掛在 /api/v1/workspaces/{workspaceId}/retention。僅本站有效真人 session 與 workspace_admin 可用。工作區 upload 規則優先於組織預設，days 固定 null。手動執行須使用同人同區五分鐘內的單次預覽。排程需同時指定 AIREDALE_RETENTION_WORKSPACE_ID 及 AIREDALE_RETENTION_SESSION_FILE（受控唯讀、輪替的本站 session），每小時重讀驗權並檢查 enabled，啟動不執行。預設部署未提供此掛載。

用量包含未認領且未刪除的暫存。僅清 uploads.expires_at 到期、未認領、沒有任何附件引用、無版本的 available 或 failed 物件。pending、隔離及處理中的物件跳過。V1 未認領上傳沒有報案關聯，caseId 回 null。所有已引用附件一律保留，含保留案件。每批最多 100 筆，仍有候選時重新預覽。清除後保留 uploads 與 objects 中繼資料及稽核，audit 僅統計。

deploy/v1/storage.sh 套用 render.py 產生的政策。原 GetObject、PutObject 之外，僅 airedale-attachments 需桶級 GetBucketVersioning、ListBucket（缺件 HEAD 需 404）與工作區 UUID／物件 UUID 鍵的 DeleteObject。ListBucket 可列本桶鍵名。無跨桶、DeleteObjectVersion 或 PutBucketVersioning。版本啟用或暫停、權限不足、重新導向或無法確認均停止。禁止清理期間改動桶設定。

DELETE 204 後需 HEAD 404 才標記 deleted。失敗回 503，已確認項目與失敗項目分別記錄。S3 和 PostgreSQL 無跨系統交易，若連線中斷或提交失敗，先比對實體及稽核，再重新預覽，用相同鍵冪等刪除並確認。不可單憑 503 推論物件仍存在。

在 services/airedale 執行 unset GOROOT 後以 sh internal/retention/test.sh 驗證。只建立新無外網 PostgreSQL 與 MinIO，保留容器和卷。
