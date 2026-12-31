# W 系列 LabMasa SIT 建置與預置

2027-01-01（台北）。建置來源為 `main` 的 `c722af3dc1ff502892d06e20b6102881d56c5934`。[W 任務卡](../tasks/workspace-hub.md) · [驗收矩陣](../acceptance-w.md)

## 本機建置

- 舊站 Web 補丁的 SHA-256 與 `5652c4a` 的差異檔相同。Gateway 補丁與 `fda525d` 的 Gateway 路徑有相同的 `git patch-id --stable`，也通過 `git apply --reverse --check --ignore-space-change`。從版控快照建置，沿用已合入的兩項修正。
- 使用離線種子完成 `make bootstrap OFFLINE=1`，用 Node 26.15.1 與 pnpm 12.31.0 建置 Web，確認入口的資產路徑位於 `/airedale/` 下且檔案齊全。用 Go 1.27.5 交叉編譯 API、Worker、管理命令、dbcheck 與 sitpm，逐支核對 Linux amd64 與 `CGO_ENABLED=0`。
- 單一 V1 的 Flyway 校驗值為 `-1977506686`，與同一 SHA 的驗庫 manifest 相符。分批功能回歸沿用既有 W 驗收紀錄。

## LabMasa 預置

- 先讀主機規範，核對 x86_64、兩處掛載和既有 Docker 資料根目錄。`releases/c722af3-sit` 的 36 件受清單涵蓋的檔案全部通過 SHA-256 核對。`SHA256SUMS` 本身的摘要為 `724f054297913a78ee4161794a8f48eda722bf310c121cf54b03c0acaa7e4828`。
- 候選 Compose 保留 `ad31` 專案、四個容器名稱、原網路和現役 amd64 映像。V1、驗庫 manifest 與程式位於 `runtime/`。私有環境檔副本放在容器掛載外。解析後的應用與 Vault 連線只將庫名改成 `app_airedale_w`，沿用既有角色帳密。ops 設定副本一併備妥，原 Vault 設定及憑證保留原本的唯讀掛載。
- 已核對既有容器 ID、啟動時間與狀態以及現役 Compose、私有設定及共用路由。LabMasa 本卡作業限於預置與靜態驗證。

## 維運切換與待驗

在候選目錄執行 `./cutover.sh stop-old`，再由維運者切換資料庫連線權，使 `airedale_app` 只能連到新庫。`./cutover.sh start-new` 先以應用身分執行 `dbcheck verify`，驗庫通過才啟動新版。`./cutover.sh verify-new` 可單獨驗庫。

回退時執行 `./cutover.sh stop-new`。對帳切換後的寫入與物件，由維運者將連線權切回舊庫，再執行 `./cutover.sh start-old`，由腳本先重驗舊庫。兩個庫各自保留，異版 V1 依規保留現場。

實庫驗庫、啟動後健康、W 實站、Corgi SIT 及 N2N 錄影待驗。候選留在 LabMasa 供切換，本機建置暫存於交付時清除。
