import test from 'node:test'
import assert from 'node:assert/strict'
import { setImmediate as settle } from 'node:timers/promises'
import { createRenderer, h } from 'vue'
import { ApiError } from './src/unified/api.ts'
import { Retention } from './src/unified/retention.ts'
import { permitted, resolve } from './src/unified/routes.ts'

const ticket = '01980123-4567-7123-8123-456789abcdef'
const previewId = crypto.randomUUID()
const localTime = '2025-01-02T12:30'

async function mount(t, { page = 'settings', admin = true, count = 2, fail, etag = '"v1"' } = {}) {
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
  const workspaceId = crypto.randomUUID(), organizationId = crypto.randomUUID()
  const ctx = {
    page, signal: controller.signal, workspaceAdmin: admin && page === 'settings', orgAdmin: admin && page === 'system',
    organization: { organizationId, state: 'active', name: '合成組織' },
    workspace: { workspaceId, organizationId, state: 'active', name: '合成區', roles: ['workspace_admin'] },
    principal: { userId: crypto.randomUUID(), workspaceId, organizationId, kind: 'human', platformAdmin: true },
    async request(path, options) {
      calls.push({ path, ...options })
      if (path === '/retention') return { data: { days: 14, holds: [ticket] }, etag }
      if (path === '/retention/preview') return { data: { previewId, count } }
      if (fail) throw new ApiError(fail)
      return { data: { receiptId: crypto.randomUUID() } }
    },
  }
  host.render(h(Retention, { ctx }), root)
  t.after(() => host.render(null, root))
  await settle()
  const walk = el => [el, ...el.children.flatMap(walk)]
  const find = name => walk(root).find(el => el.props.name === name || el.tag === 'button' && el.text === name)?.props
  async function fill(name, value) {
    const field = find(name)
    if (field.type === 'checkbox') field.onChange({ target: { checked: value } })
    else field.onInput({ target: { value } })
    await settle()
  }
  async function click(label) {
    assert.equal(find(label).disabled, false)
    find(label).onClick()
    await settle()
  }
  async function preview() {
    await fill('before', localTime)
    await click('預覽清理')
  }
  return { calls, ctx, controller, find, fill, click, preview, text: () => walk(root).map(el => el.text).join('') }
}

test('組織預設只開放給組管，使用目前工作區的版本，不把生效天數當成預設值', async t => {
  const route = '#/space/system?filter=retention'
  assert.equal(resolve(route, 'space', permitted([], true)), undefined)
  assert.equal(resolve(route, 'space', permitted([], false, true), true).filter, 'retention')
  const denied = await mount(t, { page: 'system', admin: false })
  assert.equal(denied.calls.length, 0)
  const ui = await mount(t, { page: 'system' })
  assert.equal(ui.find('days').value, '')
  assert.equal(ui.find('預覽清理'), undefined)
  assert.equal(ui.find('加入保留'), undefined)
  await ui.fill('days', '3651')
  assert.ok(ui.find('儲存組織預設').disabled)
  await ui.fill('days', '3650')
  await ui.click('儲存組織預設')
  const { path, method, match, body, expected } = ui.calls[1]
  assert.deepEqual([path, method, match, body, expected], ['/retention/organization-policy', 'PUT', '"v1"', { days: 3650 }, 202])
})

test('工作區設定、保留和解除都須重讀，拒絕缺版本及無效工單', async t => {
  assert.equal((await mount(t, { etag: '' })).find('days'), undefined)
  const ui = await mount(t)
  await ui.fill('days', '0')
  assert.ok(ui.find('儲存工作區設定').disabled)
  await ui.fill('days', '30')
  await ui.click('儲存工作區設定')
  await ui.fill('resource', crypto.randomUUID())
  assert.ok(ui.find('加入保留').disabled)
  const other = ticket.slice(0, -1) + '0'
  await ui.fill('resource', other)
  await ui.click('加入保留')
  await ui.click('解除保留')
  assert.deepEqual(ui.calls.map(c => c.path), ['','/policy','','/hold','','/hold',''].map(p => '/retention' + p))
  assert.deepEqual(ui.calls.filter(c => c.method).map(c => c.body),
    [{ days: 30 }, { resourceId: other, held: true }, { resourceId: ticket, held: false }])
})

test('人工預覽與確認分離，修改輸入作廢，單次執行沿用原版本', async t => {
  const ui = await mount(t)
  await ui.preview()
  assert.deepEqual(ui.calls[1].body, { before: new Date(localTime).toISOString() })
  assert.ok(ui.find('確認執行清理').disabled)
  await ui.fill('confirm', true)
  const stale = ui.find('確認執行清理').onClick
  await ui.fill('days', '15')
  stale()
  assert.equal(ui.calls.length, 2)
  assert.equal(ui.find('confirm'), undefined)
  assert.ok(ui.find('預覽清理').disabled)
  await ui.fill('days', '14')
  await ui.preview()
  await ui.fill('confirm', true)
  const execute = ui.find('確認執行清理').onClick
  execute()
  execute()
  await settle()
  const writes = ui.calls.filter(c => c.path.endsWith('/execute'))
  assert.equal(writes.length, 1)
  assert.deepEqual(writes[0].body, { previewId })
  assert.equal(writes[0].match, '"v1"')
  assert.equal(writes[0].method, 'POST')
  assert.match(ui.text(), /已受理/)
  assert.equal(ui.find('confirm'), undefined)
})

test('零筆、逾五分鐘與離開頁面後都無法執行', async t => {
  const empty = await mount(t, { count: 0 })
  await empty.preview()
  assert.equal(empty.find('確認執行清理'), undefined)
  const ui = await mount(t)
  await ui.preview()
  await ui.fill('confirm', true)
  const now = Date.now()
  const clock = t.mock.method(Date, 'now', () => now + 300001)
  await ui.click('確認執行清理')
  clock.mock.restore()
  assert.match(ui.text(), /已過期/)
  await ui.preview()
  await ui.fill('confirm', true)
  const execute = ui.find('確認執行清理').onClick
  ui.controller.abort()
  execute()
  await settle()
  assert.equal(ui.calls.length, 3)
  assert.ok(!ui.text().includes(ticket))
})

for (const fail of [403, 412]) test('執行遭拒後封鎖舊操作並清除資料 ' + fail, async t => {
  const ui = await mount(t, { fail })
  await ui.preview()
  await ui.fill('confirm', true)
  const execute = ui.find('確認執行清理').onClick
  await ui.click('確認執行清理')
  execute()
  assert.equal(ui.calls.length, 3)
  assert.match(ui.text(), fail === 403 ? /權限/ : /過期/)
  assert.ok(!ui.text().includes(ticket))
  assert.equal(ui.find('days'), undefined)
})

test('撤權後不送出，切區後丟棄晚到的預覽', async t => {
  const ui = await mount(t)
  await ui.preview()
  await ui.fill('confirm', true)
  ui.ctx.workspace.roles = []
  await ui.click('確認執行清理')
  assert.equal(ui.calls.length, 2)
  assert.match(ui.text(), /權限/)
  const late = await mount(t)
  await late.fill('before', localTime)
  const response = Promise.withResolvers()
  late.ctx.request = () => response.promise
  late.find('預覽清理').onClick()
  late.controller.abort()
  response.resolve({ data: { previewId, count: 1 } })
  await settle()
  assert.equal(late.find('confirm'), undefined)
  assert.ok(!late.text().includes(ticket))
})
