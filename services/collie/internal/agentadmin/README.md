# R13 管理入口

collie-management 可選設 COLLIE_AGENT_SERVICES，值為私有 JSON 檔的絕對路徑，內容是 Site 陣列。未設定時保留人工流程，無法探索或試跑。設定檔與 KeyFile 限服務帳號讀取，Dir 須為私有持久目錄。設定由管理程序啟動時載入。以下欄位僅來自受控部署，HTTP 不接受金鑰、位址或模型價格。

- 每筆填 Organization、Workspace、Provider、Connection、Grant、SecretRef 的 UUID，另填 ConnectionVersion、GrantVersion、Resource、Endpoint、Address、KeyFile 和 Dir。Endpoint 必須同時列於 COLLIE_CONNECTION_ENDPOINTS，Address 是核准的單一 IP。KeyFile 指向該版 SecretRef 對應的受管金鑰掛載檔。連線或授權升版後舊設定拒絕使用，須更新受控設定並重啟。部署端負責確認檔案與密鑰版本一致。
- Corgi 與代管模型要求 Endpoint 使用與 Address 相同的 IP，TLS 憑證須涵蓋此 IP。Corgi 的 Resource 是正式母案。可填 Project 指定已知子案，識別不符拒絕。無已知對應時必須有 create_subproject 才可呼叫 Open。PublicKey 是 Base64 Ed25519 公鑰。Publications 各項包含 Alias、Version、SchemaDigest、Roles 及 Capabilities。SchemaDigest 是 SDK 傳回 BusinessContractSchema 原始 JSON 的 SHA-256 小寫十六進位。未核准或缺查回能力時停用目標。
- 通用 A2A 可用 HTTPS 主機名稱，連線固定撥向 Address。填 Service、Alias（須等於 Resource）、AuthScheme 及 Mode。execution 需 PublicKey。consultation 限 PM 文字基本樣本，只有人工確認草稿，禁止工具及正式成果採用。
- 手動與啟用同步由管理 API 觸發。定期同步另填 Interval（Go duration，至少 1m）與 ScheduleUser（具工作區管理權的使用者 UUID）。每輪重驗成員、授權、版本與目的地，同範圍共用同步狀態。停用後不呼叫服務。
- 試跑另填 Trial 物件的 Tokens、Cost（幣別最小計量為 10 的負八次方）與 Currency（三碼大寫）。代管服務須明填 InputPrice、OutputPrice，單位為每 token 的同一計量，Resource 為模型名稱。只使用一次無工具的合成請求。未提供計量證據時費用與 token 為未知。MCP／Bridge 僅能由配對實例主動領件，管理程序不提供此類試跑。

試跑受現行工作區政策、並行額度、內建來源與連線授權限制。V1 外鍵需要工單版本及工作項目，因此另存已關閉且標記刪除的合成紀錄，不建立 workflow、正式工單操作或可領取工作。以 agent_attempts.trial 區分用量。非終態、失權或結果不明時保留待核對紀錄，不自動重送。事件只顯示本機摘要，草稿不進入工單歷程。正式任務的選路和查回由 Worker 負責。
