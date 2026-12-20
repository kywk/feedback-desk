# Airedale

> **V1.0 重構入口**　[規格與架構](docs/README.md) · [目前交接](docs/tracking/handoff/current.md)。[建置說明](docs/architecture/monorepo.md)。

## V1.0 本機開發

從新工作樹使用 Node 22.23.x、pnpm 11.25.0、Go 1.27.4 與 Make。Airedale 管理報案與驗收，Collie 支援接單、分析、隔離修復和部署驗證。兩站可各自啟動，也可使用 DMZ 與整合環境。

```sh
make bootstrap
make build
node apps/airedale-cli/dist/index.js --help
node apps/collie-cli/dist/index.js --help
```

單站使用 `make build-airedale-web` 或 `make build-collie-web`，各自輸出到專案內的 dist。修改契約後執行 `make generate` 並核對差異，以 `make check-generated` 判定過期。整合使用 `make verify`。

### V1.0 驗收狀態

R2～R11 已整合至 `main`，V1.0 暫緩發行簽核。請先讀[候選版決議](docs/tracking/release/RC.md)與[同版驗收入口](docs/testing/README.md)。隔離驗收只使用合成資料與新卷。

### R3 隔離驗收

請先備妥[驗收映像與工具](deploy/acceptance/airedale/README.md)。在儲存庫根目錄執行 `python3 -I deploy/acceptance/airedale/run.py`，會建立全新 PostgreSQL、MinIO 與 Airedale，檢查附件、留言及權限，結束後停止容器並保留卷。另執行 [`make e2e`](tests/e2e/README.md) 驗證 CLI、拒權、交接與驗收。兩個入口皆只使用合成資料，依 [Q67 帳號維運契約](docs/deployment/accounts.md) 使用 SCRAM 及獨立維運登入驗證 bootstrap 授權。

### R2 本機驗證

初次安裝先讀[三庫隔離部署](deploy/r2/README.md)，以全新專案執行 `make db-init R2_PROJECT=local-v1`。僅驗 Collie 可加 `SERVICE=collie`。同一工作樹、專案名及私有狀態用於同版復工。缺少歷史、版本不符或權限異常時保留現場，不可重製指紋來略過檢查。

管理員初始化請依[帳號維運](docs/deployment/accounts.md)執行。只有[憑證程序](services/collie/internal/secrets/README.md)可以使用獨立的 collie_vault 帳號。將建置後的 Collie 靜態網站與 /api/v1 放在同源 HTTPS 入口。開發環境的 /preview.html 僅供檢查 R1 合成範例。完整測試範圍見 [R2 紀錄](docs/tracking/devlog/R2.md)。

## 隔離部署與維運

僅支援全新安裝與同版復工。請先確認 `python3` 與 `openssl` 指向相容版本。隔離驗收使用 Python 3.13.15 與 OpenSSL 4.1.1，macOS 內建 LibreSSL 可能缺少憑證驗證參數。再核對 [V1 映像與網路](deploy/v1/README.md)、[離線快取](scripts/release/cache-pnpm.md)及[發行建置](scripts/release/BUILD.md)。目前發行包鎖定 Linux arm64。從已提交的版本建立發行包，再選一種組合。每次 `make up-*` 都會建立獨立環境。

```sh
scripts/release/build.sh "$(git rev-parse HEAD)"
make up-all
```

| 使用情境 | 入口 |
| --- | --- |
| 報案站 | `make up-airedale` |
| 接單站 | `make up-collie` |
| 分區取件 | `make up-dmz`，另見[合成路由驗收](scripts/release/dmz.md) |
| 整合環境 | `make up-all` |

請記下 run ID。依[本機編排](scripts/release/LOCAL.md)使用 `scripts/release/local.sh stop <runId>` 停機留卷，或 `scripts/release/local.sh up <runId>` 同版復工。基礎探針通過後仍要核對 pending。僅在具備授權與設定時啟動來源、Worker 及外部任務。驗庫或憑證檢查失敗時保留現場，禁止清卷重建或沿用舊版庫。

- 首位管理員、救援與備份還原由[受控維運入口](docs/deployment/operations.md)執行。不得將密碼、工作階段或私有狀態寫進提交與報告。
- 以 `make doctor RUN_ID=<runId>` 取得唯讀診斷，檢查[工作區與佇列健康](docs/deployment/observability.md)、[保存期限、案件保留及清理預覽](docs/deployment/retention.md)。定期清理預設關閉。復原請依[備份與對帳程序](docs/deployment/recovery.md)操作，確認未結工作後僅放行一個環境。
- 驗收結果及待驗環境見[各批追蹤](docs/tracking/roadmap.md)。舊部署指令僅供[歷史追溯](docs/history/README.md)。

## 專案來源

Airedale 獨立維護，參考 [Feedback Desk](https://github.com/aixwangtw/feedback-desk) 的安全、權限與資料完整性修正時，逐項確認對現行介面與唯一初始 SQL 的影響。

## 授權

[MIT](LICENSE) © 2026 Alex Wang
