# Airedale 獨立報案站部署

這套腳本把已提交版本建置為 Linux amd64 部署包，提供同源的 `/airedale/`、`/airedale/api/v1/`、`/airedale/readyz` 和 `/airedale/mcp`。只啟動 API 及靜態網站。資料庫、物件儲存與外層 HTTPS 入口由環境維運者管理。多站組合及標準發行流程見 [V1 部署契約](../v1/README.md)。

## 建置

在專用工作區準備 Node 26.15.x、pnpm 12.30.1、Go 1.27.5、Make、Python 3、Git、file、tar 和 shasum。將 BUILD_ROOT 指向已存在的隔離產物目錄，GOMODCACHE 指向同版模組快取，PNPM_CONFIG_STORE_DIR、PNPM_CONFIG_CACHE_DIR 使用[離線快取](../../scripts/release/cache-pnpm.md)。HOME、暫存和其餘工具快取也應指向隔離工作區。

```sh
bash deploy/standalone/build.sh "$(git rev-parse HEAD)"
```

腳本只在輸出目錄的原始碼副本調整前端路徑，印出 release.tar.gz 的位置。隨包保存 REVISION 和 SHA256SUMS。透過可信通道核對包的 SHA-256，將每版解壓至獨立空目錄，使用 `tar -xzpf` 保留執行及讀取權限。保存同版的本目錄以便更新及回切。

## 部署主機

使用本機 Docker daemon、Compose v2 以上、Bash 及 shasum。預先載入對應架構的 Flyway 13.13.0 和經核准的 nginx stable Alpine 映像。後者須含 sh、wget 及 nginx，網站以 UID 101 執行。由維運環境匯出下列變數。站台參數和帳密不得提交。

| 變數 | 用途 |
| --- | --- |
| AIREDALE_RELEASE | 已解壓的版本目錄絕對路徑 |
| AIREDALE_PROJECT | 此站專用的 Compose 專案名稱，更新時保持一致 |
| AIREDALE_USER | 執行 API 的非 root UID:GID，須可讀取設定及執行檔 |
| AIREDALE_IMAGE | 本機已備妥的 nginx 映像參照，建議固定摘要 |
| DB_NETWORK、EDGE_NETWORK | PostgreSQL 及外層代理各自的既有 Docker 網路 |
| DB_CONFIG | 唯讀 JSON 設定檔絕對路徑，例如內容為 `{"database":"support_qa"}` |
| RUNTIME_ENV | 應用私有檔絕對路徑，權限 0600，僅執行身分可讀 |
| FLYWAY_ENV | 獨立維運私有檔絕對路徑，權限 0600，只含 FLYWAY_URL 和 FLYWAY_PASSWORD |

私有檔採每行 KEY=value，不加引號，不展開 shell。RUNTIME_ENV 必填 DATABASE_URL，以 airedale_app 連線。附件需同時提供 AIREDALE_S3_ENDPOINT（HTTPS）、AIREDALE_S3_REGION、AIREDALE_S3_BUCKET、AIREDALE_S3_ACCESS_KEY、AIREDALE_S3_SECRET_KEY，限專用私有桶。五項皆空時只支援無附件流程，缺部分設定時停止。

## 初始化與更新

1. 使用 PostgreSQL 16，核對 DB_CONFIG、應用連線與 Flyway JDBC URL 都指向同一庫。依[帳號規範](../../docs/deployment/accounts.md)分開維運、遷移及應用角色。public schema 由 airedale_migrator 持有，應用角色只能 CONNECT 到自己的庫，禁止 CREATE、TEMP 和角色繼承。共用叢集須先由 DBA 核准連線規則及跨庫權限。
2. 初次安裝由維運者確認全新空庫，以 airedale_migrator 執行包內 db/migrations 唯一的 Flyway V1，使用 public schema、cleanDisabled=true、createSchemas=false、target=1，再 validate。已有資料或歷史異常即停止保留現場，不做 baseline、repair 或重建指紋。
3. 執行下列檢查。首次安裝另用包內 bin/airedale-admin 和[首帳流程](../../docs/deployment/accounts.md)，設定 AIREDALE_DB_CONFIG 指向 DB_CONFIG 指定的檔案、DB_MANIFEST 指向包內 db/manifest.json。密碼經 stdin 傳入。不得將維運身分交給常駐服務。
4. 更新前備份資料、附件及設定，記錄原版本、掛載和映像。確認檢查通過再啟動。up 會重新驗證並只更新此專案的兩個服務。

```sh
bash deploy/standalone/deploy.sh check
bash deploy/standalone/deploy.sh up
```

## 入口與驗收

外層 nginx 須加入 EDGE_NETWORK，確認 airedale-web 別名沒有衝突。先備份生效設定，再將 edge.conf 片段放進指定 HTTPS server。單檔掛載需保留 inode，通過 nginx -t 才 reload。確認原有路由正常，無尾斜線轉址 308，首頁和資源回 200，readyz 回 200，匿名查詢 auth/session 回 401。用受控帳號驗登入、工作區和登出，啟用附件時另驗合成檔上傳及下載。

失敗時保留診斷資料，還原本次入口變更並重驗。確認舊版仍可通過現況驗庫後，使用對應腳本、映像和版本目錄重新執行 check 及 up。禁止自動降版或刪除資料。
