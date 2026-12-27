import { ApiError, id, uuid, type Schema, type WorkspaceRequest } from './api.ts'

type Ticket = Schema['TicketDetail']
type Receipt = Schema['OperationReceipt']
export type Action = 'analyze' | 'cancel' | 'classify' | 'retry' | 'reconcile'

export function permits(ticket: Ticket, action: Action) {
  if (ticket.sourceKind !== 'builtin' || !['open', 'reopened'].includes(ticket.sourceState) ||
      ticket.progress === 'completed' || !ticket.allowedActions.includes(action)) return false
  if (action === 'classify' || action === 'reconcile') return true
  if (ticket.control !== 'active') return false
  const busy = ticket.tasks.some(t => ['queued', 'running', 'stopping', 'reconciling'].includes(t.state))
  if (action === 'cancel') return busy
  const failed = ticket.tasks.some(t => t.state === 'failed' || t.state === 'stopped')
  return !busy && (action === 'retry' ? failed : !failed)
}

async function receipts(request: WorkspaceRequest, ticketId: string, signal: AbortSignal) {
  const rows: Receipt[] = []
  const seen = new Set<string>()
  let cursor = ''
  do {
    signal.throwIfAborted()
    const query = cursor ? '?' + new URLSearchParams({ cursor }) : ''
    const { data } = await request<Schema['OperationReceiptPage']>('/tickets/' + id(ticketId) + '/receipts' + query, { signal })
    for (const row of data.items) {
      if (row.ticketId !== ticketId) throw new ApiError(403)
      if (row.actorRef === 'worker' && row.state === 'recorded' && row.checkedAt && !row.recovery &&
          uuid.test(row.resourceId) && uuid.test(row.receiptId)) rows.push(row)
    }
    cursor = data.nextCursor ?? ''
    if (seen.has(cursor)) throw new ApiError(503)
    seen.add(cursor)
  } while (cursor)
  return rows
}

// A receipt ID is not an operation ID. Bind the worker proof to this attempt,
// including both independent receipts after a verified stop.
export async function retryOperation(request: WorkspaceRequest, ticket: Ticket, signal: AbortSignal) {
  if (!permits(ticket, 'retry')) throw new ApiError(409)
  for (const task of ticket.tasks) {
    if (task.state !== 'failed' && task.state !== 'stopped') continue
    signal.throwIfAborted()
    const { data } = await request<Schema['Task']>('/tasks/' + id(task.taskId), { signal })
    if (data.ticketId !== ticket.ticketId || data.taskId !== task.taskId) throw new ApiError(403)
    if (data.stage !== 'pm' || data.controlVersion !== ticket.controlVersion || data.round !== ticket.round ||
        data.sourceRevision !== ticket.sourceRevision || data.inputRevision !== ticket.inputRevision) continue
    const status = data.status
    const rows = (await receipts(request, ticket.ticketId, signal)).filter(r => r.jobId === task.taskId)
    signal.throwIfAborted()
    const proof = rows.find(r => {
      if (r.action !== 'reconcile') return false
      if (task.state === 'failed') return status.state === 'failed' &&
        r.receiptId === task.receiptId && r.receiptId === status.receiptId
      return task.state === 'stopped' && status.state === 'stopped' && task.stopReceiptId !== task.releaseReceiptId &&
        task.stopReceiptId === status.stopReceiptId && task.releaseReceiptId === status.releaseReceiptId &&
        rows.some(s => s.resourceId === r.resourceId && s.action === 'stop' && s.receiptId === task.stopReceiptId) &&
        rows.some(s => s.resourceId === r.resourceId && s.action === 'release' && s.receiptId === task.releaseReceiptId)
    })
    if (proof) return id(proof.operationId)
  }
  throw new ApiError(409)
}
