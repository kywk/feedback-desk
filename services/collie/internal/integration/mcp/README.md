# R6 T15 → R7 外部任務接線

基準 `101f03dc94900cd5bb9d92fa1144e1caeaa71a01`。沿用 [T14](../../../../../contracts/agents/README.md) 及 Collie V1。外部實例只主動連入。每個 Server 綁定一個伺服器端核准的工作區及服務帳號，不接受用戶端指定 scope。

## 交付流程

1. 管理員完成來源、工作區及角色驗權，登記 external 提供者、具 invoke 的連線授權、角色路由與 agent_instances。connections.kind 與 Route.Protocol 同為 mcp 或 bridge。建立無憑證實例後由受保護的管理端呼叫 Server.Issue，將十分鐘有效的配對碼私下交給操作員。禁止記錄請求與回應本文。每個實例限初次配對，重設請另建實例。
2. 以 collie_app 頂層連線池建立 agent.Store。用 NewAuthority(check, authenticate) 的同一份政策做 Plan、Dispatch、HTTP 及受信 worker。check 每次查核呼叫者、來源 ACL、工作租約持有人、授權版本、目的地、證據與外送範圍。僅管理端開 Revoke，服務程序開 Recovery。HTTP 路徑另在交易內比對實例憑證，強制關閉兩項特權。此同步外部路徑只適用不另計費的工作，沿用既有累計用量。
3. R7 持續續租 work_items。先在 platform.WithScope 內 Plan，再呼叫 Store.Dispatch。交易成功後由客戶端領取，禁止額外 Send。Server{Store, Scope, Run} 掛在受保護的 TLS 入口，僅信任非瀏覽器客戶端。配對後使用 Authorization Bearer。互動端向 /mcp POST JSON-RPC initialize、notifications/initialized、tools/list、tools/call。採無狀態 Streamable HTTP JSON 回應，GET 回 405。Bridge 使用 /bridge 的相同 tools/call 封裝。
4. task_pair → task_list → task_claim → task_heartbeat → task_submit。每次寫入使用獨立穩定 operationKey。首次領件才交付 Assignment。30 秒心跳，90 秒租約受 deadline 限制。拒絕或 stop 即停，失聯最遲在上次租約到期停止。task_submit 的 validating 收據供 R7 查回，僅採用重驗後的 completed。
5. task_tool_call 的 arguments 須含 repository，命令另帶 command。check 透過 Arguments(ctx) 檢查完整參數、工作目錄與逐庫核准。Run 在交易後呼叫隔離 Runner，執行端須限制路徑、遵守 context、監看撤權。相同操作只查回 recorded 證據，pending 交對帳。未注入 Run 即拒絕。
6. 定期 Sweep 將失聯任務轉入 reconciling。管理員用 Store.RevokeInstance 原子撤權並記錄 cancelling。Bridge 只可向 /bridge/report 投遞原嘗試的停止與回收參照，存為 external.cleanup 待驗收據。撤權後此入口也不回傳任務資訊。受信程序呼叫 Server.Reconcile，lookup 用原 Handle 取得查證結果，authenticate 在交易內從可信證據驗原始位元組、來源、用量、操作鍵及停止回收。取消使用獨立操作鍵。查證通過且嘗試、實例、租約、停止及回收參照相符時，同一交易將 external.cleanup 記為 recorded 並保留查證參照。對已取消或失敗的 Bridge 任務再呼叫 Reconcile，可依已提交證明補登舊收據。終態後的回報不再新增待驗收據。未驗證前維持原狀，禁止重派或切換來源。正式查證器、隔離環境證明與工單採用由 R7 接入。

## 啟動與驗證

根目錄 unset GOROOT。獨立 API 只聽回環 8087，限定事先批准的單一內建來源任務，check 的 Revision 為 pinned-v1，不開工具及自動結案。設定 COLLIE_DSN、COLLIE_ORG、COLLIE_WORKSPACE、COLLIE_SERVICE_USER、COLLIE_BINDING、COLLIE_DEFINITION、COLLIE_INSTANCE、COLLIE_WORKER、COLLIE_TASK 後執行 `go run ./services/collie/cmd/collie-bridge-api`。正式多任務服務請直接嵌入 Server。

在 runtimes/agent-bridge 執行以下命令。使用私人目錄，配對碼從標準輸入讀入。每份憑證只啟動一個程序。

```sh
export GOWORK=off
go run . -pair -endpoint "$BRIDGE_ENDPOINT" -credential "$PRIVATE_FILE"
go run . -endpoint "$BRIDGE_ENDPOINT" -credential "$PRIVATE_FILE" -runner "$ISOLATED_RUNNER"
```

端點路徑為 /bridge，僅回環 IP 可用 HTTP。Unix Runner 必須為受信絕對路徑，以 stdin 接收 input、tools、instructionId、deadline，stdout 只輸出 result JSON。程序群組停止不提供沙箱，Runner 必須隔離檔案、憑證、網路與子程序。提交不明時禁止重送。重連先補送 .pending，保留 .pending.&lt;releaseRef&gt; 本機退出紀錄供查證。主機故障或強制終止無證據時留待人工對帳。

```sh
unset GOROOT
node contracts/agents/verify-r6.cjs
R6_POSTGRES=1 go test -count=1 ./services/collie/internal/integration/mcp ./services/collie/cmd/collie-bridge-api
(cd runtimes/agent-bridge && GOWORK=off go test -count=1 .)
```

實庫測試只用本機 postgres:16.11-alpine 新 tmpfs 容器、合成 PM 工作、直接套用 V1 與空歷史表。process 執行獨立 Bridge 配對、領件及提交。complete 驗 MCP 工具與成果，revoke、expired、lost 驗拒收及查回。政策、Runner 與受信證據用合成替身。未驗 Flyway、外部實機、正式 R7 或完整跨來源 V13。

## R13 合成試跑

collie-management 依[私有工作區領件入口](../../agentadmin/README.md#私有工作區領件入口)裝配 TrialsOnly 並只執行 SweepTrials。其他支援試跑的工作區入口可掛載 `server.WithTrials(integration, check)`，沿用 /mcp 或 /bridge 的 JSON-RPC。integration 由 agentadmin.Load 載入[試跑核准設定](../../agentadmin/README.md#MCP-與-Bridge-合成試跑)。Store.Auth 使用 NewAuthority。check 是受信的 authority.Check，須逐次核對服務帳號、來源、實例憑證、資料層級與外送範圍，回傳當版 Revision。缺少核准即拒絕。原 Server.ServeHTTP 與限定單一正式工單的 collie-bridge-api 維持原有範圍。

- 配對實例主動 task_list、task_claim、task_heartbeat、task_submit。租約 90 秒，總期限取政策分鐘數與 5 分鐘的較短者。定期執行 Server.Sweep。撤權或租約逾期後拒絕舊提交，掃描轉入 reconciling，保留給受信程序核對，禁止重派。
- 只交付合成輸入、指引識別與空工具清單。task_tool_call 一律拒絕。Runner 仍須隔離檔案、網路與憑證。提交須符合角色與版本，沒有可引用的真實證據。Reviewer 僅可用 synthetic-diff，RD 限 synthetic-counter，QA 無執行證據不能宣告通過。
- 同一交易驗收據和操作鍵後才記錄待人工確認的輸出。未提供可信計量時保留 trial=true 的兩筆未知用量。試跑不建立正式工作流程，不採用至原單。

從儲存庫根目錄以 `R6_POSTGRES=1 go test -count=1 ./services/collie/internal/integration/mcp -run '^(TestPullTrial|TestSampleEvidence)$'` 驗證管理 API 至領件入口。使用合成資料及本機 PostgreSQL，沒有對外呼叫。
