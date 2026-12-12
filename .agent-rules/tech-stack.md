# 技術與執行環境

[主規範](../AGENTS.md)

Airedale 的應用、CLI 與測試入口以 package.json 為準。DMZ 執行回報服務，內網 Collie 主動連線。Whippet 獨立部署並維護 Playwright 執行環境。修改串接時先讀 [整合契約](../docs/architecture/clean-baseline.md)。

- Airedale 使用 Node.js 22 以上開發，TypeScript、Hono、Wrangler 4、D1 與 R2。依[操作指南](../README.md)安裝。開發伺服器與驗庫共用 `.wrangler/state`，容器使用 `$DATA_DIR/state`。部署設定與個人登入分開管理。
- [Collie](../services/collie/README.md) 使用 Go 1.25、Docker Compose v2、PostgreSQL 17 與 Flyway 13.13.0。應用帳號和遷移帳號分離。未綁定時僅提供存活與就緒探針。
