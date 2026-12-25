# R13-10 跨庫測試

從 Airedale 隔離工作樹根目錄執行。需要 Python 3.9+、Go 1.27.5、Unix flock、可用的本機 Docker Unix socket，以及預先備好的 postgres:17-alpine、redis:7-alpine、flyway/flyway:13.13.0。先確認 ~/workspace/tests/airedale/r13/10 已建立且實體路徑一致。

```sh
unset GOROOT
base="$HOME/workspace/tests/airedale/r13/10"
test "$(realpath "$base")" = "$base" || exit 1
export TMPDIR="$base" GOENV=off GOTOOLCHAIN=local
test "$(go env GOVERSION)" = go1.27.5 || exit 1
python3 -B tests/e2e/v1/r13/smoke.py --collie
python3 -B tests/e2e/v1/r13/smoke.py
```

只從 ~/workspace/corgi 匯出 `df0f16328cf4b87452bf1d6907dce1f186fe3e79` 的追蹤檔，管理請求依該版 `contracts/openapi-v1.json`。以本機 ~/go/pkg/mod/cache/download 當唯讀 file proxy，依 go.sum 驗證，缺件即停止。每輪使用新的 smoke-* 目錄、Go 快取、隨機回環埠及 PG、Redis bind。Flyway 在 PG 網路命名空間執行 migrate、validate，從範本複製空庫。只編譯隔離副本的 Gateway 測試執行檔，主測試只選 TestR13。

兩種模式都讀取 Agent 詳情，以 `publishableRevision` 送審並檢查 `requestedAt`。第二位管理員核准後，核對 `published` 和 `publicationRevision`，沒有新候選版本就不送審。SDK 基線另在首次送審前修改草稿，確認舊版送審回 409，重讀後才送新版。

同一時間僅啟動一輪。Collie 模式從 HEAD 匯出程式，先確認候選變更已包含在該提交。以 AIREDALE_V1_GO_MODCACHE 指定含 Rudy v0.2.0 與官方 SDK v0.1.0 的離線快取，預設使用 r13/tools/mod。另見[工單生命週期與六項協定控制案例](lifecycle/README.md)。

## Collie adapter 跨庫開發驗證

加上 `--collie` 時從當前 HEAD 匯出 Collie、契約及本機模組，將 adapter/main.go 複製到隔離副本內編譯，沿用 services/collie/go.mod 固定的 SDK。Collie 的 file proxy 讀取同批已備 tools/mod/cache/download。測試程序透過 stdin 傳遞短效合成設定，每次呼叫使用新程序與同一私有日誌。以正式入口執行，核對同次 Get 的 Rudy 證據格式。報告應有 adapter=collie、dispatch=rudy、airedale 與 airedaleTree，並記錄 Corgi 提交和驗收程式摘要。

1. Gateway 開放合成 Client 建立子案，在雙人發布前加入合成業務 Schema。Collie Open 綁定子案，Catalog 探索繼承目標，Bind、Send 使用 PM 契約範例。Gateway 受理首件後截斷回應。新程序重送須被本機日誌拒絕，Restore、Lookup 按 messageId 取回的任務和 context 必須吻合 Worker 領件。
2. Collie Cancel 後分階段 Lookup，只有 Worker 退出且槽位釋放後才能 Authenticate 停止與釋放證明。ResolveStop 使用獨立 WebSocket 領件、節點與本地派工時間。子任務數取自隔離 Gateway 的測試查詢。合成程序只有管線回音，外部工具副作用預設為零。
3. 第二件使用新的 attempt。Worker 完成後，Collie 查件並驗證收據。測試程序在 Authenticate 成功、交付採用前以 73 退出。新程序以相同操作鍵重送須回衝突，另以合成 WriterEpoch 變更測試 Check 拒絕舊寫入者。恢復程序只查件及重新驗證。兩件工作合計 httpSends 必須為 2，包含可能被 Gateway 去重的 HTTP 呼叫。
4. 驗證範圍止於實際 Go adapter。角色核准、授權版本、對帳參照使用測試設定。正式 Store.Apply、工單接手、單次採用與正式副作用對帳留待第三波整合 QA。

## 獨立 Gateway 與 SDK 基線

省略 --collie 時只跑以下 SDK 基線，不可作為 Collie 交界證據。

1. 依該版 Gateway E2E 裝配真實 HTTP handler、Redis hub 和雙人發布的 outbound Worker。以測試用本機物件儲存執行。透過 Corgi 的 restartFixture.loseReply 在另一程序受理合成 data Part 後、回應前中止該程序。存活端以 mm-1 查回，核對受理 ID 和 WebSocket 領件的 task、attempt。
2. 合成 Worker 以獨立程序回傳 attempt ID。取消 HTTP 200 在傳輸層丟棄，SDK 必須收到錯誤。重新查件確認取消終態後，程序仍能回應，第二個檔案描述符仍取不到槽位。
3. Worker 收到 Gateway 的 cancel 通知並比對專案、任務與嘗試後，傳送 SIGTERM 並 wait 核對退出原因。確認槽位仍被占用才送出第一筆 execution.stop。釋放並重新取得槽位後，補送含釋放時間的 execution.stop。兩次均須收到 ACK。
4. 在待停止、已退出、已釋放三階段，以 GetTask 與 GetTaskByMessageID 核對相同任務、嘗試、節點及各階段時間。SDK ConfirmedStop 須依序為 false、false、true。此時隔離庫須只有一筆任務及一次已結束的嘗試。
5. 同一 Worker 再領取 success-1，回傳單一結構化成果。保留 SDK 查件回應中的 data 原始位元組，以 Gateway JWKS 和 VerifyReceipt 驗證收據，核對任務、嘗試和節點。另驗證只改空白、改成果值、錯置任務 ID 均拒收。

以上為未加 --collie 的 SDK 對照案例。槽位是合成 Worker 本機鎖。Collie 的停止判定與重啟送件次數見上方 adapter 案例。工單副作用由另一套測試核對。不可據此簽核 AI01～AI11。

## 證據與清理

成功時保留同名 JSON，包含兩庫版本、框架摘要、合成識別碼、任務與嘗試數及 UTC 觀測時間。每次重跑比較狀態與筆數，識別碼應不同。正常離開會停止本輪容器並清除成功輪的工作目錄。失敗時保留現場，勿分享資料目錄或原始錯誤輸出。

診斷結束後先檢查該輪是否仍有容器及掛載。將下方參數換成啟動時印出的單一失敗目錄名稱。清理入口只接受有對應 FAILED 標記且未偵測到容器或掛載的目錄。強制斷電等未留下標記的情況須人工核對，勿批次清除。

```sh
python3 -B tests/e2e/v1/r13/smoke.py --cleanup smoke-xxxxxxxx
```
