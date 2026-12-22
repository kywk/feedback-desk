import type { Schema } from '../api.ts'

type Meter = Schema['AgentMeter']
type Audit = Schema['AgentAuditEntry']
const sources = new Map([['managed', '代管模型'], ['external', '外部助手'], ['corgi', 'Corgi'],
  ['bridge', 'Bridge'], ['mcp', 'MCP']])
const actions = new Map([
  ['agent.provider', '登記服務'], ['agent.define', '建立助手'], ['agent.pair', '配對實例'],
  ['agent.binding', '設定專案綁定'], ['agent.sync', '同步目錄'], ['agent.save', '儲存規則'],
  ['agent.activate', '啟用規則'], ['agent.selection', '指定助手'], ['agent.trial', '試跑'],
  ['agent.revoke', '撤銷授權'], ['agent.cancel', '要求停止'],
])
const outcomes = new Map([['success', '成功'], ['failed', '失敗'], ['denied', '拒絕'],
  ['recorded', '已記錄'], ['accepted', '已受理'], ['pending', '待確認']])
const number = new Intl.NumberFormat('zh-TW', { maximumFractionDigits: 8 })
const time = new Intl.DateTimeFormat('zh-TW', { dateStyle: 'medium', timeStyle: 'medium', timeZone: 'Asia/Taipei' })

function reference(value: string) {
  return /^[a-f\d]{8}-(?:[a-f\d]{4}-){3}[a-f\d]{12}$/i.test(value) ? value : '未提供'
}

function reading(m: Meter) {
  const currency = m.currency && /^[A-Z]{3}$/.test(m.currency) ? m.currency : ''
  if (m.amount == null || !Number.isFinite(m.amount) || m.quality === 'unknown' ||
      (m.unit === 'cost' && !currency)) return '未知'
  return [number.format(m.amount), currency, m.quality === 'estimated' ? '（估算）' : '（實測）'].filter(Boolean).join(' ')
}

// The worker overwrites each cumulative meter by attempt and unit.
export function usageRows(items: Meter[]) {
  const latest = new Map<string, Meter>()
  for (const m of items) latest.set(JSON.stringify([m.attemptId, m.trial, m.source, m.unit, m.currency]), m)
  return Array.from(latest.values(), m => [
    m.trial ? '試跑' : '正式', sources.get(m.source) ?? '其他服務',
    m.unit === 'tokens' ? 'Token' : m.unit === 'cost' ? '費用' : '其他用量',
    reading(m), reference(m.attemptId),
  ]).reverse()
}

export function auditRows(items: Audit[]) {
  return Array.from(new Map(items.map(a => [a.requestId, a])).values(), a => [
    Number.isFinite(Date.parse(a.occurredAt)) ? time.format(new Date(a.occurredAt)) : '未知',
    actions.get(a.action) ?? '其他操作', outcomes.get(a.outcome) ?? '未知',
    reference(a.actorRef), reference(a.requestId),
  ]).reverse()
}
