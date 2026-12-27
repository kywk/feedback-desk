import test from 'node:test'
import assert from 'node:assert/strict'
import { registerHooks } from 'node:module'
import { setImmediate as settle } from 'node:timers/promises'
import { createRenderer, h } from 'vue'
import { ApiError } from './src/unified/api.ts'
import { registration } from './src/unified/providers-data.ts'

const hook = registerHooks({
  load(url, ctx, next) {
    return url.endsWith('/providers.css') ? { format: 'module', source: '', shortCircuit: true } : next(url, ctx)
  },
})
const { Providers } = await import('./src/unified/providers.ts')
hook.deregister()
const uuid = () => crypto.randomUUID().replace(/^(.{14})./, '$17')
const workspaceId = uuid(), grantId = uuid(), providerId = uuid(), defId = uuid(), instanceId = uuid()
const path = '/agent-providers/' + providerId, defPath = '/agents/' + defId
const result = (data, etag = '"v2"') => ({ data, etag })
const page = (items, nextCursor = null) => result({ items, nextCursor })
const grant = { grantId, workspaceId, serviceName: '合成服務', serviceKind: 'llm', actions: ['discover', 'invoke'] }
const target = { name: '測試模型', alias: 'demo', capabilities: ['text', 'read', 'modify'], roles: ['pm', 'rd'],
  state: 'available', mode: 'execution', definitions: [{ role: 'pm', definitionId: defId }] }
const def = { id: defId, providerId, targetAlias: target.alias, role: 'pm', instructionRevision: 1, capabilities: ['text'] }
const instance = { id: instanceId, definitionId: defId, instanceName: 'lab', concurrency: 1, state: 'pending', version: 1 }
const pull = { registration: registration(grantId, 'bridge', 'bridge') }

async function mount(t, options = {}) {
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
  const provider = { providerId, registration: registration(grantId, 'llm', 'responses'), binding: { state: 'active' },
    version: 2, sync: { state: 'ready', lastSuccessAt: '2026-01-01T00:00:00Z' }, ...options.provider }
  const definition = { ...def, ...options.definition }
  const rows = { definitions: [definition], instances: [instance],
    providers: [{ id: providerId, enabled: true, ...provider.registration }], ...options.rows }
  const ctx = {
    workspace: { workspaceId, roles: ['workspace_admin'], state: 'active' },
    workspaceAdmin: options.admin ?? true, principal: { kind: 'human' }, signal: controller.signal,
    async request(url, opts) {
      calls.push([url, opts])
      const override = options.handler?.(url, opts)
      if (override) return override
      if (opts.method) return result({ resourceId: defId })
      if (url === '/agents') return result(rows)
      if (url === path) return result(provider)
      if (url === defPath) return result(definition, '"def"')
      if (url === '/agent-instances/' + instanceId) return result(instance, '"instance"')
      if (url === '/connection-grants') return page(options.grants ?? [grant])
      if (url === path + '/catalog') return page([target])
      throw new Error('unexpected request')
    },
  }
  host.render(h(Providers, { ctx }), root)
  t.after(() => host.render(null, root))
  await settle()
  const walk = el => [el, ...el.children.flatMap(walk)]
  const find = label => walk(root).find(el => el.tag === 'button' && el.text === label)
  const click = async label => {
    assert.ok(find(label), label)
    assert.ok(!find(label).props.disabled, label)
    find(label).props.onClick()
    await settle()
  }
  if (find('管理服務')) await click('管理服務')
  return { calls, controller, find, click, text: () => walk(root).map(el => el.text).join(''),
    writes: () => calls.filter(([, o]) => o.method),
    async input(label, value) {
      const el = walk(root).find(el => el.tag === 'label' && el.children.some(c => c.text === label))
      el.children.find(c => c.tag === 'input').props.onInput({ target: { value } })
      await settle()
    },
    async choose(label, value) {
      walk(root).find(el => el.props.title === label).props.onChange({ target: { value } })
      await settle()
    },
    async confirm() {
      walk(root).find(el => el.props.type === 'checkbox' && !el.props.disabled).props.onChange({ target: { checked: true } })
      await settle()
    },
  }
}

test('三來源協定受限，授權清單排除跨區與撤銷，登記不送憑證', async t => {
  assert.throws(() => registration(grantId, 'corgi', 'bridge'))
  for (const [service, protocol, kind] of [['llm', 'responses', 'managed'], ['corgi', 'a2a_1.0', 'corgi'],
    ['mcp', 'mcp', 'external'], ['bridge', 'bridge', 'external'], ['a2a', 'a2a_1.0', 'external']])
    assert.deepEqual(registration(grantId, service, protocol), { grantId, protocol, kind })
  const ui = await mount(t, { rows: { providers: [] }, grants: [grant,
    { ...grant, workspaceId: uuid(), serviceName: '跨區' }, { ...grant, revokedAt: '2026', serviceName: '撤銷資料' }] })
  assert.doesNotMatch(ui.text(), /跨區|撤銷資料/)
  await ui.choose('工作區授權', grantId)
  await ui.choose('通訊協定', 'chat_completions')
  await ui.click('登記服務')
  assert.equal(ui.writes()[0][0], '/agent-providers')
  assert.deepEqual(ui.writes()[0][1].body, { grantId, protocol: 'chat_completions', kind: 'managed' })
})

test('Corgi 更換母案需再次確認，停用不用母案', async t => {
  const ui = await mount(t, { provider: { registration: registration(grantId, 'corgi', 'a2a_1.0'),
    binding: { state: 'active', parentRef: 'old' } } })
  await ui.input('Corgi 母案識別碼', 'new')
  assert.ok(ui.find('更換母案').props.disabled)
  await ui.confirm()
  await ui.click('更換母案')
  await ui.click('確認停用')
  assert.equal(ui.writes()[0][0], path + '/binding')
  assert.equal(ui.writes()[0][1].match, '"v2"')
  assert.deepEqual(ui.writes().map(([, o]) => o.body), [{ enabled: true, parentRef: 'new', confirmParentChange: true }, { enabled: false }])
})

test('同步使用服務版本，衝突清除舊目錄，禁止重送', async t => {
  const ui = await mount(t, { handler(url) {
    if (url === path + '/sync') throw new ApiError(412)
    if (url === path + '/catalog') return page([], 'next')
    if (url === path + '/catalog?cursor=next') return page([target])
  } })
  assert.match(ui.text(), /測試模型/)
  await ui.click('同步目錄')
  assert.deepEqual(ui.writes()[0][1].body, { version: 2 })
  assert.equal(ui.writes()[0][1].match, '"v2"')
  assert.equal(ui.writes().length, 1)
  assert.match(ui.text(), /已重讀/)
  assert.doesNotMatch(ui.text(), /測試模型/)
})

test('角色必要能力、定義 ID、試跑確認與版本分離', async t => {
  const ui = await mount(t, { handler(url) {
    if (url === '/agent-trials') return result({ reason: 'synthetic_draft', mode: 'consultation' })
  } })
  assert.ok(ui.text().includes(defId))
  await ui.choose('角色', 'rd')
  await ui.click('登記 Agent')
  assert.deepEqual(ui.writes()[0][1].body, { role: 'rd', providerId, targetAlias: 'demo', instructionRevision: 1,
    capabilities: ['text', 'read'] })
  await ui.click('設定試跑')
  await ui.choose('合成範例', 'synthetic_deep')
  assert.equal(ui.writes().length, 1)
  await ui.click('確認試跑')
  assert.equal(ui.writes()[1][1].match, '"def"')
  assert.deepEqual(ui.writes()[1][1].body, { confirmed: true, definitionId: defId, sampleId: 'synthetic_deep' })
  assert.match(ui.text(), /取得草稿/)
})

test('無權不查詢，目錄過期禁止登記與試跑', async t => {
  const denied = await mount(t, { admin: false })
  assert.equal(denied.calls.length, 0)
  const stale = await mount(t, { provider: { sync: { state: 'stale', lastSuccessAt: '2026-01-01' } } })
  assert.ok(!stale.find('設定試跑') && !stale.find('登記 Agent'))
})

test('Bridge 配對不帶目錄別名，短效值關閉後無法從重播取回，撤銷使用實例版本', async t => {
  let issued = false
  const ui = await mount(t, { provider: pull, definition: { targetAlias: undefined }, handler(url) {
    if (url === defPath + '/pairings') {
      const response = result({ resourceId: instanceId, code: issued ? undefined : 'synthetic-once' })
      issued = true
      return response
    }
  } })
  await ui.click('登記 Agent')
  assert.ok(!('targetAlias' in ui.writes()[0][1].body))
  for (let n = 0; n < 2; n++) {
    await ui.click('配對實例')
    await ui.input('實例名稱', 'lab')
    await ui.click('核發配對碼')
    assert.equal(ui.text().includes('synthetic-once'), n === 0)
    if (!n) await ui.click('關閉配對碼')
    assert.doesNotMatch(ui.text(), /synthetic-once/)
  }
  assert.equal(ui.writes()[1][1].match, '"def"')
  await ui.click('撤銷實例')
  await ui.click('確認撤銷')
  const [url, opts] = ui.writes().at(-1)
  assert.equal(url, '/agent-instances/' + instanceId)
  assert.equal(opts.method, 'DELETE')
  assert.equal(opts.match, '"instance"')
  assert.equal(opts.body, undefined)
})

test('切頁後忽略延遲配對碼', async t => {
  const pending = Promise.withResolvers()
  const ui = await mount(t, { provider: pull, handler(url) {
    if (url === defPath + '/pairings') return pending.promise
  } })
  await ui.click('配對實例')
  await ui.input('實例名稱', 'lab')
  await ui.click('核發配對碼')
  assert.equal(ui.writes().length, 1)
  ui.controller.abort()
  pending.resolve(result({ resourceId: instanceId, code: 'late-code' }))
  await settle()
  assert.doesNotMatch(ui.text(), /late-code|實例名稱/)
})

test('外部 Gateway 可單獨登記，已知撤銷授權不能手動重用', async t => {
  const ui = await mount(t, { rows: { providers: [] }, grants: [{ ...grant, revokedAt: '2026-01-01' }] })
  await ui.input('授權 ID（UUIDv7）', grantId)
  assert.ok(ui.find('登記服務').props.disabled)
  const gateway = uuid()
  await ui.input('授權 ID（UUIDv7）', gateway)
  await ui.choose('服務來源', 'mcp')
  await ui.click('登記服務')
  assert.deepEqual(ui.writes()[0][1].body, { kind: 'external', protocol: 'mcp', grantId: gateway })
})

test('首次啟用只送 binding，失權後清除原定義且不試跑', async t => {
  const ui = await mount(t, { provider: { binding: { state: 'pending' }, sync: { state: 'never' } },
    handler(url) { if (url === path + '/binding') throw new ApiError(403) } })
  assert.ok(!ui.find('設定試跑'))
  await ui.click('授權並啟用')
  assert.deepEqual(ui.writes()[0][1].body, { enabled: true })
  assert.equal(ui.writes().length, 1)
  assert.ok(!ui.text().includes(defId))
  assert.match(ui.text(), /確認權限/)
})
