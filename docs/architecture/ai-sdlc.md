# AI SDLC 技術設計

[產品決策](../requirements/ai-sdlc.md) · [視覺決策](../requirements/ai-sdlc-visual.md) · [開發與驗收](../tracking/tasks/ai-sdlc.md)

基準 `5c21903`。架構與分批方向已確認。另見[開發單、派工、停損與交接流程圖](../workflows/ai-sdlc.md)。下文表名、路徑及事件為工作名稱，實際 API 以 [OpenAPI](../../contracts/unified/openapi.yaml) 為準。保留現有 [U 系列架構](unified.md)、單站、模組化單體、Receiver 邊界及兩庫各一份 Flyway V1。只在新隔離環境建立新結構。禁止原地升級、雙寫或另開相容站。

## 先打通一張卡的人工流程

第一個可示範成果是「內建提單 → 工作項目 → 人工處理 → 成果 → 驗收」。同一流程定義可由圖形與 YAML 編輯。工作區未配置代理時也可發布純人工流程。接上 Agent 前先做版本封鎖、人工接手與結果對帳。

```mermaid
flowchart LR
  Src[內建或外部原單] --> Intake[來源授權與受理]
  Intake --> Engine[流程引擎]
  Engine --> Board[看板與進度投影]
  Engine --> Human[人工決策與驗收]
  Human --> Engine
  Engine --> Queue[任務與待送事件]
  Queue --> Worker[派工與監測 Worker]
  Worker --> Agent[受信執行端]
  Agent --> Evidence[成果與收據核對]
  Evidence --> Engine
  Worker --> Verify[Git 與 CI/CD 證據]
  Verify --> Evidence
```

API 與 Worker 共用同一個流程判定模組。看板拖曳、人工回覆、逾時事件與代理回報都進入此模組。輸入為已授權的流程版本、當前工作項目、事件及可查證條件。輸出為允許的移轉、拒絕原因及待執行動作。規則限具型別的比較、集合、AND／OR 及成果檢查，不執行 YAML 中的任意程式。控制流程不得呼叫模型。

## 現況與改動邊界

| 基準程式 | 要處理的限制 |
| --- | --- |
| [看板欄位](../../apps/airedale-web/src/unified/desk-data.ts#L64)及[卡片](../../apps/airedale-web/src/unified/ticket-view.ts) | 以獲授權的列表與卡片投影取代四欄推導。保留來源原單狀態及簡化對外進度。 |
| [工程步驟](../../services/airedale/internal/automation/engineering.go#L44)及[資料庫檢查](../../services/airedale/db/migrations/V1__init.sql#L1716) | 固定五步及每個 PM 任務同階段唯一，無法表達多卡與退回。以節點造訪紀錄承載，工程證據留在領域模組。 |
| [派工資料](../../services/airedale/db/migrations/V1__init.sql#L1651) | 同單、同輪、同輸入、同階段、同目標目前共用唯一鍵。新鍵需識別工作項目及造訪輪次，改派目標不能建立第二份有效執行權。 |
| [租約](../../services/airedale/internal/automation/lease.go#L123) | 現行續租最多至建立後 10 分鐘，單次續 60 秒。與 30 秒心跳、連失三次、20 分鐘停損、60 分鐘總時限不一致。入口、續租、掃描器與收據驗證必須同批改。 |
| [整併版決策](../requirements/unified-airedale.md) | Q4 初判改由 SDLC Q76 決定入口，Q12 編輯器限制由 SDLC Q14 取代，Q14 固定專業角色改由角色目錄決定。Q15、Q17 的人工邊界與原單撤權繼續有效。 |

## 資料模型與交易

延續組織及工作區複合鍵、複合外鍵、最小權限與 RLS。下表省略範圍鍵。組織共用資源另驗工作區授權，個人代理再檢查所有人資格。

| 資料群 | 關聯與不變條件 |
| --- | --- |
| workflows、workflow_versions | 每區一個生效指標，草稿可編輯，已發布定義不可變。穩定節點 ID、處理類型、輸出規格、條件、例外路徑、人工替代、技能及規範版本寫入發布快照。 |
| tickets、work_items、item_dependencies | 每張原單固定一個流程版本，含多個可獨立控制的項目。項目有節點、輸入與控制版本、狀態及等待原因。相依邊不可成環，與流程內有界退修迴圈分開。 |
| stage_visits、tasks、task_attempts | 每次進入節點產生新造訪，唯一鍵為項目、節點、造訪序號。人工 Run 綁造訪與人員，AI Run 綁 attempt。派工依造訪與邏輯子任務識別，重試增加 attempt。舊嘗試未核銷不可另領。 |
| decisions、decision_votes | 決策綁造訪、成果版、輸入、政策與程式庫基底。每人每輪一票，交易內驗順序、法定人數及獨立審查。變更後舊票只供稽核。 |
| skill_versions、rule_versions、agent_bindings | 版本含審查、來源及停用狀態。角色需求與實例能力分開。外部技能先通過安全審查。撤銷即停止使用，版本固定不延長權限。 |
| artifacts、artifact_inputs、context_manifests、handoffs | 保存成果修訂及上游引用。輸入清單記版本、用量、排除原因與授權來源，避免複製完整敏感內容。交接只有一份結構資料，分別輸出人讀與機讀格式。 |
| knowledge_versions、memory_proposals | 長期記憶沿用已確認知識的歷程與查閱限制。工單和工作項目記憶限其範圍。提案不可自動成為正式引用。 |
| repositories、work_copies、delivery_evidence | 逐庫保存基底、隔離工作副本、分支、提交、合併請求、建置及環境證據。以庫、版本、環境核對，所有必要庫符合才可邀請驗收。 |

1. 逐次重驗身分、範圍及來源，再讀隔離的冪等收據。依工單、項目、造訪、執行的固定順序上鎖，檢查強 ETag、版本及控制權。單卡接手提高項目控制版本，整單接手提高工單版本。成果回寫須同時符合兩層。
2. 在同一交易寫狀態、收據、稽核與 outbox。外部呼叫於交易外執行，送前重驗授權。回報比對來源修訂、輸入、控制版本、綁定、租約與成果依賴。未知結果先查回。不能證實停止時保持寫入封鎖。
3. 分支建立記錄本輪必要成員。匯合按分支群組及輪次鎖定，只前進一次。OR 達成不授予其他分支寫入已完成節點的權利。退回建立新造訪，只沿成果引用關係標記失效。結案與重啟均不得復用過期核准。
4. 發布前驗證入口、到達性、有界迴圈、合法終點、相同優先序的歧義、技能資格與完整人工路徑。純人工發布不要求 Agent。流程移轉須預覽舊新節點映射、待辦與失效核准，對帳後核對預覽版本才套用。

## 派工與停損

- 背景按工作區、連線及綁定版本更新目錄，同鍵刷新合併。只查過期且必要的候選。先過授權、外送、技能、資料層級與容量，再依策略排序。Push、Pull、指定及混合均經同一交易取得唯一執行權和額度。服務健康不能代替逐次授權。
- 程式分開追蹤最後有效心跳、最後新進展、開始時間、總期限、費用及重試。使用伺服器時間和單調事件序號去重。續租以短租期和總期限較早者為限，心跳不能重設進度。相同測試結果、重複檢查點均不重設。人工等待另計。
- 失聯查證計時與租約有效性分開。租約已過期不得因晚到心跳恢復。達停損時先封鎖回寫，再要求停止，核對執行端、工具副作用及回收收據。待查只可人工查核。重啟掃描持久期限與未結收據，不能僅靠程序記憶體。
- AI 明確求助時保留問題及交接，依 Q55 釋放後進人工列。介入逾時只能提醒與升級。回答後依問題類型重評，接手須明確交回。無 AI 時走人工替代，仍要求必要成果及審批。

## API 契約規劃

以現行 `/api/v1/workspaces/{workspaceId}` 為相對根。下列為 S0 設計時的增修清單。掛載範圍依[整併契約](../../contracts/unified/README.md)及 `make test-contracts` 核對。新增或修改唯一機器契約及正反例後執行 `make generate`，不得手改用戶端。

| 資源與操作草案 | 核心輸入與回應 |
| --- | --- |
| GET／PUT `/workflow/draft`，POST `/workflow/validation`、`/workflow/versions` | 正規化節點及邊，圖形與 YAML 同一資料。回傳版本、診斷位置、衝突與缺漏。發布須指向已驗證的同一草稿。 |
| POST `/tickets/{ticketId}/workflow-preview`、`/tickets/{ticketId}/workflow-transfer` | 指定目標版本，回傳映射及受影響項目。實際移轉帶預覽識別及原單 ETag，拒絕過期預覽。 |
| GET `/board`、`/work-items/{id}`，POST `/tickets/{ticketId}/work-items`、`/work-items/{id}/transitions` | 回傳依權限過濾的列表、版本、卡片、下一步及允許動作。移轉帶預期造訪、事件、目標及理由。伺服器重新判定。 |
| 擴充 `controlTicket`、`listDecisions`，POST `/work-items/{id}/actions`、`/decisions/{id}/votes` | 分清單卡與整單。票決含成果版與理由。回傳仍缺票數、停止待查或下一步，不把核准視為執行完成。 |
| 擴充 Agent 目錄、規則與領件，POST `/runs/{id}/events`，GET `/runs/{id}` | 受信執行身分、嘗試、租約、事件序號、結果碼與證據參照。區分心跳、進度、求助、成果及停止回收。外部轉接器驗證後才可傳入。 |
| GET `/skills`、`/rules`、`/runs/{id}/context`、`/runs/{id}/handoff`，擴充知識提案及審核 | 讀取依來源重新裁切。技能及規範另有建立版本、審核、撤銷及影響預覽。歷史輸入唯讀，補充輸入產生新版本。 |
| GET `/tickets/{ticketId}/deliveries`，擴充 `verifyDeployment`、`inviteAcceptance`、`readReport` 與訂閱 | 逐庫核對必要環境及版本，回傳缺口、執行連結和可公開摘要。報表標明期間及計算口徑。 |

所有寫入使用冪等鍵，修改另帶強 If-Match。缺少前置條件回 428，版本不符回 412，同鍵異內容或非法狀態轉移回 409。202 僅表示持久受理。失權依現行契約回 403 或隱藏資源，前端清空內容並捨棄晚到回應。正式介面不得接入樣稿資料。

## 前端與整合

沿用 Vue 3、現有工作階段及路由。使用 [視覺決策](../requirements/ai-sdlc-visual.md) 的任務導覽與權限投影，編輯器選案切換鈕不進正式版。合入前核對 `main` 和 `ui/bilingual` 的實際進度，從已整合的語系與主題入口接入。只讀共用 DogStack 元件。新需求若須擴充，先證明 Husky 等既有使用者在未啟用時行為不變，再由 DogStack 同步。
