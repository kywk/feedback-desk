# R13-03 外部 A2A 裝配

正式執行保留現有程式。自訂 urn:collie:external:execution:1 的訊息查回、冪等標頭、請求 metadata 與簽章由 Collie 維護，待第二個專案需要再提共用。諮詢沿用 Consult。候選 consultRudy 使用 v0.1.2 的指定 IP、原主機 TLS 與名片摘要，維持外部 2 MiB 限制。已驗證拒絕重複的協定欄位和 ROLE_USER。切換待使用者決定。候選流程用私有絕對目錄的 consult-send- 與 consult-task- 記錄意圖及意外收到的任務，重複操作鍵不重送。

## 05 與 06 的接點

1. 05 依 routing.Resolve 分流，只把 external、a2a_1.0、連線 kind a2a 交給 New(Config)。每個核准端點對應一個助手。Instance 留空。不得從卡片、工單或助手回覆決定目的地、密鑰或權限。
2. Config 固定 Organization、Workspace、Provider、Version、Service（卡片名稱）、Alias、Endpoint（完整 HTTP+JSON 基底，無尾斜線）、Address（管理員核准的確切 IP）、AuthScheme（bearer 或 api_key）和 Mode。Secret(ctx) 依該版連線與授權取值。HTTPS 保留主機名稱驗證，無代理或轉址。測試只替換套件內的 RoundTripper。
3. Discover(ctx) 只 GET 同源 /.well-known/agent-card.json。檢查 supportedInterfaces、securitySchemes、securityRequirements、認證與服務身分。API Key 使用 X-API-Key。將 Target 投影至 AgentTarget，由 05 補 lastSuccessAt 和 definitions，依工作區、提供者、連線與授權版本保存。卡片 GET 成功不能證明派工權。顯示卡片文字時須逸出。同步失敗保留舊快照。
4. 使用核准快照的 CardDigest（原始卡片 SHA-256 小寫十六進位）重建 Client。每次讀取最新已提交的 agent.Task 後呼叫 Bind(task, check)，回傳 agent.Executor。Check(ctx, task, op) 按 send、lookup、cancel 分別重驗身分、範圍、版本、租約與外送權。只對新派工呼叫 Send(ctx, task.Assignment())。先落盤再送件。送件結果不明、收據遭拒或重複意圖均須對帳，不得改派。
5. Dir 使用服務專屬、私有、持久化且各 Worker 可見的絕對目錄，須支援硬連結及 fsync。以版本固定的原設定復原。Lookup 或 Cancel 只傳 task.Handle()。尚無遠端 ID 時先 Lookup，再依原件保存的 handle 取消。取消須已進 cancelling。未證實停止及回收時保留待核，禁止重派。
6. 06 將 Client.Authenticate 接至 authority.Authenticate，在 Store.Apply 交易中再驗原件、角色 Schema、授權參照、接手與版本。VerifyEvidence 是必填的可信本地查核，收件時 tx 為 nil，交易重驗時傳入 pgx.Tx。須核對工具操作、結果參照、用量、程序停止與槽位釋放原件，缺證拒絕，不得在交易內連外。簽章只證明來源。事件不得直接寫回工單。
7. consultation 必須明選，支援 text/plain 雙向。Consult(ctx, key, prompt, check) 只收核准去敏文字與已落盤的唯一操作鍵。check 閉包重驗該次輸入與授權。只接受單一 ROLE_AGENT 純文字 part。Draft.Text 以不受信文字顯示，RequiresConfirmation 固定為真，不解讀指令、不呼叫工具、不轉成事件或自動回覆。呼叫端負責操作鍵去重，不自動重送。

## 本套件的正式執行擴充

以下是供 05、10 與合成端點對接的本機約定，尚待外部服務確認。通用 A2A 1.0 未提供本案所需的完整業務證據。未提供擴充能力時正式目標停用。

- 卡片雙向 application/json，capabilities.extensions 的 uri 為 urn:collie:external:execution:1。params 需 roles、含 structured 的 capabilities、inputSchema 與 resultSchema（各指向 contracts/agents/ 下同名 input.schema.json、result.schema.json），以及 lookup、cancel、receipt、stop、release 均為 true。
- POST /message:send 傳 ROLE_USER 的 data，messageId 和 Idempotency-Key 均為 Attempt。metadata 帶 binding、operationKey、instructionId、工具白名單、期限及剩餘預算。GET /tasks/{id} 查回，遺失 ID 時擴充 GET /tasks?messageId={attempt} 須只回對應的單一 Task。POST /tasks/{id}:cancel 使用獨立操作鍵，取 Idempotency-Key。路徑皆相對 Endpoint。
- 回傳 Task 或含 task 的物件。metadata.receipt.payload 與 signature 是 Base64。用管理端固定的 Ed25519 PublicKey 驗 payload 原始位元組。payload JSON 欄位見 receipt.go 的 claims，binding 原樣回傳，綁定租戶、提供者版本、端點、助手、卡片、公鑰、任務、嘗試、授權與輸入。tokens、cost 為累計值，幣別須一致，expiresAt 使用 RFC3339。缺用量保留待核，不補零。
- 完成時只收一個 artifact、一個 data part，resultSHA256 比對該 data 原始 JSON。失敗或取消時需相異 stopRef 和 releaseRef。toolRefs 對應本地可信工具紀錄。無法驗證的回應不可採用。測試中的簽章與證據皆為合成替身。

執行 go test ./services/collie/internal/integration/a2a -count=1。僅涵蓋套件層 AI04，未含共用路由、資料庫、實際 TLS 連線、工具執行或實站驗收。
