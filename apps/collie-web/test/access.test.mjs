import { test } from 'node:test'
import assert from 'node:assert/strict'
import { createAccess } from '../src/access.ts'
import { authenticate, beginOidc, consumeCallback, sessionApi } from '../src/api.ts'

const session = { userId: 'u', accessToken: 'synthetic', expiresAt: '2099-01-01T00:00:00Z' }
const user = { userId: 'u', kind: 'human', displayName: 'Demo', platformAdmin: false }
const org = { organizationId: 'o', state: 'active', name: 'Example', slug: 'org' }
const workspace = { ...org, workspaceId: 'w', roles: ['developer', 'reviewer'], missing: [] }
const page = (...items) => ({ items, nextCursor: null })

function mockApi(t, ...responses) {
  const calls = []
  t.mock.method(globalThis, 'fetch', async (url, init) => {
    calls.push({ url, ...init })
    const next = responses.shift()
    return next instanceof Response ? next : Response.json(next)
  })
  t.after(() => assert.equal(responses.length, 0))
  return calls
}

test('本機登入、分頁、切換組織與角色、強 ETag 登出', async t => {
  const second = { ...org, organizationId: 'other' }
  const next = { ...workspace, organizationId: 'other', workspaceId: 'x', roles: ['viewer'] }
  const calls = mockApi(t, session, user, { items: [org], nextCursor: 'a&b' }, page(second),
    page(workspace, next), workspace, page(next), next,
    Response.json(user, { headers: { ETag: '"v1"' } }), { state: 'recorded' })
  const access = createAccess()
  t.after(() => { if (access.view.user) return access.logout() })
  const body = { login: 'demo', password: 'synthetic' }
  await access.login(() => authenticate('loginLocal', body))
  assert.equal(calls[0].url, '/api/v1/auth/local')
  assert.equal(calls[0].method, 'POST')
  assert.deepEqual(JSON.parse(calls[0].body), body)
  assert.ok(calls[0].headers['Idempotency-Key'])
  assert.equal(calls[0].headers.Authorization, undefined)
  assert.equal(calls[3].url, '/api/v1/organizations?cursor=a%26b')
  await access.selectOrg('o')
  assert.equal(access.view.workspaces.length, 1)
  await access.selectWorkspace('w')
  assert.deepEqual(access.view.workspace.roles, workspace.roles)
  const switching = access.selectOrg('other')
  assert.equal(access.view.workspace, undefined)
  await switching
  await access.selectWorkspace('x')
  assert.deepEqual(access.view.workspace.roles, ['viewer'])
  await access.logout()
  assert.equal(access.view.user, undefined)
  assert.deepEqual(calls.slice(4).map(c => c.url), [
    '/api/v1/organizations/o/workspaces', '/api/v1/workspaces/w',
    '/api/v1/organizations/other/workspaces', '/api/v1/workspaces/x',
    '/api/v1/auth/session', '/api/v1/auth/session',
  ])
  assert.equal(calls.at(-1).method, 'DELETE')
  assert.equal(calls.at(-1).headers['If-Match'], '"v1"')
  for (const call of calls.slice(1)) {
    assert.equal(call.headers.Authorization, 'Bearer synthetic')
    assert.equal(call.mode, 'same-origin')
    assert.equal(call.cache, 'no-store')
  }
})

test('OIDC 交易只兌換一次並拒絕錯誤 state', async t => {
  const challenge = { authorizationUrl: 'https://id.invalid/auth', state: 'demo' }
  const calls = mockApi(t, challenge, session)
  const storage = new Map()
  globalThis.sessionStorage = {
    setItem: storage.set.bind(storage), getItem: storage.get.bind(storage), removeItem: storage.delete.bind(storage),
  }
  globalThis.location = { assign: url => assert.equal(url, challenge.authorizationUrl) }
  t.after(() => { delete globalThis.sessionStorage; delete globalThis.location })
  beginOidc(await authenticate('startOidc', { providerId: '01900000-0000-7000-8000-000000000001' }))
  const query = new URLSearchParams('state=demo&code=test')
  await authenticate('finishOidc', consumeCallback(query))
  assert.throws(() => consumeCallback(query))
  beginOidc(challenge)
  assert.throws(() => consumeCallback(new URLSearchParams('state=bad&code=test')))
  assert.deepEqual(calls.map(c => c.url), ['/api/v1/auth/oidc/start', '/api/v1/auth/oidc/callback'])
  assert.deepEqual(JSON.parse(calls[1].body), { state: 'demo', code: 'test' })
  assert.notEqual(calls[0].headers['Idempotency-Key'], calls[1].headers['Idempotency-Key'])
})

for (const status of [401, 403, 404]) {
  test('重新驗權失敗清除工作區 ' + status, async t => {
    mockApi(t, user, page(org), page(workspace), workspace, new Response(null, { status }),
      ...status === 401 ? [] : [new Response(null, { status: 401 })])
    const access = createAccess()
    await access.login(async () => session)
    await access.selectOrg('o')
    await access.selectWorkspace('w')
    await access.selectWorkspace('w')
    assert.equal(access.view.workspace, undefined)
    assert.equal(access.view.workspaces.length, 0)
    assert.equal(!access.view.user, status === 401)
    if (access.view.user) await access.logout()
  })
}

test('拒絕服務身分、同名異人、跨組織、弱 ETag', async t => {
  const calls = mockApi(t, { ...user, kind: 'service' }, { ...user, userId: 'other' },
    workspace, Response.json(user, { headers: { ETag: 'W/"v1"' } }))
  const client = sessionApi(session)
  await assert.rejects(client.me(), { status: 401 })
  await assert.rejects(client.me(), { status: 401 })
  await assert.rejects(client.workspace('other', 'w'), { status: 403 })
  await assert.rejects(client.logout(), { status: 428 })
  assert.equal(calls.length, 4)
})

test('回到頁面重新確認身分及工作區，移除舊角色', async t => {
  mockApi(t, { ...user, platformAdmin: true }, page(org), page(workspace), workspace,
    user, page(org), page(workspace), { ...workspace, roles: [] }, new Response(null, { status: 401 }))
  const access = createAccess()
  await access.login(async () => session)
  await access.selectOrg('o')
  await access.selectWorkspace('w')
  const refreshing = access.refresh()
  assert.equal(access.view.workspace, undefined)
  await refreshing
  assert.equal(access.view.user.platformAdmin, false)
  assert.deepEqual(access.view.workspace.roles, [])
  await access.logout()
})
