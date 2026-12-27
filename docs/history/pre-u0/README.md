# Airedale 與 Collie

Airedale 讓報案人在原單補件、溝通與驗收。Collie 將內建報案、Airedale、Jira 和 GitLab 工單集中到工作區，讓工程師接單、分析與審查修復。兩站可獨立部署，未設定 AI 也能人工處理。

[重建規格](../../../SPECS.md) · [介面設計](../../../DESIGN.md) · [產品規格](../../../docs/requirements/product.md) · [文件索引](../../../docs/README.md) · [開發規則](../../../AGENTS.md) · [目前進度與待驗項目](../../../docs/tracking/handoff/current.md)

## 本機建置

在乾淨的隔離工作樹根目錄使用 Node 26.15.x、pnpm 12.30.1、Go 1.27.5 與 Make。

```sh
unset GOROOT
make bootstrap
make build
node apps/airedale-cli/dist/index.js --help
node apps/collie-cli/dist/index.js --help
```

單站建置用 `make build-airedale-web` 或 `make build-collie-web`。修改[契約](../../../contracts/README.md)後執行 `make generate`，核對差異並執行 `make check-generated`。建置完成後再執行 `make verify`，避免同時重建 CLI 產物。另跑 `python3 -B scripts/verify-r0.py` 和[雙引擎介面回歸](../../../tests/e2e/README.md#雙引擎介面回歸)。詳見[建置與目錄分工](../../../docs/architecture/monorepo.md)。

## 驗收與部署

V1.0 暫緩發行簽核。僅支援全新安裝及同版復工，驗庫失敗時停止並保留現場。

- [三庫初始化](../../../deploy/r2/README.md) · [帳號與權限](../../../docs/deployment/accounts.md) · [報案站隔離驗收](../../../deploy/acceptance/airedale/README.md) · [端到端測試](../../../tests/e2e/README.md)
- [獨立報案站建置、離線預檢與復工（Linux amd64）](../../../deploy/standalone/README.md)
- [發行建置](../../../scripts/release/BUILD.md) · [映像與網路](../../../deploy/v1/README.md) · [單站、DMZ 與整合環境](../../../scripts/release/LOCAL.md) · [同版驗收](../../../docs/testing/README.md)
- [維運](../../../docs/deployment/operations.md) · [診斷](../../../docs/deployment/observability.md) · [保存與清理](../../../docs/deployment/retention.md) · [備份與復原](../../../docs/deployment/recovery.md)

## 專案來源與授權

Airedale 獨立維護。採用 [Feedback Desk](https://github.com/aixwangtw/feedback-desk) 的修正前，逐項確認對現行介面與初始 SQL 的影響。

[MIT](../../../LICENSE) © 2026 Alex Wang
