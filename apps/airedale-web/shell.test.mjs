import test from 'node:test'
import assert from 'node:assert/strict'
import { directory, request, verify } from './src/unified/api.ts'
import { permitted, publicRoute, resolve } from './src/unified/routes.ts'

const space = crypto.randomUUID()
const org = crypto.randomUUID()
const userId = crypto.randomUUID()
const session = { userId, accessToken: crypto.randomUUID() }
const signal = new AbortController().signal

test('E01/E05 直接網址、上一頁及預設頁共用角色與選區限制', () => {
  const reporter = permitted(['reporter'], false)
  const engineer = permitted(['developer'], false)
  const reviewer = permitted(['reviewer'], false)
  const admin = permitted(['workspace_admin'], false)
  const url = '#/' + space + '/handoffs/' + crypto.randomUUID()
  assert.equal(resolve(url, space, reporter), undefined)
  assert.equal(resolve(url, org, engineer), undefined)
  assert.equal(resolve(url, space, engineer).page, 'handoffs')
  assert.equal(resolve(url + '/extra', space, engineer), undefined)
  assert.equal(resolve('#/' + space + '/reports?filter=waiting_input', space, reporter).filter, 'waiting_input')
  assert.equal(resolve('#/' + space + '/reports?filter=urgent', space, reporter), undefined)
  assert.ok(engineer.has('new') && !engineer.has('reviews'))
  assert.ok(reviewer.has('reviews') && !reviewer.has('settings'))
  assert.ok(admin.has('settings') && !admin.has('system') && !admin.has('reviews'))
  assert.ok(!permitted(['viewer'], false).has('new'))
})

test('組織分頁只列啟用項目，游標編碼且拒絕循環', async t => {
  const urls = []
  t.mock.method(globalThis, 'fetch', async url => {
    urls.push(url)
    return Response.json({ items: [{ state: 'disabled' }, { state: 'active' }], nextCursor: urls.length === 2 ? null : 'a+b' })
  })
  const rows = await directory(signal, '/organizations', session.accessToken)
  assert.equal(rows.length, 2)
  assert.equal(urls[1], '/api/v1/organizations?cursor=a%2Bb')
  await assert.rejects(directory(signal, '/organizations', session.accessToken), { status: 503 })
})

test('切區後核對工作階段及工作區，不採用異區或已撤銷的授權', async t => {
  const principal = { userId, kind: 'human', organizationId: org, workspaceId: space }
  const workspace = { organizationId: org, workspaceId: space, state: 'active', roles: ['reporter'] }
  t.mock.method(globalThis, 'fetch', async (url, opts) => {
    assert.equal(opts.headers.get('Authorization'), 'Bearer ' + session.accessToken)
    assert.equal(opts.cache, 'no-store')
    assert.equal(opts.credentials, 'omit')
    return Response.json(url.endsWith('/auth/session') ? principal : workspace, { headers: { ETag: '"v1"' } })
  })
  assert.equal((await verify(signal, session, org, space)).match, '"v1"')
  workspace.roles = []
  await assert.rejects(verify(signal, session, org, space), { status: 403 })
  workspace.roles = ['developer']
  principal.organizationId = space
  await assert.rejects(verify(signal, session, org, space), { status: 403 })
})

test('舊工作區晚到的成功回應及後續寫入一律丟棄', async t => {
  const scope = new AbortController()
  const fetchMock = t.mock.method(globalThis, 'fetch', async () => {
    scope.abort()
    return Response.json({ items: ['expired'] })
  })
  await assert.rejects(request(scope.signal, '/auth/session'), { name: 'AbortError' })
  await assert.rejects(request(scope.signal, '/auth/session', { method: 'DELETE' }), { name: 'AbortError' })
  assert.equal(fetchMock.mock.callCount(), 1)
})

test('公開連結限定工作區與產品，限單憑證不能放進網址', () => {
  const product = crypto.randomUUID()
  assert.deepEqual(publicRoute('#/public/' + space + '/' + product), { space, product, lookup: false })
  assert.equal(publicRoute('#/lookup/' + space + '/token'), undefined)
  assert.equal(publicRoute('#/public/' + space + '/other'), undefined)
  assert.equal(publicRoute('#/lookup/' + space + '?token=secret'), undefined)
})

test('工作台依授權入口帶入查詢，逾期與優先度分開，游標只編碼一次', async () => {
  const { tickets, initialFilters } = await import('./src/unified/desk-data.ts')
  const urls = []
  const ctx = { principal: { userId }, request: async url => {
    urls.push(url)
    return { data: { items: [] } }
  } }
  const shortcut = resolve('#/' + space + '/tickets?filter=urgent', space, permitted(['developer'], false))
  const filters = initialFilters(shortcut.filter)
  await tickets({ ...ctx, ...shortcut }, { ...filters, unread: true }, 'next')
  await tickets({ ...ctx, page: 'todo' }, initialFilters(), null)
  await tickets({ ...ctx, page: 'tickets' }, { keyword: '', urgency: 'overdue' }, 'a+b')
  await tickets({ ...ctx, page: 'tickets' }, { keyword: '', urgency: 'P0' }, null)
  assert.deepEqual(urls, [
    '/tickets?limit=50&cursor=next&unread=true&criticalOrOverdue=true',
    '/tickets?limit=50&assigneeId=' + userId,
    '/tickets?limit=50&cursor=a%2Bb&overdue=true',
    '/tickets?limit=50&priority=P0',
  ])
})

test('跨單回應拒讀，對話分頁未完成就離開時中止，不推進已讀', async () => {
  const { readDetail } = await import('./src/unified/desk-data.ts')
  const ticketId = crypto.randomUUID()
  const controller = new AbortController()
  const calls = []
  const ctx = { page: 'reports', request: async path => {
    calls.push(path)
    if (calls.length === 1) return { data: { ticketId: crypto.randomUUID() } }
    if (calls.length === 2) return { data: { ticketId, unread: true } }
    if (calls.length === 4) controller.abort()
    return { data: { items: [], nextCursor: 'x+' } }
  } }
  await assert.rejects(readDetail(ctx, ticketId, signal), { status: 404 })
  await assert.rejects(readDetail(ctx, ticketId, controller.signal), { name: 'AbortError' })
  assert.equal(calls.length, 4)
  assert.equal(calls.at(-1), '/tickets/' + ticketId + '/messages?cursor=x%2B')
})
