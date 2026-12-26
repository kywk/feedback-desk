import type { components, operations, CreateTicket } from '@airedale/airedale-client'

type Schema = components['schemas']
export type Action = Schema['TicketAction']
export type Decision = operations['acceptTicket']['requestBody']['content']['application/json']
export type Member = Schema['Member']
export type Project = Schema['Project']
export type Row = Schema['TicketRow']
export type TicketPage = Schema['TicketRowPage']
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
  key = crypto.randomUUID(), etag?: string, uploadToken?: string, download = false) {
  const headers = new Headers()
  if (token) headers.set('Authorization', 'Bearer ' + token)
  if (body) headers.set('Content-Type', body instanceof Blob ? 'application/octet-stream' : 'application/json')
  if (uploadToken) headers.set('Upload-Token', uploadToken)
  if (method !== 'GET') headers.set('Idempotency-Key', key)
  if (etag !== undefined) {
    if (!/^"[^"\s]+"$/.test(etag)) throw new ApiError(428)
    headers.set('If-Match', etag)
  }
  const response = await fetch('/api/v1' + path, {
    method, headers, body: body instanceof Blob ? body : JSON.stringify(body), mode: 'same-origin', credentials: 'omit',
    cache: 'no-store', redirect: 'error', signal: AbortSignal.timeout(30000),
  })
  const accepted = method === 'POST' && /\/(tickets|messages|acceptance)$/.test(path) && !path.includes('/public/')
  if (response.status !== (accepted ? 202 : 200))
    throw new ApiError(response.status)
  return { data: (download ? await response.blob() : await response.json()) as T, etag: response.headers.get('ETag') ?? '' }
}

type Page<T> = { items: T[], nextCursor: string | null }

async function readPage<T>(path: string, token: string, cursor: string | null) {
  const query = cursor ? '?' + new URLSearchParams({ cursor }) : ''
  return (await request<Page<T>>(path + query, token)).data
}

async function pages<T>(path: string, token: string) {
  const items: T[] = []
  const seen = new Set<string>()
  let cursor: string | null = null
  do {
    const page: Page<T> = await readPage<T>(path, token, cursor)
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
    ticketPage: (project: string, cursor: string | null = null): Promise<TicketPage> =>
      readPage<Row>(workspace(project) + '/tickets', token, cursor),
    list: (project: string) => pages<Row>(workspace(project) + '/tickets', token),
    logout: () => request<Schema['Receipt']>('/auth/session', token, 'DELETE', undefined, undefined, etag),
  }
}

// Keep the operation key and one-use public grant together across transport retries.
export function submission(project: string, report: Report, token?: string, files: File[] = []) {
  const path = workspace(project)
  const key = crypto.randomUUID()
  let grant = ''
  let payload: Report | undefined
  return async () => {
    if (!token && !grant) grant = (await request<Schema['Credential']>(path + '/public/sessions', '', 'POST')).data.accessToken
    payload ??= files.length ? { ...report, attachmentIds: await upload(project, token || grant, files) } : report
    if (token) {
      const { data } = await request<Schema['Receipt']>(path + '/tickets', token, 'POST', payload, key)
      return { ticketId: data.resourceId, receipt: undefined }
    }
    const { data } = await request<Receipt>(path + '/public/tickets', grant, 'POST', payload, key)
    return { ticketId: data.ticketId, receipt: data }
  }
}

export async function readTicket(project: string, ticketId: string, token: string) {
  const path = workspace(project) + '/tickets/' + id(ticketId)
  const { data, etag } = await request<Ticket>(path, token)
  if (data.ticketId !== ticketId) throw new ApiError(404)
  // Keep one operation key for an uncertain write until its input or ticket version changes.
  let pending: { input: string, key: ReturnType<typeof crypto.randomUUID> } | undefined
  async function mutate(target: string, method: string, body?: unknown) {
    const input = JSON.stringify([target, method, body])
    if (pending?.input !== input) pending = { input, key: crypto.randomUUID() }
    const result = await request<Schema['Receipt']>(path + target, token, method, body, pending.key, etag)
    pending = undefined
    return result
  }
  return {
    data,
    reload: () => readTicket(project, ticketId, token),
    members: async () => (await pages<Member>(workspace(project) + '/members', token))
      .filter(m => m.state === 'active' && m.roles.some(r => r !== 'reporter')),
    handoffs: () => pages<Schema['Handoff']>(path + '/handoffs', token),
    acceptances: () => pages<Schema['Acceptance']>(path + '/acceptance', token),
    deleteTicket: () => mutate('', 'DELETE'),
    perform: (input: Action | Decision) =>
      mutate('action' in input ? '/actions' : '/acceptance', 'POST', input),
    files: (team: boolean) => album(project, ticketId, token, team),
    async conversation(team: boolean) {
      const messages = (await pages<Message>(path + '/messages', token))
        .filter(m => m.authorKind !== 'system' && (team || m.visibility === 'public'))
      const drafts = team ? await pages<Draft>(path + '/drafts', token) : []
      return { messages, drafts }
    },
    upload: (files: File[]) => upload(project, token, files),
    post: (input: operations['postMessage']['requestBody']['content']['application/json']) =>
      mutate('/messages', 'POST', input),
    edit: (comment: string, body: string) => mutate('/messages/' + id(comment), 'PATCH', { body }),
    withdraw: (comment: string) => mutate('/messages/' + id(comment), 'DELETE'),
    save: (input: Schema['DraftInput'], draft?: string) =>
      mutate('/drafts' + (draft ? '/' + id(draft) : ''), draft ? 'PUT' : 'POST', input),
    act: (draft: string, action: Schema['DraftAction']['action']) =>
      mutate('/drafts/' + id(draft) + '/actions', 'POST', { action }),
    markRead: data.unread && data.latestActivityAt ? () => request<Schema['Receipt']>(
      path + '/read-position', token, 'PUT',
      { through: data.latestActivityAt! } satisfies Schema['ReadPosition'], undefined, etag,
    ) : undefined,
  }
}

export type Message = Schema['Message']
export type Draft = Schema['Draft']
export type Attachment = Schema['Attachment']
export type Case = Awaited<ReturnType<typeof readTicket>>

async function upload(project: string, token: string, files: File[]) {
  const path = workspace(project) + '/attachments'
  const ids: string[] = []
  for (const file of files) {
    if (!file.size) throw new ApiError(422)
    const hash = await crypto.subtle.digest('SHA-256', await file.arrayBuffer())
    const digest = Array.from(new Uint8Array(hash), b => b.toString(16).padStart(2, '0')).join('')
    const start = await request<Schema['Upload']>(path, token, 'POST', {
      digest, name: file.name, mediaType: file.type || 'application/octet-stream', size: file.size,
    } satisfies Schema['UploadInput'])
    const target = path + '/' + id(start.data.attachmentId)
    const sent = await request<Schema['UploadState']>(target + '/content', token, 'PUT', file,
      undefined, start.etag, start.data.uploadToken)
    if (sent.data.attachmentId !== start.data.attachmentId) throw new ApiError(422)
    const { data } = await request<Schema['UploadState']>(target + '/complete', token, 'POST',
      { digest }, undefined, sent.etag)
    if (data.state !== 'available' || data.attachmentId !== start.data.attachmentId) throw new ApiError(422)
    ids.push(data.attachmentId)
  }
  return ids
}

export async function album(project: string, ticket: string, token: string, team: boolean) {
  const path = workspace(project) + '/tickets/' + id(ticket) + '/attachments'
  const items = (await pages<Attachment>(path, token))
    .filter(a => team || (a.visibility === 'public' && !a.draftId))
  return {
    items,
    async download(item: Attachment) {
      if (!items.includes(item)) throw new ApiError(403)
      return (await request<Blob>(path + '/' + id(item.attachmentId), token, 'GET',
        undefined, undefined, undefined, undefined, true)).data
    },
  }
}
