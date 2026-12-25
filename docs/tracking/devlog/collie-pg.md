# Collie 選配 PostgreSQL 回歸 · 2026-12-25

第一輪基準 `bb64b7c`，測試修正 `6952e83`。Go 1.27.5、PostgreSQL 16.11、Flyway 13.13.0。使用隔離資料庫、合成資料及回環模型替身。該輪僅調整測試和文件。

## 已驗收｜失效方案的審查歷史

**`0f51ad8` 已通過 PM 獨立驗收並快轉合回本機 main。** PM 重跑 Collie 全套競態測試、vet 與四組 PostgreSQL，並確認六項反證均觸發失敗。 [工作台規格第 3 節「人工審查歷史」](../../requirements/collie-workbench-spec.md)要求保留歷次核准及退回決定、有效性、審查人與原因。輸入或政策變更後舊核准須顯示失效。

1. 準備本機固定映像與離線 Go 相依，將快取、暫存及每次新建的 PostgreSQL 資料目錄隔離在專用測試區。從 `services/collie` 執行 `sh internal/analysisapi/test-postgres.sh`。本次另透過測試環境為 PostgreSQL 指定專用 bind mount，容器無外部網路。
2. `analysisapi/TestFresh` 產生有兩個儲存庫的合成方案，授權審查人退回後再讀分析頁。`internal/analysisapi/managed_test.go:217` 在基準版的原斷言要求一筆失效紀錄，審查內容及方案摘要須完整相符。修正前實際收到空的 History 與 repositories 缺口。
3. [退回](../../../services/collie/internal/workflow/review.go)會呼叫 Invalidate、StopAnalysis，工單變為 blocked 並停止原流程。[歷史投影](../../../services/collie/internal/workflow/history.go)逐筆呼叫 [Pins.visible](../../../services/collie/internal/workflow/inspect.go)，修正前共用的 [ReviewPaths](../../../services/collie/internal/repository/review.go)卻要求目前版本、active、未停止及指定執行階段。因此原本可讀的歷史被隱藏。未觀察到資料刪除或舊核准重新有效。上述套件在 `b1bf90b` 至 `bb64b7c` 間沒有變更。
4. [歷史讀取](../../../services/collie/internal/workflow/inspect.go)在原授權交易內沿用現行組織、工作區、成員、角色與來源檢查。依決定當時的輸入和政策重算原方案摘要，核對原始證據、基底與路徑。`HistoryPaths` 只驗讀權，允許流程停止及輸入已換版。歷史可見性不依賴現行 RD 選路。任一庫缺權或缺證即隱藏整筆。
5. 核准與執行的主庫、其他庫仍使用 `ReviewPaths`，要求目前版本、active、未停止及相符的階段與狀態。歷史顯示不授予執行權。`Effective` 仍由原決定、輸入版本和 `CheckExecution` 判定。未修改 API 契約、V1 或派工行為。

### 證據效期與逐庫讀權

`5c1cb84` 讀歷史時仍要求證據當下有效，且重驗原 AI 選路。以[正式查證期限](../../../services/collie/internal/inspection/issue.go) 30 分鐘建資料，模擬第 31 分鐘時原紀錄消失。單獨更新 AI 連線健康狀態、撤回 AI 授權或發布 RD 新規則也可重現。

- 歷史以資料庫審查決定的 `created_at`（`DecidedAt`）驗證 `證據建立時間 ≤ 決定時間 < 到期時間`。時間缺漏、證據摘要或內容不符、基底不符、原方案重算摘要不符都隱藏。核准、執行仍以資料庫目前時間驗效期。歷史可見並不延長授權。
- [讀權檢查](../../../services/collie/internal/repository/select.go)從原工單版本取得標題、描述、標籤與模組，從啟用且允許 read 的來源取得 binding，並核對已完成 RD 任務的原輸入庫清單與工作版本。各庫採目前設定、分支與最新 read 規則，逐路徑驗來源、模組、關鍵字、拒絕規則及工作區最新版政策的風險上限。舊政策被取代仍可讀，現行上限低於規則門檻則隱藏。
- 歷史不使用 AI 候選庫範圍 `allowed`、工具 `tools`、定義 `definition` 或目前選路版號判定人的讀權。核准與執行仍驗原選路與現行授權。測試連線、換版或撤銷 AI grant 後，原決定仍可讀，舊核准無法執行。

| 模式 | [現行讀權與限制](../../../services/collie/internal/repository/live.go) |
| --- | --- |
| remote | 驗 Git 連線、工作區、有效 read grant、端點及資源綁定。撤回 Git grant 隱藏整筆，撤回獨立 AI grant 不影響讀權。 |
| external | V1 僅綁定實例。現行庫設定須符合原完成嘗試的 `agent_attempts.instance_id`，且該實例已配對、未撤銷。須保留其 MCP／Bridge 連線、提供者及 invoke grant。健康狀態和版號變動不影響讀權，撤銷管道或更換實例則隱藏。 |
| local | 核對受信任根目錄、Git 結構、路徑及符號連結，不讀檔案內容。新檔未建立或事後刪除、移走，只要路徑仍獲准即顯示決定。整庫移走、Git 結構損壞、符號連結或路徑失權時，回應 200 並隱藏整筆，不含路徑、摘要或原因。 |

### 本次回歸與反證

- [第 31 分鐘測試](../../../services/collie/internal/analysisapi/history_test.go)在隔離交易內將 SQL 的時鐘讀值推進 31 分鐘，不修改 V1 證據或決定。驗證歷史仍在、Effective 為 false、過期核准與執行遭拒。另將實際查回的決定複製後只更換方案摘要，直接驗證可見性，避免 SQL 的摘要關聯先過濾掉反例。
- 追加反證分別改回當下驗歷史、略過建立時間、讓執行接受過期證據、移除摘要比對、重用 AI 選路、套用舊風險上限、忽略原實例、忽略外部或 Git 授權撤銷、略過本機符號連結，均觸發失敗。分析 API 測試成功時以 `docker rm -fv` 移除該次容器及匿名卷，失敗時保留供檢查。

- 從 `services/collie` 執行 `sh internal/analysisapi/test-postgres.sh`、`sh internal/ticket/test-postgres.sh review`、`sh internal/repository/test-postgres.sh`、`sh internal/repair/test-postgres.sh review`。四組均通過，涵蓋 analysisapi、workflow、repository、review。
- 退回、補件、基底改變後可讀原決定且已失效。第二庫撤權期間隱藏整筆，重新授權後可讀且失效。移除角色或成員資格、切到同一人也有角色的另一工作區、停用來源、移除來源讀權、竄改證據摘要均看不到紀錄。以目前 ETag 重送原決定回 412，逐庫執行檢查拒絕，復工後舊核准仍無效。
- 首版以 Go 編譯覆蓋檔分別略過歷史的逐庫讀權、強制退回有效、強制基底變動後的核准有效，均由 analysisapi/TestFresh 攔下。移除執行路徑的 active 限制，repository/TestFresh 在人工接手案例失敗。移除覆蓋檔後重跑通過。
- 使用 Go 1.27.5 跑 Collie `go test -race -count=1 ./...` 和 `go vet ./...`。從根目錄跑 `make verify`、`make check-ai01`、`make test-contracts test-r6-contracts` 和 `python3 -B scripts/verify-r0.py`。上述檢查均通過。僅使用本機合成資料，未連實站、使用付費模型或部署。

## AI 工具與儲存庫範圍回歸

PM 在 `e9e91ef` 即確認此測試缺口。在 `0f51ad8` 以 Go 編譯覆蓋檔讓 `checkPath` 略過 `f.tools` 與 `f.allowed`，原有 repository/TestFresh 仍通過。這次只補測試與文件。

[新增的 PostgreSQL 案例](../../../services/collie/internal/repository/repository_test.go)固定同一 Git grant、儲存庫、路徑與允許讀寫的庫規則。各案例重新解析 RD 選路並核對工具與庫清單，在租約內呼叫 `Check`，完成任務後用同一筆選路快照在核准階段呼叫 `ReviewPaths`。

| RD 規則 | Check 和 ReviewPaths 讀取 | Check 和 ReviewPaths 修改 | HistoryPaths |
| --- | --- | --- | --- |
| 有 read、modify 且涵蓋目標庫 | 允許 | 允許 | 可讀 |
| 只有 read 且涵蓋目標庫 | 允許 | 拒絕 | 可讀 |
| 有 read、modify，但 RepositoryIds 只有另一庫 | 拒絕 | 拒絕 | 可讀 |

只略過工具限制時兩個修改斷言失敗，只略過庫清單時四個讀寫斷言失敗，同時略過時六個斷言都失敗。移除覆蓋檔後，從 `services/collie` 執行 `sh internal/repository/test-postgres.sh` 通過。三組的人工歷史讀權均未變動。

## 第一輪測試修正紀錄

### 三組失敗的因果驗證

| 案例 | 重現與定位 | 只調整測試後的結果 |
| --- | --- | --- |
| TestWorkerFallbackPG | 原第 141 行拒絕主路由。定義具 text，規則條件卻預設為空。[Candidate.permits](../../../services/collie/internal/agent/routes.go)逐項比對必要能力。只補兩條規則的 text 後已通過派工，舊的 fallback 原因斷言仍失敗 | 依候選鏈驗 fallback_before_send。確認第一筆未結時拒絕再派，失敗及停止回收證據齊備後才有第二次嘗試。核對外部定義、新嘗試、已用 3 與 2、剩餘 7 與 98，撤權後拒絕續租 |
| TestHosted | 原第 145 行共 12 案查無資料。共用 hostedSeed 沒寫 endpoint_mode，ResolveRoute 要求協定相等，[正式註冊](../../../services/collie/internal/agentadmin/registry.go)有寫入 | 每案以註冊的 responses 或 chat_completions 派工，原 12 案全過。另驗註冊與派工協定不同必須拒絕 |
| TestManagedAuthority | 原第 76 行共 3 案拒絕。共用上述測資，Plan 經 [denyMissing](../../../services/collie/internal/agent/authority/authority.go)把缺列轉為拒絕 | 明填 responses 後，重試、撤權、撤權且結果未知全過。另驗錯誤協定在規劃階段即遭拒絕 |

使用隔離的 Go 測試編譯覆蓋檔逐次植入缺陷，原始碼不變。清空備援的已用額度、退還已用成本均讓 TestWorkerFallbackPG 失敗。取消協定比對讓 TestHostedProtocolMismatch 和 TestManagedAuthority/retry 失敗。把完成事件錯標為失敗讓 TestHosted/execute 失敗。移除覆蓋檔重跑通過。

### V1 租戶隔離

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

### 其他選配測試結果

- 啟用 R6_POSTGRES、R7_POSTGRES、R7_CONVERSATION_POSTGRES、R9_PROOF_POSTGRES、T18_POSTGRES，另提供隔離 V1 的 R6_ADMIN_TEST_URL、R10_RETENTION_TEST_URL、R13_WORKER_TEST_URL。Collie 全套競態測試 53 個有測試的套件及 vet 通過。含任務復原、授權、管理與試跑、MCP、分析、對話、證明、政策、保存與三組指定案例。
- Flyway 獨立驗證通過身分、工作區管理、資料庫指紋、租戶隔離、Vault、邀請、佇列、工單與生命週期、工作流程審查、儲存庫、檢查、觀測、原生來源讀取與同步、來源 Worker 及原生 CRUD。
- 修復、交付、審查、Git Worker、修復與審查租約、驗證、案例、證明簽發、復原及四條結案路徑（builtin、revoked、external、unresolved）通過。review/TestT21Delivery 與 git/TestGitWorker 原先也在 RD 派工查無資料，僅補齊合成提供者的 responses 後通過。
- 第一輪的 analysisapi/TestFresh 失敗，後續修正與重驗見上方。未驗實站、付費模型、MinIO、跨服務 Relay、完整沙箱及正式部署。本輪未重跑跨庫 Gateway。
