# T21 單庫 GitLab 交付

依 R8 1.0.0，每庫每個 operationId 建立一個 Delivery。可信 worker 提供固定 HTTPS origin、數字專案 ID、完整 namespace/project、專案憑證及核准快照。拒絕重新導向，不使用環境代理。只支援 T20 的 src/*.go 快照、一般檔案及完整索引差異。Snapshot 只從本機唯讀封存取回，Files 用相對路徑，Commit 為原始 commit 物件。Prepare 使用 /usr/bin/git 及全新私有裸庫，回收後僅保留記憶體中的 pack。

## 呼叫端責任

- Gate 每次重驗原單、工作區、租約、整組核准、逐庫順序、審查、基底、工具與外送。Commit 驗本機提交權限，Lookup 此時為零值。其餘步驟核對完整持久意圖。Read 允許唯讀查詢，Push 驗 commit 與 push，MR 驗 mr 與 merge_request。禁止讓 Gate 修改參數或重入 Delivery。
- Prepare 後先提交 pending 收據、Outbox、事件及任務關聯。只對首次意圖呼叫 Create。Push 的 Gate 必須在同一交易原子核銷首次執行權，禁止跨程序重送。沒有此保證時拒絕放行。Gate 返回前結束交易。
- Git smart HTTP 只用零舊 OID 建立專屬分支。GitLab v4 以專案及來源分支查所有狀態，要求 X-Total 完整且唯一，另核對操作標記及兩個分支尖端。基底檢查與寫入跨請求，平台不提供跨分支與 MR 的單一交易。若政策要求原子凍結基底，需由外層提供保障，否則拒絕放行。
- Create 一次即耗用。任何錯誤停止後續庫，保存原意圖，禁止重建。重啟以相同 Binding、Execution、Output 與 nil snapshot 建立唯讀實例，只呼叫 Lookup。僅 recorded 且無錯誤才可重驗並入帳。跨庫排程、持久去重及授權交易由 repair 整合。

## 驗證

根目錄執行 `unset GOROOT; GOPROXY=off go test -count=1 ./services/collie/internal/git`。測試只用回送 TLS、合成資料與新建暫存裸庫的 git receive-pack。未驗實站、真實憑證或上層交易。

## T21 多庫 worker 組裝

在可信 review worker 內組裝。store 已配置同一 scope 的 Queue、Agents、Fetch 與 Executor。authorize 必須在交易內重驗政策、獨立審查、工具、外送和平台條件能力。每庫由可信設定提供 GitLab instance_key、HTTPS origin、專案數字 ID、完整路徑和專案憑證。連線端點用 origin，resource_ref 用相對路徑或完整 locator，兩者須與庫設定一致。

```go
objects, err := repairobjects.New(store.Queue.Scope, archiveRoot)
if err != nil { return err }
router, err := git.NewRouter(objects, map[string]git.Project{
    apiRepoID: {
        GitDestination: repair.GitDestination{Instance: apiInstance, Origin: apiOrigin,
            ProjectID: apiProjectID, ProjectPath: apiPath},
        Token: apiToken,
    },
    webRepoID: {
        GitDestination: repair.GitDestination{Instance: webInstance, Origin: webOrigin,
            ProjectID: webProjectID, ProjectPath: webPath},
        Token: webToken,
    },
})
if err != nil { return err }
worker := repair.Delivery{Store: store, Reviewer: reviewer, Authorize: authorize, Git: router}
return worker.ProcessReview(ctx, key, claimedReviewJob)
```

ProcessReview 逐庫 Bind。組內順序、實例、目的專案及原始證據納入意圖驗證。每次 Gate 先取得最新證據，再於 RLS 交易核對審查、授權與收據。repair.mr 的 Outbox 由此 worker 專用，推送前以 attempts 從 0 改為 1 原子核銷，禁止通用投遞器重送。若回傳 repair.ErrReconciling，保留原有效租約，使用同一 key、job 與目的設定再次呼叫 ProcessReview。既有意圖只查回，失租交人工。不可直接呼叫未綁定 Router 的三個 Git 方法。

從 services/collie 執行 `sh internal/git/test-worker.sh`。使用快取映像、新 PostgreSQL、Flyway V1、真實佇列與物件封存、兩個本機 TLS 替身及 Git 裸庫。RD、Runner、審查與外部授權證據為合成替身。首庫建立 MR 後斷線，重建 Router 查回才交付第二庫。成功移除本次容器，失敗保留現場。
