import { AccessError, type Detail, type Schema } from './api.ts'

export type TicketCandidate = {
  definitionId: string, name: string, role: string, phase: string, policyVersion: number, dataLevel: string, mode: string
}
type Provider = { kind?: string, grantId: string, protocol: string }
type Definition = { targetAlias?: string, role: string, providerId: string, instructionRevision: number, capabilities: string[] }
type Pairing = { instanceName: string, concurrency: number }
export type Registry = {
  providers: (Provider & { id: string, kind: string, enabled: boolean })[]
  definitions: (Definition & { id: string })[]
  instances: (Pairing & { id: string, definitionId: string, state: string, version: number, lastSeenAt: string | null })[]
}
export type Policy = {
  enabled: boolean, mode: string, maxRounds: number, questionsPerRound: number, autoScore: number,
  maxRisk: number, maxAttempts: number, minutes: number, maxParallel: number, tokenBudget: number,
  costLimit: string, routes: { role: string, priority: number, definitionId: string, enabled: boolean }[]
}
export type Repository = {
  repositoryId: string, ruleVersion: number,
  config: {
    name: string, mode: string, locator: string, grantId?: string, instanceId?: string,
    baseBranch: string, purpose: string, stack: string[], dependencies: string[],
    rules: { action: string, effect: string, pathPattern: string, riskFloor: number,
      sources: string[], modules: string[], keywords: string[] }[]
  }
}
export type Analysis = {
  ticketId: string, inputRevision: string, sourceRevision: string, policyRevision?: string,
  mode: string, capabilities: string[], gaps: string[], deliveredRounds: number,
  pm?: { classification: string, summary: string, nextAction: string, questions: string[],
    evidenceRefs: string[], delivery?: { state: string, operationId: string, receiptRef?: string } },
  rd?: { summary: string, decision: string, risk: string, total: number, independentReview: boolean,
    repositories: string[], gaps: string[], proposedChanges: string[], verificationPlan: string[],
    acceptanceCriteria: string[], assessment: Record<string, { score: number, reason: string, evidence_refs: string[] }> },
  plan?: { planId: string, planRevision: string, digest: string, scope: string, strategy: string,
    verification: string, acceptance: string, targets: { repositoryId: string, allowedPaths: string[],
      ruleVersion: number, baseCommit: string, deployOrder: number }[] },
  history: { review: { action: string, planRevision: string, policyRevision: string, reason: string },
    inputRevision: string, decidedAt: string, effective: boolean, reviewerId: string }[]
}

function checkContent(data: unknown) {
  const unsafe = /bearer\s+|(?:password|credential|secret|api[-_ ]?key|token|配對碼|密碼)\s*[:=]|PRIVATE KEY|\beyJ[\w-]+\.[\w-]+\.[\w-]+|:\/\/[^/\s]*@|\bsk-[\w-]{12,}/i
  JSON.stringify(data, (key, value) => {
    if (/password|credential|secret|api[-_]?key|authorization|token$|^code$|pairingCode|^raw|^__v_|privateKey|cookie/i.test(key) ||
        (typeof value === 'string' && unsafe.test(value))) throw new AccessError(422)
    return value
  })
}

function validateRepository(c: Repository['config']) {
  const valid = c.mode === 'remote' ? /^(https|ssh):\/\/[^/@?#\s]+\/[^?#\s]+$/.test(c.locator) && c.grantId && !c.instanceId
    : c.mode === 'local' ? /^\/.+/.test(c.locator) && !c.locator.split('/').includes('..') && !c.grantId && !c.instanceId
    : c.mode === 'external' && /^[a-zA-Z0-9_-]+$/.test(c.locator) && c.instanceId && !c.grantId
  if (!valid || !c.rules.length || c.rules.some(r => !/^(?!\/)[^\\\s]+$/.test(r.pathPattern) ||
    r.pathPattern.split('/').includes('..'))) throw new AccessError(422)
}

export function agentApi(root: string, request: (path: string, init: RequestInit, status?: number) => Promise<Response>,
  headers: Record<string, string>, tag: (response: Response) => string, segment: (id: string) => string) {
  async function read<T>(path: string, versioned = false) {
    const response = await request(root + '/' + path, { headers })
    const item: T = await response.json()
    checkContent(item)
    return { item, tag: versioned ? tag(response) : '' }
  }

  async function write(path: string, method: string, body?: unknown, key?: string, match?: string) {
    checkContent(body)
    if ((method !== 'POST' || path.endsWith('/pairings')) && !/^"[^"\s]+"$/.test(match ?? '')) throw new AccessError(428)
    const response = await request(root + '/' + path, {
      method, body: JSON.stringify(body), headers: { ...headers, 'Content-Type': 'application/json',
        ...(key && { 'Idempotency-Key': key }), ...(match && { 'If-Match': match }) },
    }, path === 'repositories' && method === 'POST' ? 201 : 200)
    return response
  }

  async function pages<T>(path: string): Promise<T[]> {
    const rows: T[] = []
    const seen = new Set<string>()
    let cursor = ''
    do {
      const { item }: { item: { items: T[], nextCursor: string | null } } =
        await read(path + (cursor ? '?' + new URLSearchParams({ cursor }) : ''))
      rows.push(...item.items)
      cursor = item.nextCursor ?? ''
      if (cursor && seen.has(cursor)) throw new AccessError(503)
      seen.add(cursor)
    } while (cursor)
    return rows
  }

  async function change<T>(path: string, input: unknown, match: string, key: string): Promise<T> {
    if (!/^"[^"\s]+"$/.test(match)) throw new AccessError(428)
    const result = await (await write(path, 'POST', input, key, match)).json()
    checkContent(result)
    return result
  }

  const providerPath = (id: string) => 'agent-providers/' + segment(id)
  type Role = Schema['AgentRules']['role']
  return {
    events: (taskId: string) => pages<Schema['AgentEvent']>('tasks/' + segment(taskId) + '/events'),
    usage: () => pages<Schema['AgentMeter']>('agent-usage'),
    audit: () => pages<Schema['AgentAuditEntry']>('agent-audit'),
    catalog: (id: string) => pages<Schema['AgentTarget']>(providerPath(id) + '/catalog'),
    async service(id: string) {
      const current = await read<Schema['AgentProvider']>(providerPath(id), true)
      if (current.item.providerId !== id) throw new AccessError(403)
      return current
    },
    bind: (id: string, input: Schema['AgentBindingInput'], match: string, key: string) =>
      change<Schema['AgentBinding']>(providerPath(id) + '/binding', input, match, key),
    sync: (id: string, version: number, match: string, key: string) =>
      change<Schema['AgentSync']>(providerPath(id) + '/sync', { version }, match, key),
    async rules(role: Role, phase: string, state: 'draft' | 'active') {
      const row = await read<Schema['AgentRuleView']>('agent-rules?' + new URLSearchParams({ role, phase, state }), true)
      if (row.item.role !== role || row.item.phase !== phase) throw new AccessError(403)
      return row
    },
    save: (input: Schema['AgentRules'], match: string, key: string) =>
      change<Schema['AgentRevision']>('agent-rules', input, match, key),
    activate: (input: Schema['AgentActivation'], match: string, key: string) =>
      change<Schema['AgentRevision']>('agent-rules/activate', input, match, key),
    choices: (ticket: string) => read<{ items: TicketCandidate[] }>('tickets/' + segment(ticket) + '/agent-selection', true),
    choose: (ticket: string, input: Schema['AgentChoice'], match: string, key: string) =>
      change<Schema['AgentDecision']>('tickets/' + segment(ticket) + '/agent-selection', input, match, key),
    async trial(input: Schema['AgentTrial'], key: string) {
      if (input.confirmed !== true) throw new AccessError(422)
      const current = await read<Definition & { id: string }>('agents/' + segment(input.definitionId), true)
      if (current.item.id !== input.definitionId) throw new AccessError(403)
      return change<Schema['AgentDecision']>('agent-trials', input, current.tag, key)
    },
    registry: async () => (await read<Registry>('agents')).item,
    provider: (input: Provider, key: string) => write('agent-providers', 'POST', input, key),
    define: (input: Definition, key: string) => write('agents', 'POST', input, key),
    async pair(id: string, input: Pairing, key: string) {
      const path = 'agents/' + segment(id)
      const current = await read<Registry['definitions'][number]>(path, true)
      if (current.item.id !== id) throw new AccessError(403)
      const response = await write(path + '/pairings', 'POST', input, key, current.tag)
      const { resourceId, code } = await response.json()
      if (!/^[0-9a-f-]{36}$/.test(resourceId)) throw new AccessError(422)
      return { resourceId: String(resourceId), code: typeof code === 'string' ? code : '' }
    },
    async revoke(instance: Registry['instances'][number]) {
      const path = 'agent-instances/' + segment(instance.id)
      const current = await read<typeof instance>(path, true)
      if (current.item.id !== instance.id || current.item.version !== instance.version) throw new AccessError(412)
      await write(path, 'DELETE', undefined, undefined, current.tag)
    },
    policy: () => read<{ policyRevision: string, policy: Policy }>('analysis-policy', true),
    publish: (policy: Policy, match: string) => write('analysis-policy', 'PUT', policy, undefined, match),
    repositories: async () => (await read<Repository[]>('repositories')).item,
    async repository(id: string) {
      const current = await read<Repository>('repositories/' + segment(id), true)
      if (current.item.repositoryId !== id) throw new AccessError(403)
      validateRepository(current.item.config)
      return current
    },
    async create(config: Repository['config'], key: string) {
      validateRepository(config)
      return write('repositories', 'POST', config, key)
    },
    async replace(id: string, config: Repository['config'], match: string) {
      validateRepository(config)
      return write('repositories/' + segment(id), 'PUT', config, undefined, match)
    },
    async analysis(ticket: Detail) {
      const { item } = await read<Analysis>('tickets/' + segment(ticket.ticketId) + '/analysis')
      if (item.ticketId !== ticket.ticketId) throw new AccessError(403)
      if (item.inputRevision !== ticket.inputRevision || item.sourceRevision !== ticket.sourceRevision) throw new AccessError(412)
      return item
    },
  }
}
