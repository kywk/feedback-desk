## Q61 隔離測試

從儲存庫根目錄執行 `sh services/webhook-receiver/internal/retention/test.sh`。需本機 Go 相依快取、Linux arm64 Docker 及腳本指定的本機映像。每次新建 PostgreSQL 與匿名卷，使用 `--network none`，Flyway共用其回環介面。Go 測例在資料庫容器內執行，只使用合成資料，不發布連接埠。

成功、失敗或收到 HUP、INT、TERM 時停止本次容器，保留容器、卷與測試憑證。首行為容器名稱前綴，查核時只列狀態與掛載，避免輸出環境變數。
