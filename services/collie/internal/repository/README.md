# R7 T18 程式庫與決策查證

基準 `5d978f66a4ccbaf96a66b147bf34f563682bb784`。整合端呼叫
`repository.Register(mux, pool, cfg)`，並設定
`Engine.SelectRepositories = repository.Select`。T18 已接入管理端與 worker。

管理限工作區人員管理員 session。POST 用 Idempotency-Key 重取原結果，
PUT 用單庫 ETag 換版，舊 ETag 回 412。規則、相依、收據、稽核及受影響的
工作停用在同一交易提交。授權已撤或目錄消失，仍可保留原綁定以全 deny 停用。

- remote 限啟用的 git／gitlab 連線與本區 read grant。HTTPS 用端點加相對
  resource_ref，或主機端點搭配完整位址。SSH 可用同主機 HTTPS 端點搭配
  完整 SSH resource_ref，含連接埠須一致。commit、mr 另驗 push、merge_request。
- local 由管理服務與 worker 共用可信的 `COLLIE_REPOSITORY_ROOT` 絕對實路徑。
  未設定即拒絕。只接受根目錄下含 .git/HEAD 和 .git/objects 的一般工作目錄。
  不接受連結工作樹或符號連結。實際開檔仍須由執行端在隔離根目錄內安全開啟，
  避免檢查後被替換。遠端與外部庫的實體檔案也須在執行端重驗。
- external 限已配對、未撤權且符合目前 RD 首選路由的同一實例。
- sources 比 binding UUID，modules 精確比當版 labels、snapshot.module 或
  snapshot.modules，keywords 比標題、描述及標籤子字串，忽略大小寫。
  先取有 read 的庫，PM 建議名稱或 ID、用途、技術、分支與相依只影響排序。
  同動作有 deny 或規則風險超出政策即整項拒絕。無候選時保留 PM 初判並交人工。

## 決策卡

在已通過來源與工作區驗權的同一 RLS 交易內，使用實際租約的 analysis.Run。
不得在回呼另起交易、連 Git、呼叫外部服務或將庫設定送給模型。

1. 派工及接收成果時，將原始任務 input.repositories 傳給
   `repository.AnalysisTools(ctx, tx, run, task.Route.Instance, ids)`。
   成功的 map 可供 R6 Decision.Repositories 使用，只含 read、search，
   仍需與 task.Required 交集。失權、重複、跨區或實例錯配拒絕整批。
   RD 回傳庫必須是原始 ids 的子集。保留 R6 身分、授權摘要與工具參數檢查。
2. 每次工具請求及每個提案路徑逐一呼叫
   `repository.Check(ctx, tx, run, repoID, task.Route.Instance, action, relativePath)`。
   必須是可信的具體相對路徑，無法確認就拒絕。分析工具只許 read 或 search。
   提案可查 modify 等動作的規則覆蓋，每個路徑都要同時通過 read。
3. 使用回傳的 RuleVersion、BaseBranch 及所有路徑的最高 RiskFloor。
   實際風險不得低於規則下限。另從可信證據確認 base commit，禁止以分支名代替。
   缺證或失權不建立可執行計畫。此查核不授予寫入、核准或命令執行權。
   R6 Event 本身沒有檔案路徑，執行端未提供可信參數前不可開放路徑工具。

## 離線驗證

從 services/collie 執行 `unset GOROOT; sh internal/repository/test-postgres.sh`。
使用已快取映像、新建無網路 PostgreSQL 16.11、Flyway 13.13.0 與原版 V1，
以 collie_app 驗合成案例。成功移除該次容器，失敗保留。未驗真實遠端、
外部實例、實際 Git 內容或實際核准。管理端與 worker 整合另見 internal/analysisapi/README.md。
