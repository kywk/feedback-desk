# T24 三站 HTTP 追蹤

適用於 `airedale-api`、`collie-management`、`receiver` 的主 HTTP 入口。receiver 的獨立 mTLS 維運入口不在範圍內。

## Compose 注入

預設省略 `METRICS_ADDR`。僅在 observability 啟用且抓取路徑已隔離時，逐站設為該容器的 RFC 1918 IPv4 加固定埠 9464，或使用同網路命名空間的 `127.0.0.1:9464`。拒絕萬用位址、主機名及其他埠。設定錯誤或綁定失敗會停止服務。

- 維持[原部署網路邊界](../../deploy/v1/README.md)。禁止三站共用觀測網路或讓 DMZ 與內網互通。可由同命名空間的受控抓取器讀回環介面。未配置前維持關閉。
- 獨立 HTTP listener 只提供 `GET /metrics`，無驗證及加密。私有位址本身無法限制來源，須由網路政策只允許該區抓取器。禁止發布主機埠、由 gateway 轉送或使用公開業務埠抓取。
- Prometheus 目標分站設定，僅輸出 `http_requests_total`，唯一標籤 `status_class` 固定 1xx 至 5xx。程序重啟歸零，抓取本身不計數。分站啟用及實際抓取見[觀測操作](../../deploy/v1/RENDER.md)。

## 請求查核

每次進入主 handler 時以安全亂數建立本機 OpenTelemetry Trace API 非記錄型 SpanContext，忽略傳入的追蹤欄位。用回應的 `X-Trace-ID` 或 `X-Request-ID` 比對受控 stdout 的單行 JSON。

只記錄 service、at（UTC 起始）、trace_id、span_id、request_id、status、duration_us。未明示狀態視為 200，異常中止歸 500，可能與已送出的狀態不同。標準 HTTP 伺服器的原始 panic 和 TLS 診斷停用，握手失敗不產生請求紀錄。限制日誌存取及保存時間。

不載入 exporter、不主動連外、不跨站傳遞、不串接工作區稽核。佇列與來源等另見[工作區健康診斷](observability.md)。
