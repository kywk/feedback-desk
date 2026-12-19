# 服務各自建庫，Collie 在同一結構隔離租戶

Airedale、Collie 與可選的 Webhook Receiver 可以分開安裝，因此各自持有 PostgreSQL 資料庫、遷移帳號、應用帳號及唯一的 Flyway V1。允許共用伺服器，服務間只透過 API 或事件交換資料，DMZ 中繼不需要連入 Collie 資料庫。

Collie 在同一套資料表服務多個組織，減少逐租戶建庫與更新的維運成本。應用授權、組織與工作區複合外鍵、PostgreSQL 列級安全性（RLS）共同限制資料存取，API 與背景工作都必須提供已驗證的交易範圍。
