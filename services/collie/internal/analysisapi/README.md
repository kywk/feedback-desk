# R7 T17／T18 管理 API

在 collie-management 組裝路由時共用同一個 mux、應用程式連線池與含 Reader 的 ticket.Config。

```go
ticket.Register(mux, pool, cfg)
analysisapi.Register(mux, pool, cfg)
repository.Register(mux, pool, cfg)
```

只新增工作區的 GET／PUT analysis-policy 與 GET tickets/{ticketId}/analysis。政策限人員管理員工作階段，PUT 帶 GET 的強 If-Match。V1 不允許刪除 role_routes，移除的槽位停用，按角色與 priority 重用。replaceAnalysisPolicy 收據的 result.routes 保存該版設定清單。舊工作交 queue.StopVersion 封鎖。

查詢沿用 ticket 的登入、RLS 與來源重讀。能力表示政策、預算及首選路由的設定狀態，執行時仍由 R6 驗權。同輪 PM、RD 與方案依當版輸入投影，失去庫或證據可見性時隱藏 RD 與方案。history 保留歷次審核，同一交易逐庫決定合併為一筆。effective 只供顯示，禁止當作執行授權。

## 編排端接點

- 目前輸入下已完成的 PM 任務將 analysis.PM 寫入 analyses.findings.pm 或直接寫入 findings。evidenceRefs 使用同單的當版 ticket_versions.id、可見留言或附件 UUID、有效 evidence.id（revision 對應 iN 或來源版本）。任一引用無法確認時隱藏整份 PM，避免摘要洩漏。
- 追問寫 route=ask。delivery.operationId 對應 postMessage 收據 id 與公開留言 comment_ref，target_ref 是工單 UUID。跨輸入按 recorded 操作去重，外部還需 external_ref。查詢時重建送達狀態。

在 services/collie 執行 `sh internal/analysisapi/test-postgres.sh`。使用本機映像及離線 Go 快取，新容器無對外網路，僅使用合成資料與來源替身。使用 TLS 回環模型驗證代管 PM、公開留言、送達計次、無庫初判、RD 缺證、權限變更、T18 方案、管理 API 核准與退回、基底異動、補件、角色重授、規則替換、歷史及復工。結束後停止 PostgreSQL 容器並保留資料卷。
