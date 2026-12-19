# V1 跨專案契約

R0 定義核心交付邊界。實作與實機驗收仍待各波完成。此處的版本只適用新版，不接受舊格式。R1 將 ajv 8、ajv-formats、yaml 2 固定為開發依賴。根目錄執行 `node contracts/verify.cjs`，檢查 YAML、操作識別、路徑參數、JSON Schema 編譯、正反例及跨模式誤用。這不涵蓋完整 OpenAPI 規範驗證、身分、狀態競態或實站通訊。

| 邊界 | 文件 |
| --- | --- |
| 來源工單 | [Airedale](airedale/openapi.yaml) 寫入原單與取得變更 |
| 接單及人工控制 | [Collie](collie/openapi.yaml) 接收內建或外部單、回覆、驗收、審查、接手及取消 |
| 通知 | [直接接收及 DMZ](integrations/openapi.yaml)、[正規化事件](events/ticket.schema.json)、[範例](events/example.json) |
| AI | [輸入](agents/input.schema.json)、[輸出](agents/result.schema.json)、[四角色案例](agents/examples.json)、[派工](../docs/workflows/agent-dispatch.md) |
| 外部服務 | [Jira](../docs/integrations/jira.md)、[GitLab](../docs/integrations/gitlab.md)、[MCP](../docs/integrations/mcp.md)、[Corgi](../docs/integrations/corgi.md)、[Whippet](../docs/integrations/whippet.md) |

## 操作規則

- 各服務有各自的 API 基址與身分。路徑中的工作區、連線須與已驗證身分的授權交集相符。一般入口使用 Bearer，原生通知依來源驗證。收件端限制大小，拒絕重複鍵。原生物件允許供應商擴充欄位，轉接器必須再驗事件類別、站台、物件及專案。
- Collie 直接報案傳 summary、description 及選填欄位。外部單只傳 connectionId、externalId、sourceRevision，服務端重讀來源。兩種格式互斥。附件 ID 必須屬同一工作區與提交者。已失權的原單不改建內建單。內部留言無私密通道時保留在工作台。
- 先驗權再查收據。POST 操作鍵以工作區、主體、操作及目標隔離，綁定內容與預期版本。同鍵同內容回原收據，異內容 409。既有資源寫入帶讀取所得強 ETag，缺失 428、過期 412。202 代表已落盤，透過 resourceId 查資源。核准須核對人員資格、不可變方案版本、輸入、政策及各庫基底。結案或接手先封鎖舊寫入，未確認停止前維持取消中。
- 其他錯誤包括 400 格式、401 身分、403 已知資源無操作權、404 資源不存在或不可見、422 語意、429 限流、503 暫不可用。僅暫時失敗按 Retry-After 或退避原鍵重試。外部操作結果不明先對帳。
- 來源通知按綁定與事件 ID 去重，異內容 409。Receiver 持久化後回應，內網按授權連線提取，提交收件交易後逐筆 ACK，遺失確認可重送。通知僅提示變更。重讀來源取得修訂，再建立正規化事件。無可證實修訂或刪除時阻擋寫入並對帳。API 續讀以不透明游標推進，事件落盤後才提交下一游標。按原單、有效輸入版本及階段合併跨通道工作，忽略自身回聲。

## 後續擴充

本批機讀規格涵蓋核心接單與控制操作。各波先補齊其餘表單、列表、上傳、身分與管理 CRUD 的欄位及案例，再產生用戶端並行開發。R2 定義組織、身分與工作區；R3 定義報案人登入、公開報案、附件、草稿及巡檢；R4～R5 定義政策、來源設定及查詢；R6～R9 定義執行實例管理、修復、驗證與案例關聯。變更同批更新契約、樣本、驗證及消費端。

## 管理及產品操作契約

下表為補充設計，待各波轉成 OpenAPI 並產生測試。O 表示 `/api/v1/organizations/{organizationId}`，W 表示 `/api/v1/workspaces/{workspaceId}`，T 表示 `W/tickets/{ticketId}`。列表可帶 cursor、limit，回傳 items 與 nextCursor。寫入沿用操作鍵、版本和錯誤規則。回應省略憑證原文。

| 服務與方法 | 必要輸入及操作 | 授權及例外 |
| --- | --- | --- |
| Collie POST O/workspaces | slug、name，可選 templateId | 組織管理員，重名 409，範本不授權 |
| Collie PUT W/members/{userId} | roles 清單 | 工作區管理員，越組織 404，不可移除最後管理者 |
| Collie POST O/connections | kind、endpoint、secretRef | 組織管理員，未核准端點 422 |
| Collie POST W/sources | connectionRef、projectRef、mode、trigger、permissions | 工作區管理員，只能使用獲授資源，取得綁定 ID 及 Webhook URL |
| Collie POST W/repositories | kind、locationRef、baseBranch、readPaths、writePaths、denyPaths | 工作區管理員，本機路徑不符白名單 403 |
| Collie PUT W/policy | mode、riskCeiling、maxAttempts、deadlineSeconds | 工作區管理員，更新後重驗進行中授權 |
| Collie POST W/agents | role、providerId、capabilities、instructionRevision | 工作區管理員，缺少角色必要能力 422 |
| Collie POST W/agents/{id}/pairings | instanceName、concurrency | 工作區管理員，一次顯示短效配對碼 |
| Collie POST /api/v1/agent-pairings/exchange | code、instanceRef | 一次性配對身分，過期或重用 401，成功只回該實例憑證，不快取明文 |
| 兩服務 GET W/tickets | 可選狀態、關鍵字、負責人 | 逐單驗權後分頁，禁止洩露越權總數 |
| 兩服務 POST W/attachments | name、size、mediaType、digest | 有權上傳者取得限時上傳授權，超限 413 |
| 兩服務 POST W/attachments/{id}/complete | digest | 上傳者，驗內容與摘要後才可引用，異常 422 |
| 兩服務 GET T/attachments/{id} | 關聯原單與留言 | 逐次驗權，收回後 404，草稿附件限制團隊 |
| Airedale POST T/drafts | body、attachmentIds | 團隊，未發布前客戶不可見 |
| Airedale POST T/drafts/{id}/actions | publish 或 discard | 團隊，重送只建立一則留言 |
| Airedale PATCH 或 DELETE T/messages/{id} | 編輯必填 body，收回無本文 | 團隊管理團隊留言，客戶限本人，收回併同隱藏附件 |
| Collie POST T/actions | approve 或 reject，planId、planRevision、policyRevision、reason | 人員 Reviewer，舊版本 412，不能由 Agent 核准 |
| Collie POST W/cases | ticketIds、reason | 工程師確認至少兩張可見單，跨工作區拒絕 |
| Collie POST W/cases/{id}/links | ticketId、action 為 link 或 unlink | 工程師，逐單查權，關聯不改變結案權 |

## 來源重讀與收件租約

兩服務 GET T 回傳權威的 sourceState、control、reporterRef 與版本。Airedale 將人工接手投影為 manual_takeover，匿名報案以限該單的穩定代號表示。Collie 查核來源及自身控制狀態，任一非 active 或來源關單即阻止自動寫入。變更串流的 eventId、ticketId、sourceRevision、kind、occurredAt、commentId 依序映射 event_id、external_id、source_revision、type、occurred_at、comment_id。只有留言事件必帶 commentId，connection_id 從受信任綁定補入。

| 兩服務 GET | 分頁與回應 | 可見性 |
| --- | --- | --- |
| T/messages | cursor、limit → items、nextCursor。每項含 commentId、revision、authorRef、visibility、body、attachmentIds、occurredAt 及可用的 operationId | 每頁重驗來源及單據權限，排除收回、未發布與無權讀取的內部內容。依服務身分 authorRef 與已送操作收據核對自身回聲，不以留言文字去重。 |
| T/attachments | cursor、limit → items、nextCursor。每項含 attachmentId、revision、name、mediaType、size、authorRef、visibility，留言附件附 commentId | 排除收回留言附件，草稿僅團隊可見。下載另驗當前權限，列表不發永久網址。 |

內網取得 deliveryId、eventId、leaseToken、leaseUntil 與通知內容。ACK 綁定連線、deliveryId、receiptId 及 leaseToken。先核對既有冪等收據，首次 ACK 必須在同一交易比對有效租約與資料庫時鐘，到期或輪替回 409 lease_lost，不可延長或刪除。重新領件使用新租約與新 ACK 操作鍵，同一 eventId 沿用原收件收據。
