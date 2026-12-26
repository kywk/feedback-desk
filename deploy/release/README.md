# V1 RC 凍結、核對與維運

依 [T24 發行建置](../../scripts/release/BUILD.md)、[部署 layout](../v1/layout.json)、[V23/V24](../../docs/tracking/tasks/R11.md) 及 [R11-02 交接](../../docs/tracking/release/R11-02.md) 執行。PM 另行固定整合版完整 Git SHA 與 RC ID，由獨立 QA 核對。

## 建置與凍結

使用與指定 SHA 相同的乾淨隔離工作樹、鎖版工具鏈及本機離線快取。依 BUILD.md 準備私人 pnpm store/metadata 副本、Go 模組快取與 Linux arm64 映像。建置端執行下列命令，`RC_SHA` 由 PM 提供。

```sh
set -eu
set +x
umask 077
unset GOROOT
sha=${RC_SHA:?需指定完整候選 SHA}
test "$(git rev-parse HEAD)" = "$sha"
test -z "$(git status --porcelain)"
release_dir=$(scripts/release/build.sh "$sha")
rc_dir=$(mktemp -d)
```

工具需 Node 及同版鎖檔安裝的 `yaml`，另需可讀取 Go build info 的鎖版 Go（可按 BUILD.md 指定 `GO`）。在新的 QA 工作樹以私人快取執行 `pnpm install --offline --frozen-lockfile`，或使用當次 build 私人 `source/` 中的 `deploy/release/rc.mjs` 及其已安裝依賴。執行目錄皆為存有指定 commit 的 Git 儲存庫根目錄。

```sh
rc_tool=deploy/release/rc.mjs
node "$rc_tool" freeze "$sha" "$release_dir" "$rc_dir/rc.json"
shasum -a 256 "$rc_dir/rc.json"
```

`freeze` 完整核對後獨占建立 0600 清單，輸出 `sha`、`manifestSha256`、`rcId`。RC ID 為 `sha256:` 加上 `rc.json` 完整 UTF-8 位元組（含末尾換行）的 SHA-256。同一份產物及相同 Git 輸入會產生相同清單。每次重建先使用新隔離目錄，任何摘要變更均重新列候選識別及證據。

| 清單欄位 | 核對來源 |
| --- | --- |
| `sha`、`layoutVersion`、`layoutSha256`、`platform` | 指定 Git commit 及其部署 layout，Linux arm64 |
| `manifestSha256`、`files`、`artifacts` | T24 原 manifest 及完整實檔摘要，核對白名單與模式、三份 V1 SQL 及指紋。網站限首頁及 Vite assets 內的網頁資產，CLI 限獨立 index.js，拒絕額外、連結、私有路徑及退役入口 |
| `images`、`toolchain` | layout 鎖定的映像 ref／ID、同版 layout 指定的 Node、pnpm、Go 版本。逐 Go 產物驗 ELF arm64、GOOS、GOARCH、CGO、trimpath、編譯器及對應命令 |
| `contractVersions` | 逐份契約與同 SHA 的 Git blob 比對，再解析 OpenAPI、schema 與 operations 版本 |
| `dependencies` | 同 SHA 的建置入口、workspace package manifests、pnpm 與 Go workspace/module/sum 檔案摘要、套件版本與完整 lock package／integrity 清單、每個 Go 產物實際連結模組及 sum（本庫模組對應相對路徑） |

清單的 pnpm 依賴涵蓋 workspace 完整鎖檔，含其他平台及開發依賴。Node 實際 patch 版及映像的本機觀察值由建置與部署端另留去敏版本證據。Go 發行建置關閉 VCS 嵌入及修剪路徑，因此由可信的同 SHA 建置流程提供原始碼來源證據。清單提供內容一致性與依賴追溯，V01～V24 的驗收及放行仍由獨立 QA 與 PM 完成。

## 獨立核對及去敏

QA 從 PM 取得獨立固定的 `RC_SHA`、`RC_ID` 與 RC 清單。使用獨立的同版工具與本機 Git 物件，逐項重算；清單可移至另一個隔離環境。

```sh
rc_record=${RC_RECORD:?需指定已固定的 RC 清單}
node "$rc_tool" verify "$RC_SHA" "$release_dir" "$rc_record" "$RC_ID"
node "$rc_tool" scan "$rc_record" "$QA_SUMMARY_FILE"
```

`rc_record` 為收到的 `rc.json` 路徑，`RC_ID` 必須取自已固定的獨立紀錄。驗證使用原 manifest 位元組及唯讀發行目錄，重新解析 Git 原始契約和鎖檔、比對所有產物及 RC 清單，並檢查清點期間的檔案變動。核對期間須保持發行目錄穩定，部署前再次驗證。任何拒絕均停止交付並保留原檔與去敏原因碼。

工具只讀 Git 已提交的白名單輸入、發行檔與明確指定的摘要，清單使用相對路徑及核准的版本欄位。發行檔掃描常見金鑰、權杖、含憑證 URL 與私有路徑。`scan` 另外檢查明確指定的 UTF-8 文字摘要，拒絕憑證欄位、Bearer、端點 URL 及可疑機密檔名。輸出僅含核對結果、原因碼或內容識別。退出碼 0 為該操作通過，1 為拒絕，2 為用法錯誤。

掃描採固定模式，仍需人工去敏檢視客戶原文、個資、編碼內容、附件及未涵蓋的秘密格式。QA 報告限使用驗收 ID、版本、事件／收據識別碼、去敏預期與觀察、摘要及證據相對索引。建置現場、原始日誌、私有設定、資料庫、物件、金鑰及備份封裝留於受保護位置。

## 安裝、停止與同版復工

依 [本機編排](../../scripts/release/LOCAL.md) 及 [維運手冊](../../docs/deployment/operations.md) 使用新空卷、新 run、隔離網路與合成資料。只選授權的 `airedale`、`collie`、`dmz`、`all` 組合。核對候選並由具權維運者執行。

```sh
scenario=${SCENARIO:?需指定部署組合}
node "$rc_tool" verify "$RC_SHA" "$release_dir" "$rc_record" "$RC_ID"
run_id=$(scripts/release/local.sh new "$scenario" "$release_dir")
scripts/release/local.sh up "$run_id"
scripts/release/local.sh stop "$run_id"
node "$rc_tool" verify "$RC_SHA" "$release_dir" "$rc_record" "$RC_ID"
scripts/release/local.sh up "$run_id"
```

- `up` 核對本機映像架構／ID、資源歸屬、原庫及 Flyway 歷史、指紋與權限。空庫初始化一次，同版復工唯讀重驗。錯版、探針或權限失敗即停止本 run 可確認的程序並保留卷與故障證據。
- 透過當次 CA 及實際動態埠驗健康與身分拒絕，檢查 `pending`。未配置 AI 先使用人工功能。來源、Worker、外部執行器及 Runner 各依核准身分設定和隔離驗證。
- 首位管理員及救援循 [受控維運](../../docs/deployment/accounts.md) 及 `scripts/ops/v1.sh`，憑證經私有 stdin，核對逐次授權、原帳號及稽核。一般 CLI 維持 API 操作。
- 此版僅支援新裝及同版復工。若初始化中斷、版本漂移或發行重建摘要不同，保持故障現場並重新核對候選或建立新的空隔離 run。舊資料、卷與金鑰依原保管政策保存。

## 備份與復原

依 [T25 完整復原手冊](../../docs/deployment/recovery.md) 操作。先以獨立 RC ID 核對來源及目的使用的同 SHA、同 manifest 發行包。備份前封鎖其他節點領件、執行器及寫入，封裝金鑰分離保管。

```sh
backup_id=$(scripts/ops/v1.sh backup "$run_id" < "$CUSTODY_KEY_FILE")
backup_dir="$PWD/.feedback-desk/v1/$run_id/private/backups/$backup_id"
new_run_id=$(scripts/release/local.sh new "$scenario" "$release_dir")
scripts/ops/v1.sh restore "$new_run_id" "$backup_dir" < "$CUSTODY_KEY_FILE"
```

目的 run 必須是同組合、尚未 up 的新空資源。還原驗備份 HMAC、資料庫、物件、附件、Vault 歷史及外部秘密版本，保留停領狀態。依復原手冊中目的 `restore --review` 或來源 `backup --review` 取得所選 run 的對帳檢視，依原操作鍵、租約、收據及 journal 核對後由具權維運者產生私有 proof。核准單一復工 run 後僅執行對應命令。選定還原目的 run 時執行下列命令。

```sh
scripts/ops/v1.sh restore "$new_run_id" "$backup_dir" --resume "$PROOF_FILE" < "$CUSTODY_KEY_FILE"
```

選定原來源 run 時執行下列命令。

```sh
scripts/ops/v1.sh backup "$run_id" --resume "$backup_dir" "$PROOF_FILE" < "$CUSTODY_KEY_FILE"
```

通過受控復工閘門及稽核後再次驗 RC，僅對已核准的 run 執行 `local.sh up`。任何未明副作用、驗庫、驗摘要或對帳失敗均維持停領並保留備份、原卷及故障證據。需另建新 run 的還原重試沿用可信同版備份。實站授權及 V21/V22 複驗條件見 [R11-02 交接](../../docs/tracking/release/R11-02.md)。
