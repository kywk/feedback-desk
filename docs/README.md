# Airedale × Collie｜V1.0 文件入口

從零實作先讀[重建規格](../SPECS.md)與[畫面設計](../DESIGN.md)，接續開發先看[目前交接](tracking/handoff/current.md)。[歷史封存](history/README.md)只供追溯。

| 想了解 | 相關文件 |
| --- | --- |
| R13 整合 | [需求](requirements/ai-integration.md) · [機制與流程圖](architecture/ai-integration.md) · [分工](tracking/tasks/R13.md) · [驗收](tracking/acceptance-r13.md) · [紀錄](tracking/devlog/R13.md) |
| 產品與邊界 | [產品規格](requirements/product.md) · [73 項決策](requirements/workspace-refactor.md) · [詞彙](../GLOSSARY.md) · [交付 ADR](adr/0019-release-boundaries.md) |
| 使用與管理 | [工作區與授權](requirements/workspace.md) · [接單與同步](requirements/ticket-intake.md) · [AI 決策](requirements/ai-workflow.md) · [Collie 設計規格](requirements/collie-ui-design.md) · [Collie 功能規格](requirements/collie-workbench-spec.md) |
| 系統設計 | [部署與收件圖](architecture/overview.md) · [Monorepo](architecture/monorepo.md) · [Collie 工作區架構](architecture/collie-workspace-ui.md) · [ER 圖](architecture/domain-model.md) · [三庫資料字典](architecture/database.md) |
| 端到端流程 | [工單生命週期](workflows/ticket-lifecycle.md) · [AI 執行](architecture/agent-execution.md) · [派工時序](workflows/agent-dispatch.md) · [修復與驗收](workflows/repair.md) |
| 跨系統開發 | [OpenAPI、事件與四角色契約](../contracts/README.md) · [Jira](integrations/jira.md) · [GitLab](integrations/gitlab.md) · [MCP](integrations/mcp.md) · [Corgi](integrations/corgi.md) · [Whippet](integrations/whippet.md) |
| 維運與交付 | [儲存與復原](architecture/storage-operations.md) · [部署與 CLI](deployment/operations.md) · [路線圖及任務卡](tracking/roadmap.md) · [R12 現代工作區任務卡](tracking/tasks/R12.md) · [完成標準](requirements/acceptance.md) · [驗收矩陣](tracking/acceptance-matrix.md) |
| 接續開發 | [交接](tracking/handoff/current.md) · [RC 決議](tracking/release/RC.md) · [逐環境矩陣](tracking/release/RC-matrix.md) · [下一位 PM](tracking/handoff/next-pm.md) |
