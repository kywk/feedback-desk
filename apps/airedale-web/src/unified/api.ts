import type { components } from '@airedale/airedale-client/unified'

export type Schema = components['schemas']
export const uuid = /^[\da-f]{8}-(?:[\da-f]{4}-){3}[\da-f]{12}$/i

export class ApiError extends Error {
  blockingWorkspaceId?: string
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
  uploadToken?: string
  signal?: AbortSignal
  download?: boolean
  expected?: number
  checkWorkspaceBlocker?: boolean
  desktopAuth?: boolean
}

function isWrite(method: Options['method'], path: string) {
  return !!method && method !== 'GET' && !(method === 'POST' &&
    (path.endsWith('/me/favorites/receipt-lookup') || path.endsWith('/membership-receipt-lookup') ||
      path.endsWith('/group-receipt-lookup')))
}

export async function request<T>(signal: AbortSignal, path: string, options: Options = {}) {
  signal = AbortSignal.any([signal, ...(options.signal ? [options.signal] : []), AbortSignal.timeout(30000)])
  const { method = 'GET', body, token, match, key, expected = 200 } = options
  signal.throwIfAborted()
  const headers = new Headers()
  if (token) headers.set('Authorization', 'Bearer ' + token)
  if (isWrite(method, path))
    headers.set('Idempotency-Key', key ?? crypto.randomUUID())
  if (match !== undefined) {
    if (!/^"[^"\s]+"$/.test(match)) throw new ApiError(428)
    headers.set('If-Match', match)
  }
  if (options.uploadToken) headers.set('Upload-Token', options.uploadToken)
  if (body !== undefined) headers.set('Content-Type', body instanceof Blob ? 'application/octet-stream' : 'application/json')
  const base = import.meta.env?.BASE_URL ?? '/'
  const desktop = options.desktopAuth
  if (desktop && !/^\/auth\/(?:local|oidc\/(?:start|callback)|desktop\/grants(?:\/[0-9a-f-]{36})?)$/.test(path))
    throw new ApiError(400)
  if (desktop) headers.set('Accept', 'application/json')
  const response = await fetch(base + (desktop ? 'api/v2' : 'api/v1') + path, {
    method, headers, body: body instanceof Blob ? body : JSON.stringify(body),
    mode: 'same-origin', cache: 'no-store', redirect: 'error',
    // Preserve Origin for the same-origin CSRF check even under the page's no-referrer policy.
    referrerPolicy: desktop ? 'origin' : undefined,
    credentials: desktop || path.startsWith('/auth/oidc/') ? 'same-origin' : 'omit',
    signal,
  })
  signal.throwIfAborted()
  if (response.status !== expected) {
    const error = new ApiError(response.status)
    // Only organization member deactivation can disclose a cross-workspace blocker.
    if (response.status === 409 && options.checkWorkspaceBlocker) {
      const problem = await response.json().catch(() => null)
      const prefix = 'Last human workspace administrator: '
      if (problem?.code === 'conflict' && typeof problem.message === 'string' && problem.message.startsWith(prefix)) {
        const workspaceId = problem.message.slice(prefix.length)
        if (uuid.test(workspaceId)) error.blockingWorkspaceId = workspaceId
      }
    }
    throw error
  }
  const data: T = expected === 204 ? undefined as T : options.download ? await response.blob() as T : await response.json()
  signal.throwIfAborted()
  return { data, etag: response.headers.get('ETag') ?? '' }
}

type Page<T> = { items: T[]; nextCursor?: string | null }

// Reads every page in order. A repeated cursor means a broken source, so
// nothing partial is returned.
export async function readAll<T>(send: WorkspaceRequest, path: string, signal: AbortSignal) {
  const items: T[] = []
  const seen = new Set<string>()
  let query = ''
  for (;;) {
    signal.throwIfAborted()
    const { data } = await send<Page<T>>(path + query, { signal })
    signal.throwIfAborted()
    items.push(...data.items)
    const cursor = data.nextCursor
    if (!cursor) return items
    if (seen.has(cursor)) throw new ApiError(503)
    seen.add(cursor)
    query = '?' + new URLSearchParams({ cursor })
  }
}

export async function directory<T extends { state: string }>(signal: AbortSignal, path: string, token: string) {
  const rows = await readAll<T>((path, options) => request(signal, path, { ...options, token }), path, signal)
  return rows.filter(item => item.state === 'active')
}

// Background tabs may resume before the shell expiry timer fires.
function requireLiveSession(session: Schema['Session']) {
  if (!(Date.parse(session.expiresAt) > Date.now())) throw new ApiError(401)
}

export async function identity(signal: AbortSignal, session: Schema['Session']) {
  requireLiveSession(session)
  const { data, etag } = await request<Schema['Principal']>(signal, '/auth/session', { token: session.accessToken })
  requireLiveSession(session)
  if (data.kind !== 'human' || data.userId !== session.userId || !etag) throw new ApiError(403)
  return { principal: data, match: etag }
}

export async function verify(signal: AbortSignal, session: Schema['Session'], org: string, space: string) {
  requireLiveSession(session)
  // Independent live checks. Nothing is shown until all of them pass.
  const [account, { data }, orgAdmin] = await Promise.all([
    identity(signal, session),
    request<Schema['Workspace']>(signal, '/workspaces/' + id(space), { token: session.accessToken }),
    organizationAdmin(signal, session, org),
  ])
  requireLiveSession(session)
  if (account.principal.organizationId !== org || account.principal.workspaceId !== space) throw new ApiError(403)
  if (data.state !== 'active' || data.organizationId !== org || data.workspaceId !== space || !data.roles.length)
    throw new ApiError(403)
  return { ...account, workspace: data, orgAdmin }
}

export type WorkspaceRequest = <T>(path: string, options?: Options) => Promise<{ data: T; etag: string }>

export async function organizationAdmin(signal: AbortSignal, session: Schema['Session'], org: string) {
  if (!org) return false
  try {
    const path = '/organizations/' + id(org) + '/members/' + id(session.userId)
    const { data } = await request<Schema['OrganizationMember']>(signal, path, { token: session.accessToken })
    return data.userId === session.userId && data.kind === 'human' &&
      data.state === 'active' && data.role === 'organization_admin'
  } catch (e) {
    // Non-admins cannot read even their own membership. Never infer this grant from other roles.
    signal.throwIfAborted()
    if (e instanceof TypeError || (e instanceof ApiError && [403, 404].includes(e.status))) return false
    throw e
  }
}

export function scopedRequest(signal: AbortSignal, session: Schema['Session'], root: string,
  onDenied: (error: ApiError) => void, onWrite?: () => void): WorkspaceRequest {
  return async <T>(path: string, options?: Options) => {
    signal.throwIfAborted()
    const resource = path.split('?')[0]
    const unsafe = (resource !== '' && !resource.startsWith('/')) || /[\\#%\s]|(?:^|\/)\.{1,2}(?:\/|$)/.test(resource)
    if (unsafe || (!root && !['/organizations', '/master-key', '/master-key/rotate'].includes(resource)))
      throw new ApiError(400)
    try {
      requireLiveSession(session)
      const result = await request<T>(signal, root + path, { ...options, token: session.accessToken })
      signal.throwIfAborted()
      requireLiveSession(session)
      if (isWrite(options?.method, path)) onWrite?.()
      return result
    } catch (e) {
      if (!signal.aborted && !options?.signal?.aborted && e instanceof ApiError && [401, 403, 404].includes(e.status)) onDenied(e)
      throw e
    }
  }
}

// A public grant is bound to one report. Keep it and its uploads across uncertain retries only.
export function reportSender(signal: AbortSignal, space: string,
  upload: (send: WorkspaceRequest, files: File[], signal: AbortSignal) => Promise<string[]>,
  authorized?: WorkspaceRequest) {
  const root = '/workspaces/' + id(space)
  let send: WorkspaceRequest | undefined
  let pending: { payload: string; files: File[]; body: Schema['DirectReport']; key: string } | undefined
  return async (report: Schema['DirectReport'], files: File[]) => {
    signal.throwIfAborted()
    if (!send && authorized) send = (path, options) => authorized(path, options)
    if (!send) {
      const { data } = await request<Schema['ReportingCredential']>(signal, root + '/public/sessions', { method: 'POST' })
      if (!data.accessToken) throw new ApiError(403)
      send = (path, options) => request(signal, root + path, { ...options, token: data.accessToken })
    }
    const payload = JSON.stringify(report)
    if (pending?.payload !== payload || files.length !== pending.files.length ||
        files.some((f, i) => f !== pending?.files[i])) {
      const body = files.length ? { ...report, attachmentIds: await upload(send, files, signal) } : report
      pending = { payload, files: [...files], body, key: crypto.randomUUID() }
    }
    signal.throwIfAborted()
    const { data } = await send<Schema['PublicTicketReceipt']>(authorized ? '/tickets' : '/public/tickets',
      { method: 'POST', body: pending.body, expected: 202, key: pending.key, signal })
    if (data.state !== 'accepted' || !uuid.test(data.ticketId) || !data.displayKey) throw new ApiError(502)
    pending = undefined
    send = undefined
    return data
  }
}

export function ticketRequest(signal: AbortSignal, space: string, ticketId: string, token: string): WorkspaceRequest {
  const root = '/workspaces/' + id(space)
  const ticket = '/tickets/' + id(ticketId)
  // A limited credential may look up only an operation just issued for this ticket.
  const operations = new Set<string>()
  return <T>(path: string, options?: Options) => {
    if (operations.has(path) && (!options?.method || options.method === 'GET'))
      return request<T>(signal, root + path, { ...options, token })
    const target = new URL('/api/v1' + root + path, 'https://scope.invalid')
    const scoped = target.pathname.slice(('/api/v1' + root).length)
    if (!token || !target.pathname.startsWith('/api/v1' + root + '/') ||
        !(scoped === ticket || scoped.startsWith(ticket + '/') ||
          scoped === '/attachments' || scoped.startsWith('/attachments/'))) throw new ApiError(403)
    return request<T>(signal, root + path, { ...options, token }).then(result => {
      signal.throwIfAborted()
      const receipt = result.data
      if (scoped === ticket + '/acceptance' && options?.method === 'POST' && receipt && typeof receipt === 'object'
        && 'ticketId' in receipt && receipt.ticketId === ticketId && 'operationId' in receipt
        && typeof receipt.operationId === 'string' && uuid.test(receipt.operationId))
        operations.add('/operations/' + receipt.operationId)
      return result
    })
  }
}

export async function publicDetail(send: WorkspaceRequest, ticketId: string) {
  const path = '/tickets/' + id(ticketId)
  const { data: ticket, etag } = await send<Schema['PublicTicket']>(path)
  if (ticket.ticketId !== ticketId || !ticket.publicProgress || 'sourceKind' in ticket)
    throw new ApiError(403)
  if (!etag) throw new ApiError(428)
  const messages = (await readAll<Schema['ReportingMessage']>(send, path + '/messages', new AbortController().signal))
    .filter(m => m.visibility === 'public')
  return { ticket, etag, messages }
}

export function acceptanceSender(send: WorkspaceRequest, ticket: Schema['TicketDetail'] | Schema['PublicTicket'], etag: string, signal: AbortSignal) {
  let pending: { payload: string; key: string } | undefined
  let stale = false
  return async (body: Schema['AcceptanceInput']) => {
    signal.throwIfAborted()
    if (stale || !/^"[^"\s]+"$/.test(etag)) throw new ApiError(412)
    const progress = 'publicProgress' in ticket ? ticket.publicProgress : undefined
    const actions = 'publicProgress' in ticket ? ticket.publicProgress.allowedActions : ticket.allowedActions
    if (!actions.includes(body.outcome)) throw new ApiError(403)
    if (body.publicResultIds && (body.outcome !== 'unresolved' || !body.comment?.trim() || !body.publicResultIds.length ||
        new Set(body.publicResultIds).size !== body.publicResultIds.length ||
        body.publicResultIds.some(key => !progress?.results.some(r => r.publicId === key)))) throw new ApiError(400)
    const payload = JSON.stringify(body)
    if (pending?.payload !== payload) pending = { payload, key: crypto.randomUUID() }
    try {
      const { data } = await send<Schema['ActionReceipt']>('/tickets/' + id(ticket.ticketId) + '/acceptance',
        { method: 'POST', expected: 202, match: etag, key: pending.key, body, signal })
      signal.throwIfAborted()
      if (data.ticketId !== ticket.ticketId) throw new ApiError(403)
      stale = true
      if (data.state === 'reconciling') {
        const { data: op } = await send<Schema['OperationReceipt']>('/operations/' + id(data.operationId), { signal })
        signal.throwIfAborted()
        if (op.ticketId !== ticket.ticketId || op.operationId !== data.operationId || op.action !== 'acceptTicket')
          throw new ApiError(403)
        if (op.state === 'failed') throw new ApiError(409)
        if (op.state === 'recorded') return 'recorded'
      }
      return data.state
    } catch (e) {
      if (e instanceof ApiError && [401, 403, 404, 409, 412, 428].includes(e.status)) stale = true
      throw e
    }
  }
}

export async function externalSources(send: WorkspaceRequest, signal: AbortSignal) {
  const sources = new Map<string, Schema['SourceSummary']>()
  for (const source of await readAll<Schema['SourceSummary']>(send, '/workbench/sources', signal)) {
    if (source.kind === 'jira' || source.kind === 'gitlab') sources.set(id(source.connectionId), source)
  }
  return [...sources.values()]
}
