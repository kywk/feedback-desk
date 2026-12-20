import { AccessError } from './api.ts'

export const states = {
  blocked: '部署受阻', deployed: '已部署，待實測', verifying: '驗證中',
  failed: '驗證失敗', inconclusive: '證據不足', passed: '驗證通過',
}
type Pair = { planId: string, environmentId: string }
export type Check = Pair & { state: keyof typeof states, deploymentDigest?: string, evidenceDigest?: string }
export type Resolution = {
  ticketId: string
  cases: { caseId: string, ticketIds: string[] }[]
  checks: Check[]
}
export type Change =
  | { path: 'case-links', body: { action: 'create', title: string } | { action: 'confirm' | 'release', caseId: string } }
  | { path: 'verifications', body: Pair & ({ mode: 'inspect' | 'whippet' } | { mode: 'manual', manual: {
      deploymentDigest: string, executedAt: string, coverage: string[], proofId: string,
      result: 'passed' | 'failed' | 'inconclusive'
    } }) }
  | { path: 'invitations', body: Pair & { evidenceDigest: string, summary: string, version: string, steps: string[] } }

export const uuid7 = /^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/
const id = (s: string) => typeof s === 'string' && uuid7.test(s)
const digest = (s?: string) => typeof s === 'string' && /^sha256:[0-9a-f]{64}$/.test(s)

export function validateResolution(tid: string, item: Resolution) {
  if (item.ticketId !== tid || !id(tid)) throw new AccessError(403)
  if (!Array.isArray(item.cases) || !item.cases.every(c => id(c.caseId) &&
    Array.isArray(c.ticketIds) && c.ticketIds.length && c.ticketIds.every(id) &&
    new Set(c.ticketIds).size === c.ticketIds.length) ||
    !Array.isArray(item.checks) || !item.checks.every(c => id(c.planId) && id(c.environmentId) &&
      typeof c.state === 'string' && Object.hasOwn(states, c.state) &&
      (c.deploymentDigest === undefined || digest(c.deploymentDigest)) &&
      (c.state === 'passed' ? digest(c.deploymentDigest) && digest(c.evidenceDigest) : c.evidenceDigest === undefined)))
    throw new AccessError(422)
  return item
}
