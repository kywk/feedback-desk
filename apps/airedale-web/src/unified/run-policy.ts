import { numbers } from '../locale.ts'
import { runText as t, policyLabels } from '../locales/sdlc-ops.ts'
import { h } from 'vue'
import type { Schema } from './api.ts'
import { numberField, validNumber } from './agent-data.ts'
import { facts } from './layout.ts'

type Policy = Schema['RunPolicy']
const labels: Record<keyof Policy, string> = policyLabels
const number = numbers()
const keys = Object.keys(labels) as (keyof Policy)[]
const min = (key: keyof Policy) => ['maxRetries', 'maxDepth', 'tokenLimit', 'costLimitMicros'].includes(key) ? 0 : 1

export function policyError(p?: Policy) {
  if (!p) return ''
  if (keys.some(k => !validNumber(p[k], min(k)))) return t.invalidPolicy
  if (p.leaseSeconds <= p.heartbeatSeconds * p.missedHeartbeats) return t.invalidLease
  if (p.warnSeconds >= p.stallSeconds) return t.invalidWarning
  return ''
}

export const policyFacts = (p: Policy) => facts(keys.map(k => [labels[k], number(p[k])]))

export function policyFields(target: { runPolicy?: Policy }, base: Schema['WorkspaceDispatchPolicy'], stage = false) {
  const p = target.runPolicy
  return h('fieldset', { class: 'stack' }, [
    h('legend', t.limits),
    h('label', { class: 'row' }, [h('input', { type: 'checkbox', checked: !!p, onChange() {
      if (p) delete target.runPolicy
      else target.runPolicy = stage && base.runPolicy ? { ...base.runPolicy } : {
        heartbeatSeconds: 30, missedHeartbeats: 3, leaseSeconds: 120, warnSeconds: 600, stallSeconds: 1200,
        timeoutSeconds: 3600, maxRetries: 2, sameErrorLimit: 3, unchangedFailureLimit: 2, roundTripLimit: 4,
        toolLimit: 50, maxDepth: 2, tokenLimit: base.workspaceTokens, costLimitMicros: base.itemCostMicros,
      }
    } }), stage ? t.override : t.setPolicy]),
    h('small', t.strict),
    p ? keys.map(k => numberField(labels[k], p[k], v => { p[k] = v }, min(k))) :
      stage && base.runPolicy ? h('details', [h('summary', t.inherited), policyFacts(base.runPolicy)]) :
        h('small', t.defaultPolicy),
    policyError(p) && h('p', { role: 'alert' }, policyError(p)),
  ])
}
