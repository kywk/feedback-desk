# Airedale V1 單一離線包的凍結與重驗

依 [ADR 0022](../../docs/adr/0022-modular-airedale.md)、[ADR 0023](../../docs/adr/0023-unified-release.md) 及 [U9](../../docs/tracking/tasks/U.md#u9-候選與復原)，PM 固定一個完整 Git SHA，QA 獨立重驗同一份 Linux arm64 產物。直連與選用 DMZ Receiver 共用這份包。舊雙站候選、合成測試結果與歷史驗收紀錄均不能簽核新版。

## 凍結前

使用乾淨的同 SHA 工作樹，在根目錄操作。依 [建置手冊](../../scripts/release/BUILD.md) 準備鎖版工具鏈、離線快取及七項映像，完成正式建置。僅檢查輸入、交叉編譯或取得部分映像時，保持待驗，不得補造 manifest、映像 ID 或 RC ID。

工具需 Node 26.15.x、pnpm 12.31.0 鎖檔安裝的 yaml 與 Go 1.27.5。可用 GO 指定 Go 執行檔。只讀本機 Git 物件、指定目錄與檔案，無需啟動服務。Git 不得按需下載物件。建置端另保留去敏的實際工具版本、映像 ID 與架構及同 SHA 建置紀錄。

```sh
set -eu
set +x
umask 077
unset GOROOT
sha=${RC_SHA:?需指定完整候選 SHA}
test "$(git rev-parse HEAD)" = "$sha"
test -z "$(git status --porcelain)"
release_dir="$PWD/dist/v1/$sha/linux-arm64"
mkdir -p local
rc_dir=$(mktemp -d "$PWD/local/rc.XXXXXXXX")
export TMPDIR="$rc_dir"
node deploy/release/rc.mjs freeze "$sha" "$release_dir" "$rc_dir/rc.json"
```

成功會以 0600 在包外新建 `rc.json`，拒絕覆寫。PM 獨立保存輸出的 `sha`、`manifestSha256` 與 `rcId`，並把清單交給 QA。`rcId` 為 `sha256:` 加上整份清單 UTF-8 位元組的 SHA-256，包含末尾換行。產物或清單變動時須重新凍結並另列證據。

## 凍結範圍

| 清單內容 | 核對方式 |
| --- | --- |
| `airedale-v1-rc/2`、SHA、平台、layout 與 manifest 摘要 | 讀取指定 commit 的 [layout](../v1/layout.json)，限定 layoutVersion 2，逐位元組計算兩份 JSON 的摘要 |
| 產物與模式 | 單一網站與 CLI、API、Worker、管理工具、Receiver、dbcheck、agent-bridge、repair-runner。核對所有實檔、模式與 manifest，拒絕額外入口、連結、空檔及檢查期間變動 |
| 資料庫與契約 | 主庫 V1、V2 與升版前後指紋、Receiver V1 與指紋及唯一的 contracts/unified/openapi.yaml 與指定 SHA 原文一致。OpenAPI 的 `info.version` 與 manifest 的唯一契約版本均須為 `2.0.0`。依 [ADR 0030](../../docs/adr/0030-duke-contract.md)，計畫中的操作不列為已掛載能力 |
| 映像與工具鏈 | manifest 的七項映像 ID 須與 layout 相符。逐支 Go 執行檔驗 ELF arm64、平台、CGO 關閉、trimpath、編譯器、命令及實際連結模組 |
| `ops/build-inputs.json` | 逐欄驗 SHA、兩項 AI 模組鎖定、API 與 Worker 路徑。從 Git 重算 go.work、go.work.sum、pnpm-lock.yaml、六份 go.mod 及三份服務 go.sum 共 12 筆摘要 |
| `dependencies` | 保存建置入口、工作區檔案摘要、根與四套件版本、pnpm 兩份 YAML 文件的解析版本與 integrity、Go 連結模組及校驗碼或本庫路徑 |

## 獨立重驗

QA 從獨立紀錄取得 RC_ID、RC_SHA 和 RC_RECORD。使用同版工具，在隔離工作樹設定 TMPDIR 指向本卡私人目錄，保持發行目錄唯讀。安裝及同版復工前各重驗一次。

```sh
unset GOROOT
release_dir="${RELEASE_DIR:?需指定待驗包目錄}"
node deploy/release/rc.mjs verify "${RC_SHA:?}" "$release_dir" "${RC_RECORD:?}" "${RC_ID:?}"
node deploy/release/rc.mjs scan "$RC_RECORD" "${QA_SUMMARY_FILE:?}"
```

`verify` 先核對外部固定的 ID，再從 Git 與實檔重建清單並逐位元組比對。`scan` 只檢查指定的非空 UTF-8 文字檔，拒絕常見私鑰、權杖、憑證欄位、端點 URL 與私有路徑。仍須人工核對個資、客戶原文、附件及證據內容。退出碼 0 表示該操作通過，1 表示拒絕，2 表示用法錯誤。失敗時停止交付，保留原件及去敏原因碼。

重驗只能確認內容一致性。實際建置來源、Docker 映像可用性、新裝、同版復工、備份還原及實站能力均需獨立證據。依[本機編排](../../scripts/release/LOCAL.md)與[維運手冊](../../docs/deployment/operations.md)驗收，僅允許 `airedale` 或 `dmz`。QA 限預載映像、合成迴環與本卡專屬掛載。歷史、指紋、結構或權限不符即停，保留現場。依[驗收矩陣](../../docs/tracking/acceptance-u.md)分列模擬、本機、實站及待驗項目。

## 工具自測

在具備 layout v2 的同版工作樹執行 `python3 -I -B deploy/release/test_rc.py "$RC_SHA"`。自測從指定 commit 讀取鎖檔與契約，獨立組裝合成程式與測試清單，實際交叉編譯、凍結、重驗並測試竄改。暫存與快取限本樹 local/，離開時自動清除。舊版 SHA 只測拒絕並以非零退出，無法據此宣告新版通過。
