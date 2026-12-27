# Airedale V1.0 文件入口

- 開工先讀[交接](tracking/handoff/current.md)、[重建規格](../SPECS.md)、[共同詞彙](../GLOSSARY.md)。
- 產品與設計見[47 則故事](requirements/product.md)、[Q1～Q35](requirements/unified-airedale.md)、[介面與原型](../DESIGN.md)。
- 工程依[模組與資料](architecture/unified.md)、[流程與競態](workflows/unified.md)、[交付 ADR](adr/0023-unified-release.md)。
- 執行依[分波計畫](tracking/roadmap.md)、[任務卡](tracking/tasks/U.md)、[驗收與指標](tracking/acceptance-u.md)、[U0 紀錄](tracking/devlog/U0.md)。

## 舊版回歸與證據索引

以下 R 系列規格保留沿用行為及舊版證據。與 U 系列衝突時以整併版為準。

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
