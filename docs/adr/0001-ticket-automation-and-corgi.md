# 工單接單獨立化，AI Agent 統一由 Corgi 提供

新版設計沿用[獨立接單](0008-workspace-intake.md)，由 [ADR 0009](0009-ai-role-providers.md) 取代 Corgi 單一供應限制。現行部署仍依原規範執行。

為讓 Jira 等工單系統在未安裝 Airedale 時也能使用同一套自動化流程，Collie 獨立部署並持有自己的處理紀錄與儲存空間，初期與 Airedale 共用程式庫。所有 AI Agent 統一由 Corgi 提供，避免各入口自行管理模型與執行環境。

來源工單系統掌管原單、留言與結案。Collie 掌管處理流程、授權、審查與執行紀錄，來源結案或人工接手後停止後續自動寫入。跨來源工程師工作台可單獨使用或內嵌於 Airedale，報案人留在原系統互動。

舊執行鏈依[單一版本計畫](../history/pre-r0/docs/tracking/clean-baseline.md)移除，禁止並行啟動。

角色與操作規則見[工單服務需求](../history/pre-r0/docs/requirements/ai-ticket-service.md)。
