import { randomUUIDv7 as uuid } from 'node:crypto'
import { sample } from './run-fixture.mjs'

export function scenario(workspaceId = uuid(), userId = uuid()) {
  const x = sample(workspaceId, userId)
  const { run, runId, reservation, receipt } = x
  const { attemptId, reservationId } = reservation
  const versionId = uuid(), contextVersionId = uuid(), proposalVersionId = uuid()
  Object.assign(reservation, { ruleVersionIds: [versionId], contextVersionId })
  const source = { kind: 'directory', sourceId: uuid(), version: 'abc' }
  const createdAt = new Date().toISOString()
  const allocation = { rules: 15, roleSkills: 15, task: 25, memory: 20, artifacts: 20, reserve: 5 }
  const budget = { nodeId: 'dba', limit: 100, allocation }
  const rules = { revision: 2, versions: [{ versionId, scope: { layer: 'workspace' }, state: 'pending', mandatory: true,
    markdown: '合成原文', createdAt }], repositoryRules: [{ source, markdown: '目錄規範' }], budgets: [budget] }
  const preview = { previewId: uuid(), expiresAt: new Date(Date.now() + 60000).toISOString(), applicable: true,
    ruleVersionIds: [], repositoryRules: [source], conflicts: [], affectedNodes: ['dba'], affectedWorkItemIds: [], receipt }
  const proposal = { proposalVersionId, revision: 3, state: 'pending', createdAt, reviews: [], impacts: [runId],
    proposal: { change: { action: 'add', markdown: '待審原文' }, category: 'decision', scope: 'workspace',
      expected: run.context, runId, evidence: [source], reason: '合成理由', conflicts: [], openQuestions: ['尚待驗證'] } }
  const memory = { view: 'review', revision: 3, matches: [], proposals: [proposal], history: [] }
  const snapshot = { versionId: contextVersionId, revision: 1, capturedAt: createdAt, attemptId, reservationId,
    expected: run.context, budget, used: { ...allocation, rules: 10 }, totalTokens: 95, state: 'ready', blockers: [],
    entries: [{ status: 'loaded', category: 'rules', source, tokens: 10, required: true, summary: '合成摘要' },
      { status: 'excluded', reason: 'pending' }] }
  const history = { runId, versions: [snapshot, { ...snapshot, revision: 2, versionId: uuid(),
    state: 'blocked', blockers: ['required_overflow'] }] }
  const handoff = { runId, attemptId, expected: run.context, status: 'empty' }
  const outcome = { versionId: uuid(), revision: 4, receipt }
  return { ...x, rules, preview, memory, history, handoff, outcome, source, workspaceId, userId }
}
