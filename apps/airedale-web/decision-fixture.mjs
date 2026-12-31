import { randomUUIDv7 as uuid } from 'node:crypto'

export function example(workspaceId = uuid(), voter = uuid()) {
  const at = '2026-12-31T01:00:00Z', runId = uuid(), blocked = uuid()
  const ticket = { ticketId: uuid(), workflowVersionId: uuid(), inputRevision: 'i1', sourceRevision: '1', controlVersion: 1, round: 1 }
  const current = { workItemId: uuid(), inputRevision: 'i1', controlVersion: 1,
    visit: { nodeId: 'dba', visitId: uuid(), sequence: 1, enteredAt: at } }
  const ref = { decisionId: uuid(), revision: 2, round: 1 }
  const summary = { workspaceId, ref, current, kind: 'approval', urgency: 'high', openedAt: at, dueAt: at, overdue: true,
    scope: 'item', blockedItemIds: [blocked], runId, state: 'pending' }
  const owner = { type: 'person', id: voter }, other = uuid()
  const policy = { kind: 'approval', owner, fallbackGroupId: uuid(), calendarId: uuid(), dueMinutes: 60,
    reminderMinutes: [30], escalations: [{ afterMinutes: 60, target: { type: 'workspace_admin' } }],
    approval: { mode: 'quorum', targets: [owner, { type: 'person', id: other }], minimum: 2,
      independentReview: true, prohibitSelfApproval: true, requiredEvidence: ['測試'] } }
  const binding = { decision: ref, ticket, current, results: [], policyVersionId: uuid(),
    repositoryBases: [{ repositoryId: uuid(), baseRevision: 'abc' }], scope: '資料欄位' }
  const help = { question: '欄位是否必填？', background: '合成資料', suggestion: '允許空值', options: ['必填', '選填'],
    impact: '後端等待', evidenceIds: [uuid()], waitingItemIds: [blocked] }
  const detail = { summary, policy, binding, help, sourceNodeId: 'dba', assignee: owner, escalationLevel: 1, stops: [],
    missingEvidence: [], approval: { proposerId: uuid(), eligibleIds: [other, voter], approvedBy: [other], remaining: 1,
      independentReviewPending: true }, allowedActions: ['approve', 'return', 'request_evidence'], nextStep: 'wait' }
  const item = { workspaceId, ticket, current, displayKey: 'QA-DBA', title: '資料庫', processor: 'human', state: 'waiting_approval',
    warnings: [], nextSteps: [], allowedActions: [], priority: 'P1', summary: '查核', waitingReason: '等待核准', nextStep: '核准',
    dependencies: { mode: 'all', itemIds: [] }, updatedAt: at,
    detail: { runs: [{ runId, visitId: current.visit.visitId, processor: 'human', startedAt: at, actor: '合成工程師' }],
      pendingDecisions: [summary], requirements: '資料欄位', acceptanceCriteria: '核對證據', results: [], decisions: [] } }
  const receipt = { state: 'recorded', receiptId: uuid(), operationId: uuid(), eventId: uuid() }
  const row = { decision: summary, ticketId: ticket.ticketId, kind: 'review', reason: '確認欄位', background: help.background,
    impact: help.impact, suggestion: help.suggestion, risk: '高' }
  return { voter, detail, item, receipt, row, summary, binding, policy }
}
