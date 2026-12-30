# 技術環境

- Node 26.15.x、pnpm 12.31.0、Go 1.27.5（單一 go.work）、Python 3.11.4 以上、Make。操作前執行 `unset GOROOT`。
- Web 使用 Vue 3（`defineComponent` 加 `h()`，僅用 setup，不用 SFC、Router 或 Pinia）、TypeScript、Vite 與純 CSS。測試使用 Node 內建測試器及 Playwright。
- 後端使用 Go 標準函式庫 HTTP、pgx、PostgreSQL 16（RLS）、Flyway、S3 相容儲存、nginx。發行版本鎖定於 [layout.json](../deploy/v1/layout.json)，目標 Linux arm64。
- 應用型別檢查用 TypeScript 7。`openapi-typescript` 與 `check-boundaries.mjs` 需要舊版 JS API，因此根目錄與用戶端套件留在 6.0.3。
- 升級版本時一併修改 [layout.json](../deploy/v1/layout.json)、`scripts/release/layout.py` 的版面摘要、`build.py`、`rc.mjs`、Makefile、`package.json`、CI、測試腳本與文件，再跑 `pnpm audit` 與各模組 `govulncheck`。
- 新增執行期依賴前先確認標準函式庫或既有套件不足。
- 不記錄金鑰、可用 URL、客戶原文或私人附件。
