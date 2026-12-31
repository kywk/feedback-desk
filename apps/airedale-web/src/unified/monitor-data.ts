import type { operations } from '@airedale/airedale-client/unified'
import { id, type Schema } from './api.ts'
import { mark, type State } from './controls.ts'
import { common } from '../locales/common.ts'
import { actions, copy, origins, outcomes, phases, qualities, stages, units } from '../locales/monitor-data.ts'
import { dates } from '../locale.ts'

type Audit = operations['readAudit']['responses'][200]['content']['application/json']['items'][number]
// Titles and details are functions, so that rows already read follow the language.
export type Item = { title: Line; state?: State; detail: Line[]; task?: { taskId: string; ticketId: string; state: Schema['TaskState']['state'] } }

const label = (names: Record<string, string>, key: string, fallback: Line = () => copy.unknown): Line =>
  () => Object.hasOwn(names, key) ? names[key] : fallback()
const unknown = mark('question', () => copy.unknown)
const known = (names: Record<string, State>, key: string) => Object.hasOwn(names, key) ? names[key] : unknown

const action = (key: string) => label(actions, key, () => copy.otherAction)
const date = dates({ dateStyle: 'short', timeStyle: 'medium', hour12: false })
type Line = () => string
function when(value?: string): Line {
  const instant = value && Date.parse(value)
  return () => typeof instant === 'number' && Number.isFinite(instant) ? date(new Date(instant)) : copy.unknown
}
const number = (n: number): Line => () => Number.isSafeInteger(n) && n >= 0 ? String(n) : copy.unknown
const stage = (key: string) => label(stages, key, () => copy.task)
// Checks the identifier when the row is read, and words it on every render.
type Named = { [K in keyof typeof copy]: (typeof copy)[K] extends (id: string) => string ? K : never }[keyof typeof copy]
const named = (key: Named, value: string): Line => {
  const known = id(value)
  return () => copy[key](known)
}
const timed = (key: Named, value?: string | null): Line => {
  const time = when(value ?? undefined)
  return () => copy[key](time())
}

export function taskItem(t: Schema['Task']): Item {
  const s = t.status
  const state = known({
    queued: mark('clock', () => copy.queued), running: mark('play', () => copy.running, 'info'),
    stopping: mark('pause', () => copy.stopping, 'warning'), stopped: mark('stop', () => copy.stopped),
    reconciling: mark('question', () => copy.reconciling, 'warning'), completed: mark('check', () => copy.completed, 'success'), failed: mark('alert', () => copy.failed, 'danger'),
  }, s.state)
  const round = number(t.round), attempt = number(t.attempt)
  const detail = [() => copy.attempt(round(), attempt()), named('taskId', t.taskId), named('ticketId', t.ticketId)]
  switch (s.state) {
    case 'queued': detail.push(timed('dispatchedAt', s.dispatchedAt)); break
    case 'running': detail.push(timed('startedAt', s.startedAt)); break
    case 'stopping': detail.push(() => copy.blockedStopping); break
    case 'reconciling': detail.push(() => copy.blockedReconciling); break
    case 'stopped': detail.push(named('stopReceipt', s.stopReceiptId), named('releaseReceipt', s.releaseReceiptId)); break
    case 'completed': case 'failed': detail.push(named('resultReceipt', s.receiptId))
  }
  return { title: stage(t.stage), state, detail, task: { taskId: t.taskId, ticketId: t.ticketId, state: s.state } }
}

export function eventItem(e: Schema['AgentEvent']): Item {
  const stop = e.stopVerified === true, release = e.releaseVerified === true
  return { title: label(phases, e.eventKey), detail: [
    when(e.occurredAt), named('runId', e.attemptId),
    () => copy.verified(stop, release),
  ] }
}

export function jobItem(j: Schema['TicketJob']): Item {
  const attempts = number(j.attempts)
  return { title: stage(j.stage), state: known({
    pending: mark('clock', () => copy.waitingDispatch), leased: mark('play', () => copy.leased, 'info'),
    completed: mark('check', () => copy.completed, 'success'), failed: mark('alert', () => copy.failed, 'danger'), cancelled: mark('stop', () => copy.cancelled),
    reconciling: mark('question', () => copy.noRetry, 'warning'), quarantined: mark('lock', () => copy.quarantined, 'warning'),
  }, j.state), detail: [
    named('jobId', j.jobId), timed('availableAt', j.availableAt), () => copy.attempts(attempts()),
  ] }
}

export function receiptItem(r: Schema['OperationReceipt'], ticket: string): Item {
  if (r.ticketId && r.ticketId !== ticket) throw new Error()
  const detail = [named('receiptId', r.receiptId), named('operationId', r.operationId), timed('updatedAt', r.updatedAt)]
  if (r.jobId) detail.push(named('jobId', r.jobId))
  if (r.checkedAt) detail.push(timed('checkedAt', r.checkedAt))
  if (r.recovery) detail.push(label(phases, r.recovery.phase))
  if (r.state === 'pending' || r.state === 'reconciling' || r.recovery?.retryAllowed === false)
    detail.push(() => copy.checkReceipt)
  return { title: action(r.action), state: known({
    pending: mark('clock', () => copy.pending), reconciling: mark('question', () => copy.reconciling, 'warning'), accepted: mark('check', () => copy.accepted, 'success'),
    recorded: mark('check', () => copy.recorded, 'success'), failed: mark('alert', () => copy.failed, 'danger'),
  }, r.state), detail }
}

// Project only known labels and contract identifiers. Never retain raw audit actors,
// provider payloads, execution references or source configuration in view state.
export function auditItem(a: Audit): Item {
  return { title: action(a.action), detail: [when(a.at), named('operationId', a.operationId)] }
}
export function agentAuditItem(a: Schema['AgentAuditEntry']): Item {
  return { title: action(a.action), detail: [when(a.occurredAt), named('requestId', a.requestId),
    label(outcomes, a.outcome)] }
}
export function sourceItem(s: Schema['Source']): Item {
  return { title: label({ get builtin() { return common.builtin }, jira: 'Jira', gitlab: 'GitLab' }, s.kind),
    state: known({
      ready: mark('check', () => copy.ready, 'success'), degraded: mark('alert', () => copy.degraded, 'warning'),
      unavailable: mark('alert', () => common.unavailable, 'danger'), disabled: mark('pause', () => common.disabled),
    }, s.health),
    detail: [named('sourceId', s.connectionId), timed('syncedAt', s.lastSyncAt)] }
}
export function meterItem(m: Schema['AgentMeter']): Item {
  const { trial, currency, amount: value } = m
  const money = m.unit === 'cost', known = Object.hasOwn(qualities, m.quality) && Number.isFinite(value) && value !== null && value >= 0
  const unit = label(units, m.unit), quality = label(qualities, m.quality), origin = label(origins, m.source)
  const amount = () => !known ? copy.unknown
    : String(value) + (money ? ' ' + (/^[A-Z]{3}$/.test(currency ?? '') ? currency : copy.unknownCurrency) : '')
  return { title: () => `${trial ? copy.trial : copy.production} · ${unit()} ${amount()}`, detail: [
    () => origin() + ' · ' + (known ? quality() : copy.unknown),
    named('runId', m.attemptId),
  ] }
}
