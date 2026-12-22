# R13-10b｜工單側本機驗證

從隔離工作樹根目錄執行。第四波 QA 請使用乾淨整合版，記錄完整 SHA、輸出及退出碼。需要本機 ARM64 Docker Unix socket、已下載的 postgres:16.11-bookworm、Python 3、Go 1.27.5 與 10b/mod 離線快取。10b 目錄及快取已備，勿與其他執行共用。若重建快取，先核實實體路徑，僅在 10b/mod 不存在時從同批 tools/mod 複製。

```sh
unset GOROOT
base="$HOME/workspace/tests/airedale/r13/10b"
test "$(realpath "$base")" = "$base" || exit 1
export TMPDIR="$base" GOENV=off GOTOOLCHAIN=local
test "$(go env GOVERSION)" = go1.27.5 || exit 1
sh tests/e2e/v1/r13/lifecycle/run.sh
```

## AI11 同單路徑

- TestReport 以原報案人身分經內建來源 HTTP 建案並重播。TestAsk 子程序透過 queue 和分析引擎處理 i1，受控 PM 送出後模擬逾時，查回成果並確認公開追問與收據。原報案人補件，同鍵重播只進到 i2，舊 ETag 換鍵遭拒。
- TestRD 在同庫讀取目前版本，重新排程 PM 與 RD。TestReview/disconnect 必須找到同張工單、i2、暫停待核准的 run 與已完成的 RD 任務。輸出這四個合成識別碼。
- 測試替身負責模型、對話決策及 RD 決策。核准接點直接植入評估、方案、證據、兩個合成目標及核准紀錄，切換修復路由與階段。未驗正式模型產生方案、人工核准 API 或實際修改 Git。修復、審查與交付使用應用層 Store 和模擬沙箱、Git 端。第一筆 MR 受理後斷線，再處理同一工作，核對查回一次、每目標各建立一次、審查採用一次。
- TestWriteback 沿用該方案和原報案人，使用記憶體部署清單與合成人工證據，經 HTTP 驗證、邀請、內建原單回寫及驗收。重複派送遭拒，邀請留言一筆。驗收重播後再查 PG，要求唯一工單 i2 已關閉、一次補件、一次審查、兩個完成的 MR 目標、兩筆通過驗證和一次驗收。重播涵蓋各操作，未模擬整個服務重啟。

## 獨立控制案例

TestHosted 的 chat_completions 與 responses 各跑本機 HTTP 工具迴圈。TestPostgres 的 complete 與 bridge_complete 分別走 MCP、Bridge 協定領件提交與重複提交拒絕，未起常駐 Bridge 程序。上述四例各用新資料庫。TestFormal 的 bearer 與 api_key 使用通用 A2A 模擬傳輸，驗簽、重送及竄改。這六例均未接到上述工單。真 Corgi Gateway 由 R13-10 另驗，實站及跨庫完整驗收仍待 QA。

## 隔離及故障處理

overlay.py 僅改寫同版 Go 測試，將既有 Docker 建庫輔助函式換成隔離 PG 連線。若上游測試變更，檢查產生的 Go 檔及拼接位置。直接套用 Collie V1 與簡化歷史表，未驗 Flyway。容器斷網、不發布埠，測試與 PG 只用兩個經核對的 bind。缺指定 PASS、跳過、錯誤或逾時均失敗。

成功後移除本次容器、編譯目錄及 PG 資料。失敗保留現場及輸出列出的路徑，容器停止後查看該次 pg 目錄下 tmp，勿外傳原始日誌。確認不再需要後按輸出的容器 ID 移除該停止容器，核對已解除掛載，再清理該次 build 和 pg 目錄。重跑一律新建目錄。
