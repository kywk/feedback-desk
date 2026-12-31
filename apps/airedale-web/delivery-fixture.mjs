import { randomUUIDv7 as id } from 'node:crypto'

export const receipt = () => ({ operationId: id(), receiptId: id(), eventId: id(), state: 'recorded' })
export function project(workspaceId = id()) {
  const at = '2026-12-31T00:00:00Z'
  const ticket = { ticketId: id(), inputRevision: 'i1', sourceRevision: '1', controlVersion: 1, round: 1, workflowVersionId: id() }
  const human = { kind: 'human', principalId: id() }
  const agent = { kind: 'agent', acceptanceReceiptId: id(), leaseId: id(), runRevision: 3, memoryVersionIds: [id()],
    reservation: { runId: id(), attemptId: id(), instanceId: id(), reservationId: id(), key: { connectionId: id(), bindingVersion: 1 },
      skillVersionIds: [id()], ruleVersionIds: [id()], contextVersionId: id() } }
  const digest = 'sha256:' + 'a'.repeat(64), planId = id()
  const envs = ['sit', 'uat', 'production'].map((tier, i) => ({ tier, environmentId: id(),
    gate: ['automatic', 'human_approval', 'human_execution'][i] }))
  const workItems = ['member-web', 'member-api', 'member-db'].map((title, i) => ({
    workspaceId, ticket, title, displayKey: 'MEM-101-' + (i + 1), priority: 'P1', summary: title,
    current: { workItemId: id(), controlVersion: 1, inputRevision: 'i1',
      visit: { visitId: id(), nodeId: 'work', sequence: 1, enteredAt: at } },
    nextStep: '人工核對', processor: 'human', state: 'human_running', warnings: [],
    dependencies: { mode: 'all', itemIds: [] }, nextSteps: [], allowedActions: [], updatedAt: at,
  }))
  const detail = { ...ticket, displayKey: 'MEM-101', summary: '三庫交付', control: 'active', progress: 'manual',
    waitingFor: 'team', nextStep: '核對交付', allowedActions: ['request_confirmation'], unread: false, updatedAt: at,
    sourceKind: 'builtin', sourceState: 'open', original: { summary: 'MEM-101', description: '合成三庫' },
    attachmentCount: 0, tasks: [], timeline: [], workItems, delivery: {
      development: 'completed', delivery: 'pending', verification: 'pending', acceptance: 'not_requested' } }
  const rows = workItems.map(({ current }, i) => {
    const expected = { ticket, current }, repositoryId = id(), scopeIds = [id()]
    const ci = { buildId: id(), commit: '2'.repeat(40), build: 'passed', tests: 'passed', artifactDigest: digest }
    const git = { diffDigest: digest, actualScopeIds: scopeIds, conflict: 'clear', review: 'passed', tests: 'passed',
      dependencyTests: 'passed', commit: '3'.repeat(40), requestId: id(), requestKind: 'mr', mergedBy: human.principalId,
      mergeCommit: ci.commit }
    const target = { expected, repositoryId, ruleVersion: 1, baseCommit: '1'.repeat(40), scopeIds,
      isolation: ['worktree', 'clone', 'remote_copy'][i], executor: ['local', 'container', 'remote'][i],
      locationId: id(), overlap: i === 2 ? 'exclusive' : 'queue', environmentIds: envs.map(e => e.environmentId), dependsOn: [] }
    const history = [{ synthetic: true, planId, expected, repositoryId, actor: i ? human : agent, operationId: id(),
      adapterReceiptId: id(), sequence: 1, observedAt: at, result: 'observed', ci, git }]
    return { target, history, allowedActions: [], state: 'verified', ci, git,
      environments: envs.map((e, j) => ({ ...e, fingerprintRequired: i === 2 && !j,
        ...(i === 2 && !j && { schemaFingerprint: digest }), ...(j && { approvalReceiptId: id() }),
        deploymentId: id(), proofId: id(), executedBy: human, deployedDigest: digest, buildId: ci.buildId,
        deployment: 'passed', versionCheck: 'passed', verification: 'passed' })) }
  })
  const request = { synthetic: true, ticket, planId, evidenceDigest: digest, decision: 'approve', confirmed: true, gate: { kind: 'plan' } }
  const view = { ticket, revision: 3, planId, requirementVersionId: id(), evidenceDigest: digest,
    deploymentDigest: 'sha256:' + 'b'.repeat(64), development: 'complete', delivery: 'verified', acceptance: 'pending',
    source: 'open', canInvite: true, rows, gaps: [], requests: [], decisions: [{ request, receipt: receipt(),
      reviewerId: human.principalId, decidedAt: at }] }
  const blocked = structuredClone(view)
  const [web, api, db] = blocked.rows
  Object.assign(blocked, { revision: 2, canInvite: false, delivery: 'blocked', gaps: [
    { repositoryId: db.target.repositoryId, workItemId: db.target.expected.current.workItemId,
      environmentId: envs[0].environmentId, tab: 'ci_cd', reason: 'fingerprint' },
  ] })
  db.state = 'blocked'
  delete db.environments[0].schemaFingerprint
  db.environments[0].verification = 'pending'
  db.environments.splice(1, 2, ...envs.slice(1).map(e => ({ ...e, fingerprintRequired: false, deployment: 'pending',
    versionCheck: 'pending', verification: 'pending' })))
  const operationId = web.history[0].operationId
  Object.assign(web, { state: 'sent_unknown', unknownOperationId: operationId, allowedActions: [{ action: 'reconcile', operationId }],
    copy: { copyId: id(), branch: 'task/MEM-101-web', ownership: 'dedicated', changes: 'uncommitted',
      phase: 'waiting', capacity: 'released', cleanupAllowed: false } })
  web.history[0].result = 'sent_unknown'
  blocked.requests.push({ request: { synthetic: true, planId, expected: web.target.expected,
    repositoryId: web.target.repositoryId, step: { action: 'build' } }, actor: agent, requestedAt: at,
    receipt: { ...receipt(), operationId }, state: 'sent_unknown' })
  api.state = 'failed'
  api.history[0].result = 'failed'
  api.history[0].diagnosticId = id()
  return { workspaceId, detail, view, blocked, envs }
}
