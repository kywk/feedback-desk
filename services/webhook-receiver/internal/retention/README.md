# Receiver 保存與清理

單包 DMZ 情境沿用 RECEIVER_ADDR、RECEIVER_ROUTES、TLS_CERT、TLS_KEY、DATABASE_URL（receiver_app）與 Receiver 專屬 DB_MANIFEST。只適用空庫新裝或同版驗庫通過的復工。管理監聽與排程預設均關閉。公開的 8443、gateway 和 dmz-egress 都不代理此管理入口。

如需管理，另設定 RECEIVER_RETENTION_ADDR（例如 127.0.0.1:9444）、RECEIVER_RETENTION_CA（專用用戶端 CA PEM 路徑）及 RECEIVER_RETENTION_GRANTS（限服務讀取的 JSON 陣列檔路徑）。沿用服務端憑證，限同一網路命名空間的迴環位址與 TLS 1.3 mTLS。設定不完整時拒絕啟動。

- 每筆授權包含 routeId、actorId 兩個 UUID。人工授權另填 certSHA256（用戶端葉憑證 DER 的小寫 SHA-256 十六進位值），排程授權另填 scheduled 為 true，兩者分筆。每次取得路由鎖後及寫入提交前重驗。
- 只有 RECEIVER_RETENTION_SCHEDULE=true、該路由排程授權及政策 enabled 同時成立才定期清理。啟動一小時後首次執行，此後每小時一次。關閉定期清理仍可人工預覽與確認。

## 統一契約

以 [OpenAPI](../../../../contracts/unified/openapi.yaml) 的 /ops/v1/routes/{routeId}/retention 為基底。GET 取得 days、enabled、holds 與強 ETag。四項寫入均需 application/json、Idempotency-Key 及該 ETag 的 If-Match。相同路由、操作者、操作、版本與有效輸入的同鍵重送回原結果，異用同鍵回 409。新鍵缺版本回 428，舊版本回 412。所有結果禁止快取。

| 方法與尾段 | 輸入 | 202 結果 |
| --- | --- | --- |
| PUT /policy | days 1～3650，enabled 省略視為 false。初始 7 天 | operationId、receiptId、resourceId（路由） |
| PUT /hold | resourceId（投遞 UUID）、held | 同上，resourceId 為投遞 |
| POST /preview | before（RFC 3339），只考慮更早收到的投遞 | previewId、count |
| POST /execute | previewId，限原操作者在五分鐘內確認一次 | operationId、receiptId、resourceId（路由） |

執行時重查相同截止點、政策版本與候選版本。只清已過期、已達保留天數且有相符 ACK 的原文，跳過隔離、保留及未決項目。預覽失效或候選改變須重新預覽。收據與清理稽核同交易落盤，保留投遞識別、摘要與 ACK。

## 隔離驗證

一般 go test 不開服務。整合由 QA 以專用空庫完成 V1 與指紋驗證，再套用 test.sh 內的合成 SQL，提供迴環 Q61_PORT、PGPASSWORD 及絕對路徑 DB_MANIFEST，執行 go test -count=1 -run '^TestRetention$' -v ./internal/retention。確認案例未跳過。如需單獨執行，sh internal/retention/test.sh 限本機 Linux arm64 Docker、已備妥的 Go 工具鏈、模組及映像。腳本在 ~/workspace/tests/airedale/u9-01-receiver/docker/ 建立隨機專屬目錄，僅掛載其下的 PostgreSQL 資料、初始化檔及遷移檔，驗後清除專屬容器與資料並保留映像。容器移除失敗時保留 KEEP.md 供查核。
