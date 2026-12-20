# R5 Receiver

從本目錄執行 `unset GOROOT`、`go build -o "$TMPDIR/receiver" ./cmd/receiver`。服務使用 `DATABASE_URL` 的 receiver_app 身分，啟動前驗證 `DB_MANIFEST`（預設 db/manifest.json）、權限與唯一的 Flyway V1。新叢集需限制應用帳號只能連入 receiver，包含撤除對 postgres、template1 的預設連線權。管理者預先建立 routes，服務無權修改路由。

設定 `RECEIVER_ADDR`（預設僅監聽本機 8443）、`TLS_CERT`、`TLS_KEY` 和 `RECEIVER_ROUTES` 後執行 `"$TMPDIR/receiver"`。後三者均為檔案路徑。路由檔是由部署端提供、限服務帳號讀取的 JSON 陣列，每項包含下列字串。

| 欄位 | 用途 |
| --- | --- |
| Binding、Provider、SecretRef、Consumer | 逐一對應啟用路由的 connection_ref（綁定 UUID）、provider、verify_secret_ref、consumer_ref |
| Endpoint、Project | 固定 HTTPS 站台及 Jira 專案 ID 或 key、GitLab 專案 ID |
| Secret、PullToken、OpsToken | 綁定專用的原生驗證密鑰、內網取件與 ACK 的 Bearer、維運 Bearer。三者分離且不得跨綁定共用 |

輪替時先停用資料庫路由，更新參照及受保護的設定檔，重啟後再啟用。原生通知不得選擇端點。缺站台網址時由專屬驗證密鑰識別站台，有網址時另核對來源。Jira 要求 issue.fields.project。直接部署由 Collie 掛載 receiver.Direct，中繼部署由內網以 receiver.ServiceTransport 包裝可信 TLS transport 並呼叫 receiver.Pull。兩者都需要現行授權的執行身分及對應的 native.Adapter。

## 持久化與驗證

通知上限 1 MiB，每批最多 32 件，租約 60 秒，保存期限 24 小時。到期停止派送。V1 僅授權應用程式新增及領取，無刪除權，實體清理由維運另行規劃。

隔離與重播在同路由交易鎖內追加到 deliveries。控制紀錄以 available_at 為 infinity、超過原生 256 字元上限的內部事件鍵區隔，僅存目標 ID、動作、原因、序號與摘要。查詢按最新序號判定隔離，計數與其他消費者須排除控制紀錄並遵守同一派送判斷。原件保留期限、提示和租約計數。ACK 由 V1 觸發器驗證資料庫時間。

執行 `sh test-relay.sh` 使用已快取的 PostgreSQL、Flyway 映像及本機 OpenSSL，建立兩個全新 tmpfs 測試庫。只對本機發送合成事件。成功停止本次容器，失敗保留現場。
