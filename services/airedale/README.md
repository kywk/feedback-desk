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
