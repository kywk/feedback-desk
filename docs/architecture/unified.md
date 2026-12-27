# Airedale 模組、資料與契約

[重建順序](../../SPECS.md) · [時序及失敗處理](../workflows/unified.md) · [分工](../tracking/tasks/U.md)

## 部署與信任邊界

```mermaid
flowchart TB
  Web["單一 Web／CLI／報案 MCP"] --> API["Airedale API：身分、範圍、操作收據"]
  App["其他系統直接報案"] --> API
  API --> Native["內建來源：原單與附件"]
  API --> Core["處理核心：工作區、派工、決策"]
  Native --> Intake["標準來源介面"]
  Ext["Jira／GitLab"] --> Adapter["外部轉接器"]
  Ext --> Relay["選配 DMZ Receiver"]
  Relay --> RDB[("Receiver 專庫")]
  Adapter -->|內網主動提取並確認| Relay
  Adapter --> Intake
  Intake --> Core
  Core -->|受限回寫命令| Intake
  Native --> DB[("主要業務庫")]
  Core --> DB
  Native --> Object["私有物件儲存"]
  DB -->|租約、事件、待送操作| Worker["Worker／排程"]
  Worker --> Gateway["Rudy／外部 A2A／代管模型"]
  Bridge["Bridge／領件 MCP"] -->|限權領取| API
  Worker --> Runner["隔離執行器"]
  Runner -->|逐庫授權| Git["程式庫／測試環境"]
  Worker -->|重驗版本及權限| Core
```

圖中箭頭表示呼叫或事件流。Receiver 只存放經驗證的通知，內網拉取、先落盤再 ACK，外部通知不能充當有權閱讀的原文。來源介面將回寫送回原持有者。API 不執行任意專案程式，Runner 不持有主庫帳號。保留 [Agent 執行限制](agent-execution.md)、[復原](../deployment/recovery.md)與[維運](../deployment/operations.md)的驗證要求，實際指令由 U9 更新。

## 目標樹與遷移責任

| 位置 | 所有權及既有能力去向 |
| --- | --- |
| `apps/airedale-web` | 單一 Vue 路由、登入、報案、工作台、審查、管理與報表。取用既有兩站元件，保留清單、看板、面板、附件相簿、草稿隔離與焦點行為。 |
| `apps/airedale-cli` | 合併報案、工作區、來源、Agent、任務及工單子命令。僅呼叫公開 API，按操作範圍授權。 |
| `services/airedale/cmd` | api、worker、admin 各自啟動。排程可獨立執行。維運入口負責首位管理員、救援、對帳及健康檢查。 |
| `services/airedale/internal` | 下表各模組擁有寫入與查詢介面。既有兩服務功能逐卡移入，禁止新增跨模組直接查表。 |
| `services/airedale/db` | 主要業務庫唯一 Flyway V1、結構指紋與權限測試。保留 dbcheck 和選配 webhook-receiver，後者有獨立 V1。 |
| `contracts`、`packages` | OpenAPI、事件及 Agent 結構、正反例、產生型別、共用元件。API 與 Web 不互讀內部模組。 |
| `runtimes`、`deploy`、`scripts` | 保留隔離、領件與模型執行。重建單一安裝包、映像、環境變數、命令白名單與備援手冊。 |

搬移採「先列現有能力與測試 → 指定唯一新入口 → 同卡切換呼叫者和測試 → 移除已取代入口」。未搬移的程式可供查考，不得加入新版發行、雙寫或設舊別名。逐波清查建置清單、Go workspace、套件鎖、CI、路由、產生碼、CLI、MCP、憑證用途及外部識別。舊環境不改名、不重綁。

## 資料所有權

| 模組 | 持有資料 | 約束 |
| --- | --- | --- |
| identity、workspace | 租戶、穩定身分、成員、角色、產品、來源連線與授權 | 本機、OIDC、服務身分分辨發行方及主體，禁止按同名或 Email 合併。範本不授權。 |
| reporting | 內建原單、修訂、留言、附件、限單授權、正式結案 | 原文不可被摘要覆蓋。收回或失權後舊附件連結不可讀。 |
| intake | 綁定、來源鍵、修訂快照、事件收據、同步游標 | 來源鍵由組織、工作區、綁定、外部識別組成。不同綁定不可只按編號合併。 |
| ticket、workflow | 處理紀錄、輸入版本、處理輪次、負責人、控制版本、待辦、提醒 | 同來源鍵唯一處理紀錄。單號供顯示，穩定 UUIDv7 供關聯。 |
| automation、review | 任務、租約、工具授權、證據、成本、方案、核准、停止收據 | 同單、輪次、有效輸入、階段及工作目標去重。重試另記嘗試次數，不能複用過期核准。 |
| knowledge | Case、工單關聯、候選知識、版本、出處、確認人 | 同工作區人工確認關聯，讀取仍須各自授權。撤權即停止檢索與引用。 |
| analytics | 事件投影、去重游標、統計期間 | 可由去敏事件重建，不回寫原單。僅顯示授權範圍。 |

```mermaid
erDiagram
    ORGANIZATION ||--o{ WORKSPACE : owns
    WORKSPACE ||--o{ BINDING : permits
    BINDING ||--o{ SOURCE_REF : identifies
    SOURCE_REF ||--o| NATIVE_REPORT : local
    SOURCE_REF ||--o| TICKET : accepted
    TICKET ||--|{ ROUND : tracks
    ROUND ||--o{ TASK : dispatches
    TASK ||--o{ ATTEMPT : leases
    ROUND ||--o{ DECISION : requests
    TICKET ||--o{ CASE_LINK : links
    PROBLEM_CASE ||--o{ CASE_LINK : groups
    TICKET ||--o{ PUBLICATION : records
    PUBLICATION ||--o{ CITATION : references
    KNOWLEDGE_VERSION ||--o{ CITATION : supports
```

所有租戶資料以組織、工作區建立複合外鍵與 RLS。交易使用已驗證範圍，遺漏即拒絕，背景工作與連線池重用同樣受測。應用帳號不持有遷移、備份或繞過 RLS 權限。原單與處理紀錄即使共庫仍由各自模組寫入。私有物件先暫存、完成時驗所有人和工作區、讀取時另驗可見性。保留期限、保留指定案件、預覽清理與稽核沿用既有規則。

## U1 公開操作草案

以下為實作起點，U1-01 凍結版本、欄位、路徑及相容性測試。以單一 API 基址提供版本化操作，範圍從驗證後的主體與綁定解析。不可從請求內容自行擴權。

| 操作族 | 輸入與可觀察結果 |
| --- | --- |
| 直接報案 | 工作區產品或受限入口、標題、描述、選填來源系統與參照、附件識別。持久化後回單號、資源識別、修訂及收據。公開入口另核發限單憑證，禁止放在網址、事件或日誌。 |
| 外部匯入 | 僅連線、原單識別與修訂提示，重讀來源後受理。與直接報案格式互斥，失權或查無原單拒絕。 |
| 查詢及對話 | 清單、游標、詳情、訊息、附件、進度、補件、確認解決、異議、要求人工。報案人只看已發布內容、可見進度與允許動作。 |
| 處理控制 | 指派、指導、暫停、接手、交回、取消、對帳、核准或拒絕、重試。回傳控制版本與收據，不能只靠按鈕可見性驗權。 |
| 管理與查核 | 角色、來源、AI 能力、預算、知識審閱、稽核、報表。密鑰僅提供替換操作，不回傳原值。 |
| 通知與訂閱 | 外送只到已驗證獲准端點，簽章、時間窗、事件識別、原單參照與可見修訂。重送同事件，接收方去重並回查。撤權停止傳送，失敗隔離後可查核重送。 |

沿用[既有契約](../../contracts/README.md)先驗權再查收據。冪等鍵按主體、工作區、操作與目標隔離，綁定內容及預期修訂。同鍵重送回原結果，不重發憑證或重建工作，異內容回 409。既有資源變更要求強 ETag，缺少回 428、過期回 412。格式錯誤 400、未驗證 401、無權操作 403、不可見 404、語意錯誤 422、限流 429、暫不可用 503。202 僅表示持久受理。未確定外部結果先對帳，禁止盲目重送。
