import { isMap, isScalar, LineCounter, parseDocument, stringify, visit } from 'yaml'
import { kinds as decisionKinds, modes, targets } from './decision-data.ts'
import type { Schema } from './api.ts'

export type Definition = Schema['WorkflowDefinition']
export type Node = Schema['WorkflowNode']
export type Edge = Schema['WorkflowEdge']
export type Condition = Schema['WorkflowCondition']
export const kinds = { stage: '業務階段', branch: '條件分支', fork: '平行分出', join_all: '全部匯合', join_any: '任一匯合', end: '終點' }
export const events = { complete: '完成', approve: '核准', skip: '跳關', help: '求助', failure: '失敗', timeout: '逾時', resume: '恢復', return: '退修' }
export const limits = {
  heartbeatSeconds: '心跳間隔（秒）', missedHeartbeats: '漏報次數', warnAfterSeconds: '警告（秒）',
  stallSeconds: '無進展停損（秒）', totalSeconds: '總期限（秒）', maxRetries: '重試上限',
  maxRepeatedErrors: '重複錯誤上限', maxTokens: 'Token 上限', maxCostMicros: '費用上限（百萬分之一）',
}
export const sources = ['summary', 'changes', 'tests', 'evidenceIds'] as const
export const formats = ['text', 'markdown', 'diff', 'test_report', 'version', 'deployment', 'evidence'] as const
export const checks = ['nonempty', 'evidence', 'human_review'] as const
export const contexts = ['ticket', 'upstream', 'agents_md', 'knowledge'] as const
export const fields = ['priority', 'result', 'sourceKind', 'reason'] as const

// Closed records at every level, including nested conditions. Never pass an editor envelope to YAML.
type Check = (v: unknown, path: string) => void
function fail(path: string, reason = '格式不符'): never { throw new Error((path || '/') + ' ' + reason) }
function record(required: Record<string, Check>, optional: Record<string, Check> = {}): Check {
  return (v, path) => {
    if (!v || typeof v !== 'object' || Array.isArray(v)) fail(path)
    const keys = { ...required, ...optional }
    for (const k of Object.keys(required)) if (!Object.hasOwn(v, k)) fail(path + '/' + k, '缺少必要欄位')
    for (const [k, value] of Object.entries(v)) {
      if (!Object.hasOwn(keys, k)) fail(path + '/' + k, '未知欄位')
      keys[k](value, path + '/' + k)
    }
  }
}
function choice(key: string, variants: Record<string, Check>): Check {
  return (v, path) => {
    const value = (v as Record<string, unknown> | null)?.[key]
    if (typeof value !== 'string' || !Object.hasOwn(variants, value)) fail(path + '/' + key)
    variants[value](v, path)
  }
}
const list = (check: Check, min = 0, unique = true): Check => (v, path) => {
  if (!Array.isArray(v) || v.length < min) fail(path)
  const seen = new Set<string>()
  v.forEach((item, i) => {
    check(item, path + '/' + i)
    if (unique) {
      const key = canonical(item)
      if (seen.has(key)) fail(path + '/' + i, '項目重複')
      seen.add(key)
    }
  })
}
const pattern = (re: RegExp): Check => (v, p) => { if (typeof v !== 'string' || !re.test(v)) fail(p) }
const one = (options: readonly string[]): Check => (v, p) => { if (typeof v !== 'string' || !options.includes(v)) fail(p) }
const number = (min: number): Check => (v, p) => { if (typeof v !== 'number' || !Number.isSafeInteger(v) || v < min) fail(p) }
const bool: Check = (v, p) => { if (typeof v !== 'boolean') fail(p) }
const text = pattern(/\S/), nodeId = pattern(/^[A-Za-z][A-Za-z0-9_-]{0,63}$/)
const identifier = pattern(/^[a-f\d]{8}-[a-f\d]{4}-7[a-f\d]{3}-[89ab][a-f\d]{3}-[a-f\d]{12}$/i)
const ids = list(identifier)
const condition: Check = (v, p) => {
  if (v && typeof v === 'object' && Object.hasOwn(v, 'artifact')) return record({ artifact: nodeId })(v, p)
  const operator = text, field = one(fields), logic = record({ operator, conditions: list(condition, 1, false) })
  choice('operator', { and: logic, or: logic, equals: record({ operator, field, value: text }),
    in: record({ operator, field, values: list(text, 1) }) })(v, p)
}
const target: Check = (v, path) => {
  const type = (v as Schema['DecisionTarget'] | null)?.type
  const kind = one(Object.keys(targets))
  if (type === 'role') record({ type: kind, role: text })(v, path)
  else if (type && ['person', 'group', 'repository_maintainer'].includes(type)) record({ type: kind, id: identifier })(v, path)
  else record({ type: kind })(v, path)
}
const approval: Check = (v, path) => {
  const rule = v as Schema['ApprovalRule']
  record({ mode: one(Object.keys(modes)), targets: list(target, 1), prohibitSelfApproval: bool,
    independentReview: bool, requiredEvidence: list(text), ...rule?.mode === 'quorum' && { minimum: number(1) } })(v, path)
  if (rule.mode === 'single' && (rule.targets.length !== 1 || rule.targets[0].type !== 'person')) fail(path, '須指定一人')
  if (rule.mode === 'quorum' && rule.targets.every(t => t.type === 'person') && rule.minimum! > rule.targets.length)
    fail(path, '核准門檻超過指定人數')
}
const human: Check = (v, path) => {
  record({ type: text, role: text, approvalRequired: bool }, {
    decisionPolicy: record({ kind: one(Object.keys(decisionKinds)), owner: target, fallbackGroupId: identifier,
      calendarId: identifier, dueMinutes: number(1), reminderMinutes: list(number(1)),
      escalations: list(record({ afterMinutes: number(1), target })) }, { approval }),
  })(v, path)
  const { approvalRequired, decisionPolicy: policy } = v as Extract<Schema['WorkflowProcessor'], { type: 'human' }>
  if (!policy) return
  if (!!policy.approval !== approvalRequired || policy.kind === 'approval' && !approvalRequired)
    fail(path + '/decisionPolicy', '核准設定不一致')
  if (policy.escalations.some((e, i, all) => i && e.afterMinutes <= all[i - 1].afterMinutes))
    fail(path + '/decisionPolicy/escalations', '通知時間須遞增')
}
const base = { nodeId, kind: text }
const stage = record({
  ...base, name: text, inputs: list(text), ruleVersionIds: ids,
  processor: choice('type', {
    human,
    ai: record({ type: text, roles: list(text, 1), skillVersionIds: ids, manualNodeId: nodeId, exceptionNodeId: nodeId }),
  }),
  outputs: list(record({ key: nodeId, required: bool, format: one(formats), verification: one(checks), source: one(sources) })),
}, {
  helpRole: nodeId, completion: condition, contextSources: list(one(contexts)),
  limits(v, p) {
    record({}, Object.fromEntries(Object.keys(limits).map(k => [k, number(['maxRetries', 'maxCostMicros'].includes(k) ? 0 : 1)])))(v, p)
    if (!Object.keys(v as object).length) fail(p)
  },
})
const node = choice('kind', { stage, branch: record(base), end: record(base), fork: record({ ...base, joinNodeId: nodeId }),
  join_all: record(base), join_any: record({ ...base, remaining: one(['stop', 'independent']) }) })
const edge: Check = (v, p) => {
  const common = { from: nodeId, to: nodeId, event: one(Object.keys(events)), priority: number(0) }
  const returning = { ...common, maxVisits: number(1), maxSeconds: number(1), maxCostMicros: number(0), escalationNodeId: nodeId }
  record((v as Edge)?.event === 'return' ? returning : common, { condition })(v, p)
}
const shape = record({ nodes: list(node, 0, false), edges: list(edge, 0, false) }, { entryNodeId: nodeId })
export function definition(v: unknown): Definition {
  shape(v, '')
  return v as Definition
}
export function yaml(v: Definition) { return stringify(definition(v), { aliasDuplicateObjects: false, lineWidth: 0 }) }
export function parseYaml(source: string) {
  const lineCounter = new LineCounter()
  const doc = parseDocument(source, { lineCounter, version: '1.2', resolveKnownTags: false, prettyErrors: false })
  if (doc.errors.length || doc.warnings.length || doc.directives.yaml.explicit && doc.directives.yaml.version !== '1.2') {
    const pos = doc.errors[0]?.pos[0] ?? doc.warnings[0]?.pos[0] ?? 0
    fail('第 ' + lineCounter.linePos(pos).line + ' 行', '請使用單一 YAML 1.2 文件，檢查語法、標籤及重複鍵。')
  }
  visit(doc, {
    Alias() { fail('/', '不接受別名') },
    Node(_, n) {
      if (n.anchor || n.tag) fail('/', '不接受錨點或標籤')
      if (isMap(n) && n.items.some(pair => !isScalar(pair.key) || typeof pair.key.value !== 'string')) fail('/', '鍵必須是字串')
    },
  })
  return { value: definition(doc.toJS({ maxAliasCount: 0 })), locate(pointer: string) {
    const path = pointer.split('/').slice(1).map(k => k.replaceAll('~1', '/').replaceAll('~0', '~'))
    while (path.length && !doc.hasIn(path)) path.pop()
    const n = doc.getIn(path, true) as { range?: number[] } | null
    const [start, end] = n?.range ?? [0, 0]
    return { start, end, ...lineCounter.linePos(start) }
  } }
}
function canonical(v: unknown): string {
  if (Array.isArray(v)) return '[' + v.map(canonical).join(',') + ']'
  if (v && typeof v === 'object') return '{' + Object.entries(v).sort(([a], [b]) => a.localeCompare(b))
    .map(([k, x]) => JSON.stringify(k) + ':' + canonical(x)).join(',') + '}'
  return JSON.stringify(v)
}
export function differences(before: Definition, after: Definition) {
  const changes: Schema['WorkflowComparison']['changes'] = []
  if (before.entryNodeId !== after.entryNodeId) {
    const path = '/entryNodeId'
    changes.push(!before.entryNodeId ? { kind: 'added', after: path } : !after.entryNodeId
      ? { kind: 'removed', before: path } : { kind: 'changed', before: path, after: path })
  }
  const key = (x: Node | Edge) => 'nodeId' in x ? x.nodeId : JSON.stringify([x.from, x.event, x.to, x.priority])
  for (const group of ['nodes', 'edges'] as const) {
    const from = before[group], to = after[group], prefix = '/' + group + '/'
    const old = new Map<string, number[]>()
    from.forEach((v, i) => {
      const k = key(v)
      if (!old.has(k)) old.set(k, [])
      old.get(k)!.push(i)
    })
    to.forEach((v, i) => {
      const j = old.get(key(v))?.shift()
      if (j === undefined) return changes.push({ kind: 'added', after: prefix + i })
      const paths = { before: prefix + j, after: prefix + i }
      if (j !== i) changes.push({ kind: 'moved', ...paths })
      if (canonical(v) !== canonical(from[j])) changes.push({ kind: 'changed', ...paths })
    })
    for (const j of [...old.values()].flat()) changes.push({ kind: 'removed', before: prefix + j })
  }
  return changes
}
