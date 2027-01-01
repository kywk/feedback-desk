# 單站部署設定與環境範本

[安裝入口](README.md)持有 run 鎖。以下兩個內部命令由編排器在儲存庫根目錄依序呼叫，兩者都核對 [layout](layout.json)、run 與候選身分。

| 內部命令 | 前提與輸出 |
| --- | --- |
| `python3 -I -B deploy/v1/render.py RUN_ID` | 核對版面 2、情境、完整 SHA、平台、manifest 摘要、全包清單、映像、網路及 bind 身分，再從 [Compose 範本](compose.yaml) 產生私有 Compose、env、憑證與代理設定 |
| `python3 -I -B deploy/v1/render.py RUN_ID storage` | 驗庫且 S3 就緒後，於本次 data 網路驗 TLS。首次以 init 建立私桶與受限身分，`storageInitialized=true` 後只執行 verify。缺桶或權限不符即停止 |

所有相對私檔路徑以 `local/v1/{runId}/private/` 為根。目錄 0700、產生的檔案 0600，只允許本人持有的私檔，禁止連結。資料掛載限 `$AIREDALE_DOCKER_ROOT/{runId}/{volume}`，核對絕對路徑、裝置與 inode。PostgreSQL 與 S3 使用可寫 bind，禁止自動建立來源、具名或匿名卷。

## 自動產生的設定

- `env/{service}.env` 使用 raw 格式，Compose 只參照檔案路徑。勿列印展開的 Compose、容器環境、憑證或請求本文。Docker 操作權限可讀取容器環境，僅限受信任維運人員。
- API 與 Worker 的 `DATABASE_URL` 使用主庫 app 身分，Receiver 只用收件庫 app 身分。三者各自唯讀掛載 `DB_MANIFEST=/opt/v1/db/{db}/manifest.json`。管理、遷移、救援及備份憑證不得寫入服務範本。
- API 與來源同步 Worker 另用 `secrets/airedale-vault.txt` 產生 `AIREDALE_VAULT_DATABASE_URL`，唯讀掛載 `config/airedale-vault.json` 到 `AIREDALE_VAULT_CONFIG_FILE=/run/v1/config/vault.json`。首次產生不同的 MAC 及 v1 主金鑰。保存全部歷史版本，外部版本檔限 `config/vault-external/` 下單層私檔，容器路徑為 `/run/v1/vault-external/{檔名}`。
- API 使用 `AIREDALE_ADDR=0.0.0.0:8080`、TLS 憑證及私桶 `airedale-attachments` 的專用 `AIREDALE_S3_*` 設定。S3 根帳密限 S3 及儲存工作。復工缺少桶憑證或 Vault 設定時保留現場。
- `gateway` 只提供一個 HTTPS 8443 listener，上游為 `https://airedale-api:8080`，驗 CA 與主機名。公開 `/api/v1/`、`/mcp`、`/readyz`，直接模式另開 `/webhooks/jira/`、`/webhooks/gitlab/`。合成來源使用 `https://gateway:8443`，DMZ 改用 `https://receiver:8443`。
- 桌面授權僅在 API 設定 `AIREDALE_DESKTOP_ISSUER` 後啟用。使用外部瀏覽器實際看到的 HTTPS origin，含非預設連接埠，不含路徑、尾斜線或查詢。代理保留原 Host，將 `/desktop/authorize` 交給同源 Web 入口。授權回呼僅限 `127.0.0.1` 或 `[::1]`、實際監聽埠與 `/duke/callback`。
- 直連與 DMZ 都原路代理 `/api/v2/`，精確代理 `GET /api/client-capabilities`、`GET /oauth/authorize` 與 `POST /oauth/token`。三個精確路徑的其他方法回 405。未匹配的 `/api/`、`/oauth/` 路徑回 404，不回傳 SPA。依 [ADR 0030](../../docs/adr/0030-duke-contract.md)，代理設定不代表 API 已掛載。仍標為 `planned` 的操作不得送件或作為放行證據，主版不符不得降版重送。
- 上述代理關閉自動重試，回應一律帶 `Cache-Control: no-store` 與 `Referrer-Policy: no-referrer`。gateway 關閉存取日誌。換證資料放在請求本文，勿記錄授權查詢、授權碼、憑證或游標。
- `GET /api/v2/organizations/{organizationId}/me/events` 以 `Authorization` 驗證，續讀用 `Last-Event-ID`。串流與換證均拒絕非空查詢字串（400）。gateway 關閉代理緩衝，透傳 SSE 的 `X-Accel-Buffering: no`，僅壓縮靜態資產。上游兩次寫入間隔須短於 120 秒。
- Gateway 和 Receiver 分別綁定獨立發布網路，只發布至主機 127.0.0.1 動態埠。DMZ 轉接只監聽 airedale-edge 固定 IP 的 8443 與 9443，目的地分別為 Receiver 及合成來源。Receiver 不持主庫或 Worker 憑證。

## 私有環境範本

下列為可選欄位。只在相應服務的私有 env 修改，保留自動產生的行，每行一個 `KEY=value`，不加引號、不展開變數。尖括號須換成受控值，未啟用時移除整行。重新渲染只沿用允許的欄位，透過編排器重建受影響容器。

### env/airedale-api.env

```dotenv
AIREDALE_SCHEDULE_WORKSPACES=<組織UUIDv7>/<工作區UUIDv7>
AIREDALE_RETENTION_WORKSPACE_ID=<工作區UUIDv7>
AIREDALE_RETENTION_SESSION_FILE=/run/v1/config/airedale-retention.session
```

排程可用逗號分隔多個組織與工作區配對。保存設定須成對提供，工作階段檔置於 `config/`。另可依授權提供單行 JSON 的 `AIREDALE_CONNECTION_ENDPOINTS`、`AIREDALE_SOURCE_VERIFIERS`、`AIREDALE_EXTERNAL_CREDENTIALS`、`AIREDALE_GATEWAY_CONFIG`，以及 `AIREDALE_EXTERNAL_VERIFIER_KEY`、`AIREDALE_WEBHOOK_KEY_{ref}`。OIDC 使用 `AIREDALE_OIDC_` 加上 `PROVIDER_ID`、`ISSUER`、`CLIENT_ID`、`CLIENT_SECRET`、`REDIRECT_URL`。本機只用合成端點，不接實站。

### env/airedale-worker.env

```dotenv
AIREDALE_ORGANIZATION_ID=<組織UUIDv7>
AIREDALE_WORKSPACE_ID=<工作區UUIDv7>
AIREDALE_SOURCE_SYNC=0
```

兩個 ID 使用已授權的小寫 UUIDv7。Worker 無發布埠，未配對授權不得啟動。一般模式可設定 `AIREDALE_GATEWAY_CONFIG` 與 `AIREDALE_GIT_PROJECTS=/run/v1/config/git-projects.json`。來源同步改成 `AIREDALE_SOURCE_SYNC=1`，不沿用 AI 或 Git 設定。兩種模式可依授權設定 `AIREDALE_CONNECTION_ENDPOINTS`。隔離執行器另行配置，不掛主庫憑證或 Docker socket。

DMZ 主動取件時另設 `AIREDALE_RECEIVER_PULL_TOKENS_FILE=/run/v1/config/receiver-pull-tokens.json`。檔案為 JSON 陣列，每筆含 organizationId、workspaceId、bindingId、pullToken。取件目標固定為 `https://dmz-egress:8443`。取件憑證與收件簽章、維運憑證分離。

### env/receiver.env

`config/receiver.json` 初始為空陣列，備妥受控路由才啟動。保存管理預設關閉。選用時以獨立迴環 listener、用戶端 CA 及授權檔啟用雙向 TLS。

```dotenv
RECEIVER_RETENTION_ADDR=127.0.0.1:9465
RECEIVER_RETENTION_CA=/run/v1/config/receiver-retention-ca.crt
RECEIVER_RETENTION_GRANTS=/run/v1/config/receiver-retention-grants.json
RECEIVER_RETENTION_SCHEDULE=false
```

上述 `/run/v1/config/` 檔案均從同名 `config/` 私檔唯讀掛載。觀測入口選用 `AIREDALE_V1_OBSERVABILITY=1` 時，僅 API 與 Receiver 設定 `METRICS_ADDR=127.0.0.1:9464`，產生專用 Prometheus 設定。主 Compose 不新增觀測埠或服務。
