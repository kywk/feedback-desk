# G1-01 單一版本清冊

基準 `e2525879317818e652aeadd518bb87e0899e017e`，2026-12-12。依 [B01～B07](../requirements/clean-baseline.md)、[來源邊界](../architecture/clean-baseline.md)、[派工卡](../tracking/tasks/clean-baseline.md)與 [T1～T7](../guides/clean-baseline.md)分類。**保留人工來源操作，拆掉兩組自動化入口及其 D1 工作狀態。** 來源版本、身分與上傳用途需一起改，直接刪除帶舊名稱的檔案會破壞現行功能。

`git ls-files` 共 408 檔。按入口追到註冊、解析、讀寫、建置與測試，SQL 按檔號及 CREATE、ALTER、DROP 判讀。下文 SC 代表 `services/collie`，Worker 內路徑相對 `src/worker`，CLI 內相對 `src/cli`。測試簡名指 `test/worker/*.test.ts(x)`，CLI 指 `test/cli/cli.test.ts`。表內同列各項共用處置、責任卡和驗證。各列依責任卡對照下表的交付提交。這份靜態盤點不含 G1-02 契約定稿、G1-03 實庫快照或外站使用紀錄。未在 B01 明列的別名以 CLI help、README 和頁面產生端為取捨依據，交 G1-02 核對。

## G4-03 結案對照

| 責任卡 | 交付提交 | 複核結果 |
| --- | --- | --- |
| G1-01～03 | d6a169d、afaa8b3、2219c3b | [基準](../tracking/devlog/G1.md)與[契約](../architecture/current-interfaces.md) |
| G2-01～03 | ca6c9ae、07cc3d4、169db5d、58b8ced | [人工流程、去除自動化和 CLI 相容入口](../tracking/devlog/G2.md) |
| G3-01、02 | 7914b40、49b148e、8ac92c3 | D1 18 表、18 明訂索引、17 觸發器，單一初始檔 |
| G3-03、04 | 3b92221、2be1d45、056771c | [兩庫驗證](../tracking/devlog/G3.md)，PostgreSQL 15 表、4 明訂索引，單一 V1 |
| G4-01～03 | eb562b3、3d68dbc、e04d5c0、89094b2 | [全套驗證](../tracking/devlog/G4.md)、[瀏覽器](../tracking/devlog/G4-browser.md)、[交接](../tracking/handoff/current.md) |

原表記錄清理前行為及各項判定，已移除的檔案與物件可從 e252587 追溯。現行 .feedback-desk 專案狀態、FEEDBACK_* 設定和代理來源標頭有現行讀寫端。調整欄位名稱只用於拒絕過期輸入與負面測試。依賴鎖檔中的選用套件宣告不提供派工入口。

**T7 資料保留**　原有 .feedback-desk、.wrangler、使用者登入、雲端 D1/R2、Docker 資料卷及外部排程均未清除。部署狀態與密鑰可能無法復原，資料卷也可能連到其他服務。未逐項確認前維持排除，不將原資料帶入新庫。自動回收僅限本次專用測試資源和已合併工作樹。

## 對外入口與格式（B01、B03）

| 入口與消費者 | 證據、處置及原因 | 責任卡與回歸 |
| --- | --- | --- |
| npm、CI、終端使用者 | 重寫 package.json 的 bin 和 package-lock.json 根套件，移除 feedback-desk，保留 airedale → dist/cli.js → bin.ts → index.ts 的 main、COMMANDS、help、version。保留 args.ts 嚴格解析及 output.ts 的 JSON、終端轉義 | G2-02、G2-03 · T1 CLI、T6 pack |
| 個人登入與專案目錄 | config.ts 的 configDir 移除 existsSync 回選 feedback-desk，保留 FEEDBACK_DESK_CONFIG_DIR 明示覆寫、Windows APPDATA、XDG_CONFIG_HOME 或 ~/.config 下 airedale/config.json。保留 deploy-dir.ts 的 ARTIFACT_DIR（.feedback-desk）作專案建置與 state.json，不能取代個人登入。保留 --url、FEEDBACK_DESK_URL、站別 token、跨站拒帶憑證及 FEEDBACK_DESK_TOKEN 精確配站 | G2-02 · T1 CLI 只放舊目錄、跨站 |
| 裝置登入、logout、token create/list/revoke | routes/device.tsx 的 /device、login、confirm、approve，routes/api.ts 的 /api/v1/device/code、device/token、health、me、tokens 保留。重寫 device/token 與 /me 客戶分支把 account 塞進 developer 的輸出，連動 commands/auth.ts 的 data.developer、token_id 補 0、config.ts 登入記錄，依 account_type 區分，缺欄拒存。保留 tokenOwner、期限、撤銷、單次核准及 deviceHolder 同名拒選 | G2-02 · T1 CLI、api、accounts、cross-project-login |
| 私密入口、帳密、訪客與公開報案 | lib/access.ts 移除 0005 前密碼 grant 缺 entry.a 時按 project.client_username 查帳號與舊指紋分支，lib/models.ts 同步。保留專案、停權、密碼指紋、全域開發者、輪替連結、公開報案人及 guest 範圍。routes/account.tsx 保留 /p/:slug/account 的 name、verify、password 及 settings/categories，保留密碼條件更新與撤銷 | G2-02、G3-02 · T1 access、security、guest、public、accounts |
| 專案及帳號管理者 | 移除 commands/admin.ts 的 project client-account、POST /api/v1/projects/:slug/client-account 和 lib/team.ts 的 setClientAccount 自動新增或重設。保留 project create/list/categories/client-link/owner-link、public-reporting、client 與 developer 的 create/list/reset/disable/enable/delete，對應 routes/api.ts 的 projects、clients、developers，保留 createClient、resetClient 分權、自設密碼保護及預填撤銷 | G2-02 · T1 CLI、api、accounts，舊請求不得改密碼 |
| 工單 CLI 與 REST 用戶 | 保留 commands/reports.ts 的 reports、report、create、message、message-edit、message-withdraw、draft、status、request-completion、claim、release、handoff。對應 /api/v1/projects/:slug/reports、/:ref 下 messages（含 PUT/DELETE :id）、drafts、status、request-completion、claim/release/handoff。保留 lib/team.ts 與 client-service.ts 的可見性區分、允許編號查詢的入口及限 public_id 的寫入 | G2-02 · T1/T3 CLI、api、handoff、share-with-client |
| CLI 旁路參數 | 移除 create、message、message-edit、draft 的 image 註冊與合併，僅收 --attach。移除 draft 的 --text 備援，保留 --body 和 request-completion 自己的 --text。commands/auth.ts 的 patrol-token revoke 只留文件化 --id，移除 positionals[0] 備援。混用也要在上傳、發令前失敗。adjust 整支見下節 | G2-02 · T1 CLI，反轉 draft 別名成功案例 |
| 狀態、分頁、縮圖 | 移除 src/shared/status.ts 的 LEGACY_STATUS_LABELS（待處理、待審核）及 CLI、mcp.ts 說明。保留 new、needs_input、completed 與現行顯示名稱，維持完成權限。routes/api.ts 團隊 listReports 用 getAll('status')，客戶 listOwnReports 提前返回，須防無效輸入被忽略。將 statusUrl 摘要連結改用等價 tab，renderPortal 移除 status 回退，保留 API status。移除舊 latest_message_at 排序暗示（現為所有未知值共用 conversation 預設），未知查詢不可放寬範圍。attachment-thumbs 僅留 client/attachment-thumbs.js 送的 ids[]，移除 ids 回退 | G2-02 · T1 portal-tabs、attachment-live、api、units、CLI |
| 瀏覽器導航 | routes/web.tsx 移除無現行產生端的 /login 轉址。保留 /、/public-reports、/owner、/owner/login、logout、projects、/owner/:slug 及兩側 access、login、/p/:slug 與 logout。ownerIndex 仍供登入轉址。保留清單、看板、conversations 與單筆、attachment-thumbs、reports 新增、單頁、activity、dialogs、attachments、update、delete、client-delete、restore、category、status、request-completion、claim、handoff。表單與非同步操作分別核對 POST、PATCH，parseIssues 的 [] 限實際陣列欄位 | G2-02 · T1/T3 reports、chat、portal-tabs、cross-project-login |
| 巡檢排程 | 保留 patrol-token issue/list/revoke → /api/v1/patrol-tokens。routes/patrol.ts、lib/patrol.ts 的 /api/patrol/projects、:slug/attention、reports/:ref、messages 新增編輯收回、drafts、request-completion、needs-input 保留專用授權與日誌。重寫 attention 的 handledAt，移除調整時間，不能復用為 W3 驗證入口 | G2-01、G3-01 · T2/T3 patrol |
| Claude Code、Codex、其他 MCP 用戶 | 保留 commands/auth.ts 的 mcp install/token、CODEX_HOME、config.toml 備份、重新安裝撤銷。index.tsx 的 /mcp → tokenOwner → mcp.ts，兩端保留 list_reports、get_report、create_report、add_message。團隊另保留 request_image_upload、set_status、request_completion、edit_message、withdraw_message、claim_report、release_report、write_handoff、list_clients、create_client、set_client_disabled、delete_client。保留 lib/agents.ts 的 clientInfo.name、mcp_client、CLI api.ts 的 X-Feedback-Desk-Agent 與 FEEDBACK_DESK_AGENT、CODEX_THREAD_ID、CODEX_SESSION_ID、CLAUDECODE 作標記，不給額外權限 | G2-02、G3-01 · T1/T2 CLI、agent-label、api、handoff，分身分列工具 |
| Worker 共用層 | 保留 index.tsx 的 fetch、APP_SECRET、Access、Origin、Cookie、CSP、錯誤處理，scheduled 只清 pruneStaleUploads、pruneExpired。保留 lib/security、rate-limit、crypto、cookies、turnstile、db 與 routes/context。Cron、對話更新、縮圖輪詢均非 AI 派工 | G2-01 · T3 security、units、chat、attachment-live |

## 調整重點（B02）

下列由 **G3-01 與 G3-02 同批驗收 T2**。在共用解析層拒絕已移除欄位，含新舊混送，避免忽略欄位後仍新增留言、寫 R2、消耗簽章或觸發通知。

| 觸發與消費者 | 移除或重寫的證據 | 保留與回歸 |
| --- | --- | --- |
| CLI、Web、API、巡檢、MCP 寫入 | 移除 adjust（含 --by-id、--append、--image）、write_adjustment、routes/paths.ts 路徑、web.tsx 的 POST /p/:slug/reports/:publicId/adjustment 410、api.ts 的 POST 及 patrol.ts 的 PUT projects/:slug/reports/:ref/adjustment。刪 team.writeAdjustment、reports.updateAdjustment、mergeNote、MAX_ADJUSTMENT_NOTE、EventKind 與巡檢動作中的 adjustment、shared/completion.ts 兩項 ADJUSTMENT 常數 | 保留一般留言、交接 note、lib/completion.ts 的 requestCompletion。CLI、api、patrol、message-status-rule |
| 上傳、簽名與下載 | 移除 web.tsx PUT uploads 的 adjustment、lib/models.ts、uploads.ts、signed.ts 的類型及 k 值。重寫 api.ts 工單 PUT uploads 和 POST upload-url，團隊非 message 會落到 adjustment，客戶會強制改成 message。mcp.ts 的 request_image_upload 省略 purpose 也預設 adjustment。拒絕缺漏或錯誤的工單用途，連動 inline 圖、routes/files.tsx 的 /files/upload 及 /files/:id | 保留專案開單、公開上傳、留言、草稿、簽名期限與 nonce、檔案歸屬、影片限制。附件 kind 的 feedback 搭配 message_id，勿誤刪。security、video-attachments、attachment-list、public |
| 讀取、附件與呈現 | 移除 lib/team.ts、client-service.ts、CLI report 下載與 mcp.ts get_report 的 adjustment_note、adjustment_attachments。清 web.tsx 單頁、對話、dialogs、views/portal.tsx、report.tsx 的 adjustmentAttachments、AdjustmentBlock、PastNotes、data-chat-adjustment 及 client/report-dialog-thread.js 過濾。清 src/shared/attachment-rules.ts、lib/patrol.ts、commands/auth.ts、rich-text.tsx、client/feedback.js、thread-details.js 過時說明 | 保留 RichText、Album、Activity、DraftsSection、DetailSide、附件燈箱、展開狀態及 rows.ts 與 rows-reference.tsx 共用規則。jira-redesign、album、rows、rich-text、chat-panel-drafts |
| 未讀與通知 | 移除 reports.ts 的 adjustmentNewForClientSql 及未讀 SQL 分支、web.tsx conversations 的 adjustment_updated、client/chat-panel.js 清旗與 has_update 合併，清 lib/notifications.ts 過時說明及事件消費端 | 保留帳號與共享已讀、留言未讀、通知去重、已收回內容及附件不可見。unread、unread-indicators、chat-awaiting、message-manage |
| 人工回覆及審稿 | 保留 web.tsx 的 messages、update、withdraw，drafts 的 send、update、discard、files/:index。lib/drafts.ts 先於 G2-01 移除 automationDraftSend、failedAutomationAssertion 與專屬 409，保留人工送出及替換條件 | 保留 shared/message-manage.ts、timeline.ts、client/message-drafts.js、message-edit.js、attachment-composer.js、完成與確認視窗。drafts、confirm-dialog、jira-redesign，草稿客戶 403、收回附件 404 |

## 舊派工與外部系統（B03、B06）

本節全部由 **G2-01 移除，G2-03 驗 T3，G4-02 驗 T6**。包含直接執行 Node、Shell、測試伺服器與範例可走的入口。外部使用者按儲存庫內的呼叫與設定辨識，無法從版控推定站外排程已停用。

| 消費者與觸發 | 要移除的路徑、設定及副作用 | 驗證來源 |
| --- | --- | --- |
| OpenCode PM/RD | .opencode/agents/{pm,rd}.md、skills/airedale-pm-rd/SKILL.md、opencode.json、scripts/agents/pm_poll.sh 的 legacy 和預設 queue 兩路。移除 OPENCODE、PM_MODEL、PM_INTERVAL、PM_POLL_LOG、NODE_BIN 與 FEEDBACK_DESK_POLL_MODE 的這些用法。FEEDBACK_DESK_MCP_TOKEN 仍可由人工 MCP 用戶使用 | 檢查啟動腳本、設定與提示詞，無輪詢替代路徑 |
| W1 內網領件程序 | scripts/agents/consumer/{cli,index,queue,state}.mjs、scope/{index,evidence,local-repository,policy}.mjs。移除 FEEDBACK_DESK_ 下 AUTOMATION_TOKEN、CONSUMER_*、PROJECT_SLUG、ENVIRONMENT、WORKER_ID、SCOPE_*、POLL_MS、HEARTBEAT_MS、MAX_ATTEMPTS、RETRY_BASE_MS。保留 CLI 的 URL 使用 | automation-consumer、automation-scope、automation-queue |
| W2 模型、Git、Docker、GitLab | analysis/{index,evidence,model}.mjs、repair/{index,checks,git,gitlab,local,policy}.mjs、fixtures/prepare.mjs 與 projects.json。移除 FEEDBACK_DESK_ANALYSIS_* 直連與 adapter、FEEDBACK_AUTOMATION_* 證明金鑰讀取、修復憑證參照、分支與 MR 提交。移除 src/shared/automation-analysis.mjs 及 .d.mts | automation-analysis、automation-repair、automation-decisions |
| W3 Whippet 巡檢回報 | inspection/{cli,client,index,state}.mjs、FEEDBACK_DESK_INSPECTION_* 與設定引用的專案環境 token，移除自動建單、分組、回鏈及狀態檔讀寫 | automation-inspection、automation-inspections |
| W4 部署系統與 Whippet | deployment/{cli,index,outbox,policy}.mjs、FEEDBACK_DESK_DEPLOYMENT_*、來源及 Whippet 讀取／排程金鑰參照。移除待送、排重測、回傳結果及自動關單。保留 Whippet 作未來獨立驗證服務 | automation-deployment、automation-deployment-retests |
| 機器 API | index.tsx 解除 /api/automation，routes/automation.ts 的 scopePath /:project_slug/:environment、專屬授權及 bodyLimit 一併移除。涵蓋 events、claim、renew、progress、operations/intent、operations/receipt、input、decisions、mr-links、local-branches、inspection-events、inspection-links 讀寫、deployments、retest-intents 清單與單筆、retest-runs、retest-results | test/worker/automation-*.test.ts，逐一查路由不存在、無寫入 |
| 團隊 API | routes/api.ts 移除 teamAutomationContext、teamAutomationPath（/api/v1/projects/:slug/reports/:ref/automation/:environment 本身及 review、evidence），以及 /api/v1/projects/:slug/automation/:environment 下 deployments/:deployment_id、retest-runs/:run_id，清 readInput、identifier、revision、AutomationError 相依 | 保留團隊身分檢查及一般 team.ServiceError，api、handoff |
| 共用交易 | 移除 lib/automation.ts、automation-decisions.ts、automation-inspections.ts、automation-deployments.ts、automation-retests.ts。lib/reports.ts 在客戶留言批次內直接呼叫 customerReplyEvent，與 drafts.ts 的自動審查一起拆。保留留言、來源 report_events、草稿、附件及原子寫入 | reports、drafts、handoff、message-manage，無服務也能人工完成 |
| 測試及操作指南 | 移除 scripts/agents 各 README、vitest.w1.config.ts、test/fixtures/w1 的 replay、fault-proxy、JSON，w2 的 model、repair-runner、LOCAL，test/w1 的 bootstrap、queue、runtime、scope，w2 harness、TodoMVC、GitLab，w3 desk、serve、live，w4 journey、release、target、live，兩份 whippet-fixture.sql 與專屬說明。test/cli 6 組與 test/worker 4 組 automation 測試移除前轉錄共用拒權、重送與人工案例 | 保留 vitest.cli.config.ts、vitest.config.ts，查 npm test 收錄及 Node 直跑旁路 |

## D1 物件與資料流（B04、B05）

基準 migrations/0001～0020 最終明列 **47 表、31 索引、24 觸發器、1 檢視表**。不含 PK、UNIQUE 自動索引及平台內部物件。以下依建立檔列名，重建的觸發器取最後定義，檔號對應原始 SQL。0001～0015 由 G3-02 保留現用結構並重寫為唯一 `migrations/0001_init.sql`。0016～0020 由 G2-01 移除下列 automation_ 物件及其全部欄位、約束和相依，來源責任另列。G3-04 驗 T4、T5。

| 原檔 | 類型 | 物件名稱 | 處置 |
| --- | --- | --- | --- |
| 0001 | INDEX | `reports_project_created_idx`、`reports_project_status_activity_idx`、`reports_creator_type_idx`、`messages_report_created_idx`、`attachments_report_idx`、`uploads_created_idx`、`rate_limits_reset_idx` | 保留 |
| 0001 | TABLE | `developers`、`messages`、`device_codes`、`rate_limits` | 保留 |
| 0001 | TABLE | `projects`、`reports`、`attachments`、`uploads`、`api_tokens` | 重寫 |
| 0002 | INDEX | `uploads_purpose_created_idx` | 保留 |
| 0002 | TABLE | `used_upload_nonces` | 保留 |
| 0004 | TRIGGER | `reports_chat_version_insert`、`reports_chat_version_owner_read`、`reports_chat_version_client_read`、`reports_chat_version_delete`、`messages_chat_version_insert`、`messages_chat_version_delete` | 保留 |
| 0004 | TRIGGER | `reports_chat_version_update` | 重寫 |
| 0005 | INDEX | `client_accounts_project_username_idx`、`client_accounts_username_idx`、`client_reads_report_idx` | 保留 |
| 0005 | TABLE | `client_accounts`、`client_reads` | 保留 |
| 0006 | INDEX | `api_tokens_developer_idx`、`api_tokens_client_account_idx`、`handoff_notes_report_idx`、`report_events_report_idx` | 保留 |
| 0006 | TABLE | `handoff_notes` | 保留 |
| 0006 | TABLE | `report_events` | 重寫 |
| 0010 | INDEX | `patrol_tokens_developer_idx`、`patrol_logs_token_idx` | 保留 |
| 0010 | TABLE | `patrol_tokens`、`patrol_logs` | 保留 |
| 0012 | INDEX | `message_drafts_report_idx` | 保留 |
| 0012 | TABLE | `message_drafts` | 保留 |
| 0013 | TRIGGER | `message_drafts_chat_version_insert`、`message_drafts_chat_version_update`、`message_drafts_chat_version_delete` | 保留 |
| 0015 | TRIGGER | `messages_chat_version_update` | 保留 |
| 0016 | INDEX | `automation_scopes_customer_ingress`、`automation_events_scope_cursor`、`automation_events_report`、`automation_work_claim` | 移除 |
| 0016 | TABLE | `automation_scopes`、`automation_tokens`、`automation_events`、`automation_work`、`automation_work_attempts`、`automation_operations` | 移除 |
| 0016 | TRIGGER | `automation_attempt_started`、`automation_customer_report_created`、`automation_report_revised`、`automation_report_removed`、`automation_message_added`、`automation_message_revised`、`automation_scope_created`、`automation_token_revoked` | 移除 |
| 0016 | VIEW | `automation_backfill_candidates` | 移除 |
| 0017 | INDEX | `automation_reviews_work` | 移除 |
| 0017 | TABLE | `automation_policies`、`automation_repositories`、`automation_reviewers`、`automation_decisions`、`automation_reviews`、`automation_commands`、`automation_assertion`、`automation_drafts`、`automation_mr_links` | 移除 |
| 0018 | TABLE | `automation_local_branches` | 移除 |
| 0019 | INDEX | `automation_inspection_group_open`、`automation_inspection_group_history`、`automation_inspection_pending_links`、`automation_inspection_report_runs` | 移除 |
| 0019 | TABLE | `automation_inspection_tokens`、`automation_inspection_targets`、`automation_inspection_groups`、`automation_inspection_runs`、`automation_inspection_receipts` | 移除 |
| 0019 | TRIGGER | `automation_attempt_released`、`automation_event_enqueue`、`automation_scope_changed`、`automation_inspection_group_closed`、`automation_inspection_group_removed` | 移除 |
| 0020 | INDEX | `automation_retest_target_mr`、`automation_retest_target_inspection`、`automation_retest_pending`、`automation_retest_report_history` | 移除 |
| 0020 | TABLE | `automation_w4_tokens`、`automation_deployment_sources`、`automation_retest_targets`、`automation_deployments`、`automation_retest_intents`、`automation_retest_reports`、`automation_retest_results`、`automation_retest_receipts`、`automation_retest_report_results` | 移除 |

### 合併時逐項核對

| 原檔與消費者 | 欄位、限制、資料操作 | 責任與驗證 |
| --- | --- | --- |
| 0001、0002、0005、0009 · access、account、team | 保留 projects.slug、developers.username 唯一，連結雜湊、client_display_name、login_prefill_*、公開開關預設關、report_categories、disabled_at、password_set_by_self。移除 projects.client_username、client_password_hash 及複製帳號、清密碼 SQL。保留 client_accounts 專案級 username 唯一、跨專案索引、專案刪除 CASCADE | G3-02 · accounts、guest、cross-project-login |
| 0001～0003、0005、0006、0008、0011 · reports、team | reports 專案 FK 連刪、public_id 唯一、status 預設 new、completed_at、client_deleted_at、category、shared_with_client 預設 0、creator_agent、claimed_by_developer_id、claimed_agent、claimed_at 保留。移除 adjustment_note、adjustment_updated_at。保留 owner_last_read_at、client_last_read_at 和 client_reads 帳號＋工單複合主鍵及雙 FK 連刪。移除 0003 兩段已讀回填、0005 作者／上傳者回填及複製已讀。帳號刪除時建立者、留言者、上傳者與認領人 FK 仍 SET NULL | G3-01、G3-02 · unread、reports、share-with-client |
| 0001、0002、0006、0007、0010 · device、api、patrol | 移除初代單一 developer_id 必填設計與 api_tokens_next 複製、刪表、更名，直接建最終 api_tokens。保留 token_hash 唯一、agent、expires_at、mcp_client、開發者與客戶二擇一 CHECK。device_codes 保留兩種帳號 FK、兩碼唯一、pending、requester_ip、token_days。帳號撤除連刪關聯憑證，patrol_tokens 雜湊唯一、patrol_logs 從屬 token。保留 rate_limits.key、used_upload_nonces.nonce 主鍵及到期清理 | G3-02 · security、accounts、patrol |
| 0001、0002、0006、0012、0014、0015 · 留言與附件 | 保留 messages.author_agent、is_completion_request 預設 0、deleted_at、message_drafts.attachments JSON。工單連刪留言、附件、草稿、交接與事件，留言連刪附檔和替換草稿，交接、事件、草稿的帳號 FK 失效置空。uploads 隸屬專案與可空工單。attachments.kind 預設 feedback、uploads.purpose、report_events.kind 是文字欄，排除 adjustment 時同步改應用型別與驗證；保留其他事件和索引 | G3-01、G3-02 · drafts、handoff、message-manage、album |
| 0004、0013、0015 · chat 版本 | 保留 projects.chat_version_owner/client 兩計數初值 0。reports_chat_version_update 移除 adjustment_updated_at 比較。工單、留言增刪改仍更新雙方，已讀分側、草稿僅團隊。不要把聊天版本當來源修訂版 | G3-01、G3-02 · chat、unread-indicators、drafts |
| 0016 · 來源事件與版本 | 保留 reports.report_revision 初值 1 的版本責任，重寫 automation_report_revised、automation_message_added、automation_message_revised 的有效輸入變更判斷，涵蓋工單、可見性、結案、補件、編修與收回，核對純附件異動。移除 automation_manual_takeover、依認領回填與認領永久停派。保留 report_events 的 claim、release、takeover（強制認領）與 handoff，不能把 takeover 直接當流程接手。保留指派與明確接手分離、接手或關單拒寫的要求。建立、補件、刪除須保有來源事實，report_events 隨單刪除，不能直接充當可續讀的刪除通知。C4 前不產生舊工作、不自動補派 | G1-02 定義邊界，G2-01、G3-02 · T3 reports、handoff，C4/C5 再驗 E10 |
| 0017～0020 · 舊工作狀態 | 移除 work 的 next_action、proposal_revision、decision_outcome、decisions.delivery_mode、0018 automation_repositories_next 轉表、inspection_ingress、兩處 ingress_kind、auto_close_inspections。0019 取代 0016 的 automation_event_enqueue、automation_scope_changed、automation_attempt_released，兩代都移除。工作、審查、驗證、部署的唯一鍵、部分索引、CHECK、租約和收據不匯入 Collie | G2-01 · T3 無佇列、副作用或殘留觸發器 |

## Collie 與 PostgreSQL（B03～B05）

**G3-03 重寫 SC/db/migrations 為唯一 V1__init.sql，G3-04 複驗 C1～C3、T4、T5。** 保留以下 public 的 15 表及 4 個明列索引，含原型別、非空、非空白、複合鍵、CHECK、預設值和 FK。無另建的應用檢視表或觸發器。表中鍵若無特記均沿用原組織、專案範圍。

| 原始 SQL | 保留物件與限制 | 消費者與回歸 |
| --- | --- | --- |
| V1__project_membership | organizations → projects → project_members，專案名稱組織內唯一，成員含 source_instance、account_id，can_read、can_review、can_manage 預設 false | internal/auth/project.go、project_test.go，跨租戶拒讀 |
| V2__ticket_intake | source_connections 組織內來源唯一，writer_enabled 預設 false，writer_epoch 正數。source_cursors 依連線唯一，version 初值 1。tickets 依連線及 external_id 唯一，ticket_versions 依 ticket_id、input_version 定位，source_revision 加 content_digest 去重。保留 tickets.current_input_version 回指版本的 DEFERRABLE INITIALLY DEFERRED 外鍵 | internal/adapters、intake、workflow/intake.go，intake_test.go、flow_test.go |
| V2 事件及案例 | ticket_events 依連線與 event_id 去重，receipt_id 專案內唯一，event_conflicts 保留 incoming_digest。cases、case_links 綁案例與工單，確認人和起訖區間受限，case_link_open 限 valid_until IS NULL 的同組關聯唯一 | internal/cases、app/events.go、events_test.go，重送、衝突、可見性 |
| V2 工作及對帳 | work_items 同工單版本及 stage 唯一，pending、leased、done、blocked 與租約欄一致，lease_token 初值 0。work_pending、work_expired 分別索引待領及已租工作。operation_receipts 以 operation_key 去重，保留 expected_revision、request_digest、pending、reconciling、succeeded、failed、manual，成功需 external_result_id | internal/queue、workflow/write.go 的 Write，flow_test.go、test/intake/recovery_test.go。保留同版未送意圖與送出後查帳，未知結果不換鍵 |
| V3__evidence_receipts | evidence_receipts 主鍵含 workspace、Gateway 專案、使用者、金鑰譜系、任務與 attempt。保留正租約、內部可見、角色、到期、唯一 result_ref、SHA-256 格式與非負大小限制 | internal/evidence 的 local、s3、store，store_test.go、test/corgi/probe_test.go |
| V4__agent_tasks | agent_tasks 依工作及 pm、rd、reviewer、qa 角色唯一，operation_key 全域唯一，task_id 專案內唯一，工作與票據 FK，original 不可更新，generation 初值 1，reclaimed 預設 false。agent_unreclaimed 限同票同角色未回收任務唯一 | internal/agents、corgi、app/agents.go，validate_test.go、client_test.go、agents_test.go，保留 RecoverWithLease、PollWithLease |

- **保留角色初始化**。SC/db/init/01-app.sh 由 collie_migrator 建 collie_app，public schema 歸 migrator，撤銷 PUBLIC 的庫及 schema 權限，只給應用 CONNECT、USAGE。組織、專案、成員、來源連線只讀，其餘 11 表 SELECT、INSERT。UPDATE 限 source_cursors(cursor_value, version)、tickets(display_key, url, version, current_input_version)、work_items(state, available_at, lease_owner, lease_token, lease_until)、operation_receipts(state, external_result_id, updated_at)、case_links(confirmed_by, valid_from, valid_until)、agent_tasks(task_id, progress, generation, reclaimed)。無應用 DDL 或 DELETE。
- **重寫就緒檢查**。SC/internal/platform/schema.go 的 schemaVersions 現為 1～4，CheckSchema 僅驗成功 SQL 序列及前三表 SELECT。改驗唯一成功版本 1、必要物件及權限。flyway_schema_history 目前僅授 installed_rank、version、type、success 讀權，校驗由部署者 Flyway validate 負責。SC/deploy/compose.yaml 現跑 migrate，須防同名舊 V1、無歷史非空庫、額外版本、缺物件和權限不足。schema_test.go、app_test.go、SC/test/intake/run.sh 同步。禁止 clean、repair、baseline 補登。

## 建置、設定與交付（B04～B07）

| 入口及消費者 | 處置與證據 | 責任與驗證 |
| --- | --- | --- |
| npm 套件與開發者 | 保留 package.json 的 prepare/build → scripts/build.mjs、typecheck、test、test:worker、test:cli 與 tsconfig*.json。重建 client/app.css、feedback.js → dist/public/assets/app.css、app.js、圖示、robots.txt，index.tsx → dist/worker/index.js 與 MCP 分塊，bin.ts → dist/cli.js。pack 僅帶套件中繼資料、dist、migrations、README、LICENSE。查舊字串與殘檔，保留 MCP SDK，勿按 agents 套件名稱刪除 | G2-02、G2-03、G4-02 · T1/T6 npm pack --dry-run、解包核對 |
| Cloudflare 安裝者 | 重寫 wrangler.jsonc 的 feedback-desk 站名、DB、桶名與 wrangler.dev.jsonc 的舊資源預設。保留 DB、FILES、ASSETS、compatibility_date、路由、Cron 與 --no-cron。deploy-dir.ts 的 refreshArtifacts、checkWranglerConfig、init 模板與 migrations_dir 須一致。只刷新專案建置副本，不覆寫登入或挪用舊資源 | G2-02 · T1/T6 CLI init、模板與成品互查 |
| 遠端部署與維運 | commands/deploy.ts 的 deploy 依 secretState 決定 migrateFirst 或發版後再套 SQL，重寫為先驗指定庫，再安裝或同版核對；移除 --skip-migrations 旁路。保留 wrangler.ts、FEEDBACK_DESK_WRANGLER、--dir、bootstrap、account recover 的權限、密碼與撤銷；直接 d1 execute 前也須驗庫。保留既有 APP_SECRET，--new-secret 不得成為錯版復原手段 | G2-02、G3-02 · T4/T5 CLI 隔離部署，錯版不得先發布 |
| 本機、容器 | package.json dev 與 docker-entrypoint.sh 直接 wrangler d1 migrations apply DB --local，改共用檢查再啟動 wrangler dev。保留 PORT、DATA_DIR、/app/.wrangler、app-secret、BOOTSTRAP_ADMIN/NAME/PASSWORD。DATA_DIR 目前用於密鑰，Wrangler 未顯式指定 persist，須核對驗庫與服務指向同庫。Dockerfile 的 COPY . . 受 .dockerignore 限制，須查映像是否殘留腳本、測試入口或舊 SQL。移除 Dockerfile 註解引導掛回舊卷 | G3-02、G4-02 · T4～T7，Dockerfile 超出現有卡範圍，PM 需擴列給 G2-02 |
| Worker 設定與 CI | env.ts 的 config 保留 FEEDBACK_ 下 LABEL_CLIENT/OWNER、SHARED_OWNER_NAME、PORTAL_TITLE、HOME_*、PUBLIC_*（含節流與待上傳限額）、GUEST_CLIENT_PROJECT/ACCOUNT、TURNSTILE_SITE_KEY/SECRET_KEY、UTC_OFFSET、TIMEZONE_NAME。保留 LOGIN_PREFILL_ENABLED 與 OWNER_LOGIN_PREFILL_ENABLED/USERNAME/PASSWORD 的明示控制，保留 README 明訂的 ownerEnabled 未指定時跟隨共用開關。保留 CLI FEEDBACK_DESK_UTC_OFFSET_MINUTES，修正省略 MINUTES 的註解。容器目前透傳所有 FEEDBACK_*，應限現用 Worker 鍵，排除舊派工及 CLI 私密設定 | G2-02 · T1/T6 guest、public、accounts、CLI |
| D1 測試與歷史 | vitest.config.ts 的 readD1Migrations → TEST_MIGRATIONS → test/worker/apply-migrations.ts 保留單檔建庫。移除 wrangler.test.jsonc、test/worker/env.d.ts 的 UPGRADE_DB、accounts 的 0005 升級正例及 unread 的 0003 back-fill，改驗拒絕舊 grant、空庫初值與同版重啟。d1_migrations 僅一筆 0001，另比 sqlite_schema 正規化指紋、foreign_key_check、integrity_check，排除平台內部物件。無歷史非空、同名異版、缺物件及額外歷史均停用 | G2-02 先處理 Wrangler 設定，G3-02、G3-04 · T4/T5 |
| Collie 程序及部署者 | 保留 SC/go.mod、go.sum、Dockerfile、.dockerignore → /usr/local/bin/collie，cmd/collie/main.go → internal/config.Load、app.Run 的 serve、worker、all。COLLIE_ADDR、COLLIE_DATABASE_URL、COLLIE_MODE、COLLIE_PORT、COLLIE_APP_PASSWORD、COLLIE_MIGRATOR_PASSWORD、PGPASSWORD 與 POSTGRES_*、FLYWAY_* 分身分提供。Compose db（postgres:17-alpine、pgdata、db/init）→ flyway（13.13.0、唯讀 db/migrations）→ collie。保留 /healthz、/readyz，驗庫失敗 readyz 503、worker 停領。未綁定時待命 | G3-03、G3-04 · T4/T5 main_test.go、app_test.go、schema_test.go |
| 來源及 Agent 整合者 | 保留 SC/contracts 的 openapi-v1.yaml、ticket-adapter.md、service-boundaries.md、corgi-integration.md、events 與 agent-results 的 schema、正反例及兩層 verify.cjs。保留版本拒絕、租戶、操作鍵、授權、證據及回呼檢查。Airedale、Jira、GitLab、Runner、Whippet、Corgi 的目標整合與已掛載探針分開驗。SC/test/corgi 的 live_test.go、probe_test.go 及 COLLIE_C305_* 僅作受控測試，COLLIE_TEST_*、COLLIE_C2_TEST_DATABASE_URL、COLLIE_C3_TEST_DATABASE_URL、COLLIE_C304_TEST_DATABASE_URL 僅供隔離庫 | G1-02、G3-04、G4-02 · 契約、E14～E17，C3-05 實機另驗 |

## 文件與結案

- **G4-01 重寫操作指引，G4-02 驗 T6**。兩端 README、AGENTS、.agent-rules、SC/deploy/README.md、docs/guides/pm-prompt.md、architecture/integration.md、requirements/automation.md 與兩端 tracking/handoff 對照現版。移除升級、舊命令、舊輪詢、舊 SQL 步驟與 Laravel 等本庫不存在的實作指示。保留規格、設計、術語、ADR、研究、截圖及歷次 devlog 的追溯用途。舊 waves、W1～W4 與 V1～V4 證據標示歷史，不能當啟動或通過依據。保留 LICENSE、編輯器設定及 Git 忽略規則。
- **G4-03 登錄 T7，全部既有資源排除清理**。候選僅列類別。個人設定、MCP 設定與備份涉及憑證，專案 .feedback-desk 涉及部署狀態，.wrangler、D1、R2、Docker 卷、pgdata、證據目錄及物件桶涉及資料、權限與收據，consumer、scope、inspection、deployment 狀態與 Git 工作目錄涉及未決操作。未查內容、未取得刪除授權，禁止複製、掛舊卷或自動清除。
- **複核方式**。以 `git ls-files` 固定範圍，`git grep -nEi 'legacy|older|before migration|feedback-desk|client-account|--image|adjustment|automation_|pm_poll|opencode|UPGRADE_DB|skip-migrations'` 後逐項回查註冊、預設、備援和實際產生端。以 `git grep -nEi '^(CREATE|ALTER|DROP|GRANT|REVOKE|INSERT|UPDATE)' -- migrations services/collie/db` 比對上述物件。整合時由 G3-04 加上兩庫實際目錄及權限差異，G4-02 比對安裝包、映像與路由，G4-03 再填結案 SHA。無 Corgi 或來源綁定期間只承諾人工流程，G4 和 C3-05 均放行後才能啟動 C4。
