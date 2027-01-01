# Duke v2 獨立 QA

2027-01-01（台北）。`duke/qa` 的 `d007037aaab9ebd3b052b33627a17efb5c9ebf0c` 通過本機整合與發行合成自測。[ADR 0030](../../adr/0030-duke-contract.md)

macOS 27.3 arm64，Node 26.15.1、pnpm 12.31.0、Go 1.27.5、Python 3.13.15。核對實體路徑後，在 `~/workspace/tests/airedale/duke-v2/qa` 建立同一 SHA 的隔離副本與 `tmp`，由本次暫用腳本設定工具版本、TMPDIR、Go 與 pnpm 快取。建置產物、快取、暫存與日誌均在 QA 目錄內。以下命令依表列順序各執行一次，退出碼均為 0。

## 本機整合

| 命令 | 結果 |
| --- | --- |
| `make bootstrap` | 鎖版 Node、pnpm 檢查及 JS、Go 依賴準備通過。 |
| `make build` | 四個 JS 工作區套件與七個 Go 執行檔建置通過。 |
| `make verify` | 邊界、型別、產生碼、SDK、契約、兩庫 Flyway V1 定版與 Go 套件測試通過。建置測試 9 項、Web 293 項與 CLI 6 項全數通過。契約含 230 項 `local`、58 項 `planned` HTTP 操作，另有 1 項本機 Webhook。 |

## 發行合成自測

| 命令 | 結果 |
| --- | --- |
| `python3 -IB deploy/release/test_rc.py $(git rev-parse HEAD)` | 40 項檢查通過，含 Linux arm64 合成產物的凍結、獨立重驗、拒絕 v1 契約版本與偵測竄改。 |
| `python3 -B deploy/v1/test_render_scope.py` | 9 項通過，含設定範圍與舊版執行狀態拒絕。 |
| `python3 -B scripts/release/test_build_inputs.py` | 8 項通過，含建置輸入、封裝白名單與契約版本核對。 |

## 待驗與清理

實際候選包重驗、實庫新裝與復工、新舊部署組合拒絕混用、還原與實站驗收待驗。

已移除 QA 隔離副本、產物、快取、暫存與一般日誌，確認 `qa` 目錄已清除、共用工具目錄由主代理於合併後清除，原工作樹無新增測試產物。
