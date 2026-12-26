# Airedale 獨立報案站部署

這套腳本把已提交版本建置為 Linux amd64 部署包，提供同源的 `/airedale/`、`/airedale/api/v1/`、`/airedale/readyz` 和 `/airedale/mcp`。只啟動 API 及靜態網站。資料庫、物件儲存與外層 HTTPS 入口由環境維運者管理。多站組合及標準發行流程見 [V1 部署契約](../v1/README.md)。

## 建置

在專用工作區準備 Node 26.15.x、pnpm 12.30.1、Go 1.27.5、Make、Python 3、Git、file、tar 和 shasum。將 BUILD_ROOT 指向已存在的隔離產物目錄，GOMODCACHE 指向同版模組快取，PNPM_CONFIG_STORE_DIR、PNPM_CONFIG_CACHE_DIR 使用[離線快取](../../scripts/release/cache-pnpm.md)。HOME、暫存和其餘工具快取也應指向隔離工作區。

```sh
bash deploy/standalone/build.sh "$(git rev-parse HEAD)"
```

腳本只在輸出目錄的原始碼副本調整前端路徑，印出 release.tar.gz 的位置。隨包保存 REVISION 和 SHA256SUMS。透過可信通道核對包的 SHA-256，將每版解壓至獨立空目錄，使用 `tar -xzpf` 保留執行及讀取權限。保存同版的本目錄以便同版復工。

## 部署主機

使用本機 Docker daemon、Compose v2 以上、Bash、Python 3.9 以上及 curl。預先載入對應架構的 Flyway 13.13.0 和經核准的 nginx stable Alpine 映像。後者須含 sh、wget 及 nginx，網站以 UID 101 執行。由維運環境匯出下列變數。站台參數和帳密不得提交。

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

## 離線預檢

在解壓後、初始化前執行。將 AIREDALE_EXPECTED_SHA 設為從核准紀錄取得的完整小寫 Git SHA。省略時只檢查 REVISION 格式及包內一致性。請先獨立核對壓縮包來源及摘要，保持發行目錄唯讀。包內清單無法證明來源。

應用連線採 `postgresql://airedale_app@db.example.invalid/support_qa` 格式，認證資料由維運端填入並依 URI 規則編碼。遷移連線採 `jdbc:postgresql://db.example.invalid/support_qa`，角色由腳本指定。不要在查詢參數覆寫身分或資料庫。兩個私有檔使用 LF、無重複鍵。執行預檢者須能讀取兩檔。確認容器 UID 可讀應用檔，兩個外部網路須不同。

```sh
bash deploy/standalone/deploy.sh preflight
```

省略動作也只執行預檢。檢查變數、檔案權限、連線字串中的庫名、附件設定與發行清單。失敗即停止，不啟動 Docker、不連線、不執行包內檔案。主機、連接埠、實際身分與權限、映像架構和可用性仍須另驗。

## 初始化與同版復工

1. 使用 PostgreSQL 16，核對 DB_CONFIG、應用連線與 Flyway JDBC URL 都指向同一庫。依[帳號規範](../../docs/deployment/accounts.md)分開維運、遷移及應用角色。public schema 由 airedale_migrator 持有，應用角色只能 CONNECT 到自己的庫，禁止 CREATE、TEMP 和角色繼承。共用叢集須先由 DBA 核准連線規則及跨庫權限。
2. 初次安裝由維運者確認全新空庫，以 airedale_migrator 執行包內 db/migrations 唯一的 Flyway V1，使用 public schema、cleanDisabled=true、createSchemas=false、target=1，再 validate。已有資料或歷史異常即停止保留現場，不做 baseline、repair 或重建指紋。
3. 執行下列檢查。首次安裝另用包內 bin/airedale-admin 和[首帳流程](../../docs/deployment/accounts.md)，設定 AIREDALE_DB_CONFIG 指向 DB_CONFIG 指定的檔案、DB_MANIFEST 指向包內 db/manifest.json。密碼經 stdin 傳入。不得將維運身分交給常駐服務。
4. 復工前備份資料、附件及設定，記錄原版本、掛載和映像。確認檢查通過再啟動。up 會重新驗證並只更新此專案的兩個服務。

```sh
# check 會解析 Compose、啟動短期容器，連線執行 Flyway validate 及 dbcheck
bash deploy/standalone/deploy.sh check
```

```sh
# 核准後才單獨執行 up，等待健康檢查最多 120 秒
bash deploy/standalone/deploy.sh up
```

## 入口與驗收

外層 nginx 須加入 EDGE_NETWORK，確認 airedale-web 別名沒有衝突。先備份生效設定，再將 edge.conf 片段放進指定 HTTPS server。單檔掛載需保留 inode，通過 nginx -t 才 reload。確認原有路由正常，無尾斜線轉址 308，首頁和資源回 200，readyz 回 200，匿名查詢 auth/session 回 401。用受控帳號驗登入、工作區和登出，啟用附件時另驗合成檔上傳及下載。

將 ORIGIN 設為核准的 HTTPS 來源，不含路徑或尾斜線。以下只檢查狀態碼，不送認證或跟隨轉址。

```sh
(
  set -eu
  probe() {
    code=$(curl -q --proto '=https' --max-time 10 -sS -o /dev/null -w '%{http_code}' "${ORIGIN:?}/airedale$1")
    printf '%s %s\n' "$1" "$code"
    test "$code" = "$2"
  }
  probe '' 308
  probe / 200
  probe /readyz 200
  probe /api/v1/auth/session 401
)
```

## 失敗處理

1. up 逾時可能已換掉部分服務。先隔離流量並停寫，保留去敏狀態、版本與稽核，還原入口設定並重新驗證 nginx。勿清卷、降版或修補 Flyway 歷史。
2. 原資料完好時，核對原核准 SHA、映像摘要、掛載及設定，只用相同版本依序重跑 preflight、check、up 和入口驗收。驗庫不符即停止。
3. 資料受損時，由資料管理者在隔離空資源還原同一時間點的 PostgreSQL、私有桶與對應金鑰版本。比對附件可讀性及權限，對帳在途寫入，核准唯一可寫端後才切回。外部資料服務須自備可驗證的備份工具。多服務套件另循[復原手冊](../../docs/deployment/recovery.md)。

## 本機 CI

從隔離原始碼副本根目錄執行。TMPDIR 須指向已建立且可寫的專用測試目錄。單站測試只用 Python 3.9 以上標準庫與 shell，V1 測試另需 Node 與 Go，合成資料會自動移除，不發布。

```sh
unset GOROOT
bash -n deploy/standalone/build.sh &&
bash -n deploy/standalone/deploy.sh &&
sh -n deploy/standalone/runtime.sh &&
python3 -B deploy/standalone/test_preflight.py &&
python3 -B -m unittest discover -s deploy/v1 -p test_render_scope.py &&
python3 -B -m unittest discover -s scripts/release -p test_build_inputs.py
```

## 後續改善待辦與放行條件

2026-12-26 評估仍暫緩 V1.0 上線。V13、V14、V23、V24 待簽核。[前次 RC 決議](../../docs/tracking/release/RC.md)的統計只適用於舊包。沿用[逐環境矩陣](../../docs/tracking/release/RC-matrix.md)記錄新版證據與阻擋原因，進度以[目前交接](../../docs/tracking/handoff/current.md)為準。

**實測界線**　本次部署審查僅涵蓋離線檢查、合成設定、替身及契約與模組邊界。契約檢查使用 Node 22，未驗指定的 26.15.x。尚未執行完整 `make verify`、建置與 RC 凍結、實包解壓、映像與網路驗證、連線 `check`／`up`、瀏覽器與 HTTPS 探針、實際資料庫、S3、外部整合或災難復原演練。

### P0 正式放行前

- [ ] **避免混用版本與架構。** 發行負責人固定 SHA、工具鏈及映像摘要，分開建置單站 amd64 與 V1 arm64，核對包外摘要與同版腳本。依[凍結流程](../release/README.md)固定 RC ID，獨立 QA 在同一候選版重驗 V13、V14、V21～V24，另確認來源預選、高載逾時回收及並行寫入死結回歸通過。
- [ ] **防止錯庫寫入與越權。** 在隔離環境驗證空庫初始化及同版重啟成功，錯庫、錯版或指紋不符均拒啟。依[角色分工](../../docs/deployment/accounts.md)確認應用無遷移權、私有桶拒絕跨服務讀取，輪替後新憑證可用、舊憑證失效。
- [ ] **排除代理正常但無法報案的情況。** 單站通過上方四項入口探針及驗庫後，以瀏覽器完成登入、送單、人工接手、補件與驗收。附件收回後舊連結須拒讀。無 S3 時只記錄無附件流程，代理的 `healthz` 回應不列為驗庫證據。
- [ ] **防止重派及過期寫入。** 依 [R13 驗收](../../docs/tracking/acceptance-r13.md)以同一工單串接受控 Gateway，重啟常駐 Worker，核對人工接手與取消紀錄，確認未重派且舊結果無法寫入。未獲授權時停用整合並列為阻擋。
- [ ] **避免跨庫修復提前邀驗。** 依[修復流程](../../docs/workflows/repair.md)完成受控 Git 交付與人工合併部署。缺任一庫版本或驗證收據時阻擋邀驗，補齊後重送同一事件只回寫一次並完成邀驗。
- [ ] **防止復原後雙寫或附件遺失。** 依[復原手冊](../../docs/deployment/recovery.md)在全新隔離資源演練同版還原，核對資料、物件與金鑰版本。確認附件可讀、在途操作逐筆對帳後，僅一端可寫。

### P1 對應功能開放前

- [ ] **防止撤權後仍能回寫。** 核准身分、資料範圍、費用與停止條件後，逐站驗 OIDC、Jira、GitLab 與 DMZ。以受控原單重現撤權及版本衝突（403、412），確認拒絕舊寫入，亂序與重送不產生重複回寫或 ACK。既有工作台回應為合成資料。
- [ ] **避免漏報積壓與重複計費。** 演練佇列積壓與恢復，確認告警觸發及解除，逐筆核對 AI 用量與帳務。記錄復原耗時與資料損失量，對照核准目標列出差距。

### P2 每次發行例行核對

- [ ] **避免手冊版本落後。** 比對同版[發行清單](../v1/layout.json)、建置說明與部署範例，確認工具鏈、目標架構與產物一致，單站和多服務包分列。
