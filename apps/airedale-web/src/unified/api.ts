import type { components } from '@airedale/airedale-client/unified'

export type Schema = components['schemas']
export const uuid = /^[\da-f]{8}-(?:[\da-f]{4}-){3}[\da-f]{12}$/i

export class ApiError extends Error {
  status: number
  constructor(status: number) {
    super('Airedale')
    this.status = status
  }
}

export function id(value: string) {
  if (!uuid.test(value)) throw new ApiError(400)
  return value
}

export type Options = {
  method?: 'GET' | 'POST' | 'DELETE' | 'PUT' | 'PATCH'
  body?: unknown
  token?: string
  match?: string
  key?: string
  download?: boolean
  expected?: number
}

export async function request<T>(signal: AbortSignal, path: string, options: Options = {}) {
  const { method = 'GET', body, token, match, key, expected = 200 } = options
  signal.throwIfAborted()
  const headers = new Headers()
  if (token) headers.set('Authorization', 'Bearer ' + token)
  if (method !== 'GET') headers.set('Idempotency-Key', key ?? crypto.randomUUID())
  if (match !== undefined) {
    if (!/^"[^"\s]+"$/.test(match)) throw new ApiError(428)
    headers.set('If-Match', match)
  }
  if (body !== undefined) headers.set('Content-Type', 'application/json')
  const response = await fetch('/api/v1' + path, {
    method, headers, body: JSON.stringify(body),
    mode: 'same-origin', cache: 'no-store', redirect: 'error',
    credentials: path.startsWith('/auth/oidc/') ? 'same-origin' : 'omit',
    signal: AbortSignal.any([signal, AbortSignal.timeout(30000)]),
  })
  signal.throwIfAborted()
  if (response.status !== expected) throw new ApiError(response.status)
  const data: T = options.download ? await response.blob() as T : await response.json()
  signal.throwIfAborted()
  return { data, etag: response.headers.get('ETag') ?? '' }
}

export async function directory<T extends { state: string }>(signal: AbortSignal, path: string, token: string) {
  const rows: T[] = []
  const seen = new Set<string>()
  let cursor: string | null = null
  do {
    const query: string = cursor ? '?' + new URLSearchParams({ cursor }) : ''
    const { data } = await request<{ items: T[]; nextCursor: string | null }>(signal, path + query, { token })
    rows.push(...data.items.filter(item => item.state === 'active'))
    cursor = data.nextCursor
    if (cursor && seen.has(cursor)) throw new ApiError(503)
    if (cursor) seen.add(cursor)
  } while (cursor)
  return rows
}

export async function identity(signal: AbortSignal, session: Schema['Session']) {
  const { data, etag } = await request<Schema['Principal']>(signal, '/auth/session', { token: session.accessToken })
  if (data.kind !== 'human' || data.userId !== session.userId || !etag) throw new ApiError(403)
  return { principal: data, match: etag }
}

export async function verify(signal: AbortSignal, session: Schema['Session'], org: string, space: string) {
  const account = await identity(signal, session)
  if (account.principal.organizationId !== org || account.principal.workspaceId !== space) throw new ApiError(403)
  const { data } = await request<Schema['Workspace']>(signal, '/workspaces/' + id(space), { token: session.accessToken })
  if (data.state !== 'active' || data.organizationId !== org || data.workspaceId !== space || !data.roles.length)
    throw new ApiError(403)
  return { ...account, workspace: data }
}
