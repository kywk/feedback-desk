# R2 本機三庫

需要本機 Docker、Compose、OpenSSL 與專案指定的 Go 工具鏈。完成各服務的 V1、manifest 及共用 dbcheck 整合後，從儲存庫根目錄執行。

```sh
make db-init
make db-init SERVICE=collie R2_PROJECT=qa-v05
make db-init SERVICE=webhook-receiver R2_PROJECT=qa-v05
```

`SERVICE` 預設為 `all`，也可選擇 `airedale`、`collie`、`webhook-receiver`。Receiver 的資料庫名稱為 `receiver`。各服務獨立使用 PostgreSQL 16.11、Flyway 13.13.0、Compose 專案、網路及具識別的外部命名卷。連接埠由 Docker 動態配置於 loopback。停止再啟動容器時，主機埠可能改變。用 docker port 查詢目前的 5432/tcp 對應，若有變更，以更新的連線設定重新啟動本機程序。

`R2_PROJECT` 預設為 `dev`。各工作樹首次使用指定名稱時產生隨機 Compose 專案識別和三組本機密碼，私有狀態保存在 Git 忽略的 `.feedback-desk/r2/<R2_PROJECT>/<資料庫>/`。`credentials` 檔依序保存實際 Compose 專案名、管理、遷移及應用密碼。Collie 另產生獨立的第四組密碼，保存在第五行並經 `R2_VAULT_PASSWORD` 提供給 PostgreSQL 初始化。執行時顯示專案與卷名，請保留私有狀態以便復工。檢查 Compose 設定一律使用 `config --quiet`，避免展開密碼。

只有全新 Collie 庫在 PostgreSQL 初始化交易建立 `collie_vault`，具登入資格且禁止繼承權限及繞過 RLS。初始化僅授予 Collie 庫的 `CONNECT` 與 `public` schema 的 `USAGE`，資料表權限與 RLS 政策由 Collie V1 管理。缺少新版 vault 密碼的舊 Collie 私有狀態會停止且保留原檔與卷，全新安裝請使用新的 `R2_PROJECT`。

使用同一工作樹與 `R2_PROJECT` 可驗同版復工，已安裝的庫執行 Flyway validate 與 dbcheck verify。只有本次新建且確認為空的庫執行 migrate。既有卷缺歷史、錯版、權限或結構漂移均停止並保留現場。失敗時保留資料卷、容器、Flyway 執行紀錄及本機憑證，後續如需全新安裝請使用新的 R2_PROJECT。

## 開發期明確產生 manifest

```sh
make db-manifest SERVICE=airedale
make db-manifest SERVICE=collie
make db-manifest SERVICE=webhook-receiver
```

每次產生 manifest 都使用全新的隨機隔離專案及卷。完成 V1 遷移及 Flyway validate 後，以應用身分執行 dbcheck snapshot 與 verify，成功才更新對應服務的 `db/manifest.json`。一般 `db-init` 一律使用已存在的 manifest。

本機三庫驗收須在各服務 V1 及共用 dbcheck 合入後執行。Go 測試入口為 `make test-dbcheck`、`make test-airedale`、`make test-collie`、`make test-webhook-receiver`，整合入口為 `make test`。
