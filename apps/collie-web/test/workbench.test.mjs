import test from 'node:test'
import assert from 'node:assert/strict'
import { sessionApi } from '../src/api.ts'
import { submissionKey } from '../src/forms.ts'
import { canSupplement } from '../src/workbench.ts'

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

test('補件依角色與能力，結案不顯示', () => {
  const open = { status: 'open' }
  const report = { capabilities: ['report'] }
  assert.equal(canSupplement(report, { roles: ['viewer'] }, open), false)
  assert.equal(canSupplement(report, { roles: ['reporter'] }, open), true)
  assert.equal(canSupplement({ capabilities: ['comment'] }, { roles: ['developer'] }, open), true)
  assert.equal(canSupplement(report, { roles: ['reporter'] }, { status: 'closed' }), false)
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
