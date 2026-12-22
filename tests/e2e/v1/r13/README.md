# R13-10 跨庫測試前置框架

從 Airedale 隔離工作樹根目錄執行。需要 Python 3.9+、Go 1.27.5、Unix flock、可用的本機 Docker Unix socket，以及預先備好的 postgres:17-alpine、redis:7-alpine、flyway/flyway:13.13.0。先確認 ~/workspace/tests/airedale/r13/10 已建立且實體路徑一致。

```sh
unset GOROOT
source ~/workspace/tests/airedale/r13/env 10
python3 -B tests/e2e/v1/r13/smoke.py
```

只從 ~/workspace/corgi 匯出 5fd9834fd63ffe2bcfe45e7a7b9da382954687a1 的追蹤檔。以本機 ~/go/pkg/mod/cache/download 當唯讀 file proxy，依 go.sum 驗證，缺件即停止。每輪使用新的 smoke-* 目錄、Go 快取、隨機回環埠及 PG、Redis bind。Flyway 在 PG 網路命名空間執行 migrate、validate，從範本複製空庫。只編譯隔離副本的 Gateway 測試執行檔，主測試只選 TestR13。

## 斷點與判讀

1. 依該版 Gateway E2E 裝配真實 HTTP handler、Redis hub 和雙人發布的 outbound Worker。以測試用本機物件儲存執行。透過 Corgi 的 restartFixture.loseReply 在另一程序受理合成 data Part 後、回應前中止該程序。存活端以 mm-1 查回，核對受理 ID 和 WebSocket 領件的 task、attempt。
2. 合成 Worker 以獨立程序回傳 attempt ID。取消 HTTP 200 在傳輸層丟棄，SDK 必須收到錯誤。重新查件確認取消終態後，程序仍能回應，第二個檔案描述符仍取不到槽位。
3. 測試端送 SIGTERM 並 wait 核對退出原因。此時槽位仍被占用。釋放後須能重新取得鎖。另在 Gateway 測試庫查證只有一筆任務及一次已結束且符合節點的嘗試。

這三個觀測點可供 AI03、AI08、AI11 續接。槽位是合成 Worker 本機鎖。Gateway 主動停止上游、正式回收證明、成果驗簽與採用前故障、Collie 重啟後的實際送件次數和工單副作用均待第三波整合版驗收。不可據此簽核 AI01～AI11。

## 證據與清理

成功時保留同名 JSON，包含兩庫版本、框架摘要、合成識別碼、任務與嘗試數及 UTC 觀測時間。每次重跑比較狀態與筆數，識別碼應不同。正常離開會停止本輪容器並清除成功輪的工作目錄。失敗時保留現場，勿分享資料目錄或原始錯誤輸出。

診斷結束後先檢查該輪是否仍有容器及掛載。將下方參數換成啟動時印出的單一失敗目錄名稱。清理入口只接受有對應 FAILED 標記且未偵測到容器或掛載的目錄。強制斷電等未留下標記的情況須人工核對，勿批次清除。

```sh
python3 -B tests/e2e/v1/r13/smoke.py --cleanup smoke-xxxxxxxx
```
