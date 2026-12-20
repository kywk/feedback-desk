import test from 'node:test'
import assert from 'node:assert/strict'
import { login, readTicket, submission } from './src/api.ts'

const project = crypto.randomUUID()
const ticketId = crypto.randomUUID()
const root = '/api/v1/workspaces/' + project
const report = { summary: ' 測試 ', description: ' 第一行\n第二行  ' }
const row = { ...report, ticketId, unread: true, latestActivityAt: '2026-01-01T00:00:00Z' }

function mock(t, replies) {
  const calls = []
  t.mock.method(globalThis, 'fetch', async (url, options) => {
    const { headers, method, body, cache, mode, credentials, redirect } = options
    assert.deepEqual([cache, mode, credentials, redirect], ['no-store', 'same-origin', 'omit', 'error'])
    const [status, data] = replies.shift()
    const key = headers.get('Idempotency-Key')
    if (method !== 'GET') assert.ok(key)
    calls.push({ url, method, key, body: body && JSON.parse(body),
      bearer: headers.get('Authorization'), version: headers.get('If-Match') })
    return Response.json(data, { status, headers: { ETag: '"v1"' } })
  })
  return calls
}

test('公開報案重試沿用同鍵、下一單換證，限單查詢只讀該案', async t => {
  const receipt = { ticketId, ticketToken: 'synthetic-single' }
  const calls = mock(t, [
    [200, { accessToken: 'grant1' }], [503, {}], [200, receipt], [200, row],
    [200, { accessToken: 'grant2' }], [200, receipt],
  ])
  const send = submission(project, report)
  await assert.rejects(send(), { status: 503 })
  const result = await send()
  await readTicket(project, result.ticketId, result.receipt.ticketToken)
  await submission(project, report)()
  assert.deepEqual(calls.map(c => [c.url.slice(root.length), c.bearer]), [
    ['/public/sessions', null], ['/public/tickets', 'Bearer grant1'],
    ['/public/tickets', 'Bearer grant1'], ['/tickets/' + ticketId, 'Bearer synthetic-single'],
    ['/public/sessions', null], ['/public/tickets', 'Bearer grant2'],
  ])
  assert.deepEqual(calls[1].body, report)
  assert.equal(calls[1].key, calls[2].key)
  assert.notEqual(calls[2].key, calls[5].key)
})

test('登入、授權分頁、受理、標讀及登出', async t => {
  const calls = mock(t, [
    [200, { accessToken: 'synthetic-account' }], [200, { displayName: '測試者' }],
    [200, { items: [{ state: 'disabled' }, { state: 'active', workspaceId: project }], nextCursor: null }],
    [200, { items: [], nextCursor: 'a+b' }], [200, { items: [row], nextCursor: null }],
    [202, { resourceId: ticketId }], [200, row], [200, {}], [200, {}],
  ])
  const account = await login({ login: 'synthetic', password: crypto.randomUUID() })
  assert.deepEqual((await account.projects()).map(p => p.workspaceId), [project])
  assert.deepEqual(await account.list(project), [row])
  assert.equal(calls[4].url, root + '/tickets?cursor=a%2Bb')
  assert.equal((await submission(project, report, account.token)()).ticketId, ticketId)
  const ticket = await readTicket(project, ticketId, account.token)
  await ticket.markRead()
  await account.logout()
  assert.ok(calls.slice(1).every(c => c.bearer === 'Bearer synthetic-account'))
  assert.deepEqual(calls[5].body, report)
  assert.deepEqual(calls[7].body, { through: row.latestActivityAt })
  assert.deepEqual(calls.slice(-2).map(c => [c.method, c.url, c.version]), [
    ['PUT', root + '/tickets/' + ticketId + '/read-position', '"v1"'],
    ['DELETE', '/api/v1/auth/session', '"v1"'],
  ])
})

test('拒絕路徑注入、跨單回應與失權，不顯示伺服器原文', async t => {
  const calls = mock(t, [[200, { ticketId: crypto.randomUUID() }], [403, { message: 'private' }]])
  await assert.rejects(readTicket(project, '../tickets', 'synthetic'), { status: 400 })
  await assert.rejects(readTicket(project, ticketId, 'synthetic'), { status: 404 })
  await assert.rejects(readTicket(project, ticketId, 'synthetic'), { status: 403, message: 'Airedale' })
  assert.equal(calls.length, 2)
})

test('清單、看板、詳情、單頁與面板共用編號及未讀，原文只當文字顯示', async () => {
  const { renderToString } = await import('vue/server-renderer')
  const { collection, detail } = await import('./src/tickets.ts')
  const ticket = {
    ...row, displayKey: 'TEST-42', status: 'open', summary: '<script>測試</script>',
    createdAt: row.latestActivityAt, drafts: ['private-draft'],
  }
  const noop = () => {}
  const views = [
    collection([ticket], false, noop), collection([ticket], true, noop),
    ...['詳情', '單頁', '面板'].map(view => detail(ticket, view, noop, noop)),
  ]
  for (const view of views) {
    const html = await renderToString(view)
    assert.match(html, /TEST-42/)
    assert.match(html, /aria-label="未讀"/)
    assert.match(html, /&lt;script&gt;測試/)
    assert.doesNotMatch(html, /private-draft|<script>/)
  }
})
