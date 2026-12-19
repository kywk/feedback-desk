# 系統領域模型與資料關聯

以下以業務關聯分圖閱讀。實體代碼對應[資料字典](database.md)，共同的範圍外鍵及純技術索引省略。Airedale 與 Collie 各自持有組織、帳號及工作區，跨服務使用連線與穩定識別碼，圖中的資料表關聯只存在各自資料庫。

## 兩個產品各自的身分範圍

```mermaid
erDiagram
    users ||--o{ identities : verifies
    users ||--o{ credentials : authenticates
    users ||--o{ organization_members : joins
    organizations ||--o{ organization_members : includes
    organizations ||--o{ workspaces : owns
    organizations ||--o{ secrets : controls
    organizations ||--o{ retention_defaults : sets
    organizations ||--o{ audit_logs : records
    organization_members ||--o{ workspace_members : participates
    workspaces ||--o{ workspace_members : includes
    workspace_members ||--o{ member_roles : assumes
    workspace_members ||--o{ api_tokens : issues
    workspaces ||--o{ retention_rules : overrides
    workspaces ||--o{ objects : protects
```

平台救援與初始化獨立寫 system_audit。使用者可在不同工作區擁有不同角色。管理權不直接授予閱讀客戶內容的權限。

## Airedale 原單與對話

```mermaid
erDiagram
    workspaces ||--o{ reports : owns
    workspaces ||--o{ rate_limits : limits
    workspace_members o|--o{ reports : submits
    reports ||--o{ messages : contains
    reports ||--o{ message_drafts : prepares
    reports ||--o{ attachments : includes
    messages o|--o{ attachments : includes
    message_drafts o|--o{ attachments : includes
    objects ||--o| uploads : stages
    objects ||--o| attachments : stores
    reports ||--o{ read_positions : tracks
    reports ||--o{ handoff_notes : annotates
    reports ||--o{ report_events : emits
    messages o|--o{ report_events : identifies
    reports ||--o{ report_acceptances : receives
    operation_receipts ||--o| report_acceptances : confirms
    reports ||--o{ report_holds : preserves
```

留言事件以同單留言 ID 及來源異動時間辨識補件，收回時只傳必要的刪除標記。每次報案人驗收獨立留存並綁定操作收據。附件只歸屬原單、留言或草稿其中一種情境。可查看原單不代表可查看草稿。收回留言後，其附件同步失去對外可見性。

## Collie 組織連線與工作區

```mermaid
erDiagram
    organizations ||--o{ workspace_templates : defines
    organizations ||--o{ connections : manages
    connections ||--o{ connection_grants : permits
    workspaces ||--o{ connection_grants : binds
    connection_grants o|--o| source_bindings : enables
    source_bindings ||--o{ source_cursors : tracks
    connection_grants o|--o{ repositories : provides
    repositories ||--o{ repository_rules : restricts
    repositories ||--o{ repository_links : depends
    connection_grants o|--o{ environments : verifies
    workspace_members o|--o{ external_accounts : maps
    workspaces ||--o{ policies : versions
    workspaces ||--o{ instructions : versions
```

組織連線可共用端點，工作區綁定分別授權。內建來源不需要遠端連線。本機或 Agent 管理的程式庫不必擁有遠端 Git 連線。

## Collie 接單、分析與案例

```mermaid
erDiagram
    source_bindings ||--o{ tickets : receives
    source_bindings ||--o{ ticket_events : records
    tickets ||--|{ ticket_versions : snapshots
    tickets ||--o{ ticket_comments : stores
    tickets ||--o{ ticket_holds : preserves
    tickets ||--o{ ticket_attachments : references
    ticket_versions ||--o{ workflow_runs : starts
    workflow_runs ||--o{ workflow_events : records
    workflow_runs ||--o{ analyses : produces
    analyses ||--o{ assessments : scores
    assessments ||--o{ assessment_evidence : cites
    evidence ||--o{ assessment_evidence : supports
    tickets ||--o{ evidence : restricts
    tickets ||--o{ case_links : links
    cases ||--|{ case_links : groups
```

來源狀態、處理階段和人工控制可同時變動。有效輸入先固定成版本，再啟動新輪次。問題案例可共用根因，各單仍須獨立查驗授權與驗收。

## Collie 派工與外部操作

```mermaid
erDiagram
    connection_grants ||--o{ ai_providers : permits
    ai_providers ||--o{ agent_definitions : serves
    agent_definitions ||--o{ agent_instances : runs
    agent_instances ||--o{ pairing_codes : pairs
    agent_definitions ||--o{ role_routes : selects
    workflow_runs o|--o{ work_items : schedules
    work_items ||--o{ agent_tasks : dispatches
    agent_tasks ||--o{ agent_attempts : executes
    agent_definitions ||--o{ agent_attempts : handles
    agent_instances o|--o{ agent_attempts : claims
    operation_receipts o|--o{ agent_attempts : confirms
    workspaces ||--o{ outbox_events : publishes
    workspaces ||--o{ operation_receipts : reconciles
```

排程及同步工作可先於工單存在。一次 AI 任務可有多個有紀錄的執行嘗試，未確認外部操作結果時先對帳。網路重送不消耗修復嘗試次數。

## Collie 修復、交付與驗收

```mermaid
erDiagram
    workflow_runs ||--o{ repair_plans : proposes
    cases o|--o{ repair_plans : shares
    repair_plans ||--|{ repair_targets : scopes
    repositories ||--o{ repair_targets : targets
    repair_targets ||--o{ repair_approvals : authorizes
    repair_targets ||--o| repair_tasks : implements
    repair_tasks ||--o{ repair_attempts : develops
    repair_tasks ||--o{ reviews : checks
    repair_tasks ||--o{ deployments : releases
    environments ||--o{ deployments : hosts
    deployments ||--o{ verifications : tests
    workflow_runs ||--o{ acceptances : concludes
```

每份核准限指定方案、程式庫、工單版本及政策。審查限實際差異。部署、重測與報案人驗收為三種不同證據，詳見[完整流程](../workflows/ticket-lifecycle.md)。

## DMZ Receiver

```mermaid
erDiagram
    routes ||--o{ deliveries : accepts
    deliveries ||--o{ delivery_receipts : acknowledges
```

路由只保存跨服務連線參照與驗證所需資訊。Receiver 接受事件後由 Collie 主動取件。確認取件不代表已完成分析或修復。
