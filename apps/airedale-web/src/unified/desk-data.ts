import type { operations } from '@airedale/airedale-client/unified'
import { ApiError, id, readAll, type Schema } from './api.ts'
import { workflow, sameTicket } from './work-data.ts'
import { queues } from './routes.ts'
import type { PageContext } from './views.ts'

export type Row = Omit<Schema['TicketSummary'], 'allowedActions'> & Pick<Schema['TicketDetail'], 'allowedActions'>
export type DeskRow = Row | Schema['PublicTicket']
export type FileInfo = Schema['ReportingAttachment']
type Query = NonNullable<operations['listTickets']['parameters']['query']>
type Results = operations['listTickets']['responses'][200]['content']['application/json']
export type Filters = { urgency: '' | 'criticalOrOverdue' | 'overdue' | 'P0' | 'P1'; keyword: string; source: Row['sourceKind'] | ''; unread: boolean; progress: Row['progress'] | '' }

type DecisionPage = operations['listDecisions']['responses'][200]['content']['application/json']
export type Decision = DecisionPage['items'][number]

export async function decisions(ctx: PageContext, cursor: string | null, sort = '', decisionKind = '', all = false) {
  const kind = queues[ctx.page as keyof typeof queues]
  if (!kind || !ctx.allowed.has(ctx.page)) throw new ApiError(403)
  const query = new URLSearchParams({ kind, limit: '50' })
  if (all) query.delete('kind')
  if (sort) query.set('sort', sort)
  if (decisionKind) query.set('decisionKind', decisionKind)
  if (cursor) query.set('cursor', cursor)
  const { data } = await ctx.request<DecisionPage>('/decisions?' + query)
  ctx.signal.throwIfAborted()
  for (const row of data.items) {
    id(row.ticketId)
    if (row.decision && (row.decision.workspaceId !== ctx.workspace.workspaceId ||
      decisionKind && row.decision.kind !== decisionKind)) throw new ApiError(403)
    if (!all && kind !== 'todo' && row.kind !== kind) throw new ApiError(503)
  }
  return data
}

export async function readWorkbench(ctx: PageContext, signal: AbortSignal) {
  const { data } = await ctx.request<Schema['Workbench']>('/workbench', { signal })
  signal.throwIfAborted()
  if (data.workspaceId !== ctx.workspace.workspaceId) throw new ApiError(403)
  return data
}

export function initialFilters(filter?: string): Filters {
  return {
    keyword: '', source: '', unread: false,
    urgency: filter === 'urgent' ? 'criticalOrOverdue' : '',
    progress: filter === 'waiting_input' || filter === 'waiting_confirmation' ? filter : '',
  }
}

export async function tickets(ctx: PageContext, filters: Filters, cursor: string | null) {
  const query: Query = { limit: 50 }
  if (cursor) query.cursor = cursor
  if (filters.source) query.sourceKind = filters.source
  if (filters.keyword.trim()) query.keyword = filters.keyword.trim()
  if (filters.unread) query.unread = true
  if (filters.progress) query.progress = filters.progress
  if (filters.urgency === 'criticalOrOverdue' || filters.urgency === 'overdue') query[filters.urgency] = true
  else if (filters.urgency) query.priority = filters.urgency
  if (ctx.page === 'reports') query.reportedByMe = true
  if (ctx.page === 'handoffs') query.awaitingHuman = true
  if (ctx.page === 'todo') query.assigneeId = ctx.principal.userId
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(query)) params.set(key, String(value))
  const { data } = await ctx.request<Results>('/tickets?' + params)
  ctx.signal.throwIfAborted()
  for (const row of data.items) {
    id(row.ticketId)
    if (ctx.page === 'reports' && !ctx.allowed.has('tickets') && !('publicProgress' in row)) throw new ApiError(403)
  }
  return data
}

export function column(t: DeskRow) {
  if ('publicProgress' in t) return { received: 0, processing: 1, waiting_input: 2, waiting_confirmation: 2,
    accepted: 3, closed: 3 }[t.publicProgress.stage]
  if (t.sourceState === 'closed' || t.progress === 'completed' || t.status === 'resolved' || t.status === 'cancelled') return 3
  if (t.progress === 'waiting_input' || t.progress === 'waiting_confirmation') return 2
  return t.progress === 'received' ? 0 : 1
}

async function all<T extends { visibility: string }>(ctx: PageContext, path: string, signal: AbortSignal) {
  const items = (await readAll<T>(ctx.request, path, signal))
    .filter(i => i.visibility === 'public' || (ctx.page !== 'reports' && i.visibility === 'internal'))
  return items
}

export async function album(ctx: PageContext, ticketId: string, signal: AbortSignal) {
  const files = await all<FileInfo>(ctx, '/tickets/' + id(ticketId) + '/attachments', signal)
  const visible = files.filter(f => !f.draftId)
  for (const f of visible) id(f.attachmentId)
  return visible
}

async function projection(ctx: PageContext, ticketId: string, signal: AbortSignal) {
  const path = '/tickets/' + id(ticketId)
  const { data: ticket, etag } = await ctx.request<Schema['TicketDetail'] | Schema['PublicTicket']>(path, { signal })
  signal.throwIfAborted()
  if (ticket.ticketId !== ticketId || ('sourceState' in ticket && ticket.sourceState === 'deleted')) throw new ApiError(404)
  if ('publicProgress' in ticket) return { ticket, etag }
  if (ctx.page === 'reports' && ctx.allowed && !ctx.allowed.has('tickets')) throw new ApiError(403)
  if (ticket.workItems?.some(card => card.workspaceId !== ctx.workspace.workspaceId ||
      !sameTicket(card.ticket, workflow(ticket)))) throw new ApiError(403)
  return { ticket, etag }
}

export async function readTicket(ctx: PageContext, ticketId: string, signal: AbortSignal) {
  const { ticket, etag } = await projection(ctx, ticketId, signal)
  if ('publicProgress' in ticket) throw new ApiError(403)
  return { ticket, etag }
}

export async function readDetail(ctx: PageContext, ticketId: string, signal: AbortSignal,
  onTicket?: (ticket: Schema['TicketDetail']) => void) {
  const { ticket, etag } = await projection(ctx, ticketId, signal)
  if ('publicProgress' in ticket) {
    const messages = await all<Schema['ReportingMessage']>(ctx, '/tickets/' + ticketId + '/messages', signal)
    return { ticket, etag, messages: messages.filter(m => m.visibility === 'public') }
  }
  onTicket?.(ticket)
  const messages = await all<Schema['ReportingMessage']>(ctx, '/tickets/' + ticketId + '/messages', signal)
  if (ticket.sourceKind === 'jira' || ticket.sourceKind === 'gitlab') {
    const roles = ctx.workspace.roles
    const writer = roles.includes('developer') || roles.includes('reviewer') || roles.includes('reporter')
    const allowedActions = ticket.allowedActions.filter(action =>
      action === 'reply' ? writer :
      ['resolved', 'unresolved', 'help'].includes(action) ? !!ticket.workflowVersionId :
      (action === 'create_work_item' || action === 'request_confirmation' || action === 'reconcile' || action === 'takeover') && roles.includes('developer') && ctx.page !== 'reports')
    return { ticket: { ...ticket, allowedActions }, messages: messages.filter(m => m.visibility === 'public'), etag }
  }
  return { ticket, messages, etag }
}

export async function markRead(ctx: PageContext, ticket: Schema['TicketDetail'], etag: string, signal: AbortSignal) {
  const body: Schema['ReportingReadPosition'] = { through: ticket.updatedAt }
  const { data } = await ctx.request<Schema['ReportingReceipt']>('/tickets/' + id(ticket.ticketId) + '/read-position',
    { method: 'PUT', match: etag, body, signal })
  if (data.state !== 'recorded') throw new ApiError(409)
}

// Workspace capabilities can narrow ticket actions, never grant additional ones.
export function restrictActions(ticket: Schema['TicketDetail'], workbench: Schema['Workbench']) {
  const required: Partial<Record<Row['allowedActions'][number], Schema['Workbench']['capabilities'][number]>> = {
    claim: 'assign', assign: 'assign', handoff: 'assign', takeover: 'takeover', reply: 'comment',
    analyze: 'analyze', retry: 'analyze',
  }
  const allowedActions = ticket.allowedActions.filter(action => {
    const capability = required[action]
    return !capability || workbench.capabilities.includes(capability)
  })
  return { ...ticket, allowedActions }
}
