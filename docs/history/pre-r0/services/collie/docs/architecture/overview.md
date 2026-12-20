# Collie 目標架構

[跨服務架構、事件時序與資料庫啟動圖](../../../../docs/architecture/clean-baseline.md)

目標設計，尚未部署。參閱[業務需求](../../SPEC.md)、[來源契約](../requirements/ticket-integrations.md)及[部署決策](../../../../../../../services/collie/docs/adr/0005-modular-service-and-isolated-runner.md)。

## 部署與模組（Q31～Q33、Q40、Q41）

初期放在 `services/collie/`，自有相依性、建置、測試、設定、Docker 映像、部署文件與 AGENTS.md。目錄分為 cmd、internal、contracts、db、ui、deploy、docs。服務不得直接存取 Airedale D1。

| 執行位置 | 元件與責任 |
| --- | --- |
| DMZ | Airedale 管理原單、留言、驗收與精簡進度元件。提供依權限裁切的摘要、操作入口與工作台連結，不直連 Corgi 或內部程式庫 |
| 內網服務 | Go 模組化單體。REST 與 OpenAPI 3.1 提供操作，SSE 提供進度。內網主動連線至 Airedale |
| 內網工作台 | Vue 3、TypeScript、Vite、Tailwind CSS 與共用元件。集中管理待辦、工單、案例、修復、驗證、政策、整合及稽核。核准、接手等敏感操作在驗證身分後執行 |
| 資料層 | PostgreSQL 保存流程及持久化工作佇列，Flyway 管理遷移。初期不引入額外訊息系統 |
| 隔離執行環境 | Execution Runner 與 API 分離，管理工作目錄、工具、檢查及交付 |

以 Docker Compose 自行部署。規劃 `collie serve`、`collie worker`、`collie all`，最後一種合併 API 與背景工作，執行器仍隔離。內部分為來源轉接、接單、案例、流程、政策、Agent 調度、修復、驗證及稽核模組。使用結構化日誌與 OpenTelemetry。

預設單一企業部署，第一版以組織與業務專案隔離資料及權限。支援專案 RBAC、密鑰參照與輪替、稽核，預留 SSO／OIDC。公開註冊、訂閱及 SaaS 計費不在首版範圍。

## Corgi 消費契約（Q34～Q36）

每個業務專案可綁多個工單來源、程式庫、環境與 Whippet Workspace。預設對應一個獨立 Corgi Project 與 Project Key，必要時依環境拆分。密鑰僅由後端解析。真人操作使用已驗證的原始身分。無人值守使用平台核准的自動化身分，另記觸發者與核准者，此路徑須實測。

1. 以 Project Key 及 X-Gateway-User-ID 呼叫 `GET /v1/targets`，依發布版本解析四個角色的 Agent 或 Group。模型、Provider、指令、Skill 與執行工具由 Corgi 管理。無可用目標時等待或阻塞，禁止回退直連模型。
2. `POST /v1/tasks` 僅傳 target、input、idempotency_key。保存組織、專案、原始身分、金鑰譜系識別、輸入版本、階段、操作鍵與 task_id。逾時重送沿用原身分、鍵及內容，新工作另建鍵。
3. 輪詢任務，按需使用 resume 或 cancel。只有原任務仍有效且等待補充輸入時才可續行。需求改版、撤權或人工接手後隔離舊結果，重新評估。
4. 成功後用原身分讀取 /result，確認結果已獲 Gateway 釋出，驗證格式、範圍、來源版本及授權後才推進。Agent 建議不直接觸發外部寫入。

| 角色 | 必要上下文 | 版本化輸出 |
| --- | --- | --- |
| PM | 摘要、最新回覆、已知缺項 | 分類、缺項、建議動作、對外文字 |
| RD | 技術問題、授權範圍、證據 | 根因、風險、修復與驗證方案、變更參照 |
| Reviewer | 原始需求、實際差異、測試結果 | 審查發現、範圍偏差與證據 |
| QA | 驗收條件、修改範圍、部署版本 | 覆蓋範圍、結果、缺口與補測建議 |

交換結構化內容與證據參照，避免轉送完整對話。C0 版核心 API（Git `918c8c4cdfe4c492fcf3a305f498612f5f5a28b7:services/collie/contracts/openapi-v1.yaml`）與[服務操作契約](../../../../../../../services/collie/contracts/service-boundaries.md)涵蓋操作條件與拒絕行為。實作各波以供應商版本及實測回應核對。

## 證據與隔離執行（Q37、Q38）

原文留在來源，差異以 Git 為準，測試結果以 Whippet 為準。PostgreSQL 保存必要快照、結構化分析、關聯、狀態與稽核。大型檔案按需保存於本機或 S3 相容儲存，每次讀取核對權限。

Corgi 的 host_reference 模式由宿主接收並保存結果，僅憑回呼不得發布。gateway_verified 模式適用於具必要驗證步驟的文字結果，現行每階段上限為 32,768 位元組。大型證據不塞進任務輸出。契約依據為 Corgi 專案的 `contracts/http-v1.md`、`contracts/agent-resource-runtime-v2.md` 與 `docs/guides/consumer-integration.md`。

Runner 按修復任務建立獨立 Git worktree，遵守工作區路徑規範。消費 Corgi 工具授權後，另外檢查業務政策、操作鍵、路徑與核准版本。只執行允許的建置及測試指令，隔離 Git 與服務憑證，交付前核對實際差異。由 C6 隔離執行器實作現行契約，不依賴舊 Worker。

## 流程與恢復（Q39）

接單後分析，可轉入補件、說明、人工審查或授權修復。修復經審查、部署、驗證後才請報案人驗收。補件或驗收未通過時回到分析。每次重修重新檢查風險、授權與剩餘次數。結案以各來源工單為準。

跨階段保留暫停、阻塞、人工接手、取消與對帳狀態。服務重啟後依持久化紀錄恢復。送出留言、推送分支、建立 MR 或啟動重測後若結果不明，先核對外部收據。取消時立即禁止舊工作寫入，確認外部程序已回收且副作用已核對才可重派。租約到期本身不足以證明程序已停止。
