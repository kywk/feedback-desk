import { messages } from '../locale.ts'

export const phases = messages({
  claimed: '已領件，等待執行證據', running: '執行中', stopping: '等待停止與回收',
  sent_unknown: '送件結果未知，請核對收據', committed_unacked: '已記錄，等待確認原收據',
  released: '已停止並回收', not_sent: '未送件', completed: '已完成',
}, {
  claimed: 'Claimed, waiting for run evidence', running: 'Running', stopping: 'Waiting for stop and release',
  sent_unknown: 'Submission result unknown, check the receipt', committed_unacked: 'Recorded, waiting for receipt confirmation',
  released: 'Stopped and released', not_sent: 'Not submitted', completed: 'Completed',
})

export const actions = messages({
  registerAgentProvider: '登錄供應商', setAgentBinding: '設定代理綁定', syncAgentCatalog: '同步代理目錄',
  startAgentTrial: '開始試跑', defineAgent: '定義代理', issueAgentPairing: '核發配對',
  revokeAgentInstance: '撤銷執行個體', saveAgentRules: '儲存規則', activateAgentRules: '啟用規則',
  selectTicketAgent: '選擇工單代理', replaceBudget: '更新預算', replaceAnalysisPolicy: '更新分析政策',
  createReport: '建立報案', controlTicket: '變更控制權', acceptTicket: '驗收工單', postMessage: '新增訊息',
  updateTicket: '更新工單', cancelTask: '要求停止', reconcileOperation: '核對操作',
  task_claim: '領件', task_submit: '送交結果', task_tool_call: '呼叫工具',
  createSource: '新增來源', updateSource: '更新來源', deleteSource: '移除來源',
}, {
  registerAgentProvider: 'Register provider', setAgentBinding: 'Set agent binding', syncAgentCatalog: 'Sync agent catalog',
  startAgentTrial: 'Start trial', defineAgent: 'Define agent', issueAgentPairing: 'Issue pairing code',
  revokeAgentInstance: 'Revoke instance', saveAgentRules: 'Save rules', activateAgentRules: 'Activate rules',
  selectTicketAgent: 'Select ticket agent', replaceBudget: 'Update budget', replaceAnalysisPolicy: 'Update analysis policy',
  createReport: 'Create report', controlTicket: 'Change control', acceptTicket: 'Confirm ticket result', postMessage: 'Add message',
  updateTicket: 'Update ticket', cancelTask: 'Request stop', reconcileOperation: 'Check operation',
  task_claim: 'Claim task', task_submit: 'Submit result', task_tool_call: 'Call tool',
  createSource: 'Add source', updateSource: 'Update source', deleteSource: 'Remove source',
})

export const stages = messages({
  pm: '需求分析', rd: '工程開發', reviewer: '方案與差異審查', qa: '品質驗證', plan: '規劃', diff: '差異檢查',
  analysis: '分析', investigate: '調查', investigation: '調查', repair: '修復',
  test: '測試', verification: '驗證', review: '審查', delivery: '交付', triage: '分流',
}, {
  pm: 'Requirement analysis', rd: 'Development', reviewer: 'Plan and diff review', qa: 'Quality check', plan: 'Planning', diff: 'Diff check',
  analysis: 'Analysis', investigate: 'Investigation', investigation: 'Investigation', repair: 'Repair',
  test: 'Test', verification: 'Verification', review: 'Review', delivery: 'Delivery', triage: 'Triage',
})

export const outcomes = messages({
  recorded: '已記錄', failed: '失敗', denied: '已拒絕',
}, {
  recorded: 'Recorded', failed: 'Failed', denied: 'Denied',
})

export const units = messages({ tokens: 'Token', cost: '成本' }, { tokens: 'Tokens', cost: 'Cost' })
export const qualities = messages({ measured: '實測', estimated: '估算' }, { measured: 'Measured', estimated: 'Estimated' })
export const origins = messages({
  managed: '受管', external: '外部', corgi: 'Corgi',
}, {
  managed: 'Managed', external: 'External', corgi: 'Corgi',
})

const settled = (value: boolean) => value ? '已確認' : '未確認'
const confirmed = (value: boolean) => value ? 'confirmed' : 'not confirmed'

export const copy = messages({
  unknown: '未知',
  otherAction: '其他操作',
  task: 'AI 任務',
  queued: '排隊中',
  running: '執行中',
  stopping: 'AI 停止中',
  stopped: '已停止',
  reconciling: '待對帳',
  completed: '已完成',
  failed: '失敗',
  attempt: (round: string, attempt: string) => `第 ${round} 輪 · 第 ${attempt} 次嘗試`,
  taskId: (id: string) => '任務 ' + id,
  ticketId: (id: string) => '工單 ' + id,
  dispatchedAt: (time: string) => '派送於 ' + time,
  startedAt: (time: string) => '開始於 ' + time,
  blockedStopping: '已阻擋寫入，等待停止與回收證明',
  blockedReconciling: '已阻擋寫入，請核對收據，禁止重試',
  stopReceipt: (id: string) => '停止收據 ' + id,
  releaseReceipt: (id: string) => '回收收據 ' + id,
  resultReceipt: (id: string) => '結果收據 ' + id,
  runId: (id: string) => '執行 ' + id,
  verified: (stop: boolean, release: boolean) => `停止${settled(stop)} · 回收${settled(release)}`,
  waitingDispatch: '等待派送',
  leased: '已領件，執行狀態請查任務',
  cancelled: '已取消',
  noRetry: '待對帳，禁止重試',
  quarantined: '已隔離',
  jobId: (id: string) => '工作 ' + id,
  availableAt: (time: string) => '可派送時間 ' + time,
  attempts: (n: string) => '嘗試次數 ' + n,
  receiptId: (id: string) => '收據 ' + id,
  operationId: (id: string) => '操作 ' + id,
  updatedAt: (time: string) => '更新於 ' + time,
  checkedAt: (time: string) => '上次核對 ' + time,
  checkReceipt: '請查證原收據，禁止重試',
  pending: '待確認',
  accepted: '已受理',
  recorded: '已記錄',
  requestId: (id: string) => '請求 ' + id,
  ready: '正常',
  degraded: '部分異常',
  sourceId: (id: string) => '來源 ' + id,
  syncedAt: (time: string) => '上次同步 ' + time,
  unknownCurrency: '幣別未知',
  trial: '試跑',
  production: '正式',
}, {
  unknown: 'Unknown',
  otherAction: 'Other action',
  task: 'AI task',
  queued: 'Queued',
  running: 'Running',
  stopping: 'AI is stopping',
  stopped: 'Stopped',
  reconciling: 'Needs reconciliation',
  completed: 'Completed',
  failed: 'Failed',
  attempt: (round, attempt) => `Round ${round} · Attempt ${attempt}`,
  taskId: id => 'Task ' + id,
  ticketId: id => 'Ticket ' + id,
  dispatchedAt: time => 'Dispatched ' + time,
  startedAt: time => 'Started ' + time,
  blockedStopping: 'Writes blocked, waiting for proof of stop and release',
  blockedReconciling: 'Writes blocked. Check the receipt and do not retry.',
  stopReceipt: id => 'Stop receipt ' + id,
  releaseReceipt: id => 'Release receipt ' + id,
  resultReceipt: id => 'Result receipt ' + id,
  runId: id => 'Run ' + id,
  verified: (stop, release) => `Stop ${confirmed(stop)} · Release ${confirmed(release)}`,
  waitingDispatch: 'Waiting for dispatch',
  leased: 'Claimed, see the task for its run status',
  cancelled: 'Canceled',
  noRetry: 'Needs reconciliation, do not retry',
  quarantined: 'Quarantined',
  jobId: id => 'Job ' + id,
  availableAt: time => 'Available from ' + time,
  attempts: n => 'Attempts ' + n,
  receiptId: id => 'Receipt ' + id,
  operationId: id => 'Operation ' + id,
  updatedAt: time => 'Updated ' + time,
  checkedAt: time => 'Last checked ' + time,
  checkReceipt: 'Check the original receipt and do not retry',
  pending: 'Awaiting confirmation',
  accepted: 'Accepted',
  recorded: 'Recorded',
  requestId: id => 'Request ' + id,
  ready: 'OK',
  degraded: 'Partly degraded',
  sourceId: id => 'Source ' + id,
  syncedAt: time => 'Last synced ' + time,
  unknownCurrency: 'unknown currency',
  trial: 'Trial',
  production: 'Production',
})
