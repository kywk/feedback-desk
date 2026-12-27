import { ApiError, id, uuid, type Schema, type WorkspaceRequest } from './api.ts'

export type Grant = Schema['Grant']
type Builtin = Extract<Schema['Source'], { kind: 'builtin' }>
export type External = Omit<Exclude<Schema['Source'], Builtin>, 'native' | 'webhookUrl'> & {
  native: Pick<Schema['NativeSource'], 'deployment' | 'ingress'>
}
export type Source = Builtin | External
export type Account = Schema['ExternalAccount']

export async function list<T, U = T>(send: WorkspaceRequest, path: string, signal: AbortSignal, project: (row: T) => U) {
  const rows: U[] = []
  const seen = new Set<string>()
  let query = ''
  for (;;) {
    signal.throwIfAborted()
    const { data } = await send<{ items: T[]; nextCursor?: string | null }>(path + query, { signal })
    signal.throwIfAborted()
    rows.push(...data.items.map(project))
    const cursor = data.nextCursor
    if (!cursor) return rows
    if (seen.has(cursor)) throw new ApiError(502)
    seen.add(cursor)
    query = '?' + new URLSearchParams({ cursor })
  }
}

// Keep webhook verification references and delivery URLs out of view state.
export function sourceView(s: Schema['Source']): Source {
  id(s.connectionId)
  const { connectionId, health, lastSyncAt } = s
  if (s.kind === 'builtin') return { connectionId, health, lastSyncAt, kind: 'builtin', enabled: true, mode: 'builtin' }
  const { kind, grantId, connectionRef, projectRef, mode, trigger, permissions, filters, intervalSeconds, enabled } = s
  const { deployment, ingress } = s.native
  return { connectionId, health, lastSyncAt, kind, grantId, connectionRef, projectRef, mode, trigger, permissions,
    filters, intervalSeconds, enabled, native: { deployment, ingress } }
}

export function ownAccount(a: Account, user: string): Account {
  if (a.userId !== user) throw new ApiError(403)
  const { accountId, userId, externalUserId, instanceKey, verifiedAt } = a
  return { accountId: id(accountId), userId, externalUserId, instanceKey, verifiedAt }
}

export function modes(g: Grant) {
  const result: Schema['SourceInput']['mode'][] = []
  const sync = g.actions.includes('sync') && ['api', 'hybrid'].includes(g.mode)
  const hook = g.actions.includes('webhook') && ['webhook', 'hybrid'].includes(g.mode)
  if (sync) result.push('api')
  if (hook) result.push('webhook')
  if (sync && hook) result.push('hybrid')
  return result
}

export function eligible(g: Grant, workspace: string) {
  return g.workspaceId === workspace && uuid.test(g.connectionId) && uuid.test(g.grantId) &&
    !g.revokedAt && !g.serviceKind && g.actions.includes('read') &&
    /^(?:[1-9][0-9]{0,18}|[A-Z][A-Z0-9_]{0,127})$/.test(g.resourceRef)
}

export function bound(s: External, grants: Grant[]) {
  return grants.find(g => g.grantId === s.grantId && g.connectionId === s.connectionRef && g.resourceRef === s.projectRef)
}

export function importable(s: External, g?: Grant) {
  return s.enabled && s.health !== 'unavailable' && s.health !== 'disabled' && s.mode !== 'webhook' &&
    !!g && modes(g).includes(s.mode)
}

export function range(from: string, until: string): Schema['ImportRange'] {
  const start = new Date(from), end = new Date(until)
  if (!(start < end)) throw new ApiError(422)
  return { from: start.toISOString(), until: end.toISOString() }
}
