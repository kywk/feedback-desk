# R7 T19 修復方案核准

依 [R7 1.0.0](../../../../contracts/agents/R7.md) 與 [T18 讀取格式](../policy/README.md)。所有接點使用呼叫端同一筆 RLS 交易。寫入前依序鎖工作區、工單與流程，失敗回滾。

## 管理服務

管理入口將 `workflow.Pins.Reviews()` 放入 `ticket.Config.Reviews`，工單、分析與收據共用同一設定。缺接點不顯示核准動作，送出回 403。只有人員 session 且具 reviewer 角色可決定。GET T 取得強 ETag，POST T/actions 帶 If-Match、Idempotency-Key 及完整 analysis.Review。成功回 202 recorded，可用 GET W/operations/{operationId} 查回。重送沿用原收據，不代表目前仍可執行。

Inspect 必須以可信資料逐庫查核原審查人員對來源、證據、實例與工具的即時權限，按當版條件及路徑規則逐檔檢查 read、modify 和實體邊界。傳入 Target.BaseCommit 留空，須獨立確認目前基底並鎖住證據。無法確認回空字串或 false。不得用分支名、模型輸出或計畫值代填。禁止交易內外連。repository.Check 需要進行中的分析租約，無法直接用在此階段。

核准後工單轉 repair，流程仍 paused，未派工。退回或失效會停止舊版並轉 blocked／handoff，開發人員可用新 ETag 送 return_ai 建立新輸入與流程。

## analysisapi 與 R8

- 在 ticket.AnalysisHandler 內呼叫 `reviews.History(ctx, access, visible)`。visible 依目前讀者逐筆驗歷史輸入、理由、證據及整組庫的可見性。未提供時回空陣列。每組僅一筆，reviewerId 為使用者 ID。effective 僅表示目前可通過核准檢查。
- R8 先驗執行者與來源可見性，再以即時取得的來源版本呼叫 `reviews.CheckExecution(ctx, tx, scope, ticketID, runID, planID, digest, sourceRevision)`。Inspect 的 Run.Scope.UserID 為原核准人。成功只可採用回傳的完整方案，在同交易內切換狀態。執行時仍須驗 R6、工具與實體路徑，逐庫以預期基底做條件寫入。
- 讀取與再驗權不改資料。可信端發現基底異動或撤權時，須在工作區鎖下呼叫並提交 `reviews.Invalidate(ctx, tx, ticketID, runID, planID, digest)`，避免基底復原後舊決定再生效。過期事件回 412。原核准列保留。

另可在 services/collie 執行 `unset GOROOT; sh internal/ticket/test-postgres.sh review`。僅用快取映像、新建 PostgreSQL 與合成資料，Inspect 為替身。


## 部署與重驗

管理服務的 `COLLIE_REVIEW_PROOFS` 使用 worker 的 RD.Proofs JSON 物件，鍵為 evidence UUID，值為 source_ref 的 sha256 摘要。只提供這份對照表，禁止複製模型憑證。啟動時載入，輪替後重啟。缺設定、格式錯誤或缺任一引用即不授權。V1 的 evidence 對應用程式僅允許新增及讀取，同一交易鎖住可變的任務、路由及授權。檢查端須保證期限內的分支、提交與實體路徑證明有效。發現異動先停止舊方案，再撤換證明。管理服務不自行探查 Git。

目前僅內建報案來源可由交易內資料確認原核准人的可見性。外部報案來源尚無原核准人即時可見性證明，拒絕決定及歷史。程式庫仍依 local、remote、external 各自核對路徑、連線與實例。證據到期或讀權消失時隱藏整筆歷史，資料列保留。

## R8 逐庫停止與復工

1. 先在交易外取得可信的最新來源版本與目標庫完整提交。進入同工作區的 RLS 交易，鎖工作區並驗執行者與來源。以同一份 Pins 建立 Reviews，用 `Execution{Ticket, Run, Plan, Digest, Source}` 指定核准，依 deployOrder 逐庫呼叫 `CheckTarget(ctx, tx, scope, execution, repositoryID, observedBase)`。每次都重驗整組。流程須仍為 paused，核准本身不啟動 Runner。
2. 只有回傳非空 target 且無錯誤才可繼續。目標庫基底缺失或不同時回傳 `nil, nil`，須提交停止交易。錯誤一律停止後續庫。若已確認撤權或其他失效事件，在獨立工作區鎖交易用原方案四項識別值呼叫 Invalidate 並提交。過期事件不得套用到新方案。網路與 Git 操作留在交易外，寫入前仍驗 R6、實體邊界與預期基底。已完成庫保留收據並人工對帳。
3. 退回、公開補件、替換庫規則或政策會停止受影響的舊流程。工程師確認原因、恢復授權，取新 ETag 送 return_ai。新輸入需重新分析、產證及核准。原操作收據不能用來復工。

在 services/collie 執行 `unset GOROOT; sh internal/analysisapi/test-postgres.sh`。使用全新無外網 PostgreSQL、Flyway V1、回環 TLS 模型與合成證據，經 T18 worker 產案後由管理 HTTP handler 核准、退回、查歷史與復工。容器停止後保留。
