# R8 T20 隔離修復

依 [R8 1.0.0](../../../../contracts/agents/R8.md)。本套件不註冊派工入口。從可信 worker 注入同一資料庫、組織、工作區及執行帳號的 queue.Store、agent.Store 與 T19 workflow.Reviews。

- Start 只接可信的 Key。Fetch 在交易外即時讀原單和各庫基底，回傳的 Authorize 在交易內查驗兩方目前權限、證據、實體路徑、工具與外送政策。T19 Inspect 同樣只能使用可信證據。已知撤權或漂移，paused 呼叫 Invalidate，running 呼叫 Stop。過期通知不可改新版本。
- 共用 Claim 迴圈只把 repair 工作交 Process。Route 在交易內提供經外送檢查的摘要、稀疏路由、指引版本及剩餘額度。外部領件只能經 R6 認證端點。Executor 與 Runner 必須遵守取消。Sandbox.Stage 用已驗證的 diff_refs 預置全新隔離輸入，拒絕弱化測試。Inspect 須能在啟動前中止、取消或失聯時終止並驗回收，核對原目錄、傳回獨立監督證明與封存位元組。Runner 轉接器負責 R8 嚴格傳輸驗證。
- workflow_events 記錄整組核准指紋、首次起點、逐次保留、補丁及結果。結果事件與 repair_attempts 共用 UUID。未確認的 running 不得重跑。重啟後對失租工作以原 Key 與 Recovery 工作呼叫 Stop，再以 Cleanup 續查 RD 取消。Runner 缺證保留 reconciling，須按原 attemptId 人工對帳。
- T21 另領 review 工作。每次副作用前重新 Validate、Fetch，在同一 RLS 交易呼叫 CheckReview 取整組 Passed，另驗 Reviewer 與 Git 授權。失效時回滾後呼叫 Stop。禁止直接將 Execution 外送。

## 焦點測試

從 services/collie 執行 `unset GOROOT; go test ./internal/repair`。資料庫案例使用本機快取映像、全新 PostgreSQL 與 Flyway V1，合成資料搭配真實 queue、workflow.Reviews 與 agent.Store。來源為內建，權限證明、RD 執行器、Runner 和監督程序為替身。成功移除本次容器，失敗保留現場。

- `sh internal/repair/test-postgres.sh focused` 驗單庫第三次通過、超限、整組漂移、撤權、接手、越界、回收缺證與取消。
- `sh internal/repair/test-postgres.sh multi` 驗兩庫各有獨立 RD 任務，依序通過後才可排 review。不帶參數執行全部。
- 同一筆 repair 工作沿用原租約與 writer epoch。Dispatch 鎖定工作後，依 deployOrder、targetId 核對同一方案的前序庫。每庫須有同租約已完成的 RD 任務、passed 紀錄且進入 reviewing，才能派送下一庫。當前庫須為 pending，單庫輸入與 approval_ref 須符合目標，沿用 `repair:<repairId>` 去重。其他階段仍限每工作一個任務。
