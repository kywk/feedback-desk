# T20 離線修復執行器

依 [R8 1.0.0](../../contracts/agents/R8.md) 每次啟一個程序。此目錄為獨立 Go 模組，未改根工作區。從本目錄執行

```sh
unset GOROOT
export GOWORK=off GOPROXY=off
TMPDIR="$(mktemp -d "$HOME/workspace/repair-runner.XXXXXXXX")" || exit 1
export TMPDIR
export GOCACHE="$TMPDIR/cache" GOMODCACHE="$TMPDIR/mod"
go build -o "$TMPDIR/repair-runner-local" .
go vet ./...
go test ./...
LIVE=1 go test -count=1 -v -run '^TestLive$'
```

最後一項需本機 Docker Unix socket、cgroup v2、seccomp 及已載入的 linux/arm64 golang:1.27.5-bookworm，指紋鎖在 sandbox.go。固定使用 /usr/local/bin/docker、/usr/bin/git。禁止拉取、遠端 daemon、主機掛載及主機降級執行。僅在可信、專用的本機執行節點啟用。監督程序需要 Docker 權限，沙箱內 UID/GID 65534 無此權限。容器共用 Docker 主機核心。

## 交接

可信啟動器以唯一參數傳入節點專用根目錄（正規絕對路徑、無符號連結、執行者持有、0700）。主機在各 attempt 下建立隨機 repair-* 暫存目錄，供 Git 與 Docker CLI 使用，結束時核對回收。容器內維持獨立 tmpfs。啟動時，stdin 寫入一筆 Request 後關閉。啟動前依 attemptId 建立以下結構，處理期間禁止其他寫入者。只交付已確認不含機密的完整原始碼快照，禁止提供工作樹或 Git 物件庫。輸入檔為 0400 一般檔，拒絕連結。

```text
<root>/<attemptId>/           0700
  commit                      git cat-file commit 的原始內容
  base/src/*.go               base 和 src 均 0500，Git 模式 100644
  patch                       git diff 格式，a/ 和 b/ 前綴
  out/                        0700 空目錄，一次性
    evidence/{diff,report}    執行器封存，目錄 0500、檔案 0400
```

監督程序以私有空 Git 索引重建樹並核對 commit、patch，僅在索引套用補丁。以停用 rename 偵測的完整差異逐檔驗權，再將驗過的位元組透過 stdin 送進全新容器。容器根唯讀，/tmp 限 384 MiB，1 CPU、768 MiB 記憶體、96 個程序。報告只留實際測試名稱和結果，拒絕 skip、缺測、無法確認的失敗及不完整輸出。

目前固定支援單一 src 套件、簡單小寫檔名、最多 128 檔、原始碼與補丁各至多 2 MiB。產品程式限函式宣告，無 import、init、套件變數或建置指令。測試由受信任基底提供，禁止變更任何 *_test.go、設定及其他檔案。unit 執行 TestRegression 以外的 Test 開頭測試，regression 執行 TestRegression，兩組均須存在。其他專案結構或檢查組合拒跑。

Collie 仍須在交易內保留次數、管理跨庫累計期限及動態授權，傳入剩餘期限，失權時送 SIGTERM 並等待回收。只採納結束碼 0 且契約及證據均通過的結果。回收包含移除本次容器及查無其完整 ID、刪除私有索引並確認消失。遇失聯、回收不明或缺證一律對帳，禁止自動重跑。啟動器保留預置輸入與封存供比對，另查原工作目錄及物件摘要。

## V17 本機合成證據

基準 916ed8e83320df4ff7aec3ba6fe3bd4ab0f73e82 加本卡未提交檔案，darwin/arm64、Go 1.27.4。TestLive 逐次建新目錄，產生合成 Git 物件位元組，不建立提交。實跑後讀回封存核對摘要並比對原檔，測試目錄於結束時回收。

| 結果 | 差異或停止方式 | 通過項 | elapsedMs | reclaimed |
| --- | --- | --- | ---: | --- |
| passed | src/filter.go 將 return 0 改為 return x | unit、regression | 10244 | true |
| failed | 同檔改為 return x*2 | unit | 9293 | true |
| timed_out | 4 秒期限 | 無 | 4180 | true |
| cancelled | SIGTERM | 無 | 4242 | true |

通過案例的 diff 與 report 依序為

```text
sha256:269f7af56d14975b8ea09654170f90c5cbe0b165d888d64863d7d3fbd4437b7d
sha256:0fd6e86b6e8916aab57fa7210291b337d1ce98c6fac7e2e25b21635d2aeab07d
```
