import test from 'node:test'
import assert from 'node:assert/strict'
import { registerHooks } from 'node:module'
import { setImmediate as settle } from 'node:timers/promises'
import { createRenderer, h } from 'vue'
import { ApiError } from './src/unified/api.ts'
import { eligible, importable, list, modes, range, sourceView } from './src/unified/sources-data.ts'

const css = registerHooks({
  load(url, ctx, next) {
    return url.endsWith('/sources.css') ? { format: 'module', source: '', shortCircuit: true } : next(url, ctx)
  },
})
const { Sources, SourceProfile } = await import('./src/unified/sources.ts')
css.deregister()
const id = () => crypto.randomUUID()
const workspaceId = id(), userId = id()
const grant = { workspaceId, grantId: id(), connectionId: id(), resourceRef: 'DEMO', mode: 'hybrid',
  actions: ['read', 'sync', 'webhook'] }
const source = { connectionId: id(), kind: 'jira', mode: 'api', connectionRef: grant.connectionId,
  grantId: grant.grantId, projectRef: 'DEMO', health: 'ready', enabled: true, trigger: { kind: 'manual' },
  native: { deployment: 'jira_cloud', verifySecretRef: 'hidden' }, webhookUrl: 'hidden',
  filters: {}, permissions: { level: 'read' } }
const account = { userId, accountId: id(), externalUserId: 'demo', instanceKey: id(), verifiedAt: '2026-01-01T00:00:00Z' }
const result = data => ({ data, etag: '"v1"' })
const page = (...items) => result({ items, nextCursor: null })
const path = '/sources/' + source.connectionId

async function mount(t, component, handler, admin = true, rows = [source]) {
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
    workspace: { workspaceId, roles: admin ? ['workspace_admin'] : ['developer'], state: 'active' },
    principal: { userId, kind: 'human' }, signal: controller.signal,
    async request(url, options) {
      calls.push([url, options])
      if (url === '/connection-grants') return page(grant)
      if (url === '/sources' && !options.method) return page(...rows)
      if (url === path && !options.method) return result(source)
      return handler(url, options)
    },
  }
  host.render(h(component, { ctx }), root)
  t.after(() => host.render(null, root))
  await settle()
  const walk = el => [el, ...el.children.flatMap(walk)]
  const find = label => walk(root).find(el => el.tag === 'button' && el.text === label)
  return {
    calls, controller, find, text: () => walk(root).map(el => el.text).join(''),
    async click(label) { find(label).props.onClick(); await settle() },
    async choose(label, value) {
      walk(root).find(el => el.tag === 'select' && el.props.title === label).props.onChange({ target: { value } })
      await settle()
    },
    async submit(fields, verification = '') {
      const node = { value: verification }
      const form = { querySelector: () => node, reset() {} }
      const original = globalThis.FormData
      try {
        globalThis.FormData = class extends Map { constructor() { super(Object.entries(fields)) } }
        walk(root).find(el => el.tag === 'form').props.onSubmit({ preventDefault() {}, currentTarget: form })
      } finally { globalThis.FormData = original }
      assert.equal(node.value, '')
      await settle()
    },
  }
}

test('授權須同工作區、未撤銷且可讀，模式與動作取交集', () => {
  assert.ok(eligible(grant, workspaceId))
  for (const change of [{ workspaceId: id() }, { revokedAt: 'now' }, { actions: ['sync'] }, { serviceKind: 'llm' }])
    assert.equal(eligible({ ...grant, ...change }, workspaceId), false)
  assert.deepEqual(modes(grant), ['api', 'webhook', 'hybrid'])
  assert.deepEqual(modes({ ...grant, mode: 'api' }), ['api'])
  assert.deepEqual(modes({ ...grant, actions: ['read', 'webhook'] }), ['webhook'])
  for (const change of [{ enabled: false }, { health: 'unavailable' }, { mode: 'webhook' }])
    assert.equal(importable({ ...source, ...change }, grant), false)
  assert.doesNotMatch(JSON.stringify(sourceView(source)), /hidden/)
})

test('分頁游標編碼、循環中止，拒絕倒置區間', async () => {
  const paths = []
  await assert.rejects(list(async url => {
    paths.push(url)
    return result({ items: [], nextCursor: 'a&b' })
  }, '/sources', new AbortController().signal, sourceView), { status: 503 })
  assert.deepEqual(paths, ['/sources', '/sources?cursor=a%26b'])
  assert.throws(() => range('2026-01-02', '2026-01-01'), { status: 422 })
})

test('非管理員不查管理資料', async t => {
  const ui = await mount(t, Sources, null, false)
  assert.equal(ui.calls.length, 0)
  assert.match(ui.text(), /權限/)
})

test('歷史匯入使用綁定版本與 UTC，重複送出只寫一次，過期清除操作', async t => {
  let reject
  const ui = await mount(t, Sources, () => new Promise((_, fail) => reject = fail))
  await ui.click('歷史匯入')
  const values = { from: '2026-01-01T00:00+08:00', until: '2026-01-02T00:00+08:00' }
  await ui.submit(values)
  await ui.submit(values)
  const writes = ui.calls.filter(([, o]) => o.method)
  assert.equal(writes.length, 1)
  const [[url, options]] = writes
  assert.equal(url, path + '/imports')
  assert.equal(options.match, '"v1"')
  assert.ok(options.key)
  assert.deepEqual(options.body, { from: '2025-12-31T16:00:00.000Z', until: '2026-01-01T16:00:00.000Z' })
  reject(new ApiError(412))
  await settle()
  assert.match(ui.text(), /版本已過期/)
  assert.doesNotMatch(ui.text(), /確認匯入|DEMO|hidden/)
})

test('更新略去不可變欄位及未知初判設定，刪除需另取版本確認', async t => {
  const ui = await mount(t, Sources, () => result({}))
  await ui.click('編輯設定')
  await ui.submit({ labels: 'A\nB', interval: '90' })
  const [, update] = ui.calls.find(([, o]) => o.method === 'PUT')
  assert.equal(update.match, '"v1"')
  assert.deepEqual(update.body, { enabled: true, mode: 'api', trigger: { kind: 'manual' }, permissions: { level: 'read' },
    native: { deployment: 'jira_cloud' }, filters: { labels: ['A', 'B'] }, intervalSeconds: 90 })
  await ui.click('移除來源')
  assert.equal(ui.calls.at(-1)[0], path)
  await ui.click('確認移除')
  assert.equal(ui.calls.find(([, o]) => o.method === 'DELETE')[1].match, '"v1"')
})

test('個人綁定只傳至工作區帳號端點，失敗不回顯或重送證明', async t => {
  const ui = await mount(t, SourceProfile, (_, o) => {
    if (o.method) throw new Error('synthetic-proof')
    return page()
  }, false)
  await ui.submit({ connection: grant.connectionId, actor: 'demo' }, 'synthetic-proof')
  assert.deepEqual(ui.calls.map(([url]) => url), ['/external-accounts', '/external-accounts'])
  assert.deepEqual(ui.calls[1][1].body, { connectionId: grant.connectionId, externalUserId: 'demo', proof: 'synthetic-proof' })
  assert.doesNotMatch(ui.text(), /synthetic-proof/)
  await ui.click('重新讀取')
  assert.equal(ui.calls.filter(([, o]) => o.method).length, 1)
})

test('解除限本人且需版本，離頁中止並清空資料', async t => {
  const ui = await mount(t, SourceProfile, url => url === '/external-accounts' ? page(account) : result(account), false)
  await ui.click('解除綁定')
  await ui.click('確認解除')
  const [url, options] = ui.calls.find(([, o]) => o.method === 'DELETE')
  assert.equal(url, '/external-accounts/' + account.accountId)
  assert.equal(options.match, '"v1"')
  ui.controller.abort()
  await settle()
  assert.ok(options.signal.aborted)
  assert.doesNotMatch(ui.text(), /demo/)
  const denied = await mount(t, SourceProfile, () => page({ ...account, userId: id() }), false)
  assert.doesNotMatch(denied.text(), /demo|解除綁定/)
})

test('從授權建立混合來源，驗證 ID 僅送出一次，無額外寫入權限', async t => {
  const ui = await mount(t, Sources, () => result(source), true, [])
  await ui.choose('專案與組織連線', grant.grantId)
  assert.doesNotMatch(ui.text(), /允許留言/)
  await ui.choose('同步模式', 'hybrid')
  await ui.choose('通知入口', 'receiver')
  const verifier = id()
  await ui.submit({}, verifier)
  const [url, options] = ui.calls.find(([, o]) => o.method === 'POST')
  assert.equal(url, '/sources')
  assert.equal(options.body.connectionRef, grant.connectionId)
  assert.equal(options.body.projectRef, grant.resourceRef)
  assert.deepEqual(options.body.native, { deployment: 'jira_cloud', ingress: 'receiver', verifySecretRef: verifier })
  assert.equal(options.body.permissions.level, 'read')
  assert.ok(!ui.text().includes(verifier))
})
