# Corgi 消費端

組織後端保存可信 Gateway 基址、母案及 API Key 參照。以組織和工作區穩定識別組成外部 ID，持久化建案操作鍵後建立或取回子案。確認母案及權限一致才保存正式子案 ID。換金鑰重新探索與驗權。

1. Bearer 探索 `GET /v1/projects/{projectId}/agents/{alias}`。核實可用狀態、Agent Card、可信來源與業務 Schema。不可用時阻擋此角色。
2. 依探索的 a2aHttpUrl 呼叫 `POST /v1/message:send`，A2A-Version 1.0，Content-Type application/a2a+json。每個新訊息有唯一 messageId，ROLE_USER 單一 data 區塊承載[任務輸入](../../contracts/agents/input.schema.json)。依 Card 請求 receipt/v1 擴充，缺少可驗證回條能力不放行。
3. 保存 task.id 與 contextId。查詢 `GET /v1/tasks/{taskId}`，取消使用 `POST /v1/tasks/{taskId}:cancel`。結果不明不重建新訊息。以可信 Gateway 公鑰及既有驗證程式庫核對回條簽章、任務與原始成果位元組，再驗角色輸出。
4. 以隔離身分實測異人拒讀、重複建案、錯誤回條、真實節點停止與回收、跨程序復工。模擬證據分列。
