# 專案結構

| 位置 | 責任 |
| --- | --- |
| `apps/airedale-web`、`apps/airedale-cli` | 單一 Web 與 CLI，只呼叫公開 API |
| `services/airedale` | API、Worker、管理命令、主庫 V1 |
| `services/webhook-receiver` | 選配 DMZ 收件與獨立專庫 V1 |
| `services/dbcheck` | 驗庫 |
| `runtimes/` | Agent runtime、Bridge、隔離修復執行器 |
| `packages/` | 共用樣式與產生的用戶端 |
| `contracts/unified` | OpenAPI 與正反例，唯一機器契約 |
| `deploy/v1`、`scripts/release` | 部署清單與離線包 |

模組與資料責任見[整併架構](../docs/architecture/unified.md)。前端不得讀後端內部模組，各服務不得直查他庫。

舊 Collie 程式已移除，最後版本在 Git `17b4926`。`contracts/collie` 只供整併契約核對操作對應，勿依其實作。
