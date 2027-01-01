# Airedale CLI

唯一執行檔為 `airedale`，建置後可直接執行 `apps/airedale-cli/dist/index.js`。
使用 Node 26.15.x、pnpm 12.31.0，在已安裝固定依賴的工作區根目錄執行下列命令。
測試使用合成資料與 HTTP 回送替身，暫存目錄須在本次工作區的隔離目錄內。

```sh
unset GOROOT
make build-airedale-cli
pnpm --filter @airedale/airedale-cli run typecheck
pnpm --filter @airedale/airedale-cli test
```

建置從[統一契約](../../contracts/unified/README.md)取操作、權限、路徑、輸入和回應。
契約或掛載狀態異動後須重建。執行 `airedale help` 查清單，`airedale help switchWorkspace` 查個別結構。
`local` 表示本機已掛載路由，實際權限由服務逐次重驗。`planned` 尚未掛載，CLI 會在 stderr 提醒，
仍向指定站點送出契約請求，供隔離測試使用。兩者均不代表實站驗收通過。

## 登入前查詢站點能力

契約標為 `local` 並重建後，可用空物件查詢。即使已設定權杖，也不會送出認證。

```sh
echo '{}' | AIREDALE_URL=https://airedale.example airedale readClientCapabilities
```

命令只送一次 `GET /api/client-capabilities`。從 `data` 查看協定主版、登入方式、可用功能與最低用戶端版本。
若回 404，視為舊站，勿推測能力或送出密碼。既有 v1 命令保留，查詢不會自動降版或開放尚未掛載的 Duke 操作。

## 外部來源與案例

工作區成員用 `listVisibleSources` 查詢可見來源。管理員用 `listSources`、`createSource`、`readSource`、`updateSource`、`deleteSource` 及 `importSource` 管理綁定。更新、撤銷及歷史匯入使用 `readSource` 的 ETag。歷史匯入只登記區間，不觸發初判。以回傳的 operationId 呼叫 `readOperation` 查收據。

開發者用 `readResolution` 取得原單 ETag，再以 `changeCaseLink` 建立、確認或解除關聯。重試須沿用原 Idempotency-Key、If-Match 及內容。外部留言收據若為 `sent_unknown`，只做對帳，勿換鍵重送。

## AI 初判

工作區管理員可用 readAgentProvider、listAgentCatalog 查核服務，並用 readAgentRules 依 role、phase、state 讀取規則。readBudget 與 readAnalysisPolicy 分別提供預算和政策的 ETag，替換時傳回對應的 If-Match。工程師用 readAnalysis 查閱目前輸入的結果與缺口。查無初判時可繼續人工處理。試跑與派工可能連線至核准的服務，隔離驗證只用本機合成服務。

## 登入與工作區

設定 `AIREDALE_URL` 為可信任的 HTTPS 站點原點，HTTP 僅供本機回送。
執行 `airedale interactive` 後依序輸入命令，在 JSON 提示輸入單一物件，空白表示 `{}`。

1. 用 `loginLocal` 輸入帳號及隱藏的密碼。以 `listOrganizations` 查組織，
   再以 `listWorkspaces` 傳入 `organizationId`。可用 `readWorkspace` 查可見工作區。
2. 用 `readSession` 取得強 ETag。執行 `switchWorkspace`，保留原值的雙引號，
   本文僅含 UUIDv7 的 workspaceId。以下為合成輸入。

   ```json
   {"Idempotency-Key":"switch-01","If-Match":"\"session-1\"","body":{"workspaceId":"01900000-0000-7000-8000-000000000002"}}
   ```

3. 成功即撤銷舊憑證，互動模式改用記憶體中的新憑證。用 `readPrincipal` 核對組織與工作區。
   切換失敗會清除互動模式的目前憑證。切換前取得的版本與資料不可直接沿用。
4. 登出前再讀 `readSession`，把最新 `If-Match` 交給 `logout`。`exit` 只離開程式。

批次命令從 stdin 讀 JSON，最多 1 Mi 個字元。路徑、查詢、`Idempotency-Key` 與 `If-Match`
放最外層，本文放 `body`。一般 API 由秘密管理工具注入 `AIREDALE_TOKEN`。
`loginLocal`、`switchWorkspace`、`issueToken`、`startPublicReport`、`createPublicTicket`、
`issueAgentPairing`、`exchangeAgentPairing` 批次執行須加 `--credential-fd3`，
由呼叫端預接 fd 3 私有可寫管線或 socket 接收原始憑證或配對碼，無換行。
切換後由呼叫端換掉舊權杖。不得將機密放入參數、歷史、一般輸出或日誌。
管理權不授予原單讀取權，服務身分不可切換真人工作階段或核准。

## 報案與處理

`createTicket` 已在本機掛載，直接報案使用內建來源。其他操作的掛載狀態請查 `airedale help`。下例使用合成資料。

```sh
echo '{"workspaceId":"01900000-0000-7000-8000-000000000002","Idempotency-Key":"report-01","body":{"summary":"測試","description":"合成案例"}}' | airedale createTicket
```

- 外部參照的 body 僅含 connectionId、externalId、sourceRevision，失敗不可另建內建單。
  公開流程用 `startPublicReport` 換報案憑證，再用 `createPublicTicket` 換限單憑證，不得列舉。
- 成功輸出 status、data 及可用的 etag。202 只表示受理。用 workspaceId、ticketId 查 `readTicket`，
  按 allowedActions 和原單版本執行 `supplementTicket`、`postMessage` 或 `acceptTicket`。
  求助用 outcome=help，工程師接手用 `controlTicket` 的 action=takeover。真人指派不解除暫停。
- `upload` 接受 workspaceId、file、mediaType，整檔讀入記憶體後計算 SHA-256，
  分三步上傳。下載用 `downloadAttachment` 另給 file，限新檔，權限 0600。中斷後勿用殘檔。
- 需要操作鍵時，省略會產生新鍵。需重試請事先指定並保留原鍵、版本和本文。
  CLI 不自動重試或跟隨重新導向。409、412 或結果不明時先查現況與 `readOperation`。
  回應可能含私人資料和租約資訊，僅交給授權接收端。

## 報案 MCP 和領件 MCP

`airedale mcp-config report` 和 `airedale mcp-config claim` 分別輸出一份 HTTP 設定範本，
用戶端須支援環境變數代換。亦可直接執行下列 operationId，將 JSON-RPC 物件放入 body。
兩種憑證分開注入，均不回退使用一般 API 權杖。MCP 不加 HTTP 操作鍵或版本標頭。

| 命令 | 路徑 | 憑證 | 權限與行為 |
| --- | --- | --- | --- |
| reportMcp | /mcp | AIREDALE_REPORT_TOKEN | api 或 cli 權杖需 mcp scope。`tools/list` 依授權列出報案工具，`tools/call` 逐次驗權。 |
| claimMcp | /api/v1/agents/claims | AIREDALE_CLAIM_TOKEN | 探索與呼叫逐次驗證配對實例，僅開放指定實例定義的 synthetic_pm 測試任務。 |

可用 `issueToken` 指定 userId、kind、scopes、expiresAt，service 不可取得 mcp。
讀取工具另需 tickets:read，寫入工具另需 tickets:write。操作既有原單須通過原單授權。
`create_ticket` 僅限直接報案，留言限公開，
寫入參數帶 idempotencyKey，異動既有資源加 ifMatch。

```sh
echo '{"body":{"jsonrpc":"2.0","id":1,"method":"tools/list"}}' | airedale reportMcp
```

管理員用 `readAgentDefinition` 的版本執行 `issueAgentPairing`。
實例以 resourceId 作 instanceRef，與一次性 code 一起交給 `exchangeAgentPairing`，
交換時不傳工作階段權杖。領件只接受 task_list、task_claim、task_heartbeat、
task_tool_call、task_submit，須按契約帶嘗試、租約及操作鍵。合成任務不授予正式工具，
task_tool_call 會遭拒。每 20 秒以原 attemptId 和 leaseToken 續租，遭拒或到期立即停止。
提交取得 validating 收據僅表示待驗證。失聯時不可換鍵重送或重新執行。
Bridge 用原實例憑證向同站回報清理，沿用 releaseRef 作操作鍵。
202 reconciling 只代表已受理，須另行查證停止與回收。
