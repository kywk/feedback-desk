import { randomUUIDv7 as uuid } from 'node:crypto'
import assert from 'node:assert/strict'
import { registerHooks } from 'node:module'
import test from 'node:test'
import { setImmediate as settle } from 'node:timers/promises'
import { locale } from './src/locale.ts'
import { mount } from './test-renderer.mjs'
import { ApiError, acceptanceSender } from './src/unified/api.ts'
import { groupBoard } from './src/unified/work-groups.ts'
import { actions, readBoard, readCard, readOperation, writeCard } from './src/unified/work-data.ts'

const hooks = registerHooks({ load(url, context, next) {
  if (/\.(css|svg|png)$/.test(url)) return { format: 'module', shortCircuit: true, source: 'export default ""' }
  return next(url, context)
} })
const { WorkBoard } = await import('./src/unified/work-board.ts')
const { Delivery } = await import('./src/unified/work-delivery.ts')
const { PublicProgress } = await import('./src/unified/intake.ts')
hooks.deregister()


const workspaceId = uuid(), ticketId = uuid(), workflowVersionId = uuid()
const ticket = { ticketId, workflowVersionId, sourceRevision: 'r1', inputRevision: 'i1', round: 1, controlVersion: 1 }
const signal = new AbortController().signal
const transition = { event: 'complete', targetNodeId: 'done' }
const card = key => ({
  workspaceId, ticket, current: { workItemId: uuid(), inputRevision: 'i1', controlVersion: 1,
    visit: { visitId: uuid(), nodeId: 'work', sequence: 1 } },
  displayKey: key, state: 'waiting_human', waitingReason: '等工程師', title: '合成工作' + key,
  summary: '內部摘要', nextStep: '核對成果', processor: 'human', priority: 'P1', warnings: ['overdue'],
  allowedActions: ['answer', 'submit', 'transition', 'takeover'], nextSteps: [transition],
  dependencies: { mode: 'all', itemIds: [] }, updatedAt: '2026-12-31T00:00:00Z',
})
const first = card('A'), second = card('B')
const lane = { nodeId: 'work', name: '處理', processor: 'human', processorName: '工程師', legacy: false,
  versionIds: [workflowVersionId], count: 2, cards: [first, second] }
const board = { workspaceId, activeVersionId: workflowVersionId, columns: [lane,
  { ...lane, name: '驗收', nodeId: 'done', count: 0, cards: [] }] }
const context = request => ({ request, signal, workspace: { workspaceId, roles: ['developer'] }, principal: { kind: 'human', userId: uuid() } })
const key = first.current.workItemId
const input = (el, value) => el.props.onInput({ target: { value } })
const click = async (ui, text) => { await ui.click(text); await settle() }

test('D02 看板交集篩選與角色限制，跨工作區、錯欄或失效計數拒讀', async () => {
  const ctx = context(async path => {
    assert.equal(path, '/board?filter=mine&include=responsibility%2Chealth&search=A%2BB')
    return { data: board }
  })
  assert.equal(await readBoard(ctx, 'mine', ' A+B ', signal), board)
  await assert.rejects(readBoard(context(async () => ({ data: board })), 'requires_me', '', signal), { status: 412 })
  for (const bad of [{ workspaceId: uuid() }, { columns: [{ ...lane, count: 4 }] },
    { columns: [{ ...lane, nodeId: 'else' }] }, { columns: [lane, lane] }])
    await assert.rejects(readBoard(context(async () => ({ data: { ...board, ...bad } })), 'all', '', signal), { status: 403 })
  for (const role of ['reporter', 'workspace_admin', 'viewer', 'reviewer']) assert.deepEqual(actions(first, [role]), [])
  assert.deepEqual(actions({ ...first, warnings: ['result_unknown'], allowedActions: ['takeover', 'reconcile'] }, ['developer']), ['reconcile'])
})

test('W2 完成卡依末業務欄分組，保留終點造訪與權限邊界', async () => {
  const finished = { ...second, state: 'completed', allowedActions: [], nextSteps: [],
    current: { ...second.current, visit: { ...second.current.visit, nodeId: 'end', sequence: 2 } } }
  const at = nodeId => ({ current: { ...finished.current, visit: { ...finished.current.visit, nodeId } } })
  const read = item => readBoard(context(async () => ({ data: { ...board,
    columns: [{ ...lane, cards: [first, item] }, board.columns[1]] } })), 'all', '', signal)
  const data = await read(finished)
  assert.deepEqual(groupBoard(data, 'node', false)[0].items, [first, finished])
  assert.deepEqual(groupBoard(data, 'state', false).find(g => g.value === 'completed').items, [finished])
  assert.equal(data.columns[0].cards[1].current.visit.nodeId, 'end')
  await read({ ...finished, ...at('custom_end') })
  for (const changes of [{ state: 'human_running' }, { workspaceId: uuid() }, { processor: 'ai' },
    { ticket: { ...ticket, workflowVersionId: uuid() } }, at('done'), at(undefined), at('bad id'),
    { nextSteps: [transition] }, { allowedActions: ['transition'] }, { decisionActions: ['help'] }])
    await assert.rejects(read({ ...finished, ...changes }), { status: 403 })
  const responsibility = { target: 'work_item', kind: 'execute', decisionCount: 0, waitingSince: null }
  await assert.rejects(read({ ...finished, responsibility }), { status: 412 })
})

test('D02 看板展開與收合保留鄰卡，失權後晚到的詳情不復現', async t => {
  const late = Promise.withResolvers()
  const ui = mount(t, WorkBoard, { ctx: context(async path => {
    if (path.startsWith('/board?')) return { data: board }
    if (path.endsWith(key)) return late.promise
    throw new ApiError(403)
  }) })
  await settle()
  assert.match(ui.text(), /工程師.*合成工作A.*逾期.*合成工作B.*驗收/)
  const pending = ui.click('展開')
  await settle()
  assert.match(ui.text(), /收合.*合成工作B/)
  await click(ui, '展開')
  late.resolve({ data: first, etag: '"card"' })
  await pending
  await settle()
  assert.match(ui.text(), /已清除/)
  assert.doesNotMatch(ui.text(), /合成工作|內部摘要|提交成果/)
})

test('D02 單卡寫入重讀造訪與強 ETag，結果不明不重派', async () => {
  const writes = []
  let item = first, etag = '"card"'
  const ctx = context(async (path, options) => {
    if (!options.method) return { data: item, etag }
    writes.push({ path, ...options })
    throw new ApiError(503)
  })
  const snapshot = await readCard(ctx, key, signal)
  const move = { ticket, expected: first.current, transition, reason: '合成驗證' }
  for (const change of [{ ticket: { ...ticket, controlVersion: 2 } }, { current: { ...first.current,
    visit: { ...first.current.visit, visitId: uuid() } } }, { current: { ...first.current, inputRevision: 'i2' } }]) {
    item = { ...first, ...change }
    await assert.rejects(writeCard(ctx, snapshot, move, signal), { status: 412 })
  }
  item = first
  await assert.rejects(writeCard(ctx, snapshot, { ...move, reason: '' }, signal), { status: 409 })
  etag = '"other"'
  await assert.rejects(writeCard(ctx, snapshot, move, signal), { status: 412 })
  etag = snapshot.etag
  await assert.rejects(writeCard(ctx, snapshot, move, signal), { status: 503 })
  assert.equal(writes.length, 1)
  assert.equal(writes[0].path, '/work-items/' + key + '/transitions')
  assert.deepEqual(writes[0].body, move)
  assert.equal(writes[0].match, etag)
  assert.ok(writes[0].key)
})

test('D02 同階段雙卡交付僅帶有效版本，另填公開文字，確認後重驗', async t => {
  const versions = [first, second].map(() => ({ resultId: uuid(), revision: 1 }))
  const original = { ...ticket, workItems: [first, second], control: 'active', sourceState: 'open',
    delivery: { development: 'completed', delivery: 'pending', verification: 'pending', acceptance: 'not_requested' },
    allowedActions: ['request_confirmation'] }
  const writes = []
  const ctx = context(async (path, options) => {
    if (options.method) {
      writes.push({ path, ...options })
      return { data: { ticketId, state: 'accepted' } }
    }
    if (path === '/tickets/' + ticketId) return { data: original, etag: '"ticket"' }
    if (path.endsWith('/deliveries')) return { etag: '"empty"', data: { ticket, revision: 1, development: 'unplanned',
      rows: [], requests: [], decisions: [], gaps: [], canInvite: false, delivery: 'pending', acceptance: 'pending', source: 'open' } }
    const i = path.endsWith(key) ? 0 : 1
    const item = original.workItems[i]
    const record = { ticket, current: item.current, version: versions[i], valid: true, result: { summary: '內部限定' } }
    return { data: { ...item, detail: { results: [record, { ...record, valid: false, version: { resultId: uuid(), revision: 1 } }],
      runs: [], decisions: [] } }, etag: '"item"' }
  })
  const ui = mount(t, Delivery, { ctx, ticket: original, etag: '"ticket"', signal })
  assert.doesNotMatch(ui.text(), /正式交付並請求驗收/)
  await click(ui, '檢視證據與交付')
  assert.match(ui.text(), /內部限定/)
  input(ui.node('input'), '合成目標')
  const [verification, body, summary] = ui.nodes('textarea')
  input(verification, '合成驗證')
  input(body, '公開解答')
  input(summary, '核准成果')
  await click(ui, '正式交付並請求驗收')
  assert.equal(writes.length, 0)
  ui.nodes('input').at(-1).props.onChange({ target: { checked: true } })
  await click(ui, '正式交付並請求驗收')
  assert.equal(writes.length, 1)
  assert.equal(writes[0].match, '"ticket"')
  assert.equal(writes[0].path, '/tickets/' + ticketId + '/actions')
  assert.deepEqual(writes[0].body, { action: 'request_confirmation', body: '公開解答', delivery: {
    results: versions, target: '合成目標', verification: '合成驗證', confirmed: true,
    publicResults: [{ version: versions[0], summary: '核准成果' }],
  } })
})

test('D02 公開進度隱藏內部訊息，局部退回須本輪公開 ID 與理由，求助不可指定卡片', async t => {
  const publicId = uuid(), summary = { text: '公開成果一', origin: 'human' }
  const projection = { ticketId, displayKey: 'AD-1', publicProgress: { stage: 'waiting_confirmation',
    questions: [], results: [{ publicId, summary }], allowedActions: ['unresolved', 'help'] } }
  const writes = []
  const request = async (path, opts) => {
    if (!opts.method) return { data: { items: [] } }
    writes.push(opts)
    return { data: { ticketId, state: 'accepted' } }
  }
  const ui = mount(t, PublicProgress, { ticket: projection, etag: '"p"', request, signal,
    messages: [{ visibility: 'internal', body: '內部秘密' }] })
  await settle()
  assert.match(ui.text(), /公開成果一/)
  assert.doesNotMatch(ui.text(), /內部秘密|確認解決|內部討論/)
  const send = acceptanceSender(request, projection, '"p"', signal)
  for (const body of [{ outcome: 'unresolved', publicResultIds: [uuid()], comment: '退回' },
    { outcome: 'unresolved', publicResultIds: [publicId] }, { outcome: 'help', publicResultIds: [publicId], comment: '協助' }])
    await assert.rejects(send(body), { status: 400 })
  await send({ outcome: 'unresolved', publicResultIds: [publicId], comment: '退回' })
  assert.equal(writes.length, 1)
  assert.deepEqual(writes[0].body.publicResultIds, [publicId])
})

test('D02 原單新增相依卡片，先核對流程、輪次與原單 ETag', async t => {
  const original = { ...ticket, workItems: [first], control: 'active', sourceState: 'open',
    delivery: { development: 'pending', delivery: 'pending', verification: 'pending', acceptance: 'not_requested' },
    allowedActions: ['create_work_item'] }
  for (const stale of [false, true]) {
    const writes = [], messages = []
    const ctx = context(async (path, options) => {
      if (!options.method) return { data: original, etag: stale ? '"new"' : '"ticket"' }
      writes.push({ path, ...options })
      return { data: { item: second, receipt: { state: 'recorded' } } }
    })
    const ui = mount(t, Delivery, { ctx, ticket: original, etag: '"ticket"', signal, onReload: msg => messages.push(msg) })
    await click(ui, '新增工作項目')
    input(ui.node('input'), '同階段第二卡')
    ui.nodes('input').at(-1).props.onChange({ target: { checked: true } })
    await click(ui, '確認新增')
    if (stale) {
      assert.equal(writes.length, 0)
      assert.match(messages[0](), /重新讀取/)
      try {
        locale.value = 'en'
        assert.match(messages[0](), /Reload before confirming/)
      } finally { locale.value = 'zh-TW' }
    } else {
      assert.equal(writes.length, 1)
      assert.equal(writes[0].path, '/tickets/' + ticketId + '/work-items')
      assert.equal(writes[0].match, '"ticket"')
      assert.equal(writes[0].expected, 201)
      assert.deepEqual(writes[0].body.ticket, ticket)
      assert.deepEqual(writes[0].body.dependencies, { mode: 'all', itemIds: [key] })
    }
  }
})

test('D02 查核本人操作拒絕跨單與切區後的回應', async () => {
  const operationId = uuid()
  const controller = new AbortController()
  const receipt = { ticketId, operationId, state: 'reconciling' }
  const send = async path => {
    assert.equal(path, '/operations/' + operationId)
    return { data: receipt }
  }
  assert.equal(await readOperation(send, ticketId, operationId, signal), receipt)
  await assert.rejects(readOperation(send, uuid(), operationId, signal), { status: 403 })
  await assert.rejects(readOperation(async path => {
    controller.abort()
    return send(path)
  }, ticketId, operationId, controller.signal), { name: 'AbortError' })
})

test('D02 單卡回答、接手、暫停、恢復、終止、對帳及成果只送目前卡片版本', async () => {
  const writes = []
  for (const action of ['answer', 'takeover', 'pause', 'resume', 'terminate', 'reconcile', 'submit']) {
    const item = { ...first, allowedActions: [action], nextSteps: [] }
    const ctx = context(async (path, options) => {
      if (!options.method) return { data: item, etag: '"single"' }
      writes.push({ path, ...options })
      return { data: { item, receipt: { state: 'recorded' } } }
    })
    const command = { ticket, expected: first.current, action, ...(
      action === 'answer' ? { answer: '已確認' } : action === 'submit' ? { result: { summary: '內部成果' } } : { reason: '人工核對' }) }
    await writeCard(ctx, { item, etag: '"single"' }, command, signal)
    assert.deepEqual(writes.at(-1).body, command)
    assert.equal(writes.at(-1).match, '"single"')
    assert.equal(writes.at(-1).path, '/work-items/' + key + '/actions')
  }
  assert.equal(new Set(writes.map(w => w.key)).size, 7)
})

test('D02 限單求助僅查本單回傳的操作收據，拒絕列舉和重送', async t => {
  const { ticketRequest } = await import('./src/unified/api.ts')
  const send = ticketRequest(signal, workspaceId, ticketId, 'synthetic')
  const operationId = uuid()
  const path = '/operations/' + operationId
  const calls = []
  t.mock.method(globalThis, 'fetch', async (url, options) => {
    calls.push(options.method)
    if (options.method === 'POST') {
      assert.deepEqual(JSON.parse(options.body), { outcome: 'help' })
      return Response.json({ ticketId, operationId, state: 'reconciling' }, { status: 202 })
    }
    assert.ok(url.endsWith(path))
    return Response.json({ ticketId, operationId, state: 'recorded', action: 'acceptTicket' })
  })
  const accept = acceptanceSender(send, { ticketId, publicProgress: { allowedActions: ['help'] } }, '"p"', signal)
  assert.throws(() => send(path), { status: 403 })
  assert.equal(await accept({ outcome: 'help' }), 'recorded')
  await assert.rejects(accept({ outcome: 'help' }), { status: 412 })
  assert.throws(() => send('/operations/' + uuid()), { status: 403 })
  assert.throws(() => send(path, { method: 'POST' }), { status: 403 })
  assert.deepEqual(calls, ['POST', 'GET'])
})

test('WA07 版本分列、平鋪只取本版，健康到期先撤數字，失權丟棄晚到結果', async t => {
  const now = Date.now(), old = uuid(), cycle = new AbortController()
  t.mock.timers.enable({ apis: ['Date', 'setTimeout'], now })
  const busy = { workflowVersionId, status: 'busy', shared: true, online: 1, total: 1, reserved: 1,
    capacity: 1, available: 0, queued: 2, observedAt: new Date(now).toISOString(), expiresAt: new Date(now + 1000).toISOString() }
  const health = [busy, { ...busy, workflowVersionId: old, status: 'offline', online: 0, total: 2 }]
  const data = { ...board, columns: [{ ...lane, processor: 'ai', versionIds: [workflowVersionId, old], health,
    cards: [{ ...first, processor: 'ai' }], count: 1 }] }
  const late = Promise.withResolvers()
  let reads = 0
  const ui = mount(t, WorkBoard, { ctx: { ...context(async () => ++reads === 1 ? { data } : late.promise), signal: cycle.signal } })
  await settle()
  assert.match(ui.text(), /忙碌.*共用池.*在線 1\/1.*占用 1\/1.*排隊 2.*離線.*在線 0\/2/)
  assert.equal(ui.nodes('button').filter(b => b.text === '查看執行監控').length, 1)
  ui.nodes('button').find(b => b.children.some(c => c.text === '清單')).props.onClick()
  await settle()
  assert.match(ui.text(), /忙碌.*離線/)
  ui.node('select').props.onChange({ target: { value: 'flat' } })
  await settle()
  assert.match(ui.text(), /忙碌/)
  assert.doesNotMatch(ui.text(), /離線/)
  t.mock.timers.tick(1000)
  await settle()
  assert.equal(reads, 2)
  assert.match(ui.text(), /未知.*未取得.*最後觀測/)
  assert.doesNotMatch(ui.text(), /排隊 2|1\/1/)
  cycle.abort()
  late.resolve({ data })
  await settle()
  assert.doesNotMatch(ui.text(), /最後觀測|合成工作/)
})
