import test from 'node:test'
import assert from 'node:assert/strict'
import { sessionApi } from '../src/api.ts'
import { submissionKey } from '../src/forms.ts'
import { supplementBlock } from '../src/workbench.ts'

const page = (...items) => ({ items, nextCursor: null })
const accepted = () => Response.json({ operationId: 'op', resourceId: 't', state: 'accepted' }, { status: 202 })
const denied = status => new Response(null, { status })
function fixture(t, ...queue) {
  const calls = []
  t.mock.method(globalThis, 'fetch', async (url, init) => {
    assert.ok(url.startsWith('/api/v1/'))
    assert.equal(init.mode, 'same-origin')
    assert.equal(init.cache, 'no-store')
    assert.equal(init.redirect, 'error')
    assert.equal(init.headers.Authorization, 'Bearer synthetic')
    calls.push({ url: url.slice(7), ...init })
    const response = queue.shift()
    return response instanceof Response ? response : Response.json(response)
  })
  t.after(() => assert.equal(queue.length, 0))
  return { calls, api: sessionApi({ userId: 'u', accessToken: 'synthetic' }) }
}

test('只讀可見來源，保留篩選條件與不透明游標', async t => {
  const board = { workspaceId: 'w', capabilities: ['report'], missing: ['ai'], aiConfigured: false }
  const { api, calls } = fixture(t, board, { items: [], nextCursor: 'a&b' }, page({ connectionId: 's' }), page())
  assert.deepEqual(await api.workbench('w'), board)
  const [source] = await api.sources('w')
  await api.tickets('w', { connectionId: source.connectionId, status: 'open', keyword: 'a+b', cursor: 'b&c' })
  assert.deepEqual(calls.map(c => c.url), [
    '/workspaces/w/workbench', '/workspaces/w/workbench/sources', '/workspaces/w/workbench/sources?cursor=a%26b',
    '/workspaces/w/tickets?connectionId=s&status=open&keyword=a%2Bb&cursor=b%26c',
  ])
})

test('內建報案重試沿用操作鍵，補件帶強版本，過期不自動重送', async t => {
  const { api, calls } = fixture(t, denied(503), accepted(),
    Response.json({ ticketId: 't' }, { headers: { ETag: '"v2"' } }), page(), denied(412), accepted())
  const key = submissionKey()
  const input = { summary: '測試', description: '合成內容' }
  await assert.rejects(api.report('w', input, key(input)), { status: 503 })
  const receipt = await api.report('w', input, key(input))
  assert.equal(calls[0].headers['Idempotency-Key'], calls[1].headers['Idempotency-Key'])
  assert.deepEqual(JSON.parse(calls[0].body), input)
  const { item, tag } = await api.detail('w', receipt.resourceId)
  await api.messages('w', item.ticketId)
  await assert.rejects(api.supplement('w', 't', tag, '補充', key(tag, '補充')), { status: 412 })
  assert.equal(calls.length, 5)
  assert.equal(calls[4].headers['If-Match'], '"v2"')
  assert.deepEqual(JSON.parse(calls[4].body), { body: '補充', visibility: 'public' })
  await api.supplement('w', 't', '"v3"', '補充', key('"v3"', '補充'))
  assert.notEqual(calls[4].headers['Idempotency-Key'], calls[5].headers['Idempotency-Key'])
  assert.deepEqual(calls.map(c => c.url), ['tickets', 'tickets', 'tickets/t', ...Array(3).fill('tickets/t/messages')]
    .map(s => '/workspaces/w/' + s))
})

test('拒絕錯區、錯單、弱版本與失權，沒有替代寫入', async t => {
  const { api, calls } = fixture(t, { workspaceId: 'x' }, { ticketId: 'x' },
    Response.json({ ticketId: 't' }, { headers: { ETag: 'W/"old"' } }), denied(403))
  await assert.rejects(api.workbench('w'), { status: 403 })
  await assert.rejects(api.detail('w', 't'), { status: 403 })
  await assert.rejects(api.detail('w', 't'), { status: 428 })
  assert.throws(() => api.supplement('w', 't', '*', 'test', 'k'), { status: 428 })
  await assert.rejects(api.messages('w', 't'), { status: 403 })
  assert.ok(calls.every(c => !c.body))
})

test('公開補件依角色、能力、工單及來源狀態限制', () => {
  const open = { status: 'open', sourceKind: 'builtin', control: 'active' }
  const report = { capabilities: ['report'] }
  const reporter = { roles: ['reporter'] }
  assert.match(supplementBlock(report, { roles: ['viewer'] }, open), /權限/)
  assert.equal(supplementBlock(report, reporter, open), undefined)
  for (const status of ['closed', 'cancelled', undefined]) {
    assert.ok(supplementBlock(report, reporter, { ...open, status }))
    if (status) assert.ok(supplementBlock(report, reporter, { ...open, sourceKind: 'jira', sourceState: status }))
  }
})

test('外部單僅 active 可公開補件，內建單接手、暫停及封鎖仍可補件', () => {
  const block = (sourceKind, control) => supplementBlock({ capabilities: ['comment'] },
    { roles: ['developer'] }, { status: 'open', sourceState: 'open', sourceKind, control })
  for (const kind of ['builtin', 'airedale', 'jira', 'gitlab']) {
    assert.equal(block(kind, 'active'), undefined)
    for (const control of ['cancelled', 'reconciling']) assert.ok(block(kind, control))
    for (const control of ['manual_takeover', 'paused', 'blocked']) {
      const reason = block(kind, control)
      if (kind === 'builtin') assert.equal(reason, undefined)
      else if (control === 'manual_takeover') assert.match(reason, /人工接手/)
      else assert.ok(reason)
    }
  }
})

test('建區只帶範本 ID，授權排除他區、停用連線及已撤權範圍', async t => {
  const member = { userId: 'u', state: 'active', kind: 'human', role: 'organization_admin' }
  const connection = { enabled: true, connectionId: 'c', name: '合成', kind: 'git', secretRef: 'hidden' }
  const grant = { workspaceId: 'w', connectionId: 'c' }
  const { api, calls } = fixture(t, denied(403), { ...member, userId: 'x' }, member,
    page({ templateId: 'policy', defaults: {} }), { organizationId: 'o', workspaceId: 'w' },
    page(connection, { ...connection, privateWorkspaceId: 'x' }, { ...connection, enabled: false }),
    page(grant, { ...grant, revokedAt: 'past' }, { ...grant, workspaceId: 'x' }), grant)
  assert.equal(await api.isAdmin('o'), false)
  assert.equal(await api.isAdmin('o'), false)
  assert.equal(await api.isAdmin('o'), true)
  const [{ templateId }] = await api.templates('o')
  const workspace = { name: '示範', slug: 'demo', templateId }
  await api.create('o', workspace, 'first')
  assert.deepEqual(JSON.parse(calls[4].body), workspace)
  assert.deepEqual(await api.connections('o', 'w'), [{ connectionId: 'c', name: '合成', kind: 'git' }])
  assert.deepEqual(await api.grants('w'), [grant])
  const input = { connectionId: 'c', resourceRef: 'demo', mode: 'api', actions: ['read'] }
  await api.grant('w', input, 'second')
  assert.deepEqual(JSON.parse(calls[7].body), input)
  assert.equal(calls[7].url, '/workspaces/w/connection-grants')
  assert.equal(calls[7].headers['Idempotency-Key'], 'second')
})

test('舊工作區拒絕回應不清除新選擇，目前失權立即清除', async t => {
  const { createAccess } = await import('../src/access.ts')
  const org = { organizationId: 'o', state: 'active' }
  const first = { ...org, workspaceId: 'a' }
  const second = { ...org, workspaceId: 'b' }
  fixture(t, { userId: 'u', kind: 'human' }, page(org), page(first, second), first, second)
  const access = createAccess()
  await access.login(async () => ({ userId: 'u', accessToken: 'synthetic', expiresAt: '2099-01-01T00:00:00Z' }))
  const client = access.client()
  t.after(() => access.denied(client, access.view.org, access.view.workspace, 401))
  await access.selectOrg('o')
  await access.selectWorkspace('a')
  const old = access.view.workspace
  await access.selectWorkspace('b')
  access.denied(client, 'o', old, 403)
  assert.equal(access.view.workspace.workspaceId, 'b')
  access.denied(client, 'o', access.view.workspace, 403)
  assert.equal(access.view.workspace, undefined)
  assert.deepEqual(access.view.workspaces, [])
})

test('追蹤依工單分頁，收據及任務檢查目標與強版本', async t => {
  const tagged = item => Response.json(item, { headers: { ETag: '"task2"' } })
  const { api, calls } = fixture(t, { items: [{ eventId: 'e' }], nextCursor: 'x&y' }, page(), page(), page(),
    tagged({ operationId: 'op' }), tagged({ operationId: 'other' }), tagged({ taskId: 'other' }),
    { taskId: 'j' }, tagged({ taskId: 'j' }), accepted(), denied(403), denied(404))
  assert.deepEqual(await api.events('w', 't'), [{ eventId: 'e' }])
  await api.jobs('w', 't')
  await api.receipts('w', 't')
  await api.operation('w', 'op')
  assert.deepEqual(calls.map(c => c.url), [
    '/workspaces/w/tickets/t/events', '/workspaces/w/tickets/t/events?cursor=x%26y',
    '/workspaces/w/tickets/t/jobs', '/workspaces/w/tickets/t/receipts', '/workspaces/w/operations/op',
  ])
  await assert.rejects(api.operation('w', 'op'), { status: 403 })
  await assert.rejects(api.task('w', 'j'), { status: 403 })
  await assert.rejects(api.task('w', 'j'), { status: 428 })
  const { tag } = await api.task('w', 'j')
  await api.cancel('w', 'j', tag, { reason: '接手' }, 'k')
  assert.equal(calls[9].url, '/workspaces/w/tasks/j/cancel')
  assert.equal(calls[9].headers['If-Match'], '"task2"')
  await assert.rejects(api.events('w', 't'), { status: 403 })
  await assert.rejects(api.operation('w', 'op'), { status: 404 })
})

test('控制與驗收拒絕弱版本，衝突及失權不重送', async t => {
  const { api, calls } = fixture(t, denied(412), denied(403), accepted())
  const body = { action: 'takeover' }
  assert.throws(() => api.control('w', 't', 'W/"1"', body, 'key'), { status: 428 })
  await assert.rejects(api.control('w', 't', '"1"', body, 'key'), { status: 412 })
  await assert.rejects(api.accept('w', 't', '"2"', { outcome: 'help' }, 'help'), { status: 403 })
  await api.accept('w', 't', '"3"', { outcome: 'resolved' }, 'done')
  assert.deepEqual(calls.map(c => [c.url.split('/').pop(), c.headers['If-Match'], c.headers['Idempotency-Key']]),
    [['actions', '"1"', 'key'], ['acceptance', '"2"', 'help'], ['acceptance', '"3"', 'done']])
})

test('控制依逐單授權、角色、AI 與來源顯示，確認表單隔離欄位', async () => {
  const { actions, controlBody, useControl, canAccept } = await import('../src/control.ts')
  const { renderToString } = await import('vue/server-renderer')
  const item = { allowedActions: ['assign', 'takeover', 'return_ai', 'close', 'approve'], sourceKind: 'jira' }
  const board = { capabilities: ['assign', 'takeover'], aiConfigured: false }
  const dev = { roles: ['developer'] }
  assert.deepEqual(actions(item, dev, board), ['assign', 'takeover'])
  assert.deepEqual(actions(item, { roles: ['viewer'] }, board), [])
  assert.deepEqual(actions(item, { roles: ['reviewer'] }, board), ['approve'])
  assert.deepEqual(actions({}, dev, board), [])
  const own = { sourceKind: 'builtin', status: 'resolved', reporterRef: 'u' }
  const reporter = { roles: ['reporter'] }
  assert.equal(canAccept(own, reporter, 'u'), true)
  assert.equal(canAccept(own, reporter, 'other'), false)
  assert.equal(canAccept({ ...own, status: 'open' }, reporter, 'u'), false)
  assert.equal(canAccept({ ...own, status: 'open', progress: 'acceptance' }, reporter, 'u'), true)
  assert.equal(canAccept({ ...own, sourceKind: 'jira' }, reporter, 'u'), false)
  assert.equal(canAccept(own, { roles: ['viewer'] }, 'u'), false)
  assert.equal(canAccept({ ...own, status: 'closed' }, reporter, 'u'), false)
  const data = new FormData()
  data.set('reason', '核對')
  data.set('userId', 'u')
  assert.deepEqual(controlBody('assign', data), { action: 'assign', userId: 'u' })
  assert.deepEqual(controlBody('takeover', data), { action: 'takeover' })
  assert.deepEqual(controlBody('cancel', data), { action: 'cancel', reason: '核對' })
  const control = useControl()
  control.selected.value = 'approve'
  const html = await renderToString(control.dialog(item, assert.fail, assert.fail))
  for (const name of ['<dialog', 'planId', 'planRevision', 'policyRevision', 'reason', '確認核准方案']) {
    assert.ok(html.includes(name))
  }
})

test('看板優先判斷終態，其次為人工控制，再依進度分欄', async () => {
  const { columnOf } = await import('../src/workbench.ts')
  for (const status of ['closed', 'cancelled', 'resolved']) assert.equal(columnOf({ status, control: 'paused' }), 'done')
  for (const control of ['manual_takeover', 'paused', 'blocked']) assert.equal(columnOf({ status: 'waiting', control }), 'human')
  for (const status of ['waiting', 'in_progress']) assert.equal(columnOf({ status, control: 'active' }), 'ai')
  for (const status of ['new', 'open']) assert.equal(columnOf({ status, control: 'active' }), 'triage')
})
