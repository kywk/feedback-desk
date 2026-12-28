# 技術環境

- Node 26.15.x、pnpm 12.30.1、Go 1.27.5（單一 go.work）、Python 3.11.4 以上、Make。操作前執行 `unset GOROOT`。
- Web 使用 Vue 3（`defineComponent` 加 `h()`，僅用 setup，不用 SFC、Router 或 Pinia）、TypeScript、Vite 與純 CSS。測試使用 Node 內建測試器及 Playwright。
- 後端使用 Go 標準函式庫 HTTP、pgx、PostgreSQL 16（RLS）、Flyway、S3 相容儲存、nginx。發行版本鎖定於 [layout.json](../deploy/v1/layout.json)，目標 Linux arm64。
- 新增執行期依賴前先確認標準函式庫或既有套件不足。
- 不記錄金鑰、可用 URL、客戶原文或私人附件。
