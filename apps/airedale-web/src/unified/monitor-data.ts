import type { operations } from '@airedale/airedale-client/unified'
import { id, type Schema } from './api.ts'
import { mark, type State } from './controls.ts'

type Audit = operations['readAudit']['responses'][200]['content']['application/json']['items'][number]
export type Item = { title: string; state?: State; detail: string[]; task?: { taskId: string; ticketId: string; state: Schema['TaskState']['state'] } }

function label(names: Record<string, string>, key: string, fallback = '未知') {
  return Object.hasOwn(names, key) ? names[key] : fallback
}
const unknown = mark('question', '未知')
const known = (names: Record<string, State>, key: string) => Object.hasOwn(names, key) ? names[key] : unknown

const phases = {
  claimed: '已領件，等待執行證據', running: '執行中', stopping: '等待停止與回收',
  sent_unknown: '送件結果未知，請核對收據', committed_unacked: '已記錄，等待確認原收據',
  released: '已停止並回收', not_sent: '未送件', completed: '已完成',
}
const actions = {
  registerAgentProvider: '登錄供應商', setAgentBinding: '設定代理綁定', syncAgentCatalog: '同步代理目錄',
  startAgentTrial: '開始試跑', defineAgent: '定義代理', issueAgentPairing: '核發配對',
  revokeAgentInstance: '撤銷執行個體', saveAgentRules: '儲存規則', activateAgentRules: '啟用規則',
  selectTicketAgent: '選擇工單代理', replaceBudget: '更新預算', replaceAnalysisPolicy: '更新分析政策',
  createReport: '建立報案', controlTicket: '變更控制權', acceptTicket: '驗收工單', postMessage: '新增訊息',
  updateTicket: '更新工單', cancelTask: '要求停止', reconcileOperation: '核對操作',
  task_claim: '領件', task_submit: '送交結果', task_tool_call: '呼叫工具',
  createSource: '新增來源', updateSource: '更新來源', deleteSource: '移除來源',
}
const action = (key: string) => label(actions, key, '其他操作')
const date = new Intl.DateTimeFormat('zh-TW', { dateStyle: 'short', timeStyle: 'medium', hour12: false })
function when(value?: string) {
  const instant = value && Date.parse(value)
  return typeof instant === 'number' && Number.isFinite(instant) ? date.format(instant) : '未知'
}
const count = (n: number) => Number.isSafeInteger(n) && n >= 0 ? String(n) : '未知'
const stage = (key: string) => label({
  pm: '需求分析', rd: '工程開發', reviewer: '方案與差異審查', qa: '品質驗證', plan: '規劃', diff: '差異檢查',
  analysis: '分析', investigate: '調查', investigation: '調查', repair: '修復',
  test: '測試', verification: '驗證', review: '審查', delivery: '交付', triage: '分流',
}, key, 'AI 任務')

export function taskItem(t: Schema['Task']): Item {
  const s = t.status
  const state = known({
    queued: mark('clock', '排隊中'), running: mark('play', '執行中', 'info'),
    stopping: mark('pause', 'AI 停止中', 'warning'), stopped: mark('stop', '已停止'),
    reconciling: mark('question', '待對帳', 'warning'), completed: mark('check', '已完成', 'success'), failed: mark('alert', '失敗', 'danger'),
  }, s.state)
  const detail = [`第 ${count(t.round)} 輪 · 第 ${count(t.attempt)} 次嘗試`, '任務 ' + id(t.taskId), '工單 ' + id(t.ticketId)]
  switch (s.state) {
    case 'queued': detail.push('派送於 ' + when(s.dispatchedAt)); break
    case 'running': detail.push('開始於 ' + when(s.startedAt)); break
    case 'stopping': detail.push('已阻擋寫入，等待停止與回收證明'); break
    case 'reconciling': detail.push('已阻擋寫入，請核對收據，禁止重試'); break
    case 'stopped': detail.push('停止收據 ' + id(s.stopReceiptId), '回收收據 ' + id(s.releaseReceiptId)); break
    case 'completed': case 'failed': detail.push('結果收據 ' + id(s.receiptId))
  }
  return { title: stage(t.stage), state, detail, task: { taskId: t.taskId, ticketId: t.ticketId, state: s.state } }
}

export function eventItem(e: Schema['AgentEvent']): Item {
  return { title: label(phases, e.eventKey), detail: [
    when(e.occurredAt), '執行 ' + id(e.attemptId),
    `停止${e.stopVerified === true ? '已確認' : '未確認'} · 回收${e.releaseVerified === true ? '已確認' : '未確認'}`,
  ] }
}

export function jobItem(j: Schema['TicketJob']): Item {
  return { title: stage(j.stage), state: known({
    pending: mark('clock', '等待派送'), leased: mark('play', '已領件，執行狀態請查任務', 'info'),
    completed: mark('check', '已完成', 'success'), failed: mark('alert', '失敗', 'danger'), cancelled: mark('stop', '已取消'),
    reconciling: mark('question', '待對帳，禁止重試', 'warning'), quarantined: mark('lock', '已隔離', 'warning'),
  }, j.state), detail: [
    '工作 ' + id(j.jobId), '可派送時間 ' + when(j.availableAt), '嘗試次數 ' + count(j.attempts),
  ] }
}

export function receiptItem(r: Schema['OperationReceipt'], ticket: string): Item {
  if (r.ticketId && r.ticketId !== ticket) throw new Error()
  const detail = ['收據 ' + id(r.receiptId), '操作 ' + id(r.operationId), '更新於 ' + when(r.updatedAt)]
  if (r.jobId) detail.push('工作 ' + id(r.jobId))
  if (r.checkedAt) detail.push('上次核對 ' + when(r.checkedAt))
  if (r.recovery) detail.push(label(phases, r.recovery.phase))
  if (r.state === 'pending' || r.state === 'reconciling' || r.recovery?.retryAllowed === false)
    detail.push('請查證原收據，禁止重試')
  return { title: action(r.action), state: known({
    pending: mark('clock', '待確認'), reconciling: mark('question', '待對帳', 'warning'), accepted: mark('check', '已受理', 'success'),
    recorded: mark('check', '已記錄', 'success'), failed: mark('alert', '失敗', 'danger'),
  }, r.state), detail }
}

// Project only known labels and contract identifiers. Never retain raw audit actors,
// provider payloads, execution references or source configuration in view state.
export function auditItem(a: Audit): Item {
  return { title: action(a.action), detail: [when(a.at), '操作 ' + id(a.operationId)] }
}
export function agentAuditItem(a: Schema['AgentAuditEntry']): Item {
  return { title: action(a.action), detail: [when(a.occurredAt), '請求 ' + id(a.requestId),
    label({ recorded: '已記錄', failed: '失敗', denied: '已拒絕' }, a.outcome)] }
}
export function sourceItem(s: Schema['Source']): Item {
  return { title: label({ builtin: '內建', jira: 'Jira', gitlab: 'GitLab' }, s.kind),
    state: known({
      ready: mark('check', '正常', 'success'), degraded: mark('alert', '部分異常', 'warning'),
      unavailable: mark('alert', '無法使用', 'danger'), disabled: mark('pause', '已停用'),
    }, s.health),
    detail: ['來源 ' + id(s.connectionId), '上次同步 ' + when(s.lastSyncAt)] }
}
export function meterItem(m: Schema['AgentMeter']): Item {
  const unit = label({ tokens: 'Token', cost: '成本' }, m.unit)
  const quality = label({ measured: '實測', estimated: '估算' }, m.quality)
  const amount = quality !== '未知' && Number.isFinite(m.amount) && m.amount !== null && m.amount >= 0
    ? String(m.amount) + (m.unit === 'cost' ? ' ' + (/^[A-Z]{3}$/.test(m.currency ?? '') ? m.currency : '幣別未知') : '')
    : '未知'
  return { title: `${m.trial ? '試跑' : '正式'} · ${unit} ${amount}`, detail: [
    label({ managed: '受管', external: '外部', corgi: 'Corgi' }, m.source) + ' · ' + (amount === '未知' ? '未知' : quality),
    '執行 ' + id(m.attemptId),
  ] }
}
