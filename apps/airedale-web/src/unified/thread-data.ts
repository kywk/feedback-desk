import { ApiError, id, readAll, uuid, type Options, type Schema } from './api.ts'
import type { WorkspaceRequest } from './intake.ts'

type Ticket = Schema['TicketDetail']
type Message = Schema['ReportingMessage']
type Draft = Schema['ReportingDraft']
export type Command =
  | { kind: 'reply' | 'internal' | 'supplement' }
  | { kind: 'draft'; draft?: Draft }
  | { kind: 'edit' | 'withdraw'; message: Message }
  | { kind: 'publish' | 'discard'; draft: Draft }
  | { kind: 'claim' | 'assign' | 'handoff' | 'takeover' | 'close' | 'reopen' | 'share' | 'request_confirmation' }

export type HumanAction = 'pause' | 'guide' | 'return_ai'
type Write = Command | { kind: HumanAction }

export function dispatchSettled(t: Ticket) {
  return t.tasks.every(task => {
    switch (task.state) {
      case 'completed':
      case 'failed': return uuid.test(task.receiptId)
      case 'stopped': return task.blocked && uuid.test(task.stopReceiptId) && uuid.test(task.releaseReceiptId)
        && task.stopReceiptId !== task.releaseReceiptId
      default: return false
    }
  })
}

export function draftBlocked(t: Ticket, draft: Draft) {
  if (draft.origin === 'human') return false
  return t.control !== 'active' || t.progress !== 'waiting_review'
    || t.tasks.some(task => task.state === 'stopping' || task.state === 'reconciling')
}

export function permitted(t: Ticket | Schema['PublicTicket'], team: boolean, cmd: Write) {
  if ('publicProgress' in t) {
    const progress = t.publicProgress
    if (team || progress.stage === 'closed') return false
    if (cmd.kind === 'edit' || cmd.kind === 'withdraw') return progress.allowedActions.includes('reply')
      && cmd.message.visibility === 'public' && cmd.message.authorKind === 'reporter'
    return (cmd.kind === 'reply' || cmd.kind === 'supplement') && progress.allowedActions.includes(cmd.kind)
  }
  if (t.sourceKind !== 'builtin') {
    return (t.sourceKind === 'jira' || t.sourceKind === 'gitlab') && cmd.kind === 'reply'
      && !!t.source && !!t.sourceRevision && t.source.sourceRevision === t.sourceRevision
      && ['open', 'reopened'].includes(t.sourceState) && t.progress !== 'completed'
      && t.control === 'active' && t.allowedActions.includes('reply')
  }
  const allowed = (action: Ticket['allowedActions'][number]) => t.allowedActions.includes(action)
  if (cmd.kind === 'reopen') return team && t.sourceState === 'closed' && allowed('reopen')
  if (!['open', 'reopened'].includes(t.sourceState) || t.progress === 'completed') return false
  switch (cmd.kind) {
    case 'request_confirmation': return team && !t.workflowVersionId && allowed(cmd.kind)
    case 'pause': return team && allowed(cmd.kind) && t.control === 'active'
    case 'guide':
    case 'return_ai':
      return team && allowed(cmd.kind) && dispatchSettled(t) && (cmd.kind === 'guide'
        ? t.control === 'active' || t.control === 'awaiting_human'
        : t.control === 'paused' || t.control === 'manual_takeover')
    case 'edit':
    case 'withdraw':
      return allowed('reply') && (team ? cmd.message.authorKind === 'team'
        : cmd.message.visibility === 'public' && cmd.message.authorKind === 'reporter')
    case 'reply':
    case 'supplement': return allowed(cmd.kind)
    case 'draft':
    case 'publish': return team && allowed('reply') && (!cmd.draft || !draftBlocked(t, cmd.draft))
    case 'internal':
    case 'discard': return team && allowed('reply')
    default: return team && allowed(cmd.kind)
  }
}

type PrivatePages = {
  drafts: Schema['ReportingDraftPage']
  attachments: Schema['ReportingAttachmentPage']
  handoffs: Schema['ReportingHandoffPage']
}
export function privateRows<K extends keyof PrivatePages>(
  request: WorkspaceRequest, ticketId: string, signal: AbortSignal, resource: K,
) {
  return readAll<PrivatePages[K]['items'][number]>(request, '/tickets/' + id(ticketId) + '/' + resource, signal)
}

export type Input = { body: string; attachmentIds: string[]; assigneeId: string; checked: boolean }

function operation(cmd: Write, input: Input): [string, Options] {
  const { body, attachmentIds, assigneeId, checked } = input
  const action = cmd.kind
  switch (action) {
    case 'reply':
    case 'internal':
      return ['/messages', { expected: 202, body: { body, attachmentIds, visibility: action === 'reply' ? 'public' : 'internal' } }]
    case 'supplement': return ['/supplements', { expected: 202, body: { body, attachmentIds } }]
    case 'edit':
    case 'withdraw':
      return ['/messages/' + id(cmd.message.commentId), action === 'edit'
        ? { method: 'PATCH', body: { body } } : { method: 'DELETE' }]
    case 'draft':
      return [cmd.draft ? '/drafts/' + id(cmd.draft.draftId) : '/drafts',
        { method: cmd.draft ? 'PUT' : 'POST', body: { body, attachmentIds } }]
    case 'publish':
    case 'discard':
      return ['/drafts/' + id(cmd.draft.draftId) + '/actions', { body: { action } }]
    default: {
      const control: Schema['Control'] = action === 'request_confirmation' ? { action, body, preventAutoClose: checked }
        : action === 'guide' ? { action, body }
        : action === 'handoff' ? { action, assigneeId: id(assigneeId), body }
        : action === 'assign' ? { action, assigneeId: id(assigneeId) }
        : action === 'share' ? { action, shared: checked } : { action }
      return ['/actions', { expected: 202, body: control }]
    }
  }
}

// A lost response may follow a committed write. Only replay this exact snapshot.
export function prepare(request: WorkspaceRequest, ticket: Ticket | Schema['PublicTicket'], team: boolean, match: string,
  cmd: Write, input: Input, signal: AbortSignal) {
  if (('sourceKind' in ticket && ticket.sourceKind !== 'builtin') || !permitted(ticket, team, cmd)) throw new ApiError(403)
  if (!/^"[^"\s]+"$/.test(match)) throw new ApiError(428)
  const [suffix, options] = operation(cmd, input)
  const path = '/tickets/' + id(ticket.ticketId) + suffix
  const key = crypto.randomUUID()
  const revision = () => 'publicProgress' in ticket ? ticket.updatedAt :
    JSON.stringify([ticket.inputRevision, ticket.sourceRevision, ticket.controlVersion, ticket.round])
  const before = revision()
  function checkCurrent() {
    signal.throwIfAborted()
    if (revision() !== before || !permitted(ticket, team, cmd)) throw new ApiError(409)
  }
  return async () => {
    checkCurrent()
    const { data } = await request<Schema['ReportingReceipt'] | Schema['ActionReceipt']>(path,
      { method: 'POST', ...options, match, key, signal })
    checkCurrent()
    if ('ticketId' in data && data.ticketId !== ticket.ticketId) throw new ApiError(403)
    if (!uuid.test(data.operationId) || (options.expected === 202
      ? !('ticketId' in data) || !['accepted', 'stopping', 'reconciling'].includes(data.state)
      : data.state !== 'recorded')) throw new ApiError(409)
    return data.state
  }
}

// External writes have no retry path. Only the original operation can be reconciled.
export async function postExternal(send: WorkspaceRequest, ticket: Ticket, match: string, body: string, signal: AbortSignal) {
  signal.throwIfAborted()
  if (ticket.sourceKind === 'builtin' || !permitted(ticket, false, { kind: 'reply' })) throw new ApiError(403)
  if (!/^"[\x21\x23-\x7e]+"$/.test(match)) throw new ApiError(428)
  if (!body.trim()) throw new ApiError(400)
  const { data } = await send<Schema['ActionReceipt']>('/tickets/' + id(ticket.ticketId) + '/messages', {
    method: 'POST', body: { visibility: 'public', body }, match, expected: 202, signal,
  })
  signal.throwIfAborted()
  if (data.ticketId !== ticket.ticketId) throw new ApiError(403)
  if (!uuid.test(data.operationId) || !['accepted', 'reconciling'].includes(data.state)) throw new ApiError(409)
  return data.operationId
}

export async function commentStatus(send: WorkspaceRequest, ticketId: string, operationId: string,
  signal: AbortSignal, reconcile: boolean) {
  const path = '/operations/' + id(operationId)
  function check(data: Schema['OperationReceipt']) {
    signal.throwIfAborted()
    if (data.ticketId !== ticketId || data.operationId !== operationId || data.action !== 'postMessage')
      throw new ApiError(403)
    return data.state
  }
  signal.throwIfAborted()
  const { data, etag } = await send<Schema['OperationReceipt']>(path, { signal })
  const state = check(data)
  if (!reconcile || state !== 'reconciling') return state
  if (!/^"[\x21\x23-\x7e]+"$/.test(etag)) throw new ApiError(428)
  const result = await send<Schema['OperationReceipt']>(path + '/reconcile', {
    method: 'POST', body: { reason: '核對來源原單的公開留言' }, expected: 202, match: etag, signal,
  })
  return check(result.data)
}
