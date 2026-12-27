import { ApiError, id, type Schema, type WorkspaceRequest } from './api.ts'
import { list } from './sources-data.ts'

export type Provider = Schema['AgentProvider']
export type Target = Schema['AgentTarget']
export type Registration = Schema['AgentProviderInput']
// RegistryDefinition 的 $ref 同層另有必填 id，產生的型別只帶入欄位。
export type Definition = Schema['RegistryDefinition'] & { id: string }
export type Role = Definition['role']
export type Capability = Definition['capabilities'][number]
export const roles = { pm: 'PM', rd: 'RD', reviewer: 'Reviewer', qa: 'QA' }
export const capabilities = {
  text: '文字', image: '圖片', structured: '結構化輸出', read: '讀取', search: '搜尋',
  command: '指令', test: '測試', modify: '修改', commit: '提交', mr: '合併請求',
}
export const protocols = {
  responses: 'Responses', chat_completions: 'Chat Completions', mcp: '互動 MCP',
  bridge: '常駐 Bridge', 'a2a_1.0': 'A2A 1.0',
}
export const kinds = { managed: '代管模型', external: '外部 Agent', corgi: 'Corgi' }
export const services = {
  llm: ['responses', 'chat_completions'], mcp: ['mcp'], bridge: ['bridge'], a2a: ['a2a_1.0'], corgi: ['a2a_1.0'],
} as const
export type Service = keyof typeof services
export function registration(grantId: string, service: Service, protocol: string): Registration {
  if (service === 'llm' && (protocol === 'responses' || protocol === 'chat_completions'))
    return { grantId, kind: 'managed', protocol }
  if (service === 'corgi' && protocol === 'a2a_1.0') return { grantId, kind: 'corgi', protocol }
  if ((service === 'a2a' && protocol === 'a2a_1.0') || (service === 'bridge' && protocol === 'bridge') ||
      (service === 'mcp' && protocol === 'mcp')) return { grantId, kind: 'external', protocol }
  throw new ApiError(400)
}

export function pairable(p: Provider) {
  return p.registration.kind === 'external' && ['mcp', 'bridge'].includes(p.registration.protocol)
}
export function available(t: Target) {
  return t.state === 'available' && ['consultation', 'execution'].includes(t.mode)
}
export function canTrial(d: Definition, targets: Target[]) {
  return d.role === 'pm' && targets.some(t => available(t) && t.alias === d.targetAlias &&
    t.definitions.some(item => item.role === 'pm' && item.definitionId === d.id))
}

export async function registry(send: WorkspaceRequest, signal: AbortSignal, workspaceId: string) {
  const { data } = await send<Schema['RegistryRegistry']>('/agents', { signal })
  signal.throwIfAborted()
  const grants = await list<Schema['Grant']>(send, '/connection-grants', signal, g => g)
  const definitions = data.definitions.map(row => {
    if (!('id' in row) || typeof row.id !== 'string') throw new ApiError(502)
    return { ...row, id: id(row.id) }
  })
  return { ...data, definitions, knownGrants: grants.map(g => g.grantId), grants: grants.filter(g => g.workspaceId === workspaceId && !g.revokedAt &&
    g.serviceKind && Object.hasOwn(services, g.serviceKind) && (g.actions.includes('discover') || g.actions.includes('invoke'))) }
}

export async function detail(send: WorkspaceRequest, signal: AbortSignal, providerId: string) {
  const path = '/agent-providers/' + id(providerId)
  const { data: provider, etag } = await send<Provider>(path, { signal })
  if (provider.providerId !== providerId || !etag) throw new ApiError(412)
  const targets = pairable(provider) || !provider.sync.lastSuccessAt || provider.binding.state !== 'active'
    ? [] : await list<Target>(send, path + '/catalog', signal, t => t)
  signal.throwIfAborted()
  return { provider, etag, path, targets }
}
