# T24 Renderer 交界

從儲存庫根目錄執行，由 `scripts/release/local.sh` 持有 run 鎖及資源所有權。

```sh
python3 -I deploy/v1/render.py <runId>
python3 -I deploy/v1/render.py <runId> storage
```

第一個命令依同版發行 manifest、run 狀態及 [layout](layout.json) 產生 `private/compose.yaml`。原始 Compose 範本採 JSON 相容的 YAML，讓 Python 隔離模式使用標準函式庫。資料庫 env 與密碼由 local 卡建立。第二個命令在 DB 驗證及 S3 啟動後執行，透過當次 data 網路內的一次性容器查核 TLS readiness、建立私桶及授予各桶身分的 GetObject、PutObject。重新執行沿用當次密碼與資料。

## 網路與 TLS

- data、edge 與 DMZ 使用 local 卡建立的具名 internal bridge。Gateway 與 Receiver 分別另連 `gateway-publish`、`receiver-publish`，各自關閉 masquerade、限定 127.0.0.1 動態發布。兩個對主機發布的程序在啟動時移除預設路由，再以一般身分執行。
- DMZ 轉接使用 collie-edge 子網內的固定 IP，僅於該介面監聽 8443 與 9443，轉接固定 Receiver 與合成來源，IP forwarding 關閉。Docker DNS 只解析當次網路服務。
- CA 為 `private/tls/ca.crt`，各 TLS 服務使用獨立憑證及私鑰。Receiver 與 DMZ 合成來源憑證另涵蓋 `dmz-egress`。合成來源的憑證在 `private/tls/source-fixture/`。本機 PostgreSQL 連線限定各自 data 網路，採 SCRAM 身分與應用角色。
- Gateway `/healthz` 驗代理存活，`/readyz` 轉至實際 API。MinIO 快取映像內建的 `mc ready` 負責 Compose 健康檢查，storage 另使用鎖版代理映像的 curl 查核 TLS `/minio/health/ready`。Vault socket 健康檢查供啟動順序使用，授權操作、Worker 及原生來源的業務就緒需逐次受控查核。

## 設定與選配

- local 取得 `endpoints["gateway/collie"]` 後重新 render，更新 `COLLIE_PUBLIC_ORIGIN`。既有 CA、服務金鑰、Vault MAC／主金鑰及路由 JSON 沿用。
- `private/env/{service}.env` 使用 Compose raw 格式。受控寫入的 Collie 工作區身分、Binding、原生授權、分析及修復設定鍵在重新 render 時保留。native 與 Receiver 路由檔初始為空陣列，取得授權及逐綁定設定後依 local 入口重啟。native direct 模式具 direct 路由設定才產生 Webhook 代理路徑。
- `private/config/native/` 掛載到 `/run/v1/native`，Airedale 整合權杖目錄為 `private/config/airedale-tokens/`。DMZ 取件的 ReceiverOrigin 為 `https://dmz-egress:8443`，合成來源面向 Receiver 的 origin 為 `https://receiver:8443`。Receiver 路由中的 Webhook、Pull 及 Ops 憑證由受控設定按綁定分離配置。
- worker 分析設定使用 `/run/v1/config/collie-analysis.json`、journal 使用 `/run/v1/journal`。修復設定使用 `/run/v1/config/collie-repair.json`、可信執行目錄使用 `/run/v1/runner`。runtime 與 runner 依 layout 明確啟用，runtime-edge 共用 worker 網路命名空間。Bridge 與 repair-runner 由專屬執行節點配置。
- Vault 使用獨立程序 UID 與共用 socket 群組，主金鑰及 MAC 的私有設定在 `private/config/collie-vault.json`。外部秘密版本的受控掛載目錄為 `private/config/vault-external/`，容器內為 `/run/v1/vault-external`。外部版本檔使用專屬 Vault 身分可讀的權限。

## HTTP 觀測選配

依[三站追蹤契約](../../docs/deployment/telemetry.md)，`observability` 預設關閉。用 `local.sh new` 建立 run；若需觀測，改以專用入口啟動及停止。Receiver 仍須備妥受控路由後才會啟動。每次 `up` 逐庫依原編排流程驗庫。

```sh
run_id=$(scripts/release/local.sh new all "$release_dir")
python3 -I scripts/release/metrics.py up "$run_id"
python3 -I scripts/release/metrics.py stop "$run_id"
```

- 觀測入口持有同一 run 的 `private/local.lock`，僅為本次部署的 renderer 注入 `AIREDALE_V1_OBSERVABILITY=1`。三站各自使用 `METRICS_ADDR=127.0.0.1:9464`。一般 `local.sh up` 重新 render 時省略此鍵。主 Compose 專案沿用原有服務及網路，`observability` 由專用入口展開為逐站 sidecar。
- 每個已啟動的 `airedale-api`、`collie-management`、`receiver` 有一個以鎖版 Prometheus 映像執行的 sidecar。它只共用該服務完整容器 ID 的網路命名空間，使用各站生成的 `private/config/prometheus-{service}.yml`（唯讀）。每五秒抓取一次 `127.0.0.1:9464/metrics`，僅保留 `http_requests_total` 的五種狀態類別及 Prometheus 自身抓取狀態。查詢入口也限制於 `127.0.0.1:9090`。
- sidecar 使用 run 專屬標籤及名稱、非 root、唯讀根檔案系統、無 capabilities、無發布埠、不新增網路或持久卷。使用 tmpfs 保存當次指標；由 `metrics.py up` 驗 Prometheus 就緒、`up=1` 與五組實際樣本。觀測中的 run 以 `metrics.py stop` 停止並移除本 run 的暫時抓取器，再停止原業務程序並保留原卷、網路及私有紀錄。之後可用觀測入口同版復工，或以一般 `local.sh up` 恢復預設關閉。

最小隔離驗收使用同 HEAD 離線發行包，執行 `python3 -I scripts/release/metrics_verify.py "$release_dir"`。每次建立新 all run 與合成 Receiver 路由，驗預設停用、三站抓取及狀態計數、非回環拒連、公開入口無指標、請求 ID 與去敏 Trace 對應，結束停止留卷。證據在該 run 的 `evidence/metrics-report.json`。錯誤停止並交 Astra 查核。

## 重新產生時保留的受控設定

只從同一 run 的 `private/env/{service}.env` 讀取，每行一個 `KEY=value`。目錄限本人 0700，檔案限本人 0600，禁止連結。用受控私檔寫入，勿將憑證放入命令列、日誌或輸出展開的 Compose 設定。移除選配鍵後重新產生並重建對應容器。未列入的鍵不沿用，資料庫、Vault、S3、TLS、站台 origin 與路由由部署契約產生。維運帳密及救援檔只交給受控維運入口。

下表鍵名省略 `COLLIE_` 前綴。Vault 不沿用任何選配鍵。

| 服務 | 保留鍵 |
| --- | --- |
| management、worker、native、repair | `ORG_ID`、`WORKSPACE_ID`、`WORKER_USER`，逐服務指定授權身分 |
| management、worker | `NATIVE_CONFIG`、`RESOLUTION_DIR`、`RESOLUTION_VERIFY_KEY` |
| management、worker、repair | `REPOSITORY_ROOT`、`CORGI_DISPATCH`（省略預設 rudy，明填限 rudy 或 legacy，三者一致，見 [SIT 手冊](../../docs/deployment/rudy-sit.md)） |
| management | `CONNECTION_ENDPOINTS`（逗號分隔的完整 HTTPS 位址，含埠及路徑，未設定全部拒絕）、`EXTERNAL_VERIFIER_KEY`（無填充 base64url Ed25519 公鑰，缺少時拒絕驗證）、`NATIVE_GRANTS` |
| management | `OIDC_PROVIDER_ID`、`OIDC_ISSUER`、`OIDC_CLIENT_ID`、`OIDC_CLIENT_SECRET`、`OIDC_REDIRECT_URL` |
| management | `SOURCE_VERIFY_KEY`、`AIREDALE_LOOKUPS`、`REVIEW_PROOFS`、`DEPLOYMENT_SOURCES`、`WHIPPET_ORIGIN` |
| worker | `BINDING_ID`、`ANALYSIS_CONFIG` |
| repair | `REPOSITORY_MIRRORS`、`REPAIR_MODE`、`REPAIR_CONFIG` |

保留外部設定不會新增對外網路、主機目錄掛載或服務授權。所需資料須已在容器內可讀。native 的 `COLLIE_NATIVE_CONFIG` 固定由 layout 指定。

### 三站保存政策

排程預設關閉。以下檔案鍵只接受 `/run/v1/config/` 加指定檔名，從本次 `private/config/` 同名私檔唯讀掛載至指定服務。缺檔、非私檔或路徑不符時停止產生。以新檔替換後須重建容器才會讀到新檔。

- airedale-api 同時指定 `AIREDALE_RETENTION_WORKSPACE_ID` 及 `AIREDALE_RETENTION_SESSION_FILE`（`airedale-retention.session`），每小時重驗本站管理員 session 及政策。
- collie-management 指定 `COLLIE_RETENTION_INTERVAL`（至少一分鐘）、`COLLIE_RETENTION_USER` 及組織、工作區。排程身分獨立於 worker。
- receiver 的 `RECEIVER_RETENTION_ADDR` 限容器回環，需 `RECEIVER_RETENTION_CA`（`receiver-retention-ca.crt`）及 `RECEIVER_RETENTION_GRANTS`（`receiver-retention-grants.json`）驗證用戶端憑證與路由授權。另設 `RECEIVER_RETENTION_SCHEDULE=true` 才啟動排程，不發布管理埠。

## S3 私有資料

- 伺服器根身分檔為 `private/secrets/{service}-root-user.txt`、`{service}-root-password.txt`，由該 S3 程序及受控 storage 初始化工作使用。
- 各桶的 access key 固定為桶名，私密金鑰檔為 `private/secrets/{bucket}.txt`。管理 API 掛載 evidence 金鑰，修復工作掛載 artifacts 金鑰，兩者的 CA 掛載於 `/run/secrets/collie-s3-ca.pem`。Airedale API 使用 attachments 專屬身分。保存排程預設停用。
- 僅 airedale-attachments 身分另授本桶 GetBucketVersioning 與 ListBucket，供確認桶從未啟用版本控制及讓不存在物件的 HEAD 回 404。ListBucket 也允許列出本桶鍵名。DeleteObject 僅授本桶兩段 UUID 形狀的鍵，服務另核對工作區及物件 UUID。正式附件也使用相同鍵格式，必須由服務驗證未認領、無引用及到期。禁止跨桶、刪除版本及調整版本設定。詳見[保存限制](../../services/airedale/internal/retention/README.md)。

## R13 工作區與 AI 服務

未設定下列選配鍵時不掛載 AI 設定或憑證。無工作區身分不啟動 Worker，仍可使用人工流程。僅設定 COLLIE_ORG_ID、COLLIE_WORKSPACE_ID、COLLIE_WORKER_USER 時，Worker 不領分析任務。設定分析檔卻缺工作身分時停止啟動。

各服務只接受自己在 private/env 下的同名 env 檔。以下檔案位於 private/config，權限 0600，使用表列容器絕對路徑，唯讀掛載。不得將金鑰直接填入 env 或發行包。

| 服務 | 啟用鍵 | 容器路徑與格式 |
| --- | --- | --- |
| collie-management | COLLIE_AGENT_SERVICES | /run/v1/config/collie-agent-services.json，依 [Site 陣列](../../services/collie/internal/agentadmin/services.go) 設定核准位置、版本、金鑰參照及試跑上限。Interval 與 ScheduleUser 啟用排程 |
| collie-management | COLLIE_TRIAL_PULL | /run/v1/config/collie-trial-pull.json，依 [trialPull](../../services/collie/cmd/collie-management/trial.go) 綁定服務帳號及來源，需同時配置服務 |
| collie-worker | COLLIE_ANALYSIS_CONFIG | /run/v1/config/collie-analysis.json，依 [分析設定](../../services/collie/internal/analysisworker/config.go) 固定來源、連線與授權版本、候選及備援 |
| collie-repair | COLLIE_REPAIR_CONFIG | /run/v1/config/collie-repair.json，依 [修復設定](../../services/collie/internal/repairworker/README.md) 逐次授權 |

管理端另設 COLLIE_CONNECTION_ENDPOINTS 核准端點及 COLLIE_AI_PROBE_CIDRS 探測網段（逗號分隔，未設定則拒絕 AI 探測）。僅在啟用服務時掛載 private/config/agent-keys 為 /run/v1/agent-keys，KeyFile 指向其中的獨立私有檔。各程序的 Dir 或 Journal 使用 /run/v1/journal，對應 private/journal/{service}，目錄 0700。只在新 run 使用此配置。舊 journal 須先人工核對未結收據，不自動遷移。

試跑領件僅在啟用 COLLIE_TRIAL_PULL 時由 Gateway 的 /trial/mcp、/trial/bridge、/trial/bridge/report 轉給管理端。正式路徑不帶 /trial，仍由選配 runtime-edge 轉至 Worker。兩者不互相備援。本機隔離網路不自動開放外送。

同版重啟後先驗 /readyz，再以授權帳號查目錄、佇列進度、實例心跳及收據。collie-health 的 agentHealth 統計待查回、待停止或回收、逾期租約、已撤銷實例、稽核拒絕與事件數。停止派工後先核對在途工作、停止及回收證據，再移除選配鍵、保留 journal 並重新產生設定與重啟。復原時重驗連線、授權版本及未結收據，禁止直接重送。
