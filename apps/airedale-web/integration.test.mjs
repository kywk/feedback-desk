import test from 'node:test'
import assert from 'node:assert/strict'
import { registerHooks } from 'node:module'
import { setImmediate as settle } from 'node:timers/promises'
import { createRenderer, h } from 'vue'
import { ApiError } from './src/unified/api.ts'

const hook = registerHooks({
  load(url, ctx, next) {
    return url.endsWith('/integration.css') ? { format: 'module', source: '', shortCircuit: true } : next(url, ctx)
  },
})
const { Integration } = await import('./src/unified/integration.ts')
hook.deregister()

const id = () => crypto.randomUUID()
const organizationId = id(), workspaceId = id(), secretId = id()
const link = { connectionId: id(), name: '合成連線', kind: 'git', endpoint: 'https://127.0.0.1',
  secretRef: secretId, enabled: true, health: 'healthy', instanceKey: id() }
const grant = { workspaceId, connectionId: link.connectionId, grantId: id(), resourceRef: 'demo/repo',
  actions: ['read'], mode: 'api' }
const repo = { repositoryId: id(), ruleVersion: 2, config: { mode: 'remote', name: '示範庫', purpose: '分析',
  baseBranch: 'main', dependencies: [], stack: ['Go'], grantId: grant.grantId, locator: link.endpoint + '/demo/repo',
  rules: [{ action: 'read', effect: 'allow', riskFloor: 1, sources: [], modules: [], keywords: [], pathPattern: 'src/**' }] } }
const result = data => ({ data, etag: '"detail"' })
const page = (...items) => result({ items, nextCursor: null })
const cid = '/connections/' + link.connectionId
const gid = '/connection-grants/' + grant.grantId
const rid = '/repositories/' + repo.repositoryId

async function mount(t, route, respond = () => undefined, admin = true) {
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
  const send = org => async (path, options) => {
    calls.push({ org, path, ...options })
    const custom = respond(path, options)
    if (custom) return custom
    if (options.method) return result({})
    return { '/connection-grants': page(grant), '/connections': page(link), '/repositories': result([repo]),
      '/secrets': page({ secretId, provider: 'builtin' }), [cid]: result(link), [gid]: result(grant),
      [rid]: result(structuredClone(repo)) }[path]
  }
  const ctx = {
    page: route, signal: controller.signal, request: send(false), orgRequest: send(true),
    orgAdmin: route === 'system' && admin, workspaceAdmin: route === 'settings' && admin,
    organization: { state: 'active', organizationId },
    workspace: { workspaceId, organizationId, name: '測試區', state: 'active', roles: route === 'settings' ? ['workspace_admin'] : ['viewer'] },
    principal: { userId: id(), kind: 'human', workspaceId, organizationId, platformAdmin: true },
  }
  host.render(h(Integration, { ctx }), root)
  t.after(() => host.render(null, root))
  await settle()
  const walk = el => [el, ...el.children.flatMap(walk)]
  const nodes = () => walk(root)
  const find = label => nodes().find(el => el.tag === 'button' && el.text === label)
  return {
    calls, controller, find, writes: () => calls.filter(c => c.method),
    text: () => nodes().map(el => el.text).join(''),
    async click(label) { find(label).props.onClick(); await settle() },
    async submit() { nodes().find(el => el.tag === 'form').props.onSubmit({ preventDefault() {} }); await settle() },
    async fill(label, value) {
      const el = nodes().find(el => el.tag === 'label' && el.children[0].text.startsWith(label))
      const input = el.children[1].props
      ;(input.onInput ?? input.onChange)({ target: { value } })
      await settle()
    },
    async check(label) {
      nodes().find(el => el.tag === 'label' && el.children[1].text === label).children[0].props.onChange({ target: { checked: true } })
      await settle()
    },
  }
}

test('組管建立 A2A 使用保管庫參照，拒絕網址夾帶憑證，維護與探測使用明細版本', async t => {
  const ui = await mount(t, 'system')
  assert.ok(!ui.text().includes(secretId) && !ui.text().includes(link.endpoint))
  await ui.click('新增連線')
  await ui.fill('連線名稱', '測試')
  await ui.fill('連線類型', 'a2a')
  await ui.fill('驗證方式', 'api_key')
  await ui.fill('保管庫憑證', '0')
  await ui.fill('已核准', link.endpoint + '?foo=bar')
  await ui.submit()
  assert.equal(ui.writes().length, 0)
  await ui.fill('已核准', link.endpoint)
  await ui.submit()
  const [post] = ui.writes()
  assert.equal(post.path, '/connections')
  assert.ok(post.org && post.method === 'POST')
  assert.deepEqual(post.body, { name: '測試', kind: 'a2a', authScheme: 'api_key', secretRef: secretId,
    endpoint: link.endpoint, privateWorkspaceId: workspaceId })
  await ui.click('維護連線')
  await ui.fill('連線名稱', '更名')
  await ui.submit()
  await ui.click('探測')
  assert.equal(ui.writes().length, 2)
  await ui.submit()
  const [, put, probe] = ui.writes()
  assert.deepEqual(put.body, { name: '更名', enabled: true, endpoint: link.endpoint, secretRef: secretId })
  assert.deepEqual([put, probe].map(x => [x.path, x.org, x.method, x.match]),
    [[cid, true, 'PUT', '"detail"'], [cid + '/probe', true, 'POST', '"detail"']])
  assert.equal(probe.body, undefined)
})

test('授權與撤銷限目前工作區，過期後清空且不重送', async t => {
  const ui = await mount(t, 'system', (_, o) => { if (o.method === 'DELETE') throw new ApiError(412) })
  await ui.click('授權工作區')
  await ui.fill('資源識別', grant.resourceRef)
  await ui.check('讀取')
  await ui.submit()
  const [post] = ui.writes()
  assert.deepEqual(post.body, { connectionId: link.connectionId, actions: ['read'], resourceRef: grant.resourceRef, mode: 'api' })
  assert.equal(post.path, '/connection-grants')
  await ui.click('撤銷授權')
  await ui.submit()
  assert.match(ui.text(), /版本已過期/)
  assert.ok(!ui.text().includes(grant.resourceRef))
  await ui.click('重新讀取')
  const [, del] = ui.writes()
  assert.equal(ui.writes().length, 2)
  assert.deepEqual([del.path, del.method, del.match], [gid, 'DELETE', '"detail"'])
  assert.ok(!post.org && !del.org)
})

test('工作區管理員僅讀授權，可換基底且保留完整規則，建立本機庫預期 201', async t => {
  const ui = await mount(t, 'settings')
  assert.ok(!ui.find('撤銷授權') && !ui.find('新增連線'))
  await ui.click('編輯基底與規則')
  await ui.fill('基底分支', 'stable')
  await ui.submit()
  const [put] = ui.writes()
  assert.deepEqual([put.path, put.method, put.match], [rid, 'PUT', '"detail"'])
  assert.deepEqual(put.body, { ...repo.config, baseBranch: 'stable' })
  await ui.click('新增程式庫')
  await ui.fill('取得方式', 'local')
  await ui.fill('程式庫名稱', '範例')
  await ui.fill('核准根目錄', '/synthetic/repo')
  await ui.fill('基底分支', 'main')
  await ui.fill('用途', '測試')
  await ui.fill('相對路徑模式', 'src/**')
  await ui.submit()
  const [, post] = ui.writes()
  assert.deepEqual([post.path, post.method, post.expected], ['/repositories', 'POST', 201])
  assert.equal(post.body.grantId, undefined)
  assert.ok(ui.calls.every(c => !c.org))
})

test('平台角色不能取代管理員，跨區授權拒讀，分頁後排除其他區專用連線', async t => {
  for (const route of ['settings', 'system']) assert.equal((await mount(t, route, undefined, false)).calls.length, 0)
  const denied = await mount(t, 'settings', () => page({ ...grant, workspaceId: id() }))
  assert.match(denied.text(), /權限/)
  assert.ok(!denied.text().includes(grant.resourceRef))
  const ui = await mount(t, 'system', path => {
    if (path === '/connections') return result({ items: [{ ...link, privateWorkspaceId: id(), name: '不可見' }], nextCursor: 'a&b' })
    if (path === '/connections?cursor=a%26b') return page(link)
  })
  assert.ok(ui.text().includes(link.name) && !ui.text().includes('不可見'))
  ui.controller.abort()
  await settle()
  assert.ok(!ui.text().includes(link.name))
})

test('失權與切頁時丟棄明細，不洩漏錯誤或開啟舊表單', async t => {
  const ui = await mount(t, 'system', path => { if (path === gid) throw new ApiError(403) })
  await ui.click('撤銷授權')
  assert.ok(!ui.text().includes(grant.resourceRef))
  const pending = Promise.withResolvers()
  const late = await mount(t, 'system', path => path === cid ? pending.promise : undefined)
  await late.click('探測')
  late.controller.abort()
  pending.resolve(result(link))
  await settle()
  assert.ok(!late.find('確認探測') && !late.text().includes(link.endpoint))
})

test('已撤銷的遠端授權不能繼續允許讀取，但原路徑可改為全面拒絕', async t => {
  const ui = await mount(t, 'settings', path => path === '/connection-grants'
    ? page({ ...grant, revokedAt: '2026-12-20T00:00:00Z' }) : undefined)
  assert.match(ui.text(), /已撤銷/)
  await ui.click('編輯基底與規則')
  await ui.submit()
  assert.equal(ui.writes().length, 0)
  await ui.fill('效果', 'deny')
  await ui.submit()
  const [put] = ui.writes()
  assert.equal(put.body.grantId, grant.grantId)
  assert.equal(put.body.rules[0].effect, 'deny')
})

test('缺少明細版本時禁止探測，停用連線不可探測或授權', async t => {
  const ui = await mount(t, 'system', path => path === cid ? { data: link, etag: '' } : undefined)
  await ui.click('探測')
  assert.ok(!ui.find('確認探測'))
  assert.match(ui.text(), /版本已過期/)
  assert.equal(ui.writes().length, 0)
  const disabled = await mount(t, 'system', path => path === '/connections' ? page({ ...link, enabled: false }) : undefined)
  assert.ok(disabled.find('探測').props.disabled && disabled.find('授權工作區').props.disabled)
})
