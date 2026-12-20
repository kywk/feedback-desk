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

async function request(path: string, init: RequestInit) {
  const response = await fetch('/api/v1' + path, {
    signal: AbortSignal.timeout(30000),
    ...init, mode: 'same-origin', credentials: 'same-origin', redirect: 'error', cache: 'no-store',
  })
  if (response.status !== 200) throw new AccessError(response.status)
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
  const headers = { Authorization: 'Bearer ' + session.accessToken }
  async function get<T>(path: string): Promise<T> {
    return (await request(path, { headers })).json()
  }

  async function list<T extends { state: string }>(path: string) {
    const items: T[] = []
    const seen = new Set<string>()
    let cursor: string | null = null
    do {
      const page: { items: T[], nextCursor: string | null } = await get(
        path + (cursor ? '?' + new URLSearchParams({ cursor }) : ''),
      )
      items.push(...page.items.filter(item => item.state === 'active'))
      cursor = page.nextCursor
      if (cursor && seen.has(cursor)) throw new AccessError(503)
      if (cursor) seen.add(cursor)
    } while (cursor)
    return items
  }

  return {
    async me() {
      const user = await get<Schema['Principal']>('/me')
      if (user.kind !== 'human' || user.userId !== session.userId) throw new AccessError(401)
      return user
    },
    organizations: () => list<Schema['Organization']>('/organizations'),
    async workspaces(org: string) {
      const items = await list<Schema['WorkspaceSummary']>('/organizations/' + encodeURIComponent(org) + '/workspaces')
      return items.filter(item => item.organizationId === org)
    },
    async workspace(org: string, id: string) {
      const item = await get<Schema['Workspace']>('/workspaces/' + encodeURIComponent(id))
      if (item.organizationId !== org || item.workspaceId !== id || item.state !== 'active') {
        throw new AccessError(403)
      }
      return item
    },
    async logout() {
      const response = await request('/auth/session', { headers })
      const tag = response.headers.get('ETag')
      if (!tag || !/^"[^"\s]+"$/.test(tag)) throw new AccessError(428)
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
