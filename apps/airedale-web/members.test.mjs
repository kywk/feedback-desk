import test from 'node:test'
import assert from 'node:assert/strict'
import { registerHooks } from 'node:module'
import { setImmediate as settle } from 'node:timers/promises'
import { createRenderer, h } from 'vue'
import { locale } from './src/locale.ts'
import { ApiError, request } from './src/unified/api.ts'

const css = registerHooks({
  load(url, ctx, next) {
    return url.endsWith('/members.css') ? { format: 'module', source: '', shortCircuit: true } : next(url, ctx)
  },
})
const { Members } = await import('./src/unified/members.ts')
css.deregister()

const id = () => crypto.randomUUID()
const userId = id(), organizationId = id(), workspaceId = id()
const human = { userId, displayName: '測試員', kind: 'human', role: 'member', state: 'active' }
const member = { userId, displayName: human.displayName, roles: ['viewer'] }
const service = { userId: id(), displayName: '自動化', state: 'disabled' }
const result = data => ({ data, etag: '"v3"' })
const page = (...items) => result({ items, nextCursor: null })

async function mount(t, route, handler, overrides = {}) {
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
  const send = area => async (url, options) => {
    calls.push({ area, url, ...options })
    return handler(url, options)
  }
  const ctx = {
    memberships: new Map(),
    reload() {
      host.render(null, root)
      host.render(h(Members, { ctx }), root)
    },
    page: route, principal: { organizationId, workspaceId, userId: id(), kind: 'human', platformAdmin: true },
    workspace: { name: '合成區', organizationId, workspaceId, roles: ['workspace_admin'], state: 'active' },
    organization: { name: '合成組織', organizationId, state: 'active' }, orgAdmin: route === 'system', workspaceAdmin: route === 'settings',
    signal: controller.signal, orgRequest: send('org'), request: send('workspace'), ...overrides,
  }
  host.render(h(Members, { ctx }), root)
  t.after(() => host.render(null, root))
  await settle()
  const walk = el => [el, ...el.children.flatMap(walk)]
  const find = label => walk(root).find(el => el.tag === 'button' && el.text === label)
  const inputs = () => walk(root).filter(el => el.tag === 'input')
  return {
    calls, controller, find, inputs, text: () => walk(root).map(el => el.text).join(''),
    async click(label) {
      const el = find(label)
      assert.ok(el && !el.props.disabled, label)
      el.props.onClick()
      await settle()
    },
    async submit(fields) {
      const original = globalThis.FormData
      let reset = false
      try {
        globalThis.FormData = class extends Map { constructor() { super(Object.entries(fields)) } }
        const form = { reset() { reset = true } }
        walk(root).find(el => el.tag === 'form').props.onSubmit({ preventDefault() {}, currentTarget: form })
      } finally { globalThis.FormData = original }
      await settle()
      return reset
    },
  }
}

test('平台或另一層管理權不能開啟名單', async t => {
  for (const principal of [{ kind: 'service', organizationId, workspaceId }, { kind: 'human', organizationId, workspaceId: id() }]) {
    const ui = await mount(t, 'settings', () => page(member), { principal })
    assert.equal(ui.calls.length, 0)
  }
  for (const route of ['settings', 'system']) {
    const ui = await mount(t, route, () => page(human), { orgAdmin: route !== 'system', workspaceAdmin: route !== 'settings' })
    assert.equal(ui.calls.length, 0)
    assert.match(ui.text(), /沒有成員管理權限/)
  }
})

test('工作區逐頁讀取、確認多角色寫入，過期後清除舊資料且不重送', async t => {
  let reloads = 0
  const ui = await mount(t, 'settings', (url, opts) => {
    if (opts.method) throw new ApiError(412)
    if (url === '/members') return result({ items: [], nextCursor: 'a+b' })
    return url.includes('?') ? page(member) : result(member)
  }, { reload() { reloads++ } })
  assert.equal(ui.calls[1].url, '/members?cursor=a%2Bb')
  await ui.click('管理 測試員')
  assert.ok(ui.find('更新角色').props.disabled)
  ui.inputs()[1].props.onChange({ target: { checked: true } })
  await settle()
  await ui.click('更新角色')
  assert.match(ui.text(), /合成區.*測試員.*新增角色開發者撤銷角色無.*撤銷.*API 權杖.*交接/)
  assert.equal(ui.calls.length, 3)
  await ui.click('確認更新角色')
  const write = ui.calls.at(-1)
  assert.deepEqual(write.body, { roles: ['viewer', 'developer'] })
  assert.equal(write.match, '"v3"')
  assert.equal(write.method, 'PUT')
  assert.ok(ui.calls.every(c => c.area === 'workspace'))
  assert.doesNotMatch(ui.text(), /測試員/)
  await ui.click('重新讀取')
  assert.equal(reloads, 1)
  assert.equal(ui.calls.length, 4)
})

test('查詢可加入資格並加入組織，停用須揭露跨工作區影響', async t => {
  const ui = await mount(t, 'system', (url, opts) => {
    if (url === '/members') return page(human)
    if (opts.method) return result({ ...human, ...opts.body })
    return result(ui.calls.length === 2 ? { userId, displayName: human.displayName, state: 'eligible' } : human)
  })
  ui.inputs()[0].props.onInput({ target: { value: userId } })
  await settle()
  await ui.click('查詢資格')
  assert.equal(ui.find('撤銷成員資格'), undefined)
  await ui.click('加入成員')
  await ui.click('確認加入成員')
  assert.deepEqual(ui.calls[2].body, { role: 'member', state: 'active' })
  await ui.click('管理 測試員')
  await ui.click('停用')
  assert.match(ui.text(), /所有工作區資格/)
  await ui.click('確認停用')
  assert.deepEqual(ui.calls.at(-2).body, { role: 'member', state: 'disabled' })
  assert.ok(ui.calls.every(c => c.area === 'org'))
})

test('服務帳號只從專用端點建立與啟用，沒有組織角色編輯', async t => {
  const ui = await mount(t, 'system', (url, opts) => {
    if (opts.method === 'POST') return result({ ...service, ...opts.body, userId: id(), state: 'active' })
    if (opts.method === 'PUT') return result({ ...service, ...opts.body })
    if (url === '/members') return page({ ...service, kind: 'service', role: 'member' })
    return url === '/service-accounts' ? page(service) : result(service)
  })
  await ui.click('前往服務帳號')
  await ui.click('管理 自動化')
  assert.doesNotMatch(ui.text(), /組織角色/)
  await ui.click('重新啟用')
  await ui.click('確認重新啟用')
  assert.deepEqual(ui.calls.at(-2).body, { state: 'active' })
  assert.equal(ui.calls.at(-2).url, '/service-accounts/' + service.userId)
  await ui.click('新增服務帳號')
  await ui.submit({ displayName: '合成服務' })
  assert.equal(ui.calls.at(-2).method, 'POST')
  assert.deepEqual(ui.calls.at(-2).body, { displayName: '合成服務' })
  assert.equal(ui.calls.at(-1).url, '/service-accounts')
  assert.match(ui.text(), /已建立 合成服務/)
})

test('本機密碼只送建立請求，提交清除欄位且不顯示回傳錯誤內容', async t => {
  const fields = { displayName: human.displayName, login: 'synthetic', password: id() }
  const ui = await mount(t, 'system', url => {
    if (url === '/users') throw Error(fields.password)
    return page()
  })
  await ui.click('新增本機使用者')
  assert.equal(ui.inputs().at(-1).props.type, 'password')
  assert.equal(await ui.submit({ ...fields, password: 'short' }), false)
  assert.equal(ui.calls.length, 1)
  assert.ok(await ui.submit(fields))
  assert.deepEqual(ui.calls.at(-1).body, fields)
  assert.equal(ui.calls.at(-1).url, '/users')
  assert.ok(!ui.text().includes(fields.password))
})

test('撤銷自身工作區資格後重新驗權，不再查詢舊名單', async t => {
  let reloaded = false
  const ui = await mount(t, 'settings', (url, opts) => opts.method
    ? result({ resourceId: userId, state: 'recorded', operationId: id() })
    : url === '/members' ? page(member) : result(member),
  { principal: { organizationId, workspaceId, userId, kind: 'human' }, reload() { reloaded = true } })
  await ui.click('管理 測試員')
  await ui.click('撤銷成員資格')
  await ui.click('確認撤銷成員資格')
  assert.equal(ui.calls.at(-1).method, 'DELETE')
  assert.equal(ui.calls.at(-1).match, '"v3"')
  assert.ok(reloaded)
  assert.doesNotMatch(ui.text(), /測試員/)
})

test('失權、目標不符、缺少版本或切頁均封鎖舊寫入', async t => {
  for (const reply of [() => { throw new ApiError(403) }, () => result({ ...member, userId: id() }),
    () => ({ data: member, etag: '' })]) {
    const ui = await mount(t, 'settings', url => url === '/members' ? page(member) : reply())
    await ui.click('管理 測試員')
    assert.doesNotMatch(ui.text(), /測試員|更新角色/)
    assert.equal(ui.calls.length, 2)
  }
  const ui = await mount(t, 'settings', url => url === '/members' ? page(member) : result(member))
  await ui.click('管理 測試員')
  await ui.click('撤銷成員資格')
  const old = ui.find('確認撤銷成員資格')
  ui.controller.abort()
  old.props.onClick()
  await settle()
  assert.equal(ui.calls.length, 2)
  assert.doesNotMatch(ui.text(), /測試員/)
})

test('成員名稱篩選不擴大讀取，重複確認只送一次，最後一位管理員衝突須重讀', async t => {
  const ui = await mount(t, 'system', (url, opts) => {
    if (opts.method) throw new ApiError(409)
    return url === '/members' ? page(human, { ...human, displayName: '另一位', userId: id() }) : result(human)
  })
  ui.inputs()[1].props.onInput({ target: { value: '測試員' } })
  await settle()
  assert.doesNotMatch(ui.text(), /另一位/)
  assert.equal(ui.calls.length, 1)
  await ui.click('管理 測試員')
  await ui.click('撤銷成員資格')
  const confirm = ui.find('確認撤銷成員資格').props.onClick
  confirm()
  confirm()
  await settle()
  assert.equal(ui.calls.length, 3)
  assert.equal(ui.calls.at(-1).method, 'DELETE')
  assert.match(ui.text(), /至少一位/)
  assert.doesNotMatch(ui.text(), /測試員/)
})

test('工作區候選用單筆版本加入，切換語言保留預覽', async t => {
  t.after(() => { locale.value = 'zh-TW' })
  let added = false
  const ui = await mount(t, 'settings', (url, opts) => {
    if (url === '/members') return added ? page(member) : page()
    if (opts.method === 'PUT') { added = true; return result(member) }
    return { data: { userId, displayName: human.displayName, state: 'eligible' }, etag: '"candidate"' }
  })
  ui.inputs()[0].props.onInput({ target: { value: userId } })
  await settle()
  await ui.click('查詢資格')
  assert.ok(ui.find('加入成員').props.disabled)
  ui.inputs()[3].props.onChange({ target: { checked: true } })
  await settle()
  await ui.click('加入成員')
  locale.value = 'en'
  await settle()
  assert.match(ui.text(), /Workspace .*Can be added.*Roles addedViewerRoles revokedNone.*API tokens.*handoff/)
  await ui.click('Confirm: Add member')
  const write = ui.calls[2]
  assert.equal(write.match, '"candidate"')
  assert.deepEqual(write.body, { roles: ['viewer'] })
  assert.match(ui.text(), /Member updated/)
})

test('組織移除結果不明時只查原範圍，失權清空並停止', async t => {
  const ui = await mount(t, 'system', (url, opts) => {
    if (opts.method === 'DELETE') throw Error()
    if (opts.method === 'POST') throw new ApiError(403)
    return url === '/members' ? page(human) : result(human)
  })
  await ui.click('管理 測試員')
  await ui.click('撤銷成員資格')
  await ui.click('確認撤銷成員資格')
  assert.deepEqual(ui.calls.map(c => c.method || 'GET'), ['GET', 'GET', 'DELETE', 'GET', 'POST'])
  assert.ok(ui.calls.every(c => c.area === 'org'))
  assert.deepEqual(ui.calls.at(-1).body, {
    operation: 'removeOrganizationMember', target: userId, idempotencyKey: ui.calls[2].key,
  })
  assert.match(ui.text(), /無權存取/)
  assert.doesNotMatch(ui.text(), /測試員|查核收據|確認撤銷/)
})

test('組織撤員只揭露已辨識的阻擋區，切換語言後仍提示接任者', async t => {
  t.after(() => { locale.value = 'zh-TW' })
  const blocker = id()
  const message = 'Last human workspace administrator: ' + blocker
  const valid = { code: 'conflict', message }
  let reply
  t.mock.method(globalThis, 'fetch', async () => new Response(reply, { status: 409 }))
  for (const [route, problem] of [
    ['system', valid],
    ['system', { ...valid, code: 'other' }],
    ['system', { ...valid, message: message + '\nprivate' }],
    ['system', { ...valid, message: 'private' }],
    ['system', { ...valid, message: 'Last human workspace administrator: invalid' }],
    ['system', null],
    ['settings', valid],
  ]) {
    reply = problem ? JSON.stringify(problem) : 'private'
    const row = route === 'system' ? human : member
    const ui = await mount(t, route, (url, opts) => {
      if (opts.method) return request(opts.signal, url, opts)
      return url === '/members' ? page(row) : result(row)
    })
    await ui.click('管理 測試員')
    await ui.click('撤銷成員資格')
    await ui.click('確認撤銷成員資格')
    const recognized = route === 'system' && problem === valid
    assert.equal(ui.text().includes(blocker), recognized)
    assert.doesNotMatch(ui.text(), /Last human|private|invalid|測試員/)
    assert.match(ui.text(), recognized ? /最後一位.*指定接任者/ : /冪等鍵/)
    locale.value = 'en'
    await settle()
    assert.equal(ui.text().includes(blocker), recognized)
    assert.match(ui.text(), recognized ? /last active human administrator.*Assign a successor/ : /idempotency key/)
    locale.value = 'zh-TW'
    ui.controller.abort()
  }
})

test('矩陣依欄序整頁驗證，換視窗重設游標，僅可管理格交給 W5 重讀', async t => {
  const spaces = Array.from({ length: 5 }, (_, i) => ({
    workspaceId: id(), organizationId, state: 'active', name: '區' + i, slug: 's' + i,
  }))
  let target, broken = false
  const ui = await mount(t, 'system', url => {
    if (url === '/workspaces') return page(...spaces)
    if (!url.startsWith('/access-matrix?')) return page()
    const params = new URLSearchParams(url.split('?')[1])
    const workspaceIds = params.get('workspaceIds').split(',')
    const cells = workspaceIds.map((workspaceId, i) => ({ workspaceId, canManage: i === 0, state: 'none' }))
    return result({ organizationId, workspaceIds, nextCursor: params.has('cursor') ? undefined : 'a+b',
      items: [{ member: human, groupIds: [], cells: broken ? cells.reverse() : cells }] })
  }, { editInWorkspace: (...args) => { target = args } })
  await ui.click('權限矩陣')
  assert.match(ui.text(), /無授權唯讀/)
  assert.ok(!ui.find('切換至 區1 管理 測試員'))
  await ui.click('下一頁')
  assert.match(ui.calls.at(-1).url, /cursor=a%2Bb/)
  await ui.click('下一組工作區')
  assert.ok(ui.calls.at(-1).url.endsWith(spaces[4].workspaceId))
  await ui.click('切換至 區4 管理 測試員')
  assert.deepEqual(target, [spaces[4].workspaceId, userId])
  broken = true
  await ui.click('上一組工作區')
  assert.doesNotMatch(ui.text(), /測試員/)
  assert.match(ui.text(), /無法取得完整資料/)
  const dest = await mount(t, 'settings', () => result(member), { memberTarget: userId })
  assert.equal(dest.calls[0].url, '/members/' + userId)
  assert.ok(dest.find('更新角色').props.disabled)
})

test('群組不送無差異更新，刪除失聯後以原鍵查核，不重送也不改角色', async t => {
  const groupId = id(), path = '/groups/' + groupId
  const group = { groupId, name: '合成群組', userIds: [userId] }
  const groupReceipts = new Map()
  let deleted = false, match = false
  const ui = await mount(t, 'system', (url, opts) => {
    if (url === '/members') return page(human)
    if (opts.method === 'DELETE') { deleted = true; throw new TypeError() }
    if (url === path) {
      if (deleted) throw new ApiError(404)
      return result(group)
    }
    if (url === '/group-receipt-lookup') return result({ operation: 'deleteOrganizationGroup',
      target: match ? groupId : id(), receiptId: id(), status: 'committed' })
    return deleted ? page() : page({ ...group, memberCount: 1 })
  }, { groupReceipts })
  await ui.click('群組')
  await ui.click('管理 合成群組')
  assert.ok(ui.find('預覽變更').props.disabled)
  await ui.click('刪除群組')
  assert.match(ui.text(), /移出名冊測試員/)
  await ui.click('確認刪除群組')
  const [write, read, lookup] = ui.calls.slice(-3)
  assert.equal(write.match, '"v3"')
  assert.equal(write.body, undefined)
  assert.equal(read.url, path)
  assert.deepEqual(lookup.body, { operation: 'deleteOrganizationGroup', target: groupId, idempotencyKey: write.key })
  assert.match(ui.text(), /待對帳/)
  match = true
  await ui.click('查核收據')
  assert.equal(groupReceipts.size, 0)
  assert.equal(ui.calls.filter(c => c.method && c.url !== '/group-receipt-lookup').length, 1)
})
