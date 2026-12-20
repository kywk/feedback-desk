# R6 T14 V13 代管入口

基準 `53c92e2f08a923f97dbd6b6134208e8b62d2de5b`，採 [agents 1.0](../../../../../contracts/agents/README.md)。獨立模組 [agent-runtime](../../../../../runtimes/agent-runtime) 只做同步 HTTP 模型迴圈。Collie 保有授權、交易及收據。沒有預設端點、環境金鑰或本機命令執行器。

## R7 工作程序

下列程式在 Collie 內使用。store 使用 collie_app 連線池及正式 Authority，scope 來自已驗身分。R7 持續續租工作並負責補件、採用前重驗及工單寫回。

```go
task, err := store.Dispatch(ctx, scope, request, route, retry)
if err != nil { return agent.Task{}, err }
worker, err := openai.New(store, scope, task, loader, runner, journal)
if err != nil { return agent.Task{}, err }
return worker.Execute(ctx)
```

- route.Source 為 managed，Protocol 為 chat_completions 或 responses。Dispatch 前先核對能力與設定。每個新許可只呼叫一次 Execute。它已套用終態，可能同時傳回有效 Task 和執行錯誤。只採用成功提交的 completed。直接用 agent.Executor 時，Send 已處理 started、心跳、usage 及 tool，呼叫端仍要用 Store.Apply 提交非空回傳事件，含失敗與失聯。不得因錯誤自動重送。
- Loader.Resolve 依 scope、Route.Provider、ProviderVersion、Target 與 Instruction 取得核准組態及當版指引。指引須包含該角色的 result.schema.json 欄位要求。Knowledge 逐筆解析當版 Knowledge 清單。需要 image 時實作 ImageLoader，僅回傳已驗權、去敏、限制大小的證據圖片。每輪送出前 Store.Apply 重驗，Authority 必須涵蓋所有外送資料、憑證、工作與工單版本關聯、核准及實際能力。禁止將 Task 或 Grant 當模型輸入。
- rt.Config 的 BaseURL 包含版本路徑，使用核准 HTTPS，HTTP 僅允許回環 IP。Key 透過憑證參照取值。MaxTurns、MaxOutput 為正，Bound 對完整序列化請求提供保守輸入 token 上界，含圖像、工具、格式及模型額外消耗。無法估算應回錯。InputPrice、OutputPrice 以每 token 的幣別億分之一計，零代表免費。價格與上限由受信設定提供。每輪都按跨嘗試餘額限縮，超額或缺用量即停止。雙協定使用 store=false，無串流或背景執行。
- Runner.Run 只在 tool 許可提交且仍為 running 後呼叫。以 Attempt 和 OperationKey 去重，核對 Repository、Command、ArgumentsDigest。command 僅接受完整核准字串，其他工具可附字串 payload。Runner 負責隔離、路徑與內容驗證，禁止把 payload 當指令。完成回收後才回傳核准外送的證據參照。結果不明回錯。RecoverTool 使用原許可事件查詢 pending 操作，僅呼叫 Lookup，已 recorded 不重做。
- journal 為 openai.Journal 指向的專用持久目錄，需支援硬連結，限受信工作程序存取。用加密卷、限制權限與保留期，原始模型回應視為敏感資料。Authority.Verify 呼叫 journal.Verify(task,event)，依 Previous 用 journal.Read 讀回原始 Raw 及 Usage 並核對來源、用量及證據。雜湊供內容比對，信任根是受保護的工作程序及目錄。驗證失敗不得採用或自動重派。

## 停止與查回

取消呼叫 worker.Cancel(ctx, task.Handle())，成功後以 Store.Apply 提交回傳的 cancelled。Cancel 先寫取消意圖，再中斷同一執行器。尚未開始或已有同步終態時可確認停止及回收。HTTP 中斷、缺收據或 Runner 結果不明時保留 cancelling 或 reconciling，須另由受信對帳查證。同步協定沒有通用遠端查詢與回收證明，禁止推測成功、補送或切換來源。

工作程序失聯或取消未完成時，使用相同 scope 及持久目錄。不得把正常執行中的工作當失聯處理。

```go
snapshot, err := store.Recover(ctx, scope, taskID)
if err != nil { return agent.Task{}, err }
worker, err := openai.New(store, scope, snapshot, nil, nil, journal)
if err != nil { return agent.Task{}, err }
return worker.Reconcile(ctx)
```

終態證據先落盤再提交，查回依原 Task、Attempt、Lease、提供者版本及模型核對。過期或失聯先進 reconciling，再送 found_completed 或 found_failed。取消中只驗停止回收，不採用晚到結果。缺終態時保留現場。不得對 Recover 快照執行 Send。

## 本機複驗

```sh
unset GOROOT
export GOWORK=off GOPROXY=off
node contracts/agents/verify-r6.cjs
(cd runtimes/agent-runtime && go test -count=1 ./...)
(cd services/collie && R6_POSTGRES=1 go test -count=1 -v ./internal/integration/openai)
```

Go 1.27.4。TestHosted 使用 httptest、合成 PM 任務與替身 Runner，各案例用本機 postgres:16.11-alpine 新建 tmpfs 容器直接套 V1，結束回收。雙協定軌跡皆為 started → usage 4/6 → tool read → usage 8/12 → 另程序查回 → found_completed，數字為累計 token／成本。另驗越權、失聯、取消、預算、過期結果與工具對帳。子程序測試由父案例啟動。未涵蓋正式模型、隔離 Runner 實機、Flyway 安裝、四角色跨來源及 R7 工作流程。
