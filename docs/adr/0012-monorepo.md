# 獨立建置報案網站、工作台與後端服務

現行 Worker 同時產生畫面和查詢資料，CLI 發行包也依賴網站建置結果。採用[分專案的 Monorepo](../architecture/monorepo.md)，讓兩個 Vue 前端、CLI 與後端服務可獨立建置，跨專案以公開契約及共用套件協作。

Collie 維持模組化單體，API、背景工作與排程可以分開擴充，避免將每個領域拆成需要各自維運的服務。執行程式碼的 Runner 延續[隔離原則](0005-modular-service-and-isolated-runner.md)。
