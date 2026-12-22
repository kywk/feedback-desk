# R13-06 執行介面

- 05 維持 Executor、Assignment、Handle。以 Attempt 查 agent_attempts.message_id 同值及 dispatch_snapshot，依 Route.Source、Protocol 呼叫 routing.Resolve。只有 Route.Claim() 領件。送件、查回和取消皆固定原提供者及版本，查回不能重送。
- PM 用 triage、RD 用 analysis 或 repair、Reviewer 用 review、QA 用 verification。agent_rule_sets.active_version 搭配 enabled，條件與預算依 contracts/agents/R13.md。無集合時保留既有 role_routes 投影，不能用投影派外部 A2A。人工指定讀 operation_receipts 最新 recorded 的 agent.selection，target_ref 為工單 UUID，讀 result.Choice 的 Role、Phase、Policy、Definition、Input（ticket_versions.id）、Version（指定後工單 row_version）及完整 Provider 快照。依本次輸入和 checked_at 取最新指定，舊輸入不沿用，同輸入指定失效轉人工。
- A2A 的 agent_definitions.params 使用 scope_ref、card_digest，目錄 targets 使用 AgentTarget 欄位。僅 available、execution 可進正式流程。03 的 consultation 僅供人工確認，不得轉成 completed。02 的 scope_ref 為綁定子案。
- 05 的 authority.Check 依實際候選重驗端點、憑證、摘要白名單、外送與引用授權。允許備援需 Decision.Fallback。Authenticate 核對原始位元組、各自獨立的 Stop、Release 以及外部操作對帳，有寫入能力的失敗或取消須回 Receipt.Reconciled=true，所有工具收據都要完成對帳。缺證保留待查。用量為任務累計，零值預設未知，明確量測或估算由 Receipt 與 Event 的 TokenQuality、CostQuality 同步標明 measured 或 estimated。

## 整合注意事項

- 快照在 dispatch_snapshot.route，含 Pin 的 Rule、Version、Reason、Candidates、Level、Connection、Grant 及版本。非領件的生效版要求 secret_id，A2A 另要求 discover、invoke、read、cancel。資料層級 basic 不載入證據或知識。工單摘要沿用工作程序核准的 SHA-256 清單，須先去敏才可核准。deep 可載入核准引用，development 工具仍要逐庫重驗。
- 候選依類型及所有選定庫篩選，上一順位開啟 fallback 才檢查下一順位。人工指定不自動備援。已送件須 failed 且停止、回收、操作對帳均完成才能換提供者。原預算和新上限取小值，扣除先前累計。只有同一定義能在原提供者重試。
- 05 須支援多候選組態及 Decision.Fallback，單一組態只會採用明確核准的目標。analysisapi 的 TestFresh 需隨 05 的 registerAgentProvider 必填 kind 變更一併驗證。

## RD 選庫與撤權

- analysis 在各候選下執行 SelectRepositories 和 Evidence。authority.Check 與 RecordRD 透過同一份 context 取得選路提示，回呼須沿用傳入的 context。repository 不自行查角色順位，透過 agent.RepositoryRoute 重驗生效規則、實例與目錄，限制可選庫及工具。ReviewPaths 只重驗已完成嘗試的快照。
- agent_rules.conditions.capabilities 要涵蓋任務 Required。選庫仍須具備 read 和逐庫規則。核准的開發工具不會自動加入 Assignment。
- V1 的 invalidate_ai_on_rotation 會推進 connections.row_version。派工、在途驗權與目錄均核對連線及授權版本。失效後只允許受限查回和停止，不可拿舊收據重新送件。
