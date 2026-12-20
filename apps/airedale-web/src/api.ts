import type { components, operations, CreateTicket } from '@airedale/airedale-client'

type Schema = components['schemas']
export type Project = Schema['Project']
export type Row = Schema['TicketRow']
export type Ticket = operations['readTicket']['responses'][200]['content']['application/json']
export type Receipt = Schema['PublicReceipt']
export type Report = CreateTicket & Schema['Report']

export class ApiError extends Error {
  status: number
  constructor(status: number) {
    super('Airedale')
    this.status = status
  }
}

export const uuid = /^[\da-f]{8}-(?:[\da-f]{4}-){3}[\da-f]{12}$/i
function id(value: string) {
  if (!uuid.test(value)) throw new ApiError(400)
  return value
}

async function request<T>(path: string, token = '', method = 'GET', body?: unknown,
  key = crypto.randomUUID(), etag?: string) {
  const headers = new Headers()
  if (token) headers.set('Authorization', 'Bearer ' + token)
  if (body) headers.set('Content-Type', 'application/json')
  if (method !== 'GET') headers.set('Idempotency-Key', key)
  if (etag !== undefined) {
    if (!/^"[^"\s]+"$/.test(etag)) throw new ApiError(428)
    headers.set('If-Match', etag)
  }
  const response = await fetch('/api/v1' + path, {
    method, headers, body: JSON.stringify(body), mode: 'same-origin', credentials: 'omit',
    cache: 'no-store', redirect: 'error', signal: AbortSignal.timeout(30000),
  })
  if (response.status !== (method === 'POST' && path.endsWith('/tickets') && !path.includes('/public/') ? 202 : 200))
    throw new ApiError(response.status)
  return { data: await response.json() as T, etag: response.headers.get('ETag') ?? '' }
}

async function pages<T>(path: string, token: string) {
  const items: T[] = []
  const seen = new Set<string>()
  let cursor: string | null = null
  do {
    const page: { items: T[], nextCursor: string | null } = (await request<typeof page>(
      path + (cursor ? '?' + new URLSearchParams({ cursor }) : ''), token,
    )).data
    items.push(...page.items)
    cursor = page.nextCursor
    if (cursor === null) break
    if (!cursor || seen.has(cursor)) throw new ApiError(503)
    seen.add(cursor)
  } while (cursor)
  return items
}

const workspace = (project: string) => '/workspaces/' + id(project)

export async function login(body: Schema['Login']) {
  const { data: credential } = await request<Schema['Credential']>('/auth/local', '', 'POST', body)
  const token = credential.accessToken
  const { data: session, etag } = await request<Schema['Session']>('/auth/session', token)
  return {
    session, token,
    projects: async () => (await pages<Project>('/workspaces', token)).filter(p => p.state === 'active'),
    list: (project: string) => pages<Row>(workspace(project) + '/tickets', token),
    logout: () => request<Schema['Receipt']>('/auth/session', token, 'DELETE', undefined, undefined, etag),
  }
}

// Keep the operation key and one-use public grant together across transport retries.
export function submission(project: string, report: Report, token?: string) {
  const path = workspace(project)
  const key = crypto.randomUUID()
  let grant = ''
  return async () => {
    if (token) {
      const { data } = await request<Schema['Receipt']>(path + '/tickets', token, 'POST', report, key)
      return { ticketId: data.resourceId, receipt: undefined }
    }
    if (!grant) grant = (await request<Schema['Credential']>(path + '/public/sessions', '', 'POST')).data.accessToken
    const { data } = await request<Receipt>(path + '/public/tickets', grant, 'POST', report, key)
    return { ticketId: data.ticketId, receipt: data }
  }
}

export async function readTicket(project: string, ticketId: string, token: string) {
  const path = workspace(project) + '/tickets/' + id(ticketId)
  const { data, etag } = await request<Ticket>(path, token)
  if (data.ticketId !== ticketId) throw new ApiError(404)
  return {
    data,
    markRead: data.unread && data.latestActivityAt ? () => request<Schema['Receipt']>(
      path + '/read-position', token, 'PUT',
      { through: data.latestActivityAt! } satisfies Schema['ReadPosition'], undefined, etag,
    ) : undefined,
  }
}
