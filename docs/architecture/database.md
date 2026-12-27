# V1 資料字典與 Flyway 建庫規格

> R 系列回歸參考。整併版先讀[U 系列基準](unified.md)，雙站、服務命名、獨立交付與預設觸發方式以新決策為準。

本頁是重構的邏輯與實體設計，供各波實作同一份 V1 與驗庫測試。表名與型別是實作基準，現行 D1 與 Collie 舊庫不適用。參閱[關聯圖](domain-model.md)、[部署及保留期限](storage-operations.md)、[需求 Q1～Q73](../requirements/workspace-refactor.md)。

## 讀表方式

- 每表都有應用產生的 `id uuid PRIMARY KEY`（UUIDv7）與 `created_at timestamptz`。可變現況表另有 `updated_at timestamptz` 與 `row_version bigint`，條件更新成功才遞增。版本、事件、評分、決策及稽核採追加，修改產生新列。
- G 為服務本地全域。O 自帶 `organization_id uuid`，W 再加 `workspace_id uuid`。工作區及組織本身以 id 代表自身。R 為 Receiver 的獨立範圍，含 `route_id uuid`。所有範圍欄位必填。不同服務即使表名相同也沒有共享資料表。
- 欄位預設 text，`?` 可空，否則 NOT NULL。型別縮寫 U = uuid、T = timestamptz、I = integer、L = bigint、B = boolean、J = jsonb、X = bytea、N = numeric(20,8)、A = text[]。時間一律 UTC。雜湊欄位存摘要，外部識別碼以字串原樣保存。必填識別碼不可空白。狀態和角色以 CHECK 限定契約值。
- `user→users` 代表 `user_id uuid` 外鍵，`user→users?` 可空。每個 O/W/R 表建立範圍與 id 的唯一鍵，子表以相同範圍的複合外鍵參照。W 指向 O 也帶組織。預設禁止連帶刪除。UQ、IX 分別為唯一鍵、一般索引，自動加上所在表的範圍前綴。FK 欄位若無涵蓋索引則補索引。表中唯一鍵與索引用簡寫的外鍵名稱。
- 主體跨組織可登入，但成員、外部帳號、憑證和角色各自隔離。服務間只傳契約 ID，禁止遠端外鍵。金鑰、登入碼及可直接存取的檔案 URL 不得進入 JSON、事件、稽核或索引。

## Airedale 與 Collie 各自建立的基礎表

獨立安裝各自有本機帳號與工作區。若共用企業登入，以已驗證 issuer 與 subject 對應，不能因同名、同 Email 或工作區 slug 相同而互認。Airedale 透過來源連線對應 Collie 工作區，無需同步兩庫主鍵。

| 範圍與表 | 欄位 | 約束或查詢 |
| --- | --- | --- |
| G organizations | slug, name, state | UQ(slug) |
| G users | kind, display_name, login?, password_hash?, disabled_at:T?, platform_admin:B | UQ(login) 限本機帳號，kind 區分人員、服務 |
| G identities | user→users, issuer, subject, verified_at:T | UQ(issuer,subject) |
| G credentials | user→users, kind, digest, expires_at:T, revoked_at:T?, last_used_at:T? | UQ(digest)，登入階段、裝置授權及救援一次碼到期失效 |
| O organization_members | user→users, role, state | UQ(user) |
| O workspaces | slug, name, state, key_prefix, next_number:L, public_reporting:B | UQ(slug)，鎖列配置本地編號 |
| W workspace_members | member→organization_members, state | UQ(member) |
| W member_roles | member→workspace_members, role | UQ(member,role)，允許多角色 |
| W api_tokens | member→workspace_members, kind, digest, scopes:A, expires_at:T, revoked_at:T? | UQ(digest)，區分服務、CLI、巡檢等用途 |
| O secrets | provider, key_version, ciphertext:X?, secret_ref?, rotated_at:T? | 內建密文封裝或外部參照擇一，只限憑證處理程序 |
| O retention_defaults | category, days:I?, enabled:B | UQ(category)，NULL 表示長期 |
| W retention_rules | category, days:I?, enabled:B | UQ(category)，關閉時不排清理 |
| W objects | bucket, object_key, version?, digest, mime, filename, bytes:L, state, expires_at:T?, deleted_at:T? | UQ(bucket,object_key)，IX(state,expires_at)，物件鍵全域不重用 |
| W operation_receipts | actor_ref, operation_key, action, target_ref, request_digest, expected_revision?, state, external_ref?, result:J?, checked_at:T? | UQ(actor_ref,operation_key)，IX(state,checked_at) |
| W outbox_events | event_key, topic, payload:J, available_at:T, attempts:I, lease_until:T?, lease_token:L, delivered_at:T? | UQ(event_key)，IX(available_at,id) 限未送達 |
| O audit_logs | workspace_id:U?, actor_ref, action, target_ref, trace_id, before_digest?, after_digest?, outcome | IX(workspace_id,created_at,id)，工作區非空時另設同組織 FK 及可見性限制 |
| G system_audit | actor_ref, action, target_ref, trace_id, outcome | IX(created_at,id)，僅平台操作及首帳號救援，不含客戶內容 |

組織與工作區初始化使用冪等管理命令，先建預設組織，受控環境建立首位管理員。V1 不塞帳號、預設密碼或外部服務資料。限制帳號被停用後既有權杖繼續使用，每次操作檢查即時成員與授權。

## Airedale 原單庫

| 範圍與表 | 欄位 | 約束或查詢 |
| --- | --- | --- |
| W reports | display_key, reporter→workspace_members?, reporter_ref, reporter_name?, reporter_token_hash?, title, description, issue_type?, priority?, labels:A, environment_name?, environment_version?, page_url?, category?, status, shared:B, assignee→workspace_members?, takeover:B, revision:L, latest_activity_at:T, completed_at:T?, deleted_at:T? | UQ(display_key)，IX(status,latest_activity_at,id) 限有效單，公開報案用獨立權杖 |
| W messages | report→reports, author→workspace_members?, author_ref, revision:L, author_kind, agent?, visibility, body, deleted_at:T? | IX(report,created_at,id) 限未收回 |
| W message_drafts | report→reports, author→workspace_members, body, state, published→messages? | IX(report,state)，僅團隊可讀 |
| W uploads | owner_ref, object→objects, nonce_hash, expires_at:T, claimed_at:T? | UQ(nonce_hash)，原子認領一次 |
| W attachments | report→reports, object→objects, message→messages?, draft→message_drafts?, caption, author_ref, revision:L, visibility | UQ(object)，兩個可空父最多一個，同屬該單 |
| W read_positions | report→reports, viewer_ref, last_read_at:T | UQ(report,viewer_ref) |
| W handoff_notes | report→reports, author→workspace_members, body | IX(report,created_at) 限團隊 |
| W report_events | report→reports, revision:L, kind, actor_ref, sequence:L, occurred_at:T, message→messages?, payload:J | UQ(sequence)，UQ(report,revision,kind)，刪除保留同步標記 |
| W report_acceptances | report→reports, revision:L, reporter_ref, outcome, comment?, receipt→operation_receipts | UQ(receipt)，outcome 為 resolved、unresolved 或 help |
| W report_holds | report→reports, reason, released_at:T? | IX(report) 限未解除 |
| W rate_limits | subject_hash, action, window_start:T, count:I | UQ(subject_hash,action,window_start) |

來源契約以 reports.id 作 ticketId，display_key 作 displayKey，title 作 summary，revision 作 sourceRevision，takeover 作人工控制依據。公開報案使用無法直接換取登入權限的穩定 reporter_ref。messages 的 author_ref 由已驗證身分產生，供串接端辨別自身回聲；visibility 限 public 或 internal。讀取留言、附件清單與單一附件都須驗原單、留言可見性及撤回狀態。附件 authorRef 取自已驗證的上傳者，認領時將 owner_ref 固定為 author_ref。外部附件沿用來源提供的受限作者參照，來源未揭露時用 unknown，不能據此認領或授權。附件發布、收回或可見性變更須推進修訂。

report_events.id 對應 eventId，occurred_at 為來源實際變更時間，留言類事件必須提供同單 message_id 作 commentId，其他事件不得填。資料表以工作區、報案 ID、留言 ID 複合外鍵約束。收回仍可傳穩定 ID 與版本，事件不得攜帶已撤回內容。驗收結果與原單狀態、事件、收據同交易寫入。

留言收回、草稿發布與附件掛接使用同一交易重新驗權。收回後讀取留言與其附件都應排除該列，草稿不進客戶端。編輯及收回更新修訂與更新時間，不推進最後活動時間。巡檢使用受限 token 並記錄 audit_logs。來源游標按工作區序號提交順序推進，配置序號至交易提交前要持有相同工作區的順序鎖。

## Collie 接入與工作流程庫

### 連線、程式庫與政策

以下表格除特別標註 O 之外均為 W。

| 表 | 欄位 | 約束或查詢 |
| --- | --- | --- |
| O workspace_templates | name, version:I, defaults:J | UQ(name,version)，禁含憑證及授權 |
| O connections | kind, name, endpoint, instance_key, secret→secrets?, private_workspace→workspaces?, enabled:B, health, checked_at:T? | UQ(name)，IX(kind,instance_key)，專屬連線不可授予其他工作區 |
| connection_grants | connection→connections, resource_ref, actions:A, revoked_at:T? | UQ(connection,resource_ref) |
| source_bindings | grant→connection_grants?, kind, sync_mode, trigger_mode, webhook_secret→secrets?, interval_seconds:I?, filters:J, allowed_actions:A, enabled_at:T?, writer_epoch:L | UQ(grant)，內建來源每工作區一筆，僅內建可無 grant |
| source_cursors | binding→source_bindings, stream, cursor?, last_success_at:T?, error_code? | UQ(binding,stream) |
| external_accounts | instance_key, external_user_id, member→workspace_members?, verified_at:T? | UQ(instance_key,external_user_id) |
| repositories | name, mode, locator, base_branch, purpose, stack:A, grant→connection_grants?, instance→agent_instances? | UQ(name)，依來源限制遠端位置、核准目錄或外部實例 |
| repository_rules | repo→repositories, version:I, action, path_pattern, effect, risk_floor:I, match_rules:J | IX(repo,version)，禁止優先 |
| repository_links | repo→repositories, dependency→repositories | UQ(repo,dependency)，禁止自指 |
| policies | version:I, mode, max_rounds:I, questions_per_round:I, auto_score:I, max_risk:I, max_attempts:I, minutes:I, max_parallel:I, token_budget:L?, cost_limit:N?, enabled:B | UQ(version)，每工作區一筆啟用版，預設協作、2、3、8、3 次、30 分鐘 |
| instructions | role, version:I, body, knowledge_refs:A, allowed_tools:A, allowed_commands:A | UQ(role,version) |
| environments | name, deployment_source, whippet_grant→connection_grants?, project_ref?, test_plan_ref? | UQ(name) |

### 原單與分析過程

| 表 | 欄位 | 約束或查詢 |
| --- | --- | --- |
| tickets | binding→source_bindings, instance_key, external_id, external_key?, display_key, reporter_ref, status, phase, control, assignee→workspace_members?, current_revision:L, closed_at:T?, deleted_at:T? | UQ(instance_key,external_id)，UQ(display_key)，IX(control,phase,updated_at,id) |
| ticket_versions | ticket→tickets, revision:L, source_revision, input_digest, title, description, issue_type?, priority?, labels:A, environment_name?, environment_version?, snapshot:J | UQ(ticket,revision)，來源版本與本地序號分離 |
| ticket_events | binding→source_bindings, event_id, ticket→tickets?, kind, digest, occurred_at:T, state, version→ticket_versions? | UQ(binding,event_id)，IX(ticket,occurred_at) |
| ticket_comments | ticket→tickets, comment_ref, author_ref, visibility, revision, body, deleted_at:T? | UQ(ticket,comment_ref)，IX(ticket,created_at,id) |
| ticket_attachments | ticket→tickets, comment→ticket_comments?, source_ref, filename, mime, bytes:L, author_ref, revision, visibility, object→objects?, withdrawn_at:T? | UQ(ticket,source_ref)，外部附件預設不複製 |
| ticket_holds | ticket→tickets, reason, released_at:T? | IX(ticket) 限未解除 |
| workflow_runs | ticket→tickets, version→ticket_versions, policy→policies, round:I, trigger_ref, state, stopped_at:T? | UQ(ticket,round) |
| workflow_events | run→workflow_runs, sequence:L, stage, actor_ref, reason, receipt→operation_receipts? | UQ(run,sequence) |
| analyses | run→workflow_runs, task→agent_tasks, classification, summary, public_summary?, findings:J, risk:I, route | UQ(task)，risk 0～4 |
| assessments | analysis→analyses, factor, score:I, reason | UQ(analysis,factor)，五項各 0～2，總分由系統加總 |
| evidence | ticket→tickets, kind, source_ref, revision, digest, object→objects?, visibility, expires_at:T? | IX(ticket,kind) |
| assessment_evidence | assessment→assessments, evidence→evidence | UQ(assessment,evidence) |
| cases | title, root_cause?, state | IX(state,updated_at) |
| case_links | case→cases, ticket→tickets, confirmed_by→workspace_members, released_at:T? | UQ(case,ticket) 限有效關聯 |

同一工作區不同綁定命中同一原單時依站台與穩定 ID 去重，GitLab 若用專案內編號須含專案識別。內建來源使用本地穩定 ID。重疊綁定的寫入權衝突交管理員決定，禁止合併權限。工單可見性每次依來源與角色重查。補件輪數按成功的追問收據計算，人工接手、撤權、改版會使舊工作失去寫入能力。

### 派工、修復與驗收

| 表 | 欄位 | 約束或查詢 |
| --- | --- | --- |
| ai_providers | grant→connection_grants, kind, endpoint_mode?, parent_ref?, subproject_ref?, enabled:B, config:J | UQ(grant,kind)，設定不含密鑰 |
| agent_definitions | provider→ai_providers, role, name, version:I, target, capabilities:A, params:J, instruction→instructions | UQ(name,version) |
| agent_instances | definition→agent_definitions, name, credential_hash?, last_seen_at:T?, max_parallel:I, revoked_at:T? | UQ(name)，預設併發 1 |
| pairing_codes | instance→agent_instances, digest, expires_at:T, used_at:T? | UQ(digest)，10 分鐘，一次換證 |
| role_routes | role, priority:I, definition→agent_definitions, enabled:B | UQ(role,priority)，備援預設關閉 |
| work_items | run→workflow_runs?, stage, dedup_key, state, priority:I, available_at:T, attempts:I, lease_owner?, lease_until:T?, lease_token:L, writer_epoch:L, last_error? | UQ(dedup_key)，IX(priority,available_at,id) 限待領，IX(lease_until) 限已領，超限轉失敗隔離 |
| agent_tasks | work→work_items, role, input_version→ticket_versions, policy→policies, operation_key, authorization_digest, input:J, state, deadline:T, cancelled_at:T?, reason? | UQ(operation_key)，IX(state,deadline) |
| agent_attempts | task→agent_tasks, number:I, definition→agent_definitions, instance→agent_instances?, external_ref?, context_ref?, lease_token:L, lease_until:T?, state, started_at:T, ended_at:T?, tokens:L?, cost:N?, currency?, output:J?, receipt→operation_receipts? | UQ(task,number)，同任務未回收時禁止重派 |
| repair_plans | run→workflow_runs, case→cases?, version:I, digest, risk:I, scope, strategy, acceptance, verification | UQ(run,version)，綁定不可變方案 |
| repair_targets | plan→repair_plans, repo→repositories, base_commit, allowed_paths:A, deploy_order:I, rule_version:I | UQ(plan,repo) |
| repair_approvals | target→repair_targets, ticket_version→ticket_versions, reviewer→workspace_members, decision, plan_digest, policy→policies, reason | IX(target,created_at)，重查審查資格 |
| repair_tasks | target→repair_targets, branch, state, commit_ref?, mr_ref?, receipt→operation_receipts? | UQ(target)，每庫獨立交付 |
| repair_attempts | repair→repair_tasks, number:I, task→agent_tasks, result, diff→objects?, test_report→objects?, elapsed_ms:L | UQ(repair,number)，每輪實際修改才計次 |
| reviews | repair→repair_tasks, task→agent_tasks, diff_digest, verdict, findings:J | UQ(task)，限本次受審差異 |
| deployments | repair→repair_tasks, environment→environments, commit_ref, release_ref, deployed_at:T, proof→evidence | UQ(repair,environment,release_ref) |
| verifications | deployment→deployments, kind, external_run_ref?, verifier_ref, result, coverage:J, proof→evidence | IX(deployment,created_at) |
| acceptances | run→workflow_runs, reporter_ref, decision, receipt→operation_receipts, note? | UQ(receipt)，每張工單分別驗收 |

跨庫核准同一交易涵蓋所有目標。共用修復逐單核對當前輸入版本、授權及案例關聯；來源封鎖時停止該單動作。重試及對帳沿用操作鍵，實際重做才新增 attempt。外部識別碼不當作本地授權。輸入或輸出大型內容改存受控物件參照。

## Receiver 暫存庫

| 範圍與表 | 欄位 | 約束或查詢 |
| --- | --- | --- |
| G routes | connection_ref, provider, verify_secret_ref, consumer_ref, enabled:B | UQ(connection_ref)，僅持驗證用途的秘密參照 |
| R deliveries | event_id, digest, envelope:J, received_at:T, available_at:T, lease_owner?, lease_until:T?, lease_token:L, acked_at:T?, expires_at:T, state | UQ(event_id)，IX(state,available_at,id) |
| R delivery_receipts | delivery→deliveries, consumer_ref, operation_key, lease_token:L, receipt_id:U, digest, outcome, acknowledged_at:T | UQ(operation_key)，IX(delivery) |

Receiver 驗證後持久化才回應。event_id 保存供應商通知識別碼或轉接器穩定鍵，與 deliveries.id 區分。每次領取遞增 lease_token 並回傳到期時間。確認時查驗租約持有人、租約版次及期限，receipt_id 是 Collie 收件收據的外部參照。相同操作已成功時經重新驗權回傳原收據，其他舊租約不得確認。內網取得租約，在 Collie 提交事件及工作後依當次租約確認。確認遺失可重領，事件重送不重派，同鍵異內容拒收並記錄摘要。逾期未確認的事件先告警及對帳，禁止直接當作已送達。Receiver 不持有 Git 或 AI 權限。

## RLS 與建庫順序

1. 各庫獨立連線，管理角色建立空庫及遷移、應用角色。應用角色不擁有表、不得建表、不得繞過 RLS。只開放必要資料操作與 Flyway 歷史查驗。無管理歷史的非空庫立即停機保留。
2. 專屬 Flyway 只載入該服務的 V1。先建共同主體與範圍，再建業務表，依同一版本內的第二階段補齊外鍵、索引、檢查、政策及最小權限。正式環境不載入 fixture。每庫單獨提交，某庫失敗不清除其餘庫。
3. Collie O/W 表啟用並強制 RLS，讀取與寫入分別使用 USING 和 WITH CHECK。登入、Webhook、Worker 先由受限查找取得已驗證的組織和工作區，禁止直接採信 payload。交易開始以交易區域設定身分與範圍，缺值拒絕。排程器只取獲准範圍清單，逐範圍領件，不授予全表讀取。跨角色操作另查成員、來源可見性與即時授權。
4. 以全新隔離安裝產出各庫 Flyway 校驗與結構指紋，涵蓋表、欄位、索引、約束、RLS 及實際權限。應用比對唯一成功 SQL 版本 1、校驗、指紋與角色後才允許讀寫和領件。失敗時停止服務操作並保留現場，禁止自動 clean、repair 或 baseline。
5. 複驗空庫、同版重啟、錯版、缺列、錯權、關閉政策、交錯租戶共用連線與過期租約拒絕。從備份還原至隔離環境時先禁外送，驗庫、查物件與密鑰版本，再核對未完成操作及對外收據。確認無重複寫入後才恢復派工。
