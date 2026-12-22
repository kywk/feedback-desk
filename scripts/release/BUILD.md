# V1 發行包建置（T24）

從儲存庫根目錄執行，依 [部署契約](../../deploy/v1/README.md) 與指定 SHA 內的 [layout.json](../../deploy/v1/layout.json) 建置。需備妥 Node 26.15.x、pnpm 12.30.1、Go 1.27.5、Python 3（支援 tarfile data filter）、Make、本機鎖定映像與離線依賴快取。

```sh
scripts/release/build.sh <40 位 commit SHA>
```

- 以 `git archive` 建立私人原始碼副本，工作樹中的未提交修改及既有 `dist/` 產物不會混入。`basis` 是設計基準，發行版本為傳入的 commit SHA。
- pnpm 12 採每次新建的私人 store（CAS、SQLite index）及 metadata（`v12/metadata`、`v12/metadata-full`），以 `pnpm install --offline --frozen-lockfile` 安裝。只使用已備妥的依賴快取，不帶入既有政策驗證成功紀錄、認證設定或專案註冊。快取缺件即停止。
- macOS 預設快取來源為 `~/Library/pnpm/store` 與 `~/Library/Caches/pnpm`。可設定 `AIREDALE_V1_PNPM_STORE`、`AIREDALE_V1_PNPM_CACHE` 指向已備妥的快取根目錄（或分別指向 store 的 `v11`、metadata 的 `v12` 子目錄）。來源須具備完整、穩定的離線快取。
- Go 使用 `GO` 指定執行檔（預設沿用根 Makefile 的 mise 路徑或 PATH），清除 GOROOT，核對固定版本。原本 Go 模組快取的 `cache/download` 作為本機檔案 proxy（可透過 `AIREDALE_V1_GO_MODCACHE` 指定模組快取根目錄）。新的 GOMODCACHE、建置快取及暫存目錄均位於私人現場，以 committed go.sum、唯讀模組模式驗證依賴。
- 核對本機 Docker Unix socket 與 layout 所列各映像的完整 ID、Linux arm64 架構。僅讀取映像資訊。

依 layout 逐一執行 Make target，Go 以 `GOOS=linux GOARCH=arm64 CGO_ENABLED=0` 建置並核對二進位檔的 build settings。`build.mk` 補充根 Makefile 尚缺的 `build-collie-health`、`build-airedale-admin`、`build-collie-attest` target。若指定 SHA 缺少任一必要入口（例如 `03006a4d9ece0769d42378fa6d30cb96afd3158a` 的 collie-attest），建置失敗。

## 輸出及檢查

成功時標準輸出為 `dist/v1/{sha}/linux-arm64/` 的絕對路徑。兩個網站、兩個獨立 CLI `index.js`、layout 允許的服務與維運二進位檔、執行節點、三庫各自唯一 V1 SQL 與原版指紋，以及公開契約。

建置前後以 go.work 解析本機模組，執行 contracts/agents/check-sdk.py 並核對 Collie 的 SDK 模組版本。隨包的 `ops/build-inputs.json` 列出管理、分析、修復入口、SDK 提交與子樹、go.work、go.work.sum、各 go.mod 和 pnpm 鎖檔摘要。依賴變動即停。SDK 原始碼目錄 `contracts/agents/corgi/sdks/go` 僅用於編譯，不複製至發行包。含 SDK 的二進位仍限本機，外部散布前須另查授權。

`manifest.json` 包含 `layoutVersion`、`sha`、`platform`、`files`（所有發行檔的相對路徑與 SHA-256，manifest 本身除外）、`images`（layout 映像名稱與 ID）、`contractVersions`（契約相對路徑與 OpenAPI `info.version`、JSON schema_version 或 operations.version）。manifest 完成後原子更名為正式發行目錄，既有發行目錄會被拒絕覆寫。

標準錯誤輸出顯示當次私人建置現場及主要階段，`build.log` 保存安裝及 Make 記錄。失敗保留現場，必要時備妥缺件後重建。發行 manifest 供本機部署及維運卡核對同版產物。V21、V22 的資料庫、Compose、服務健康及備份還原驗收另由整合卡負責。
