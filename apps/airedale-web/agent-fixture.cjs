const { randomUUIDv7: uuid } = require('node:crypto')

module.exports = function fixture(workspaceId = uuid()) {
  const receipt = { state: 'recorded', eventId: uuid(), operationId: uuid(), receiptId: uuid() }
  const key = { connectionId: uuid(), bindingVersion: 3 }
  const now = new Date().toISOString()
  const catalog = { key, adapter: { channel: 'bridge', handshake: 'pull', heartbeat: true, query: false,
    dynamicSkills: false, cancel: false, subscribe: false }, state: 'ready', lastSuccessAt: now,
    validUntil: new Date(Date.now() + 60000).toISOString() }
  const roles = ['engineer'], nodeId = 'work'
  const definitions = ['RD-01', 'RD-02'].map(name => ({ definitionId: uuid(), name, roles,
    scope: 'workspace', approval: 'approved' }))
  const skill = { skillVersionId: uuid(), review: 'approved', reviewEvidenceId: uuid(), enabled: true,
    draft: { name: '比對', skillKey: 'compare', purpose: '合成資料', version: '1', source: 'external', sourceRef: 'fixture',
      instructions: '# 檢查\n合成輸入', references: ['ref'], scripts: [], tools: [], capabilities: [], roles,
      stages: [nodeId], expectedInput: 'diff', expectedOutput: 'summary' },
    compatibleInstanceIds: [], usedByDefinitionIds: [], workflowVersionIds: [] }
  const skillVersionIds = [skill.skillVersionId]
  const instances = definitions.map(({ definitionId }, i) => ({ definitionId, instanceId: uuid(), key, status: 'online',
    capacity: 2, reserved: 0, installedSkillVersionIds: i ? [] : skillVersionIds, capabilities: [], tools: [], priority: i }))
  skill.compatibleInstanceIds.push(instances[0].instanceId)
  const eligibility = instances.map(({ instanceId }, i) => ({ instanceId, nodeId, eligible: !i,
    reasons: i ? ['missing_skill'] : [], missingSkillVersionIds: i ? skillVersionIds : [] }))
  const stage = { nodeId, roles, skillVersionIds, mode: 'hybrid', autoReassign: false, timeoutSeconds: 90,
    maxRetries: 1, delegation: 'L2', maxDepth: 2, definitionId: definitions[1].definitionId }
  const resources = { synthetic: true, draftRevision: 3, roles: [{ key: roles[0], name: '工程師', capabilities: [], tools: [] }],
    instances, definitions, catalogs: [catalog], stages: [stage], eligibility, policy: { strategy: 'default',
      organizationConcurrency: 5, organizationCostMicros: 800, workspaceConcurrency: 2, workspaceTokens: 400,
      workspaceCostMicros: 300, itemSeconds: 60, itemCostMicros: 20 } }
  const ticket = { ticketId: uuid(), workflowVersionId: uuid(), sourceRevision: '1', inputRevision: 'i1', round: 1, controlVersion: 1 }
  const current = { workItemId: uuid(), inputRevision: 'i1', controlVersion: 1,
    visit: { visitId: uuid(), nodeId, sequence: 1, enteredAt: now } }
  const item = { workspaceId, ticket, current, displayKey: 'QA-0-A', title: '合成派工', priority: 'P1', summary: '比對',
    nextStep: '等待代理', processor: 'ai', state: 'waiting_agent', warnings: [], dependencies: { mode: 'all', itemIds: [] },
    nextSteps: [], allowedActions: [], updatedAt: now }
  const view = { synthetic: true, context: { ticket, current }, candidates: eligibility }
  const reservation = { runId: uuid(), attemptId: uuid(), reservationId: uuid(), instanceId: instances[0].instanceId, key, skillVersionIds }
  const impact = { previewId: uuid(), expiresAt: catalog.validUntil, affectedNodes: [nodeId], candidates: eligibility,
    affectedWorkItemIds: [current.workItemId], lostCapabilities: ['legacy-tool'], receipt }
  return { resources, skill, impact, receipt, view, item, reservation }
}
