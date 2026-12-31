import { randomUUIDv7 as uuid } from 'node:crypto'
import assert from 'node:assert/strict'
import test from 'node:test'
import { example } from './decision-fixture.mjs'
import { available, draft, inspect, submit } from './src/unified/decision-data.ts'
import { decisionPanel } from './src/unified/decision-panel.ts'
import { actions, writeCard } from './src/unified/work-data.ts'
import { definition, parseYaml, yaml } from './src/unified/workflow-data.ts'
import { decisions } from './src/unified/desk-data.ts'

function scenario() {
  const x = example(), { item, detail, voter, receipt, summary, row } = x
  const writes = [], scope = new AbortController(), signal = scope.signal
  const ctx = { workspace: { workspaceId: item.workspaceId, roles: ['reviewer', 'developer'], state: 'active' },
    principal: { userId: voter, kind: 'human', workspaceId: item.workspaceId }, allowed: new Set(['reviews', 'board']),
    page: 'reviews', signal, request: async (path, options) => {
      if (!options.method) return path.startsWith('/decisions/') ? { data: structuredClone(detail), etag: '"decision"' } :
        { data: structuredClone(item), etag: '"card"' }
      writes.push({ path, ...options })
      return { data: { receipt, ...path.endsWith('/votes') ? { decision: detail } : { item } } }
    } }
  const read = () => inspect(ctx, row.ticketId, summary, signal)
  const send = (review, action, fields) => submit(ctx, review, action, { ...draft(), reason: '已查核', ...fields }, signal)
  return { ...x, ctx, read, send, writes, scope }
}

test('D05 票決原樣帶回當輪綁定，缺證只能要求補件或退回，逾時不代投', async () => {
  const { ctx, detail, binding, read, send, writes } = scenario()
  const first = await read()
  assert.equal(writes.length, 0)
  await send(first, 'approve')
  assert.deepEqual(writes[0].body, { expected: binding, vote: 'approve', reason: '已查核' })
  assert.equal(writes[0].match, '"decision"')
  detail.missingEvidence = ['測試']
  detail.allowedActions.push('reject')
  assert.deepEqual(available(ctx, await read()), ['return', 'request_evidence'])
  await send(await read(), 'request_evidence')
  assert.ok(writes[1].path.endsWith('/votes'))
  assert.notEqual(writes[1].key, writes[0].key)
})

test('D05 自批、重票、順序、撤權和過期基底阻止送出', async () => {
  for (const change of [
    x => { x.detail.approval.proposerId = x.voter },
    x => { x.detail.approval.approvedBy.push(x.voter) },
    x => { x.policy.approval.mode = 'sequential'; x.detail.approval.nextVoterId = uuid() },
    x => { x.ctx.allowed.clear() },
    x => { x.binding.repositoryBases[0].baseRevision = 'new' },
    x => { x.summary.ref.revision++ },
    x => { x.item.workspaceId = uuid() },
  ]) {
    const x = scenario(), before = await x.read()
    change(x)
    await assert.rejects(x.send(before, 'approve'), e => [403, 412].includes(e.status))
    assert.equal(x.writes.length, 0)
  }
})

test('D04 單卡求助與決策使用單卡版本、指定選項及動作交集', async () => {
  const { ctx, read, send, detail, item, writes, summary } = scenario()
  delete detail.approval
  delete detail.policy.approval
  detail.policy.kind = summary.kind = 'clarification'
  item.state = 'needs_help'
  item.detail.pendingDecisions = []
  item.decisionActions = ['help']
  await writeCard(ctx, (await read()).card, { ticket: item.ticket, expected: item.current, action: 'help', help: detail.help }, ctx.signal)
  assert.deepEqual(writes[0].body.help, detail.help)
  item.allowedActions = ['answer', 'takeover']
  detail.allowedActions = ['choose', 'assign', 'answer', 'takeover', 'supplement', 'request_evidence']
  assert.deepEqual(available(ctx, await read()), ['answer', 'takeover'])
  item.decisionActions = ['choose', 'assign', 'supplement', 'request_evidence']
  await assert.rejects(send(await read(), 'choose', { option: '其他輪' }), { status: 412 })
  for (const action of detail.allowedActions) {
    await send(await read(), action, { option: '必填' })
    const w = writes.at(-1)
    assert.equal(w.match, '"card"')
    assert.deepEqual(w.body.decision, summary.ref)
    assert.deepEqual(w.body.expected, item.current)
    assert.ok(w.path.endsWith('/actions'))
  }
})

test('D05 逐嘗試查核，缺任一收據不得交回或重啟，不能自行提交停止證明', async () => {
  const { ctx, read, send, item, detail, writes } = scenario()
  const stop = { state: 'stopped', runId: uuid(), attemptId: uuid(), stopReceiptId: uuid(), releaseReceiptId: uuid(), reconciliationId: uuid() }
  item.allowedActions = ['reconcile', 'resume']
  item.decisionActions = ['return_ai']
  detail.allowedActions = ['reconcile', 'return_ai', 'resume']
  for (const patch of [{ state: 'unknown' }, { stopReceiptId: '' }, { releaseReceiptId: '' }, { reconciliationId: '' }]) {
    item.detail.stops = [stop, { ...stop, attemptId: uuid(), ...patch }]
    assert.deepEqual(available(ctx, await read()), ['reconcile'])
    assert.deepEqual(actions(item, ctx.workspace.roles), [])
  }
  await send(await read(), 'reconcile')
  item.detail.stops = [stop]
  await send(await read(), 'return_ai')
  for (const w of writes) assert.deepEqual(Object.keys(w.body).sort(), ['action', 'decision', 'expected', 'reason', 'ticket'])
})

test('V12 權限範圍與排序，切區時丟棄晚到回應', async () => {
  const { ctx, summary, detail, scope, row } = scenario()
  ctx.request = async path => {
    assert.equal(path, '/decisions?kind=review&limit=50&sort=blocked&decisionKind=approval&cursor=a%2Bb')
    return { data: { items: [row] } }
  }
  await decisions(ctx, 'a+b', 'blocked', 'approval')
  const late = Promise.withResolvers()
  ctx.request = () => late.promise
  const panel = decisionPanel(ctx, ctx.signal, assert.fail, assert.fail)
  const loading = panel.open(row.ticketId, summary)
  scope.abort()
  late.resolve({ data: detail, etag: '"late"' })
  await loading
  assert.equal(panel.render(), undefined)
})

test('D05 人工節點政策 YAML 往返，拒絕不一致、門檻錯誤、額外欄位或逆序通知', () => {
  const { policy } = example()
  const processor = { type: 'human', role: 'developer', approvalRequired: true, decisionPolicy: policy }
  const data = { nodes: [{ nodeId: 'work', kind: 'stage', name: '核對', inputs: [], outputs: [], ruleVersionIds: [], processor }], edges: [] }
  assert.deepEqual(parseYaml(yaml(data)).value, data)
  for (const change of [p => { p.approvalRequired = false }, p => { p.decisionPolicy.approval.minimum = 3 },
    p => { p.decisionPolicy.owner.grant = true }, p => { p.decisionPolicy.escalations.push({ afterMinutes: 5, target: { type: 'reporter' } }) }]) {
    const bad = structuredClone(data)
    change(bad.nodes[0].processor)
    assert.throws(() => definition(bad))
  }
})

test('V12 同工作區逐筆保留草稿，版本變更清除，舊操作不重送', async t => {
  const { mount } = await import('./test-renderer.mjs')
  const first = scenario(), second = example(first.item.workspaceId, first.voter)
  const { ctx, scope } = first
  let source = first, posts = 0
  ctx.request = async (path, options) => {
    if (options.method) { posts++; throw new Error('unknown') }
    return { data: structuredClone(path.startsWith('/decisions/') ? source.detail : source.item), etag: '"snapshot"' }
  }
  const errors = []
  const panel = decisionPanel(ctx, ctx.signal, e => errors.push(e), assert.fail)
  const ui = mount(t, { setup: () => panel.render }, {})
  async function open(x) {
    source = x
    await panel.open(x.row.ticketId, x.summary)
    await ui.click('檢視證據與決策影響')
  }
  await open(first)
  ui.node('textarea').props.onInput({ target: { value: '第一筆' } })
  await open(second)
  assert.equal(ui.node('textarea').props.value, '')
  await open(first)
  assert.equal(ui.node('textarea').props.value, '第一筆')
  first.summary.ref.revision++
  await open(first)
  assert.equal(ui.node('textarea').props.value, '')
  ui.node('textarea').props.onInput({ target: { value: '核對新版' } })
  const vote = ui.nodes('button').find(x => x.text === '核准').props.onClick
  await Promise.all([vote(), vote()])
  assert.equal(posts, 1)
  assert.equal(errors.length, 1)
  assert.equal(ui.text(), '')
  scope.abort()
})
