import { AccessError } from '../api.ts'

export type Policy = { category: string, days: number | null, enabled: boolean }
export type Summary = {
  categories: (Policy & { count: number, bytes: number, cleanable: boolean })[]
  organizationPolicy: Policy
  workspaceOverride: boolean
  canManageOrganization: boolean
  holds: string[]
  audit: { action: string, actorId: string, target: string, at: string }[]
}
export type Item = { category: string, id: string, caseId: string, bytes: number }
export type Preview = { items: Item[], previewId: string, expiresAt: string }
type Results = {
  '': Summary
  policy: { ok: true }
  'organization-policy': { ok: true }
  hold: { ok: true }
  preview: Preview
  execute: { items: Item[] }
}

export const uuid = /^[a-fA-F\d]{8}(-[a-fA-F\d]{4}){3}-[a-fA-F\d]{12}$/
export function retentionApi(workspace: string, token: string, signal: AbortSignal) {
  const root = '/api/v1/workspaces/' + encodeURIComponent(workspace) + '/retention'
  return async function request<K extends keyof Results>(action: K, body?: unknown): Promise<Results[K]> {
    const headers = new Headers({ Authorization: 'Bearer ' + token })
    if (action) {
      headers.set('Idempotency-Key', crypto.randomUUID())
      headers.set('Content-Type', 'application/json')
    }
    const response = await fetch(action ? root + '/' + action : root, {
      method: !action ? 'GET' : ['preview', 'execute'].includes(action) ? 'POST' : 'PUT',
      headers, body: JSON.stringify(body), cache: 'no-store', redirect: 'error', mode: 'same-origin',
      signal: AbortSignal.any([signal, AbortSignal.timeout(30000)]),
    })
    if (response.status !== 200) throw new AccessError(response.status)
    const result = await response.json()
    signal.throwIfAborted()
    return result
  }
}
