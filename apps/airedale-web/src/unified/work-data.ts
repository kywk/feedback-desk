import { copy } from '../locales/sdlc-work.ts'
import { ApiError, id, type Schema, type WorkspaceRequest } from './api.ts'
import type { PageContext } from './views.ts'

export type Item = Schema['WorkItem']
export type Board = Schema['WorkItemBoard']
export type BoardCard = Schema['BoardCard']
export type Snapshot = { item: Item; etag: string }
type Binding = Schema['TicketWorkflow']
type Ticket = Schema['TicketDetail']
type Command = Schema['WorkItemDecisionAction'] | Schema['WorkItemAction'] | Schema['TransitionWorkItem']

export function workflow(t: Ticket): Binding {
  const { ticketId, workflowVersionId, round, inputRevision, sourceRevision, controlVersion } = t
  if (!workflowVersionId || !inputRevision || !sourceRevision || !round || !controlVersion) throw new ApiError(412)
  return { ticketId, workflowVersionId, round, inputRevision, sourceRevision, controlVersion }
}

export function sameTicket(a: Binding, b: Binding) {
  return a.ticketId === b.ticketId && a.workflowVersionId === b.workflowVersionId && a.round === b.round
    && a.inputRevision === b.inputRevision && a.sourceRevision === b.sourceRevision && a.controlVersion === b.controlVersion
}

export function sameVersion(x: Item['current'], y: Item['current']) {
  return x.workItemId === y.workItemId && x.visit.visitId === y.visit.visitId
    && x.visit.nodeId === y.visit.nodeId && x.visit.sequence === y.visit.sequence && x.visit.enteredAt === y.visit.enteredAt
    && x.controlVersion === y.controlVersion && x.inputRevision === y.inputRevision
}

export function incomplete(s: Schema['StopCheck']) {
  return s.state !== 'stopped' || !s.stopReceiptId || !s.releaseReceiptId || !s.reconciliationId
}

export function uncertain(item: Item) {
  return ['stopping', 'reconciliation_required'].includes(item.state)
    || item.warnings.some(w => w === 'stop_unconfirmed' || w === 'result_unknown')
    || !!item.detail?.stops?.some(incomplete) || !!item.detail?.pendingDecisions?.some(d => d.state === 'checking')
}

export function actions(item: Item, roles: Schema['Workspace']['roles']) {
  const blocked = uncertain(item)
  const allowed: (Item['allowedActions'][number] | 'help' | 'return_ai')[] = [...item.allowedActions]
  for (const a of item.decisionActions ?? []) if (a === 'help' || a === 'return_ai') allowed.push(a)
  return allowed.filter(a => {
    if (item.detail?.pendingDecisions?.length && ['answer', 'takeover', 'resume', 'return_ai', 'reconcile'].includes(a)) return false
    if (blocked && a !== 'reconcile') return false
    if (a === 'review') return roles.includes('reviewer')
    if (!roles.includes('developer')) return false
    if (a === 'transition') return item.state !== 'agent_running' && item.nextSteps.length > 0
    return !['answer', 'submit'].includes(a) || (item.processor === 'human' &&
      ['waiting_human', 'human_running', 'needs_help'].includes(item.state))
  })
}

export async function readCard(ctx: PageContext, key: string, signal: AbortSignal, card?: Item): Promise<Snapshot> {
  signal.throwIfAborted()
  const { data: item, etag } = await ctx.request<Item>('/work-items/' + id(key), { signal })
  signal.throwIfAborted()
  if (item.workspaceId !== ctx.workspace.workspaceId || item.current.workItemId !== key ||
      (card && item.ticket.ticketId !== card.ticket.ticketId)) throw new ApiError(403)
  if (card && (!sameTicket(item.ticket, card.ticket) || !sameVersion(item.current, card.current))) throw new ApiError(412)
  for (const d of item.detail?.pendingDecisions ?? []) {
    if (d.workspaceId !== item.workspaceId || d.current.workItemId !== key) throw new ApiError(403)
  }
  for (const join of item.detail?.joins ?? []) {
    if (join.completedIds.some(key => !join.memberIds.includes(key))) throw new ApiError(403)
  }
  for (const record of item.detail?.results ?? []) {
    if (record.ticket.ticketId !== item.ticket.ticketId || record.current.workItemId !== key) throw new ApiError(403)
  }
  return { item, etag }
}

export async function readBoard(ctx: PageContext, filter: string, search: string, signal: AbortSignal) {
  signal.throwIfAborted()
  const monitor = ctx.principal.kind === 'human' && ctx.workspace.roles.includes('developer')
  const query = new URLSearchParams({ filter, include: monitor ? 'responsibility,health' : 'responsibility' })
  if (search.trim()) query.set('search', search.trim())
  const { data } = await ctx.request<Board>('/board?' + query, { signal })
  signal.throwIfAborted()
  if (data.workspaceId !== ctx.workspace.workspaceId) throw new ApiError(403)
  // End IDs are workflow-defined. A terminal visit cannot be another business column of the same version.
  const stages = new Set(data.columns.flatMap(lane => lane.versionIds.map(version => version + ':' + lane.nodeId)))
  const seen = new Set<string>()
  for (const lane of data.columns) {
    if (lane.health) {
      if (lane.processor !== 'ai' || !monitor) delete lane.health
      else if (lane.health.some(row => !lane.versionIds.includes(row.workflowVersionId)) ||
        new Set(lane.health.map(row => row.workflowVersionId)).size !== lane.health.length) throw new ApiError(403)
    }
    if (lane.count !== lane.cards.length) throw new ApiError(403)
    for (const card of lane.cards) {
      const key = id(card.current.workItemId)
      const { nodeId } = card.current.visit
      const { workflowVersionId } = card.ticket
      if (seen.has(key) || card.workspaceId !== data.workspaceId || card.processor !== lane.processor ||
        !lane.versionIds.includes(workflowVersionId)) throw new ApiError(403)
      if (nodeId !== lane.nodeId && (card.state !== 'completed' || card.nextSteps.length ||
        card.allowedActions.length || card.decisionActions?.length || typeof nodeId !== 'string' ||
        !/^[A-Za-z][A-Za-z0-9_-]{0,63}$/.test(nodeId) || stages.has(workflowVersionId + ':' + nodeId)))
        throw new ApiError(403)
      const r = card.responsibility
      if (r && card.state === 'completed') throw new ApiError(412)
      if (!r && filter === 'requires_me') throw new ApiError(412)
      if (r) {
        if (r.waitingSince !== null && !Number.isFinite(Date.parse(r.waitingSince))) throw new ApiError(412)
        if (r.target === 'decision') {
          id(r.decisionId)
          if (!['direct', 'escalated', 'required_vote'].includes(r.kind) ||
            !Number.isInteger(r.decisionCount) || r.decisionCount < 1) throw new ApiError(412)
        } else if (r.target !== 'work_item' || !['reply', 'execute', 'review'].includes(r.kind) ||
          r.decisionCount !== 0) throw new ApiError(412)
      }
      seen.add(key)
    }
  }
  return data
}

export async function readOperation(send: WorkspaceRequest, ticketId: string, operationId: string, signal: AbortSignal) {
  signal.throwIfAborted()
  const { data } = await send<Schema['OperationReceipt']>('/operations/' + id(operationId), { signal })
  signal.throwIfAborted()
  if (data.operationId !== operationId || data.ticketId !== ticketId) throw new ApiError(403)
  return data
}

// The operation ID comes from a receipt. The idempotency key is not a lookup ID.
export async function post<T>(send: WorkspaceRequest, path: string, match: string, body: unknown,
  expected: number, signal: AbortSignal) {
  signal.throwIfAborted()
  if (!/^"[\x21\x23-\x7e]+"$/.test(match)) throw new ApiError(428)
  const { data } = await send<T>(path, { method: 'POST', key: crypto.randomUUID(), match, body, expected, signal })
  signal.throwIfAborted()
  return data
}

export async function writeCard(ctx: PageContext, snapshot: Snapshot, body: Command, signal: AbortSignal) {
  const key = snapshot.item.current.workItemId
  const { item, etag } = await readCard(ctx, key, signal, snapshot.item)
  if (etag !== snapshot.etag) throw new ApiError(412)
  const allowed = actions(item, ctx.workspace.roles)
  const move = 'transition' in body
  if (!allowed.some(a => a === (move ? 'transition' : body.action))) throw new ApiError(403)
  if (move && (!body.reason.trim() || !item.nextSteps.some(s =>
    s.event === body.transition.event && s.targetNodeId === body.transition.targetNodeId))) throw new ApiError(409)
  const path = '/work-items/' + key + (move ? '/transitions' : '/actions')
  const result = await post<Schema['WorkItemResult']>(ctx.request, path, etag,
    { ...body, ticket: item.ticket, expected: item.current }, 200, signal)
  checkResult(ctx, result, item.ticket.ticketId, key)
}

export function checkResult(ctx: PageContext, data: Schema['WorkItemResult'], ticketId: string, key?: string) {
  if (data.item.workspaceId !== ctx.workspace.workspaceId || data.item.ticket.ticketId !== ticketId ||
      (key && data.item.current.workItemId !== key) || data.receipt.state !== 'recorded') throw new ApiError(403)
}

export function currentResults(cards: Snapshot[], binding: Binding) {
  return cards.flatMap(({ item }) => {
    if (!sameTicket(item.ticket, binding) || !item.detail) throw new ApiError(412)
    return item.detail.results.filter(r => r.valid && sameTicket(r.ticket, binding))
  })
}

export function failure(error: unknown) {
  if (error instanceof ApiError) {
    if ([401, 403, 404].includes(error.status)) return copy.accessChanged
    if ([409, 412, 428].includes(error.status)) return copy.versionChanged
    if ([400, 422].includes(error.status)) return copy.checkFields
  }
  return copy.uncertain
}
