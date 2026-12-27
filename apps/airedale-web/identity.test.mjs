import test from 'node:test'
import assert from 'node:assert/strict'
import { setImmediate as settle } from 'node:timers/promises'
import { createRenderer, h } from 'vue'
import { ApiError } from './src/unified/api.ts'
import { Identity, scopesFor } from './src/unified/identity.ts'

const id = () => crypto.randomUUID()
const workspaceId = id(), userId = id(), serviceId = id()
const expiry = '2099-01-01T12:00'
const token = { workspaceId, userId, kind: 'api', scopes: ['tickets:read'], tokenId: id(),
  expiresAt: new Date(expiry).toISOString() }
const service = { ...token, userId: serviceId, tokenId: id(), kind: 'service' }
const result = (data, etag = '"v1"') => ({ data, etag })

async function mount(t, handler, options = {}) {
  const make = text => ({ text, children: [], props: {} })
  const root = make('')
  const host = createRenderer({
    createElement: tag => ({ ...make(''), tag }), createText: make, createComment: () => make(''),
    setText(el, text) { el.text = text }, setElementText(el, text) { el.text = text; el.children = [] },
    patchProp(el, key, _, value) { el.props[key] = value },
    insert(el, parent, before) {
      el.parent = parent
      parent.children.splice(before ? parent.children.indexOf(before) : parent.children.length, 0, el)
    },
    remove(el) { const list = el.parent.children; list.splice(list.indexOf(el), 1) },
    parentNode: el => el.parent,
    nextSibling(el) { const list = el.parent.children; return list[list.indexOf(el) + 1] },
  })
  const controller = new AbortController()
  const calls = []
  const ctx = {
    page: 'profile', workspace: { workspaceId, roles: ['developer'] }, principal: { userId },
    signal: controller.signal,
    async request(path, opts = {}) {
      calls.push([path, opts])
      if (path === '/tokens' && !opts.method) return result({ items: [token, service,
        { ...token, tokenId: 'foreign', workspaceId: id() }, { ...token, tokenId: 'other-owner', userId: id() }], nextCursor: null })
      return handler(path, opts)
    },
    ...options,
  }
  host.render(h(Identity, { ctx }), root)
  t.after(() => host.render(null, root))
  await settle()
  const walk = el => [el, ...el.children.flatMap(walk)]
  const find = label => walk(root).find(el => el.tag === 'button' && el.text === label)
  const input = label => walk(root).find(el => el.tag === 'label' && walk(el).some(n => n.text === label))
    .children.find(n => n.tag === 'input')
  return {
    calls, controller, find, text: () => walk(root).map(el => el.text).join(''),
    async click(label) {
      assert.ok(find(label) && !find(label).props.disabled, label)
      find(label).props.onClick()
      await settle()
    },
    async fill(label, value) {
      input(label).props.onInput({ target: { value } })
      await settle()
    },
    async choose(value) {
      walk(root).find(n => n.tag === 'select').props.onChange({ target: { value } })
      await settle()
    },
    async prepare(scope) {
      input(scope).props.onChange({ target: { checked: true } })
      await settle()
      await this.fill('到期時間（本地時間）', expiry)
    },
  }
}

test('角色與用途限制授權，管理角色不自帶工單權限', () => {
  assert.deepEqual(scopesFor('api', ['workspace_admin']), [])
  assert.deepEqual(scopesFor('service', ['reporter']), ['tickets:read', 'tickets:write'])
  assert.deepEqual(scopesFor('cli', ['viewer']), ['tickets:read', 'mcp'])
  assert.deepEqual(scopesFor('inspection', ['reporter']), [])
  assert.deepEqual(scopesFor('inspection', ['reviewer']), ['inspection:read', 'inspection:reply'])
  assert.deepEqual(scopesFor('inspection', ['developer']), ['inspection:read', 'inspection:reply', 'inspection:confirm'])
})

test('個人巡檢頒發清除先前用途，合成值只顯示一次', async t => {
  const ui = await mount(t, (_, opts) => result({ metadata: { ...token, ...opts.body }, accessToken: 'synthetic-only' }))
  assert.ok(ui.text().includes(token.tokenId))
  assert.ok(!ui.text().includes(service.tokenId))
  assert.doesNotMatch(ui.text(), /foreign|other-owner/)
  await ui.prepare('使用 MCP')
  await ui.choose('inspection')
  assert.ok(ui.find('頒發 Token').props.disabled)
  await ui.prepare('巡檢請求確認')
  await ui.click('頒發 Token')
  assert.deepEqual(ui.calls.at(-1)[1].body, { kind: 'inspection', userId, scopes: ['inspection:confirm'], expiresAt: token.expiresAt })
  assert.equal(ui.text().split('synthetic-only').length, 2)
  await ui.click('已保存並關閉')
  assert.doesNotMatch(ui.text(), /synthetic-only/)
})

test('設定頁只供工作區管理員，角色取自目標帳號，撤銷用單筆版本', async t => {
  const blocked = await mount(t, null, { page: 'settings', orgAdmin: true })
  assert.equal(blocked.calls.length, 0)
  const ui = await mount(t, (path, opts) => {
    if (path === '/members/' + serviceId) return result({ userId: serviceId, roles: ['viewer'], displayName: 'Demo' })
    if (path === '/tokens') return result({ metadata: service, accessToken: 'synthetic-service' })
    if (path === '/tokens/' + service.tokenId && !opts.method) return result(service, '"single"')
    throw new ApiError(412)
  }, { page: 'settings', workspaceAdmin: true })
  assert.doesNotMatch(ui.text(), /我的通知訂閱|使用 MCP/)
  assert.ok(!ui.text().includes(token.tokenId))
  await ui.fill('服務帳號 ID', serviceId)
  await ui.click('核對工作區成員')
  assert.doesNotMatch(ui.text(), /寫入工單|使用 MCP/)
  await ui.prepare('讀取工單')
  await ui.click('頒發 Token')
  assert.equal(ui.calls.at(-1)[1].body.userId, serviceId)
  assert.equal(ui.calls.at(-1)[1].body.kind, 'service')
  await ui.click('已保存並關閉')
  await ui.click('撤銷 Token')
  await ui.click('確認撤銷 Token')
  assert.deepEqual(ui.calls.filter(([, o]) => o.method === 'DELETE'), [
    ['/tokens/' + service.tokenId, { method: 'DELETE', match: '"single"' }],
  ])
  assert.match(ui.text(), /版本已變更/)
  assert.ok(!ui.find('確認撤銷 Token'))
})

test('切頁後忽略遲到的頒發回覆，連按只寫一次', async t => {
  const pending = Promise.withResolvers()
  const ui = await mount(t, () => pending.promise)
  await ui.prepare('讀取工單')
  const press = ui.find('頒發 Token').props.onClick
  press()
  press()
  ui.controller.abort()
  pending.resolve(result({ metadata: token, accessToken: 'synthetic-late' }))
  await settle()
  assert.equal(ui.calls.filter(([, o]) => o.method === 'POST').length, 1)
  assert.equal(ui.text(), '')
})

test('訂閱及通知分別使用單筆和分頁版本，僅可重送已隔離事件', async t => {
  const subscriptionId = id(), endpointRef = id(), eventId = id()
  const sub = { subscriptionId, endpointRef, enabled: true }
  const path = '/subscriptions/' + subscriptionId, list = path + '/notifications'
  const ui = await mount(t, (url, opts) => {
    if (opts.method === 'DELETE') sub.enabled = false
    if (url === '/subscriptions' || url === path) return result(sub, '"sub"')
    if (url === list) return result({ items: [{ eventId: id(), attempts: 1, state: 'delivered' }], nextCursor: 'a+b' })
    if (url === list + '?cursor=a%2Bb') return result({ items: [{ eventId, attempts: 2, state: 'quarantined' }] }, '"events"')
    return result({})
  })
  await ui.fill('已核准並驗證的端點 ID', endpointRef)
  await ui.click('建立訂閱')
  assert.deepEqual(ui.calls[1][1].body, { endpointRef })
  assert.equal(ui.calls[1][1].expected, 202)
  await ui.click('查詢通知')
  assert.ok(!ui.find('重送通知'))
  await ui.click('下一頁通知')
  assert.ok(ui.find('重送通知').props.disabled)
  await ui.fill('重送原因', ' 已修正 ')
  await ui.click('重送通知')
  assert.deepEqual(ui.calls.at(-2), [list + '/' + eventId + '/replay',
    { method: 'POST', expected: 202, match: '"events"', body: { reason: '已修正' } }])
  await ui.click('撤銷訂閱')
  await ui.click('確認撤銷訂閱')
  assert.deepEqual(ui.calls.at(-2), [path, { method: 'DELETE', expected: 202, match: '"sub"' }])
  assert.ok(!ui.find('查詢通知'))
})

test('兼具組織管理權先查服務帳號，停用或改動 ID 不保留授權', async t => {
  const orgCalls = []
  const ui = await mount(t, () => result({ userId: serviceId, roles: ['developer'], displayName: 'Demo' }), {
    page: 'settings', workspaceAdmin: true, orgAdmin: true,
    async orgRequest(path) {
      orgCalls.push(path)
      return result({ userId: serviceId, state: orgCalls.length === 1 ? 'disabled' : 'active' })
    },
  })
  await ui.fill('服務帳號 ID', serviceId)
  await ui.click('核對工作區成員')
  assert.deepEqual(orgCalls, ['/service-accounts/' + serviceId])
  assert.equal(ui.calls.length, 1)
  assert.ok(!ui.find('頒發 Token'))
  await ui.click('核對工作區成員')
  assert.ok(ui.find('頒發 Token'))
  await ui.fill('服務帳號 ID', id())
  assert.ok(!ui.find('頒發 Token'))
})

test('重送衝突僅重讀，重讀失權清除訂閱與事件', async t => {
  const subscriptionId = id(), endpointRef = id(), eventId = id()
  let reads = 0
  const ui = await mount(t, (path, opts) => {
    if (opts.method) throw new ApiError(412)
    if (path.endsWith('/notifications')) {
      if (++reads > 1) throw new ApiError(403)
      return result({ items: [{ eventId, attempts: 1, state: 'quarantined' }] })
    }
    return result({ subscriptionId, endpointRef, enabled: true })
  })
  await ui.fill('訂閱 ID', subscriptionId)
  await ui.click('查詢訂閱')
  await ui.click('查詢通知')
  await ui.fill('重送原因', '確認')
  await ui.click('重送通知')
  assert.equal(reads, 2)
  assert.equal(ui.calls.filter(([, o]) => o.method === 'POST').length, 1)
  assert.ok(!ui.text().includes(endpointRef) && !ui.text().includes(eventId))
  assert.ok(!ui.find('撤銷訂閱'))
})

test('頒發結果不明須手動重試，沿用操作鍵且不顯示錯誤原文，失權清除一次性值', async t => {
  let attempts = 0
  const ui = await mount(t, () => {
    if (!attempts++) throw new Error('synthetic-detail')
    return result({ metadata: token, accessToken: 'synthetic-success' })
  })
  await ui.prepare('讀取工單')
  await ui.click('頒發 Token')
  assert.equal(attempts, 1)
  assert.doesNotMatch(ui.text(), /synthetic-detail/)
  await ui.click('頒發 Token')
  assert.ok(ui.calls[1][1].key)
  assert.equal(ui.calls[1][1].key, ui.calls[2][1].key)
  assert.match(ui.text(), /synthetic-success/)
  ui.controller.abort()
  await settle()
  assert.equal(ui.text(), '')
})
