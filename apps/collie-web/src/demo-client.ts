import { AccessError } from './api.ts'
import type { Client, Detail, Input, Report, Schema } from './api.ts'
import type { Analysis, Policy, Registry, Repository } from './agent-api.ts'
import type { Change, Resolution } from './resolution-api.ts'

const unavailable = async (): Promise<never> => { throw new AccessError(503) }
const ORG_ID = '01950a00-0000-7000-8000-000000000001'
const WS_ID = '01950a00-0000-7000-8000-000000000010'
const WS_OPS_ID = '01950a00-0000-7000-8000-000000000011'
const USER_ID = '01950a00-0000-7000-8000-000000000099'

const SRC_BUILTIN = '01950a00-0000-7000-8000-000000000100'
const SRC_AIREDALE = '01950a00-0000-7000-8000-000000000101'
const SRC_JIRA = '01950a00-0000-7000-8000-000000000102'
const SRC_GITLAB = '01950a00-0000-7000-8000-000000000103'

const T1 = '01950a00-0000-7000-8000-000000001001'
const T2 = '01950a00-0000-7000-8000-000000001002'
const T3 = '01950a00-0000-7000-8000-000000001003'
const T4 = '01950a00-0000-7000-8000-000000001004'
const T5 = '01950a00-0000-7000-8000-000000001005'

const PLAN_1 = '01950a00-0000-7000-8000-000000002001'
const PLAN_2 = '01950a00-0000-7000-8000-000000002002'
const ENV_STG = '01950a00-0000-7000-8000-000000003001'
const CASE_1 = '01950a00-0000-7000-8000-000000004001'
const TASK_1 = '01950a00-0000-7000-8000-000000005001'
const OP_1 = '01950a00-0000-7000-8000-000000006001'
const OP_2 = '01950a00-0000-7000-8000-000000006002'
const DIGEST_A = 'sha256:a1b2c3d4e5f60718293a4b5c6d7e8f9011223344556677889900aabbccddeeff'
const DIGEST_B = 'sha256:ffeeddccbbaa0099887766554433221109f8e7d6c5b4a39281706f5e4d3c2b1a'

export const demoPrincipal: Schema['Principal'] = {
  userId: USER_ID,
  displayName: '林致遠（預覽示範）',
  kind: 'human',
  platformAdmin: true,
}

export const demoOrganizations: Schema['Organization'][] = [
  { organizationId: ORG_ID, name: '星橋雲端營運部', slug: 'starbridge-ops', state: 'active' },
]

export const demoWorkspaces: Schema['Workspace'][] = [
  {
    workspaceId: WS_ID,
    organizationId: ORG_ID,
    name: '核心支付與閘道維運',
    slug: 'core-payments',
    state: 'active',
    roles: ['workspace_admin', 'developer', 'reviewer', 'reporter'],
    missing: [],
  },
  {
    workspaceId: WS_OPS_ID,
    organizationId: ORG_ID,
    name: '客戶入口與報案中心',
    slug: 'customer-portal',
    state: 'active',
    roles: ['workspace_admin', 'developer', 'reviewer', 'reporter'],
    missing: [],
  },
]

export function createDemoClient(): Client {
  let opSeq = 10
  const nextOp = () => `01950a00-0000-7000-8000-00000000${String(++opSeq).padStart(4, '0')}`
  const now = (minsAgo: number) => new Date(Date.now() - minsAgo * 60_000).toISOString()

  const sources: Schema['SourceSummary'][] = [
    { connectionId: SRC_AIREDALE, name: 'Airedale 客戶報案站', kind: 'airedale', health: 'ready' },
    { connectionId: SRC_JIRA, name: 'Jira Cloud · PAY 專案', kind: 'jira', health: 'ready' },
    { connectionId: SRC_GITLAB, name: 'GitLab.com · gateway-core', kind: 'gitlab', health: 'degraded' },
    { connectionId: SRC_BUILTIN, name: 'Collie 內建報案', kind: 'builtin', health: 'ready' },
  ]

  const details = new Map<string, { item: Detail, tag: string }>([
    [T1, {
      tag: '"v4"',
      item: {
        ticketId: T1,
        displayKey: 'COL-408',
        summary: '結帳 Webhook 重送時觸發重複扣款鎖定逾時，影響高併發商戶',
        description: '商戶端回報當金流通知因網路抖動在 3 秒內重送兩次時，Collie 同步之交易對帳作業出現行級鎖定逾時（SQLSTATE 55P03）。\n\n重現條件：\n1. 使用相同 Idempotency-Key 併發送出兩筆 callback\n2. 連線池使用率超過 75%\n3. 第二筆請求等待 5s 後回傳 500 而非冪等重播結果。',
        sourceKind: 'airedale',
        connectionId: SRC_AIREDALE,
        externalId: 'ARD-2026-1192',
        sourceState: 'open',
        status: 'in_progress',
        control: 'active',
        progress: '待人工核准修復方案（RD 風險 6/10）',
        reporterRef: 'merchant-support@starbridge.example',
        assigneeId: USER_ID,
        version: '4',
        sourceRevision: 'src-rev-98a1',
        inputRevision: 'inp-rev-44c2',
        updatedAt: now(12),
        allowedActions: ['approve', 'reject', 'takeover', 'pause', 'assign', 'cancel', 'reconcile'],
      },
    }],
    [T2, {
      tag: '"v7"',
      item: {
        ticketId: T2,
        displayKey: 'COL-405',
        summary: 'GitLab OAuth 憑證輪替後 webhook 簽章驗證偶發 401',
        description: '在 GitLab Self-Managed 執行密鑰輪替後的 10 分鐘緩衝期內，DMZ Receiver 轉發至 Collie Native 的事件約有 8% 回傳 401 Unauthorized。\n\n預期行為：輪替窗口內應同時接受新舊簽章並在審計日誌標記舊金鑰使用次數。',
        sourceKind: 'gitlab',
        connectionId: SRC_GITLAB,
        externalId: 'gateway-core#814',
        sourceState: 'opened',
        status: 'open',
        control: 'active',
        progress: 'AI 正在進行 RD 根因分析與測試範圍盤點',
        reporterRef: 'gitlab:sec-bot',
        version: '7',
        sourceRevision: 'src-rev-71d0',
        inputRevision: 'inp-rev-31b9',
        updatedAt: now(28),
        allowedActions: ['analyze', 'takeover', 'pause', 'assign', 'reconcile'],
      },
    }],
    [T3, {
      tag: '"v3"',
      item: {
        ticketId: T3,
        displayKey: 'COL-402',
        summary: 'Jira 企業帳單匯出 CSV 欄位含逗號時未正確跳脫',
        description: '財務部門反映從 Jira 轉入的帳單匯出需求中，若商戶名稱包含半形逗號或換行符號，產出的 UTF-8 CSV 欄位會錯位。\n\n已由工程師人工接手確認法遵格式規範，避免 AI 擅自變更會計系統欄位順序。',
        sourceKind: 'jira',
        connectionId: SRC_JIRA,
        externalId: 'PAY-1934',
        sourceState: 'In Progress',
        status: 'in_progress',
        control: 'manual_takeover',
        progress: '已由人工接手處理（封鎖 AI 舊工作寫入）',
        reporterRef: 'jira:fin-ops-lead',
        assigneeId: USER_ID,
        version: '3',
        sourceRevision: 'src-rev-52e4',
        inputRevision: 'inp-rev-18f1',
        updatedAt: now(65),
        allowedActions: ['return_ai', 'assign', 'reconcile'],
      },
    }],
    [T4, {
      tag: '"v2"',
      item: {
        ticketId: T4,
        displayKey: 'COL-399',
        summary: '內建報案附件上傳超過 12MB 時前端進度條停在 99%',
        description: '使用行動網路透過內建報案表單附加螢幕錄影檔時，若超過單檔門檻或逾時，畫面未即時提示縮小檔案，而是停留在處理中狀態。',
        sourceKind: 'builtin',
        connectionId: SRC_BUILTIN,
        sourceState: 'waiting',
        status: 'waiting',
        control: 'paused',
        progress: 'PM 代理已發送第 1 輪公開追問，等待報案人補件',
        reporterRef: USER_ID,
        version: '2',
        sourceRevision: 'src-rev-12a0',
        inputRevision: 'inp-rev-09d4',
        updatedAt: now(140),
        allowedActions: ['analyze', 'takeover', 'close', 'cancel'],
      },
    }],
    [T5, {
      tag: '"v9"',
      item: {
        ticketId: T5,
        displayKey: 'COL-391',
        summary: 'API Rate Limiter 誤將內部健康檢查 IP 列入 429 節流',
        description: 'Prometheus 與 Load Balancer 的 /readyz 探針在尖峰時段偶爾收到 429 Too Many Requests，導致節點誤判離線。AI 已完成隔離修復並通過 Whippet 實測，等待報案人最終驗收。',
        sourceKind: 'builtin',
        connectionId: SRC_BUILTIN,
        sourceState: 'resolved',
        status: 'resolved',
        control: 'active',
        progress: '部署驗證通過，已發送公開驗收邀請',
        reporterRef: USER_ID,
        assigneeId: USER_ID,
        version: '9',
        sourceRevision: 'src-rev-88c3',
        inputRevision: 'inp-rev-77e0',
        updatedAt: now(260),
        allowedActions: ['close', 'reopen'],
      },
    }],
  ])

  const messagesByTicket = new Map<string, Schema['TicketMessage'][]>([
    [T1, [
      {
        commentId: 'msg-101',
        ticketId: T1,
        visibility: 'public',
        authorRef: 'merchant-support@starbridge.example',
        occurredAt: now(95),
        body: '已附上 2026-12-21 18:40 尖峰時段的 3 筆重複通知 Trace ID，請協助確認是否與資料庫行鎖有關。',
      } as unknown as Schema['TicketMessage'],
      {
        commentId: 'msg-102',
        ticketId: T1,
        visibility: 'internal',
        authorRef: 'agent:pm-triage-v3',
        occurredAt: now(62),
        body: '【PM 自動分診】判定為 P1 併發冪等缺陷（非單純設定問題），已附掛 3 筆 Trace 證據並交由 RD 代理評估修復方案。',
      } as unknown as Schema['TicketMessage'],
      {
        commentId: 'msg-103',
        ticketId: T1,
        visibility: 'internal',
        authorRef: 'agent:rd-architect-v2',
        occurredAt: now(18),
        body: '【RD 方案摘要】建議在 webhook_receipts 寫入路徑改採 INSERT ... ON CONFLICT DO NOTHING 搭配顧問鎖降級。因涉及核心金流資料表，風險評估 6/10，已送交人工審查員核准後始得啟動隔離修復 Runner。',
      } as unknown as Schema['TicketMessage'],
    ]],
    [T2, [
      {
        commentId: 'msg-201',
        ticketId: T2,
        visibility: 'internal',
        authorRef: 'agent:pm-triage-v3',
        occurredAt: now(30),
        body: '已關聯 GitLab gateway-core#814，正在讀取 dmz-receiver 與 collie-native 簽章驗證模組。',
      } as unknown as Schema['TicketMessage'],
    ]],
    [T3, [
      {
        commentId: 'msg-301',
        ticketId: T3,
        visibility: 'internal',
        authorRef: '林致遠',
        occurredAt: now(66),
        body: '本案牽涉年度稽核 CSV 報表欄位定義，已手動接手並暫停 AI 自動修改。',
      } as unknown as Schema['TicketMessage'],
    ]],
    [T4, [
      {
        commentId: 'msg-401',
        ticketId: T4,
        visibility: 'public',
        authorRef: 'agent:pm-triage-v3',
        occurredAt: now(145),
        body: '您好，為加速定位問題，請協助補充：\n1. 發生時的瀏覽器版本與作業系統\n2. 上傳影片的實際副檔名與大小（MB）',
      } as unknown as Schema['TicketMessage'],
    ]],
    [T5, [
      {
        commentId: 'msg-501',
        ticketId: T5,
        visibility: 'public',
        authorRef: 'Collie 修復交付',
        occurredAt: now(265),
        body: '已發布 v1.4.2 修正，將 /readyz 與 /healthz 探針路徑自限流計數排除並通過預發環境驗證，請協助驗收。',
      } as unknown as Schema['TicketMessage'],
    ]],
  ])

  const analyses = new Map<string, Analysis>([
    [T1, {
      ticketId: T1,
      inputRevision: 'inp-rev-44c2',
      sourceRevision: 'src-rev-98a1',
      policyRevision: '12',
      mode: 'controlled_repair',
      capabilities: ['text', 'read', 'search', 'test', 'modify', 'mr'],
      gaps: [],
      deliveredRounds: 1,
      pm: {
        classification: '併發控制 / 冪等性缺陷',
        summary: '確認屬於金流 Callback 併發重送時的資料庫行鎖競爭，已具備完整 Trace ID 與重現步驟，無需再向商戶追問。',
        nextAction: '轉交 RD 產出隔離修復方案並送人工審查',
        questions: [],
        evidenceRefs: ['trace:9f21a8', 'log:pg-lock-55P03', 'ticket:ARD-2026-1192'],
        delivery: { state: 'delivered', operationId: OP_1, receiptRef: 'rcpt-pm-408' },
      },
      rd: {
        summary: '現有交易接收器先執行 SELECT FOR UPDATE 再檢查 idempotency_key，導致高併發重送時鎖定等待逾時。改用唯一索引衝突回讀即可消除阻塞。',
        decision: 'require_human_approval',
        risk: 'medium_high',
        total: 8,
        independentReview: true,
        repositories: ['starbridge/payment-gateway'],
        gaps: ['需審查員確認資料庫連線池逾時參數是否一併微調'],
        proposedChanges: [
          'services/webhook/idempotency.go：改採 INSERT ... ON CONFLICT DO NOTHING 並回讀既有收據',
          'services/webhook/idempotency_test.go：新增 32 併發重送整合測試',
        ],
        verificationPlan: ['執行 go test -race ./services/webhook/...', '於 Staging 跑 Whippet 50 RPS 重送壓測'],
        acceptanceCriteria: ['相同 Idempotency-Key 併發重送 100% 回傳一致 200/202 收據', '無 SQLSTATE 55P03 逾時錯誤'],
        assessment: {
          cause_or_requirement: { score: 2, reason: '已從 PostgreSQL 鎖等待日誌精準定位根因', evidence_refs: ['log:pg-lock-55P03'] },
          implementation: { score: 2, reason: '修改集中於單一冪等處理函式，向下相容', evidence_refs: ['services/webhook/idempotency.go'] },
          impact: { score: 1, reason: '觸及核心金流回呼路徑，需獨立人工審查', evidence_refs: ['repo:payment-gateway'] },
          scope_and_checks: { score: 2, reason: '允許修改路徑已嚴格限制於 services/webhook/', evidence_refs: ['rule:v5'] },
          verification: { score: 1, reason: '可於預發環境重現，但正式尖峰併發仍需觀察', evidence_refs: ['env:staging'] },
        },
      },
      plan: {
        planId: PLAN_1,
        planRevision: '2',
        digest: DIGEST_A,
        scope: '修正金流 Webhook 併發冪等寫入鎖競爭，不變更對外 API 結構',
        strategy: '於隔離 Repair Runner 建立分支、套用最小修補、跑競態測試並建立 Draft MR 待合併',
        verification: 'go test -race + Whippet 併發重送回歸套件',
        acceptance: '商戶重複通知零 500 錯誤且對帳收據一致',
        targets: [
          {
            repositoryId: 'starbridge/payment-gateway',
            allowedPaths: ['services/webhook/idempotency.go', 'services/webhook/idempotency_test.go'],
            ruleVersion: 5,
            baseCommit: '9175849c2a1e',
            deployOrder: 1,
          },
        ],
      },
      history: [
        {
          review: {
            action: 'reject',
            planRevision: '1',
            policyRevision: '11',
            reason: '第 1 版方案直接修改全域連線池上限，影響範圍過大，請改以單點冪等寫入修正。',
          },
          inputRevision: 'inp-rev-44c0',
          decidedAt: now(50),
          effective: false,
          reviewerId: '林致遠',
        },
      ],
    }],
    [T2, {
      ticketId: T2,
      inputRevision: 'inp-rev-31b9',
      sourceRevision: 'src-rev-71d0',
      policyRevision: '12',
      mode: 'collaborative',
      capabilities: ['text', 'read', 'search'],
      gaps: ['尚缺 GitLab Receiver 端舊密鑰快取 TTL 指標'],
      deliveredRounds: 0,
      pm: {
        classification: '驗證與金鑰輪替異常',
        summary: 'GitLab 簽章驗證於密鑰輪替緩衝期出現 401，初步研判為多節點快取失效不一致。',
        nextAction: '等待 RD 完成多節點快取路徑分析',
        questions: ['是否僅特定 DMZ Receiver 實例回傳 401？'],
        evidenceRefs: ['gitlab:gateway-core#814'],
      },
      history: [],
    }],
  ])

  const resolutions = new Map<string, Resolution>([
    [T1, {
      ticketId: T1,
      cases: [{ caseId: CASE_1, ticketIds: [T1, T2] }],
      checks: [{ planId: PLAN_1, environmentId: ENV_STG, state: 'deployed', deploymentDigest: DIGEST_A }],
    }],
    [T5, {
      ticketId: T5,
      cases: [],
      checks: [{
        planId: PLAN_2,
        environmentId: ENV_STG,
        state: 'passed',
        deploymentDigest: DIGEST_B,
        evidenceDigest: DIGEST_A,
      }],
    }],
  ])

  const eventsByTicket = new Map<string, Schema['TicketEvent'][]>([
    [T1, [
      {
        eventId: 'evt-901',
        connectionId: SRC_AIREDALE,
        kind: 'plan_proposed',
        sourceRevision: 'src-rev-98a1',
        inputRevision: 'inp-rev-44c2',
        version: '4',
        occurredAt: now(18),
        actorRef: 'agent:rd-architect-v2',
        operationId: OP_1,
        control: 'active',
        progress: '方案 v2 已產出，等待人工審查',
      } as unknown as Schema['TicketEvent'],
      {
        eventId: 'evt-900',
        connectionId: SRC_AIREDALE,
        kind: 'ticket_ingested',
        sourceRevision: 'src-rev-98a1',
        inputRevision: 'inp-rev-44c0',
        version: '1',
        occurredAt: now(95),
        actorRef: 'source:airedale',
        operationId: OP_2,
        control: 'active',
        progress: '已自 Airedale 收件並建立工單',
      } as unknown as Schema['TicketEvent'],
    ]],
  ])

  const jobsByTicket = new Map<string, Schema['TicketJob'][]>([
    [T1, [
      {
        jobId: 'job-301',
        ticketId: T1,
        stage: 'rd_analysis',
        state: 'completed',
        priority: 10,
        attempts: 1,
        taskId: TASK_1,
        availableAt: now(45),
        updatedAt: now(18),
      } as unknown as Schema['TicketJob'],
    ]],
  ])

  const receiptsByTicket = new Map<string, Schema['OperationReceipt'][]>([
    [T1, [
      {
        operationId: OP_1,
        ticketId: T1,
        resourceId: T1,
        actorRef: 'agent:rd-architect-v2',
        action: 'propose_plan',
        state: 'recorded',
        updatedAt: now(18),
        externalRef: 'ARD-2026-1192',
      },
    ]],
  ])

  const registry: Registry = {
    providers: [
      { id: '01950a00-0000-7000-8000-000000007001', grantId: '01950a00-0000-7000-8000-000000008001', protocol: 'responses', kind: 'managed', enabled: true },
      { id: '01950a00-0000-7000-8000-000000007002', grantId: '01950a00-0000-7000-8000-000000008002', protocol: 'a2a_1.0', kind: 'external', enabled: true },
    ],
    definitions: [
      { id: '01950a00-0000-7000-8000-000000007101', role: 'pm', providerId: '01950a00-0000-7000-8000-000000007001', instructionRevision: 3, capabilities: ['text', 'structured', 'search'] },
      { id: '01950a00-0000-7000-8000-000000007102', role: 'rd', providerId: '01950a00-0000-7000-8000-000000007002', instructionRevision: 5, capabilities: ['text', 'read', 'search', 'test', 'modify', 'mr'] },
    ],
    instances: [
      { id: '01950a00-0000-7000-8000-000000007201', definitionId: '01950a00-0000-7000-8000-000000007102', instanceName: 'corgi-runner-arm64-01', concurrency: 2, state: 'online', version: 4, lastSeenAt: now(1) },
    ],
  }

  let policyRevision = '12'
  let policy: Policy = {
    enabled: true,
    mode: 'controlled_repair',
    maxRounds: 2,
    questionsPerRound: 3,
    autoScore: 8,
    maxRisk: 3,
    maxAttempts: 2,
    minutes: 30,
    maxParallel: 3,
    tokenBudget: 120000,
    costLimit: '15.00',
    routes: [
      { role: 'pm', priority: 1, definitionId: '01950a00-0000-7000-8000-000000007101', enabled: true },
      { role: 'rd', priority: 1, definitionId: '01950a00-0000-7000-8000-000000007102', enabled: true },
    ],
  }

  const repositories: Repository[] = [
    {
      repositoryId: '01950a00-0000-7000-8000-000000009001',
      ruleVersion: 5,
      config: {
        name: 'starbridge/payment-gateway',
        mode: 'remote',
        locator: 'https://gitlab.example/starbridge/payment-gateway.git',
        grantId: '01950a00-0000-7000-8000-000000008003',
        baseBranch: 'main',
        purpose: '核心金流回呼、冪等收據與交易閘道服務',
        stack: ['Go 1.27', 'PostgreSQL 16'],
        dependencies: ['collie-vault', 'redis-cluster'],
        rules: [
          { action: 'modify', effect: 'allow', pathPattern: 'services/webhook/**', riskFloor: 5, sources: ['airedale', 'gitlab'], modules: ['webhook'], keywords: ['idempotency', 'lock'] },
        ],
      },
    },
  ]

  const bindings: Schema['Source'][] = [
    {
      connectionId: SRC_AIREDALE,
      connectionRef: 'conn-airedale-prod',
      kind: 'airedale',
      grantId: 'grant-airedale',
      projectRef: 'starbridge-payments',
      mode: 'hybrid',
      intervalSeconds: 30,
      enabled: true,
      health: 'ready',
      lastSyncAt: now(2),
      filters: { statuses: ['open', 'in_progress'] },
      trigger: { kind: 'automatic' },
      permissions: { level: 'comment' },
      capabilities: { level: 'comment' },
    } as unknown as Schema['Source'],
    {
      connectionId: SRC_JIRA,
      connectionRef: 'conn-jira-cloud',
      kind: 'jira',
      grantId: 'grant-jira',
      projectRef: 'PAY',
      mode: 'hybrid',
      intervalSeconds: 60,
      enabled: true,
      health: 'ready',
      lastSyncAt: now(5),
      filters: { labels: ['collie-triage'], priorities: ['Highest', 'High'] },
      native: { deployment: 'jira_cloud', ingress: 'receiver', verifySecretRef: 'sec-jira-2026' },
      webhookUrl: 'https://receiver.dmz.example/webhooks/jira/01950a00-0102',
      trigger: { kind: 'label', value: 'collie-triage' },
      permissions: { level: 'comment' },
      capabilities: { level: 'update', fields: ['labels', 'priority'] },
    } as unknown as Schema['Source'],
    {
      connectionId: SRC_GITLAB,
      connectionRef: 'conn-gitlab-core',
      kind: 'gitlab',
      grantId: 'grant-gitlab',
      projectRef: 'starbridge/gateway-core',
      mode: 'webhook',
      enabled: true,
      health: 'degraded',
      lastSyncAt: now(19),
      filters: { labels: ['bug', 'security'] },
      native: { deployment: 'gitlab_com', ingress: 'direct', verifySecretRef: 'sec-gl-2026' },
      webhookUrl: 'https://collie.internal.example/webhooks/gitlab/01950a00-0103',
      trigger: { kind: 'command', value: '/collie analyze' },
      permissions: { level: 'update', fields: ['labels'] },
      capabilities: { level: 'update', fields: ['labels'] },
    } as unknown as Schema['Source'],
  ]

  const summaryOf = (d: Detail): Schema['TicketSummary'] => ({
    ticketId: d.ticketId,
    displayKey: d.displayKey,
    summary: d.summary,
    status: d.status!,
    sourceKind: d.sourceKind!,
    connectionId: d.connectionId,
    updatedAt: d.updatedAt!,
    control: d.control,
    progress: d.progress,
  } as Schema['TicketSummary'])

  const client: Client = {
    userId: USER_ID,
    retentionToken: () => 'demo-preview-token',
    logout: async () => {},
    me: async () => demoPrincipal,
    organizations: async () => demoOrganizations,
    isAdmin: async () => true,
    templates: async () => [{ templateId: 'tpl-default', name: '標準金流嚴格審查範本', version: 2, defaults: {} } as unknown as Schema['Template']],
    create: async (_org, input) => {
      const created: Schema['Workspace'] = {
        workspaceId: nextOp(),
        organizationId: ORG_ID,
        name: input.name,
        slug: input.slug,
        state: 'active',
        roles: ['workspace_admin', 'developer', 'reviewer'],
        missing: ['sources', 'agents'],
      }
      demoWorkspaces.push(created)
      return created
    },
    serviceNames: async () => [], storeCredential: unavailable,
    secrets: async () => [], connect: unavailable, probe: unavailable,
    connections: async () => [
      { connectionId: SRC_JIRA, name: 'Jira Cloud · PAY', kind: 'jira' },
      { connectionId: SRC_GITLAB, name: 'GitLab.com · Starbridge', kind: 'gitlab' },
    ],
    rotateConnection: async () => true,
    workspaces: async () => demoWorkspaces,
    workspace: async (_org, id) => demoWorkspaces.find(w => w.workspaceId === id) ?? demoWorkspaces[0],
    grants: async () => [
      {
        grantId: 'grant-jira',
        workspaceId: WS_ID,
        connectionId: SRC_JIRA,
        resourceRef: 'PAY',
        mode: 'hybrid',
        actions: ['read', 'webhook', 'comment'],
      } as Schema['Grant'],
    ],
    grant: async (_id, input) => ({
      grantId: nextOp(),
      workspaceId: WS_ID,
      ...input,
    } as Schema['Grant']),
    revokeGrant: async () => true,
    workbench: async id => ({
      workspaceId: id,
      capabilities: ['report', 'comment', 'assign', 'takeover', 'analyze', 'manage_sources'],
      missing: id === WS_OPS_ID ? ['ai'] : [],
      aiConfigured: id !== WS_OPS_ID,
    }),
    sources: async () => sources,
    bindings: async () => bindings,
    binding: async (_id, bid) => ({
      item: (bindings.find(b => b.connectionId === bid) ?? bindings[0]) as Exclude<Schema['Source'], { kind: 'builtin' }>,
      tag: '"src-v1"',
    }),
    createSource: async () => ({} as Exclude<Schema['Source'], { kind: 'builtin' }>),
    changeSource: async () => {},
    tickets: async (_id, query = {}) => {
      let items = Array.from(details.values()).map(d => summaryOf(d.item))
      if (query.connectionId) items = items.filter(t => t.connectionId === query.connectionId)
      if (query.status) items = items.filter(t => t.status === query.status)
      if (query.keyword) {
        const kw = query.keyword.toLowerCase()
        items = items.filter(t =>
          t.summary.toLowerCase().includes(kw) ||
          t.displayKey.toLowerCase().includes(kw),
        )
      }
      return { items, nextCursor: null }
    },
    report: async (_id, input: Report) => {
      const tid = nextOp()
      const displayKey = `COL-${409 + details.size}`
      details.set(tid, {
        tag: '"v1"',
        item: {
          ticketId: tid,
          displayKey,
          summary: input.summary,
          description: input.description,
          sourceKind: 'builtin',
          connectionId: SRC_BUILTIN,
          sourceState: 'new',
          status: 'new',
          control: 'active',
          progress: '已建立內建報案，待分診或啟動 AI 分析',
          reporterRef: USER_ID,
          version: '1',
          sourceRevision: 'src-rev-new',
          inputRevision: 'inp-rev-new',
          updatedAt: now(0),
          allowedActions: ['analyze', 'takeover', 'assign', 'close', 'cancel'],
        },
      })
      messagesByTicket.set(tid, [])
      return { operationId: nextOp(), resourceId: tid, state: 'accepted' as const }
    },
    detail: async (_id, tid) => {
      const found = details.get(tid)
      if (!found) throw new Error('Not found')
      return { item: { ...found.item }, tag: found.tag }
    },
    messages: async (_id, tid) => [...(messagesByTicket.get(tid) ?? [])],
    supplement: async (_id, tid, _tag, body) => {
      const list = messagesByTicket.get(tid) ?? []
      list.push({
        commentId: nextOp(),
        ticketId: tid,
        visibility: 'public',
        authorRef: demoPrincipal.displayName,
        occurredAt: now(0),
        body,
      } as unknown as Schema['TicketMessage'])
      messagesByTicket.set(tid, list)
      return { operationId: nextOp(), resourceId: tid, state: 'accepted' as const }
    },
    control: async (_id, tid, _tag, input: Input<'controlTicket'>) => {
      const entry = details.get(tid)
      if (entry) {
        const nextVersion = Number(entry.item.version ?? '1') + 1
        entry.tag = `"v${nextVersion}"`
        entry.item.version = String(nextVersion)
        entry.item.updatedAt = now(0)
        if (input.action === 'takeover') {
          entry.item.control = 'manual_takeover'
          entry.item.progress = '已由人工接手處理（舊 AI 寫入已封鎖）'
          entry.item.allowedActions = ['return_ai', 'assign', 'reconcile']
        } else if (input.action === 'return_ai') {
          entry.item.control = 'active'
          if (entry.item.status === 'new' || entry.item.status === 'open') entry.item.status = 'in_progress'
          entry.item.progress = '已交回 AI，重新核對來源與政策'
          entry.item.allowedActions = ['analyze', 'takeover', 'pause', 'assign']
        } else if (input.action === 'analyze') {
          entry.item.control = 'active'
          entry.item.status = 'in_progress'
          entry.item.progress = '已啟動 AI 深度分析與方案評估'
          entry.item.allowedActions = ['takeover', 'pause', 'assign', 'reconcile']
        } else if (input.action === 'pause') {
          entry.item.control = 'paused'
          entry.item.progress = '已暫停自動化流程'
        } else if (input.action === 'reopen') {
          entry.item.status = 'open'
          entry.item.control = 'active'
          entry.item.progress = '已重開工單並排入待分診'
          entry.item.allowedActions = ['analyze', 'takeover', 'pause', 'assign', 'close']
        } else if (input.action === 'reconcile') {
          entry.item.progress = '已送出來源對帳要求，待同步最新狀態'
        } else if (input.action === 'approve') {
          entry.item.progress = '人工已核准方案 v2，排程隔離修復 Runner'
          const a = analyses.get(tid)
          if (a) {
            a.history = [
              {
                review: { action: 'approve', planRevision: input.planRevision, policyRevision: input.policyRevision, reason: input.reason },
                inputRevision: a.inputRevision,
                decidedAt: now(0),
                effective: true,
                reviewerId: demoPrincipal.displayName,
              },
              ...a.history,
            ]
          }
        } else if (input.action === 'reject') {
          entry.item.progress = '方案已退回，等待重新分析'
          const a = analyses.get(tid)
          if (a) {
            a.history = [
              {
                review: { action: 'reject', planRevision: input.planRevision, policyRevision: input.policyRevision, reason: input.reason },
                inputRevision: a.inputRevision,
                decidedAt: now(0),
                effective: true,
                reviewerId: demoPrincipal.displayName,
              },
              ...a.history,
            ]
          }
        } else if (input.action === 'close') {
          entry.item.status = 'closed'
          entry.item.progress = '已結案'
        }
      }
      return { operationId: nextOp(), resourceId: tid, state: 'accepted' as const }
    },
    accept: async (_id, tid, _tag, input: Input<'acceptTicket'>) => {
      const entry = details.get(tid)
      if (entry) {
        entry.item.status = input.outcome === 'resolved' ? 'closed' : 'in_progress'
        entry.item.progress = input.outcome === 'resolved' ? '報案人驗收通過並結案' : '報案人回報尚未解決，重新開啟分析'
      }
      return { operationId: nextOp(), resourceId: tid, state: 'accepted' as const }
    },
    events: async (_id, tid) => eventsByTicket.get(tid) ?? [],
    jobs: async (_id, tid) => jobsByTicket.get(tid) ?? [],
    receipts: async (_id, tid) => receiptsByTicket.get(tid) ?? [],
    operation: async (_id, op) => ({
      operationId: op,
      ticketId: T1,
      resourceId: T1,
      actorRef: demoPrincipal.displayName,
      action: 'propose_plan',
      state: 'recorded',
      updatedAt: now(12),
    }),
    task: async (_id, taskId) => ({
      item: { taskId, role: 'rd', state: 'running', ticketId: T1 } as Awaited<ReturnType<Client['task']>>['item'],
      tag: '"task-v1"',
    }),
    cancel: async (_id, taskId) => ({ operationId: nextOp(), resourceId: taskId, state: 'accepted' as const }),
    resolution: async (_id, tid) => ({
      item: resolutions.get(tid) ?? { ticketId: tid, cases: [], checks: [] },
      tag: '"res-v1"',
    }),
    resolveTicket: async (_id, tid, _tag, change: Change) => {
      const res = resolutions.get(tid) ?? { ticketId: tid, cases: [], checks: [] }
      if (change.path === 'case-links' && change.body.action === 'create') {
        res.cases.push({ caseId: nextOp(), ticketIds: [tid] })
      }
      resolutions.set(tid, res)
      return { operationId: nextOp(), resourceId: tid, state: 'accepted' as const }
    },
    agents: () => ({
      events: async () => [], usage: async () => [], audit: async () => [], catalog: async () => [],
      service: unavailable, bind: unavailable, sync: unavailable, rules: unavailable,
      save: unavailable, activate: unavailable, trial: unavailable, choices: unavailable, choose: unavailable,
      registry: async () => registry,
      provider: async () => new Response(null, { status: 200 }),
      define: async () => new Response(null, { status: 200 }),
      pair: async () => ({ resourceId: nextOp(), code: 'DEMO-PAIR-CODE-ONLY' }),
      revoke: async () => {},
      policy: async () => ({ item: { policyRevision, policy }, tag: `"pol-${policyRevision}"` }),
      publish: async next => {
        policy = next
        policyRevision = String(Number(policyRevision) + 1)
        return new Response(null, { status: 200 })
      },
      repositories: async () => repositories,
      repository: async repoId => ({
        item: repositories.find(r => r.repositoryId === repoId) ?? repositories[0],
        tag: '"repo-v5"',
      }),
      create: async () => new Response(null, { status: 201 }),
      replace: async () => new Response(null, { status: 200 }),
      analysis: async ticket => analyses.get(ticket.ticketId) ?? {
        ticketId: ticket.ticketId,
        inputRevision: ticket.inputRevision ?? 'inp-1',
        sourceRevision: ticket.sourceRevision ?? 'src-1',
        policyRevision,
        mode: 'observe',
        capabilities: ['text', 'read'],
        gaps: ['尚無此工單的分析紀錄'],
        deliveredRounds: 0,
        history: [],
      },
    }),
  }

  return client
}
