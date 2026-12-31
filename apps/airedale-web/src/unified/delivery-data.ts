import { ApiError, id, type Schema } from './api.ts'
import { sameTicket, sameVersion, workflow } from './work-data.ts'
import type { PageContext } from './views.ts'

export type View = Schema['DeliveryView']
export type Row = Schema['DeliveryRow']
export type Step = Schema['DeliveryStep']
export type Gate = Schema['DeliveryDecision']['gate']
export const itemId = (r: Row) => r.target.expected.current.workItemId
export const keyOf = (r: Row) => itemId(r) + '/' + r.target.repositoryId
export const strong = /^"[\x21\x23-\x7e]+"$/
export const digest = /^sha256:[a-f0-9]{64}$/

export async function readDelivery(ctx: PageContext, ticket: Schema['TicketDetail'], signal: AbortSignal) {
  signal.throwIfAborted()
  const response = await ctx.request<View>('/tickets/' + id(ticket.ticketId) + '/deliveries', { signal })
  signal.throwIfAborted()
  const v = response.data
  if (v.ticket.ticketId !== ticket.ticketId) throw new ApiError(403)
  if (!strong.test(response.etag) || !sameTicket(v.ticket, workflow(ticket)) || !Number.isSafeInteger(v.revision)
    || v.revision < 1 || !!v.planId !== !!v.rows.length || (!v.planId && v.development !== 'unplanned')
    || new Set(v.rows.map(keyOf)).size !== v.rows.length) throw new ApiError(412)
  for (const row of v.rows) {
    const { expected, repositoryId } = row.target
    const card = ticket.workItems?.find(c => c.current.workItemId === itemId(row))
    if (!card || card.workspaceId !== ctx.workspace.workspaceId || !sameTicket(expected.ticket, v.ticket)
      || !sameVersion(expected.current, card.current)) throw new ApiError(412)
    if (row.history.some(h => h.planId !== v.planId || h.repositoryId !== repositoryId ||
      h.expected.ticket.ticketId !== ticket.ticketId || h.expected.current.workItemId !== itemId(row))) throw new ApiError(403)
  }
  if (v.requests.some(({ request: r }) => r.expected.ticket.ticketId !== ticket.ticketId || r.planId !== v.planId ||
    !v.rows.some(row => itemId(row) === r.expected.current.workItemId && row.target.repositoryId === r.repositoryId))
    || v.decisions.some(d => d.request.ticket.ticketId !== ticket.ticketId || d.request.planId !== v.planId)
    || v.gaps.some(g => !v.rows.some(r => itemId(r) === g.workItemId && r.target.repositoryId === g.repositoryId)))
    throw new ApiError(403)
  return response
}

export function sameStep(a: Step, b: Step) {
  if (a.action !== b.action) return false
  if ('operationId' in a) return 'operationId' in b && a.operationId === b.operationId
  if ('environmentId' in a) return 'environmentId' in b && a.environmentId === b.environmentId && a.tier === b.tier
  return true
}

export function allowedSteps(v: View, r: Row) {
  const c = r.copy
  const unresolved = v.requests.filter(q => q.state === 'sent_unknown' && q.request.repositoryId === r.target.repositoryId
    && q.request.expected.current.workItemId === itemId(r))
  return r.allowedActions.filter(s => {
    if (r.state === 'sent_unknown') return s.action === 'reconcile' && s.operationId === r.unknownOperationId
    if (unresolved.length) return s.action === 'reconcile' && unresolved.some(q => q.receipt.operationId === s.operationId)
    if (s.action === 'reconcile') return v.decisions.some(({ request: { gate }, receipt }) =>
      gate.kind !== 'plan' && gate.workItemId === itemId(r) && gate.repositoryId === r.target.repositoryId &&
      receipt.operationId === s.operationId) || v.requests.some(q => q.receipt.operationId === s.operationId &&
        q.request.repositoryId === r.target.repositoryId && q.request.expected.current.workItemId === itemId(r))
    if (s.action === 'cleanup') return v.acceptance === 'accepted' && c?.cleanupAllowed && c.ownership === 'dedicated'
      && c.changes === 'clean' && c.capacity === 'released' && c.phase === 'expired' && !!c.retainUntil
      && Date.parse(c.retainUntil) <= Date.now() && !v.requests.some(q => ['pending', 'sent_unknown'].includes(q.state))
    if ('environmentId' in s) return ['deploy', 'verify'].includes(s.action) && r.environments.some(e =>
      e.environmentId === s.environmentId && e.tier !== 'production' && e.tier === s.tier && e.gate !== 'human_execution')
    return ['provision', 'modify', 'test', 'commit', 'push_branch', 'open_request', 'build', 'release_capacity'].includes(s.action)
  })
}

function verifiedRow(r: Row) {
  const { git, ci, target, environments } = r
  if (r.state !== 'verified' || !r.history.length || !ci || !git || ci.build !== 'passed' || ci.tests !== 'passed' ||
    !digest.test(ci.artifactDigest ?? '') || git.mergeCommit !== ci.commit || git.conflict !== 'clear' ||
    git.review !== 'passed' || git.tests !== 'passed' || git.dependencyTests !== 'passed') return false
  return environments.length === target.environmentIds.length && !!target.environmentIds.length &&
    target.environmentIds.every(id => environments.some(e =>
      e.environmentId === id && e.buildId === ci.buildId && e.deployedDigest === ci.artifactDigest &&
      !!e.deploymentId && !!e.executedBy && e.deployment === 'passed' && e.versionCheck === 'passed' &&
      e.verification === 'passed' && !!e.proofId && (!e.fingerprintRequired || digest.test(e.schemaFingerprint ?? '')) &&
      (e.gate === 'automatic' || !!e.approvalReceiptId) && (e.gate !== 'human_execution' || e.executedBy.kind === 'human') &&
      (e.tier !== 'uat' || e.gate === 'human_approval') && (e.tier !== 'production' || e.gate === 'human_execution')))
}

export function ready(v: View) {
  return v.canInvite && v.delivery === 'verified' && v.development === 'complete' && v.source === 'open'
    && v.acceptance === 'pending' && !v.gaps.length && digest.test(v.deploymentDigest ?? '') && digest.test(v.evidenceDigest ?? '')
    && v.decisions.some(d => d.request.gate.kind === 'plan' && d.request.decision === 'approve')
    && !v.requests.some(q => q.state === 'sent_unknown') && !!v.rows.length && v.rows.every(verifiedRow)
}
