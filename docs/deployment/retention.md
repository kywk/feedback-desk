# R10 T25 Q61 保存契約 v1

基準 058d203275fcfe4ca75a39bf7f3b7fca44c3848b。依[儲存規格](../architecture/storage-operations.md)。以下是平行開發契約，正式掛載及 V22 另驗。

## 寫入與信任邊界

各服務只寫 services/<服務>/internal/retention/，只用本庫應用角色與交易內 RLS。各自提供 Register(m *http.ServeMux, pool *pgxpool.Pool)（Receiver 另注入受控驗權與持久儲存）。PM 負責正式入口、V1、指紋、根契約及排程組裝。apps/collie-web/src/retention/ 只接 Collie 同源 API，匯出 RetentionPanel.vue，props workspaceId、token 字串。切換工作區或登入時丟棄舊狀態。禁止持久化 token 或預覽憑據。不得從 Web 直連 DMZ。

- Collie 與 Airedale 各站 /api/v1/workspaces/{workspaceId}/retention，Authorization Bearer 使用本站真人 session，逐次驗有效組織、工作區與成員 admin，拒 API token、僅平台權限與跨區。caseId 分別是 ticket UUID、report UUID。只依本地資料保留，不跨庫傳播。
- webhook-receiver 使用獨立內網 /ops/v1/routes/{routeId}/retention，限受控管理身分且授權該 route，拒 Webhook、消費者及普通登入。caseId 是 delivery UUID，無原單映射。V1 禁改 envelope 且無政策、保留及清理稽核表，需 PM 核准另設持久控制與受限清理能力，未接通拒執行。
- 工單、正式留言、方案、核准、收據長期。audit 365 天、analysis 180 天、artifact 90 天、runner 1 天。追加表及外部物件未有安全刪除能力時只統計，禁止假報已刪。Runner 由執行端管理。
- Collie log 30 天，清除已結案且任務與嘗試均終止、無收據的失敗或取消嘗試之 output，依 ended_at 計，保留成功成果與追溯。Airedale upload 依 uploads.expires_at 清未認領且無引用的暫存，需實體刪除確認。Receiver webhook 7 天，限已 ACK 且已過 expires_at，清原始暫存，保留去重及收據。未決、隔離及保留案件跳過。
- 期限取工作區 retention_rules、組織 retention_defaults、上述預設，依序優先。enabled 僅控制定期清理，預設 false，手動另需預覽確認。排程每次重驗目前授權與啟用，未組裝不自動執行。

## JSON

以下路徑接在上述根路徑後。200 JSON，no-store。寫入帶 Content-Type application/json 與每次全新 Idempotency-Key（1～128 可見 ASCII），重播 409。時間 RFC3339 UTC，days 為整日，null 表長期或依個別到期時間。bytes 為邏輯用量，陣列無值回 []。各站只列本地適用類別。

GET 根路徑回傳格式如下（示意一類）。

~~~json
{"categories":[{"category":"log","days":30,"enabled":false,"count":2,"bytes":84,"cleanable":true}],"holds":["案件UUID"],"audit":[{"action":"retention.execute","actorId":"UUID","target":"UUID","at":"2026-12-20T00:00:00Z"}]}
~~~

- PUT /policy 傳 {"category":"log","days":30,"enabled":false}，限可清類別，1～3650 天，upload 固定 null。PUT /hold 傳 {"caseId":"UUID","held":true}，false 解除。兩者回 {"ok":true}。
- POST /preview 傳 {}，回 {"previewId":"不透明隨機字串","expiresAt":"2026-12-20T00:05:00Z","items":[{"category":"log","id":"UUID","caseId":"UUID","bytes":42}]}。預覽不刪資料。最長 5 分鐘。
- POST /execute 傳 {"previewId":"原值"}，Web 明示清單並二次確認。回 {"items":[]}，同預覽項目格式，列實際清理項。綁操作者、範圍、政策、保留與候選版本，交易重查，過期、異動或已用回 409，重新預覽。記錄操作及逐項稽核，不含原文、金鑰或預覽憑據。
- 400 格式、401 未登入或過期、403/404 無權或不存在、409 衝突、503 未可用。錯誤 JSON 至少含 code，Web 依 HTTP 狀態處理。

## Collie 組裝補充

GET 另回 organizationPolicy（同 policy 輸入格式）、workspaceOverride 與 canManageOrganization 布林。PUT /organization-policy 同 /policy，另需同組織有效 admin。工作區設定優先。定期需部署指定 COLLIE_RETENTION_INTERVAL（Go duration，至少 1m）、COLLIE_ORG_ID、COLLIE_WORKSPACE_ID、COLLIE_RETENTION_USER（有效真人工作區 admin UUID），且有效政策 enabled。每輪重驗，啟動不立即執行。未設間隔停用。

Collie 每批最多 500 筆，仍有候選時重新預覽。audit 列最近 100 筆保存操作。log 用量計入失敗與取消的非空輸出，只有已結案且工作、任務都終止的安全子集可清。現有 Agent 一般只在完成時寫結果，故實站可能沒有候選。此入口不會刪除成功輸出或外部物件。
