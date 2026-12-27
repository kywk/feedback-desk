# Airedale V1.0 契約

新版以[整併契約](unified/README.md)與[OpenAPI 3.1](unified/openapi.yaml) 為準。只產生 `@airedale/airedale-client/unified`，兩個既有套件根入口凍結於 `253adb7`。根目錄執行 `node contracts/verify.cjs` 驗證歷史回歸及新版正反例。U1-03 已掛載 32 個本機操作（`local`），其餘 137 個 HTTP 操作與 1 個外送 Webhook 仍為 `planned`。詳見[本機掛載狀態](unified/README.md#u1-03-本機掛載狀態)。掛載狀態不代表實站可用。

## 舊版跨專案契約回歸索引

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

## R2 Collie 操作表

[OpenAPI](collie/openapi.yaml) 的 WorkspaceAdministration 共 53 個操作。[合成正例](collie/examples.yaml) 以 schema 名稱索引，[驗證](collie/verify.cjs) 由根目錄 `node contracts/verify.cjs` 執行。P 為 `/api/v1`，O 為 `P/organizations/{organizationId}`，W 為 `P/workspaces/{workspaceId}`。下表的「清單／單筆」對應集合 GET 與附加指定 ID 的 GET。

| 範圍 | 方法與路徑 | 操作限制 |
| --- | --- | --- |
| 本機與 OIDC | POST P/auth/local、P/auth/oidc/start、P/auth/oidc/callback | 僅這三個操作免 Bearer。OIDC 限預設供應者，回呼以交易綁定的 issuer、subject 辨識，拒絕失效或重用的證明 |
| 本人 | GET P/me、GET／DELETE P/auth/session | 登出撤銷目前工作階段 |
| 組織 | GET／POST P/organizations、GET／PUT O | 平台管理員建立、更名及啟停。首次建立管理員及預設組織只走受控命令 |
| 成員 | POST O/users、GET O/members 與 W/members、兩者加 /{userId} 可 GET／PUT／DELETE | 本機建帳限組織管理員。各層管理員可讀已核准候選人 eligible 的 ETag 後加入，禁止越組織枚舉與移除最後管理員 |
| 服務帳號 | GET／POST O/service-accounts、GET／PUT O/service-accounts/{userId} | 組織管理員啟停。服務身分不得互動登入、管理成員或核准方案 |
| 工作區 | GET／POST O/workspaces、GET／PUT W | 選取後 GET W 重新驗權。組織管理員建立及啟停，不授予客戶原單權限 |
| 來源身分 | GET／POST W/external-accounts、GET／DELETE W/external-accounts/{accountId} | 限本人。依已授權連線確認來源實例及穩定帳號，拒絕同名或信箱推斷 |
| Token | GET／POST W/tokens、GET／DELETE W/tokens/{tokenId} | 本人限 api、cli 或巡檢，工作區管理員可為服務成員簽發 service。作用域取用途、成員與當前權限交集 |
| 範本 | POST W/templates、GET O/templates 清單／單筆 templateId | 工作區管理員發布新版本，建立工作區以 templateId 複製同組織政策快照。指令要檢查夾帶憑證，外部授權逐項重建，缺 AI 仍可人工接單 |
| 連線 | GET／POST O/connections、GET／PUT O/connections/{connectionId}、單筆加 /probe 可 POST | 組織管理員指定共用或專屬工作區。secretRef 僅為組織內密鑰 ID。探測限唯讀 |
| 連線授權 | GET／POST W/connection-grants、GET／DELETE W/connection-grants/{grantId} | 組織管理員逐工作區、連線、資源授權及撤權。工作區管理員僅能讀本區範圍。來源 Webhook 設定另依 R5 |
| 密鑰 | GET／POST O/secrets、GET O/secrets/{secretId}、單筆加 /rotate 可 POST | 組織管理員選內建值或外部參照，讀取僅回版本資訊 |
| 主金鑰 | GET P/master-key、POST P/master-key/rotate | 平台管理員指定受控版本，保留舊版解密能力 |

登入交易依瀏覽器及一次性交易隔離操作鍵。簽發成功只在首次回應傳送登入或 API 憑證，禁止快取與記錄。重送已兌換的 OIDC 證明回 401，重送已領取憑證的操作鍵回 409，不重發或儲存明文。管理操作先驗權再查收據。PUT、DELETE、探測與輪替使用單筆 GET 的強 ETag。DELETE 同步生效，回 200 recorded。撤權、停用或變更綁定即阻止舊工作寫入。

錯誤範例見 OpenAPI 的 Error400 至 Error503。跨組織存取、專屬連線授予其他工作區回 404，已知資源無權操作回 403，重名、最後管理員或重複綁定回 409，端點未核准回 422。錯誤訊息不得夾帶原始輸入。實際帳號驗證、跨租戶拒絕、撤權、輪替解密及稽核去敏仍須 V06 整合驗收。

## 後續擴充

機讀規格已涵蓋核心接單、控制及 R2 管理操作。各波先補齊其餘表單、列表、上傳、身分與管理 CRUD 的欄位及案例，再產生用戶端並行開發。R2 定義組織、身分與工作區；R3 定義報案人登入、公開報案、附件、草稿及巡檢；R4～R5 定義政策、來源設定及查詢；R6～R9 定義執行實例管理、修復、驗證與案例關聯。變更同批更新契約、樣本、驗證及消費端。

## 管理及產品操作契約

下表保留跨批設計摘要，已實作的 R2 契約以上方操作表及 OpenAPI 為準。O 表示 `/api/v1/organizations/{organizationId}`，W 表示 `/api/v1/workspaces/{workspaceId}`，T 表示 `W/tickets/{ticketId}`。列表可帶 cursor、limit，回傳 items 與 nextCursor。寫入沿用操作鍵、版本和錯誤規則。回應省略憑證原文。

| 服務與方法 | 必要輸入及操作 | 授權及例外 |
| --- | --- | --- |
| Collie POST O/workspaces | slug、name，可選 templateId | 組織管理員，重名 409，範本不授權 |
| Collie PUT W/members/{userId} | roles 清單 | 工作區管理員，越組織 404，不可移除最後管理者 |
| Collie POST O/connections | name、kind、endpoint、secretRef | 組織管理員，未核准端點 422 |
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
