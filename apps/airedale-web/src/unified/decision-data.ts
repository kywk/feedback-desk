import { ApiError, id, type Schema } from './api.ts'
import { checkResult, incomplete, post, readCard, sameTicket, sameVersion, uncertain, type Snapshot } from './work-data.ts'
import type { PageContext } from './views.ts'

export const kinds = { clarification: '釐清', decision: '決策', approval: '核准', review: '審查', assistance: '協助',
  takeover: '接手', acceptance: '驗收', memory: '記憶提案', exception: '異常' }
export const modes = { single: '指定一人', any: '任一人', all: '全員', quorum: '至少指定人數', sequential: '依序' }
export const targets = { person: '指定人員', group: '群組', role: '角色', repository_maintainer: '程式庫維護者',
  ticket_owner: '工單負責人', item_owner: '工作項目負責人', agent_owner: 'Agent 所屬工程師', reporter: '提單人', workspace_admin: '工作區管理員' }
export const labels = { help: '求助', assign: '指派', choose: '選擇方案', answer: '自訂答覆', supplement: '補件',
  request_evidence: '要求更多證據', takeover: '接手本卡', return_ai: '交回 AI', resume: '重啟暫停項目',
  reconcile: '查核對帳', approve: '核准', reject: '拒絕', return: '退回修正' }
export type Detail = Schema['DecisionDetail']
export type Summary = Detail['summary']
export type Action = Detail['allowedActions'][number]
export type Target = Schema['DecisionTarget']
export type Review = { detail: Detail; etag: string; card?: Snapshot; runPending?: boolean }
export const draft = () => ({ reason: '', option: '', evidence: '', assignee: { type: 'item_owner' } as Target })

function verify(ctx: PageContext) {
  ctx.signal.throwIfAborted()
  if (ctx.principal.kind !== 'human' || ctx.principal.workspaceId !== ctx.workspace.workspaceId ||
    ctx.principal.organizationId !== ctx.workspace.organizationId || ctx.workspace.state !== 'active' || !ctx.allowed.has(ctx.page) ||
    !ctx.workspace.roles.some(r => r === 'developer' || r === 'reviewer')) throw new ApiError(403)
}
export type DecisionOrigin = Pick<Summary, 'workspaceId' | 'current' | 'ref'>
export async function inspect(ctx: PageContext, ticketId: string, summary: DecisionOrigin, signal: AbortSignal): Promise<Review> {
  verify(ctx)
  signal.throwIfAborted()
  if (summary.workspaceId !== ctx.workspace.workspaceId) throw new ApiError(403)
  const { data: detail, etag } = await ctx.request<Detail>('/decisions/' + id(summary.ref.decisionId), { signal })
  signal.throwIfAborted()
  verify(ctx)
  const { binding: b, summary: s } = detail
  if (s.workspaceId !== summary.workspaceId || b.ticket.ticketId !== ticketId ||
      s.ref.decisionId !== summary.ref.decisionId || b.decision.decisionId !== s.ref.decisionId ||
      s.current.workItemId !== summary.current.workItemId) throw new ApiError(403)
  if (s.ref.round !== b.decision.round || s.ref.revision !== b.decision.revision ||
      !sameVersion(s.current, b.current)) throw new ApiError(412)
  const card = ctx.allowed.has('board') ?
    await readCard(ctx, b.current.workItemId, signal) : undefined
  verify(ctx)
  if (card && (!sameTicket(b.ticket, card.item.ticket) || !sameVersion(b.current, card.item.current))) throw new ApiError(412)
  return { detail, etag, card }
}
export function checking({ detail: d, card, runPending }: Review) {
  return !!runPending || d.summary.state === 'checking' || d.nextStep === 'check_stop' || d.stops.some(incomplete) || !!card && uncertain(card.item)
}
function voteAction(d: Detail, a: Action) {
  if (a === 'approve' || a === 'reject' || a === 'return' || a === 'request_evidence' && d.approval) return a
}
export function available(ctx: PageContext, review: Review) {
  const { detail: d, card } = review
  const voter = ctx.principal.userId, rule = d.policy.approval, status = d.approval
  return d.allowedActions.filter(a => {
    if (!['checking', 'pending'].includes(d.summary.state) || checking(review) && a !== 'reconcile') return false
    if (voteAction(d, a)) {
      if (!rule || !status || !status.eligibleIds.includes(voter) || status.approvedBy.includes(voter) ||
          rule.mode === 'sequential' && status.nextVoterId !== voter) return false
      if (d.missingEvidence.length && (a === 'approve' || a === 'reject')) return false
      return a !== 'approve' || !(rule.prohibitSelfApproval && status.proposerId === voter)
    }
    return !!card && ctx.workspace.roles.includes('developer') &&
      [...card.item.allowedActions, ...card.item.decisionActions ?? []].some(x => x === a)
  })
}
export async function submit(ctx: PageContext, previous: Review, action: Action, input: ReturnType<typeof draft>, signal: AbortSignal) {
  const { binding, summary } = previous.detail
  if (!/^"[^"\s]+"$/.test(previous.etag)) throw new ApiError(428)
  const latest = await inspect(ctx, binding.ticket.ticketId, summary, signal)
  if (previous.etag !== latest.etag || previous.card?.etag !== latest.card?.etag ||
    JSON.stringify(binding) !== JSON.stringify(latest.detail.binding)) throw new ApiError(412)
  if (!available(ctx, previous).includes(action) || !available(ctx, latest).includes(action)) throw new ApiError(403)
  const reason = input.reason.trim(), decision = binding.decision
  if (!reason && action !== 'choose' && action !== 'assign') throw new ApiError(400)
  const vote = voteAction(latest.detail, action)
  if (vote) {
    const body: Schema['DecisionVote'] = { vote, expected: binding, reason }
    const result = await post<Schema['DecisionVoteResult']>(ctx.request, '/decisions/' + id(decision.decisionId) + '/votes',
      latest.etag, body, 200, signal)
    const d = result.decision
    if (result.receipt.state !== 'recorded' || d.summary.ref.decisionId !== decision.decisionId ||
      d.summary.workspaceId !== ctx.workspace.workspaceId || d.binding.ticket.ticketId !== binding.ticket.ticketId) throw new ApiError(403)
    return result
  }
  if (action === 'approve' || action === 'reject' || action === 'return') throw new ApiError(403)
  if (!latest.card || action === 'choose' && !latest.detail.help.options.includes(input.option)) throw new ApiError(412)
  const { item, etag } = latest.card
  const base = { ticket: item.ticket, expected: item.current, decision }
  const body: Schema['WorkItemAction'] | Schema['WorkItemDecisionAction'] =
    action === 'choose' ? { ...base, action, option: input.option } :
    action === 'answer' ? { ...base, action, answer: reason } :
    action === 'assign' ? { ...base, action, assignee: input.assignee } :
    action === 'supplement' || action === 'request_evidence' ? { ...base, action, reason,
      evidenceIds: [...new Set(input.evidence.split(/[,，\s]+/).filter(Boolean).map(id))] } : { ...base, action, reason }
  const result = await post<Schema['WorkItemResult']>(ctx.request, '/work-items/' + id(item.current.workItemId) + '/actions', etag, body, 200, signal)
  checkResult(ctx, result, item.ticket.ticketId, item.current.workItemId)
  return result
}
