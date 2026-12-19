# 技術環境

- 目標為 Vue 3、TypeScript、Vite、Pinia、Vue Router、Tailwind、Go、PostgreSQL、Flyway、S3 相容儲存。R1 使用 Node 22.23.x、pnpm 11.25.0、Go Workspace（toolchain go1.27.4）與 Makefile。根鎖檔由建置整合者維護。整合部署由 R10 提供，版本與映像須鎖定並記錄。
- R0 文件驗證使用 Python 3 和 Node，契約驗證依[契約說明](../contracts/README.md)。現行 npm、Workers、D1 及既有 Go 模組僅供回歸查證，勿將舊版部署為 V1。
- 全部驗庫、壓力及復原驗證只用隔離資源和合成資料。真實整合需受控帳號與獲准環境。不得記錄金鑰、可用 URL、客戶原文或私人附件。
