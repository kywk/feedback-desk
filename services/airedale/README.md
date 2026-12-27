# Airedale 內建報案與排程

掛載範圍見[整併契約](../../contracts/unified/README.md)。只在新裝空庫或與本版 V1、manifest 一致的環境啟動。以應用程式身分提供 `DATABASE_URL`，從本目錄啟動 `go run ./cmd/airedale`。預設監聽 `127.0.0.1:8080`。驗庫失敗時保留資料與歷史，停止啟動。

## 報案與附件

在工作區開啟 `publicReporting` 並指定 `defaultProductId` 才能使用公開連結。公開工作階段限 15 分鐘送一單，首次成功回應提供 30 天限單憑證。相同操作鍵及內容可重取建單收據，憑證只顯示一次。請勿記錄請求本文、憑證或簽章。

附件使用私有桶。設定 `AIREDALE_S3_ENDPOINT`、`AIREDALE_S3_REGION`、`AIREDALE_S3_BUCKET`，以執行環境注入 `AIREDALE_S3_ACCESS_KEY` 與 `AIREDALE_S3_SECRET_KEY`。採 HTTPS，僅本機 127.0.0.1 測試允許 HTTP。上傳上限 32 MiB，須在 15 分鐘內完成驗證及認領。下載重驗原單與留言可見性。

## 提醒與外送

在 API 程序設定 `AIREDALE_SCHEDULE_WORKSPACES`，每項為「組織 UUIDv7/工作區 UUIDv7」，多項以逗號相隔，不加空白。只列經授權處理的工作區。未設定會記錄停用並跳過提醒、逾期結案與通知派送。格式錯誤會拒絕啟動。程序啟動立即處理一次，之後每分鐘巡查，逐工作區重驗狀態。

預設從正式提出解答起算，滿 3、7 天提醒，滿 14 天重驗[逾期排除條件](../../docs/requirements/unified-airedale.md#q18-逾期結案例外)。停機後只補最近一次到期提醒。到達結案期限就不再補送。逾期和報案人確認解決分開記錄。

通知端點由受權維運者預先核准、驗證並綁定成員。訂閱只接受端點識別碼。依 `notification_endpoints.secret_ref` 將至少 32 位元組的金鑰注入 `AIREDALE_WEBHOOK_KEY_<ref>`，參照只用英數與底線。使用 HTTPS，僅迴環測試允許 HTTP，不跟隨重新導向。

接收端先核對 `X-Timestamp` 時間窗，再用同一金鑰對時間戳原字串、句點及原始本文串接的位元組計算 HMAC-SHA256，比對 `X-Signature` 的 `sha256=` 加十六進位摘要。按 `eventId` 去重，持久化後回 204。同事件異內容回 409。通知只提示狀態有變，請持有效身分回查原單。

## 初判與復工

每個 `airedale-worker` 程序只處理一個工作區。設定 `DATABASE_URL`、`AIREDALE_ORGANIZATION_ID` 和 `AIREDALE_WORKSPACE_ID`。啟動先驗庫，再對帳及處理 PM 任務，每 15 秒巡查。送達不明時依原收據查回。僅收到清理回報仍要等待可信的停止及回收證據，勿直接重派。

API 與 Worker 透過受保護的環境變數 `AIREDALE_GATEWAY_CONFIG` 讀取 JSON 陣列。每筆包含 `organizationId`、`workspaceId`、`grantId`、`kind`、`protocol`、HTTPS `endpoint`、`authType`、`secret`、正整數 `version` 和 `approved`。只啟用已核准且唯一匹配的授權。試跑另須正數 `trialTokens`。憑證不可放進版控、命令列、前端或日誌。

- `managed` 使用 `responses` 或 `chat_completions`，以 `bearer` 驗證。
- `corgi` 使用 `a2a_1.0` 和 `bearer`，端點填站台根網址，核對 `parentRef`、子專案與卡片摘要。簽章公鑰 `publicKey` 採 Base64 編碼的 Ed25519 公鑰。
- `external` 的 `a2a_1.0` 僅作純文字諮詢，使用 `bearer` 或 `api_key`。派送前核對卡片摘要。MCP 與 Bridge 尚未開放正式模型派送。

無可用服務時保留人工流程。試跑回報 running 或 unknown 時沒有背景輪詢。成本缺值時保留預算上限，使用量顯示未知。

## 工程執行節點

工程任務沿用同一個工作區 Worker。啟用前先核對程式庫授權、政策版本、獨立審查者與預算。管理 API 的密鑰讀取角色與設定見[統一契約](../../contracts/unified/README.md)。連線探測只允許 `AIREDALE_CONNECTION_ENDPOINTS` JSON 陣列內精確匹配的組織、類型、端點及固定 IP，欄位為 `organizationId`、`kind`、`endpoint`、`ip`。本機庫以 `AIREDALE_REPOSITORY_ROOT` 下的受控路徑為限。

| Worker 設定 | 用途 |
| --- | --- |
| `AIREDALE_REPAIR_OBJECTS` | 可信節點提供的去敏輸入與封存證據，與執行根分開 |
| `AIREDALE_REPAIR_ROOT` | 執行者持有的專屬 0700 正規絕對路徑 |
| `AIREDALE_REPAIR_RUNNER` | 受信任的 [repair-runner](../../runtimes/repair-runner/README.md) 絕對路徑 |
| `AIREDALE_REPAIR_DIGEST` | 發行時核准的執行器摘要，格式為 `sha256:` 加 64 位小寫十六進位字元 |
| `AIREDALE_REPAIR_PREAUTH` | 選用，維運人員預先核准的單一授權檔絕對路徑，須由執行者持有、權限 0600，禁止連結 |

物件根下以組織、工作區、工單 UUID 及輸入版本原始位元組的 SHA-256 小寫十六進位值分層。受控節點負責更新 `targets.json` 的逐庫基底、路徑與部署順序，分支前進時撤下舊觀測。每庫只交付去敏的唯讀 `base/src`、原始 commit 及按任務與嘗試綁定的補丁物件。詳見 [Targets](internal/repairobjects/targets.go) 與[封存讀寫](internal/repairobjects/objects.go)。禁止由模型指定主機路徑。缺少隔離、授權不符或無法確認回收時禁止交付，保留隔離目錄與證據待查。

預授權檔採 JSON，包含 `organizationId`、`workspaceId`、`repositoryId`、`branch`、`baseCommit`、`allowedPaths`、`policyVersion`、`risk`、`expiresAt`（RFC 3339）。僅自主模式下單庫、高信心、R1 或 R2 且獨立審查通過的同一方案可使用。派工後的摘要與期限只供稽核，執行與交付仍要重讀授權。R3 必須有人核准並獨立審查，R4 只能分析。任何模式均禁止自動合併及正式部署。

## GitLab 交付與部署後驗證

未設定 `AIREDALE_GIT_PROJECTS` 時 Worker 跳過交付。設定值為 0600 正規絕對路徑，檔案內容採 JSON 陣列。每個項目按 `OrganizationID`、`WorkspaceID`、`RepositoryID` 綁定 `Origin`、`ProjectPath`、數值 `ProjectID`、`Token`、`EnvironmentID` 及 `Environment`，私有憑證鏈另提供 `CAFile`。正式環境只允許受控 HTTPS 站台。API 查證部署也須能以唯讀權限核對同一設定與證據。

每次交付在寫入前記錄意圖。分支與 MR 分兩次建立，任一步驟失去回應時只按原操作查回。查不到一致證據時保留原狀，請人工核對，不可重送。人工合併及部署後，目標分支仍須指向該合併版本，GitLab 須提供非機器人的合併者、未啟用自動合併的記錄與成功部署的時間和版本。依[部署驗證](internal/verification/README.md) 匯入可信 Whippet 執行及 QA 收據或人工實測記錄。版本、環境或驗證輪次不符不得邀請驗收。

## Jira 與 GitLab 來源

將來源站台列入 `AIREDALE_CONNECTION_ENDPOINTS` 並通過連線探測。選定組織連線、專案及有效授權。輪詢需要 read、sync，Webhook 需要 read、webhook，混合模式需要三者。外部原單的結案與重開由原站決定。

- API 用 `AIREDALE_EXTERNAL_VERIFIER_KEY` 驗證個人綁定。值為 Ed25519 公鑰的無填充 base64url。身分服務以 Go JSON 字串陣列順序簽署 `["airedale.external.v1",org,ws,userID,connectionID,instanceKey,externalUserID,stamp]`。證明由 Unix 秒字串、句點、無填充 base64url 簽章組成，有效 300 秒。
- `AIREDALE_EXTERNAL_CREDENTIALS` 為 JSON 陣列，每筆含 organizationId、workspaceId、connectionId、instanceKey、externalUserId、secretRef、secretVersion。個人憑證和連線服務憑證須分開，逐單核對原站身分與權限。
- 直連與 DMZ 的 HTTPS 入口分別設 `AIREDALE_WEBHOOK_ORIGIN` 和 `AIREDALE_RECEIVER_ORIGIN`。`AIREDALE_SOURCE_VERIFIERS` 為 JSON 陣列，按 organizationId、workspaceId、connectionId、instanceKey、projectRef、ingress 綁定獨立的 secretRef 與 secretVersion。
- 專用 Worker 設 `AIREDALE_SOURCE_SYNC=1`，沿用 DATABASE_URL、AIREDALE_ORGANIZATION_ID、AIREDALE_WORKSPACE_ID、端點清單與 Vault 雙設定。啟動即掃描，隨後每 15 秒檢查各來源同步時間，續讀重疊五分鐘。DMZ 另設 `AIREDALE_RECEIVER_URL` 與 `AIREDALE_RECEIVER_PULL_TOKENS_FILE`。此程序只消費外部原單的新初判請求。內建單與工程任務仍由一般 Worker 處理。

外部初判另需設定 `AIREDALE_GATEWAY_CONFIG`、工作區與來源自動初判、有效 PM 路由和預算。歷史匯入不補派。領件與採用前須能重讀原站並核對輸入，模型只收到遮蔽後的標題、描述與證據代號。初判建議交人工審核，不自動發送原站留言。開發人員可在詳情接手本機作業，已送出但無結果的嘗試保留待對帳，不可重派或重複扣額。

DMZ 取件權杖檔每輪重讀，請設為 0600，須為群組及其他人無權限、最多 1 MiB 的一般檔案，禁止符號連結。權杖限不含空白的可見 ASCII。JSON 陣列每筆包含 organizationId、workspaceId、bindingId（source_bindings.id）與 pullToken。綁定 ID 和權杖各自須全檔唯一。格式錯誤時拒絕整檔。缺項、重複或範圍不符的綁定不送出，其他有效綁定繼續。收到 401 時請核對該綁定的憑證，不會借用其他權杖。禁止將權杖寫入日誌、命令列或版本庫。

### 主服務直連

API 同時設定 `TLS_CERT` 和 `TLS_KEY` 才以 HTTPS 啟動，缺一拒啟。直連通知要求請求本身使用 TLS，轉送標頭無法替代。建立來源後，在 `AIREDALE_SOURCE_VERIFIERS` 的 direct 項目補上 bindingId（通知網址末段的綁定 ID），保留原有組織連線 connectionId，重啟套用。Jira 以 X-Hub-Signature 驗原始本文，GitLab 以 X-Gitlab-Token 驗證。相同事件與本文重送回原收據，事件識別碼相同但本文不同回 409。
