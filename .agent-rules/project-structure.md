# 專案結構

以 [Monorepo 目標樹](../docs/architecture/monorepo.md)及[三庫設計](../docs/architecture/database.md)為準。apps 管 UI 與 CLI，services 管服務和各自的 V1、驗庫及測試，runtimes 管執行隔離，packages 管共用元件與用戶端。跨服務規格由根 contracts 維護。禁止前端讀取後端內部模組、直接查他庫或手改產生的用戶端。

跨系統需求、ADR 及派工集中於 docs。根 GLOSSARY 指向唯一領域詞彙。舊 src、client、migrations 仍是目前執行碼，搬移要同步修改建置、容器、測試及使用說明。
