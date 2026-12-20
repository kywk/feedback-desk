# 技術環境

- 目標為 Vue 3、TypeScript、Vite、Pinia、Vue Router、Tailwind、Go、PostgreSQL、Flyway、S3 相容儲存。建置使用 Node 22.23.x、pnpm 11.25.0、Go Workspace（toolchain go1.27.4）與 Makefile。根鎖檔由建置整合者維護。R10 依 [layout.json](../deploy/v1/layout.json) 鎖定 Linux arm64 發行產物與映像，記錄完整提交 SHA。
- R0 文件驗證使用 Python 3 和 Node，契約驗證依[契約說明](../contracts/README.md)。舊根 npm 建置、Workers、Wrangler、D1 與 Collie 舊輪詢鏈已退役，不提供相容入口。
- 全部驗庫、壓力及復原驗證只用隔離資源和合成資料。真實整合需受控帳號與獲准環境。不得記錄金鑰、可用 URL、客戶原文或私人附件。
