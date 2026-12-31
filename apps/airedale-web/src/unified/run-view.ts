import { h } from 'vue'
import type { Schema } from './api.ts'
import { facts } from './layout.ts'
import { badge } from './controls.ts'
import { health, labels, pending, states, type Run } from './run-data.ts'
import { policyFacts } from './run-policy.ts'
import { incomplete } from './work-data.ts'

const date = new Intl.DateTimeFormat('zh-TW', { dateStyle: 'short', timeStyle: 'medium', hourCycle: 'h23' })
export const stamp = (value?: string) => value && Number.isFinite(Date.parse(value)) ? date.format(new Date(value)) : '尚無紀錄'
const reasons: Record<string, string> = {
  deadline: '達總期限', missed_heartbeats: '心跳連失', lease_expired: '租約過期', no_progress: '無新進展',
  repeated_error: '重複錯誤', unchanged_test: '成果未變且測試重複失敗', round_trips: '階段往返過多',
  tools: '工具次數用盡', depth: '拆分過深', retries: '重試用盡', tokens: 'Token 用盡', cost: '費用用盡',
  reconciliation_required: '待對帳', human_required: '等待人工處理',
}
const incident = (i: Schema['RunIncident']) => i.code + ' · ' + (reasons[i.reason] ?? i.reason)
const events = { warning: '警告', restart_reconcile: '重啟對帳', fenced: '封鎖舊寫入', stop_requested: '請求停止',
  released: '核銷', probe_requested: '請求查證', cleanup_requested: '請求回收' }
const sources = { stage: '階段', tool: '工具', test: '測試', artifact: '成果', checkpoint: '檢查點' }
function report(s: Schema['RunSignal'], effective: boolean) {
  switch (s.kind) {
    case 'heartbeat': return '心跳'
    case 'progress': return [effective ? '有效進展' : '未計入進展', sources[s.source], s.evidenceId].join(' · ')
    case 'error': return '錯誤 ' + s.errorId + ' · 證據 ' + s.evidenceId
    case 'result': return s.result + ' · 原因 ' + s.reasonId + ' · 證據 ' + s.evidenceId + ' · 收據 ' + s.receiptId
    case 'probe': return '查證 ' + s.queryId + ' · ' + s.status + ' · 證據 ' + s.evidenceId
    case 'cleanup': return '回收回報 ' + s.queryId + ' · 停止 ' + s.stopReceiptId + ' · 釋放 ' + s.releaseReceiptId + ' · 對帳 ' + s.reconciliationId
  }
}
export function describe(e: Schema['RunTimelineEvent']) {
  switch (e.kind) {
    case 'report': return '回報 #' + e.sequence + ' · ' + report(e.signal, e.effectiveProgress)
    case 'control': return '申請' + labels[e.action]
    case 'incident': return incident(e.incident)
    case 'notified': return '通知 ' + (reasons[e.reason] ?? e.reason) + ' · ' + e.notificationId
    default: return events[e.kind] + ' · ' + ('queryId' in e ? e.queryId : e.evidenceId)
  }
}
export function summary(r: Run) {
  return [
    badge({ text: states[r.state], icon: pending(r) || r.incident ? 'alert' : 'clock', tone: pending(r) || r.incident ? 'warning' : 'info' }), r.incident && h('strong', incident(r.incident)),
    h('span', '服務' + health[r.health] + ' · 執行者 ' + r.reservation.instanceId),
    h('span', '最後心跳 ' + stamp(r.clock?.lastHeartbeatAt)),
    h('span', '有效進展 ' + stamp(r.clock?.lastProgressAt)),
  ]
}
export function runView({ run: r, policy, latestEvidenceId, lastSequence, events }: Schema['RunDetail']) {
  const { reservation: a, context: { ticket, current }, usage: u, stop, clock: c } = r
  return [
    h('div', { class: 'row' }, summary(r)),
    a.contextVersionId && facts([['當次輸入版本', a.contextVersionId], ['規範版本', a.ruleVersionIds?.join('、') || '無']]),
    (pending(r) || stop && incomplete(stop)) && h('strong', { role: 'alert' }, '尚未核實停止與回收，只能查核，不可重派。'),
    facts([['執行', a.runId], ['嘗試', a.attemptId], ['預留', a.reservationId], ['綁定版本', a.key.bindingVersion],
      ['技能版本', a.skillVersionIds.join('、') || '無'], ['工單', ticket.ticketId], ['工作項目', current.workItemId],
      ['造訪', current.visit.nodeId + ' · ' + current.visit.visitId], ['最新有效證據', latestEvidenceId || '尚無紀錄']]),
    stop && facts([['停止收據', stop.stopReceiptId || '待查'], ['容量釋放收據', stop.releaseReceiptId || '待查'],
      ['副作用對帳', stop.reconciliationId || '待查']]),
    h('h3', '伺服器期限'),
    c ? facts([['開始', stamp(c.startedAt)], ['查證', stamp(c.probeAt)], ['短租期到期', stamp(c.leaseExpiresAt)],
      ['無進展警告', stamp(c.warnAt)], ['停損', stamp(c.stallAt)], ['總期限', stamp(c.deadlineAt)]]) : h('p', '尚未確認受理，未起算。'),
    h('details', [h('summary', '有效心跳及停損條件'), policyFacts(policy)]),
    h('h3', '累計用量與剩餘預算'),
    facts([['執行秒數', u.elapsedSeconds], ['人工等待秒數', u.humanWaitSeconds], ['重試', u.retries], ['轉派', u.reassignments],
      ['同錯', u.sameErrors], ['成果未變的測試失敗', u.unchangedFailures], ['階段往返', u.roundTrips], ['工具呼叫', u.toolCalls],
      ['拆分深度', u.depth], ['控制用模型呼叫', u.controlModelCalls], ['Token', u.tokens ?? '未知'], ['剩餘 Token', u.remainingTokens ?? '未知'],
      ['費用（微單位）', u.costMicros ?? '未知'], ['剩餘費用（微單位）', u.remainingCostMicros ?? '未知']]),
    h('h3', '事件時間軸'), h('small', '最新回報序號 ' + lastSequence),
    events.length ? h('ol', [...events].sort((a, b) => a.revision - b.revision).map(e =>
      h('li', { key: e.revision }, [h('small', 'v' + e.revision + ' · ' + stamp(e.recordedAt)), h('p', describe(e))]))) :
      h('p', '尚無可見事件。'),
  ]
}
