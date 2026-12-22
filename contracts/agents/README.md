# R6 T14 共用調度契約 1.1

[R13 契約差異與版本](R13.md)

基準 `052a2de1cc0e9fcb8117048a9d02f158ba3517a7`。沿用 input.schema.json、result.schema.json 與 examples.json。角色為 pm、rd、reviewer、qa，來源與協定對照見 [operations.json](operations.json)。每個操作依序列出請求與回應，欄位皆必填，禁止額外欄位。這是適配器交換格式，HTTP 與 MCP 傳輸層由接入卡負責。text 為非空白字串，refs 為不重複的 text 陣列，positive 為正整數，budget 為非負整數，date 採 RFC 3339。收據見 [receipt.schema.json](receipt.schema.json) 及 [正反例](r6.examples.json)。交付前執行 `node contracts/agents/verify-r6.cjs`。

## Collie 接線

使用 [collie/internal/agent](../../services/collie/internal/agent) 的 Store{DB, Auth}。DB 使用 collie_app 的頂層 pgx 連線或池，scope 來自已驗證的組織、工作區與使用者。僅 Collie 服務端建立 Request、Route、Event。不可將 Task 或 Grant 整份回傳。以下方法皆以 ctx、scope 開頭。

1. R7 先持有 work_items 租約。Dispatch(ctx, scope, request, route, retry) 傳入工作、任務、工單版本及政策 UUIDv7、WorkLease、WriterEpoch、Phase、固定 Key、授權摘要、必要能力、硬期限、累計預算及角色 JSON。ticket_ref 是 tickets.id，task_ref 是 Task，attempt_ref 每次新建 UUIDv7。三種 revision 依序取 ticket_versions.revision、policies.version、instructions.version 的十進位字串。金額以幣別的億分之一計，零為零額度。Route 指定 Source、Protocol、Definition，僅 external 的 MCP、Bridge 必填 Instance，兩種 A2A 皆禁止 Instance。以資料庫回查提供者、目標與指引。首派 retry 空字串。工作租約由 R7 續租，與外部心跳分開。
2. 只有 Dispatch 成功提交後才能用 Task.Assignment() 交付一次。Executor.Send、Lookup、Cancel 在交易外呼叫。代管選 chat_completions 或 responses。external 的 mcp、bridge Send 僅回應認證後的 MCP 或 Bridge 主動領件。external 的 a2a_1.0 直連核准端點。Corgi 使用 a2a_1.0，先完成子案及能力探索。Attempt 作為派工 operationKey 與 A2A messageId，外部任務與上下文存入 External、Context。同步執行沒有遠端 ID 時由接入端建立可查證的本機參照。工具與取消使用各自的穩定操作鍵。
3. Apply(ctx, scope, taskID, event) 每次比對 Attempt、Instance、Lease。started、heartbeat、wait、resume、tool、usage、completed、failed 分別表示開始、續租、等待、補件、工具授權、累計用量、成果、確認失敗。wait 與 resume 的 Reference 須屬授權清單，原輸入改版則停止。每 30 秒心跳，租約 90 秒且不超過期限。usage 及執行收據使用跨嘗試累計 Tokens、Cost。每次模型呼叫前由 Runtime 限制剩餘額度。工具須提供 Repository、OperationKey、ArgumentsDigest，command 另帶完整 Command。僅在交易成功且回傳 running 時交由隔離 Runner 執行，按 Attempt 與操作鍵更新 pending 工具收據，重複鍵只查回。能力名稱為 text、image、structured、read、search、modify、command、test、commit、mr。
4. 失聯傳 unknown。工作程序以 Recover(ctx, scope, taskID) 讀最後快照，用原 Handle 查回。過期提交只進 reconciling，受信查詢結果使用 found、found_completed 或 found_failed。未確認禁止重送。只有已驗停止與回收的 failed 能用舊 Attempt 作 retry，沿用任務鍵、工作、輸入及預算，換新 attempt_ref。同來源保留定義與協定。跨提供者須原先允許備援、當次重授權、較後順位及可外送。無適用來源交人工。
5. cancel 或 RevokeInstance(ctx, scope, instanceID) 先保存 cancelling，再向原端停止，收到已驗 Stop 與 Release 才傳 cancelled。取消中忽略晚到成果。只有 completed 可由 R7 重驗後採用，驗證在交易內同步完成。任務首派輸入不可變，個別嘗試快照在 operation_receipts.result。無效收據或輸出回滾，接入端隔離原件。ErrDenied、ErrConflict、ErrInvalid 對應 403、409、422，查無可見記錄不可透露跨租戶資訊。

## 接入責任及待驗

Authority.Authorize 在同一交易內驗呼叫身分、來源可見性、工作區、憑證、路由順序、連線動作、外送、逐庫與工作目錄、核准及證據，回傳當前 Grant。Digest 須涵蓋授權快照，限受信工作程序提供 Recovery，限管理員提供 Revoke。Authority.Verify 依原始位元組驗來源、操作鍵、結果、用量與停止回收證明。Proof 僅保存參照。沒有預設放行實作。工具結果對帳、配對、兩種模型迴圈、Bridge 通訊、Corgi 簽章及節點回收由各接入卡驗證。R7 管理後續事件、PM 計次、修復門檻及工單寫回。

V1 不變。work_items 與 agent_tasks 未以外鍵綁定同一工單版本，R7 須於 Authorize 核對工作與流程版本的關聯。V1 沒有跨任務預算保留帳，本卡以單任務跨嘗試上限執行。若需工作區合併計費，須另定結算期間與幣別。V13、V14 實機及跨程序驗收仍待接入。

本機使用 Go 1.27.4，unset GOROOT 後執行 `R6_POSTGRES=1 go test -count=1 ./services/collie/internal/agent`。僅取本機 postgres:16.11-alpine，以隨機密碼、回環埠與 tmpfs 建立新容器。測試建立空歷史表並直接套用 V1，未驗 Flyway 安裝。未設旗標時只跑單元測試。
