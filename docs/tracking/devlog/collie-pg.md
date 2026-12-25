# Collie 選配 PostgreSQL 回歸 · 2026-12-25

基準 `bb64b7c`，測試修正 `6952e83`。Go 1.27.5、PostgreSQL 16.11、Flyway 13.13.0。使用隔離資料庫、合成資料及回環模型替身。產品程式、資料庫遷移及正式授權設定均未改動。

## 待辦｜退回後有權讀取的審查歷史消失

**狀態仍為失敗，待使用者另行核准產品修正。** [工作台規格第 3 節「人工審查歷史」](../../requirements/collie-workbench-spec.md)要求保留歷次核准及退回決定、有效性、審查人與原因。輸入或政策變更後舊核准須顯示失效。

1. 準備本機固定映像與離線 Go 相依，將快取、暫存及每次新建的 PostgreSQL 資料目錄隔離在專用測試區。從 `services/collie` 執行 `sh internal/analysisapi/test-postgres.sh`。本輪透過測試環境為 PostgreSQL 指定專用 bind mount，容器無外部網路。
2. `analysisapi/TestFresh` 產生有兩個儲存庫的合成方案，授權審查人退回後再讀分析頁。`internal/analysisapi/managed_test.go:217` 原斷言要求一筆失效紀錄，審查內容及方案摘要須完整相符。實際收到空的 History 與 repositories 缺口。保留原斷言。後續失效案例尚未由本輪跑到。
3. [退回](../../../services/collie/internal/workflow/review.go)會呼叫 Invalidate、StopAnalysis，工單變為 blocked 並停止原流程。[歷史投影](../../../services/collie/internal/workflow/history.go)逐筆呼叫 [Pins.visible](../../../services/collie/internal/workflow/inspect.go)，共用的 [ReviewPaths](../../../services/collie/internal/repository/review.go)卻要求目前版本、active、未停止及指定執行階段。因此原本可讀的歷史被隱藏。未觀察到資料刪除或舊核准重新有效。上述套件在 `b1bf90b` 至 `bb64b7c` 間沒有變更。
4. 建議分開歷史讀取與執行驗權。讀取時驗現行人員、組織、工作區、來源與逐庫讀權，依原版本重驗原始證據、摘要與範圍。缺權或缺證仍須隱藏。是否有效及能否執行繼續使用現行嚴格檢查，失效核准不得復活。修正時須驗退回、補件、基底變更、撤權與重授、規則替換、不可見儲存庫及復工。

## 三組失敗的因果驗證

| 案例 | 重現與定位 | 只調整測試後的結果 |
| --- | --- | --- |
| TestWorkerFallbackPG | 原第 141 行拒絕主路由。定義具 text，規則條件卻預設為空。[Candidate.permits](../../../services/collie/internal/agent/routes.go)逐項比對必要能力。只補兩條規則的 text 後已通過派工，舊的 fallback 原因斷言仍失敗 | 依候選鏈驗 fallback_before_send。確認第一筆未結時拒絕再派，失敗及停止回收證據齊備後才有第二次嘗試。核對外部定義、新嘗試、已用 3 與 2、剩餘 7 與 98，撤權後拒絕續租 |
| TestHosted | 原第 145 行共 12 案查無資料。共用 hostedSeed 沒寫 endpoint_mode，ResolveRoute 要求協定相等，[正式註冊](../../../services/collie/internal/agentadmin/registry.go)有寫入 | 每案以註冊的 responses 或 chat_completions 派工，原 12 案全過。另驗註冊與派工協定不同必須拒絕 |
| TestManagedAuthority | 原第 76 行共 3 案拒絕。共用上述測資，Plan 經 [denyMissing](../../../services/collie/internal/agent/authority/authority.go)把缺列轉為拒絕 | 明填 responses 後，重試、撤權、撤權且結果未知全過。另驗錯誤協定在規劃階段即遭拒絕 |

使用隔離的 Go 測試編譯覆蓋檔逐次植入缺陷，原始碼不變。清空備援的已用額度、退還已用成本均讓 TestWorkerFallbackPG 失敗。取消協定比對讓 TestHostedProtocolMismatch 和 TestManagedAuthority/retry 失敗。把完成事件錯標為失敗讓 TestHosted/execute 失敗。移除覆蓋檔重跑通過。

## V1 租戶隔離

比對 `542c3ad` 和 [目前 V1](../../../services/collie/db/migrations/V1__init.sql)，新增下列六表。以全新 Flyway 庫查 pg_class、pg_policy、表與欄位 ACL。共 70 表，扣除 Flyway 歷史為 69 表，其中 63 表強制 RLS。原測試仍預期 63 與 57。六表均由 collie_migrator 擁有，各只有一條 tenant_scope，適用 collie_app 的所有操作。USING 與 WITH CHECK 都要求組織相符、使用者非空且工作區相符。應用角色無超級使用者、繞過 RLS 或繼承其他角色的權限。

| 表 | ENABLE / FORCE | 政策 | collie_app 表級權限 | 另允許 UPDATE 的欄位 |
| --- | --- | --- | --- | --- |
| agent_rule_sets | 是 / 是 | tenant_scope | SELECT、INSERT | active_version、draft_version |
| agent_rules | 是 / 是 | tenant_scope | SELECT、INSERT | enabled |
| ai_bindings | 是 / 是 | tenant_scope | SELECT、INSERT | provider_id、state、subproject_ref |
| ai_catalogs | 是 / 是 | tenant_scope | SELECT、INSERT | etag、last_success_at、state、targets |
| agent_attempt_events | 是 / 是 | tenant_scope | SELECT、INSERT | 無 |
| agent_usage | 是 / 是 | tenant_scope | SELECT、INSERT | amount、currency、quality |

[TestScopeIsolation](../../../services/collie/internal/platform/scope_test.go)保留跨租戶讀寫、權限及交易結束檢查，逐表比對政策、實際角色、表與欄位授權。另查 public 所有含 organization_id 或 workspace_id 的一般表及分割表，必須啟用、強制且對應用角色實際生效。政策運算式依固定 PostgreSQL 16 的 pg_get_expr 輸出比對，升級時須重新核對。

在專用合成庫分別取消 agent_rules 的 FORCE、加入無 RLS 的新工作區表、額外授予事件表欄位更新、放寬 ai_catalogs 的 WITH CHECK，四次均被測試攔下。還原後再跑隔離驗證通過。

## 其他選配測試結果

- 啟用 R6_POSTGRES、R7_POSTGRES、R7_CONVERSATION_POSTGRES、R9_PROOF_POSTGRES、T18_POSTGRES，另提供隔離 V1 的 R6_ADMIN_TEST_URL、R10_RETENTION_TEST_URL、R13_WORKER_TEST_URL。Collie 全套競態測試 53 個有測試的套件及 vet 通過。含任務復原、授權、管理與試跑、MCP、分析、對話、證明、政策、保存與三組指定案例。
- Flyway 獨立驗證通過身分、工作區管理、資料庫指紋、租戶隔離、Vault、邀請、佇列、工單與生命週期、工作流程審查、儲存庫、檢查、觀測、原生來源讀取與同步、來源 Worker 及原生 CRUD。
- 修復、交付、審查、Git Worker、修復與審查租約、驗證、案例、證明簽發、復原及四條結案路徑（builtin、revoked、external、unresolved）通過。review/TestT21Delivery 與 git/TestGitWorker 原先也在 RD 派工查無資料，僅補齊合成提供者的 responses 後通過。
- 分開執行的 analysisapi/TestFresh 仍失敗，詳見上方待辦。未驗實站、付費模型、MinIO、跨服務 Relay、完整沙箱及正式部署。本輪未重跑跨庫 Gateway。
