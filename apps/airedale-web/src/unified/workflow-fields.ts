import { copy } from '../locales/sdlc-work.ts'
import { policyFields } from './decision-fields.ts'
import { h, type VNodeChild } from 'vue'
import { button, field, select } from './controls.ts'
import { tabList, tabPanel, type Tab } from './layout.ts'
import { checks, contexts, events, fields, formats, kinds, limits, sources,
  type Condition, type Definition, type Node } from './workflow-data.ts'

const tabs = (): Tab<string>[] => [
  { key: 'basic', label: copy.basic, icon: 'edit' }, { key: 'agent', label: copy.agent, icon: 'spark' },
  { key: 'rules', label: copy.rules, icon: 'link' }, { key: 'io', label: copy.io, icon: 'list' },
  { key: 'paths', label: copy.paths, icon: 'workflow' }, { key: 'limits', label: copy.limits, icon: 'clock' },
]
function pick<T extends string>(label: string, value: T, choices: readonly T[], change: (v: T) => void) {
  const options = choices.includes(value) ? [...choices] : [{ value, label: value || copy.choose }, ...choices]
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
  return field(copy.lines(label), values.join('\n'), v => change(v ? v.split('\n') : []), true)
}
const basic = (): Condition => ({ field: 'priority', operator: 'equals', value: 'P1' })
function expression(c: Condition, set: (c: Condition) => void): VNodeChild {
  const group = 'conditions' in c
  return h('div', { class: 'wf-expression stack' }, [
    choose(copy.operator, 'artifact' in c ? 'artifact' : c.operator,
      { equals: copy.equals, in: copy.inSet, artifact: copy.artifact, and: copy.and, or: copy.or }, op => {
        if (op === 'artifact') set({ artifact: 'summary' })
        else if (op === 'and' || op === 'or') set({ operator: op, conditions: [basic()] })
        else if (op === 'in') set({ operator: op, field: 'priority', values: ['P1'] })
        else set(basic())
      }),
    group ? [
      ...c.conditions.map((child, i) => h('div', [
        expression(child, v => { c.conditions[i] = v }),
        button(copy.removeCondition, () => c.conditions.splice(i, 1), false, c.conditions.length === 1),
      ])), button(copy.addCondition, () => c.conditions.push(basic())),
    ] : 'artifact' in c ? field(copy.resultKey, c.artifact, v => { c.artifact = v }) : [
      pick(copy.field, c.field, fields, v => { c.field = v }),
      'values' in c ? lines(copy.set, c.values, v => { c.values = v }) : field(copy.value, c.value, v => { c.value = v }),
    ],
  ])
}
function condition(label: string, c: Condition | undefined, set: (c?: Condition) => void) {
  return [toggle(label, !!c, on => set(on ? basic() : undefined)), c && expression(c, set)]
}
function paths(d: Definition, node: Node, humans: string[]) {
  return [
    h('small', copy.pathHint),
    ...d.edges.map((edge, i) => edge.from === node.nodeId && h('section', { class: 'ds-group' }, [
      h('h3', copy.path(i + 1)),
      choose(copy.event, edge.event, events, event => {
        const { from, to, priority, condition } = edge
        const common = { from, to, priority, ...condition && { condition } }
        d.edges[i] = event === 'return' ? { ...common, event, maxVisits: 1, maxSeconds: 3600, maxCostMicros: 0,
          escalationNodeId: humans[0] ?? '' } : { ...common, event }
      }),
      pick(copy.targetNode, edge.to, d.nodes.map(n => n.nodeId), v => { edge.to = v }),
      field(copy.priority, String(edge.priority), v => { edge.priority = integer(v) }),
      edge.event === 'return' && [
        field(copy.maxVisits, String(edge.maxVisits), v => { edge.maxVisits = integer(v) }),
        field(copy.maxSeconds, String(edge.maxSeconds), v => { edge.maxSeconds = integer(v) }),
        field(limits.maxCostMicros, String(edge.maxCostMicros), v => { edge.maxCostMicros = integer(v) }),
        pick(copy.escalate, edge.escalationNodeId, humans, v => { edge.escalationNodeId = v }),
      ],
      ...condition(copy.condition, edge.condition, v => { if (v) edge.condition = v; else delete edge.condition }),
      button(copy.removePath, () => d.edges.splice(i, 1)),
    ])),
    button(copy.addPath, () => d.edges.push({ from: node.nodeId, event: 'complete', priority: 0,
      to: d.nodes[d.nodes.indexOf(node) + 1]?.nodeId ?? d.nodes[0].nodeId })),
  ]
}
const integer = (v: string) => /^\d+$/.test(v) ? Number(v) : NaN
function stageFields(node: Extract<Node, { kind: 'stage' }>, tab: string, humans: string[]): VNodeChild[] {
  const p = node.processor
  if (tab === 'agent') return [
    choose(copy.processor, p.type, { human: copy.human, ai: copy.ai }, type => {
      const fallback = humans.find(key => key !== node.nodeId) ?? ''
      node.processor = type === 'human' ? { type, role: 'developer', approvalRequired: false }
        : { type, roles: ['developer'], skillVersionIds: [], manualNodeId: fallback, exceptionNodeId: fallback }
    }),
    p.type === 'human' ? [
      field(copy.role, p.role, v => { p.role = v }),
      ...policyFields(p),
    ] : [
      lines(copy.roles, p.roles, v => { p.roles = v }),
      lines(copy.skills, p.skillVersionIds, v => { p.skillVersionIds = v }),
      pick(copy.manualStage, p.manualNodeId, humans, v => { p.manualNodeId = v }),
      pick(copy.exceptionStage, p.exceptionNodeId, humans, v => { p.exceptionNodeId = v }),
      !humans.length && h('p', copy.addManual),
    ],
    field(copy.helpRole, node.helpRole ?? '', v => { if (v) node.helpRole = v; else delete node.helpRole }),
  ]
  if (tab === 'rules') return [
    lines(copy.ruleIds, node.ruleVersionIds, v => { node.ruleVersionIds = v }),
    toggle(copy.contexts, !!node.contextSources,
      on => { if (on) node.contextSources = []; else delete node.contextSources }),
    node.contextSources && contexts.map(k => toggle(k, node.contextSources!.includes(k), on => {
      node.contextSources = on ? [...node.contextSources!, k] : node.contextSources!.filter(x => x !== k)
    })),
  ]
  if (tab === 'io') return [
    lines(copy.inputs, node.inputs, v => { node.inputs = v }),
    ...node.outputs.map((o, i) => h('section', { class: 'ds-group' }, [
      field(copy.resultKey, o.key, v => { o.key = v }), toggle(copy.requiredResult, o.required, v => { o.required = v }),
      pick(copy.resultSource, o.source, sources, v => { o.source = v }),
      pick(copy.format, o.format, formats, v => { o.format = v }),
      pick(copy.method, o.verification, checks, v => { o.verification = v }),
      button(copy.removeResult, () => node.outputs.splice(i, 1)),
    ])),
    button(copy.addResult, () => node.outputs.push({ key: 'summary', required: true, source: 'summary', format: 'text', verification: 'nonempty' })),
    ...condition(copy.completion, node.completion, v => { if (v) node.completion = v; else delete node.completion }),
  ]
  return [h('small', copy.limitHint),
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
  if (kind === 'stage') d.nodes.push({ kind, nodeId, name: copy.newStage, inputs: ['ticket'], outputs: [], ruleVersionIds: [],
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
    tabList('wf', copy.properties, tabs(), tab, change),
    tabPanel('wf', tab, tab === 'basic' ? [
      h('strong', kinds[n.kind] + ' · ' + n.nodeId),
      n.kind === 'stage' && field(copy.stageName, n.name, v => { n.name = v }),
      h('label', [copy.nodeId, h('input', {
        value: n.nodeId, onChange(e: Event) {
          const el = e.target as HTMLInputElement
          if (!rename(d, n, el.value)) {
            el.value = n.nodeId
            el.setCustomValidity(copy.idHint)
            el.reportValidity()
            el.setCustomValidity('')
          }
        },
      })]),
      button(copy.entry, () => { d.entryNodeId = n.nodeId }, false, d.entryNodeId === n.nodeId),
      n.kind === 'fork' && pick(copy.join, n.joinNodeId, d.nodes.filter(x => x.kind.startsWith('join_')).map(x => x.nodeId), v => { n.joinNodeId = v }),
      n.kind === 'join_any' && choose(copy.remaining, n.remaining, { stop: copy.stop, independent: copy.independent }, v => { n.remaining = v }),
    ] : tab === 'paths' ? paths(d, n, humans) : n.kind === 'stage' ? stageFields(n, tab, humans)
      : [h('p', copy.controlHint)]),
  ]
}
