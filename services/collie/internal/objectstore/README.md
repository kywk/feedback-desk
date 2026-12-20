# T24 Q59｜Collie S3 注入

依 deploy/v1/layout.json，使用 path-style、SigV4、us-east-1。下列為 Compose 服務的 environment 片段。CA 與個別金鑰檔由部署端唯讀掛載，私鑰檔限程序帳號讀取。每個 Secret 檔只有該帳號的 secret key，可有結尾換行。

```yaml
collie-management:
  environment:
    COLLIE_S3_ENDPOINT: https://collie-s3:9000
    COLLIE_S3_CA_FILE: /run/secrets/collie-s3-ca.pem
    COLLIE_EVIDENCE_SECRET_FILE: /run/secrets/collie-evidence
collie-repair:
  environment:
    COLLIE_S3_ENDPOINT: https://collie-s3:9000
    COLLIE_S3_CA_FILE: /run/secrets/collie-s3-ca.pem
    COLLIE_ARTIFACTS_SECRET_FILE: /run/secrets/collie-artifacts
```

- 各 access key 固定等於桶名。各自只授予該桶物件的 s3:GetObject 與 s3:PutObject，禁止匿名與跨桶。支援 If-None-Match 星號條件寫入。審查端若讀修復物件也只配 artifacts。禁止將 S3 憑證、網路、掛載傳入 repair-runner 或沙箱。
- 仍須提供 COLLIE_PUBLIC_ORIGIN。管理端驗證上傳授權、大小與 SHA-256，完成時讀回，下載重新驗權。修復端保留 COLLIE_REPAIR_ROOT 的可信輸入、執行器與嘗試目錄。diff 和 report 綁定組織、工作區、庫、基底、修復、任務及嘗試。
- 新環境由首次啟動即指定 S3。完全省略共用及該程序的 S3 設定才使用原本私有檔案模式。設定不完整或 S3 失敗不回退，不搬移舊資料。寫入後交易失敗保留現場供對帳。
- Jira、GitLab 僅對提供 ExternalReader 的來源開放無 object_id 的附件參照。須由來源確認使用者、原單、附件及修訂並提供摘要。只有授權內容請求會取檔，不自動留存。管理入口的 native.Reader 沿用請求交易，只允許逐人委派，排除服務帳號。
- 本卡讀取已映射的 ticket_attachments。來源須在逐人可見的原單回應提供可信附件清單，Jira 用 fields.attachment，GitLab 用專案 issue 的 attachments。每筆須有正整數 id、size（位元組）、revision 字串及 digest（sha256: 加 64 位小寫十六進位）。這是本卡合成站台的欄位約定，未驗證實站支援。缺欄位、重複命中、修訂或權限改變均拒讀。
- 僅用站內 Jira attachment/content/{id}?redirect=false 或 GitLab projects/{project}/uploads/{id}，拒絕轉址，最多 16 MiB。從 services/collie 執行 `unset GOROOT && GOPROXY=off go test -count=1 ./internal/native -run '^TestNativeAttachment$'`，只啟動本機合成 TLS，授權用替身，不連資料庫。
- 僅限新隔離的回環 TLS MinIO 9000，備妥上述兩個身分及 CA 後，設定 Q59_LIVE=1 執行 go test -count=1 ./internal/objectstore。另給 Q59_URL 指向新隔離的回環 Collie V1 app 角色及回環 HTTPS endpoint，可執行 go test -count=1 ./internal/repairobjects。測試會新增合成資料。
