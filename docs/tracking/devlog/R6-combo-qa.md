# R4、R6｜PM 合併驗證

2026-12-20 · T09、T14 · 本機合併驗證通過

- 基準及 R6 受測版本 `26fc35ebf6ab89c831a406d2a1e5242933a70625`，包含 R3、R4。R4 受測版本 `1bd12450edbc800a69f7729f53186c31d49d901d`，使用 `git archive` 私人副本。新版共同調度契約為 1.0。
- Node 22.23.2、pnpm 11.25.0、Go 1.27.4、PostgreSQL 16.11、Flyway 13.13.0。複製本機依賴及 metadata 快取，使用全新 Go 建置快取、`unset GOROOT`、離線 frozen lockfile 安裝，Go 測試重跑且記錄跳過項目。
- 初次離線安裝缺 metadata 及有效 store 路徑，複製 metadata 並明確指定私人 store 後成功。回環與 Docker 通訊使用核准的本機限定網路沙箱。

## 驗證結果

| 版本 | 命令 | 觀察 | 證據（`logs/`） |
| --- | --- | --- | --- |
| R4 | `node contracts/verify.cjs` | 通過，126 個操作、四角色及事件契約 | `r4-contracts.log` |
| R4 | `make check-generated test-collie build-collie-web` | 通過，兩套產生碼一致、`TestFreshV09`、`TestFreshWorker` 實跑通過、Collie Web 建置成功 | `r4-make.log` |
| R6 | `node contracts/verify.cjs` | 通過，126 個操作及 R6 調度契約 | `r6-contracts.log` |
| R6 | `node contracts/agents/r6-admin.verify.cjs` | 通過，8 個管理操作、結構及正反例 | `r6-admin-contracts.log` |
| R6 | `make test` | 通過，`TestManagementStartup`、`TestAgentManagementRoutes`、`TestAdminPG`、`TestManagement`、`TestServiceTokenStatus` 實跑通過。30 個 Go 套件回報 ok，舊版 Worker 348 項、CLI 60 項通過 | `r6-test.log` |
| R6 | `make e2e` | 通過，R3 建單、認領、交接，報案人越權操作 403，請求驗收至 resolved | `r6-e2e.log` |

上述必要命令結束碼均為 0。四座 Collie 新庫各自 Flyway V1 遷移驗證通過，歷史均為 `1|t|-2069304501`。R3 e2e 另建新庫並驗 V1 及 API 就緒。五座 PG 皆使用 `network none`，已停止並確認資料卷保留。外送為 0。

## 待驗範圍

- R6 的 PG 測試限管理服務與實例管理，R4 的 V09/V10 PG 案例已在指定 R4 版本複驗。其餘需獨立資料庫旗標的案例（含 `R6_POSTGRES`）保持跳過，詳測試紀錄。
- 本卡未另驗 V13 完整跨來源派工、V14 Corgi 受控實機及完整 UI 驗收。本次 e2e 入口涵蓋 R3 CLI 主流程。

## 私人證據

- 根目錄 `/private/tmp/airedale-r6-combo-qa.OnM9sSH5/`，包含 R4 封存副本、離線安裝及上述命令紀錄。`logs/pg-history.log`、`logs/retained.log` 記錄隔離庫驗證與保留狀態。
- R3 e2e 建置證據於 `/tmp/airedale-r3.tepJEnT0/`，其證據識別與操作結果見 `logs/r6-e2e.log`。
