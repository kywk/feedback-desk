import { ApiError, id, readAll, uuid, type Schema } from './api.ts'
import { incomplete, post, sameTicket, sameVersion } from './work-data.ts'
import type { PageContext } from './views.ts'

export type Run = Schema['RunSummary']
export type Action = Schema['RunAction']
export type Origin = { runId: string; context: Run['context']; reservation?: Run['reservation']; attemptId?: string }
export type Snapshot = { data: Schema['RunDetail']; etag: string }
export const states = { reserved: '已預留', sent_unknown: '受理不明', running: '執行中', warning: '無進展警告',
  probing: '失聯查證中', verifying: '驗證中', stopping: '停止中', pending: '待對帳', released: '已核銷' }
export const health = { online: '在線', busy: '忙碌', offline: '離線', unknown: '不明', revoked: '已撤銷' }
export const labels = { pause: '暫停', stop: '停止', reconcile: '查核對帳', reassign: '重派' }
export const pending = (r: Run) => ['sent_unknown', 'probing', 'verifying', 'stopping', 'pending'].includes(r.state)
export const originOf = (r: Run): Origin => ({ runId: r.reservation.runId, context: r.context, reservation: r.reservation })

export function verify(ctx: PageContext, signal: AbortSignal) {
  ctx.signal.throwIfAborted()
  signal.throwIfAborted()
  const { principal: p, workspace: w } = ctx
  if (p.kind !== 'human' || w.state !== 'active' || p.workspaceId !== w.workspaceId ||
    p.organizationId !== w.organizationId || !ctx.allowed.has(ctx.page) ||
    !w.roles.some(role => role === 'developer' || role === 'reviewer')) throw new ApiError(403)
}

export function validate(r: Run, origin?: Origin) {
  const a = r.reservation, b = origin?.reservation
  if (r.synthetic !== true || !uuid.test(a.runId) || r.stop && (r.stop.runId !== a.runId || r.stop.attemptId !== a.attemptId))
    throw new ApiError(403)
  if (origin && (a.runId !== origin.runId || origin.attemptId && origin.attemptId !== a.attemptId ||
    b && (b.attemptId !== a.attemptId || b.reservationId !== a.reservationId || b.instanceId !== a.instanceId ||
      b.key.connectionId !== a.key.connectionId || b.key.bindingVersion !== a.key.bindingVersion ||
      b.skillVersionIds.length !== a.skillVersionIds.length || b.skillVersionIds.some(k => !a.skillVersionIds.includes(k))) ||
    origin.context.ticket.ticketId !== r.context.ticket.ticketId ||
    origin.context.current.workItemId !== r.context.current.workItemId ||
    origin.context.current.visit.visitId !== r.context.current.visit.visitId)) throw new ApiError(403)
}

export function actions(r: Run) {
  return r.allowedActions.filter(a => {
    if (r.state === 'released') return a === 'reassign' && !!r.stop && !incomplete(r.stop) &&
      r.stop.runId === r.reservation.runId && r.stop.attemptId === r.reservation.attemptId
    if (pending(r) || r.stop) return a === 'reconcile'
    return ['reserved', 'running', 'warning'].includes(r.state) && ['pause', 'stop', 'reconcile'].includes(a)
  })
}

export async function readRun(ctx: PageContext, origin: Origin, signal: AbortSignal) {
  verify(ctx, signal)
  const result = await ctx.request<Schema['RunDetail']>('/runs/' + id(origin.runId), { signal })
  verify(ctx, signal)
  validate(result.data.run, origin)
  return result
}

export async function receipts(ctx: PageContext, origin: Origin, signal: AbortSignal) {
  verify(ctx, signal)
  const ticket = id(origin.context.ticket.ticketId)
  const rows = await readAll<Schema['OperationReceipt']>(ctx.request, '/tickets/' + ticket + '/receipts', signal)
  verify(ctx, signal)
  return rows.filter(r => r.ticketId === ticket && r.resourceId === origin.runId).map(r => r.receiptId)
}

export async function control(ctx: PageContext, before: Snapshot, action: Action, signal: AbortSignal) {
  const r = before.data.run
  if (!actions(r).includes(action)) throw new ApiError(403)
  const fresh = await readRun(ctx, originOf(r), signal)
  const latest = fresh.data.run
  if (before.etag !== fresh.etag || r.revision !== latest.revision || !sameTicket(r.context.ticket, latest.context.ticket) ||
    !sameVersion(r.context.current, latest.context.current)) throw new ApiError(412)
  if (!actions(latest).includes(action)) throw new ApiError(403)
  const body: Schema['ControlRun'] = { synthetic: true, expected: latest.context, attemptId: latest.reservation.attemptId, action }
  const outcome = await post<Schema['RunOutcome']>(ctx.request, '/runs/' + id(r.reservation.runId) + '/actions',
    fresh.etag, body, 200, signal)
  verify(ctx, signal)
  validate(outcome.run, originOf(r))
  if (outcome.receipt?.state !== 'recorded' || !outcome.receipt.receiptId) throw new ApiError(502)
  return outcome.receipt
}
