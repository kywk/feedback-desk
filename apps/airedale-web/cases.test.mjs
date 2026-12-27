import assert from 'node:assert/strict'
import test from 'node:test'
import { setImmediate as settle } from 'node:timers/promises'
import { createRenderer, h } from 'vue'
import { ApiError } from './src/unified/api.ts'
import { Cases, CaseLinks } from './src/unified/cases.ts'

const uuid = () => crypto.randomUUID()
const ticketId = uuid(), peer = uuid(), caseId = uuid(), other = uuid()
const ticket = {
  ticketId, displayKey: '合成甲', summary: '登入失敗', inputRevision: 'r1',
  control: 'active', sourceState: 'open', progress: 'repair',
}
const second = { ...ticket, ticketId: peer, displayKey: '合成乙', summary: '登入逾時', original: { description: '受限原文' } }
const group = { caseId, ticketIds: [ticketId, peer] }
const path = '/tickets/' + ticketId
const resolution = {
  ticketId, inputRevision: 'r1', cases: [group],
  deliveries: [{ planId: uuid(), repositoryId: uuid(), branch: '修復分支', headCommit: 'abc', state: 'open' }],
  checks: [{ proofId: '本單驗收證明' }],
}

async function mount(t, component, handle, options = {}) {
  const make = (tag, text = '') => ({ tag, text, children: [], props: {} })
  const root = make('root')
  const renderer = createRenderer({
    createElement: tag => make(tag), createText: text => make('#text', text), createComment: () => make('#comment'),
    setText(el, text) { el.text = text }, setElementText(el, text) { el.text = text; el.children = [] },
    patchProp(el, k, _, value) { el.props[k] = value },
    insert(el, parent, before) {
      el.parent = parent
      parent.children.splice(before ? parent.children.indexOf(before) : parent.children.length, 0, el)
    },
    remove(el) { const list = el.parent.children; list.splice(list.indexOf(el), 1) },
    parentNode: el => el.parent,
    nextSibling(el) { const list = el.parent.children; return list[list.indexOf(el) + 1] },
  })
  const all = el => [el, ...el.children.flatMap(all)]
  const calls = [], events = []
  const controller = new AbortController()
  const ctx = {
    page: component === Cases ? 'cases' : 'tickets', signal: controller.signal,
    workspace: { roles: options.roles ?? ['developer'], workspaceId: uuid() }, principal: { userId: uuid() },
    go: (...args) => events.push(args),
    async request(url, opts) {
      calls.push({ url, ...opts })
      const data = await handle(url, opts)
      return { data, etag: '"resolution-3"' }
    },
  }
  const app = renderer.createApp({ render: () => h(component, component === Cases ? { ctx } : {
    ctx, ticket: options.ticket ?? ticket, onChanged: () => events.push('changed'), onDenied: () => events.push('denied'),
  }) })
  app.mount(root)
  t.after(() => app.unmount())
  await settle()
  const find = label => all(root).find(n => n.tag === 'button' && n.text.startsWith(label))
  return {
    calls, events, find, controller,
    text: () => all(root).map(n => n.text).join(' '),
    async click(label) {
      const el = find(label)
      assert.ok(el, label)
      assert.ok(!el.props.disabled)
      el.props.onClick()
      await settle()
    },
    async type(value, tag = 'input') {
      all(root).find(n => n.tag === tag).props.onInput({ target: { value } })
      await settle()
    },
  }
}

test('逐單讀取，原文不外顯，撤權清除已讀內容與關聯', async t => {
  const ui = await mount(t, Cases, url => {
    if (url.startsWith('/cases?')) return { items: [group] }
    if (url === '/tickets/' + peer) return second
    throw new ApiError(403)
  })
  assert.equal(ui.calls.length, 1)
  await ui.click('核對原單 ' + peer)
  assert.doesNotMatch(ui.text(), /受限原文/)
  await ui.click('開啟 合成乙')
  assert.deepEqual(ui.events, [['tickets', undefined, peer]])
  await ui.click('核對原單 ' + ticketId)
  assert.match(ui.text(), /已清除/)
  for (const value of [caseId, peer, '合成乙']) assert.ok(!ui.text().includes(value))
})

test('跨頁人工選單，禁止重複、停止單與空白依據，送出一次後重讀', async t => {
  const ui = await mount(t, Cases, url => {
    if (url === '/cases') return { resourceId: caseId, receiptId: uuid(), operationId: uuid() }
    if (url.startsWith('/cases?')) return { items: [] }
    if (url.includes('cursor=a%2Bb')) return { items: [ticket, second] }
    return { items: [ticket, { ...second, control: 'paused' }], nextCursor: 'a+b' }
  })
  await ui.click('建立問題案例')
  assert.ok(!ui.find('加入 合成乙'))
  await ui.click('加入 合成甲')
  await ui.click('下一頁原單')
  assert.ok(!ui.find('加入 合成甲'))
  await ui.click('加入 合成乙')
  assert.ok(ui.find('確認同一根因').props.disabled)
  await ui.type(' 合成根因 ', 'textarea')
  const send = ui.find('確認同一根因').props.onClick
  send()
  send()
  await settle()
  const writes = ui.calls.filter(c => c.method === 'POST')
  assert.equal(writes.length, 1)
  assert.equal(writes[0].url, '/cases')
  assert.ok(writes[0].key)
  assert.deepEqual(writes[0].body, { ticketIds: [ticketId, peer], reason: '合成根因' })
  assert.match(ui.text(), /已受理/)
  assert.match(ui.calls.at(-1).url, /^\/cases\?/)
})

for (const action of ['create', 'confirm', 'release']) {
  test('僅以本單 resolution 版本操作 ' + action, async t => {
    const ui = await mount(t, CaseLinks, url => {
      if (url === path + '/resolution') return resolution
      if (url === '/tickets/' + peer) return second
      if (url.startsWith('/cases?')) return { items: [group, { caseId: other, ticketIds: [peer] }] }
      return { resourceId: ticketId, operationId: uuid(), state: 'recorded' }
    })
    assert.match(ui.text(), /修復分支/)
    assert.doesNotMatch(ui.text(), /本單驗收證明/)
    if (action === 'confirm') {
      await ui.click('選擇既有案例')
      assert.ok(ui.find('確認同一根因').props.disabled)
      await ui.click('核對原單 ' + peer)
    }
    if (action === 'create') await ui.type(' 合成標題 ')
    await ui.click({ create: '確認以本單建立', confirm: '確認同一根因', release: '確認解除' }[action])
    const write = ui.calls.at(-1)
    assert.equal(write.url, path + '/case-links')
    assert.equal(write.match, '"resolution-3"')
    assert.equal(write.expected, 202)
    assert.ok(write.key)
    assert.deepEqual(write.body, action === 'create' ? { action, title: '合成標題' }
      : { action, caseId: action === 'confirm' ? other : caseId })
    assert.deepEqual(ui.events, ['changed'])
    assert.doesNotMatch(ui.text(), /修復分支/)
  })
}

for (const code of [401, 403, 404, 409, 412, 428]) {
  test('關聯失敗清除交付並封鎖舊寫入 ' + code, async t => {
    const ui = await mount(t, CaseLinks, url => {
      if (url.endsWith('/resolution')) return resolution
      throw new ApiError(code)
    })
    const release = ui.find('確認解除').props.onClick
    await ui.click('確認解除')
    release()
    assert.equal(ui.calls.length, 2)
    assert.doesNotMatch(ui.text(), /修復分支|確認解除/)
    assert.deepEqual(ui.events, code <= 404 ? ['denied'] : [])
  })
}

test('無開發權不讀取，結案僅可查閱，輸入過期不顯示交付', async t => {
  const viewer = await mount(t, Cases, () => ({}), { roles: ['viewer'] })
  assert.equal(viewer.calls.length, 0)
  const closed = await mount(t, CaseLinks, () => resolution, { ticket: { ...ticket, sourceState: 'closed' } })
  assert.doesNotMatch(closed.text(), /確認解除|選擇既有|確認以本單/)
  const stale = await mount(t, CaseLinks, () => ({ ...resolution, inputRevision: 'r0' }))
  assert.doesNotMatch(stale.text(), /修復分支/)
  assert.match(stale.text(), /重新讀取/)
})

test('切換工作區時丟棄延遲回應', async t => {
  const pending = Promise.withResolvers()
  const ui = await mount(t, CaseLinks, () => pending.promise)
  ui.controller.abort()
  pending.resolve(resolution)
  await settle()
  assert.doesNotMatch(ui.text(), /修復分支|確認解除/)
  assert.deepEqual(ui.events, [])
})
