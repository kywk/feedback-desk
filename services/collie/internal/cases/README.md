# T22 接線（R9 1.0.0）

使用 `cases.Store` 值實作 `Service`、`verification.Sharing` 和 `Lifecycle`。先建 Store，將指標注入 T23 Sharing，再把 T23 Gate 設回 Store，完成初始化才提供請求。DB 使用 collie_app pool。保留舊 Visible 給舊系統，V1 不呼叫它。

## 讀取與寫入

- 組裝層依 R9 OpenAPI 嚴格解碼、驗 UUID、摘要與標頭。Scope 只取已驗身分。ETag 只寫標頭。Hidden、Denied、Conflict、Stale、Invalid、Required 依序映射 404、403、409、412、422、428。收據回 202。
- 交易外依請求重新向來源及部署端取證。回呼只查本地 SQL 與該次可信觀測，禁止在交易中外連。Access 逐單比對原站身分、版本、綁定、工作區權限及允許動作，Revision 綁授權與政策版本，缺證回零值。Operate 表示有該單操作權，已結案仍可授權查驗歷史成果。Manage 控制關聯，Send 控制邀驗。
- Observe 核對當前方案核准、每庫與環境授權、收件單驗收條件及覆蓋適用性，傳回新鮮部署觀測。T23 在同一 WithScope 交易依工作區、排序後工單與流程、案例關聯、方案及環境鎖定，呼叫 CheckShare。Gate.Check 負責完整驗證。無 Clearance 時本卡保守顯示 blocked。其他中間狀態需由 T23 補充狀態投影。
- Approved 必須對收件單、版本與 Clearance **精確比對**已核准公開文字、實際版本與步驟。不可只檢查字串格式。case.invite Outbox 僅含操作 ID。處理者以原工程師身分刷新觀測後 Claim 一次，只允許 Public 送至該單，操作 ID 作來源去重鍵。未知結果保留 reconciling，僅查原鍵。驗證原站回執、單號與內容後重新取證並 Confirm，失效交人工對帳。本套件沒有傳輸實作。

## 原單回應與重開

- ticket/control.go 或外部事件處理者在 WithScope 先鎖工作區，重讀原單並驗報案人、ETag、來源事件及操作鍵。先寫本單 acceptTicket recorded 收據（actor_ref 為 Scope.UserID，target_ref 為本單 ID），同交易呼叫 Accept，錯誤整筆回滾。取代原有重複更新。Current 依原送件授權重驗有效關聯、政策及證據，不能將工程師權限交給報案人。resolved 須先證實來源同意結案。
- 內建 unresolved 自動推進輸入。外部 unresolved 依 case.reopen 取回原站新快照。授權 reopen 由原單端驗理由、事件去重、停舊版、建立新版本並更新為 open、active、intake，與 Reopen 同交易。傳前輪 ID、該輪邀驗摘要及新版本 ID。來源事件與新版本須一對一。
- case.reclaim 等舊任務回收確認再呼叫 Reopen。Analyze 檢查 AI 配置、回收完成與歷史證據使用權，缺權留 handoff。case.comparison 為內部比對紀錄，依新輪 trigger_ref 讀同鍵 payload，含前後輸入摘要、方案與部署摘要、公開版、驗證參照及驗收結果。既有 analyze 工作取用前重驗授權，只組裝本單允許的差異，禁止把 payload 直接送模型。不可另派第二份工作。

## 隔離驗證

在 services/collie 執行 `sh internal/cases/test-postgres.sh`。僅用已存在的映像、全新回環埠與合成資料，成功刪除當次容器，失敗保留。來源、核准、Gate、AI 授權採替身，測到新分析入列。
