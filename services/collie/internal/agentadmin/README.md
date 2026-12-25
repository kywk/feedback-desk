# R13 管理入口

collie-management 可選設 COLLIE_AGENT_SERVICES，值為私有 JSON 檔的絕對路徑，內容是 Site 陣列。未設定時保留人工流程，無法探索或試跑。設定檔與 KeyFile 限服務帳號讀取，Dir 須為私有持久目錄。設定由管理程序啟動時載入。以下欄位僅來自受控部署，HTTP 不接受金鑰、位址或模型價格。

- 每筆填 Organization、Workspace、Provider、Connection、Grant、SecretRef 的 UUID，另填 ConnectionVersion、GrantVersion、Resource、Endpoint、Address、KeyFile 和 Dir。Endpoint 必須同時列於 COLLIE_CONNECTION_ENDPOINTS，Address 是核准的單一 IP。KeyFile 指向該版 SecretRef 對應的受管金鑰掛載檔。連線或授權升版後舊設定拒絕使用，須更新受控設定並重啟。部署端負責確認檔案與密鑰版本一致。
- Corgi 與代管模型要求 Endpoint 使用與 Address 相同的 IP，TLS 憑證須涵蓋此 IP。Corgi 的 Resource 是正式母案。可填 Project 指定已知子案，識別不符拒絕。無已知對應時必須有 create_subproject 才可呼叫 Open。PublicKey 是 Base64 Ed25519 公鑰。Publications 各項包含 Alias、Version、SchemaDigest、Roles 及 Capabilities。SchemaDigest 是 SDK 傳回 BusinessContractSchema 原始 JSON 的 SHA-256 小寫十六進位。未核准或缺查回能力時停用目標。
- 通用 A2A 可用 HTTPS 主機名稱，連線固定撥向 Address。填 Service、Alias（須等於 Resource）、AuthScheme 及 Mode。execution 需 PublicKey。consultation 限 PM 文字基本樣本，只有人工確認草稿，禁止工具及正式成果採用。
- 手動與啟用同步由管理 API 觸發。定期同步另填 Interval（Go duration，至少 1m）與 ScheduleUser（具工作區管理權的使用者 UUID）。每輪重驗成員、授權、版本與目的地，同範圍共用同步狀態。停用後不呼叫服務。
- 試跑另填 Trial 物件的 Tokens、Cost（幣別最小計量為 10 的負八次方）與 Currency（三碼大寫）。代管服務須明填 InputPrice、OutputPrice，單位為每 token 的同一計量，Resource 為模型名稱。只使用一次無工具的合成請求。未提供計量證據時費用與 token 為未知。MCP／Bridge 依下節設定。

試跑受現行工作區政策、並行額度、內建來源與連線授權限制。V1 外鍵需要工單版本及工作項目，因此另存已關閉且標記刪除的合成紀錄，不建立 workflow、正式工單操作或可由一般 Worker 領取的工作。以 agent_attempts.trial 區分用量。非終態、失權或結果不明時保留待核對紀錄，不自動重送。事件只顯示本機摘要，草稿不進入工單歷程。正式任務的選路和查回由 Worker 負責。

Corgi 的 execution 試跑只允許同一嘗試送件及查件。每次都重驗原工作階段、管理權、read、cancel、授權版本、輸入和期限。具 Trial、PublicKey、Publications 的站台需填具管理權的 ScheduleUser，才能由管理程序查回已記錄的待核試跑。此查核不依賴目錄同步 Interval，也沒有重送權。原授權或期限失效後依 [SIT 手冊](../../../../docs/deployment/rudy-sit.md)人工核對。

## MCP 與 Bridge 合成試跑

管理端和領件端要使用相同的 Site 核准設定。沿用上述固定連線、授權版本、目的地與 Trial 預算。限不另計費的實例，Cost 設為 0，Tokens 仍須符合政策。此路徑不呼叫 Site 端點。實例透過配對取得自己的憑證。

管理員在 agent-trials 確認 synthetic_basic 或 synthetic_deep。管理端重驗工作區權限、內建來源、定義及政策，選擇已配對且有額度的實例，建立一次試跑後回傳 taskId。操作收據記錄完成後才可領件。同一操作鍵只回原結果。無可用實例時不派送。

試跑以 dispatch_snapshot.route.Instance 固定實例。正式撤權流程只讀 agent.dispatch 收據，試跑保留 agent.trial 收據，避免兩者混用。試跑計入工作區並行數。正式選件、派工與試跑共用工作區交易鎖。選件遇鎖回報衝突，派工重新核對實例額度。正式 instance_id 和試跑固定實例合計占用名額，待核對的試跑在 ended_at 寫入前仍占額度。

領件端裝配與驗證見 [MCP 試跑](../integration/mcp/README.md#r13-合成試跑)。

### 私有工作區領件入口

每個 collie-management 行程最多開放一個工作區領件。除了 COLLIE_AGENT_SERVICES 和 COLLIE_CONNECTION_ENDPOINTS，設定 COLLIE_TRIAL_PULL 指向私有 JSON 一般檔案的絕對路徑，權限設為 0600，不使用符號連結。以下四個識別值須換成小寫標準格式的 UUIDv7。

```json
{
  "Organization": "<組織>",
  "Workspace": "<工作區>",
  "ServiceUser": "<工作區服務帳號>",
  "Binding": "<內建來源綁定>",
  "AllowDeep": false
}
```

服務帳號須有工作區開發者權限與該內建來源讀權。預設只允許 basic，核准 deep 後才開啟 AllowDeep。未設定 COLLIE_TRIAL_PULL 時不掛載入口。設定後缺少服務設定或檔案格式錯誤會阻止啟動。變更後重啟。管理端確認前須核對工作區、來源及層級與領件設定一致，否則已確認的試跑可能無法領取。

1. 保留管理服務的私有監聽位址。透過受控 TLS 代理只向實例開放所需的 POST /mcp 或 /bridge，Bridge 另需 /bridge/report。不要公開整個管理服務。
2. 由管理員 POST /api/v1/workspaces/{workspaceId}/agents/{id}/pairings。透過私有管理通道 POST /api/v1/agent-pairings/exchange，以回傳的 resourceId 作為 instanceRef 並提供一次性 code。將 credential 存入實例私有檔案，權限 0600，內容不加換行。已配對實例沿用有效憑證。
3. 確認合成樣本後由實例主動領件，不推送。此入口拒絕 task_pair 和 task_tool_call，也無法列出或領取正式工單。每 15 秒掃描試跑。Bridge 清理報告僅供核對，不直接釋放名額。
