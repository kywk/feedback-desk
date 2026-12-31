import { policyFields } from './decision-fields.ts'
import { h, type VNodeChild } from 'vue'
import { button, field, select } from './controls.ts'
import { tabList, tabPanel, type Tab } from './layout.ts'
import { checks, contexts, events, fields, formats, kinds, limits, sources,
  type Condition, type Definition, type Node } from './workflow-data.ts'

const tabs: Tab<string>[] = [
  { key: 'basic', label: '基本設定', icon: 'edit' }, { key: 'agent', label: 'Agent 與 Skills', icon: 'spark' },
  { key: 'rules', label: 'AGENTS.md 與 Context', icon: 'link' }, { key: 'io', label: '輸入及成果', icon: 'list' },
  { key: 'paths', label: '路徑與條件', icon: 'workflow' }, { key: 'limits', label: '心跳及停損', icon: 'clock' },
]
function pick<T extends string>(label: string, value: T, choices: readonly T[], change: (v: T) => void) {
  const options = choices.includes(value) ? [...choices] : [{ value, label: value || '請選擇' }, ...choices]
  return h('label', [label, select(label, value, options, v => change(v as T))])
}
export function choose<T extends string>(label: string, value: T, choices: Record<T, string>, change: (v: T) => void) {
  return h('label', [label, select(label, value, Object.keys(choices).map(k => ({ value: k, label: choices[k as T] })), v => change(v as T))])
}
function toggle(label: string, checked: boolean, change: (v: boolean) => void) {
  return h('label', { class: 'ds-check' }, [h('input', { type: 'checkbox', checked,
    onChange: (e: Event) => change((e.target as HTMLInputElement).checked) }), label])
}
function lines(label: string, values: string[], change: (v: string[]) => void) {
  return field(label + '（每行一項）', values.join('\n'), v => change(v ? v.split('\n') : []), true)
}
const basic = (): Condition => ({ field: 'priority', operator: 'equals', value: 'P1' })
function expression(c: Condition, set: (c: Condition) => void): VNodeChild {
  const group = 'conditions' in c
  return h('div', { class: 'wf-expression stack' }, [
    choose('運算', 'artifact' in c ? 'artifact' : c.operator,
      { equals: '等於', in: '屬於集合', artifact: '有效成果', and: '全部符合', or: '任一符合' }, op => {
        if (op === 'artifact') set({ artifact: 'summary' })
        else if (op === 'and' || op === 'or') set({ operator: op, conditions: [basic()] })
        else if (op === 'in') set({ operator: op, field: 'priority', values: ['P1'] })
        else set(basic())
      }),
    group ? [
      ...c.conditions.map((child, i) => h('div', [
        expression(child, v => { c.conditions[i] = v }),
        button('移除子條件', () => c.conditions.splice(i, 1), false, c.conditions.length === 1),
      ])), button('新增子條件', () => c.conditions.push(basic())),
    ] : 'artifact' in c ? field('成果鍵', c.artifact, v => { c.artifact = v }) : [
      pick('欄位', c.field, fields, v => { c.field = v }),
      'values' in c ? lines('集合', c.values, v => { c.values = v }) : field('比較值', c.value, v => { c.value = v }),
    ],
  ])
}
function condition(label: string, c: Condition | undefined, set: (c?: Condition) => void) {
  return [toggle(label, !!c, on => set(on ? basic() : undefined)), c && expression(c, set)]
}
function paths(d: Definition, node: Node, humans: string[]) {
  return [
    h('small', '同事件依優先序由小到大選路。平行分出會走所有符合的路徑。'),
    ...d.edges.map((edge, i) => edge.from === node.nodeId && h('section', { class: 'ds-group' }, [
      h('h3', '路徑 ' + (i + 1)),
      choose('事件', edge.event, events, event => {
        const { from, to, priority, condition } = edge
        const common = { from, to, priority, ...condition && { condition } }
        d.edges[i] = event === 'return' ? { ...common, event, maxVisits: 1, maxSeconds: 3600, maxCostMicros: 0,
          escalationNodeId: humans[0] ?? '' } : { ...common, event }
      }),
      pick('目標節點', edge.to, d.nodes.map(n => n.nodeId), v => { edge.to = v }),
      field('優先序', String(edge.priority), v => { edge.priority = integer(v) }),
      edge.event === 'return' && [
        field('退修次數上限', String(edge.maxVisits), v => { edge.maxVisits = integer(v) }),
        field('退修秒數上限', String(edge.maxSeconds), v => { edge.maxSeconds = integer(v) }),
        field(limits.maxCostMicros, String(edge.maxCostMicros), v => { edge.maxCostMicros = integer(v) }),
        pick('超限轉人工', edge.escalationNodeId, humans, v => { edge.escalationNodeId = v }),
      ],
      ...condition('設定路徑條件', edge.condition, v => { if (v) edge.condition = v; else delete edge.condition }),
      button('移除路徑', () => d.edges.splice(i, 1)),
    ])),
    button('新增路徑', () => d.edges.push({ from: node.nodeId, event: 'complete', priority: 0,
      to: d.nodes[d.nodes.indexOf(node) + 1]?.nodeId ?? d.nodes[0].nodeId })),
  ]
}
const integer = (v: string) => /^\d+$/.test(v) ? Number(v) : NaN
function stageFields(node: Extract<Node, { kind: 'stage' }>, tab: string, humans: string[]): VNodeChild[] {
  const p = node.processor
  if (tab === 'agent') return [
    choose('處理者', p.type, { human: '人工', ai: 'AI 群組' }, type => {
      const fallback = humans.find(key => key !== node.nodeId) ?? ''
      node.processor = type === 'human' ? { type, role: 'developer', approvalRequired: false }
        : { type, roles: ['developer'], skillVersionIds: [], manualNodeId: fallback, exceptionNodeId: fallback }
    }),
    p.type === 'human' ? [
      field('人工角色', p.role, v => { p.role = v }),
      ...policyFields(p),
    ] : [
      lines('AI 角色', p.roles, v => { p.roles = v }),
      lines('技能版本 ID', p.skillVersionIds, v => { p.skillVersionIds = v }),
      pick('人工替代階段', p.manualNodeId, humans, v => { p.manualNodeId = v }),
      pick('例外處理階段', p.exceptionNodeId, humans, v => { p.exceptionNodeId = v }),
      !humans.length && h('p', '請先新增可交付同等成果的人工階段。'),
    ],
    field('求助角色', node.helpRole ?? '', v => { if (v) node.helpRole = v; else delete node.helpRole }),
  ]
  if (tab === 'rules') return [
    lines('階段規範版本 ID', node.ruleVersionIds, v => { node.ruleVersionIds = v }),
    toggle('指定 Context 來源（未指定沿用工作區政策）', !!node.contextSources,
      on => { if (on) node.contextSources = []; else delete node.contextSources }),
    node.contextSources && contexts.map(k => toggle(k, node.contextSources!.includes(k), on => {
      node.contextSources = on ? [...node.contextSources!, k] : node.contextSources!.filter(x => x !== k)
    })),
  ]
  if (tab === 'io') return [
    lines('輸入 ticket 或上游成果鍵', node.inputs, v => { node.inputs = v }),
    ...node.outputs.map((o, i) => h('section', { class: 'ds-group' }, [
      field('成果鍵', o.key, v => { o.key = v }), toggle('必備成果', o.required, v => { o.required = v }),
      pick('人工成果來源', o.source, sources, v => { o.source = v }),
      pick('格式', o.format, formats, v => { o.format = v }),
      pick('驗證方式', o.verification, checks, v => { o.verification = v }),
      button('移除成果', () => node.outputs.splice(i, 1)),
    ])),
    button('新增成果', () => node.outputs.push({ key: 'summary', required: true, source: 'summary', format: 'text', verification: 'nonempty' })),
    ...condition('附加完成條件', node.completion, v => { if (v) node.completion = v; else delete node.completion }),
  ]
  return [h('small', '留空沿用工作區政策。心跳不重設進度，人工等待另計。'),
    ...(Object.keys(limits) as (keyof typeof limits)[]).map(k => field(limits[k], String(node.limits?.[k] ?? ''), v => {
      if (v) (node.limits ??= {})[k] = integer(v)
      else if (node.limits) {
        delete node.limits[k]
        if (!Object.keys(node.limits).length) delete node.limits
      }
    }))]
}
export function addNode(d: Definition, kind: Node['kind']) {
  let i = d.nodes.length + 1
  while (d.nodes.some(n => n.nodeId === kind + i)) i++
  const nodeId = kind + i
  if (!d.nodes.length) d.entryNodeId = nodeId
  if (kind === 'stage') d.nodes.push({ kind, nodeId, name: '新階段', inputs: ['ticket'], outputs: [], ruleVersionIds: [],
    processor: { type: 'human', role: 'developer', approvalRequired: false } })
  else if (kind === 'fork') d.nodes.push({ kind, nodeId, joinNodeId: d.nodes.find(n => n.kind.startsWith('join_'))?.nodeId ?? '' })
  else if (kind === 'join_any') d.nodes.push({ kind, nodeId, remaining: 'stop' })
  else d.nodes.push({ kind, nodeId })
}
// A rename changes the stage identity for future versions. Update references inside this definition only.
export function rename(d: Definition, n: Node, next: string) {
  const old = n.nodeId
  if (old === next || d.nodes.some(other => other.nodeId === next) || !/^[A-Za-z][A-Za-z0-9_-]{0,63}$/.test(next)) return false
  n.nodeId = next
  if (d.entryNodeId === old) d.entryNodeId = next
  for (const node of d.nodes) {
    if (node.kind === 'fork' && node.joinNodeId === old) node.joinNodeId = next
    if (node.kind !== 'stage' || node.processor.type !== 'ai') continue
    if (node.processor.manualNodeId === old) node.processor.manualNodeId = next
    if (node.processor.exceptionNodeId === old) node.processor.exceptionNodeId = next
  }
  for (const edge of d.edges) {
    if (edge.from === old) edge.from = next
    if (edge.to === old) edge.to = next
    if (edge.event === 'return' && edge.escalationNodeId === old) edge.escalationNodeId = next
  }
  return true
}
export function properties(d: Definition, n: Node, tab: string, change: (v: string) => void) {
  const humans = d.nodes.filter(x => x.kind === 'stage' && x.processor.type === 'human').map(x => x.nodeId)
  return [
    tabList('wf', '節點屬性', tabs, tab, change),
    tabPanel('wf', tab, tab === 'basic' ? [
      h('strong', kinds[n.kind] + ' · ' + n.nodeId),
      n.kind === 'stage' && field('階段名稱', n.name, v => { n.name = v }),
      h('label', ['節點 ID（更改後視為新節點）', h('input', {
        value: n.nodeId, onChange(e: Event) {
          const el = e.target as HTMLInputElement
          if (!rename(d, n, el.value)) {
            el.value = n.nodeId
            el.setCustomValidity('ID 必須唯一，以英文字母開頭，限 64 個英數字、底線或連字號。')
            el.reportValidity()
            el.setCustomValidity('')
          }
        },
      })]),
      button('設為入口', () => { d.entryNodeId = n.nodeId }, false, d.entryNodeId === n.nodeId),
      n.kind === 'fork' && pick('匯合點', n.joinNodeId, d.nodes.filter(x => x.kind.startsWith('join_')).map(x => x.nodeId), v => { n.joinNodeId = v }),
      n.kind === 'join_any' && choose('其餘成員', n.remaining, { stop: '停止', independent: '獨立完成' }, v => { n.remaining = v }),
    ] : tab === 'paths' ? paths(d, n, humans) : n.kind === 'stage' ? stageFields(n, tab, humans)
      : [h('p', '控制節點僅需基本設定與路徑。')]),
  ]
}
