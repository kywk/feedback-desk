# Collie 與 Corgi 的執行契約

C3-01 離線核對 Corgi `f951149` 的 contracts/http-v1.md、openapi-v1.json、agent-resource-runtime-v2.md、worker-mcp-v1.md、mcp.md 及 runtime/README.md。回呼欄位與狀態碼另對照 cmd/worker-mcp/finish.go，結果讀取對照 internal/gateway/agent_resource_verified_results.go。部署綁定與實機行為待 C3-05 驗收。

## 派工與追蹤

Collie 後端以 Project Key 和已驗證的 `X-Gateway-User-ID` 呼叫消費端。持久化組織、專案、來源工單、工作版本、操作鍵與對應的 Workspace、Project、原使用者、Key 譜系識別碼。只准同譜系輪替。無人值守身分須核准，另記實際觸發人與核准人。不得將憑證寫進任務或紀錄。

依專案與角色查 `GET /v1/targets`，固定 publication_revision、已發布 target 的 type（agent 或 group）與 id。未發布或不符政策即阻塞。

POST /v1/tasks 只送下列三個頂層欄位。目標 ID 由設定解析，範例為合成資料。

~~~json
{
  "target":{"type":"agent","id":"ticket-pm"},
  "input":{"schema_version":"1.0","role":"pm","ticket_ref":"tk_12","input_revision":"42","summary":"儲存後畫面仍在載入","evidence_refs":[]},
  "idempotency_key":"tk_12:42:pm:1"
}
~~~

- 建立前保存原請求。鍵在 Workspace、Project、原使用者、Key 譜系內唯一。202 記錄 task_id。斷線或重啟以原身分、同鍵、同目標與相同 JSON 重送查回原任務。409 idempotency_conflict 停止送件並對帳，禁止換鍵補送。異人或越界 404 不透露任務。429 遵守 Retry-After 秒數，禁止直連模型。
- 退避輪詢 `GET /v1/tasks/{id}`。queued、running 持續追蹤。waiting_input 已回收席位，僅在原版本與政策仍有效時 `POST /v1/tasks/{id}/resume`，只送同角色補充 input 及任務內新的 idempotency_key，重送沿用該鍵。任務與快照不變，改用新 attempt。
- 改版、接手或撤權先封鎖舊寫入，再以空本文 `POST /v1/tasks/{id}/cancel`。cancelling、租約過期或失聯都不能當作已回收。核對原 attempt、lease_version 的停止回收及外部收據再決定重派。failed、cancelled 不發布，重試不重置修復額度。

## 角色與版本

[輸入](agent-results/agent-input.schema.json)與[輸出](agent-results/agent-result.schema.json)使用 1.0，見[四組範例](agent-results/roles.json)。input 僅含去敏摘要、工單參照、版本、角色與必要資料。每次使用結果須比對原任務及現行 input_revision、角色、工單、範圍、權限與所有參照。拒絕未知版本、缺欄、越權或過期輸出。C0 尚未發布，沿用 1.0 並收緊空白文字、PM 回覆及 QA 通過條件，舊草稿不合格須重產。未來不相容異動升主版。

| 角色 | 輸入與輸出判定 |
| --- | --- |
| PM | 可帶已問輪數，實際以工單紀錄為準。ask 預設每輪 1～3 題、最多兩輪，專案可調整。用盡轉人工。其他動作 questions 為空，reply 須有 reply_draft。 |
| RD | 限定程式庫與驗收條件。五項各 0～2 分，逐項附理由與證據參照，未知可列空陣列。由 Collie 加總，0～4 補證，5～7 送審，8～10 僅列修復候選。高分含零分或缺可查證據仍須補證。另核對方案、驗收條件、風險、基底、逐庫授權與必要檢查。 |
| Reviewer | 獨立讀原需求、差異與驗證參照。核對回傳 diff_refs 與受審版本，pass 無人工核准效力。 |
| QA | 依驗收條件與 Run 規劃或解讀。plan 可無 Run。passed 須有涵蓋項、Run 且無缺口，另查 deployment_ref、Whippet 版本與實際覆蓋。 |

## 交付與回呼

依受信 manifest 決定模式。針對 HTTP 本文選用[交付 Schema](agent-results/delivery.schema.json)對應的 $defs，見[兩種交付範例](agent-results/delivery.json)。每次讀取均須用原身分查回 Task，確認 succeeded、相符的範圍、task_id、attempt、租約與已釋出的 result_ref。查不到、失聯、政策封鎖或摘要不符均停止，禁止切換模式或沿用快取。

### host_reference

無必要步驟時，部署者將 result_url 指向 Collie 私有 `POST /internal/corgi/results`（本案約定）。Collie 要求專案專用 token_env 對應的 Bearer 驗證受信轉接器，綁定 Workspace、Project，拒絕缺少或錯誤身分（401／403）。端點與身分不得從 Agent 輸入取得。

1. callback 僅有 workspace_id、project_id、user_id、task_id、attempt_id、output。比對原派工紀錄與 Gateway 活躍 Task，從 Task.attempt 取得 lease_version、expires_at。未能確認活躍租約不得新增。原送件回覆遺失時先以原鍵對帳，暫時無法確認回 503。
2. 私存解碼後 output 的 UTF-8 位元組及 SHA-256。按原範圍、任務與 attempt 唯一，綁定租約。相同內容重送回原 receipt（200），不同內容回 409。首次回 201，僅給宿主產生的 result_ref。回呼先到只暫存。
3. 轉接器停止工作並回收後以原租約及參照 finish。從 **Task** 核對釋出參照與私存收據，再重算摘要、解析角色 JSON。未釋出或取消的暫存隔離待清理。宿主模式不呼叫 verified 專用的 /result。

### gateway_verified

required_steps 非空時，轉接器只送候選 output 給 Gateway finish，不送回呼。驗證鏈輸入、各中間值及最終文字各限 32,768 UTF-8 位元組，禁止 NUL。原身分 `GET /v1/tasks/{id}/result` 取得 verified（200，no-store）。比對 result_ref，對解碼後原字串計算 SHA-256 小寫十六進位，比對 output_sha256 後才解析 JSON，禁止重排或去空白。404 未釋出或越界、409 緊急封鎖均不可讀。大型日誌與差異用授權參照。

- Runner 使用受信身分與相同 arguments 呼叫 POST /v1/tool-grants/{id}/consume，核對回傳工具、任務、attempt、專案與使用者，再查當前業務權限。授權單次使用，外部寫入另以操作鍵去重。消費結果不明先對帳，不能推定已取得授權。

## 離線驗證

在儲存庫根目錄執行 `NODE_PATH=~/kywk/project/airedale/node_modules node services/collie/contracts/verify.cjs`。涵蓋四角色、閾值、交付、事件與 OpenAPI 參照。E01、E14～E16 的真實派工、重啟、重送與授權隔離仍待整合驗收。
