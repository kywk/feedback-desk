# Airedale V1.0 單一安裝

依 [ADR 0022](../../docs/adr/0022-modular-airedale.md) 與 [ADR 0023](../../docs/adr/0023-unified-release.md)，一次安裝提供一個網站、一套登入與一個主要業務庫。報案、接入、處理及派工共用 Airedale API。Worker 可另行啟用。選用 DMZ 時，Receiver 另有隔離的收件庫，使用者仍從同一網站進入。

## 準備離線候選

使用同一完整提交的乾淨工作樹、[版面 2](layout.json)、部署腳本與發行包。依[建置說明](../../scripts/release/BUILD.md)備妥 Node、pnpm、Go、Python 3.11 以上、OpenSSL、本機 Docker Unix socket 與支援 raw env 的 Compose。確認 Linux arm64 映像已按清單預載。缺映像或 ID、平台不符即停，不拉取。僅限合成資料、隔離網路及本機迴環。

從儲存庫根目錄操作。下例的 `card` 要替換為當次 QA 專用卡名。先確認工作樹與暫存路徑解析後都在本機 `~/workspace/` 下。保留既有目錄，不沿用其他任務的掛載。

```sh
unset GOROOT
umask 077
card=u9-01-qa
export AIREDALE_DOCKER_ROOT="$HOME/workspace/tests/airedale/$card/docker"
mkdir -p "$AIREDALE_DOCKER_ROOT"
sha=$(git rev-parse HEAD)
scripts/release/build.sh "$sha"
release_dir="$PWD/dist/v1/$sha/linux-arm64"
```

## 新裝與同版復工

選擇一個情境，執行同一個[本機入口](../../scripts/release/LOCAL.md)。各步成功後才執行下一步。記下 `run_id`，後續操作均使用同一識別。

```sh
scenario=airedale
run_id=$(scripts/release/local.sh new "$scenario" "$release_dir")
scripts/release/local.sh up "$run_id"
```

| 情境 | 入口與資料 | Webhook |
| --- | --- | --- |
| `airedale` | Gateway、API、主庫、私有附件桶 | Gateway 以 TLS 轉交 API 驗證 Jira、GitLab 投遞 |
| `dmz` | 同一套 Airedale，另含 Receiver、收件庫與固定目的地轉接 | 由 Receiver 收件，來源同步 Worker 主動取件及確認 |

1. 編排器為每個 run 建立私有目錄、獨立網路及專屬 bind 目錄。只有新建空庫可用遷移身分執行一次 Flyway V1。逐庫 validate，並用應用身分執行 dbcheck。禁用 baseline、clean、repair 或原地升級。
2. 核對 `local/v1/{runId}/private/state.json` 記錄的 `gateway/airedale` 動態迴環入口，以本次 `private/tls/ca.crt` 驗 TLS。驗首頁、`/healthz` 代理存活、`/readyz` API 驗庫與同源 API。不可用 PG、S3 探針取代業務就緒。
3. 依[受控維運](../../docs/deployment/operations.md)透過 `scripts/ops/v1.sh bootstrap "$run_id"` 建立首帳。帳密只走受控輸入。建立工作區、授權及來源綁定後，按[環境範本](RENDER.md)啟用 Worker、收件或排程。未設定 AI 仍可人工處理。
4. 暫停用 `scripts/release/local.sh stop "$run_id"`。同版復工用原 Docker 根目錄與 `up "$run_id"`，重驗完整 SHA、摘要、映像、掛載、資料庫歷史、結構、指紋、權限及既有桶。任何不符即停，保留資料、私檔及證據，不補建舊庫或重置資源。

備份前停止寫入及領件。還原使用新隔離 run 與同版備份，核對庫、附件、金鑰版本與未結操作收據後再復工。未確認的外部操作交人工對帳。結案僅清理本次已確認可回收的專屬資源，保留映像。

## 驗收界線

離線渲染測試只檢查設定與拒絕行為。整合 QA 另驗兩情境新裝與同版復工、錯版停機、DMZ 反向隔離、工作進度、附件權限及還原對帳。外部身分、來源與 AI 實站證據分列，不以本機結果簽核。
