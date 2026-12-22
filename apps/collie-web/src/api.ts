import { validateResolution, uuid7, type Change } from './resolution-api.ts'
import { agentApi } from './agent-api.ts'
import type { components, operations } from '@airedale/collie-client'

export type Schema = components['schemas']
type Auth = 'loginLocal' | 'startOidc' | 'finishOidc'
const routes = {
  loginLocal: '/auth/local',
  startOidc: '/auth/oidc/start',
  finishOidc: '/auth/oidc/callback',
}

export class AccessError extends Error {
  status: number
  constructor(status: number) {
    super('Collie')
    this.status = status
  }
}

async function request(path: string, init: RequestInit, expected = 200) {
  const response = await fetch('/api/v1' + path, {
    signal: AbortSignal.timeout(30000),
    ...init, mode: 'same-origin', credentials: 'same-origin', redirect: 'error', cache: 'no-store',
  })
  if (response.status !== expected) throw new AccessError(response.status)
  return response
}

export async function authenticate<K extends Auth>(
  action: K, body: operations[K]['requestBody']['content']['application/json'],
): Promise<operations[K]['responses'][200]['content']['application/json']> {
  const response = await request(routes[action], {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'Idempotency-Key': crypto.randomUUID() },
    body: JSON.stringify(body),
  })
  return response.json()
}

export function sessionApi(session: Schema['Session']) {
  const workspaceOrgs = new Map<string, string>()
  const headers = { Authorization: 'Bearer ' + session.accessToken }
  async function get<T>(path: string): Promise<T> {
    return (await request(path, { headers })).json()
  }

  async function list<T>(path: string) {
    const items: T[] = []
    const seen = new Set<string>()
    let cursor: string | null = null
    do {
      const page: { items: T[], nextCursor: string | null } = await get(
        path + (cursor ? '?' + new URLSearchParams({ cursor }) : ''),
      )
      items.push(...page.items)
      cursor = page.nextCursor
      if (cursor && seen.has(cursor)) throw new AccessError(503)
      if (cursor) seen.add(cursor)
    } while (cursor)
    return items
  }

  async function post<T>(path: string, body: unknown, key: string, status: number, tag?: string): Promise<T> {
    return (await request(path, {
      method: 'POST', body: JSON.stringify(body),
      headers: { ...headers, 'Content-Type': 'application/json', 'Idempotency-Key': key,
        ...(tag ? { 'If-Match': tag } : {}) },
    }, status)).json()
  }

  const task = (id: string, taskId: string) => spacePath(id) + '/tasks/' + segment(taskId)

  function change(path: string, tag: string, input: unknown, key: string) {
    if (!validTag.test(tag)) throw new AccessError(428)
    return post<Receipt>(path, input, key, 202, tag)
  }

  const orgPath = (org: string) => '/organizations/' + segment(org)
  const spacePath = (id: string) => '/workspaces/' + segment(id)
  const bindings = (id: string) => spacePath(id) + '/sources'
  const binding = (id: string, bid: string) => bindings(id) + '/' + segment(bid)
  const tickets = (id: string) => spacePath(id) + '/tickets'
  const ticket = (id: string, tid: string) => tickets(id) + '/' + segment(tid)

  return {
    async me() {
      const user = await get<Schema['Principal']>('/me')
      if (user.kind !== 'human' || user.userId !== session.userId) throw new AccessError(401)
      return user
    },
    organizations: async () => (await list<Schema['Organization']>('/organizations')).filter(o => o.state === 'active'),
    async isAdmin(org: string) {
      try {
        const member = await get<Schema['OrganizationMemberView']>(orgPath(org) + '/members/' + segment(session.userId))
        return member.userId === session.userId && member.state === 'active' &&
          member.kind === 'human' && member.role === 'organization_admin'
      } catch (error) {
        if (error instanceof AccessError && [403, 404].includes(error.status)) return false
        throw error
      }
    },
    templates: (org: string) => list<Schema['Template']>(orgPath(org) + '/templates'),
    async create(org: string, input: Schema['WorkspaceInput'], key: string) {
      const result = await post<Schema['Workspace']>(orgPath(org) + '/workspaces', input, key, 200)
      if (result.organizationId !== org) throw new AccessError(403)
      return result
    },
    async serviceNames(id: string) {
      const org = workspaceOrgs.get(id)
      if (!org || !await this.isAdmin(org)) return []
      return this.connections(org, id)
    },
    async storeCredential(org: string, value: string, key: string) {
      const item = await post<Schema['Secret']>(orgPath(org) + '/secrets', { provider: 'builtin', value }, key, 200)
      return item.secretId
    },
    secrets: (org: string) => list<Schema['Secret']>(orgPath(org) + '/secrets'),
    connect: (org: string, input: Schema['ConnectionInput'], key: string) =>
      post<Schema['Connection']>(orgPath(org) + '/connections', input, key, 200),
    async probe(org: string, cid: string, key: string) {
      const path = orgPath(org) + '/connections/' + segment(cid)
      const current = await request(path, { headers })
      if ((await current.json()).connectionId !== cid) throw new AccessError(403)
      const result = await post<Schema['Connection']>(path + '/probe', undefined, key, 200, strongTag(current))
      if (result.connectionId !== cid) throw new AccessError(403)
      return result.checks
    },
    async connections(org: string, id: string) {
      const rows = await list<Schema['Connection']>(orgPath(org) + '/connections')
      return rows.filter(c => c.enabled && (!c.privateWorkspaceId || c.privateWorkspaceId === id))
        .map(({ connectionId, name, kind }) => ({ connectionId, name, kind }))
    },
    async rotateConnection(org: string, cid: string, secretRef: string, approve: (name: string) => boolean | Promise<boolean>) {
      const path = orgPath(org) + '/connections/' + segment(cid)
      const response = await request(path, { headers })
      const item: Schema['Connection'] = await response.json()
      if (item.connectionId !== cid || !['jira', 'gitlab', 'llm', 'bridge', 'mcp', 'corgi', 'a2a'].includes(item.kind)) throw new AccessError(404)
      const { name, endpoint, enabled } = item
      if (secretRef.toLowerCase() === item.secretRef.toLowerCase()) throw new AccessError(422)
      const tag = strongTag(response)
      if (!await approve(name + ' · ' + endpoint)) return false
      await request(path, {
        method: 'PUT', headers: { ...headers, 'If-Match': tag, 'Content-Type': 'application/json' },
        body: JSON.stringify({ name, endpoint, secretRef, enabled }),
      })
      return true
    },
    async revokeGrant(id: string, gid: string, approve: (item: Schema['Grant']) => boolean | Promise<boolean>) {
      const path = spacePath(id) + '/connection-grants/' + segment(gid)
      const response = await request(path, { headers })
      const item: Schema['Grant'] = await response.json()
      if (item.workspaceId !== id || item.grantId !== gid || item.revokedAt) throw new AccessError(404)
      const tag = strongTag(response)
      if (!await approve(item)) return false
      await request(path, { method: 'DELETE', headers: { ...headers, 'If-Match': tag } })
      return true
    },
    async grants(id: string) {
      const rows = await list<Schema['Grant']>(spacePath(id) + '/connection-grants')
      return rows.filter(row => row.workspaceId === id && !row.revokedAt)
    },
    async grant(id: string, input: Schema['GrantInput'], key: string) {
      const grant = await post<Schema['Grant']>(spacePath(id) + '/connection-grants', input, key, 200)
      if (grant.workspaceId !== id || grant.connectionId !== input.connectionId) throw new AccessError(403)
      return grant
    },
    async workbench(id: string) {
      const result = await get<Schema['Workbench']>(spacePath(id) + '/workbench')
      if (result.workspaceId !== id) throw new AccessError(403)
      return result
    },
    bindings: (id: string) => list<Schema['Source']>(bindings(id)),
    async binding(id: string, bid: string) {
      const response = await request(binding(id, bid), { headers })
      const item: Schema['Source'] = await response.json()
      if (item.connectionId !== bid || item.kind === 'builtin') throw new AccessError(404)
      return { item, tag: strongTag(response) }
    },
    createSource: (id: string, input: Schema['SourceInput'], key: string) =>
      post<Schema['Source']>(bindings(id), input, key, 200),
    async changeSource(id: string, bid: string, tag: string, input?: Schema['SourceUpdate']) {
      if (!validTag.test(tag)) throw new AccessError(428)
      await request(binding(id, bid), {
        method: input ? 'PUT' : 'DELETE', body: JSON.stringify(input),
        headers: { ...headers, 'If-Match': tag, ...(input ? { 'Content-Type': 'application/json' } : {}) },
      })
    },
    sources: (id: string) => list<Schema['SourceSummary']>(spacePath(id) + '/workbench/sources'),
    tickets(id: string, filters: NonNullable<operations['listTickets']['parameters']['query']>) {
      const params = new URLSearchParams()
      for (const [name, value] of Object.entries(filters)) if (value) params.set(name, String(value))
      return get<Schema['TicketSummaryPage']>(tickets(id) + (params.size ? '?' + params : ''))
    },
    async detail(id: string, tid: string) {
      const response = await request(ticket(id, tid), { headers })
      const item: Detail = await response.json()
      if (item.ticketId !== tid) throw new AccessError(403)
      return { item, tag: strongTag(response) }
    },
    messages: (id: string, tid: string) => list<Schema['TicketMessage']>(ticket(id, tid) + '/messages'),
    report: (id: string, input: Report, key: string) => post<Receipt>(tickets(id), input, key, 202),
    supplement(id: string, tid: string, tag: string, body: string, key: string) {
      const input: Input<'postMessage'> = { body, visibility: 'public' }
      return change(ticket(id, tid) + '/messages', tag, input, key)
    },
    userId: session.userId,
    retentionToken: () => session.accessToken,
    agents: (id: string) => agentApi(spacePath(id), request, headers, strongTag, segment),
    events: (id: string, tid: string) => list<Schema['TicketEvent']>(ticket(id, tid) + '/events'),
    jobs: (id: string, tid: string) => list<Schema['TicketJob']>(ticket(id, tid) + '/jobs'),
    receipts: (id: string, tid: string) => list<Schema['OperationReceipt']>(ticket(id, tid) + '/receipts'),
    async operation(id: string, operationId: string) {
      const response = await request(spacePath(id) + '/operations/' + segment(operationId), { headers })
      strongTag(response)
      const result: Schema['OperationReceipt'] = await response.json()
      if (result.operationId !== operationId) throw new AccessError(403)
      return result
    },
    async task(id: string, taskId: string) {
      const response = await request(task(id, taskId), { headers })
      const item: operations['readTask']['responses'][200]['content']['application/json'] = await response.json()
      if (item.taskId !== taskId) throw new AccessError(403)
      return { item, tag: strongTag(response) }
    },
    async resolution(id: string, tid: string) {
      const response = await request(ticket(id, tid) + '/resolution', { headers })
      return { tag: strongTag(response), item: validateResolution(tid, await response.json()) }
    },
    async resolveTicket(id: string, tid: string, tag: string, operation: Change, key: string) {
      const receipt = await change(ticket(id, tid) + '/' + operation.path, tag, operation.body, key)
      if (receipt.resourceId !== tid || !uuid7.test(receipt.operationId) ||
        !['accepted', 'recorded', 'reconciling'].includes(receipt.state)) throw new AccessError(502)
      return receipt
    },
    control: (id: string, tid: string, tag: string, input: Input<'controlTicket'>, key: string) =>
      change(ticket(id, tid) + '/actions', tag, input, key),
    accept: (id: string, tid: string, tag: string, input: Input<'acceptTicket'>, key: string) =>
      change(ticket(id, tid) + '/acceptance', tag, input, key),
    cancel: (id: string, taskId: string, tag: string, input: Input<'cancelTask'>, key: string) =>
      change(task(id, taskId) + '/cancel', tag, input, key),
    async workspaces(org: string) {
      const items = await list<Schema['WorkspaceSummary']>(orgPath(org) + '/workspaces')
      return items.filter(item => item.state === 'active' && item.organizationId === org)
    },
    async workspace(org: string, id: string) {
      const item = await get<Schema['Workspace']>(spacePath(id))
      if (item.organizationId !== org || item.workspaceId !== id || item.state !== 'active') {
        throw new AccessError(403)
      }
      workspaceOrgs.set(id, org)
      return item
    },
    async logout() {
      const response = await request('/auth/session', { headers })
      const tag = strongTag(response)
      await request('/auth/session', { method: 'DELETE', headers: { ...headers, 'If-Match': tag } })
    },
  }
}

const transaction = 'collie.oidc.state'

export function beginOidc({ authorizationUrl, state }: Schema['OidcChallenge']) {
  const url = new URL(authorizationUrl)
  if (!state || url.protocol !== 'https:' || url.username || url.password) throw new AccessError(400)
  sessionStorage.setItem(transaction, state)
  location.assign(url.href)
}

export function consumeCallback(query: URLSearchParams): Schema['OidcCallback'] {
  const expected = sessionStorage.getItem(transaction)
  sessionStorage.removeItem(transaction)
  const code = query.get('code')
  const state = query.get('state')
  if (!code || !state || state !== expected || query.has('error') ||
      query.getAll('state').length !== 1 || query.getAll('code').length !== 1) {
    throw new AccessError(400)
  }
  return { code, state }
}

export type Input<K extends 'createTicket' | 'postMessage' | 'controlTicket' | 'acceptTicket' | 'cancelTask'> = operations[K]['requestBody']['content']['application/json']
export type Report = Extract<Input<'createTicket'>, { summary: string }>
export type Detail = operations['readTicket']['responses'][200]['content']['application/json']
type Receipt = operations['createTicket']['responses'][202]['content']['application/json']
export type Client = ReturnType<typeof sessionApi>

function segment(value: string) {
  if (!value || value === '.' || value === '..') throw new AccessError(400)
  return encodeURIComponent(value)
}

const validTag = /^"[^"\s]+"$/
function strongTag(response: Response) {
  const tag = response.headers.get('ETag')
  if (!tag || !validTag.test(tag)) throw new AccessError(428)
  return tag
}
