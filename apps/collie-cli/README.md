# Collie CLI

從儲存庫根目錄執行 `pnpm --filter @airedale/collie-cli test` 建置並跑回送測試。建置使用根目錄已鎖定的 YAML、Ajv 與 ajv-formats，將公開契約的指定操作與驗證器打包。契約變更後需重新建置。

執行 `dist/index.js --help` 查操作與必填欄位。每次只執行一個 OpenAPI operationId。設定 `COLLIE_URL` 為可信任的 HTTPS 原點，本機 HTTP 限 127.0.0.1 或 [::1]。從管線傳入一個 JSON 物件，最多 1 Mi 個字元。路徑、查詢與標頭參數放最外層，請求內容放 `body`。成功輸出 JSON，含 status、data 及契約要求的 etag。失敗退出碼為 1。

## 登入與工作區

在停用命令追蹤的 Bash 子殼層中，將登入 JSON 經標準輸入交給下列命令。輸入含唯一的 `Idempotency-Key` 與 `body.login`、`body.password`。fd 3 專供私有管線接收權杖，CLI 不存檔。請勿將憑證寫進參數、歷史或日誌。

```bash
(
  set +x
  COLLIE_TOKEN=$(dist/index.js loginLocal 3>&1 >/dev/null) || exit 1
  export COLLIE_TOKEN
  dist/index.js listOrganizations </dev/null
)
```

後續命令在同一子殼層使用 `COLLIE_TOKEN`。以 organizationId 執行 listWorkspaces，以 workspaceId 執行 readWorkspace、readWorkbench 或 listVisibleSources。管理員用 listSources、readSource 查綁定，createSource 需要 connectionRef、projectRef、mode、trigger、permissions。updateSource、deleteSource、importSource 使用 readSource 回傳的 etag。登出用 readSession 取得 etag 後呼叫 logout。

## 接單與補件

- createTicket 傳 workspaceId、Idempotency-Key 和 body。內建單填 summary、description。外部參照只填 connectionId、externalId、sourceRevision。查證失敗不轉建內建單。
- 202 表示受理。以 data.resourceId 作 ticketId，連同 workspaceId 交給 readTicket。listTickets 可帶 sourceKind、connectionId、limit、cursor 等條件。listMessages 查留言。
- postMessage 使用 readTicket 的 etag 原值，保留雙引號。下列為輸入格式，請替換識別碼、版本及操作鍵。

```json
{"workspaceId":"<工作區 UUID>","ticketId":"<工單 UUID>","Idempotency-Key":"<唯一操作鍵>","If-Match":"\"v1\"","body":{"body":"補充重現步驟","visibility":"public"}}
```

操作鍵使用無空白的可見 ASCII。重送同一操作沿用原鍵、版本及內容。遇 409 或 412 先核對現況。CLI 不自動重試或跟隨重新導向。輸出會省略 webhookUrl，仍須保護查得的工單及留言。

## 追蹤與人工處理

- 用 workspaceId、ticketId 查 listTicketEvents、listTicketJobs、listTicketReceipts。三者支援 limit、cursor。工作可加 eventId、state，收據可加 operationId。也可只用 workspaceId、operationId 呼叫 readOperation。結果不明先對帳。
- controlTicket 與 acceptTicket 沿用上方補件的外層欄位，替換 body。先查 readTicket 的 allowedActions，執行時服務重新驗權。指派用 `{"action":"assign","userId":"<UUID>"}`，不會停止 AI。接手用 `{"action":"takeover"}`，交回用 return_ai，分析用 analyze，暫停用 pause。
- close、reopen（限內建單）、cancel、reconcile 在 action 外必填 reason。approve、reject 另需 planId、planRevision、policyRevision。報案人驗收用 acceptTicket，body 填 outcome（resolved、unresolved、help）及選填 comment。
- 用工作中的 taskId 與 workspaceId 查 readTask。取消前確認目標，cancelTask 傳這兩欄、任務本身的 If-Match、Idempotency-Key 和 `{"reason":"人工接手"}` 作為 body。cancelling 仍須追蹤至停止。

## Agent 管理與配對

工作區管理員以 workspaceId 查 listAgentRegistry。registerAgentProvider 用既有 grantId、protocol 登記提供者，defineAgent 指定 role、providerId、capabilities、instructionRevision。兩者都帶 Idempotency-Key，不傳提供者金鑰。

1. 外部 Agent 用定義 id 呼叫 readAgentDefinition，將 etag 原值放入 If-Match。issueAgentPairing 另帶 workspaceId、id、Idempotency-Key 與 body 的 instanceName、concurrency。
2. 發碼和交換都須預先接好 fd 3 私有管線，交給受信任的接收端。首次發碼只在 fd 3 寫出原始配對碼，標準輸出回傳 data.resourceId。原鍵重送不補發配對碼。
3. 十分鐘內將 resourceId 作為 instanceRef，與 code 一起放進 body，透過標準輸入呼叫 exchangeAgentPairing。此命令不傳工作階段權杖，只在 fd 3 寫出原始 credential。不要合併到一般輸出或記錄管線內容。
4. 遺失憑證時用實例 id、workspaceId 查 readAgentInstance，帶回該實例的 If-Match 呼叫 revokeAgentInstance，再以新名稱配對。

## 分析與程式庫

- readAnalysisPolicy 取得 etag 與 data.policy。replaceAnalysisPolicy 用該 If-Match，將完整政策放入 body，costLimit 保留十進位字串。
- listRepositories 查清單。createRepository 帶 Idempotency-Key 與完整設定，成功回 201。readRepository 另帶 repositoryId。replaceRepository 使用單庫 etag 作 If-Match，body 傳完整 data.config，含全套規則。遠端庫只用無憑證的 HTTPS 或 SSH 位址及 grantId。
- readAnalysis 帶 workspaceId、ticketId，結果含能力、缺項與可見審查歷史。分析、核准及退回沿用 controlTicket 與 readTicket 的 etag。分析內容限內部查閱，請勿轉貼至公開留言或一般日誌。

## Jira 與 GitLab 來源設定

組織管理員用 createConnection、readConnection、updateConnection 管理連線。輪替時以最新強 ETag 作為 If-Match，保留 name、endpoint、enabled，替換 secretRef。輪替會撤銷相關工作區授權並停用綁定。用 grantConnection 授予精確專案與動作，再由工作區管理員重新啟用。撤權用 readConnectionGrant 取版本後執行 revokeConnectionGrant。

以 listConnectionGrants 查工作區有效授權。以下是 createSource 的合成 body，外層另傳 workspaceId 和 Idempotency-Key。

```json
{
  "connectionRef": "01900000-0000-7000-8000-000000000001",
  "projectRef": "DEMO",
  "native": {
    "deployment": "jira_cloud",
    "ingress": "receiver",
    "verifySecretRef": "01900000-0000-7000-8000-000000000002"
  },
  "mode": "hybrid",
  "intervalSeconds": 300,
  "trigger": { "kind": "label", "value": "needs-analysis" },
  "permissions": { "level": "comment" },
  "filters": {},
  "enabled": true
}
```

updateSource 外層使用綁定 connectionId 與 If-Match，body 移除 connectionRef、projectRef。部署固定，通知密鑰輪替只換綁定專用 verifySecretRef。改用 api 時 native 只留 deployment。capabilities 僅供讀取，缺值禁止回寫。

服務端以 COLLIE_NATIVE_GRANTS 提供可信 JSON，鍵為 grant UUID，值含 endpoint、secretRef、deployment、verifySecretRefs 陣列及選填的 capabilities（最近探測的 SourcePermissions）。只放 ID，不放密鑰原文。每個驗證 ID 限單一授權。direct 使用 COLLIE_PUBLIC_ORIGIN，receiver 使用 COLLIE_RECEIVER_ORIGIN，均須 HTTPS 原點。設定在建立及更新時核對，探測結果變動後須重新套用綁定。probeConnection 只檢查連通性。

## 共用案例、部署驗證與邀驗

用 workspaceId、ticketId 呼叫 readResolution。以下三個操作都帶原單的這兩欄、該次投影的 etag 原值作為 If-Match，以及唯一的 Idempotency-Key。202 僅表示受理，請回查 readResolution 確認進度。

- changeCaseLink 的 body 用 action 指定 create 並附 title，或指定 confirm、release 並附 caseId。
- verifyDeployment 傳 planId、environmentId 與 mode。inspect 核對部署，whippet 要求實測，manual 另附人工佐證物件 manual。
- inviteAcceptance 傳通過驗證的 planId、environmentId、evidenceDigest 及核准公開的 summary、version、steps。報案人仍用 acceptTicket 回應。

各操作的 body 見[合成範例](../../contracts/agents/r9.examples.yaml)的 Link、Verify、Invitation。
