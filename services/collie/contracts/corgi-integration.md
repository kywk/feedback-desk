# Collie 與 Corgi 的執行契約

Corgi 既有介面依其程式庫內 contracts/http-v1.md、contracts/agent-resource-runtime-v2.md、contracts/worker-mcp-v1.md。以下 Collie 輸入、輸出及回呼責任屬設計基線，C3 需以真實平台驗證。

## 派工與追蹤

後端使用 Project Key 與已驗證 X-Gateway-User-ID。後續操作固定原 Workspace、Project、使用者與金鑰譜系。自動化身分需平台核准並與實際觸發者分別稽核。以 GET /v1/targets 檢查 publication_revision、Agent 或 Group 資格，缺少目標時阻塞。禁止直接呼叫模型。

POST /v1/tasks 只送下列三個頂層欄位。目標 ID 由設定解析，範例為合成資料。

~~~json
{
  "target":{"type":"agent","id":"ticket-pm"},
  "input":{"schema_version":"1.0","role":"pm","ticket_ref":"tk_12","input_revision":"42","summary":"儲存後畫面仍在載入","evidence_refs":[]},
  "idempotency_key":"tk_12:42:pm:1"
}
~~~

送件前保存目標、原內容與操作鍵，鍵須在專案及原使用者範圍內唯一。未知結果按原鍵原內容重送，成功記錄 task_id。GET /v1/tasks/{id} 逐步退避輪詢，尊重限流。waiting_input 僅於原任務、政策及版本仍有效時 POST /resume，傳 input 及新的 idempotency_key。工單已改版則撤銷舊工作另派新任務。POST /cancel 後立即封鎖舊寫入，核對程序回收及外部結果再重派。

## 結果與授權

- succeeded 後用原身分 GET /v1/tasks/{id}/result。host_reference 模式由受信執行端先送達 Collie 私有儲存，按任務、attempt、租約與結果摘要去重。回呼只暫存，收到 Gateway 釋出的 result_ref 才能讀取相符結果。C3 確認回呼端點、身分與回收順序。
- gateway_verified 適用於有必要驗證步驟的文字任務。每一階段至多 32,768 個 UTF-8 位元組。比對 output_sha256 再解析 output。大型差異與日誌改用授權參照。
- 依[角色輸出 Schema](agent-results/agent-result.schema.json)檢查格式，再核對原始角色、輸入版本、證據存取、必要五項評分及政策。PM 追問預設每輪三題、兩輪。RD 提案未附足夠證據不得執行。Reviewer 的 pass 不等於人工核准，QA 的 passed 需另查 Whippet 版本與覆蓋。
- Runner 使用受信身分與相同 arguments 呼叫 POST /v1/tool-grants/{id}/consume，核對回傳工具、任務、attempt、專案與使用者，再查當前業務權限。授權單次使用，外部寫入另以操作鍵去重。消費結果不明先對帳，不能推定已取得授權。
- 任務失敗、取消、授權撤銷或結果與活躍版本不一致時不得發布。重試不得重置修復額度。C3 驗證同鍵重放、跨身分拒絕、取消、補件、結果回收、格式拒絕與服務重啟。

## C0 靜態檢查

在已有 yaml、ajv 與 ajv-formats 的環境執行 `node services/collie/contracts/verify.cjs`。檢查 JSON Schema、四角色與事件正反例、OpenAPI 參照、路徑參數及操作識別。此檢查不涵蓋完整 OpenAPI 規範或真實 Gateway 連線。
