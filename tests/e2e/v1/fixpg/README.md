# R11-01｜V17～V20 隔離 PG

從根目錄使用 Python 3、Go 1.27.4、Git、Docker 及本機模組與映像快取。沿用 [R8](../../../../contracts/agents/R8.md)、[R9](../../../../contracts/agents/R9.md) 1.0.0 與原版 Go 測試。直接選一組執行。

```sh
unset GOROOT
qa=tests/e2e/v1/fixpg/run.py
python3 "$qa" repair        # V17 TestT20 九路
python3 "$qa" git           # V18 TestGitWorker
python3 "$qa" t21           # review、delivery（含 TestT21Receipt）
python3 "$qa" verification  # V19 TestV19
python3 "$qa" cases         # V20 TestV20
python3 "$qa" invitation    # Delivery、Airedale、GitLab
python3 "$qa" composition   # builtin、revoked、external、unresolved
python3 "$qa" resume        # TestVerificationResume
```

可改用註解中的 review、delivery 或單一路徑。選 all 依序執行 12 組，首錯停止，後續未驗。每次命令建獨立明確子網，每組新建 postgres:16.11-alpine 與匿名卷，僅發布回環動態埠。flyway/flyway:13.13.0 共用 PG 網路，migrate、validate 後核對唯一成功 V1。只用合成資料，禁止拉映像及下載 Go 模組。驗證與 resolution 各自先跑 TestT21/disconnect，resolution 再套用取自 internal/verification/test-postgres.sh 的 fixture.sql。

首行為私人暫存目錄的 index.jsonl。每列記 SHA、工具與映像、組別、資源識別、階段及停止狀態。僅 stage=complete 且 stopped=true 計入本次通過。passed 計父子測試，seed 另計。跳過、缺預期通過事件或非零退出均失敗。保留 PG 容器、卷與子網，不轉交原始輸出或容器環境。強制中斷若缺列須另核對資源。

review、delivery 的 Go 測試非零退出時，索引保留原始 `exit`。可辨識的 `events` 只列 `fail`、`build-fail`、`skip`，套件事件不帶測例。測例須完整符合該組預期名稱，若同一測例先前有符合格式的定位，附上 `delivery_test.go` 與最後一個檔案範圍內的行號。行號供排查，未必是根因。無可信事件時省略 `events`，不保存 Go 輸出或錯誤訊息。若停機也失敗，`stopped=false` 表示未確認停止，須另核對容器。

從根目錄執行 `python3 -B -m unittest discover -s tests/e2e/v1/fixpg`，以合成事件驗證索引，所有外部命令均用替身，不建庫。

## 本卡乾跑索引

基準 `19c2b5060cb1532dbe0855cfb37b4e24d5726553`，Go 1.27.4 darwin/arm64。resume 通過，seed 2、passed 1、跳過 0，PG 213a417fa562 已停止，卷 ffd7ce12e5c7 保留。其餘 11 組待獨立 QA。

未接根 make e2e。此範圍只驗真 PG 與合成協作端點，未涵蓋真 Runner、實站 Git/MR、部署、Whippet、模型、來源邀驗送達與實際再分析。不得據此放行 RC。
