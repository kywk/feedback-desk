# Airedale 單一離線包

從儲存庫根目錄執行。使用已整合的完整小寫 commit SHA，以及相同提交的建置入口與 [layout 驗證器](layout.py)。舊版 layout、短 SHA、標籤、工作樹變更與先前 dist 不能作為發行來源。請在 `~/workspace/` 內使用 Git、Make 與支援 tarfile data filter 的 Python 3.11.4 以上版本。

```sh
unset GOROOT
sha=$(git rev-parse HEAD)
scripts/release/build.sh --check-inputs "$sha"
scripts/release/build.sh --cross-compile "$sha"
scripts/release/build.sh "$sha"
```

三種模式擇一。正式建置已包含相同的來源檢查與交叉編譯，無須重跑。

| 模式 | 需要的本機資源 | 成功輸出 |
| --- | --- | --- |
| `--check-inputs` | Git 快照、Python、Make，透過 `make -n` 檢查目標 | JSON，含 SHA、模組、依賴與必要設定摘要 |
| `--cross-compile` | 另需 Go 1.27.5 和離線模組快取 | 七個 Linux arm64 命令的 SHA-256 JSON |
| 不加選項 | 另需 Node 26.15.x、pnpm 12.31.0、[pnpm 離線種子](cache-pnpm.md)、Docker CLI 與本機 Unix socket | `dist/v1/{sha}/linux-arm64/` 的絕對路徑 |

前兩種都不呼叫 Docker、不出包。靜態檢查無法證明快取及實際工具、映像已備齊。建置前指定 `GO` 為固定版本的執行檔，未指定時優先尋找 mise 的 go/1.27，再用 PATH。將 `AIREDALE_V1_GO_MODCACHE` 設為專用模組快取的絕對路徑，須含 `cache/download`，只作本機 file proxy。停用 Go 自動下載工具鏈與 VCS，使用唯讀模組模式及全新的模組、編譯快取。

## 檢查與交付

- 僅接受 [layout 2](../../deploy/v1/layout.json)。核對唯一 go.work 的六模組、SDK 校驗值、九個目標、部署入口、Compose 服務和啟動命令、API 與 Receiver 的 HTTPS 探針。正式建置另以 `scripts/build/check-sdk.mjs` 在建置前後驗證 SDK 選版。
- 正式建置僅 inspect 本機預載的七項映像，逐項比對 ref 對應的完整 ID 與 linux/arm64。映像由環境預載，包中記錄 ID。腳本不拉取映像、不啟服務。
- 唯一契約為 `contracts/unified/openapi.yaml`，來源、封裝與 `manifest.json` 的 `contractVersions` 只接受 `2.0.0`。保留 layoutVersion 2、兩庫 V1 和既有 `/api/v1/` 路由。
- 發行目錄只收 Airedale 網頁、CLI、API、Worker、管理命令、Receiver、dbcheck、agent-bridge、repair-runner、主庫 V1、V2 及升版前後指紋、Receiver V1 及指紋、統一 OpenAPI、建置清單及 manifest。Go 產物核對入口套件、工具版本、GOOS、GOARCH 及 CGO_ENABLED=0。逐庫重算 Flyway 校驗值。實際結構指紋與角色權限由部署驗庫核對。
- `ops/build-inputs.json` 記錄 sha、aiModules、workers 與 sha256，涵蓋 go.work、go.work.sum、六份 go.mod、三份服務 go.sum 與 pnpm-lock.yaml。`manifest.json` 記錄 layoutVersion、sha、platform、files、images、contractVersions，files 涵蓋除 manifest 本身外的每個檔案。部署設定由同 SHA 儲存庫提供，不打包現場憑證。
- 私人快照、暫存及快取建於本樹 `local/`，正常結束或檢查失敗時自動清除。標準錯誤顯示階段與成功出包的 manifest.json SHA-256，供 RC 獨立核對。完成 `verify_release` 後才原子更名，不覆寫既有發行目錄。新裝、同版復原、隔離與實站證據另由 QA 驗收。

合成測試可執行 `python3 -B scripts/release/test_build_inputs.py`，不需要 Docker 或套件快取。

## 更新 Silo

發行、部署與附件驗收共用 [layout.json](../../deploy/v1/layout.json) 的 `release.images.s3`。升級時先選定社群維護的 pgsty/silo 穩定版完整標籤，更新該項的 `ref`，再從儲存庫根目錄預載並查核。

```sh
ref=$(python3 -c 'import json; print(json.load(open("deploy/v1/layout.json"))["release"]["images"]["s3"]["ref"])')
docker pull --platform linux/arm64 "$ref"
docker image inspect --format '{{.Id}} {{.Os}}/{{.Architecture}}' "$ref"
```

確認平台為 `linux/arm64`，將上列完整 `.Id` 寫入同項的 `id`。查核方式須與 `build.py` 和容器 `.Image` 一致。部分 Docker 版本在 inspect 加上 `--platform` 時會回傳不同的 ID。審查版面差異後，用下式重算摘要並更新 [layout.py](layout.py) 的 `_LAYOUT_SHA256`。

```sh
python3 -c 'import hashlib,json; print(hashlib.sha256(json.dumps(json.load(open("deploy/v1/layout.json")),sort_keys=True,separators=(",",":")).encode()).hexdigest())'
```

在隔離環境核對 `/bin/sh`、`chroot`、`mc` 和 `mcli`，用 Compose 驗證 `silo server`、TLS 就緒、私桶初始化、匿名拒讀、應用帳號讀寫及重啟復工。重新凍結同版來源並建置離線包，核對 manifest 的 `images.s3` 與實際 ID，再交獨立驗收。既有離線包與資料目錄維持原版。
