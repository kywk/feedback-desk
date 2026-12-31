import { h } from 'vue'
import type { Schema } from './api.ts'
import { numberField, validNumber } from './agent-data.ts'
import { facts } from './layout.ts'

type Policy = Schema['RunPolicy']
const labels: Record<keyof Policy, string> = {
  heartbeatSeconds: '心跳間隔（秒）', missedHeartbeats: '連失查證次數', leaseSeconds: '短租期（秒）',
  warnSeconds: '無進展警告（秒）', stallSeconds: '無進展停損（秒）', timeoutSeconds: '單次總期限（秒）',
  maxRetries: '自動重試次數', sameErrorLimit: '同錯停損次數', unchangedFailureLimit: '成果未變的測試失敗次數',
  roundTripLimit: '階段往返上限', toolLimit: '工具次數上限', maxDepth: '執行拆分深度上限',
  tokenLimit: '執行 Token 上限', costLimitMicros: '執行費用上限（微單位）',
}
const keys = Object.keys(labels) as (keyof Policy)[]
const min = (key: keyof Policy) => ['maxRetries', 'maxDepth', 'tokenLimit', 'costLimitMicros'].includes(key) ? 0 : 1

export function policyError(p?: Policy) {
  if (!p) return ''
  if (keys.some(k => !validNumber(p[k], min(k)))) return '請填妥所有執行限制，數值須為範圍內的整數。'
  if (p.leaseSeconds <= p.heartbeatSeconds * p.missedHeartbeats) return '短租期須長於心跳間隔乘以連失次數。'
  if (p.warnSeconds >= p.stallSeconds) return '無進展警告須早於停損。'
  return ''
}

export const policyFacts = (p: Policy) => facts(keys.map(k => [labels[k], p[k]]))

export function policyFields(target: { runPolicy?: Policy }, base: Schema['WorkspaceDispatchPolicy'], stage = false) {
  const p = target.runPolicy
  return h('fieldset', { class: 'stack' }, [
    h('legend', '心跳及停損'),
    h('label', { class: 'row' }, [h('input', { type: 'checkbox', checked: !!p, onChange() {
      if (p) delete target.runPolicy
      else target.runPolicy = stage && base.runPolicy ? { ...base.runPolicy } : {
        heartbeatSeconds: 30, missedHeartbeats: 3, leaseSeconds: 120, warnSeconds: 600, stallSeconds: 1200,
        timeoutSeconds: 3600, maxRetries: 2, sameErrorLimit: 3, unchangedFailureLimit: 2, roundTripLimit: 4,
        toolLimit: 50, maxDepth: 2, tokenLimit: base.workspaceTokens, costLimitMicros: base.itemCostMicros,
      }
    } }), stage ? '覆寫工作區執行政策' : '設定工作區執行政策']),
    h('small', '人工等待另計。組織、工作區、單卡及階段限制取嚴，變更不延長在途期限。'),
    p ? keys.map(k => numberField(labels[k], p[k], v => { p[k] = v }, min(k))) :
      stage && base.runPolicy ? h('details', [h('summary', '沿用工作區執行政策'), policyFacts(base.runPolicy)]) :
        h('small', '沿用預設執行政策。'),
    policyError(p) && h('p', { role: 'alert' }, policyError(p)),
  ])
}
