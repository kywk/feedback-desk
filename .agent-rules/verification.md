# 驗證

依 [U 任務卡](../docs/tracking/tasks/U.md)與[整併驗收矩陣](../docs/tracking/acceptance-u.md)選案例。每卡驗異動與相依範圍，每波另驗整合契約與主流程。精簡重複測試時記錄替代案例，保留權限、資料隔離、重試與已知缺陷的回歸。

## 本機檢查

在 `~/workspace/` 下的隔離工作樹根目錄先執行 `unset GOROOT`。暫存與快取限任務專用目錄。程式建置前用 `make bootstrap` 安裝鎖定依賴，目標見 [Makefile](../Makefile)。

| 範圍 | 操作 |
| --- | --- |
| 文件 | 核對異動連結與錨點。決策、任務或驗收矩陣變更時另跑 `python3 -B scripts/verify-u0.py`。提交前檢查 `git diff --check`。 |
| [整併契約](../contracts/unified/README.md)與用戶端 | `make test-contracts`、`make check-generated`。更新產生碼用 `make generate`。 |
| Web、CLI 與共用套件 | 按需選 `make build-airedale-web`、`make build-airedale-cli`、`make build-ui`、`make build-airedale-client`。 |
| API、管理命令與 Worker | 分別用 `make build-airedale`、`make build-airedale-admin`、`make build-airedale-worker`。服務測試用 `make test-airedale`。 |
| Receiver 與驗庫 | `make build-webhook-receiver build-dbcheck`、`make test-webhook-receiver test-dbcheck`。 |
| 跨模組與整合 | 跨模組跑 `make check-boundaries check-generated`。整合先 `make build` 再 `make verify`，後者涵蓋邊界、型別、產生碼、SDK、契約、建置及各模組測試。 |

新畫面依[介面回歸](../docs/requirements/acceptance.md#介面回歸)驗收。維護舊畫面另遵循[原有細則](../docs/history/pre-r0/ui-rules.md)，包括正式列與參考列一致、草稿隔離及共用附件互動。退役檢查涵蓋程式入口、設定、產物、CLI 和容器，歷史說明與拒絕測試分開列示。

## U9 發行驗收

- 依[建置手冊](../scripts/release/BUILD.md)與[發行清單](../deploy/v1/layout.json)核對完整 SHA、依賴、映像、契約、兩庫各自的 V1 與指紋。輸入檢查、交叉編譯及本機測試均不能代替[候選凍結與獨立重驗](../deploy/release/README.md)。
- 使用同一包、全新隔離資源與合成資料，依[單站啟停](../docs/architecture/unified.md#單站啟停)分驗直連及 DMZ。另驗備份還原、資料庫與物件一致、金鑰與授權復原、異常保留及無舊別名。啟停成功只證明該次啟停。
- E01～E12 與 V01～V28、AI01～AI12 回歸分列模擬、本機、受控實站及跳過原因。記錄候選識別、環境及去敏證據。舊版結果不能簽核新候選，缺證維持待驗。
