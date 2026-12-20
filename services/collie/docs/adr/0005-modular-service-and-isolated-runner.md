# 共用程式庫，獨立部署服務與隔離執行器

> 重構前決策，僅供歷史查考。現行規格見[專案文件](../../../../docs/README.md)。

Collie 初期置於 Airedale 的 services/collie，以 Go 模組化單體與自有 PostgreSQL 管理跨來源流程，透過 API 與 Airedale 互動，便於日後拆出。API 與背景工作可分開擴充，程式碼執行器另行隔離，避免讓處理工單的程序同時持有執行任意專案程式的能力。
