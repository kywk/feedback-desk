# Airedale DMZ Receiver

從本目錄執行 `unset GOROOT`、`go build -o "$TMPDIR/receiver" ./cmd/receiver`。服務使用 `DATABASE_URL` 的 receiver_app 身分，啟動前驗證 `DB_MANIFEST`（預設 db/manifest.json）、權限與唯一的 Flyway V1。新叢集需限制應用帳號只能連入 receiver，包含撤除對 postgres、template1 的預設連線權。管理者預先建立 routes，服務無權修改路由。

設定 `RECEIVER_ADDR`（預設僅監聽本機 8443）、`TLS_CERT`、`TLS_KEY` 和 `RECEIVER_ROUTES` 後執行 `"$TMPDIR/receiver"`。後三者均為檔案路徑。路由檔是由部署端提供、限服務帳號讀取的 JSON 陣列，每項包含下列字串。

| 欄位 | 用途 |
| --- | --- |
| Binding、Provider、SecretRef、Consumer | 逐一對應啟用路由的 connection_ref（綁定 UUID）、provider、verify_secret_ref、consumer_ref |
| Endpoint、Project | 固定 HTTPS 站台及 Jira 專案 ID 或 key、GitLab 專案 ID |
| Secret、PullToken、OpsToken | 綁定專用的原生驗證密鑰、內網取件與 ACK 的 Bearer、維運 Bearer。三者分離且不得跨綁定共用 |

輪替時先停用資料庫路由，更新參照及受保護的設定檔，重啟後再啟用。原生通知不得選擇端點。缺站台網址時由專屬驗證密鑰識別站台，有網址時另核對來源。

## 內網取件與轉驗

[統一契約](../../contracts/unified/openapi.yaml) 的七項操作由 `internal/relay/http.go` 掛載。只將兩個通知入口提供給來源。內網主動連到固定 HTTPS 位址，驗證伺服器憑證並禁止跟隨轉址。不得把私密原文、附件、憑證或可用連結轉送至內網以外。

- `POST /webhooks/jira/{connectionId}` 使用 `X-Hub-Signature` 驗原始位元組的 HMAC-SHA256。需有 `issue.fields.project` 與事件時間，缺少來源版本時間時採毫秒 `timestamp`。
- `POST /webhooks/gitlab/{connectionId}` 驗 `X-Gitlab-Token`、`X-Gitlab-Event`、專案及 `object_attributes.updated_at`。兩入口依綁定與事件 ID 去重，同 ID 不同原文回 409。缺事件 ID 時由站台、專案、動作與提示推導。
- 以 `Bearer PullToken` 呼叫 `GET /api/v1/connections/{connectionId}/deliveries`。以下路徑皆接在此路徑後。每件提示的 `externalId` 是 issue.id，GitLab 也使用全域 ID。專案由連線設定取得。依當前來源及工作區權限回查原單，核對 provider、專案、原單、留言 ID、occurredAt 和 changeRef。不得直接套用通知、推斷刪除或代替來源結案。
- 按連線及 eventId 去重，持久化後才逐件 `POST /{deliveryId}/ack`，帶相同取件身分及 JSON 欄位 receiptId（持久 UUID）、leaseToken。202 回應遺失時用同鍵與相同內容重試。未確認而租約過期時，舊租約回 409 lease_lost。重取後沿用收據，改用新租約與新鍵。
- 維運用獨立 `Bearer OpsToken` 呼叫 `GET /{deliveryId}`，帶回傳的強 ETag 作為 If-Match，對無有效租約的待處理件 `POST /{deliveryId}/quarantine`，reason 限 invalid_hint、unverifiable、retry_exhausted。複核後重新讀取版本，對未過期隔離件 `POST /{deliveryId}/replay`，reason 為 reviewed。三項寫入都需要 1 至 128 個可見 ASCII 字元的 Idempotency-Key。

## 持久化與驗證

通知上限 1 MiB，每批最多 32 件，租約 60 秒，保存期限 24 小時。到期停止派送。應用角色無權直接改寫原文或刪除投遞。選用的[保存與清理](internal/retention/README.md)透過 V1 受限函式清空符合條件的原文，保留事件去重與 ACK 收據。

隔離與重播在同路由交易鎖內追加到 deliveries。控制紀錄以 available_at 為 infinity、超過原生 256 字元上限的內部事件鍵區隔，僅存目標 ID、動作、原因、序號與摘要。查詢按最新序號判定隔離，計數與其他消費者須排除控制紀錄並遵守同一派送判斷。原件保留期限、提示和租約計數。ACK 由 V1 觸發器驗證資料庫時間。

原生迴環驗證使用專用空叢集，依 `test-relay.sh` 的第一組建庫、撤權、Flyway migrate validate 與兩條合成路由執行。設定 receiver_app 的 PGPASSWORD、T13_PORT 及 T13_FRESH（64 字元的專用測試識別）後執行 `go test -count=1 -v ./internal/relay ./cmd/receiver`，確認 TestFreshRelay 有執行。測後停止並清除專用叢集。

歷史回歸 `sh test-relay.sh` 使用已快取的 PostgreSQL、Flyway 映像及本機 OpenSSL，建立兩個全新 tmpfs 測試庫。只對本機發送合成事件。成功停止本次容器，失敗保留現場。
