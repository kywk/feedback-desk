# Collie 管理 API

從 services/collie 啟動 collie-management，使用 DATABASE_URL 指向 collie_app。DB_MANIFEST 預設為 db/manifest.json，COLLIE_MANAGEMENT_ADDR 預設為 127.0.0.1:8080。啟動時比對 V1、結構指紋、角色及權限。管理操作限人員工作階段，現有 Token 作用域只涵蓋工單與巡檢。

## 組織候選資格

由受控核准流程在目標組織預建 organization_members，使用一般成員 member、suspended 及初始 row_version 1，僅適用未停用的人員。候選人尚無成員權限，清單不列出。組織管理員以已知 userId 取得 eligible 和 ETag，再用 If-Match 將角色及 state 設為核准角色與 active。缺少該組織紀錄或已撤銷回 404。既有成員停用後版本已遞增，仍顯示 disabled。核准流程須保留此初始狀態的用途。

## 外部帳號證明

受信驗證端確認來源實例、登入者與穩定帳號後，以專用 Ed25519 私鑰簽署以下順序的 UTF-8 JSON 字串陣列。使用 Go encoding/json.Marshal 的緊密編碼及預設跳脫，UUID 一律小寫。

```json
["collie.external.v1","organizationId","workspaceId","userId","connectionId","instanceKey","externalUserId","issuedAt"]
```

第一項是固定綁定用途。userId 取自工作階段，instanceKey 取自啟用且在該工作區仍有 read 授權的連線。externalUserId 使用來源的穩定識別碼，不接受姓名或 Email 推斷。issuedAt 是十進位 Unix 秒字串，不帶正號與前導零。只接受簽發後未滿 300 秒的證明，拒絕未來時間。解除後再綁須重新簽發，簽發時間須晚於解除時間。

proof 為 `issuedAt.signature`，以句點分隔。signature 為 64 位元組簽章的無填充 base64url。COLLIE_EXTERNAL_VERIFIER_KEY 設定 32 位元組原始公鑰的無填充 base64url。未配置或驗證失敗回 422。私鑰留在驗證端。

## AI 連線探測

管理程序的 COLLIE_CONNECTION_ENDPOINTS 逐項核准完整 HTTPS URL，COLLIE_AI_PROBE_CIDRS 另列可撥接的 IP 網段，兩者均以逗號分隔。未列網段時 AI 探測拒絕連線。每次撥接核對解析後的位址，拒絕回環、連結本地及多播。核准網段應限於服務實際需要的範圍。

探測只對原端點送出不帶憑證的 HEAD，不跟隨重新導向。checks.transport 表示可達性，401 代表已收到 HTTP 回應，failureReason 為 unauthorized。身分及動作權限沒有獨立證據時為 unknown，不得據此派工。A2A 新增時必填 authScheme，更新省略時沿用原值。更換驗證方式或 secretRef 後須重新授權及同步目錄。

## 本機回歸

只對全新隔離庫設定 T04_TEST_DATABASE_URL，使用 collie_app 連線。執行 `unset GOROOT` 後在 services/collie 執行 `go test -race ./internal/workspace ./cmd/collie-management`。測試會建立合成資料並保留現場。
