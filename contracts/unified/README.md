# Airedale 整併契約

[OpenAPI 3.1](openapi.yaml) 定義 Airedale 契約 2.0.0 的 v1 與 v2 路徑、`webhooks.ticketStatus` 與 `x-events`。波次 `x-wave` 表示預定開始供應的階段。依 [U 任務卡](../../docs/tracking/tasks/U.md) 與 [E01～E12](../../docs/tracking/acceptance-u.md) 分波驗證。

## Duke A1–A5 契約

[ADR 0030](../../docs/adr/0030-duke-contract.md) · [新操作清單](duke.tsv) · [CLI](../../apps/airedale-cli/README.md)

既有 229 項和新增 59 項 HTTP 操作皆已掛載。登入前以 `GET /api/client-capabilities` 查詢，不帶 Bearer，不快取。未設定 OIDC 與桌面發行者時，回應如下。

```json
{"protocolMajor":2,"loginMethods":["local"],"features":["receiptLookup.v1","thread.v1","followUp.v1","events.v1","artifacts.v1","feedback.v1","review.v1"],"minimumClientVersion":"1.0.0"}
```

設定 [HTTPS 發行者](../../deploy/v1/RENDER.md) 後才公布 `desktopGrant.v1`。主版不符、404 或缺少必要能力時，停止相關寫入。能力清單不授予個人權限。保留 1.0.0 為最低用戶端版本，實際呼叫仍須確認業務主版與功能。

1. 桌面以 S256 和一次性 state 開啟 `/oauth/authorize`。瀏覽器在 `/desktop/authorize` 登入、核對帳戶及裝置，再明示同意或拒絕。一般回應為 303，同源授權頁指定 `Accept: application/json` 時改回 200 與 `redirectUri`，核對發行者與回呼後才導向。
2. 交易有效五分鐘。桌面核對 state、iss、精確路徑與 loopback 監聽位址，60 秒內以表單和原 verifier 向 `/oauth/token` 交換一次性授權碼。桌面會話一小時，僅能呼叫新版。切區會輪替憑證並保留裝置身分。撤銷須在最近 15 分鐘內完成認證。
3. 寫入帶 `Idempotency-Key`，更新另帶來源資源強 ETag。回應遺失時以原操作、目標、鍵查本人收據。操作查核不能判定為失敗時，不自動重送。串流採有限批次 SSE，重連帶 `Last-Event-ID`，每批重新驗權。409 或 410 時清除游標並重讀。
4. 成果摘要於寫入結果時收錄。其他檔案由可信來源在同一交易透過 `storeReviewArtifact` 寫入，不接受任意外部網址。內容支援單一位元組範圍。標註查詢的版本與 ETag 都符合才回 304。批次匯入失敗回傳從零起算的索引。

| 契約批次 | 操作數 | 使用限制 |
| --- | ---: | --- |
| A1 | 16 | 發現、真人會話、PKCE、裝置和選區。只允許精確 loopback 回呼。一次性代碼、瀏覽器交易與 OIDC 分開 |
| A2 | 20 | 責任、決策、原單、交付與查核。遺失回應後以原鍵查核，不自動重送 |
| A3 | 4 | 討論、去向與 SSE。內部留言無放行效果，事件只通知重讀 |
| A4 | 12 | 成果、版本、標註與已閱進度。背景不得成為回饋，匯入整批成功或零寫入 |
| A5 | 7 | 嘗試、租約、受理與執行。僅接受可信且綁定當次輸入的證據，心跳不構成受理 |

`duke.tsv` 供審查操作、權限、狀態、冪等與版本前提。先改 OpenAPI，再以 `node contracts/unified/duke.cjs` 輸出候選清單核對差異，最後執行 `make generate`、`make test-contracts check-generated`。舊版對照只套用原有路徑。結構驗證不能取代伺服器核對實際造訪、來源、可見性、錨點範圍與收據。

## W6-C 組織矩陣與群組凍結

基準 `3c7285af631ae855a57e6aa9652a8c24734d7d69`。[WA11、WA12](../../docs/tracking/acceptance-w.md) 新增 [7 項操作](sdlc-new.tsv)，共 229 項 HTTP 操作及 1 個外送 Webhook。以下路徑接在 `/api/v1/organizations/{organizationId}`，均已掛載於本機 API。沿用 W5 成員操作及其收據。

| 方法與路徑 | operationId | 輸入與 200 結果 |
| --- | --- | --- |
| GET /access-matrix | readAccessMatrix | 選填 search、groupId、workspaceIds、limit、cursor，回 AccessMatrix |
| GET /groups | listOrganizationGroups | 選填 search、limit、cursor，回 items（groupId、name、memberCount）及選填 nextCursor |
| POST /groups | createOrganizationGroup | name、userIds，回建立收據 |
| GET /groups/{groupId} | readOrganizationGroup | groupId、name、完整 userIds 與強 ETag |
| PUT /groups/{groupId} | replaceOrganizationGroup | name、userIds 全集，回替換收據 |
| DELETE /groups/{groupId} | deleteOrganizationGroup | 無本文，回刪除收據 |
| POST /group-receipt-lookup | lookupOrganizationGroupReceipt | 唯讀，本文帶 operation、target、idempotencyKey，回原收據 |

### B 與 F 如何讀矩陣

- 依 [RBAC](../../docs/architecture/workspace-rbac.md) 每次以人員工作階段重驗路徑組織的 orgAdmin，包含續頁、重播及對帳。拒絕平台管理權單獨存取、服務與 API 權杖。401 未登入，403 無權，404 跨租戶或不可揭露。逐區隔離 RLS，只讀授權資料，不切換憑證，不回案件及計數。GET 強 ETag 涵蓋身分、授權與投影，所有回應 no-store。
- 兩份列表 limit 為 1～100，預設 50。search 去頭尾空白後不分大小寫比對名稱子字串，人員另接受完整 userId。矩陣可交集群組，包含停用人員供查核。依 userId 或 groupId 升冪，不透明防竄改游標綁本人、組織、授權版本、篩選、欄序、頁量及末 ID，末頁省略 nextCursor。未知、空白、重複參數或無效游標回 400。換條件或視窗從首頁重取。
- F 用 listWorkspaces 選欄。workspaceIds 為單一逗號分隔參數，1～20 個相異同組織 UUIDv7。省略只載人員，workspaceIds 和 cells 均回 []。每頁回 organizationId、workspaceIds、items 及選填 nextCursor。每列 member 沿用 OrganizationMember，另有 groupIds 與依欄序逐區唯一的 cells。同一頁用一致快照。必要查詢失敗整頁 503。F 按 userId 與 workspaceId 核對，漏格、重複或錯序拒用整頁，視窗外及尚未取得的格顯示未載入。
- 每格 workspaceId、state、canManage 必填。區、人員或區內成員停用為 disabled，無成員或無直接角色為 none，僅 granted 帶非空直接 roles。群組不授權。canManage 只反映操作者在有效區有有效 workspace_admin，與目標角色分開。純組織管理員唯讀。有管理權且目標組織成員有效時才可切區換證、重讀單筆資格並走 W5，不能拿矩陣 ETag 寫入。

### 群組異動與對帳

- 名稱 1～128 字，trim 非空，組織內不分大小寫唯一。userIds 最多 1000 個相異同組織有效人員，空陣列清空。B 正規化 UUID 後拒絕重複值，跨租戶整筆拒絕。F 以單筆現況預覽增減，無差異不寫。三種寫入都帶 Idempotency-Key，替換和刪除另帶單筆強 If-Match，缺版本 428、過期 412 重讀確認。
- B 鎖內重驗後以本人、組織、操作、目標及原鍵查重，再驗版本。同內容同版本重播原收據，異體或名稱衝突 409。名冊、群組版本、差異稽核與收據同交易。刪群組不改直接角色。組織停用同步移除名冊與收藏、提升版本、撤員並使舊憑證失效，任一區或組織缺有效人類管理員則整筆回滾。復權不還原舊授權。
- 建立結果不明先重讀清單，再查 `{"operation":"createOrganizationGroup","target":"groups","idempotencyKey":"synthetic-1"}`。替換、刪除先重讀單筆，再以原 operationId 與原 groupId 作 target 查詢。原鍵只入查詢本文，不帶寫入標頭。即使群組已刪仍可查本人已提交收據。只回 receiptId、operation、target（建立回新 groupId，其餘回原 groupId）、status=committed。核對後重讀，查無或無法歸因保留待查，不自動重送。異動後清舊快照，失權清內容並丟棄晚到回應，鍵及收據不落地。

## W5-C 成員與對帳凍結

基準 `2bcc6ad2576f4ad82da1266f791848897f92379e`。[WA09、WA10](../../docs/tracking/acceptance-w.md) 沿用兩個範圍的八項成員操作，補兩項[唯讀查詢](sdlc-new.tsv)。共 222 項 HTTP 操作及 1 個外送 Webhook。W5-B 已掛載兩項查詢（`local`），主庫 V1 與驗庫指紋同步更新。僅可空庫新裝或同版復工，異版保留現場。

| 範圍與必要人員資格 | 既有操作 | 新增 POST（路徑接在範圍後） | 本文 operation |
| --- | --- | --- | --- |
| `/api/v1/workspaces/{workspaceId}` 選區一致的 workspace_admin | listWorkspaceMembers、readWorkspaceMember、putWorkspaceMember、removeWorkspaceMember | `/membership-receipt-lookup` → `lookupWorkspaceMembershipReceipt` | putWorkspaceMember 或 removeWorkspaceMember |
| `/api/v1/organizations/{organizationId}` 已選組織的 organization_admin | listOrganizationMembers、readOrganizationMember、putOrganizationMember、removeOrganizationMember | `/membership-receipt-lookup` → `lookupOrganizationMembershipReceipt` | putOrganizationMember 或 removeOrganizationMember |

### 候選與編輯

- GET `/members` 只列本範圍成員。工作區管理員以精確 userId 查 GET `/members/{userId}`，既有 MemberView 已回同組織有效候選的 userId、displayName、state=eligible 或現有直接角色。沿用此入口，不另開 member-candidates 或放寬組織名冊。授予管理權限人類。平台或組織管理權均不代替本區資格。
- F 用單筆 GET 的強 ETag，含 eligible 加入情境。確認前列範圍、人員、增減角色、撤銷權杖及交接風險。取消或無差異不寫。確認後帶 If-Match 與一次 Idempotency-Key，PUT 完整非空、無重複的五種角色子集，清空用 DELETE。409 核對管理員下限或鍵衝突，412 重讀再確認。寫後清舊快照、重驗本人並丟棄晚到回應。

### 收據與授權

- readOperation 依 operationId 查特定資源，無法用原鍵還原兩種成員收據。新查詢以 Bearer 人員工作階段重驗目前管理權，拒絕服務身分、跨區及額外參數。不帶寫入標頭或 URL 鍵。本文例如 `{"operation":"putWorkspaceMember","target":"01900000-0000-7000-8000-000000000001","idempotencyKey":"synthetic-1"}`，target 固定為原路徑 userId。200 僅回 receiptId、operation、target、status=committed，no-store。401 未登入，403 無權，404 查無或不可揭露。
- B 依 [RBAC R08～R11](../../docs/architecture/workspace-rbac.md) 沿用 replay／finish 與 onceGlobal／saveGlobal 的原操作者、範圍、操作、目標及原鍵索引。只查已提交紀錄，禁止建立新收據或回傳儲存的結果本文。寫入鎖內重驗，先判重播再驗版本，同鍵異體 409。撤權、版本、最後人類管理員保護、差異稽核與收據同交易，跨區停用任一失敗全回滾。
- F 斷線先重讀單筆現況，再按原範圍查本人收據並比對操作與目標。現況相同不能證明本次已提交。失權清除資料，查無或無法歸因保留待對帳，不自動重送、不持久化鍵或收據。

## W4-C 節點健康及異常

基準 `82e65691a75494ceb22eef36bf150a532a957b1a`。[WA07、WA08](../../docs/tracking/acceptance-w.md) 沿用兩項 GET，仍為 220 項 HTTP 操作及 1 個外送 Webhook。未選用維持舊回應。服務與 Web 已整合，實站健康觀測來源待驗。

| 操作 | 選用查詢 | 回應 |
| --- | --- | --- |
| readBoard | `include=health` 或 `include=responsibility,health`，順序不限 | AI 欄的 `health: NodeHealth[]`，每個可見 workflowVersionId 一筆。人工欄、無監控權或無可見版本省略。 |
| readOverview | `include=alerts` | 獨立的 `alerts: NodeAlert[]`，每區每版每節點至多一筆。只列可見 offline、partial_offline，含零卡。無監控權省略，查得無異常回 []，附加查詢失敗回 null。 |

### B 授權與聚合

- 依 [R03、R05](../../docs/architecture/workspace-rbac.md) 逐區重驗 runAccess 的人員 developer、來源、逐庫、節點綁定與實例可見性。管理權不授權監控。看板唯讀者可讀原卡，健康、異常命中及相關計數均不可洩漏。必要授權查詢失敗整份失敗。空值、未知或重複參數、重複項回 400。游標綁 include，強 ETag 涵蓋授權與所選投影，回應 no-store。
- 依[健康判讀](../../docs/architecture/workspace-hub.md)沿用 runs.go，批次依實際版本綁定去重實例。shared 標示共用池，reserved、capacity 取池占用與總量，available 排除離線與忙碌的名額。queued 只計本版節點未預留且可見的工作項目。禁用外部探測及模型呼叫。
- 篩選前統計負載。選用 health 且有權時，exception 將原失敗、警告與異常節點受影響的未完成卡去重聯集，再套搜尋。總覽異常不受 kind 或待辦分頁影響，不改任何待辦計數。

### F 呈現與追查

- 欄首、群組和平鋪列依 workspaceId、workflowVersionId、nodeId 對應，不以名稱配對或加總共用池。disabled、unconfigured、no_eligible 分別為停用、未配置、無可派實例。未知或過期顯示 unknown 與最後觀測，null 顯示未取得，期限到即撤下舊數字並重讀。busy 與排隊不觸發告警。保留人工流程。
- 總覽切區換證後重讀看板，重驗相符版本、節點與監控權，再由 listRuns 的 context 或 queued 定位。零卡仍保留節點摘要，無相符執行不得推定關聯。依 S 系列 Q50、Q58 分開服務健康、心跳和進展，保留停滯警示。失權清空並丟棄晚到回應。

## W3 本人工作總覽與收藏

基準 `d1bd5f396914a08354aff83581a087ace2bc3b02`。[WA05、WA06](../../docs/tracking/acceptance-w.md) 新增下列四項 [操作](sdlc-new.tsv)，路徑相對於 `/api/v1/organizations/{organizationId}/me`。共 220 項 HTTP 操作，均已由服務掛載，狀態為 `local`。保留既有 1 個外送 Webhook。

| 方法及路徑 | operationId | 輸入與結果 |
| --- | --- | --- |
| GET /overview | `readOverview` | 選填 kind、limit（1～100，預設 50）、cursor。回 WorkspaceOverview 及強 ETag |
| GET /favorites | `readFavorites` | 回有序 workspaceIds 與收藏集合強 ETag，無收藏回空陣列 |
| PUT /favorites | `replaceFavorites` | If-Match 只取自 readFavorites，另帶 Idempotency-Key。本文為 workspaceIds，最多 1000 筆，去重保留第一次，空陣列清空。成功回 FavoritesReceipt |
| POST /favorites/receipt-lookup | `lookupFavoritesReceipt` | 唯讀。本文為 `{"operation":"replaceFavorites","target":"me/favorites","idempotencyKey":"synthetic-1"}`，成功回同一收據。禁止將鍵放 URL 或新增寫入鍵 |

### B 授權與一致性

- 依 [R02、R06、R07、R11](../../docs/architecture/workspace-rbac.md) 限有效人員工作階段、已選組織與 active 成員本人。拒絕服務身分、指定他人、未知或重複參數。不可放寬 enter 或改選區。每頁在一致讀取交易內逐區隔離 RLS、角色與來源，舊憑證早於成員變動的區須換證。管理權和收藏不授予案件權。逐庫及原單拒絕列先排除，必要查詢失敗回 503，禁止部分成功。回應 no-store。
- 同一 asOf 下每個有效加入區只列一次。無案件權省略 pendingCount，具權無待辦回 0。total 等於所有 pendingCount 之和。kind 取 W2 首要責任六種值之一，只改 filteredTotal 與 items。沿用下方 W2 去重與排序規則。游標不透明且防竄改，綁本人、組織、授權版本、kind、limit 及末排序鍵。無效游標回 400，失權優先拒絕。末頁省略 nextCursor。W4 加入選填 include=alerts 與獨立 alerts，無監控權省略，異常不計入待辦。
- 收藏強版本含本人、組織、成員版本與獨立集合修訂。鎖內重驗所有目標，跨組織或失權全拒。撤員同步清收藏並升版，復權不還原。沿用組織收據機制，先驗權再比對原鍵、內容及版本，相同回原收據，不同回 409，新鍵缺前置條件回 428、過期回 412。偏好、修訂、稽核與收據同交易，偏好異動不撤角色憑證。

### 服務驗證

在 `services/airedale` 執行 `sh internal/api/test.sh TestHubPostgres TestHubScalePostgres`。前者驗 R02、R06、R07、R11 及收藏交易。後者用 1、10、50 個有效工作區，每區一張內建來源待辦，暖機一次後量 20 次。輸出 pgx 查詢次數（含交易及範圍設定）、回應本文位元組及處理時間 p50、p95。再於同區增卡，驗查詢次數不變與 51 件續頁。外部來源及網路延遲另驗。

### F 導覽與對帳

- listWorkspaces 取得名稱與角色，依收藏順序及未收藏有待辦區組側欄，零待辦仍能搜尋。依 workspaceId、workItemId、visitId 去重，換條件或游標失效清空重讀。頁間資料有變提示重新整理。waitingSince 為 null 顯示未知。
- 先處理草稿，取消留原頁。確認後清舊內容、丟棄晚到回應，readSession 取強版本，序列化 switchWorkspace，只進最後有效目的地。換證結果遺失回登入。核對本人、組織、工作區及角色後依 responsibility.target 重讀決策或工作項目，重驗造訪。返回只在記憶體保留定位與篩選。401 登出，403／404 清資料，412 重讀，服務失敗不可顯示零。
- 收藏成功重讀集合及總覽。結果不明先讀現況再查原鍵，只用 receiptId、operation、target、status=committed 歸因。404 或失權維持待查，不自動重送，不持久保存鍵或收據。

## W2-C 本區等我處理

基準 `e78adc245b686f508e4eb73cb375dde287f464dc`。[WA03、WA04](../../docs/tracking/acceptance-w.md) 只擴充 [readBoard](sdlc-new.tsv)，仍為 216 項 HTTP 操作及 1 個外送 Webhook。沿用 S 系列 Q36～43、[責任投影](../../docs/architecture/workspace-hub.md)與 [RBAC](../../docs/architecture/workspace-rbac.md)。服務與 Web 已整合。

### 查詢與相容性

| GET /api/v1/workspaces/{workspaceId}/board 的查詢 | 結果 |
| --- | --- |
| 省略參數或 `filter=all` | 原可見卡、原序、原格式。 |
| `filter=mine` | 原 allowedActions 非空，僅可接手仍列入。 |
| `filter=exception&search=AD-1` | 原失敗或警告與搜尋交集。 |
| `filter=requires_me` | 嚴格本人子集，依責任排序，維持舊卡格式。 |
| `include=responsibility` | 全部可見卡，只對有責任者加 responsibility。亦可搭配 mine、exception，不改原篩選及順序。 |
| `filter=requires_me&include=responsibility&search=AD-1` | 與搜尋取交集，每卡必有責任。 |

include 為單一 query 參數，採 form、explode=false，項目以逗號分隔。W2 只收 responsibility，空項、未知項、重複項或重複參數回 400。W4 起亦接受 health，見上表。缺少擴充能力時不可退回 mine 充當嚴格範圍。強 ETag 須反映本人、授權及所選投影，回應 no-store。

### B 的判定與排序

1. 每次先驗主體、組織、工作區及 developer／reviewer／viewer，再驗原單來源、各必要庫與最新造訪。管理權不授予讀卡權。失權者連搜尋命中、計數及相依提示都不可見。以同一快照批次判定全部和子集，每個 (workspaceId, current.workItemId, current.visit.visitId) 一卡，欄 count 等於篩後卡數。保留流程順序、空欄與舊欄規則。
2. 只取綁本次造訪、輸入與控制版本有效、現在有權回答的 pending 決策。核准只依必投規則列 required_vote。其他決策明確指定本人列 direct，已生效且明確轉給本人的升級列 escalated，單純提醒不算。排除已投、待查、停止未明、已解決、過期失效、共用候選及資格證據不足者。原單補件、未綁卡待辦及既有決策佇列沿用原入口。
3. 必投須本人有資格且輪到本人，計入有效票後存在能達標的合法投票組合，且所有達標組合都需要本人。依政策重驗現存資格、禁止自審、獨立審查與票序，人工審查另需 reviewer。指定一人只列該人，兩人任一皆不列，全取列兩位未投者，依序只列下一人。三取二已有一票且另外兩人皆可補足時，兩人都不列。資格撤回使原輪失效時不得縮小分母重算。
4. 以相異 decisionId 計 decisionCount，已知 waitingSince 最早者為首要目標，未知排後，同時或皆未知按 decisionId 升冪。決策優先於受派，AI 求助也須有明確決策。沒有本人決策才列直接受派本人且能推進的人工回覆 reply、執行 execute 或審查 review。回覆及執行重驗 developer，排除僅可接手、相依未滿、AI 執行、暫停、停止待查、完成與通知。
5. waitingSince 為該責任本次開始可處理的瞬間。指派、升級、輪到投票或解除阻擋才生效時，取該次生效事件。無可靠來源時同交易補記新事件，舊資料時間不明必回 null，不拿 updatedAt、決策開立時間或節點 enteredAt 代替。重新造訪不沿用舊責任。
6. requires_me 每欄與跨欄平鋪共用排序。P0／critical、P1／high、P2／normal（其他值同級）、P3／low 依序，同級按 waitingSince 時刻升冪，未知最後，再按 workspaceId、workItemId 字典升冪。P0 未知仍先於 P1 已知。節點停留另用 current.visit.enteredAt。

### F 的入口與重驗

看板和清單共用 BoardCard。首次進入等我處理的清單預設平鋪，合併各欄後依上列排序。無責任省略整個欄位，不從 assignee、候選、通知或 allowedActions 推估。例，同卡兩筆必投只計一卡，首筆如下。

```json
{"kind":"required_vote","waitingSince":"2026-12-27T01:00:00Z","target":"decision","decisionId":"01900000-0000-7000-8000-000000000081","decisionCount":2}
```

target=decision 用同區 readDecision(decisionId) 取問題與下一步，核對 summary.ref、binding、目前造訪與可用操作。單卡詳情從 readWorkItem 的 detail.pendingDecisions 列全部可見待決，可能含共用候選。target=work_item 則以同卡 current.workItemId 讀 readWorkItem，例如 `{"kind":"execute","waitingSince":null,"target":"work_item","decisionCount":0}`。時間未知顯示「未知」。

操作前重新驗權並使用對應資源的強 ETag 和冪等鍵。看板不能授權寫入。處理後重讀重算數量與首要目標，結果不明先對帳。切區、失權或版本過期清除舊內容並丟棄晚到回應。[合成正反例](examples.cjs)只驗參數與回應形狀。實際授權、搜尋、去重、時間及排序由 B、F 與獨立 QA 驗證。

## S9-01 通知與營運報表

基準 `6e02279`。依[產品 Q68、Q69](../../docs/requirements/ai-sdlc.md)、[視覺 V28](../../docs/requirements/ai-sdlc-visual.md)及[D12](../../docs/tracking/tasks/ai-sdlc.md)。[新增三項操作](sdlc-new.tsv)均已在本機掛載。相對路徑以 `/api/v1/workspaces/{workspaceId}` 為根。限本機合成資料，禁止正式外送。

| 操作 | 路徑 | 範圍 |
| --- | --- | --- |
| readNotificationPreferences | GET /notification-preferences | 成員讀 workspace、personal 與 effective。canEditWorkspace 供顯示，寫入仍重驗。 |
| setNotificationPreferences | PUT /notification-preferences | 管理員可設 workspace，成員只設自己的 personal。整份替換，personal 的 policy 傳 null 恢復繼承。 |
| listInbox | GET /inbox | 本人站內通知。依最近事件時間及 notificationId 倒序，cursor 與 limit 續頁，每頁重驗。 |

[既有操作](sdlc.tsv)無移除、改名或新增必填欄。readReport、readAudit、listNotifications 的 S9 選用擴充已在本機掛載。CLI、MCP、Bridge 不增權限。

### 偏好、合併與重播

1. PUT 帶 Idempotency-Key 與同一成員 GET 的強 ETag，涵蓋工作區預設、本人偏好和授權版本。先驗權再查鍵，同鍵同內容同預期版本回原 VersionOutcome，異內容 409、舊版 412、缺條件 428。狀態、版本、稽核、收據與 notifications.preferences_changed 同交易。結果不明查原收據並重讀，禁止盲重送。
2. personal 有值時取代預設，仍受強制政策與授權限制。依 topics、normal < important < critical 門檻篩選，站內必備，mutedUntil 前停額外提醒。Email、Teams、Slack、LINE Messaging API 及 Webhook 只保存偏好，externalEnabled 固定 false。禁止提供地址、憑證或任意收件人。未來外部僅限必要摘要與登入連結。
3. 依組織、工作區、事件來源與 eventId 去重，異內容拒絕並隔離。同一收件人、管道、原單、輪次、主題與待辦以首事件起算 [起點, 起點加 mergeSeconds) 合併，零秒逐筆。保留 notificationId、唯一 sourceEventIds、最高重要度與最後發生時間。重送不延長期限。首事件起達 escalateAfterSeconds 仍待處理才按節點備援逐級重驗，每一待辦每級一次，記 escalatedAt。不得代替核准、接手或結案。
4. createSubscription、readSubscription、revokeSubscription 沿用 U3 本人已驗證端點。listNotifications 可加 sourceEventIds，replayNotification 用清單強 ETag、原 eventId 與操作鍵。重播只查核原隔離通知，未知結果先對帳。notifyTicketStatus 沿用原摘要與簽章，不外露合併來源。入列、合併、升級、讀取、重播及送前逐筆重驗主體、工作區、來源、訂閱與端點，失權即停送並移除不可見內容，切區清空並丟棄晚到回應。

### readReport 與 D12 回放

沿用 [U8 統計口徑](../../docs/tracking/acceptance-u.md#u8-統計口徑)。includeSdlc=true 時另回 sdlc，省略或 false 維持原狀。依當前可讀來源先過濾，以事件發生時間、來源序號及事件識別穩定排序，去重後從事件及所指不可變版本、收據重建。期前事件只還原起點，按終點落入工作區 [from, until) 歸期。相同輸入及授權須得相同歷史，不重發通知、重扣額或觸發 AI。readAudit 的選用 sdlc 僅供管理員依授權查工作區內事件、項目、造訪與 Run 化名。

每列附 definition。次數與總量分母 1，平均秒數以完整起訖樣本數為分母，比率為 0 至 1。無證據時 numerator 和 value 為 null，零分母時 value 為 null，確知零保留。groupId 可指獲准節點、實例或技能版本。current 只列 asOf 當下可追查異常，與歷史期間及分母分開。

| 分頁 | 事件及分母 |
| --- | --- |
| delivery 交付效率 | 每輪首度全案交付計 completed，從受理及首次開工到交付分算前置與週期。逐節點計結束造訪耗時與退回次數。closed 只計來源結案，含逾期。 |
| human 人工介入 | 等待開始到解除按結束段平均，接手按有效接管事件計。 |
| agent 代理成效 | 每嘗試只取終局一次，成功與失敗分列，成功率分母為兩者合計，排除取消與待查。 |
| usage 使用量與成本 | 每計費嘗試取最終可信收據，累計 Token 不重複加心跳。按幣別分組列 costs，無費用收據仍列應計筆數。 |
| quality 開發品質 | 驗證通過占完成修復輪次。acceptance_passed 僅計明確驗收通過，分母為明確通過與未通過輪次，排除逾期、求助及未答。 |
| knowledge 知識與技能 | 每嘗試每技能版計一次使用，相關成功率以使用該版且成功或失敗的嘗試為分母。記憶按每次執行每版引用、提案採納及版本過期事件分計。 |

費用以百萬分之一幣別單位記錄。coverage = known / (known + unknown)，無應計嘗試回 null。knownMicros 只加已知金額，沒有已知紀錄回 null。totalMicros 僅在有應計嘗試且全數已知時等於已知小計。例如兩筆中一筆已知為零、另一筆未知，小計 0、涵蓋率 0.5、總額 null。

執行 `make generate test-contracts check-generated` 驗[合成正反例](examples.cjs)、掛載、對照與型別。S9-02、03 及 QA 另驗來源撤權、跨頁及重啟去重、升級競態、事件回放一致性、費用加總、六頁與異常追查。實站及外送待驗。

## S8-01 逐庫工程交付

基準 `abc181f`。依[產品 Q59～67](../../docs/requirements/ai-sdlc.md)、[視覺 V26、V27、V29](../../docs/requirements/ai-sdlc-visual.md)、[ADR 0015](../../docs/adr/0015-repository-access.md)及[D11](../../docs/tracking/tasks/ai-sdlc.md)。本波只定義合成三庫與受信任本機轉接器。[新增五項操作](sdlc-new.tsv)均已在本機掛載。路徑以 `/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/deliveries` 為根。

| 方法與相對路徑 | operationId | 接入規則 |
| --- | --- | --- |
| GET 根路徑 | readDeliveries | 取同一輪 DeliveryView 與強 ETag。未規劃可讀空集合。 |
| POST /plans | planDelivery | 真人或授權規劃者按需求版本列出全部必要項目與庫。新方案使舊裁決失效。 |
| POST /actions | actOnDelivery | 每次申請一列的一步。受理後查 requests 及 history。 |
| POST /decisions | decideDelivery | 真人核對完整證據與摘要後，分別決定全案、審查、合併或單一環境。 |
| POST /evidence | reportDeliveryEvidence | 限受信任本機服務身分查回原操作，核對平台收據與序號。Web 無權回報。 |

### S8-02 實作約定

1. [既有操作](sdlc.tsv)無移除或改名。listRepositories、readRepository、createRepository、replaceRepository 共用 config 的 EngineeringPolicy。寫入時 engineering 在 AnalysisRepositoryInput 頂層。未配置即拒絕工程操作。ruleVersion 固定 baseBranch、來源、路徑規則、相依、建置與測試設定。逐步取主體權限、代理實例、執行端、資料範圍及環境允許清單交集。設定識別由本機解析，禁止傳命令、密鑰、可用網址或任意路徑。供應商與執行端列舉只描述能力，禁止連線。
2. targets 按部署順序排列。dependsOn 為前置庫識別。服務驗證原單、需求版本、項目與庫配對唯一、相依無環、必要環境無遺漏。非開發項目沿用人工成果與來源驗收，不建立虛構 Run。全案核准後，每項每庫分配專用分支與隔離副本。規劃及執行均核對範圍。共用契約與結構可設 exclusive，重疊時警示、排隊或拒絕。整合核對實際差異、衝突、必要審查及相依測試，無法安全處理轉人工。修改、測試、提交、推任務分支、開 PR／MR 分別驗權，禁強推。
3. 每次讀寫、送前、收證及重播先驗身分、組織、工作區、來源與逐庫授權。服務從 DispatchContext 比對原單、項目、控制版本與造訪。代理再比對 S5 預留、綁定與受理收據，S6 原嘗試、租約、runRevision、停止查核，S7 當次有效規範、技能、記憶與 contextVersionId。交接不移轉執行權。接手、失權、結案、過期或撤銷即封鎖舊寫入。停用 AI 可由授權真人完成。
4. 四個 POST 均要求 synthetic=true、Idempotency-Key 及 readDeliveries 的 If-Match。版本涵蓋授權及全案證據。缺條件 428、過期 412、同鍵異內容或衝突 409。200 的 VersionOutcome.versionId 指本次記錄，revision 指新投影修訂。狀態、收據、稽核與 SdlcEvent 同交易，同鍵同內容同預期版本重播原收據。結果不明重讀 requests、原收據及 history。sent_unknown 只允許 reconcile 查回原 operationId，禁止重送。回報依原操作、逐庫目標、序號、平台收據及內容去重，拒絕跨庫、逆序或冒用。S6 停止、容量回收與副作用對帳未齊不得重派。
5. 執行中保留副本，等人釋放容量，失敗留診斷，待合併保留分支與成果。cleanupAllowed 由服務重算，不能信任回報值。驗收後到期再查歸屬、乾淨狀態、容量及未決操作，任一不明、有未提交變更或共用資源均不可清理。
6. 沙箱、開發、測試依授權自動執行，SIT 依政策，UAT 必須人工核准。合併與正式交付只查證真人操作，以裁決收據的 operationId 關聯，禁止自動觸發。逐庫核對 mergeCommit、建置提交、測試、產物摘要、實際部署版本、必要指紋及驗證證據。逐筆比對環境設定、真人資格、核准收據、操作及當前目標，禁止以單列或較早成功覆蓋缺證。
7. readResolution 回傳 S8 的 deliveryRevision。verifyDeployment、inviteAcceptance 仍用 readResolution 強 ETag，S8 方案必帶相同修訂，缺少不得退回一般驗證。驗證依既有 inspect、manual 或 whippet 流程逐環境收證。邀驗同交易重算全案 canInvite、version 所指的 deploymentDigest 與 evidenceDigest。外部只看核准摘要及步驟。acceptTicket 或原單來源另行驗收，來源另行確認結案。changeCaseLink 不轉授權。既有 Web、CLI 在後端掛載新欄位前不送，MCP、Bridge 無新增權限。

### S8-03 與 D11 驗證

- V26 每列以 target.expected.current.workItemId 和 repositoryId 定位，透過 history.actor 追溯真人或 Run。V27 依 git、ci_cd、acceptance 分頁，以 gaps 的原因、庫、項目與環境直達缺口。V29 分列 development、delivery、acceptance、source。只呈現獲授權的 allowedActions，失權整份清空並丟棄晚到回應。
- [合成正反例](examples.cjs)以 MEM-101 三庫 CI 通過但 member-db 缺 SIT 指紋阻擋邀驗，再驗補證、UAT 核准、真人正式交付、人工驗收及來源結案。另驗部分失敗、未知結果與副本保留。執行 `make generate test-contracts check-generated` 核對路由、狀態、收據、事件與產生碼。
- 本機服務與 Web 整合待 S8-02、03 及獨立 QA。JSON Schema 無法驗證跨列識別與摘要相等、真實權限、交易競態、時間或副作用次數。實站 Git、CI/CD、部署、來源與外送均未驗。

## S7-01 規範、記憶與交接

基準 `651ea0b`。依[產品 Q5、Q25～35、Q75](../../docs/requirements/ai-sdlc.md)、[視覺 V20～24](../../docs/requirements/ai-sdlc-visual.md)、[ADR 0027](../../docs/adr/0027-project-memory.md)、[交接與失效](../../docs/workflows/ai-sdlc.md)及[D09、D10](../../docs/tracking/tasks/ai-sdlc.md)。[新增 12 項](sdlc-new.tsv)均已在本機掛載，供 Web 與 API 本機合成驗證。不得呼叫正式服務、模型、Git 或外部工具。

路徑相對於 `/api/v1/workspaces/{workspaceId}`，執行 id 為 S5 ClaimReservation.runId。每列 POST 均帶同列 GET 強 ETag 作 If-Match 及 Idempotency-Key。讀取與成功回應均禁止快取。

| 讀取與版本來源 | 寫入 | 使用方式 |
| --- | --- | --- |
| GET /rules · readRules | POST /rules/preview · previewRuleChange，POST /rules/apply · applyRuleChange | 比較各版本與獨立庫內來源。以 inspect 選節點與實例試算，變更則分次預覽及確認。 |
| GET /memory · readMemory | POST /memory/proposals · proposeMemory，POST /memory/reviews · reviewMemory | q 限縮查詢。預設 view=search，審查另取 view=review 的 ETag。 |
| GET /markdown · listMarkdownSources | POST /markdown/export · exportMarkdown | 限授權真人選一個可見版本，回傳 JSON 內的 Markdown 文字與收據。 |
| GET /runs/{id}/context · readRunContext | POST 同路徑 · supplementRunContext | 查歷次清單，以 baseVersionId 與補充引用另做評估，保留當次實際版本。 |
| GET /runs/{id}/handoff · readRunHandoff | POST 同路徑 · recordRunHandoff | save 保存結構化交接，rebuild 由服務端重建，兩者都不變更執行權。 |

### S7-02、S7-03 接入約定

1. **五層規範與 S3 資格**。組織管理員維護 organization，工作區管理員維護 workspace、stage、role，獲授權項目負責人維護 work_item 並附 expected。下層只能補充或收緊。未選實例仍可人工維護。執行前另讀程式庫根與適用目錄的 AGENTS.md，保留版本，不覆寫。create、import 只建待審版本，approve、reject、revoke 各自預覽。inspect 只讀試算，不可套用。預覽綁操作者、工作區、內容、節點、實例、草稿及來源版本，衝突或必要內容放不下即停並轉人工。確認只送 previewId 與 confirmed=true，逾期或影響改變須重新預覽。
2. 核准同交易以同組織、工作區及 versionId 建立 workflow_resource_versions 的 rule / active 資格。階段用 S3 草稿 ruleVersionIds 選版，重新驗證發布，既有快照不可改。撤銷改 revoked，立即阻擋舊使用，禁止以同名新版替換。S5 認領及送前重驗規範、角色、技能、預算與來源。ClaimView.contextBlockers 非空時禁止新預留，已在途者走 S6 阻寫及查核。新預留成對記錄 ruleVersionIds、contextVersionId，與實例、綁定、技能、嘗試和清單同交易。舊回應可省略兩欄。
3. **提案與追溯**。工單背景、項目進度、單次 session 暫存及交接按各自範圍自動整理。長期記憶分專案決策、領域規則與工程經驗。新增、修改、取代、撤銷及標疑附同單 expected、runId、證據、理由、衝突和未決事項。標疑可暫停引用並待重新確認。退回後以 previousProposalVersionId 建新版。審查依 proposalVersionId 及 revision 核對原文、差異、目標與影響，限真人核准、修改後核准、合併、退回或拒絕。合併保留所有來源。核准才建立正式版本，記最後驗證時間、審查與取代關係。跨區預設隔離，提升組織共用另驗組織管理員及每個來源。
4. [既有四項知識操作](sdlc.tsv)保留 U 型別，S7 版本化審查由 /memory 提供，沿用同一授權與知識歷程。不得從 U 入口繞過人工審查。規範 Markdown 走 import，記憶 Markdown 放入提案 change.markdown，均視為未受信文字。匯出只取有效規範、正式記憶或可讀交接。Git 同步留待另行預覽、授權及 PR／MR 審查。CLI、MCP、Bridge 無新增權限，未移除操作。
5. **輸入與預算**。每節點以 budget 調整 Token 上限及六類配額。32,000 與規範、角色技能、任務、記憶知識、成果程式碼、預留各 15／15／25／20／20／5％僅為示例。服務驗合計與上層限制，計算分類用量及總數。必要規範、授權、技能、任務及必要前階段成果先載入，不能截斷，超量回 blocked 與 required_overflow 並求助。按需查已確認記憶及獲准歷史工單，預設排除其他 Agent 完整紀錄。補充後不得原地修改、直接續跑或重派。
6. **D09 重建**。結束、暫停、轉派或切換工作階段前保存 HandoffContent。人讀與機讀共用同份資料。中斷先核對 readRun 的原嘗試、預留、runRevision、最近有效進度、檢查點、外部收據與 latestEvidenceId。無可信證據保持待查。重建只用仍可讀引用，不能由客端指定證據或補造停止結果。StopCheck 未齊停止、容量回收與副作用對帳三份收據只准查核。核銷後仍須核對最新輸入、造訪、控制版本、授權及 allowedActions，重新走 S5 唯一認領。
7. **D10 撤權**。檢索、交付合成 Agent、顯示、重建、重播與再匯出各自沿來源逐段重驗。失權先阻讀寫、派工與外送，反查衍生成果、記憶、票決及交接。排除項只回原因，restricted 不回交接，原單不可見整筆回 404。禁止回傳機密、內部推理及未授權的版本識別。切區或失權清除內容與草稿，丟棄晚到回應。
8. 寫入先驗權再查鍵，版本來源涵蓋授權、可見版本與當前執行。缺條件 428，過期 412，異內容同鍵 409。狀態、稽核、收據與 SdlcEvent 同交易。200 表示本機記錄，VersionOutcome.versionId 指該操作產生的紀錄，提案對應 proposalVersionId。結果不明先查原收據並重讀，禁止盲重送或重播已失權的原文。

### 驗證範圍

- 合成契約執行 `make generate test-contracts check-generated`，核對[正反例](examples.cjs)、路由、版本來源、收據、事件與產生碼。
- 本機結果見[分波紀錄](../../docs/tracking/devlog/ai-sdlc.md)。S7-QA 重跑 D06～08，D09 驗中斷、查證及重派競爭，D10 驗跨區、撤權、版本過期、強制衝突與必要超量。JSON Schema 無法驗證真實授權、跨資源版本一致性、Token 加總或交易時序。
- 實站待驗。正式自主執行與外送維持關閉。

## S6-01 執行監控與可信回收

`wave/s6` 基準 `04f3b6d`，接 S5-QA。依[產品 Q50～52、Q56～58](../../docs/requirements/ai-sdlc.md)、[監控 V13](../../docs/requirements/ai-sdlc-visual.md)、[流程](../../docs/workflows/ai-sdlc.md)及[D07～09](../../docs/tracking/tasks/ai-sdlc.md)。下列四項已在本機掛載，限合成資料。正式自主執行維持關閉。路徑相對於 `/api/v1/workspaces/{workspaceId}`，id 為 S5 ClaimReservation.runId。

| 操作 | 路徑 | 使用方式 |
| --- | --- | --- |
| listRuns | GET /runs | 依授權列出實例、未預留的排隊項目及各次執行。服務健康、最後心跳、有效進展分列。 |
| readRun | GET /runs/{id} | Web 與原受信轉接器依權限讀取有效政策、用量、期限及事件。僅轉接器可見租約識別，識別本身不授權。 |
| reportRunEvent | POST /runs/{id}/events | 僅原受信合成轉接器，以原預留、租約、遞增序號及 RunSignal 回報。 |
| controlRun | POST /runs/{id}/actions | 獲授權真人逐次申請 pause、stop、reconcile 或 reassign。不可送入停止或核銷證據。 |

兩項 POST 均帶 Idempotency-Key、readRun 強 ETag 作 If-Match 及當前 context 作 expected。每次先重驗主體、工作區、原單、造訪、輸入、控制版本及操作權，再查收據。原嘗試另以持久預留核對綁定版本、實例、技能、受理版本及外部工作。接手後僅准另授權的查證流程核對舊嘗試。200 的 SdlcReceipt 只確認本地記錄，狀態、收據、稽核與 run.event_recorded 或 run.control_recorded 同交易。重播同鍵同內容回原收據，異內容或序號倒退、重複回 409，失租回 409 lease_lost，缺版本回 428，舊版本回 412。結果不明先查原收據、重讀執行與事件，禁止盲目重送。

### 時鐘與停損

- S5 set_policy、bind_stage 可附完整 runPolicy。未指定時繼承工作區預設。StageDispatch 的 timeoutSeconds、maxRetries、maxDepth 仍是上限，併同組織、工作區、項目累計額度及節點限制取嚴，readRun 回受理時凍結的有效值。政策預覽拒絕短租期不大於查證窗、警告不早於停損等矛盾設定。變更不得延長在途期限。
- reserved 尚未執行，sent_unknown 保留預留，僅查核，沿 S5 confirmAgentAcceptance 確認受理。accepted 才以伺服器時間起算。開發預設心跳 30 秒，連失 3 次於 90 秒查證，短租期採 120 秒，留一個心跳間隔供查證。有效心跳只續到現在加短租期與硬期限兩者較早者。入口、續租、掃描、核銷共用持久期限，取代舊固定續 60 秒、總長 10 分鐘的判定。達期限即失效。
- 同嘗試依 sequence 去重，時間軸含系統事件，依 revision 排序。只有新階段、工具結果、測試進度、成果或檢查點經驗證才更新進展。相同測試結果或重複檢查點即使換序號也不算。從開始或最後新進展起 10 分鐘警告並提醒，20 分鐘停損。單次上限 60 分鐘。提醒依嘗試、原因及本次警告或待查起點去重。人工等待另計，S4 期限只提醒或升級。
- 暫時錯誤最多自動重試 2 次，同錯累計 3 次停損。成果未變的同測試失敗、階段往返、工具、拆分深度、重試、Token 或費用達限制，皆由程式按 RunIncident 判定並保留原因。計數取可信紀錄，跨重試保留項目累計。控制用模型呼叫為零。執行端八種結果與四種系統異常分開，執行端不能指定下一列。

### 查證、停止與定位

1. 連失或程序重啟先掃描持久期限、未結收據及副作用。按能力查詢原執行，queryId 綁定原嘗試及查核用途。查明仍執行且授權、租約、各期限均有效才恢復監控，保留已達警告。查明完成先驗成果、版本與收據，核實回收才推進。查證、重啟或晚到心跳不延長期限，逾期成果僅供對帳。
2. 求助、暫停、停止、失權、停損或無法查明時，先提高控制版本，保存最新證據與交接，封鎖舊寫入，再依能力請求停止。查無證據即留原列，通知人工，僅准 reconcile 或查看獲授權證據。取消、CANCELLED、離線及 cleanup 回報本身都不能釋放。查核不重派。
3. 核實同一 runId、attemptId 與預留的停止、容量釋放、副作用對帳三份收據後，同交易核銷一次並投影 S4 StopCheck。**S6-02 已調整 [dispatch_runs](../../services/airedale/db/migrations/V1__init.sql) 的 `released_at IS NULL OR acceptance IS NULL` 限制**，保留原受理紀錄與唯一性。released 仍須依流程及 allowedActions 決定後續。停損或求助轉人工，接手須明確交回，暫停須明確恢復。允許重派時重新走 S5 驗權與唯一認領，建立新嘗試。
4. V13 清單由 reservation.runId 開啟右抽屜，960px 以下用彈窗，支援減少動態效果。以 context.current 定位項目及造訪，以 decision 對應 readDecision，S4 反向使用 DecisionSummary.runId。切換保留篩選、捲動、焦點、選取及按主體、工作區、決策版本隔離的記憶體草稿。Esc 返回前重驗原列，失權或切區清空內容與草稿，丟棄晚到回應。

### 驗證與影響

[既有操作](sdlc.tsv)無移除或改名，U 系列 CLI、MCP 與 Bridge 不改請求格式。S5 政策新增選填欄位，服務掛載前不送新欄位。[新增操作](sdlc-new.tsv)供 Web、API 與受信合成轉接器使用。執行 `make generate test-contracts check-generated` 核對[合成正反例](examples.cjs)、操作、事件與產生碼。

| 層級 | 證據及限制 |
| --- | --- |
| 合成契約 | 固定預留、租約及版本驗回報、提醒、查證、收據缺漏、待查動作與決策定位。JSON 驗證無法證明實際時序、授權或收據真偽。 |
| [本機整合](../../docs/tracking/devlog/ai-sdlc.md) | D07 重測冷熱目錄、單端故障、併發與控制模型呼叫數。D08 合成時鐘驗 12 分鐘持續進展、10／20／60 分鐘界線、失聯、亂序及重啟。D09 驗缺證封鎖、核銷競爭、跨中心草稿及 Esc 返回。 |
| 實站待驗 | 正式執行端、外部通知及真實副作用均未啟用。 |

## S5-01 代理目錄、技能與合成領件

基準 `5a25422`。依[產品 Q4、Q15～24](../../docs/requirements/ai-sdlc.md)、[視覺 V16～19](../../docs/requirements/ai-sdlc-visual.md)、[認領流程](../../docs/workflows/ai-sdlc.md)與[D06、D07](../../docs/tracking/tasks/ai-sdlc.md)。本波新增九項 HTTP 操作，均已在本機掛載。只供合成執行端，正式自主執行維持關閉。沒有移除操作、擴大既有工具權限或變更舊請求必填欄位。

路徑相對於 `/api/v1/workspaces/{workspaceId}`。每次寫入帶 Idempotency-Key 及表中 GET 的強 ETag 作 If-Match。200 回 SdlcReceipt 表示本機交易已記錄，執行端是否受理另看 AdapterAcceptance。

| 讀取及版本來源 | 寫入 | 用途 |
| --- | --- | --- |
| GET /agent-resources · readAgentResources | POST /agent-resources/preview · previewAgentChange，再 POST /agent-resources/apply · applyAgentChange | 預覽綁定原操作者、內容、授權範圍、草稿及資源版本。先看受影響節點、候選、既有工作與能力損失。確認只送 previewId、confirmed，過期或版本改變須重做預覽。 |
| 同上 | POST /agent-resources/trials · trialAgentBinding | 依 nodeId 與 instanceId 試跑固定樣本，回資格及缺口。禁止外送、正式工具和控制用模型呼叫。 |
| GET /skills · listSkills | POST /skills · createSkillVersion | 建立待審版本。透過上述 preview、apply 分別處理審查、啟用或撤銷，使用 readAgentResources 的 ETag。 |
| GET /work-items/{id}/claim · readAgentClaim | POST /work-items/{id}/claim · claimWorkItem | 路徑 id 必須等於 current.workItemId。原樣帶回 context 作 expected，重驗原單、流程、項目、造訪、控制版本與綁定。 |
| 認領後重讀 readAgentClaim | POST /work-items/{id}/claim/acceptance · confirmAgentAcceptance | 限受信任合成轉接器。核對 instanceId、連線及綁定版本、attemptId、reservationId 與當前預留。禁止以人工指定或配對代替確認。 |

### 設定與技能版本

- 工作區管理員以 save_role 管理角色，bind_agent 綁定獲准的組織或工作區定義。工程師只能為本人 register_personal，待工作區 approve_agent 後才可參與。每次取本人和工作區權限交集。未授權不得列舉候選或查看影響。組織額度只讀，set_policy 限工作區及項目。
- 資源總覽依 nodeId 直達同一草稿。bind_stage 必須核對 draftRevision，與 WorkflowProcessor 同步 roles、skillVersionIds，保留人工替代與例外節點。變更使舊驗證失效，重新驗證發布才影響新流程。已發布版本不可改寫。未設自動轉派一律關閉。
- SKILL.md 以 instructions 編輯，來源、參考文件與腳本只讀受控參照。沿 previousVersionId 比較版本，分列相容實例、使用中定義與流程。工具及能力需求不授權。approve_skill、reject_skill 均需可查證的來源及安全審查證據，外部技能同樣適用。待審、拒絕或撤銷一律不可啟用。
- S5-02 啟用時在同一交易以同組織、工作區及 skillVersionId 寫入 [S3 workflow_resource_versions](../../services/airedale/db/migrations/V1__init.sql)，kind 為 skill、state 為 active。未啟用不建立有效資格。撤銷改為 revoked 並立即封鎖舊用法，不能復活原版或以同名新版頂替。發布及執行重驗資格，預留記錄實際技能版本。

### 認領及故障處理

1. Corgi 為可選來源，與直連 A2A 1.0 模擬 Push，MCP 與 Bridge 模擬 Pull。僅依明示能力動態載入、訂閱、查詢、取消或接收心跳。按工作區、連線、綁定版本及相同候選範圍合併刷新。啟用及背景定期探索，有效目錄不重掃，過期只刷新必要候選。單端逾時隔離，心跳和通知不能取代授權。
2. 每次先驗身分、原單、操作、角色、資料層級、外送、工具、技能及容量，再按策略排序。RD-02 在線但無法載入指定版時回 missing_skill 和缺少的版本。預設按延續性、優先序、負載排序。混合模式下，主動派工、實例認領及人工指定共用唯一認領交易，競爭者回 409。同鍵重播只回原收據。
3. reserved 同交易建立唯一嘗試與預留，網路等待前釋放鎖。送前再驗權，只有證明未送才直接取消預留。accepted 須附外部工作識別與受理版本才可進入執行中。sent_unknown 保留預留並封鎖重派，有查詢能力則對帳，否則轉人工查核。已執行須確認停止及回收才可重派。S6 再接執行事件。
4. 忙碌可排隊，離線只在節點允許時選合格備援，暫時錯誤有限重試。無合格候選、業務判斷、超深度轉人工。L0 只做自身工作，L1 提案待人核准，L2 依規則委派，L3 可調整相依。子項回到 Airedale，重驗組織及工作區上限、實例容量、節點逾時與重試、項目累計時間與費用。不得擴權、自動合併或正式部署。

[既有操作](sdlc.tsv)保留 U 系列型別與掛載狀態。[新增操作](sdlc-new.tsv)由 Web、API 及受信領件端按權限接入，CLI 與既有 claimMcp 呼叫格式不變。執行 `make generate test-contracts check-generated` 核對[合成正反例](examples.cjs)、路徑、事件及用戶端。S5-QA 涵蓋 D06 改派與兩次領件競爭、單份預留及拆分限制，D07 冷熱目錄、突發併發、撤權和單端故障。分列選擇、授權、外部確認及排隊時間，記錄查詢與探索次數、吞吐量、p95、p99、拒絕數、控制用模型呼叫數（必須為零）。正式服務及實站待驗。

## S4-01 人工決策與停止查核

依[需求 Q36～43、Q53～55、Q77](../../docs/requirements/ai-sdlc.md)、[V12、V14、V15](../../docs/requirements/ai-sdlc-visual.md)及[D04、D05](../../docs/tracking/tasks/ai-sdlc.md)。基準 1c4029e。本波沒有移除操作或必填化既有回應欄位。新增兩項已在本機掛載，路徑相對於 `/api/v1/workspaces/{workspaceId}`。

| 入口 | 使用方式 |
| --- | --- |
| 沿用 listDecisions | 保留原 kind 及摘要，選填 decision 提供單筆識別、版本、急迫度、期限、受阻項目與 runId。decisionKind 篩選業務類別。sort 可用 workspace、urgency、waiting、blocked。每次只查目前授權區，跨區檢視依工作區授權分別取得，切區不可沿用前區憑證或游標。 |
| GET /decisions/{id} · readDecision | 逐筆重驗，取得 DecisionDetail 和強 ETag。清單沒有 decision 時沿用原入口。 |
| POST /decisions/{id}/votes · voteDecision | 用 readDecision 的強 ETag 作 If-Match，另帶 Idempotency-Key。expected 原樣帶回 binding，另填 vote 與 reason。200 回決策、尚缺票數或下一步及收據，同交易記 decision.voted，重播不加票。 |
| 沿用 readWorkItem 與 actOnWorkItem | 使用單卡強 ETag、冪等鍵、ticket、expected。同一入口接受 WorkItemAction 或 WorkItemDecisionAction。原卡片的 allowedActions 和 decisions 保留既有列舉，新增動作從 decisionActions 讀取，未提供即禁止。決策紀錄見 DecisionDetail.history。處理待辦時附 decision 版本，重驗決策及卡片雙方可用動作。help 附問題、背景、方案、建議、影響、證據與等待項目。assign 不授權也不解除封鎖。choose 只選當輪方案，answer 自訂答覆，supplement 補件，request_evidence 要求更多證據。核准審查者要求補件走票決入口，不計同意票。 |
| 沿用 controlTicket、acceptTicket、listHandoffs | 工程師預設 takeover 單卡，明確整單才走 controlTicket。報案人 acceptTicket 的 help 一律停整單。交接可帶範圍、造訪、決策與執行。assistTicket 只供已授權內部建議。原方案審查及原單驗收權限不變。 |

### 票決及期限

人工節點的 decisionPolicy 設責任人、備援群組、工作日曆、期限、提醒及逐級通知。無合格人選轉備援。以伺服器開立時間及工作分鐘計算，重啟不延長期限，逾時只提醒或升級。approval 必須與 approvalRequired 一致。single 指定一人，any 任一，all 全員，quorum 至少 minimum 位不同真人，sequential 依 targets 順序核對 nextVoterId。發布時拒絕不可達門檻或歧義順序。

每輪固定工作項目、造訪、雙層輸入與控制版、成果版、政策、程式庫基底及放行範圍。每次在交易內重新驗來源、主體、指定資格、禁止自批、獨立審查及證據。票況改變更新決策修訂。不同鍵重複投票或順序錯誤回 409，禁止自批回 403，失效版本回 412。缺證列出 missingEvidence 並提供補件，缺票或缺獨立審查仍等待。核准只放行指定範圍，退回另建修正工作。釐清後按最新輸入與流程重評，建議返回節點不決定去向。

### 停止與畫面

先提高控制版本，封鎖舊回寫、發布及重派，保存來源節點、交接、執行與證據，再請求停止。原執行逾時同樣先停再對帳。停止不明留在原列，僅准 reconcile 查核及導向對應中心。StopCheck 只讀，須由伺服器核對同一 runId、attemptId 的停止、容量釋放與副作用對帳收據。一般人不能送入證明。所有必要嘗試確認後才轉人工列，環境依政策保留。接手後須明確 return_ai，主動暫停須 resume，恢復前重新核對授權、版本及舊執行。查核本身不派工。

Web 並排與清單共用投影。先顯示問題、建議與影響，再查證據及填意見。草稿按主體、工作區、決策與版本隔離。進入 runId 後返回須重驗單筆，恢復原篩選、位置、焦點與選取。失權或離開授權範圍清除內容及草稿，丟棄晚到回應。

### 合成驗證

執行 `make generate test-contracts check-generated`。[正反例](examples.cjs)涵蓋 D04 的 DBA 求助、相依後端等待與獨立前端續行，以及 D05 的雙人票決、缺證、重票、自批、逾時、舊版本與停止收據。合成案例以固定資格和版本比對，無法由單份 JSON 判定實際授權、動態票數或交易順序。S4-QA 驗證撤權、同輪只匯合一次、變更只失效相關成果及票決、通知時鐘、接手後晚到結果拒寫與可信回收。實站待驗。

## S3-01 流程編輯、發布與在途移轉

依 [S3 與 D03、D04](../../docs/tracking/tasks/ai-sdlc.md)、[產品決策](../../docs/requirements/ai-sdlc.md)、[V1～V4](../../docs/requirements/ai-sdlc-visual.md)及[架構](../../docs/architecture/ai-sdlc.md)。沿用下方 S1 表的六項流程操作，均已在本機掛載。S2 已掛載的看板與單卡操作仍需驗證 S3 行為。[新增操作對照](sdlc-new.tsv)保留首次定義波次。組織政策範本沿用 [U9 對照](sdlc.tsv)，與流程範本分開。

### 編輯與比較

`readWorkflowDraft` 回應由裸草稿改為 `WorkflowEditor`。Web 從 draft 讀取修訂、定義與 activeVersionId，從 versions 取得同區歷史清單。指定 compareVersionId 時，comparison 帶該版快照及相對本次 draft 的差異。比對兩個歷史版本可分別取回快照。不得用晚到的比較回應覆蓋本地編輯。寫入使用未帶比較參數的草稿 GET 強 ETag。儲存後以新修訂及 ETag 重新驗證。

| templates 鍵 | 範本 | 預設起點 |
| --- | --- | --- |
| manual | 純人工看板 | 人工處理，全程不要求 Agent |
| bugfix | 修錯 | AI 初判，停用時轉人工替代 |
| feature | 功能開發 | 需求確認 |
| ai_sdlc | 完整 AI SDLC | 訪談 |
| code_review | 程式審查 | 確認審查範圍 |
| research | 研究 | 確認研究問題 |
| maintenance | 維護 | 確認維護範圍 |
| blank | 空白 | nodes、edges 為空陣列，無入口，只可存草稿 |

- 套用範本或複製版本時只取 `WorkflowDefinition`。YAML 使用單一文件、JSON 相容資料，拒絕重複鍵、錨點、別名、自訂標籤與未知欄位。不得輸出憑證、資源授權或收據。匯入須重驗每個版本參照。圖形及 YAML 共用同一物件，保留陣列順序，不保證註解與排版。送 `saveWorkflowDraft` 只帶 draftRevision、definition。
- 差異方向由舊版到草稿。新增用 after，刪除用 before，內容修改與排序移動分別用 changed、moved，兩者都帶 before 和 after。JSON Pointer 相對各自的 definition。按 nodeId 及邊的 from、event、to、priority 辨識，索引僅供定位。移動其他節點造成的索引位移不算內容修改。

### 節點與發布檢查

| 屬性分頁 | 對應欄位與判定 |
| --- | --- |
| 基本設定 | nodeId 穩定且唯一，name 為顯示名稱。只為 stage 建欄，按 nodes 順序排列。 |
| Agent 與 Skills | processor 只能是單一人工角色或一組 AI 角色。AI 必填 skillVersionIds、manualNodeId 及 exceptionNodeId。helpRole 指求助對象，省略時依例外人工階段。 |
| AGENTS.md 與 Context | ruleVersionIds 固定階段規範，contextSources 只選來源類別，未指定時沿用工作區政策。讀取仍須逐次授權。 |
| 輸入及成果 | inputs 引用 ticket 或上游成果鍵。outputs 從字串改為 WorkflowOutput，鍵在階段內唯一。source 對應 ManualResult 欄位，另指定必備性、格式與驗證方式。completion 是額外條件，不能代替必要成果、審查與版本檢查。 |
| 路徑與條件 | edges 依事件、優先序、條件選路。條件只用字串 equals、in、有效成果鍵 artifact 及遞迴 and、or。不得求值腳本。 |
| 心跳及停損 | limits 覆寫工作區預設。檢查警告、無進展停損與總期限順序。心跳不重設進度，人工等待另計。 |

`validateWorkflowDraft` 對指定修訂檢查唯一入口、可達性、合法終點、無出口循環、條件可滿足性、同優先序歧義、分合配對、成果格式及技能與規範資格。AI 必須有可用的例外路徑及能交付同等成果、保留審查的全人工路徑。缺合格 Agent 的 AI 設定須修正，純人工流程不查 Agent。結構不符在儲存時拒絕，圖形語意錯誤回 valid=false，附非空 diagnostics，不發 validationId。pointer 與 relatedPointers 相對受驗 definition，Web 用 YAML 語法樹定位。驗證通過才以同一 draftRevision、validationId 及強 ETag 呼叫 `publishWorkflowVersion`。核對內容、重新驗權及資格後建立不可變快照。執行時遇撤銷或強制規範衝突立即停止，換版須重新預覽及驗證。

### 分合、退修與移轉

1. branch 依同事件 priority 由小到大取首條符合的邊，同級可能同時命中即拒絕發布。fork 以 joinNodeId 指向匯合點，選入所有符合的分支，固定本輪成員。無條件邊可作分支預設出口。工作項目 dependencies 的 all、any 只決定前置項目是否滿足，禁止相依成環。
2. 單卡 detail.joins 回傳已授權的群組、輪次與進度。completedIds 必須是 memberIds 子集。join_all 等全部，join_any 取首次符合者，剩餘成員按 remaining 停止或獨立完成。伺服器按同區、同單、groupId、round 鎖定，只推進一次。客戶端不能指定 joined。停止未確認先封鎖寫入並對帳。
3. return 必填 maxVisits、maxSeconds、maxCostMicros 與人工 escalationNodeId。按同卡同輪累計，超限、反覆同錯或無進展轉人工。重新進入建立新造訪。依 upstreamResults 的成果版追溯，封鎖過期寫入，失效相關成果與票決，保留無關工作與歷史。
4. 新單採生效版，舊單留原版。看板以 nodeId 及處理者類型共欄，卡片保留 workflowVersionId。已刪除或換類型的階段顯示 legacy 欄，最後一張離開才移除，搜尋無結果不代表清空。
5. 管理員另須原單操作權。`previewWorkflowTransfer` 可附 mappings，逐個舊階段指定新階段，未指定者以穩定識別對應。檢查目標為合法業務階段，禁止重複來源。impacts 逐卡列出造訪、目標、待辦、失效成果版本及核准。targetNodeId 為 null 或 reconciliationRequired 為真時不可套用，修正或對帳後重新預覽。
6. 明確確認後以原單強 ETag、原 ticket、targetVersionId、previewId、previewRevision 及理由呼叫 `transferTicketWorkflow`。禁止在套用時改映射。預覽逾期或受影響版本變動回 412，未映射或停止待查回 409。重驗來源、權限、資格與所有在途項目後，同交易切換版本、提高控制版本、建立新造訪、記錄失效範圍與收據。

[合成正反例](examples.cjs)驗資料形狀、八範本及 YAML 語意往返。範本內容、診斷正確性、授權、並行只匯合一次、失效範圍、舊欄生命週期與移轉原子性由 S3-02、S3-03 及獨立 QA 驗證。

## S1-01 流程與工作項目

[既有操作對照](sdlc.tsv) 以 U9 的 operationId 為單位，分列主服務 158 項、中繼 7 項、維運 5 項及外送 1 項。每列記錄預定變更、替代項、使用端、首個負責波次和驗收案例。沿用或修改時保留 operationId。歷史來源仍見 [U 系列對照](migration.tsv)。[新增操作](sdlc-new.tsv) 另列，驗收欄描述預期行為，實測結果見[分波紀錄](../../docs/tracking/devlog/ai-sdlc.md)。

S1 新增 10 項 HTTP 操作，至 S3 已全部掛載。新增表的 wave 指定義契約的波次，OpenAPI 的 `x-wave` 指預計提供服務的波次（卡片 S1、看板 S2，流程編輯及整單移轉 S3）。下表列出每次寫入前要先讀取的資源。寫入須帶該資源的強 ETag 和冪等鍵，重播前仍須重驗工作區與來源權限。

| 讀取 | 使用該版本的操作 | 版本範圍 |
| --- | --- | --- |
| `readWorkflowDraft` | `saveWorkflowDraft`、`validateWorkflowDraft`、`publishWorkflowVersion` | 只發布通過驗證的同一份草稿。已發布版本不可改寫。 |
| `readTicket` | `previewWorkflowTransfer`、`transferTicketWorkflow`、`createWorkItem` | 工單固定使用原流程版本。移轉須核對預覽及受影響項目。 |
| `readWorkItem` | `transitionWorkItem` | 核對單卡造訪、輸入及工單與卡片控制版本。其他卡片可獨立前進。 |

`readBoard` 只投影目前有權查閱的欄位和卡片。看板快照不能作為單卡操作的 If-Match。切區、到期或撤權後須清除內容並丟棄晚到回應。

## S2-01 人工看板與來源驗收

依 [S2 分工及 D02](../../docs/tracking/tasks/ai-sdlc.md)、[Q3、Q7、Q8、Q11、Q45、Q48、Q49、Q76、Q77](../../docs/requirements/ai-sdlc.md) 和 [V5～V11](../../docs/requirements/ai-sdlc-visual.md)。本波只新增 `POST /api/v1/workspaces/{workspaceId}/work-items/{id}/actions`（`actOnWorkItem`）。它和 `readBoard` 均已掛載，六項 S3 流程操作也已掛載。既有路由的 `local` 只表示已掛載。驗收範圍見[分波紀錄](../../docs/tracking/devlog/ai-sdlc.md)。

### 受理與查詢

- `createTicket`、`createPublicTicket` 正式受理時鎖定工作區發布版，依入口建立首卡。修錯預設初判，完整開發從訪談開始，純人工不需要模型或供應商。來源、工作區及分析政策只能限制 AI。歷史 `importSource` 使用 `ticket.imported`，不自動建卡、分析或派工。
- 外部 `SourceEvent` 僅提示重讀。先驗綁定與來源權限，再依組織、工作區、綁定及 eventId 去重。同事件異內容回 409。不同事件或不同操作鍵指向同綁定與 externalId 時沿用同一原單，不重建首卡。舊事件不得倒寫新修訂，重讀失敗不另建副本。
- `listTickets` 一單一列。內部 `readTicket` 有流程讀權時一併回傳 workflowVersionId、workItems、delivery。從 current.workItemId 進入 `readWorkItem`，用 ticket.ticketId 回到原單。delivery 分別追蹤必要開發、指定交付、驗證及驗收。單卡 completed 只表示該卡完成，正式結案看 sourceState。
- `readBoard` 依流程排序，欄首用 name、processor、processorName 和 count。先驗權，再把 filter（all、mine 可操作、exception 異常）與 search（代號、標題、處理者）取交集。各欄只計符合條件的卡片。桌面保留空欄，手機篩選時可略過。精簡、摘要與預設按需展開共用 WorkItemCard。顯示一個 state 並保留 warnings。展開時讀單卡，依權限查看相依、下一步、成果、決策、執行證據及 Context。未授權內容省略，切區或失權即清空。

### 人工操作順序

1. 用 `readTicket` 的強 ETag 和 ticketId、workflowVersionId、sourceRevision、inputRevision、controlVersion、round 組成的 TicketWorkflow 呼叫 `createWorkItem`。只在 allowedActions 有 create_work_item 時加卡。同階段可有多卡。
2. 用 `readWorkItem` 的強 ETag、ticket 和 current（寫入時叫 expected）操作單卡。只提供 allowedActions 允許的動作。拖曳須有 transition，並從 nextSteps 選 event 與 targetNodeId 呼叫 `transitionWorkItem`。退回填理由，跳關另驗權並稽核，必要人工核准不能跳過。在途工作先停止對帳。
3. `actOnWorkItem` 可回答 answer、提交 submit 或附理由 pause、takeover、terminate、resume、reconcile。提交產生帶版本的內部成果，保留造訪、作者、執行與證據。提交和移轉分開。寫入回 WorkItemResult，同交易記收據、稽核及 `work_item.acted`。重新讀取詳情才使用新版本。review 導向完整證據，核准走相應決策入口。
4. 接手預設只對本卡與受影響相依項生效，提高單卡控制版本，不使無關卡的 ETag 失效。明確選整單才用 `controlTicket.takeover`。報案人 `acceptTicket.help` 一律立即提高整單控制版本，阻擋舊寫入、派工及自動回覆，再要求停止。停止或結果未確認只供查核，不重派或啟動第二份執行。
5. 工程師檢視本輪所有必要成果與證據後，用最新原單強 ETag 呼叫 `controlTicket` 的 request_confirmation。人工交付帶 delivery.results 版本清單、target、verification 和 confirmed。伺服器重驗所有必要成果與核准。body 為正式解答，只有另行核准的 publicResults 可公開。工程交付仍須通過既有逐庫驗證，不可藉人工入口繞過。
6. 只有提單權限時，`readTicket` 和 `listTickets` 的項目使用 PublicTicket，限單憑證仍不能列舉。Web、CLI、API 及報案 MCP 依 publicProgress 區分公開投影，僅顯示簡化階段、問題、核准摘要、公開成果及合法動作。公開問題、摘要及成果文字使用 PublicText，保留 text 與 origin。巡檢和增量讀取同樣裁切。來源授權驗收人用最新原單強 ETag 呼叫 `acceptTicket`。resolved 核對本輪交付，unresolved 沿用原單，可附 publicResultIds 與 comment 局部退回。公開識別僅限本輪本單，服務端重驗並找回對應版本。逾期結案不算驗收通過。

所有寫入帶冪等鍵，未知結果先用 `readOperation` 查證。提交與重播前均須重驗來源及工作區權限。開發者在根目錄執行 `make generate test-contracts check-generated`。合成案例檢查資料形狀、動作限制及事件。實際多卡併行、重送去重、撤權、交易與無 AI 整單驗收仍須服務及瀏覽器測試。

後續波次在 [新增操作表](sdlc-new.tsv) 追加 operationId、方法、使用端、定義波次及案例，並同步 OpenAPI 和正反例。驗證器依表核對新增操作與事件，保留 S1、S2 的路徑、權限和讀取版本檢查。掛載後再改 x-status 及下表。

## 本機掛載狀態

288 個 HTTP 操作中，230 個為 `local`，58 個為 `planned`。[Airedale API](../../services/airedale/internal/api/http.go) 掛載 218 項，Receiver 的[中繼入口](../../services/webhook-receiver/internal/relay/http.go) 掛載 7 項，另有 5 項只在啟用[維運入口](../../services/webhook-receiver/cmd/receiver/main.go)時掛載。外送 Webhook `notifyTicketStatus` 另計，為 `local`。掛載不代表實站可用。

| 範圍 | 已掛載的 operationId |
| --- | --- |
| 登入前能力發現 | `readClientCapabilities` |
| 組織矩陣與群組 | `readAccessMatrix`、`listOrganizationGroups`、`createOrganizationGroup`、`readOrganizationGroup`、`replaceOrganizationGroup`、`deleteOrganizationGroup`、`lookupOrganizationGroupReceipt` |
| 本人工作總覽與收藏 | `readOverview`、`readFavorites`、`replaceFavorites`、`lookupFavoritesReceipt` |
| 流程編輯與整單移轉 | `readWorkflowDraft`、`saveWorkflowDraft`、`validateWorkflowDraft`、`publishWorkflowVersion`、`previewWorkflowTransfer`、`transferTicketWorkflow` |
| 人工決策 | `readDecision`、`voteDecision` |
| 代理與技能 | `readAgentResources`、`previewAgentChange`、`applyAgentChange`、`listSkills`、`createSkillVersion`、`trialAgentBinding`、`readAgentClaim`、`claimWorkItem`、`confirmAgentAcceptance` |
| 執行監控與可信回收 | `listRuns`、`readRun`、`reportRunEvent`、`controlRun` |
| 規範、記憶與交接 | `readRules`、`previewRuleChange`、`applyRuleChange`、`readMemory`、`proposeMemory`、`reviewMemory`、`listMarkdownSources`、`exportMarkdown`、`readRunContext`、`supplementRunContext`、`readRunHandoff`、`recordRunHandoff` |
| 逐庫工程交付 | `readDeliveries`、`planDelivery`、`actOnDelivery`、`decideDelivery`、`reportDeliveryEvidence` |
| 通知與營運報表 | `readNotificationPreferences`、`setNotificationPreferences`、`listInbox` |
| 登入與工作階段 | `loginLocal`、`readSession`、`logout`、`switchWorkspace`、`readPrincipal`、`startOidc`、`finishOidc` |
| 組織 | `listOrganizations`、`createOrganization`、`readOrganization`、`updateOrganization` |
| 本機使用者與組織成員 | `createLocalUser`、`listOrganizationMembers`、`readOrganizationMember`、`putOrganizationMember`、`removeOrganizationMember`、`lookupOrganizationMembershipReceipt` |
| 工作區成員 | `listWorkspaceMembers`、`readWorkspaceMember`、`putWorkspaceMember`、`removeWorkspaceMember`、`lookupWorkspaceMembershipReceipt` |
| 服務帳號 | `listServiceAccounts`、`createServiceAccount`、`readServiceAccount`、`updateServiceAccount` |
| 工作區 | `listWorkspaces`、`createWorkspace`、`readWorkspace`、`updateWorkspace` |
| 工作區權杖 | `issueToken`、`listTokens`、`readToken`、`revokeToken` |
| MCP 入口 | `reportMcp`、`claimMcp` |
| 內建報案與查詢 | `startPublicReport`、`createPublicTicket`、`createTicket`、`readTicket`、`listTickets`、`updateTicket`、`deleteTicket`、`readOperation` |
| 附件 | `startUpload`、`readUpload`、`uploadContent`、`completeUpload`、`listAttachments`、`downloadAttachment` |
| 對話與草稿 | `postMessage`、`listMessages`、`editMessage`、`withdrawMessage`、`markRead`、`listDrafts`、`createDraft`、`updateDraft`、`actOnDraft` |
| 接單與驗收 | `listHandoffs`、`supplementTicket`、`controlTicket`、`acceptTicket`、`listAcceptances` |
| 狀態通知 | `createSubscription`、`readSubscription`、`revokeSubscription`、`listNotifications`、`replayNotification` |
| 工作項目 | `readBoard`、`actOnWorkItem`、`readWorkItem`、`createWorkItem`、`transitionWorkItem` |
| 工作控制 | `readTask`、`cancelTask`、`listTasks`、`listTicketEvents`、`listTicketJobs`、`listTicketReceipts`、`reconcileOperation` |
| Agent 配對與清理 | `listAgentRegistry`、`defineAgent`、`readAgentDefinition`、`issueAgentPairing`、`exchangeAgentPairing`、`readAgentInstance`、`revokeAgentInstance`、`reportCleanup` |
| 服務與試跑 | `registerAgentProvider`、`setAgentBinding`、`syncAgentCatalog`、`readAgentProvider`、`listAgentCatalog`、`startAgentTrial` |
| 派工、稽核與預算 | `saveAgentRules`、`readAgentRules`、`activateAgentRules`、`listTicketAgents`、`selectTicketAgent`、`listAgentEvents`、`listAgentUsage`、`listAgentAudit`、`readBudget`、`replaceBudget` |
| 人工決策與巡檢 | `readWorkbench`、`listDecisions`、`assistTicket`、`inspectTickets`、`inspectTicketAction` |
| 密鑰與主金鑰 | `listSecrets`、`createSecret`、`readSecret`、`rotateSecret`、`readMasterKey`、`rotateMasterKey` |
| 連線與授權 | `listConnections`、`createConnection`、`readConnection`、`updateConnection`、`probeConnection`、`listConnectionGrants`、`grantConnection`、`readConnectionGrant`、`revokeConnectionGrant` |
| 程式庫 | `listRepositories`、`createRepository`、`readRepository`、`replaceRepository` |
| 交付與驗收 | `readResolution`、`verifyDeployment`、`inviteAcceptance` |
| 初判與政策 | `readAnalysis`、`readAnalysisPolicy`、`replaceAnalysisPolicy` |
| 來源與變更 | `listSources`、`createSource`、`readSource`、`updateSource`、`deleteSource`、`importSource`、`listVisibleSources`、`readChanges` |
| 外部帳號 | `bindExternalAccount`、`listExternalAccounts`、`readExternalAccount`、`unbindExternalAccount` |
| 案例與知識 | `listCases`、`createCase`、`changeCaseLink`、`searchKnowledge`、`proposeKnowledge`、`readKnowledge`、`reviewKnowledge` |
| 統計、稽核與範本 | `readReport`、`readAudit`、`listTemplates`、`readTemplate`、`createTemplate` |
| 工作區與組織保存 | `readRetention`、`setRetention`、`setOrganizationRetention`、`holdResource`、`previewCleanup`、`executeCleanup` |
| Receiver 維運 | `readRetentionForReceiver`、`setRetentionForReceiver`、`holdResourceForReceiver`、`previewCleanupForReceiver`、`executeCleanupForReceiver` |
| Receiver | `receivejira`、`receivegitlab`、`pullDeliveries`、`readDelivery`、`ackDelivery`、`quarantineDelivery`、`replayDelivery` |

`x-status` 以路由為單位。隔離 PostgreSQL 已驗證本機登入、切換、撤權與服務權杖，OIDC 使用合成供應者。各操作的完整選項、用戶端與實站證據須分別驗收。

[驗證器](verify.cjs) 只追蹤入口呼叫的註冊函式，雙向核對 HTTP 方法、完整路徑、operationId 與 `x-status`。新增路由時同步更新契約和本表，再重產用戶端。清單按歷史來源展開，統計時以 target 去重。

## U9-01 保存與清理

工作區操作限 admin，組織政策由組織管理員設定。hold 的 resourceId 指內建工單。Receiver 操作限 receiver-admin，須在獨立迴環入口以 mTLS 驗證用戶端並逐路由授權。不得經一般中繼入口或閘道提供。兩組操作均不開放 CLI 或 MCP。

讀取政策取得強 ETag。所有寫入均帶 If-Match 和 Idempotency-Key。days 限 1 至 3650，Receiver 的 enabled 控制排程，寫入省略時為 false。以 before 限縮預覽範圍，202 回傳 previewId 和 count。執行時帶 previewId 並重驗保留清單。其餘寫入回傳 202 與 operationId、receiptId、resourceId。

## U8-01 統計與稽核

五項操作供 Web 與 API 使用。readReport 限已選定工作區的登入成員，須具 developer、reviewer 或 viewer 角色，並逐單重驗來源權限。from 和 until 必填 RFC 3339 時間，前者須早於後者。回應以工作區時區 timeZone 呈現左閉右開期間，各指標共用該期間。依[統計口徑](../../docs/tracking/acceptance-u.md#u8-統計口徑)回傳 numerator、denominator、value 及 coverage，缺值為 null，已知零保留。金額按幣別分組。

readAudit 限目前工作區管理員。limit 為 1 至 100，預設 50，續頁沿用 nextCursor。operationId 對應寫入收據，無收據的事件用稽核識別。actorRef 是工作區內的化名，未掛載的動作統一顯示 other。查詢不提供目標、原文或追蹤內容。

## U6-01a 密鑰、連線與程式庫

API 啟動時可同時提供 `AIREDALE_VAULT_CONFIG_FILE` 與 `AIREDALE_VAULT_DATABASE_URL`。前者是僅擁有者可讀寫的一般檔案絕對路徑，JSON 的 MAC 與 Keys 各版本採用相異的 32 位元組金鑰，以 base64 表示，須含 v1。External 按組織與參照指定受控檔案。後者使用同主機、埠與資料庫的獨立 airedale_vault 角色。兩者皆未提供時停用密鑰處理，只提供一項或設定無效時拒絕啟動。

密鑰管理限 Web 與 API。組織管理員建立連線後，以 readConnection 的 ETag 呼叫 probeConnection，須帶操作鍵且不送本文。工作區連線授權由組織管理員授予或撤銷，工作區管理員亦可查詢。撤銷者可在仍有組織管理權時用 readOperation 查回條。程式庫由工作區管理員管理，listRepositories 直接回傳陣列，不分頁。

## U5-01 人工決策

指派、認領與交接只變更追蹤責任，保留來源版本及自動化狀態。真人開發人員可用 pause 暫停，guide 在自動化啟用或本輪 PM 無法判定且已完成對帳時依新輸入重評。指導原文留在交接紀錄，PM 只讀取固定分類。求助後須先 takeover。暫停或接手後，return_ai 須確認沒有未結執行、核對停止與回收證據、重驗來源和路由，派工失敗時維持原狀。接手期間 assistTicket 僅回傳本機規則產生的內部建議。

listDecisions 只供篩選。真人審查者以 readTicket 的 review 取得方案範圍、證據與影響，再用該 ETag 及完整方案版本提交 approve、reject 或 request_changes。決策不觸發程式修改。巡檢權杖按 inspection:read、inspection:reply、inspection:confirm 分權。

## U4-02 初判

S2 起先依流程入口判定。只有適用初判的節點才在新單、更新原文、補件及異議時依最新版本排入 PM 工作。工作區 autoTriage 和分析政策均須開啟，缺有效設定時仍可人工處理。管理員用 readAnalysisPolicy 取得 ETag，再以 If-Match 和操作鍵完整替換政策。缺省版本為 0，協作模式，最多兩輪、每輪三題。工程師用 readAnalysis 檢視目前輸入的初判與已送追問輪數。未公開的分析、草稿與分類不提供給報案人。

controlTicket 的 classify 記錄人工嚴重度、優先度及理由。readAnalysis 分列 suggestedClassification 和 appliedClassification，明確人工決策跨輪保留。cancel 暫停派工，reconcile 只查證，兩者都不會自行恢復。analyze 只接受目前輸入尚未派過的 PM 分析。retry 的 operationId 取自本單 listTicketReceipts 的 worker 對帳操作，須有未送證明或同次停止及回收收據。接手、暫停、輸入改變或政策失效時不得重派。

草稿與訊息的 origin 由服務記錄。AI 產生為 ai_generated，人工原樣發布為 ai_confirmed，人工編修為 ai_assisted，純人工為 human。原單或控制版本已變更時不得發布舊 AI 草稿。

## U3-01 內建來源

工作區管理員以 updateWorkspace 設定 publicReporting 與 defaultProductId。未開放或未指定產品時，公開入口回 404。startPublicReport 無本文，每個工作區每個直連 IP 每分鐘最多 20 次。15 分鐘內可上傳並送出一單，首次回應提供 30 天限單 Bearer。相同操作鍵及內容重送 createPublicTicket 只回非機密收據。startPublicReport 和 startUpload 的一次性憑證不重發，同鍵回 409。

內建報案使用 createTicket 的 DirectReport。產品由工作區帶入，客端不得指定其他產品。更新後以 currentReport 顯示最新內容，original 保留首次提交的原文。清單游標綁定主體、工作區與篩選條件，內建單沒有外部 projectRef 或 component。外部接入的首次受理及事件重送依 S2 契約驗收。

## U3-02 人工流程

- controlTicket 支援 U3 的八個動作與 U4 的五個動作。claim 限未指派，assign 與 handoff 使用 listWorkspaceMembers 的 userId，僅能指派給有效開發者。交接本文限開發者查詢。share 不增加原單權限。takeover 轉人工並阻寫，assign 不解除暫停。
- request_confirmation 需正式解答，可帶 preventAutoClose。每次重新提出都重算提醒。報案人可在開啟中的單要求 help。待確認或逾期結案後可用 unresolved 重開原單。逾期結案在清單為 closed，詳情 closureReason 為 expired。重開不自動解除封鎖。
- 寫入前重讀 readTicket 的強 ETag。403 停止寫入，412 重新檢視最新狀態，均不得自動重送。readOperation 限原操作人，重驗原單或訂閱權限。

## U4-01 工作控制

- 開發者查詢任務、事件、工作與收據時重驗工作區及內建原單。事件依原單順序分頁，保留當時的輪次與版本。工作以 taskId 作為 jobId，優先序目前固定為 0。領件後顯示 leased，首次有執行證據才顯示 running。報案人只能從工單看到簡化狀態。
- cancelTask 帶 readTask 的 ETag 與 reason。同一筆交易先暫停工單、提升控制版本並封鎖同單舊工作，再要求停止。已領件者缺證據時維持 stopping。未領件即封鎖者工作為 cancelled，任務不宣告 stopped。
- 原操作人用 readOperation 的 ETag 和 reason 呼叫 reconcileOperation。限有開發權限者查證自己的取消、工單控制或驗收操作。只有同一次執行的可信查證、停止及回收收據齊全才能顯示 stopped。重送相同操作鍵會重播當次觀察，重新查證須用新鍵。配對領件限合成 PM。自動初判另走受政策限制的 PM 佇列。

## U4-01 MCP 可用範圍

兩個入口都用 POST，操作鍵與修訂放在工具參數，拒絕額外的 Idempotency-Key 與 If-Match 標頭。`local` 表示已掛載入口，`x-wave` 仍標出業務工具預計供應的波次。

- 報案只走 `/mcp`。每次重驗工作區 api／cli 權杖與成員資格，另須 `mcp`。具 reporter、developer、reviewer 或 viewer 角色可為自己申請此範圍，用於握手和查詢獲准工具。一般工單權杖不得代用。讀取工具另需 tickets:read，寫入另需 tickets:write。目前供應 create_ticket、read_ticket、list_messages、post_message、edit_message、withdraw_message、supplement_ticket、accept_ticket 與開發者的 request_confirmation。read_ticket 的文字結果含 etag，寫入帶回 ifMatch。supplement_ticket 要帶 body，可附 attachmentIds，與 HTTP 補件共用收據。
- 領件只走 `/api/v1/agents/claims`。探索與領件均需有效的配對實例。工作區權杖、登入工作階段均不能領件。
- Bridge 的 `-endpoint` 指向完整領件 URL。配對用 `-pair -instance-ref <UUIDv7>` 和標準輸入的一次性碼，送往同站 `/api/v1/agent-pairings/exchange`。清理送往同站 `/api/v1/agents/cleanup`，重送沿用 releaseRef 作為冪等鍵，取得 202 和 reconciling 收據才移除待送紀錄。清理回報僅供查證，不構成停止證據。

CLI 的 `reportMcp` 將 JSON-RPC 請求放在 `body`。以下依序為握手、通知及探索。通知不帶 `id`，清單查詢不帶 `params`（連空物件也不接受）。

```jsonl
{"body":{"jsonrpc":"2.0","id":"req","method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"test","version":"1"},"capabilities":{}}}}
{"body":{"jsonrpc":"2.0","method":"notifications/initialized"}}
{"body":{"jsonrpc":"2.0","id":1,"method":"tools/list"}}
```

`create_ticket` 的 `params.arguments` 必須含 `workspaceId`、`idempotencyKey` 和 `report`。將 `summary` 與 `description` 放進 `report`，直接放在 `arguments` 會被 CLI 拒絕。

## U3-01 工單查詢

`listTickets` 每次查詢都先逐單重驗工作區和來源權限。下列條件與其他篩選一律取交集，再排序、分頁。省略不限，`false` 只取可見範圍內不符合該條件的工單。切換條件須重取首頁。

| 條件 | 符合 true 的例子 | 符合 false 的例子 |
| --- | --- | --- |
| `reportedByMe` | 外部原單的報案人已可靠對應到本人 | 本人僅為受派者或匯入者 |
| `overdue` | 未完結，伺服器時間已超過有效處理期限 | 無期限、恰好到期或已逾期結案 |
| `criticalOrOverdue` | 嚴重度 S1 或符合 `overdue=true`，同時符合只列一次 | 非 S1 且未有效逾期，即使優先度為 P0 也不列為重大 |
| `awaitingHuman` | 要求協助後仍待接手，或本輪仍待可見的人工審查、核准 | 只在等補件，或已接手且無待決事項 |

首頁「重大及逾期案件」使用 `criticalOrOverdue=true`。例如再加 `unread=true`，未讀的 S1 未到期案和未讀的 S2 逾期案都會列入，已讀的 S1 逾期案不會列入。伺服器在分頁前完成聯集與其他條件的交集。

例如 `reportedByMe=true&overdue=true&awaitingHuman=false&limit=1`。依更新時間由新到舊，甲已失權、乙仍待接手、丙與丁皆為本人報案且逾期、無待決事項。第一頁回丙，下一頁重驗後才可回丁。甲、乙不占頁面名額。若丁也失權或不符條件，第一頁就不應因甲、乙而產生下一頁游標。

## 操作對照與產生

從根目錄執行下列指令。第一個指令輸出完整 TSV，含舊來源、方法、路徑、操作、呼叫端、唯一新方法與路徑、權限、冪等、條件寫入、錯誤、呼叫端、案例、波次及狀態。新操作的舊欄為 `-`。

```sh
unset GOROOT
node contracts/unified/inventory.cjs
node contracts/verify.cjs
make generate
make check-generated
```

[來源清單](migration.tsv) 的 target 對應 OpenAPI operationId。歷史三份主規格共 143 項，R6 管理、R7 與 R9 另有 20 項，重疊的 provider 註冊及審查歸同一操作。另列 21 筆實際路由。兩服務的保留政策合併，Receiver 保留獨立路由。一次性檔案授權從路徑移至標頭，下載按原單重驗。健康探針與管理程序不屬產品 API。歷史清單只供追溯，服務不可載入作轉接。

- 盤點依據含兩個 apps/*-cli/vite.config.mjs 白名單、services/airedale/internal/api、services/collie/internal 下的 ticket、identity、workspace、agentadmin、analysisapi、resolutionapi、repository、integration/mcp、兩端與 Receiver 的 retention，以及 runtimes/agent-bridge。caller 為呼叫介面分類，web/api 涵蓋供介面或一般 API 使用的操作。實際 CLI 收錄以白名單為準。
- 報案 MCP 的 `x-tools` 指向對應 HTTP 操作，另驗各動作權限。工具寫入用 idempotencyKey，既有資源另帶 ifMatch。create_ticket 僅收直接報案，post_message 僅發公開留言，request_confirmation 限有權團隊。
- 領件 MCP 與 Bridge 改由 claimMcp 提供 task_list、task_claim、task_heartbeat、task_tool_call、task_submit。配對只走 exchangeAgentPairing，需一次性 code 與 instanceRef。操作鍵綁嘗試、工具及輸入，心跳核對租約。reportCleanup 只受理查證，不能自行宣告已停止。合成試跑不得取得正式工具。派工端 dispatch、waiting_input、resume、cancel、reconcile 沿用[執行協定](../agents/operations.json)及[查證收據](../agents/receipt.schema.json)，不得由報案端呼叫。
- PM、RD、Reviewer、QA 的 AgentInput、AgentResult 由 [四角色範例](../agents/examples.json) 交叉驗證。仍須遵循 [AI 接入](../../docs/requirements/ai-integration.md)，逐次重驗角色、來源、模型、工具、額度與外送。角色結果不能直接核准、發布或結案。

### 型別隔離

新版程式一律由 `@airedale/airedale-client/unified` 匯入。唯一產物為 [unified.ts](../../packages/airedale-client/src/unified.ts)，直接取自整併 OpenAPI，不引用或轉接舊型別。

```ts
import type { CreateTicket, WorkflowEvent } from '@airedale/airedale-client/unified'
```

套件只有 `/unified` 一個入口。`make generate` 重新產生，`make check-generated` 拒絕與契約不符的內容。

## 權限、修訂與錯誤

1. x-access 是最低操作身分。每次取主體用途、組織、工作區、產品、來源綁定、原單及可見範圍的交集。管理權不授予原單權，服務身分不得互動登入或核准。限單 Bearer 只讀寫本人該單獲准內容，不得列舉。先驗權再查收據或回快取。時效、失權、切換、收回及來源關閉須阻擋晚到寫入。
2. Idempotency-Key 依主體、工作區、操作、目標隔離，登入綁交易。內容和預期版本相同回原收據，異內容 409，不重發明文憑證。既有資源用對應 GET 的強 ETag，工單動作用 readTicket，任務取消用 readTask，對帳用 readOperation。缺少 428，過期 412。租約 ACK 另核對有效租約、原收據與資料庫時間，失租 409 lease_lost。
3. 400 格式、401 未驗證、403 已知目標禁止、404 不可見、413 超限、422 語意不符。429 或 503 依 Retry-After 或退避原鍵重試。結果不明先對帳。拒絕重複鍵，錯誤與日誌不回顯原文、憑證或可用網址。202 只表示持久受理。收據、狀態、稽核與 Outbox 同交易。
4. 來源事件依組織、工作區、綁定、事件 ID 去重，異內容 409。SourceEvent 的 bindingId 即受信任綁定所解析的 connectionId。外部事件只提示重讀。WorkflowEvent 是內部事件。外送 StatusNotification 只到驗證且獲授權的端點，簽章覆蓋時間戳與原始本文，驗時間窗後依事件識別去重並回查。撤權停送，重播不換事件 ID。外送限 HTTPS 或本機迴環 HTTP，禁轉址。僅 204 視為成功。
5. 端點以 secret_ref 對應 `AIREDALE_WEBHOOK_KEY_<secret_ref>`，金鑰至少 32 位元組。以 UTC RFC3339Nano 的 X-Timestamp、半形句點及原始本文串接，計算 HMAC-SHA256。X-Signature 使用 `sha256=` 加小寫十六進位值。接收端以固定時間比對並拒絕超過正負五分鐘的請求。輪替時先讓接收端接受新舊金鑰，再切換外送端參照，超過時間窗後移除舊金鑰。

### U1-03 工作區切換

真人登入後尚未選定工作區，可先用 listOrganizations、listWorkspaces 與 readWorkspace 查詢可見範圍。readSession 與 readPrincipal 回傳的 Principal 在選定後才同時帶 organizationId、workspaceId。readPrincipal 也接受有效且限定工作區的 service、api、cli Bearer。管理權、核准權與原單存取權分別檢查。

readSession、switchWorkspace 與 logout 限真人工作階段。以 readSession 的強 ETag 作為 If-Match，連同 Idempotency-Key 和目前 Bearer 呼叫 `POST /api/v1/auth/session/workspace`，JSON 僅帶 workspaceId（UUIDv7）。重驗目標權限後，同一交易撤銷舊憑證並發新憑證，保留到期時間。200 回傳 Session 且禁止快取。舊憑證即使同鍵重送也回 401。除 readWorkspace 外，含 `{workspaceId}` 的路徑未選或不符回 403，失權不可見回 404。

## U6-02 修復詳情

開發者用 readResolution 讀取逐庫交付及驗證紀錄。cases 依權限列出人工確認的關聯及一跳有效修復交付。changeCaseLink 使用 readResolution 的 ETag。驗證及邀驗仍限原單。查詢不觸發遠端觀測。三個寫入限開發者登入工作階段，使用這份詳情的 ETag 及唯一 Idempotency-Key。202 後重讀詳情，重試原操作須沿用原標頭和內容。

先以 inspect 核對全部程式庫，再以 manual 或 whippet 登錄同輪證據。只有全單最新一輪通過才能 inviteAcceptance，version 填 deploymentDigest，另附 evidenceDigest。summary、version 和 steps 會公開給報案人。邀請啟動既有確認提醒，報案人用 acceptTicket 回應。

## 同單案例

| 案例 | 操作與不變條件 |
| --- | --- |
| E01 | createTicket 的 DirectReport 只需 summary、description，產品可由入口帶入。sourceSystem、externalRef 不變更歸屬。ExternalReference 僅三欄，重讀失敗不得建副本。readTicket 的 original 與 publishedSummary 分離，無 AI 時 tasks 為空。委派才 queued，領件且有證據才 running。工作鍵依原單、輪次、輸入版本、階段與目標去重。 |
| E06 | supplementTicket 有效變更才提升 inputRevision，撤銷舊核准。acceptTicket 的 help 立即提升 controlVersion、封鎖派工與發布、建立待辦，再要求停止。takeover 轉人工，assign 不解鎖。停止與回收均確認後才 stopped。明確 return_ai 且最新輸入、權限與政策有效才可再派。 |
| E12 | readOperation 查原操作。claimed、sent_unknown、stopping 均先阻寫，committed_unacked 只重放原收據。reconcileOperation 查證未送或已安全回收後才可能重試，仍需重驗版本與權限。不得重複扣額、發布或交付。版本不符停止復工。 |

resolved 依原單授權確認解決，unresolved 沿用原單開新輪。內建單逾期結案另記 expired，必須重驗 [Q9、Q18](../../docs/requirements/unified-airedale.md) 全部排除條件。外部單僅依來源合法轉換。

[合成正反例](examples.cjs) 驗資料形狀與狀態組合。跨請求的原子性、去重、簽章、真實權限、時間、Worker 重啟與副作用次數須在服務整合時驗證。
