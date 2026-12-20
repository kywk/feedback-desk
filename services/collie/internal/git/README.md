# T21 單庫 GitLab 交付

依 R8 1.0.0，每庫每個 operationId 建立一個 Delivery。可信 worker 提供固定 HTTPS origin、數字專案 ID、完整 namespace/project、專案憑證及核准快照。拒絕重新導向，不使用環境代理。只支援 T20 的 src/*.go 快照、一般檔案及完整索引差異。Snapshot 只從本機唯讀封存取回，Files 用相對路徑，Commit 為原始 commit 物件。Prepare 使用 /usr/bin/git 及全新私有裸庫，回收後僅保留記憶體中的 pack。

## 呼叫端責任

- Gate 每次重驗原單、工作區、租約、整組核准、逐庫順序、審查、基底、工具與外送。Commit 驗本機提交權限，Lookup 此時為零值。其餘步驟核對完整持久意圖。Read 允許唯讀查詢，Push 驗 commit 與 push，MR 驗 mr 與 merge_request。禁止讓 Gate 修改參數或重入 Delivery。
- Prepare 後先提交 pending 收據、Outbox、事件及任務關聯。只對首次意圖呼叫 Create。Push 的 Gate 必須在同一交易原子核銷首次執行權，禁止跨程序重送。沒有此保證時拒絕放行。Gate 返回前結束交易。
- Git smart HTTP 只用零舊 OID 建立專屬分支。GitLab v4 以專案及來源分支查所有狀態，要求 X-Total 完整且唯一，另核對操作標記及兩個分支尖端。基底檢查與寫入跨請求，平台不提供跨分支與 MR 的單一交易。若政策要求原子凍結基底，需由外層提供保障，否則拒絕放行。
- Create 一次即耗用。任何錯誤停止後續庫，保存原意圖，禁止重建。重啟以相同 Binding、Execution、Output 與 nil snapshot 建立唯讀實例，只呼叫 Lookup。僅 recorded 且無錯誤才可重驗並入帳。跨庫排程、持久去重及授權交易由 repair 整合。

## 驗證

根目錄執行 `unset GOROOT; GOPROXY=off go test -count=1 ./services/collie/internal/git`。測試只用回送 TLS、合成資料與新建暫存裸庫的 git receive-pack。未驗實站、真實憑證或上層交易。
