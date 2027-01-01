# 驗證

依 [S 系列任務與驗收](../docs/tracking/tasks/ai-sdlc.md)、[U 任務卡](../docs/tracking/tasks/U.md)與[整併驗收矩陣](../docs/tracking/acceptance-u.md)選案例。每卡驗異動與相依範圍，每波另驗整合契約與主流程。精簡重複測試時記錄替代案例，保留權限、資料隔離、重試與已知缺陷的回歸。

## 測試環境與清理

本機 PostgreSQL 版本與設定相容時，優先共用實例，為任務建立專用資料庫。需要異動叢集角色、撤銷其他庫的公開連線權、驗證跨庫隔離或重啟資料庫時，使用臨時隔離實例。主庫 API 套件共用一個臨時實例，逐案建立空庫。不得在共用實例變更叢集權限或停止服務。

完成後將結果與必要重現步驟記入開發紀錄。確認歸屬及無其他使用者後，移除本次專用庫、臨時實例、掛載資料、產物和一般日誌。保留共用實例和他人資料。僅在確有重要資產需保留時，於最小目錄建立 `Keep.md`，列明建立時間、本次測試、保留理由、值得查看的檔案和明確清除條件。遇到版本、指紋或權限異常時先依專案規則停止並保全現場，排除原因後重新評估。

## 本機檢查

在 `~/workspace/` 下的隔離工作樹根目錄先執行 `unset GOROOT`。暫存與快取限任務專用目錄。程式建置前用 `make bootstrap` 安裝鎖定依賴，目標見 [Makefile](../Makefile)。

| 範圍 | 操作 |
| --- | --- |
| 文件 | 核對異動連結與錨點。決策、任務或驗收矩陣變更時依系列另跑 `python3 -B scripts/verify-u0.py`、`python3 -B scripts/verify-s0.py`。提交前檢查 `git diff --check`。 |
| [整併契約](../contracts/unified/README.md)與用戶端 | `make test-contracts`、`make check-generated`。更新產生碼用 `make generate`。 |
| Web、CLI 與共用套件 | 按需選 `make build-airedale-web`、`make build-airedale-cli`、`make build-ui`、`make build-airedale-client`。 |
| API、管理命令與 Worker | 分別用 `make build-airedale`、`make build-airedale-admin`、`make build-airedale-worker`。服務測試用 `make test-airedale`。 |
| Receiver 與驗庫 | `make build-webhook-receiver build-dbcheck`、`make test-webhook-receiver test-dbcheck`。 |
| 跨模組與整合 | 跨模組跑 `make check-boundaries check-generated`。整合先 `make build` 再 `make verify`，兩者不可同時執行。 |
| 主庫 API | 在 `services/airedale` 執行 `sh internal/api/test.sh`。每組測試各用一座空庫，略過視為失敗。可指定測試名，新增實庫測試須登記於此腳本。改清單 SQL 前後都要跑 `TestTicketListPostgres` 與 `bench`，後者量測 5,000 張工單。`make verify` 不含這項。 |
| 瀏覽器 | 依[瀏覽器回歸](../tests/e2e/README.md)執行。`make verify` 不含這項，前端變更須另跑。 |

各 `make` 目標可平行執行，`build` 與 `verify` 除外。新畫面依[介面回歸](../docs/requirements/acceptance.md#介面回歸)驗收。

## 相容性與升版

[ADR 0030](../docs/adr/0030-duke-contract.md) 的核准範圍另須驗證新舊組合拒絕混用。主庫在 services/airedale 執行 `sh db/test.sh verify`，核對 V1 到 V2 及備份還原。Receiver 仍為 V1。修改公開介面時驗證現有用戶端與既有資料仍可用。兩庫 V1 的固定雜湊由 `node --test scripts/build/flyway-baseline.test.mjs` 檢查，納入 `make verify`。不得為通過檢查更新基準。結構異動只新增版本，依 [ADR 0029](../docs/adr/0029-migration-baseline.md) 驗空庫、前版帶資料升級、同版重啟、非法歷史拒絕及復原。

## 發行驗收

- 依[建置手冊](../scripts/release/BUILD.md)與[發行清單](../deploy/v1/layout.json)核對完整 SHA、依賴、映像、契約、主庫 V1、V2 與 Receiver V1 及各版指紋。輸入檢查、交叉編譯及本機測試均不能代替[候選凍結與獨立重驗](../deploy/release/README.md)。
- 使用同一包、全新隔離資源與合成資料，依[單站啟停](../docs/architecture/unified.md#單站啟停)分驗直連及 DMZ。另驗備份還原、資料庫與物件一致、金鑰與授權復原、異常保留及無舊別名。啟停成功只證明該次啟停。
- S 系列 D01～D13、U 系列 E01～E12 與歷史回歸 V01～V28、AI01～AI12 回歸分列模擬、本機、受控實站及跳過原因。記錄候選識別、環境及去敏證據。舊版結果不能簽核新候選，缺證維持待驗。
