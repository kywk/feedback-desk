# 企業部署統一採用 Go、PostgreSQL 與 Flyway

為統一企業內網的部署、驗庫及維運流程，Airedale 改用 Go 與 PostgreSQL，附件採 S3 相容儲存，放棄原本的 Cloudflare Workers 與 D1 部署方式。Airedale 與 Collie 仍能各自安裝，各自維護唯一的 Flyway 初始版本及資料存取權限。

本次只支援全新安裝與同版重啟，不轉換舊資料。取消舊部署方式不代表可清除既有資料、卷或憑證。
