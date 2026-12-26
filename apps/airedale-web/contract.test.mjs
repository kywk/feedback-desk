import test from 'node:test'
import assert from 'node:assert/strict'
import { login, readTicket, submission } from './src/api.ts'

import { choices, workflow } from './src/workflow.ts'
import { collection, detail } from './src/tickets.ts'
import { h } from 'vue'
import { renderToString } from 'vue/server-renderer'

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
    const [status, data, tag = '"v1"'] = replies.shift()
    const key = headers.get('Idempotency-Key')
    if (method !== 'GET') assert.ok(key)
    calls.push({ url, method, key, body: body instanceof Blob ? body : body && JSON.parse(body),
      upload: headers.get('Upload-Token'), type: headers.get('Content-Type'),
      bearer: headers.get('Authorization'), version: headers.get('If-Match') })
    return Response.json(data, { status, headers: { ETag: tag } })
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

const page = (...items) => [200, { items, nextCursor: null }]
const commentId = crypto.randomUUID()
const draftId = crypto.randomUUID()
const attachmentId = crypto.randomUUID()
const message = { commentId, authorKind: 'reporter', authorName: '合成報案人', authorRef: 'anonymous:test',
  visibility: 'public', body: '<補件>', attachmentIds: [] }
const attachment = { attachmentId, visibility: 'public', name: 'sample.png', mediaType: 'image/png' }

test('限單只讀公開對話與附件，非本人不顯示操作，收回後重新下載遭拒', async t => {
  const { thread } = await import('./src/thread.ts')
  const calls = mock(t, [
    [200, row], page(message, { ...message, visibility: 'internal', body: '私密' },
      { ...message, authorKind: 'system', body: '狀態紀錄' }),
    page({ ...attachment, draftId, visibility: 'internal', name: '私密' }), page(attachment),
    [200, {}], [200, {}], [404, {}],
  ])
  const ticket = await readTicket(project, ticketId, 'one-case')
  const noop = () => {}
  const ui = await thread(ticket, false, 'someone-else', noop, noop, noop, [])
  for (const view of ['詳情', '面板', '單頁']) {
    const html = await renderToString(h('div', ui.render(view)))
    assert.match(html, /合成報案人.*&lt;補件&gt;/s)
    assert.doesNotMatch(html, /狀態紀錄|內部草稿|私密|編輯|收回/)
  }
  const album = await ticket.files(false)
  await assert.rejects(album.download({ ...attachment }), { status: 403 })
  await album.download(album.items[0])
  await ticket.withdraw(commentId)
  await assert.rejects(album.download(album.items[0]), { status: 404 })
  assert.ok(calls.every(c => c.url.startsWith(root + '/tickets/' + ticketId) &&
    !c.url.includes('drafts') && c.bearer === 'Bearer one-case'))
  assert.equal(calls.at(-1).url, root + '/tickets/' + ticketId + '/attachments/' + attachmentId)
  assert.equal(calls.at(-2).method, 'DELETE')
  assert.equal(calls.at(-2).body, undefined)
})

test('留言及草稿異動帶原單版本，衝突不重送', async t => {
  const input = { body: '測試', attachmentIds: [attachmentId] }
  const calls = mock(t, [[200, row], page(), page({ draftId }), [202, {}], [200, {}],
    [200, {}], [200, {}], [200, {}], [412, {}]])
  const ticket = await readTicket(project, ticketId, 'team')
  assert.deepEqual((await ticket.conversation(true)).drafts, [{ draftId }])
  await ticket.post({ ...input, visibility: 'internal' })
  await ticket.edit(commentId, '更正')
  await ticket.save(input)
  await ticket.save(input, draftId)
  await ticket.act(draftId, 'publish')
  await assert.rejects(ticket.act(draftId, 'discard'), { status: 412 })
  const writes = calls.slice(3)
  assert.ok(writes.every(c => c.version === '"v1"'))
  assert.deepEqual(writes.map(c => [c.method, c.url.split(ticketId)[1], c.body]), [
    ['POST', '/messages', { ...input, visibility: 'internal' }],
    ['PATCH', '/messages/' + commentId, { body: '更正' }],
    ['POST', '/drafts', input], ['PUT', '/drafts/' + draftId, input],
    ['POST', '/drafts/' + draftId + '/actions', { action: 'publish' }],
    ['POST', '/drafts/' + draftId + '/actions', { action: 'discard' }],
  ])
})

test('公開報案先以單次授權傳檔，完成後僅帶附件 ID，重試不重傳檔案', async t => {
  const file = new File(['abc'], 'sample.txt', { type: 'text/plain' })
  const calls = mock(t, [
    [200, { accessToken: 'grant' }], [200, { attachmentId, uploadToken: 'upload' }],
    [200, { attachmentId }, '"v2"'], [200, { attachmentId, state: 'available' }],
    [503, {}], [200, { ticketId }],
  ])
  const send = submission(project, report, undefined, [file])
  await assert.rejects(send(), { status: 503 })
  await send()
  const digest = 'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad'
  assert.deepEqual(calls[1].body, { digest, name: file.name, size: 3, mediaType: file.type })
  assert.equal(calls[2].body, file)
  assert.equal(calls[2].type, 'application/octet-stream')
  assert.deepEqual(calls.map(c => c.upload), [null, null, 'upload', null, null, null])
  assert.ok(calls.slice(1).every(c => c.bearer === 'Bearer grant'))
  assert.deepEqual(calls.slice(2, 4).map(c => c.version), ['"v1"', '"v2"'])
  assert.deepEqual(calls[3].body, { digest })
  assert.deepEqual(calls[4].body, { ...report, attachmentIds: [attachmentId] })
  assert.equal(calls[4].key, calls[5].key)
})

test('限單補件拒絕認領隔離檔案', async t => {
  const calls = mock(t, [[200, row], [200, { attachmentId, uploadToken: 'once' }],
    [200, { attachmentId }], [200, { attachmentId, state: 'quarantined' }]])
  const ticket = await readTicket(project, ticketId, 'single')
  await assert.rejects(ticket.upload([new File(['test'], 'sample')]), { status: 422 })
  assert.ok(calls.every(c => c.bearer === 'Bearer single'))
  assert.equal(calls.length, 4)
})

test('團隊相簿與草稿共用面板，公開留言重試沿用操作鍵', async t => {
  const { thread } = await import('./src/thread.ts')
  const calls = mock(t, [
    [200, row], page({ ...message, authorKind: 'team', authorName: '合成客服' }),
    page({ draftId, body: '待審', attachmentIds: [attachmentId] }),
    page({ ...attachment, visibility: 'internal', draftId }), [503, {}], [202, {}],
  ])
  const ticket = await readTicket(project, ticketId, 'team')
  const noop = () => {}
  const ui = await thread(ticket, true, 'staff', noop, noop, noop, [])
  const render = () => renderToString(h('div', [ui.albumButton(), ui.render('面板')]))
  const html = await render()
  for (const text of ['合成客服', '收回', '待審', '公開發布', '捨棄', '新附件', 'sample.png'])
    assert.ok(html.includes(text))
  ui.albumPage.value = true
  const photos = await render()
  assert.match(photos, /返回對話.*sample.png/s)
  assert.doesNotMatch(photos, /待審|公開發布/)
  const input = { visibility: 'public', body: '公開回覆', attachmentIds: [] }
  await assert.rejects(ticket.post(input), { status: 503 })
  await ticket.post(input)
  assert.equal(calls.at(-1).key, calls.at(-2).key)
})

const waiting = { ...row, reporterRef: 'self', version: '7', displayKey: 'T-8', status: 'waiting', control: 'active' }
const editor = ticket => choices(ticket, ['developer'], false)

test('清單、看板、詳情、單頁與面板共用操作，已完成、唯讀及限單隔離', async () => {
  const ui = workflow(() => {}, editor)
  const controls = await renderToString(ui.controls(waiting))
  for (const board of [true, false])
    assert.ok((await renderToString(collection([waiting], board, () => {}, ui.controls))).includes(controls))
  for (const view of ['詳情', '單頁', '面板'])
    assert.ok((await renderToString(detail(waiting, view, null, null, null, null, null, ui.controls(waiting)))).includes(controls))
  assert.deepEqual(editor(waiting), ['claim', 'assign', 'handoff', 'takeover', 'request_confirmation', 'handoffs', 'acceptances'])
  assert.deepEqual(editor({ ...waiting, assigneeId: project, control: 'manual_takeover' }),
    ['assign', 'handoff', 'release', 'request_confirmation', 'handoffs', 'acceptances'])
  assert.deepEqual(choices(waiting, ['viewer'], false), ['handoffs', 'acceptances'])
  assert.deepEqual(choices(waiting, ['workspace_admin'], true), ['resolved', 'unresolved', 'help', 'acceptances'])
  for (const status of ['closed', 'resolved']) {
    assert.deepEqual(editor({ ...waiting, status }), ['handoffs', 'acceptances'])
    assert.deepEqual(choices({ ...waiting, status }, ['reporter'], false), ['acceptances'])
  }
})

test('成員分頁排除失效與純報案人，交接註記與公開確認分流，重試沿用強版本和操作鍵', async t => {
  const member = { memberId: crypto.randomUUID(), roles: ['developer'], state: 'active' }
  const calls = mock(t, [
    [200, waiting, '"v7"'], [200, { items: [{ ...member, state: 'disabled' }], nextCursor: '2' }],
    page(member, { ...member, roles: ['reporter'] }), [503, {}], [200, {}],
    page({ body: '內部交接' }), [200, {}],
  ])
  const current = await readTicket(project, ticketId, 'team')
  assert.deepEqual(await current.members(), [member])
  const input = { action: 'handoff', assigneeId: member.memberId, body: '內部交接' }
  await assert.rejects(current.perform(input), { status: 503 })
  await current.perform(input)
  assert.equal(calls[3].key, calls[4].key)
  assert.equal(calls[4].version, '"v7"')
  assert.deepEqual(calls[4].body, input)
  assert.deepEqual(await current.handoffs(), [{ body: input.body }])
  await current.perform({ action: 'request_confirmation', body: '請驗收' })
  assert.deepEqual(calls.slice(3).map(c => c.url.split('/').pop()), ['actions', 'actions', 'handoffs', 'actions'])
  assert.deepEqual(calls.at(-1).body, { action: 'request_confirmation', body: '請驗收' })
})

test('限單通過直接受理，退回與協助只寫原單，拒絕失權與過期版本', async t => {
  const calls = mock(t, [[200, waiting], [202, {}], page({ outcome: 'resolved' }), [202, {}], [202, {}],
    [403, {}], [412, {}], [200, waiting, '']])
  const current = await readTicket(project, ticketId, 'single')
  let task
  let accepted
  const ui = workflow(fn => { task = fn() }, ticket => choices(ticket, [], true), async () => current,
    async (_, result) => { accepted = result })
  ui.controls(waiting).children[0].props.onClick()
  await task
  assert.equal(ui.dialog(''), undefined)
  assert.equal(accepted, true)
  assert.deepEqual(calls[1].body, { outcome: 'resolved' })
  assert.deepEqual(await current.acceptances(), [{ outcome: 'resolved' }])
  for (const outcome of ['unresolved', 'help']) await current.perform({ outcome, comment: '補充' })
  for (const status of [403, 412]) await assert.rejects(current.perform({ outcome: 'help' }), { status })
  assert.ok(calls.slice(1).every(c => c.url === root + '/tickets/' + ticketId + '/acceptance' && c.bearer === 'Bearer single'))
  const stale = await readTicket(project, ticketId, 'single')
  await assert.rejects(stale.perform({ outcome: 'resolved' }), { status: 428 })
  assert.equal(calls.length, 8)
})

test('確認視窗送出編輯後的公開留言，失權後不顯示晚到的交接紀錄', async t => {
  const calls = mock(t, [[200, waiting], [200, {}]])
  const current = await readTicket(project, ticketId, 'team')
  let task
  const ui = workflow(fn => { task = fn() }, editor, async () => current, async () => {})
  const click = choice => ui.controls(waiting).children[editor(waiting).indexOf(choice)].props.onClick()
  click('request_confirmation')
  await task
  const dialog = ui.dialog('')
  assert.match(await renderToString(dialog), /公開確認留言.*請協助驗收/s)
  t.mock.method(globalThis, 'FormData', function () {
    return new Map([['body', '請驗收新版']])
  })
  dialog.children[2].props.onSubmit({ preventDefault() {} })
  await task
  assert.deepEqual(calls[1].body, { action: 'request_confirmation', body: '請驗收新版' })
  assert.equal(ui.dialog(''), undefined)
  const delayed = Promise.withResolvers()
  current.handoffs = () => delayed.promise
  click('handoffs')
  await Promise.resolve()
  ui.clear()
  delayed.resolve([{ body: '內部紀錄' }])
  await task
  assert.equal(ui.dialog(''), undefined)
})

test('同列直接通過重試沿用操作鍵，版本改變即停止', async t => {
  const calls = mock(t, [[200, waiting], [503, {}], [202, {}], [200, { ...waiting, version: '8' }]])
  let task
  const ui = workflow(fn => { task = fn() }, ticket => choices(ticket, ['reporter'], false, 'self'),
    () => readTicket(project, ticketId, 'reporter'), async () => {})
  const pass = () => ui.controls(waiting).children[0].props.onClick()
  pass()
  await assert.rejects(task, { status: 503 })
  pass()
  await task
  assert.equal(calls[1].key, calls[2].key)
  pass()
  await assert.rejects(task, { status: 412 })
  assert.equal(calls.length, 4)
})

test('混合角色依本人原單顯示完成或驗收，保留團隊操作，非本人不可驗收', () => {
  const roles = ['developer', 'reporter']
  const own = ticket => choices(ticket, roles, false, 'self')
  assert.deepEqual(own({ ...waiting, reporterRef: 'other' }), editor(waiting))
  assert.deepEqual(choices(waiting, ['reporter'], false, 'other'), ['acceptances'])
  assert.ok(own(waiting).includes('request_confirmation'))
  assert.deepEqual(own(waiting).filter(x => !editor(waiting).includes(x)), ['resolved', 'unresolved', 'help'])
  for (const status of ['open', 'reopened', 'in_progress']) {
    const ticket = { ...waiting, status }
    assert.deepEqual(own(ticket).filter(x => !editor(ticket).includes(x)), ['resolved'])
    assert.deepEqual(choices(ticket, [], true), ['resolved', 'acceptances'])
  }
  assert.deepEqual(own({ ...waiting, status: 'resolved' }), ['handoffs', 'acceptances'])
})

for (const retry of [false, true]) test((retry ? '手動重試' : '開窗自動') + '標讀後對話立即回覆使用新強版本', async t => {
  const { openThread, thread } = await import('./src/thread.ts')
  const calls = mock(t, [
    [200, row], ...(retry ? [page(), page(), [503, {}]] : []),
    page(message), page(), [200, {}], [200, { ...row, unread: false }, '"v2"'],
    page(message), page(), [202, {}],
  ])
  let task
  const build = ticket => thread(ticket, false, 'self', fn => { task = fn() }, async () => {}, assert.fail, [])
  const current = await readTicket(project, ticketId, 'single')
  if (retry) await assert.rejects(openThread(current, build, () => true), { status: 503 })
  const opened = await openThread(current, build, () => true)
  assert.equal(opened.current.data.unread, false)
  assert.equal(calls.at(-4).version, '"v1"')
  assert.deepEqual(calls.at(-4).body, { through: row.latestActivityAt })
  const form = opened.value.render('詳情').flat().find(node => node?.type === 'form')
  const label = form.children.find(node => node?.type === 'label')
  label.children.find(node => node?.type === 'textarea').props.onInput({ target: { value: '補充' } })
  form.props.onSubmit({ preventDefault() {} })
  await task
  assert.equal(calls.at(-1).version, '"v2"')
  assert.equal(calls.at(-1).body.body, '補充')
})

test('對話載入不完整或已離開不標讀，標讀後新增活動保留未讀', async t => {
  const { openThread } = await import('./src/thread.ts')
  const calls = mock(t, [[200, row], [200, {}], [200, { ...row, latestActivityAt: '2026-01-02T00:00:00Z' }, '"new"']])
  const current = await readTicket(project, ticketId, 'single')
  await assert.rejects(openThread(current, async () => { throw Error('failed') }, () => true))
  await openThread(current, async () => ({}), () => false)
  assert.equal(calls.length, 1)
  const opened = await openThread(current, async () => ({}), () => true)
  assert.equal(opened.current.data.unread, true)
  assert.deepEqual(calls.map(c => c.method), ['GET', 'PUT', 'GET'])
})

test('僅專案管理員確認後可刪單，失敗保留確認窗及重試鍵，成功移除案件', async t => {
  const admin = ticket => choices(ticket, ['workspace_admin'], false)
  for (const role of ['reporter', 'viewer', 'developer'])
    assert.ok(!choices(waiting, [role], false).includes('delete'))
  assert.ok(!choices(waiting, ['workspace_admin'], true).includes('delete'))
  const calls = mock(t, [[200, waiting, '"7"'], [503, {}], [200, { state: 'recorded' }]])
  const current = await readTicket(project, ticketId, 'admin')
  let task, removed
  const ui = workflow(fn => { task = fn() }, admin, async () => current, assert.fail, ticket => { removed = ticket })
  const open = async () => {
    ui.controls(waiting).children[admin(waiting).indexOf('delete')].props.onClick()
    await task
    assert.match(await renderToString(ui.dialog('')), /刪單 · T-8.*確認刪單/s)
  }
  await open()
  ui.clear()
  await open()
  assert.equal(calls.length, 1)
  t.mock.method(globalThis, 'FormData', function () { return new Map() })
  const submit = () => ui.dialog('').children[2].props.onSubmit({ preventDefault() {} })
  submit()
  await assert.rejects(task, { status: 503 })
  assert.equal(removed, undefined)
  submit()
  await task
  assert.equal(removed.ticketId, ticketId)
  assert.equal(ui.dialog(''), undefined)
  assert.equal(calls[1].key, calls[2].key)
  assert.deepEqual(calls.slice(1).map(c => [c.method, c.url, c.version, c.body]),
    Array(2).fill(['DELETE', root + '/tickets/' + ticketId, '"7"', undefined]))
})

test('日期保留本機時區、缺值與無效輸入的呈現', async () => {
  const { date } = await import('./src/tickets.ts')
  assert.equal(date(), '—')
  for (const value of ['invalid', '2026-12-26T16:01:00Z']) {
    assert.equal(date(value), new Date(value).toLocaleString('zh-TW', {
      month: 'numeric', day: 'numeric', year: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false,
    }))
  }
})

test('對話依相簿順序顯示已授權附件，忽略缺漏及重複引用', async () => {
  const { thread } = await import('./src/thread.ts')
  const items = ['a', 'b', 'c'].map(id => ({ ...attachment, attachmentId: id, name: id + '.png' }))
  const ui = await thread({
    conversation: async () => ({ messages: [{ ...message, attachmentIds: ['c', 'missing', 'a', 'a'] }], drafts: [] }),
    files: async () => ({ items }),
  }, false, 'viewer', assert.fail, assert.fail, assert.fail, ['a', 'b', 'c'])
  const html = await renderToString(h('div', ui.render('面板')))
  assert.deepEqual([...html.matchAll(/aria-label="開啟 (.*?)"/g)].map(m => m[1]), ['a.png', 'c.png'])
  assert.doesNotMatch(await renderToString(ui.albumButton()), /新附件/)
})

test('相簿共用觀察器，接近畫面只載入一次，移除後忽略已排程的通知', async () => {
  const { observeAlbum } = await import('./src/album-visibility.ts')
  const first = {}, last = {}
  const watching = new Set()
  let notify
  const calls = []
  class Observer {
    constructor(callback) { assert.equal(notify, undefined); notify = callback }
    observe(target) { watching.add(target) }
    unobserve(target) { watching.delete(target) }
  }
  const watch = observeAlbum(Observer)
  const stop = watch(first, () => calls.push('first'))
  const cancel = watch(last, () => calls.push('last'))
  assert.equal(watching.size, 2)
  notify([{ target: first, isIntersecting: false }])
  assert.deepEqual(calls, [])
  cancel()
  const entries = [first, last].map(target => ({ target, isIntersecting: true }))
  notify(entries)
  notify(entries)
  stop()
  assert.equal(watching.size, 0)
  assert.deepEqual(calls, ['first'])
})

test('瀏覽器沒有可視範圍觀察器時仍會載入相簿', async () => {
  const { observeAlbum } = await import('./src/album-visibility.ts')
  let calls = 0
  const stop = observeAlbum(undefined)({}, () => calls++)
  stop()
  assert.equal(calls, 1)
})

test('案件單頁查詢不預讀下一頁，游標只編碼一次', async t => {
  const calls = mock(t, [
    [200, { accessToken: 'synthetic' }], [200, {}],
    [200, { items: [row], nextCursor: 'a+b&c' }], page(row),
  ])
  const account = await login({ login: 'qa', password: crypto.randomUUID() })
  const first = await account.ticketPage(project)
  assert.equal(calls.length, 3)
  assert.deepEqual(first.items, [row])
  assert.equal((await account.ticketPage(project, first.nextCursor)).nextCursor, null)
  assert.equal(calls[3].url, root + '/tickets?cursor=a%2Bb%26c')
  assert.equal(calls[3].bearer, 'Bearer synthetic')
})

test('翻頁只替換目前頁，重試保留位置，返回重查並更新後續游標', async () => {
  const { useTicketPages } = await import('./src/ticket-pages.ts')
  const cursors = []
  const replies = [
    { items: [row], nextCursor: 'second' }, Error('offline'),
    { items: [{ ticketId: 'two' }], nextCursor: 'third' },
    { items: [], nextCursor: null },
    { items: [{ ticketId: 'changed' }], nextCursor: 'new' },
    { items: [row], nextCursor: null },
  ]
  const pages = useTicketPages(async cursor => {
    cursors.push(cursor)
    const reply = replies.shift()
    if (reply instanceof Error) throw reply
    return reply
  })
  await pages.first()
  await assert.rejects(pages.next(), /offline/)
  assert.equal(pages.number.value, 1)
  assert.deepEqual(pages.rows.value, [row])
  await pages.next()
  assert.deepEqual(pages.rows.value, [{ ticketId: 'two' }])
  await pages.next()
  assert.equal(pages.number.value, 3)
  assert.deepEqual(pages.rows.value, [])
  assert.equal(pages.hasNext.value, false)
  await pages.previous()
  assert.equal(pages.number.value, 2)
  assert.equal(pages.rows.value[0].ticketId, 'changed')
  await pages.next()
  assert.deepEqual(cursors, [null, 'second', 'second', 'third', 'second', 'new'])
})

test('拒絕循環游標，清空後丟棄未完成的舊頁回應', async () => {
  const { useTicketPages } = await import('./src/ticket-pages.ts')
  const delayed = Promise.withResolvers()
  const replies = [
    { items: [row], nextCursor: 'a' }, { items: [], nextCursor: 'b' },
    { items: [], nextCursor: 'a' }, { items: [], nextCursor: '' }, delayed.promise,
  ]
  const pages = useTicketPages(async () => replies.shift())
  await pages.first()
  await pages.next()
  await assert.rejects(pages.next(), { status: 503 })
  await assert.rejects(pages.next(), { status: 503 })
  assert.equal(pages.number.value, 2)
  const loading = pages.next()
  pages.clear()
  delayed.resolve({ items: [row], nextCursor: 'late' })
  await loading
  assert.deepEqual(pages.rows.value, [])
  assert.equal(pages.number.value, 1)
  assert.equal(pages.hasNext.value, false)
})
