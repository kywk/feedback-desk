# Collie · AI 工單處理平台

開發從[開工指南](docs/guides/kickoff.md)開始，依[實作計畫](docs/tracking/implementation-plan.md)分工，並用[環境準備清單](docs/research/readiness.md)確認各波所需證據。

**目前為 C0 設計基準。** 先開啟[離線互動原型](docs/ux/index.html)體驗報案、補件、審查與驗收。原型使用範例資料，沒有連接工單、Git 或模型服務。

| 工作 | 入口 |
| --- | --- |
| 確認產品與版本邊界 | [產品](PRODUCT.md) · [規格](SPEC.md) · [詞彙](GLOSSARY.md) · [50 項決策](docs/requirements/decisions.md) |
| 設計報案與工作台 | [UX](DESIGN.md) · [來源整合](docs/requirements/ticket-integrations.md) |
| 實作服務 | [架構](docs/architecture/overview.md) · [資料關聯](docs/architecture/data.md) · [流程](docs/workflows/lifecycle.md) |
| 核對操作與權限 | [服務邊界與收據](contracts/service-boundaries.md) · [整合測試情境](docs/testing/scenarios.md) |
| 串接外部服務 | [核心 API](contracts/openapi-v1.yaml) · [Ticket Adapter](contracts/ticket-adapter.md) · [Corgi](contracts/corgi-integration.md) |
| 規劃上線 | [部署](docs/deployment/topology.md) · [遷移與回復](docs/migration/cutover.md) · [驗收](docs/testing/acceptance.md) |
| 接手開發 | [開發規則](AGENTS.md) · [交接](docs/tracking/handoff/current.md) · [Wave 計畫](docs/tracking/waves.md) · [派工指令](docs/guides/dispatch.md) |

目前可驗證契約與原型。服務啟動、資料庫遷移及容器指令由 C1 實作後提供。
