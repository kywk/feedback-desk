# V1.0 本機隔離部署契約｜T24

基準 `918c8c4cdfe4c492fcf3a305f498612f5f5a28b7`。依 [R10](../../docs/tracking/tasks/R10.md)、[Q52～Q63、Q67～Q68](../../docs/requirements/workspace-refactor.md)、[部署 ADR 0013](../../docs/adr/0013-go-postgres.md)、[0017](../../docs/adr/0017-service-databases.md)、[0018](../../docs/adr/0018-postgres-delivery.md)、[0019](../../docs/adr/0019-release-boundaries.md) 及[儲存復原](../../docs/architecture/storage-operations.md) 固定平行實作的介面。[layout.json](layout.json) 定義名稱、產物、路徑、Profiles、連接埠及映像鎖版。部署與維運實測見 [R10 驗收紀錄](../../docs/tracking/devlog/R10.md)。請依[本機編排](../../scripts/release/LOCAL.md)及[受控維運](../../docs/deployment/operations.md)操作。

## 產物與腳本交界

- `scripts/release/build.sh <sha>` 從乾淨的完整整合 SHA 建置 `layout.json` 的產物，輸出至 `dist/v1/{sha}/linux-arm64/`。維持 Node 22.23.x、pnpm 11.25.0、Go 1.27.4，清除 GOROOT，使用 `pnpm install --offline --frozen-lockfile` 及各產物的 Make target。Go 產物須適用 Linux arm64。
- `manifest.json` 記錄 `layoutVersion`、`sha`、`platform`、`files`（相對路徑對 SHA-256）、`images`（名稱對完整本機映像 ID）及 `contractVersions`。每庫隨包附唯一 `migrations/V1__init.sql` 與 `manifest.json`，連同 `contracts/`（排除內嵌 SDK 原始碼）、[依賴與 Worker 清單](../../scripts/release/BUILD.md) `ops/build-inputs.json` 及全部發行檔計算摘要。`basis` 僅為本卡基準，實際發行 SHA 由整合版決定。
- 映像採 `layout.json` 的本機 linux/arm64 ID，啟動逐一核對 ID 與架構，設定 `pull_policy: never`。Go 程序共用快取的 `nginx:stable-alpine`，明確覆寫 entrypoint 為該服務二進位，以最低權限執行。代理使用同一映像的 Nginx 入口。缺映像的選配能力保持停用。
- 發行白名單包含兩站 `web/`、兩個 API CLI `cli/{airedale,collie}/index.js`、服務 `bin/`、維運及受控證據命令 `ops/`、執行節點 `runtime/`。Collie 的 API 採 `collie-management`，工作與排程由 `collie-worker`、`collie-native` 承接，`agent-runtime` 隨工作程序連結。`collie-health`、`airedale-admin`、`collie-attest` 依並行卡交付的新版入口組裝，待整合 SHA 確認。
- 逐項清查舊 `cmd/collie` 輪詢入口、釘死任務的 `collie-bridge-api`、舊 Collie Dockerfile、根 `make build`／`build-legacy`、Workers、D1、Wrangler、舊根產物、測試 fixture。發行包及啟動設定只允許新版白名單，兩套一般 CLI 僅持 API 端點及受限權杖。

## Profiles 與網路

| 本機組合 | Profiles | 使用者入口（容器內埠） | 持久化服務 |
| --- | --- | --- | --- |
| `airedale` | airedale | gateway HTTPS 8443 | Airedale DB、附件 S3 |
| `collie` | collie | gateway HTTPS 9443，具設定才開直接 Webhook | Collie DB、S3、Vault、私有附件目錄 |
| `dmz` | collie、receiver | gateway HTTPS 9443、Receiver HTTPS 8443 | Collie 與 Receiver 各自持有 DB，DMZ 取件 |
| `all` | airedale、collie、receiver | 共用 gateway 的兩個 origin，加 Receiver | 三庫及兩個 S3、Vault，Airedale 經來源 API 串接 Collie |

`infra` 歸集 DB 與 S3 供分段啟動。各組合的服務集合取其 Profiles 聯集，編排器逐階段對明確服務名執行 Compose，僅啟用該組合的資料庫、卷、網路與 gateway listener。`runtime`、`runner`、`observability` 是須明確啟用的 Collie 選配（觀測可供各組合使用）。`runtime` 由 `collie-worker` 的回環 8087 配合 `runtime-edge` 8088 轉接獲准的 `/mcp`、`/bridge`、`/bridge/report`。Bridge 於專屬節點主動 TLS 領件，修復交由核准嘗試的一次性 `collie-repair` 及隔離執行節點的 `repair-runner`。執行器監督權限僅配置於專屬節點，沙箱無 DB、密鑰、網路及主機 Docker socket。

- 每個 run 使用獨立 Compose 專案、內部 bridge 網路、識別標籤及具名外部卷。DB 各在自己的 `*-data` 網路（5432），API 各在自己的 data 與 edge 網路（HTTP 8080）。私有 S3 於各自 data 網路（TLS 9000），9001 管理介面停用外露。Gateway 與 Receiver 各有獨立的 `gateway-publish`、`receiver-publish` bridge，停用 IP masquerade，所有對主機的發布均由 Docker 動態配置於 `127.0.0.1`。兩個發布網路各限其對應服務。DB、S3、內部 API、Worker、Vault、Runner 及觀測端點均留在隔離網路或私有 socket。
- Gateway 依 listener 提供各自 SPA 根路徑、`/api/v1/` 和 `/readyz`，Airedale 另有 `/mcp`。直接 Webhook 模式只將兩條原生 `/webhooks/` 路徑轉至 `collie-native` TLS 8443。兩站使用獨立 origin，整合時 Collie 經 `https://gateway:8443` 讀 Airedale 原單，使用逐工作區授權的來源服務權杖。
- DMZ 的 Receiver 僅連 `receiver-data`、`dmz-edge` 及專屬回環發布網路 `receiver-publish`。Collie 與 Receiver 無共用網路。`dmz-egress` 為固定目的地 TLS 轉接，只在 `collie-edge` 介面監聽 8443→Receiver、9443→合成來源替身。關閉 IP forwarding，封鎖 DMZ 側新連線與往內網的轉送。內網 `collie-native` 使用 receiver 模式，經 `https://dmz-egress:8443` 主動領取及 ACK；Receiver 不持 Collie 連線資訊。合成來源在 `dmz-edge` 投遞 `/webhooks/{jira,gitlab}/{connectionId}`，Collie 須重讀權威來源後提交收件收據才 ACK。取件、Webhook 驗證、Receiver 維運憑證各自分離。
- 每個 run 自建 TLS CA、服務憑證與信任鏈，涵蓋實際 Docker DNS、轉接名稱及回環主機。只連當次合成端點，清除繼承的外部代理與服務目標，封鎖外網、主機網路、既有卷及真實外送。

## 生命週期與健康

`scripts/release/local.sh new <scenario> <release-dir>` 保留新的隨機 run ID（24 位十六進位）與私有狀態。`up <runId>` 依序啟動基礎服務、呼叫受控驗庫、啟動 gateway 及 API，依已核准的工作區身分與設定開啟 scoped 程序。`stop <runId>` 停止本次程序並保留現場。預定的 `make up-airedale`、`make up-collie`、`make up-all` 包裝此入口。

- `.feedback-desk/v1/{runId}/private/state.json` 保存 SHA、發行 manifest 摘要、組合、階段、資源完整識別與當前 endpoints。`resources` 記錄容器 ID、卷名、網路 ID 及所有權標籤，`endpoints` 以 service/port 名記錄實際連線位址。每個 run 加鎖，首次分配確認無同名資源，復工核對完整識別及同版摘要。以 `docker compose port` 重新取得動態埠，再更新 origin 與受控設定。
- 每庫 PG 先驗全新卷及空庫，獨立 admin 建立 migrator、app 和 Collie 專用 vault 角色，撤除 PUBLIC 跨庫權限。僅首次空庫執行 Flyway V1 migrate，禁止 baseline、clean、repair，然後 validate，以 app 身分執行 `dbcheck verify <db> /opt/v1/db/<db>/manifest.json`。Receiver 實際庫名為 `receiver`。同一 run 重啟只驗歷史、校驗、指紋、結構與有效權限。任何非空無歷史、錯版、遷移中斷、身分或權限異常均停止該庫相關服務及領件，保留卷及失敗證據。
- Vault 驗庫後以 `COLLIE_VAULT_URL` 的獨立 vault 角色及受保護 `COLLIE_VAULT_CONFIG` 啟動，與管理 API 共用指定 Unix socket。一般 DB 程序僅取得 app 的 `DATABASE_URL`、唯讀 `DB_MANIFEST`；S3 根管理及 migrator 密碼僅交受控工作。`COLLIE_PUBLIC_ORIGIN` 由 gateway 的實際 Collie HTTPS 埠決定，整合時設定 `COLLIE_AIREDALE_ORIGIN`／`COLLIE_AIREDALE_TOKEN_DIR`／`COLLIE_BINDING_ID`。獨立 Collie 省略 Airedale 設定。
- 首帳及工作區經受控操作、API 建立後才配置 `COLLIE_ORG_ID`、`COLLIE_WORKSPACE_ID`、`COLLIE_WORKER_USER`，來源與 AI 設定逐綁定驗權。DMZ 公告 `COLLIE_RECEIVER_ORIGIN=https://receiver:8443` 給 DMZ 合成來源，路由及 PullFile 備妥後啟動 Receiver 及取件程序。無 AI 保留人工流程，分析、修復、保存清理皆預設停用。
- PG `pg_isready`、MinIO `/minio/health/ready` 只證明基礎服務可連。Airedale、`collie-management`、Receiver 實際 `/readyz` 需通過驗庫，錯版停止或回 503。Gateway `/healthz` 檢查代理程序、`/readyz` 轉至各 API，另查 `/` 靜態站及同 origin API。Vault 需驗授權操作及 socket 權限；Worker、native、Bridge 需核對實際佇列進度、來源探測、心跳與收據，`collie-health` 供受控查核。程序 PID 或獨立 dbprobe 不足以通過業務就緒。
- 觀測資料含去敏 JSON 日誌、Request ID／Trace ID、佇列深度與等待、來源健康、Agent 在線及任務成本／成功率。Prometheus 9090 僅在 `observability` profile 內使用，`/-/ready` 驗自身就緒。OTel 4317／4318 與健康埠 13133 保留待接入（無快取，不列啟動依賴），實際指標及 Trace 覆蓋仍須驗收。

## 受控維運與備份

`scripts/ops/v1.sh` 是部署端受控入口，先核對本機操作人權限、run 歸屬、範圍、發行摘要，再依操作提供短期必要身分。輸入使用 stdin 或私有檔。一般 CLI、HTTP 路由及背景程序僅有業務權限。

| 操作 | 交界 |
| --- | --- |
| `init <runId> <db>` | 唯一 V1、獨立角色、Flyway 及 dbcheck；僅全新空庫遷移，同版驗庫 |
| `bootstrap <runId> <airedale\|collie>` | 專用 `airedale-admin`、`collie-admin`，密碼 stdin，限首帳、併發僅成功一次 |
| `recover-account <runId> <airedale\|collie>` | 專用管理命令，核對目標帳號及操作者，救援與撤銷舊工作階段、權杖同筆稽核 |
| `backup <runId>` | 停止寫入及領件，以一致的備份 ID 封存各庫、物件、檔案、設定及密鑰版本 |
| `restore <newRunId> <backup-dir>` | 新隔離資源、同版恢復、驗庫、驗物件及密鑰、對帳後復工 |

`evidence/ops.jsonl` 追加操作人、request ID、run ID、SHA、動作、目標、開始／結束及結果原因（含拒絕與失敗）。`collie-attest`、`collie-inspect` 與修復命令由可信操作端逐次驗權，證據及工作範圍綁定；一般用戶端只取得獲准結果。私有路徑依 JSON 固定，目錄 0700、一般機密檔 0600，Vault 專用目錄限必要群組穿越、socket 0660。遮蔽環境、設定、SQL 參數、完整 URL、金鑰、原始本文及憑證。

- Airedale 使用 `airedale-attachments`，Collie 預建 `collie-evidence`、`collie-artifacts`，每桶單獨身分及私有權限。Collie 基準的附件仍使用 `COLLIE_UPLOAD_DIR=/var/lib/v1/uploads`，連接至私有 `uploads` 路徑，S3 接通列待驗。外部附件按原來源授權取用。測試以合成物件驗拒跨桶、讀回摘要及人工保留，定期清理預設關閉。
- `private/backups/{backupId}/` 依 JSON 保存備份 manifest、各庫邏輯 dump（含 Flyway 歷史與收據）、物件及摘要清單、Collie 附件、未結操作 journal、設定、分離保管的加密 `keys.enc` 及外部版本參照。manifest 綁定來源 run、SHA、時間點、檔案與物件摘要，全部寫入完成才標成可還原。Vault MAC 與歷史主金鑰版本須完整，外部秘密依固定版本重掛；公開驗收報告僅含去敏索引。
- 還原需新的 run ID 與卷，核對同版備份後預建獨立角色、私有桶，再載入資料與物件，驗 Flyway validate、dbcheck、桶拒跨讀、物件摘要及金鑰可解密。停領至未結操作依原鍵、租約及外部收據對帳完成，無法確定者交人工，禁止重建 MR 或重送留言。保留來源備份與失敗現場。

## 待驗證的放行條件

V21 對四種組合逐一新建隔離 run，驗空庫、合成資料及收據保留的同版重啟、庫版及權限錯配停止、DMZ 反向連線拒絕與取件去重、CLI 無特權、維運拒絕及成功稽核、實際探針與觀測資料。V22 驗分桶、保存政策、主金鑰輪替與新 run 還原後對帳。證據寫入 `evidence/report.json`（完整 SHA、manifest／映像 ID、各項預期與結果、未驗原因），失敗保留私有狀態。僅合成資料，本卡只驗 JSON，Compose、產物、受控命令、網路、實際備份與還原均待整合驗證。
