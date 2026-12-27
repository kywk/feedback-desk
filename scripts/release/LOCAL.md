# Airedale 本機安裝與同版復工

依 [layout](../../deploy/v1/layout.json) 與[建置說明](BUILD.md) 準備目前 HEAD 的 Linux arm64 發行包、本機 Unix Docker socket、Compose、Python 3.11+ 及鎖版映像。限隔離環境及合成資料。從儲存庫根目錄執行，先把範例卡名換成自己的專屬目錄。

```sh
unset GOROOT
umask 077
export AIREDALE_DOCKER_ROOT="$HOME/workspace/tests/airedale/u9-01-qa/docker"
mkdir -p "$AIREDALE_DOCKER_ROOT"
release_dir="dist/v1/$(git rev-parse HEAD)/linux-arm64"
run_id=$(scripts/release/local.sh new airedale "$release_dir") || exit 1
scripts/release/local.sh up "$run_id"
```

`new airedale` 安裝單站，`new dmz` 另加 Receiver 與獨立庫。成功只輸出 24 位十六進位 run ID。私有設定和證據放在 `local/v1/<runId>/`，目錄 0700、私有檔案 0600。資料只掛載 `$AIREDALE_DOCKER_ROOT/<runId>/{airedale-pgdata,airedale-objects,receiver-pgdata}` 中所選項目，不建立 Docker 卷。主庫另有 Vault 讀取與維運憑證，Receiver 只有 postgres、migrator、app 三組。全程不拉取映像。

## 啟停與復工

```sh
scripts/release/local.sh stop "$run_id"
scripts/release/local.sh up "$run_id"
```

- 在相同工作樹保留原 `AIREDALE_DOCKER_ROOT`、發行包、資料、憑證與 `private/state.json`。每次 `up` 核對版號、SHA、摘要、映像平台、容器所有權、網路及 bind 路徑、裝置和 inode。停止業務寫入，唯讀檢查 PGDATA，經 `scripts/ops/v1.sh init` 逐庫驗證空庫或同版 V1。首次建立私桶，之後依 `storageInitialized` 驗證原桶。復工不重做帳號初始化。
- `up` 持有 `private/local.lock`，偵測到 `private/recovery-hold.json`、失效連結或無法判明時拒絕啟動。維運端以同一把鎖建立及解除停領，`init` 不重取。停領仍可 `stop`。失敗保留現場，去敏原因見 `evidence/local.jsonl`。勿手動移除停領或重建缺失資料。
- Gateway 與選配 Receiver 僅發布動態迴環 HTTPS 埠。從 state 的 `endpoints` 讀取 `gateway/airedale` 與 `receiver/https`，CA 在 `private/tls/ca.crt`。每次復工重取連接埠。閘道檢查首頁、健康、就緒及匿名 session 拒絕。Receiver 需要受控路由才會啟用。
- 全新安裝就緒後，以 `scripts/ops/v1.sh bootstrap "$run_id" LOGIN < password-file` 建立管理員。僅在核准後於 `private/env/airedale-worker.env` 同時提供組織與工作區 UUIDv7（`AIREDALE_ORGANIZATION_ID`、`AIREDALE_WORKSPACE_ID`），再執行 `up`。來源同步另依部署契約授權。未配置時維持人工流程。`ready` 只代表已啟用的基礎與 HTTP 檢查通過，工作進度與收據另見 `pending`。

## 選配監控及合成驗收

使用 `python3 -I scripts/release/metrics.py up "$run_id"` 啟用 API 及已啟動 Receiver 的私有抓取器。使用相同命令的 `stop` 停止抓取器與業務程序。各抓取器只共用目標的網路命名空間，Prometheus 資料在 tmpfs，無對外監控埠。

`python3 -I scripts/release/scoped.py "$release_dir"` 驗合成登入、工作區與 Worker 復工。[DMZ 驗收](dmz.md) 驗隔離及租約。`python3 -I scripts/release/metrics_verify.py "$release_dir"` 驗私有指標與去敏追蹤。三者各建新 run，結束後停止並留下證據。QA 查核後僅清理該 run 專屬資源，保留快取映像。識別不符時保留現場。
