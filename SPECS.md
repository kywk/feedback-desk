# Airedale 重建規格

照本頁順序可重建同一套系統。目標是讓一張報案從提交、AI 初判、人工介入到驗收都能追溯。本頁定義骨架與不變條件，細節由連結文件負責。

| 要重建的內容 | 唯一依據 |
| --- | --- |
| 使用情境與規則 | [產品故事](docs/requirements/product.md)、[決策 Q1～Q35](docs/requirements/unified-airedale.md) |
| 模組、資料責任、公開操作 | [整併架構](docs/architecture/unified.md)、[ADR 0021](docs/adr/0021-unified-airedale.md)、[0022](docs/adr/0022-modular-airedale.md)、[0023](docs/adr/0023-unified-release.md) |
| 狀態、競態、中斷 | [流程](docs/workflows/unified.md) |
| 欄位、路徑、狀態碼 | [OpenAPI](contracts/unified/openapi.yaml)，共 170 項操作 |
| 資料表、RLS、權限 | [主庫 V1](services/airedale/db/migrations/V1__init.sql)、[Receiver V1](services/webhook-receiver/db/migrations/V1__init.sql) |
| 畫面與互動 | [DESIGN.md](DESIGN.md) |
| AI 接入與限制 | [AI 契約](docs/requirements/ai-integration.md) |
| 程序、埠、映像、環境變數 | [layout.json](deploy/v1/layout.json) |
| 用詞 | [詞彙表](GLOSSARY.md) |

進度與未驗項目見[交接](docs/tracking/handoff/current.md)。R 系列的同號問題只在其文件內有效。

## 系統形狀

- **單站**：一個 HTTPS gateway 提供 Web、`/api/v1`、`/mcp` 與直連 Webhook。API、Worker 及管理命令是同一個 Go 模組的三個程式，共用一座 PostgreSQL 16。附件放私有 S3 相容儲存。
- **選配 DMZ**：Receiver 只收經驗證的通知，使用獨立專庫。內網主動拉取，先落盤再確認。
- **執行隔離**：修復執行器不持有主庫帳號、站台密鑰或 Docker socket。
- **Web**：Vue 3 的 setup 函式與 `h()`、hash 路由、自有請求層，無狀態管理套件。工作階段與案件只存記憶體。
- **契約優先**：OpenAPI 產生 TypeScript 用戶端，Go handler 以同一份操作清單核對掛載。

## 角色

`reporter`、`developer`、`reviewer`、`viewer`、`workspace_admin` 屬工作區，可多重指派。組織管理員與平台管理員另行授予，彼此不可推定。公開報案與限單查詢使用短效或限單憑證。服務、CLI、API 與巡檢權杖依操作範圍授權。頁面對照見 [DESIGN](DESIGN.md#導覽與權限)。

## 不變條件

1. **先驗權**：每個請求在同一交易中重驗身分、工作區與來源授權，再查收據。資料表以組織、工作區複合鍵與 RLS 隔離，缺少範圍即拒絕。
2. **寫入可重送**：冪等鍵按主體、工作區、操作與目標隔離。同鍵同內容回原收據，異內容回 409。更新須帶強 ETag，缺少回 428，過期回 412。202 只代表已持久受理。
3. **同交易提交**：狀態、收據、稽核與待送事件一起成功或一起回滾。
4. **來源擁有原單**：外部單只留授權快照，每次讀取即時向來源重驗。同一綁定只驗一次帳號與專案，再以最多 6 個並行請求讀單。單張失敗只略過該張。
5. **版本封鎖**：接手、失權、結案或輸入改變先提高版本，再停止在途工作。舊結果只能記為拒用。
6. **內容分離**：原文、整理結果、團隊草稿與公開回覆分開保存。AI 出處不因審閱而消失。
7. **沒有 AI 也能用**：報案、接單、對話、交接與驗收不依賴模型。
8. **資料庫單版**：每庫一份 V1，附結構指紋。只允許空庫新裝或同版復工，不符即停。
9. **前端清空**：切換範圍、失權或過期時清除內容、取消請求、丟棄晚到回應。

## 重建順序

| 步驟 | 產出 | 通過條件 |
| --- | --- | --- |
| 1 契約與詞彙 | OpenAPI、正反例、產生的用戶端 | `make test-contracts check-generated` |
| 2 資料庫 | 兩份 V1、指紋、驗庫工具 | 空庫建置後 RLS 與最小權限檢查通過 |
| 3 身分與工作區 | 登入、選區、角色、權杖 | 跨租戶與撤權案例全部拒絕 |
| 4 直接報案 | 報案、附件、對話、驗收、公開入口 | E01、E04、E05，無 AI 仍可完成 |
| 5 Web 外殼與工作台 | 登入、導覽、清單、看板、詳情 | [瀏覽器回歸](tests/e2e/README.md) |
| 6 AI 初判與人工決策 | Worker、派工、停止、審查 | E06、E12，接手後晚到結果不得寫入 |
| 7 外部來源 | Jira、GitLab、Webhook、Receiver | 撤權即不可見，重送不重複 |
| 8 工程與知識 | 修復、案例、知識、報表 | 撤權後引用消失，報表可由事件重建 |
| 9 發行 | 離線包、啟停、備份復原 | [驗收矩陣](docs/tracking/acceptance-u.md) 對同一 SHA 簽核 |

第 4 步前先完成停止派工與封鎖舊寫入，才能啟用 AI。各步完成即執行 `make verify` 與[實庫測試](.agent-rules/verification.md)。

## 規格變更

已核定行為互斥時，記錄受影響的決策與案例，只暫停衝突操作。欄位、目錄與計算方式可由負責人補齊，須連動契約、測試、文件與交接。未實作的入口不得宣稱可用。
