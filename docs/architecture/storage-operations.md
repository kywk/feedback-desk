# 資料儲存、部署與復原

第七輪[重構決策](../requirements/workspace-refactor.md)的實作與驗收依據。以下為驗收要求。R10 T24 依[部署契約](../../deploy/v1/README.md)及[發行清單](../../deploy/v1/layout.json)實作，V21、V22 待整合驗收。

## 資料所有權

| 服務 | 資料庫 | 主責資料 |
| --- | --- | --- |
| Airedale | airedale | 報案原單、對話、身分、附件參照與來源事件 |
| Collie | collie | 組織、工作區、來源綁定、內建原單、外部快照、分析、授權、任務、驗證及收據 |
| Webhook Receiver | receiver | 經驗證的暫存事件、取件狀態及確認收據 |

三庫可共用 PostgreSQL 伺服器，也可依網路區域分開部署。每庫有專屬遷移及應用角色，禁止跨庫查表。Collie 的 API、Worker 及 Scheduler 共用 Collie 資料庫。詳見 [ADR 0017](../adr/0017-service-databases.md)。

### 空庫初始化

三庫各自維護唯一的 `db/migrations/V1__init.sql` 與結構指紋 `db/manifest.json`。建立資料庫、角色及基本權限限受控維運流程。正式初始化不載入測試資料。

每庫獨立驗證 Flyway 歷史、唯一成功版本、內容校驗、結構指紋及有效權限。同版重啟保留資料與收據。既有非空未管理庫、錯版、缺件或權限漂移均停止該服務操作並保留現場。開發期間直接修訂 V1，使用全新隔離庫驗證，不清除舊卷或轉換歷史資料。

### 識別與隔離

應用程式產生 UUIDv7 主鍵。組織及工作區另有 slug，工單顯示編號、外部穩定 ID 及來源顯示編號分開保存。外部顯示編號變更不可建立第二張單。

Collie 組織資源必有 organization_id，工作區資源另有 workspace_id。複合外鍵限制同範圍關聯。API 和背景工作使用受 RLS 約束的應用角色，在每筆交易設定經驗證的範圍。測試缺少範圍、越界存取、同一連線先後處理不同租戶，以及未獲授權的跨工作區關聯。

成員權限、工單狀態、評分、核准、任務、租約及查詢條件使用明確欄位。模型參數、去敏事件快照、AI 結構化內容及外部中繼資料可用 JSONB。檔案以物件參照連結。

## 事件與工作

依 [ADR 0018](../adr/0018-postgres-delivery.md)，保留 tickets、ticket_versions、ticket_events、workflow_runs、workflow_events、work_items、outbox_events、operation_receipts、audit_logs 的職責。事件與稽核採追加紀錄。允許依當前狀態查詢，保留對輸入版本、授權、操作者及執行成果的追溯。

工作佇列以 SKIP LOCKED 競領，支援優先序、延遲、心跳、租約、取消、退避、失敗隔離與工作區併發限制。驗收涵蓋重複送件、兩個 Worker 同時領件、舊租約回寫、發送後程序中斷及回收未確認。外部副作用未釐清前不得盲目重派。

## 物件、憑證與保存

使用 S3 相容儲存。airedale-attachments 保存來源附件，collie-evidence 保存受控證據，collie-artifacts 保存差異及執行產物。各桶獨立授權。Jira、GitLab 附件預設僅存參照及中繼資料，依權限按需取得，必要時才留存受控證據快照。

支援內建加密與外部 Secret Provider。內建主金鑰由部署環境或掛載 Secret 提供，與資料庫分開保存，支援版本及輪替。管理畫面不回顯完整憑證。任務、提示詞、日誌及稽核不得包含密鑰原文。

| 資料 | 預設保存 |
| --- | --- |
| 工單、正式留言、修復方案及核准 | 長期 |
| 稽核紀錄 | 365 天 |
| AI 分析結果 | 180 天 |
| 測試截圖及執行產物 | 90 天 |
| AI 詳細執行日誌 | 30 天 |
| Webhook 原始暫存 | 7 天 |
| 已完成的 Runner 工作目錄 | 24 小時 |

組織與工作區可設定保存政策。提供用量統計、預覽、指定案件保留及清理稽核。管理者明確啟用後才執行定期清理。不得因重啟或初始化清除資料。

## 部署與復原驗收

目前有[離線建置入口](../../scripts/release/BUILD.md)。以完整提交 SHA 組裝後，核對 `dist/v1/{sha}/linux-arm64/manifest.json` 的版本、檔案摘要、契約與映像 ID。此基準尚無 `deploy/v1/compose.yaml`、`scripts/release/local.sh`、`scripts/ops/v1.sh` 或 `make up-airedale`、`make up-collie`、`make up-all`。

V21 須為 airedale、collie、dmz、all 分別建立新隔離環境。infra 提供 PostgreSQL 與 S3，dmz 由內網主動取件，runtime、runner、observability 需明確啟用。初始化、首帳、救援、備份及還原限受控入口逐次驗權與稽核。一般 CLI 不得執行。

觀測須驗證去敏 JSON 日誌、Request ID、Trace ID、Prometheus、存活與就緒探針，以及佇列、Agent、AI 與來源健康度。三站建立[本機 OpenTelemetry 上下文](../deployment/telemetry.md)，跨站匯出仍未接入。

V22 須驗證跨桶拒讀、保存與清理、主金鑰輪替及隔離還原。備份涵蓋三庫、物件、Collie 私有附件、設定、金鑰版本及未結操作紀錄。使用同版產物與新卷還原，驗庫、核對物件摘要及解密能力，依原操作鍵與收據對帳後才復工。未釐清結果不得重建 MR 或重送留言。
