import { h, type Ref } from 'vue'
import type { Policy, Registry } from '../agent-api.ts'
import { modes } from '../analysis.ts'
import { field, select, group, enabled, number, type Editor } from './fields.ts'
import { policyInput } from './inputs.ts'

type Snapshot = Awaited<ReturnType<Editor['api']['policy']>>

export function policyForm(ctx: Editor, current: Snapshot, data: Registry, routes: Ref<Policy['routes']>,
  name: (d: Registry['definitions'][number]) => string) {
  const { api, editor, button, rowKey } = ctx
  const p = current.item.policy
  const limits = [
    ['maxRounds', '追問輪數', 0], ['questionsPerRound', '每輪題數', 1], ['autoScore', '自主門檻', 8, 10],
    ['maxRisk', '風險上限', 0, 4], ['maxAttempts', '嘗試次數', 1], ['minutes', '分鐘', 1],
    ['maxParallel', '並行上限', 1], ['tokenBudget', 'Token 預算', 0],
  ] as const
  const definitions = data.definitions.filter(d => ['pm', 'rd'].includes(d.role))
  return editor('發布分析政策', async f => {
    const input = policyInput(f, routes.value, definitions)
    await api.publish(input, current.tag)
  }, [
    h('h3', '分析政策 · v' + current.item.policyRevision),
    group(enabled('enabled', p.enabled), select('模式', 'mode', Object.entries(modes), { value: p.mode }),
      ...limits.map(([key, label, min, max]) => number(label, key, p[key], min, max)),
      field('費用上限', 'costLimit', { value: p.costLimit, pattern: '(0|[1-9][0-9]{0,11})(\\.[0-9]{1,8})?' })),
    h('h3', 'PM 與 RD 路由'), h('p', '同角色優先序不可重複，數字小者優先。發布會替換全部路由。'),
    ...routes.value.map((r, i) => h('article', { key: rowKey(r) }, [group(
      select('角色定義', 'definition' + i, [['', '請選擇'], ...definitions.map(d => [d.id, name(d)])],
        { required: true, value: r.definitionId }),
      number('優先序', 'priority' + i, r.priority, 0), enabled('enabled' + i, r.enabled),
      button('移除路由', () => routes.value.splice(i, 1)))])),
    button('新增路由', () => routes.value.push({ role: '', definitionId: '', enabled: false, priority: routes.value.length })),
  ])
}
