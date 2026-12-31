import assert from 'node:assert/strict'
import { randomUUIDv7 as uuid } from 'node:crypto'
import test from 'node:test'
import { setImmediate as settle } from 'node:timers/promises'
import { mount } from './test-renderer.mjs'
import { ApiError } from './src/unified/api.ts'
import { readCard } from './src/unified/work-data.ts'
import { rename } from './src/unified/workflow-fields.ts'
import { Workflow } from './src/unified/workflow.ts'
import { differences, parseYaml, yaml } from './src/unified/workflow-data.ts'
import { applicable, canTransfer } from './src/unified/workflow-transfer.ts'
import { Delivery } from './src/unified/work-delivery.ts'

const workspaceId = uuid(), workflowId = uuid(), activeVersionId = uuid(), validationId = uuid()
const stage = { nodeId: 'work', kind: 'stage', name: '人工核對', processor: { type: 'human', role: 'developer', approvalRequired: true },
  ruleVersionIds: [uuid()], inputs: ['ticket'], outputs: [{ key: 'report', format: 'text', source: 'summary', required: true, verification: 'nonempty' }],
  contextSources: ['ticket'], limits: { maxRetries: 0, totalSeconds: 42 },
  completion: { operator: 'and', conditions: [{ artifact: 'report' }, { operator: 'in', field: 'priority', values: ['P0', 'P1'] }] } }
const definition = { entryNodeId: 'work', nodes: [stage, { nodeId: 'end', kind: 'end' }],
  edges: [{ from: 'work', event: 'approve', priority: 1, to: 'end' }] }
const receipt = { state: 'recorded' }
const draft = { workspaceId, workflowId, draftRevision: 1, definition, activeVersionId }
const versions = [{ workflowVersionId: activeVersionId, version: 1, publishedAt: new Date().toISOString() }]
const editor = { draft, templates: { manual: definition }, versions }
const read = { data: editor, etag: '"draft1"' }
const ctx = request => ({ request, workspace: { workspaceId, roles: ['workspace_admin', 'developer'] },
  principal: { kind: 'human' }, allowed: new Set(['workflow']), workspaceAdmin: true, signal: new AbortController().signal })
const click = async (ui, text) => { await ui.click(text); await settle() }
const edit = (el, value) => el.props.onInput({ target: { value } })

test('D03 YAML preserves typed conditions and order, locates diagnostics and rejects non-definition fields', () => {
  const text = yaml(definition)
  const parsed = parseYaml(text)
  assert.deepEqual(parsed.value, definition)
  const { start, end } = parsed.locate('/nodes/0/outputs/0/key')
  assert.equal(text.slice(start, end), 'report')
  for (const bad of ['nodes: []\nnodes: []', 'nodes: &x []', 'nodes: *x', 'nodes: !tag []',
    'nodes: []\n---\nnodes: []', 'nodes: []\nreceipt: {}', 'nodes: []\n__proto__: {}', 'nodes: []\n1: x'])
    assert.throws(() => parseYaml(bad + '\nedges: []'))
  for (const bad of [{ processor: { ...stage.processor, token: 'test' } }, { ruleVersionIds: ['wrong'] },
    { completion: { operator: 'or', conditions: [{ script: 'test' }] } }, { limits: { totalSeconds: Infinity } }])
    assert.throws(() => yaml({ ...definition, nodes: [{ ...stage, ...bad }] }))
})

test('D03 stable identities distinguish reordering, content edits and replaced edges', () => {
  const next = { ...definition, nodes: [definition.nodes[1], { ...stage, name: '修改' }], edges: [{ ...definition.edges[0], priority: 0 }] }
  assert.deepEqual(differences(definition, next).map(c => c.kind), ['moved', 'moved', 'changed', 'added', 'removed'])
  assert.deepEqual(differences(definition, parseYaml(yaml(definition)).value), [])
})

test('D03 save and validate bind one revision and strong ETag, editing revokes validation', async t => {
  const writes = []
  const ui = mount(t, Workflow, { ctx: ctx(async (path, o) => {
    if (!o.method) return read
    writes.push({ path, ...o })
    if (o.method === 'PUT') return { data: { draft: { ...draft, draftRevision: 2, definition: o.body.definition }, receipt }, etag: '"draft2"' }
    if (path.endsWith('validation')) return { data: { valid: true, draftRevision: 2, validationId, diagnostics: [], receipt } }
    return { data: { workspaceId, workflowId, validationId, draftRevision: 2, version: 2, receipt } }
  }) })
  await settle()
  assert.equal(ui.nodes('button').filter(x => x.props.role === 'tab').length, 6)
  edit(ui.node('input'), '核對成果')
  await click(ui, 'YAML')
  assert.match(ui.node('textarea').props.value, /核對成果/)
  edit(ui.node('textarea'), yaml(definition))
  await click(ui, '看板')
  await click(ui, '儲存草稿')
  await click(ui, '驗證草稿')
  await click(ui, '發布版本')
  edit(ui.node('input'), '再改')
  await settle()
  assert.doesNotMatch(ui.text(), /確認發布/)
  await click(ui, '發布版本')
  assert.equal(writes.length, 2)
  await click(ui, '儲存草稿')
  assert.match(ui.text(), /重新讀取/)
  assert.doesNotMatch(ui.text(), /核對成果|再改/)
  assert.deepEqual(writes[0].body, { draftRevision: 1, definition })
  assert.equal(writes[0].match, '"draft1"')
  assert.equal(writes[1].match, '"draft2"')
  assert.equal(new Set(writes.map(x => x.key)).size, 3)
})

test('D03 publication requires the validation receipt, then rereads the active draft', async t => {
  const calls = []
  const ui = mount(t, Workflow, { ctx: ctx(async (path, o) => {
    calls.push({ path, ...o })
    if (!o.method) return read
    return { data: { valid: true, draftRevision: 1, diagnostics: [], validationId, receipt, workspaceId, workflowId, version: 2 } }
  }) })
  await settle()
  await click(ui, '驗證草稿')
  await click(ui, '發布版本')
  await click(ui, '確認發布')
  assert.deepEqual(calls.map(x => x.path), ['/workflow/draft', '/workflow/validation', '/workflow/versions', '/workflow/draft'])
  assert.equal(calls[2].expected, 201)
  assert.equal(calls[2].match, '"draft1"')
  assert.deepEqual(calls[2].body, { draftRevision: 1, validationId })
  assert.match(ui.text(), /已發布版本 2/)
})

test('D03 late comparisons preserve edits and denied save clears the whole editor', async t => {
  const pending = Promise.withResolvers()
  const ui = mount(t, Workflow, { ctx: ctx(async (path, o) => {
    if (path.includes('?')) return pending.promise
    if (o.method) throw new ApiError(403)
    return read
  }) })
  await settle()
  const comparing = ui.click('比較版本')
  edit(ui.node('input'), '尚未儲存')
  pending.resolve({ data: { ...editor, comparison: { definition, changes: [], workflowVersionId: activeVersionId } } })
  await comparing
  await settle()
  assert.match(ui.text(), /差異共 1 項/)
  assert.equal(ui.node('input').props.value, '尚未儲存')
  await click(ui, '儲存草稿')
  assert.match(ui.text(), /已清除/)
  assert.doesNotMatch(ui.text(), /尚未儲存|人工核對/)
})

test('D03 transfer requires fresh ticket, impact preview, explicit confirmation and reason without resending mappings', async t => {
  const ticket = { ticketId: uuid(), workflowVersionId: uuid(), sourceRevision: 'r', inputRevision: 'i', controlVersion: 2, round: 1 }
  const current = { workItemId: uuid(), visit: { nodeId: 'old', sequence: 2, visitId: uuid() } }
  const detail = { ...ticket, sourceState: 'open', control: 'active', allowedActions: [], delivery: {},
    workItems: [{ workspaceId, ticket, current, state: 'waiting_human', warnings: [] }] }
  const preview = { previewId: uuid(), previewRevision: 4, targetVersionId: activeVersionId, ticket, receipt,
    expiresAt: new Date(Date.now() + 60000).toISOString(), impacts: [{ current, targetNodeId: 'work',
      reconciliationRequired: false, pendingTaskIds: [], invalidatedApprovalIds: [], invalidatedResults: [] }] }
  assert.equal(applicable({ ...preview, expiresAt: 'invalid' }), false)
  assert.equal(applicable({ ...preview, impacts: [{ targetNodeId: null }] }), false)
  assert.equal(applicable({ ...preview, impacts: [{ targetNodeId: 'work', reconciliationRequired: true }] }), false)
  assert.equal(canTransfer({ ...ctx(), workspace: { roles: ['workspace_admin'] } }, detail), false)
  const calls = []
  const context = ctx(async (path, o) => {
    if (path === '/workflow/draft') return read
    if (!o.method) return { data: detail, etag: '"ticket"' }
    calls.push({ path, ...o })
    return { data: path.endsWith('preview') ? preview : { previewId: preview.previewId, ticket: { ...ticket, workflowVersionId: activeVersionId }, receipt } }
  })
  const ui = mount(t, Delivery, { ctx: context, signal: context.signal, ticket: detail, etag: '"ticket"' })
  await click(ui, '移轉整單流程')
  edit(ui.node('input'), 'work')
  await click(ui, '預覽移轉影響')
  await click(ui, '確認整單移轉')
  assert.equal(calls.length, 1)
  edit(ui.node('textarea'), '合成移轉')
  ui.nodes('input').at(-1).props.onChange({ target: { checked: true } })
  await click(ui, '確認整單移轉')
  assert.deepEqual(calls[0].body.mappings, [{ from: 'old', to: 'work' }])
  assert.equal(calls[1].match, '"ticket"')
  assert.deepEqual(calls[1].body, { ticket, targetVersionId: activeVersionId, previewId: preview.previewId,
    previewRevision: 4, reason: '合成移轉' })
})

test('D03 changing an ID preserves in-graph references, including fallback and bounded returns', () => {
  const graph = structuredClone(definition)
  const ai = { ...structuredClone(stage), nodeId: 'ai', processor: { type: 'ai', roles: ['reviewer'],
    manualNodeId: 'work', exceptionNodeId: 'work', skillVersionIds: [uuid()] } }
  graph.nodes.push(ai)
  graph.edges.push({ event: 'return', from: 'ai', to: 'work', priority: 1, maxVisits: 3, maxSeconds: 60,
    maxCostMicros: 100, escalationNodeId: 'work' })
  assert.equal(rename(graph, graph.nodes[0], 'end'), false)
  assert.equal(rename(graph, graph.nodes[0], 'manual'), true)
  assert.equal(graph.entryNodeId, 'manual')
  assert.equal(graph.edges[1].escalationNodeId, 'manual')
  assert.equal(ai.processor.exceptionNodeId, 'manual')
  assert.deepEqual(parseYaml(yaml(graph)).value, graph)
})

test('D04 rejects join completion outside the projected group', async () => {
  const key = uuid(), member = uuid(), join = { memberIds: [member], completedIds: [uuid()] }
  const item = { workspaceId, current: { workItemId: key }, detail: { joins: [join] } }
  const page = ctx(async () => ({ data: item, etag: '"card"' }))
  await assert.rejects(readCard(page, key, page.signal), { status: 403 })
  join.completedIds = [member]
  assert.equal((await readCard(page, key, page.signal)).item, item)
})

test('D03 aborted and weak ETag reads cannot expose or mutate the draft', async t => {
  const controller = new AbortController(), late = Promise.withResolvers()
  const ui = mount(t, Workflow, { ctx: { ...ctx(() => late.promise), signal: controller.signal } })
  controller.abort()
  late.resolve(read)
  await settle()
  assert.doesNotMatch(ui.text(), /人工核對|發布版本/)
  const weak = mount(t, Workflow, { ctx: ctx(async () => ({ ...read, etag: 'W/"draft"' })) })
  await settle()
  assert.match(weak.text(), /重新讀取/)
  assert.doesNotMatch(weak.text(), /人工核對|儲存草稿/)
})
