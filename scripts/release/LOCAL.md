# V1 本機隔離編排

依 [部署契約](../../deploy/v1/README.md) 與 [layout.json](../../deploy/v1/layout.json) 執行。需要 macOS 或 Linux、本機 Unix Docker socket、Compose、Python 3.9+，以及已完成且符合 linux/arm64 鎖版的發行包與映像快取。從儲存庫根目錄執行。

```sh
release_dir="dist/v1/$(git rev-parse HEAD)/linux-arm64"
make up-airedale RELEASE_DIR="$release_dir"
make up-collie RELEASE_DIR="$release_dir"
make up-dmz RELEASE_DIR="$release_dir"
make up-all RELEASE_DIR="$release_dir"
```

每個 Make target 都建立新 run 並啟動，`RELEASE_DIR` 預設為目前 HEAD 的發行目錄。分段執行或復工時使用下列命令。

```sh
run_id=$(scripts/release/local.sh new all "$release_dir")
scripts/release/local.sh up "$run_id"
scripts/release/local.sh stop "$run_id"
scripts/release/local.sh up "$run_id"
```

`new` 成功只輸出 24 位十六進位 run ID。失敗及後續操作均以 run ID 識別，私有狀態保存在 `.feedback-desk/v1/<runId>/`。`stop` 用保存的完整容器 ID 及所有權標籤停止程序，保留卷、網路、容器、憑證及紀錄。正常停止執行中的 Vault 時，若仍有 socket，僅在確認原容器已停、掛載及 socket 所有人與 inode 均吻合後移除該執行期 socket。來路不明或故障遺留的 socket 需受控查核。

## 腳本交界

受控復原期間，`up` 取得 `private/local.lock` 後，先檢查 `private/recovery-hold.json`。只要路徑存在（含失效符號連結）或無法確認不存在，就拒絕啟動，不改寫階段與失敗紀錄，也不操作 Docker。`stop` 仍可執行。請由受控維運流程完成對帳後解除停領，勿手動刪除標記。

復原端建立或解除標記時須與編排共用 `local.lock`。目前 `scripts/ops/v1.py` 的 `private/ops.lock` 只互斥維運操作，無法單獨阻擋 `up`。`up` 持有 `local.lock` 呼叫 `ops init`，因此 `init` 不可重取這把鎖。

- `private/state.json` 保存 layout 定義的欄位，另有發行包絕對路徑 `releaseDir`、`ownerUid`、本機 `dockerHost`、`initializedDatabases`（已成功經 ops init 的庫）及 `databaseOperators`（庫名對 `{db}_operator`）。編排鎖為 `private/local.lock`。狀態採原子寫入，失敗階段與去敏原因追加至 `evidence/local.jsonl`。
- `resources.labels` 為 `io.airedale.v1.run-id` 對 run ID。`resources.volumes` 以 layout 的卷鍵對應 `{name, createdAt, labels}`。`resources.networks` 以網路鍵對應 `{name, id, subnet, internal, labels}`。`resources.containers` 以 Compose 服務名對應 `{id, labels}`。卷與網路名稱均為 `airedale-v1-{runId}_{鍵}`。
- 所選 scenario 的 data、edge 與 DMZ 網路均為 internal bridge，使用獨立且無重疊的 IPv4 /28 子網。Gateway 與 Receiver 分別使用 `gateway-publish`、`receiver-publish` 專屬具名 bridge，停用 IP masquerade 並限定回環發布。Renderer 須依 layout 將發布網路各自掛載到對應服務，使用具名外部資源、run 標籤及動態 `127.0.0.1` 發布埠。所有 Compose 操作固定 `-p airedale-v1-{runId} -f <private>/compose.yaml`，分階段指定服務名稱。
- `private/env/{db}-db.env` 供 PostgreSQL 初始化，包含實際庫名、postgres 帳號及 SCRAM 設定。`private/secrets/{db}-{postgres,migrator,app,vault,ops}.txt` 各為獨立隨機 64 位十六進位密碼。遷移、應用、Vault 與維運角色由 `scripts/ops/v1.sh init <runId> <db>` 建立及驗證，維運登入使用 `{db}_operator`。秘密檔案 0600，私有目錄 0700。維運密碼與角色密碼檔採受控注入。
- `python3 -I deploy/v1/render.py <runId>` 產生該組合的 Compose 設定及 TLS、S3 和服務設定。Gateway 允許上游稍後才啟動。`up` 取得新埠後再次 render，保留原有密鑰、TLS、路由及已核准設定，依 `endpoints` 更新 origin。供就緒探針的 CA 為 `private/tls/ca.crt`（容器內 `/run/v1/tls/ca.crt`）。兩個 S3 服務應提供 TLS `/minio/health/ready` 的 Compose healthcheck。
- `endpoints` 以 `gateway/airedale`、`gateway/collie`、`receiver/https` 等 service/port 鍵保存當次實際 HTTPS origin。復工重新取得埠，停止或失敗後清空。

## 啟動與就緒

1. 核對發行 manifest 與全部檔案摘要、本機映像 ID 和架構、原始卷與網路及容器識別。重啟前停止業務程序並唯讀確認原 PostgreSQL 資料目錄。
2. 啟動所選庫和 S3，確認 `pg_isready` 及 S3 healthcheck。每庫呼叫 ops init，交由該入口判斷空庫或同版並驗 Flyway、dbcheck。全庫通過後執行 `python3 -I deploy/v1/render.py <runId> storage` 初始化私桶。
3. 啟動 gateway，使用 `docker compose port` 查實際回環埠並更新設定，啟動 Vault 與 API。以當次 CA 驗 HTTPS `/healthz`、`/readyz`、SPA 首頁及未登入的 `/api/v1/auth/session` JSON 拒絕。Collie 另以管理 API 的執行身分查驗 Vault socket 類型、0660 權限及可寫入權限。
4. DMZ／all 於 `private/config/receiver.json` 具受控路由時啟動 Receiver，驗 HTTPS `/readyz`、內網 TLS 轉接、IP forwarding 關閉及反向 TCP 拒絕。Collie worker/native 須由受控設定提供組織、工作區與工作身分 UUID，native 另需非空來源設定。各服務維持自己的逐次身分與授權查驗。選配 runtime、runner、observability 留給明確配置的後續操作。

`phase=ready` 表示本次啟用的基礎服務與 HTTP 探針通過。`pending` 記錄尚未配置的服務、Vault 授權操作、佇列進度、來源、心跳與收據等仍需具身分的驗收。未設定 AI 時可使用人工流程。任何驗庫、資源、安全設定或啟動探針失敗均停止本 run 可確認的自有容器，保留卷與證據。若資源身分或發行摘要不符，交維運核查，另建空 run 需重新執行 `new`。

本入口僅使用本機快取映像、隔離網路、合成資料及受控本機來源。完整四部署、實際帳號與授權、觀測及備份還原依 R10 V21/V22 整合驗收。
