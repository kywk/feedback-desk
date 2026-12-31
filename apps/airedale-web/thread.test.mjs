import assert from 'node:assert/strict'
import { registerHooks } from 'node:module'
import test from 'node:test'
import { setImmediate as settle } from 'node:timers/promises'
import { createRenderer, h, nextTick } from 'vue'
import { ApiError } from './src/unified/api.ts'
import { permitted, prepare, privateRows } from './src/unified/thread-data.ts'

const hooks = registerHooks({
  load(url, context, next) {
    if (/\.(css|svg|png)$/.test(url)) return { format: 'module', shortCircuit: true, source: 'export default ""' }
    return next(url, context)
  },
})
const { Thread } = await import('./src/unified/thread.ts')
const { Detail } = await import('./src/unified/detail.ts')
const { content } = await import('./src/unified/views.ts')
const { Cases } = await import('./src/unified/cases.ts')
const { Knowledge } = await import('./src/unified/knowledge.ts')
const { Sources, SourceProfile } = await import('./src/unified/sources.ts')
hooks.deregister()

const ticketId = crypto.randomUUID()
const ticket = {
  ticketId, control: 'active', progress: 'waiting_review', sourceKind: 'builtin', sourceState: 'open', displayKey: 'T1', summary: '合成報案',
  allowedActions: ['reply', 'supplement', 'takeover', 'request_confirmation', 'resolved', 'handoff'],
  tasks: [], timeline: [], original: { summary: '標題', description: '原文' }, attachmentCount: 0,
}
const message = { origin: 'human', commentId: crypto.randomUUID(), authorKind: 'team', visibility: 'internal', body: '內部內容' }
const draft = { origin: 'human', draftId: crypto.randomUUID(), state: 'draft', attachmentIds: [], body: '私人草稿' }
const input = { body: '回覆', checked: true, attachmentIds: [crypto.randomUUID()], assigneeId: crypto.randomUUID() }
const signal = new AbortController().signal
const path = '/tickets/' + ticketId

test('依權限、來源、結案狀態與作者類別限制寫入', () => {
  for (const kind of ['takeover', 'internal', 'draft', 'publish', 'withdraw']) {
    assert.equal(permitted(ticket, false, { kind, message, draft }), false)
  }
  for (const override of [{ sourceKind: 'jira' }, { sourceState: 'closed' }, { progress: 'completed' }, { allowedActions: [] }]) {
    assert.equal(permitted({ ...ticket, ...override }, true, { kind: 'reply' }), false)
  }
  const reporter = { ...message, visibility: 'public', authorKind: 'reporter' }
  assert.equal(permitted(ticket, false, { kind: 'withdraw', message: reporter }), true)
  assert.equal(permitted(ticket, true, { kind: 'edit', message: reporter }), false)
  assert.throws(() => prepare(null, ticket, true, 'W/"old"', { kind: 'reply' }, input, signal), { status: 428 })
})

test('回覆、補件、編撤、私人草稿及人工控制使用契約路徑與原始版本', async () => {
  const { body, attachmentIds, assigneeId } = input
  for (const [cmd, suffix, method, payload, expected = 200] of [
    [{ kind: 'reply' }, '/messages', 'POST', { body, attachmentIds, visibility: 'public' }, 202],
    [{ kind: 'internal' }, '/messages', 'POST', { body, attachmentIds, visibility: 'internal' }, 202],
    [{ kind: 'supplement' }, '/supplements', 'POST', { body, attachmentIds }, 202],
    [{ kind: 'edit', message }, '/messages/' + message.commentId, 'PATCH', { body }],
    [{ kind: 'withdraw', message }, '/messages/' + message.commentId, 'DELETE', undefined],
    [{ kind: 'draft' }, '/drafts', 'POST', { body, attachmentIds }],
    [{ kind: 'draft', draft }, '/drafts/' + draft.draftId, 'PUT', { body, attachmentIds }],
    [{ kind: 'publish', draft }, '/drafts/' + draft.draftId + '/actions', 'POST', { action: 'publish' }],
    [{ kind: 'discard', draft }, '/drafts/' + draft.draftId + '/actions', 'POST', { action: 'discard' }],
    [{ kind: 'handoff' }, '/actions', 'POST', { action: 'handoff', assigneeId, body }, 202],
    [{ kind: 'request_confirmation' }, '/actions', 'POST', { action: 'request_confirmation', body, preventAutoClose: true }, 202],
    [{ kind: 'takeover' }, '/actions', 'POST', { action: 'takeover' }, 202],
  ]) {
    const calls = []
    const send = prepare(async (url, options) => {
      calls.push(options.key)
      assert.equal(url, path + suffix)
      assert.deepEqual([options.method, options.body, options.expected ?? 200, options.match], [method, payload, expected, '"v"'])
      if (calls.length === 1) throw new ApiError(503)
      return { data: { ticketId, operationId: crypto.randomUUID(), state: expected === 202 ? 'accepted' : 'recorded' } }
    }, ticket, true, '"v"', cmd, input, signal)
    await assert.rejects(send(), { status: 503 })
    await send()
    assert.ok(calls[0])
    assert.equal(calls[0], calls[1])
  }
})

test('私人資料依游標分頁，循環與中途撤權不交付部分內容', async () => {
  const calls = []
  const read = async url => {
    calls.push(url)
    return { data: { items: [draft], nextCursor: 'a+b' } }
  }
  await assert.rejects(privateRows(read, ticketId, signal, 'drafts'), { status: 503 })
  assert.deepEqual(calls, [path + '/drafts', path + '/drafts?cursor=a%2Bb'])
  const c = new AbortController()
  await assert.rejects(privateRows(url => { c.abort(); return read(url) }, ticketId, c.signal, 'drafts'), { name: 'AbortError' })
})

// Minimal Vue host for lifecycle, focus return and access revocation. Layout is covered by browser QA.
function mount(t, component, props) {
  const make = (tag, text = '') => ({ tag, text, children: [], props: {}, showModal() {}, close() {}, focus() {}, addEventListener() {} })
  const root = make('root')
  const renderer = createRenderer({
    createElement: tag => make(tag), createText: text => make('#text', text), createComment: () => make('#comment'),
    setText(el, text) { el.text = text }, setElementText(el, text) { el.text = text },
    patchProp(el, k, _, value) { el.props[k] = value },
    insert(el, parent, before) {
      el.parentElement = parent
      parent.children.splice(before ? parent.children.indexOf(before) : parent.children.length, 0, el)
    },
    remove(el) { const list = el.parentElement.children; list.splice(list.indexOf(el), 1) },
    parentNode: el => el.parentElement,
    nextSibling(el) { const list = el.parentElement.children; return list[list.indexOf(el) + 1] },
  })
  const all = el => [el, ...el.children.flatMap(all)]
  renderer.render(h(component, props), root)
  t.after(() => renderer.render(null, root))
  return {
    text: () => all(root).map(el => el.text).join(''),
    node: tag => all(root).find(el => el.tag === tag),
    click: text => all(root).find(el => el.tag === 'button' && (el.text || el.props['aria-label']) === text).props.onClick({ currentTarget: {} }),
  }
}

test('限單隱藏內文、不讀草稿，送出遇 403 清空，412 重讀且不重送', async t => {
  globalThis.document = { activeElement: null }
  t.after(() => delete globalThis.document)
  for (const status of [403, 412]) {
    const events = []
    const view = mount(t, Thread, {
      ticket, team: false, etag: '"v"', signal, messages: [message, { ...message, visibility: 'public', body: '可見留言' }],
      request: async url => { events.push(url); throw new ApiError(status) },
      onDenied: () => events.push('denied'), onReload: () => events.push('reload'),
    })
    assert.doesNotMatch(view.text(), /私人|內部|編輯|撤回/)
    assert.match(view.text(), /可見留言/)
    view.click('補件')
    await nextTick()
    view.node('textarea').props.onInput({ target: { value: '補充' } })
    await nextTick()
    view.node('form').props.onSubmit({ preventDefault() {} })
    await settle()
    assert.deepEqual(events, [path + '/supplements', status === 403 ? 'denied' : 'reload'])
    assert.equal(view.text(), '')
  }
})

test('團隊載入草稿後撤權清空，Esc 取消編輯還原焦點', async t => {
  let focused = false
  globalThis.document = { activeElement: { focus() { focused = true } } }
  t.after(() => delete globalThis.document)
  const controller = new AbortController()
  const view = mount(t, Thread, {
    ticket, team: true, etag: '"v"', signal: controller.signal, messages: [message],
    request: async () => ({ data: { items: [draft] } }),
  })
  await settle()
  assert.match(view.text(), /私人草稿/)
  view.click('編輯草稿')
  await nextTick()
  assert.equal(view.node('textarea').props.value, draft.body)
  view.node('dialog').props.onCancel({ preventDefault() {} })
  await settle()
  assert.ok(focused)
  controller.abort()
  await nextTick()
  assert.equal(view.text(), '')
})

test('我的報案標讀後換新版本，掛載驗收，失權清除原文', async t => {
  globalThis.matchMedia = () => ({ matches: true, addEventListener() {}, removeEventListener() {} })
  t.after(() => delete globalThis.matchMedia)
  const calls = []
  let unread = true
  const ctx = {
    signal, page: 'reports', workspace: { roles: ['developer'] },
    async request(url, options) {
      calls.push([url, options?.match])
      if (url === path) return { data: { ...ticket, unread }, etag: unread ? '"old"' : '"fresh"' }
      if (url.endsWith('/messages')) return { data: { items: [message] } }
      if (url.endsWith('/read-position')) { unread = false; return { data: { state: 'recorded' } } }
      throw new ApiError(403)
    },
  }
  const view = mount(t, Detail, { ctx, ticketId, mode: 'page' })
  await settle()
  assert.match(view.text(), /報案驗收/)
  assert.doesNotMatch(view.text(), /內部內容|草稿/)
  assert.deepEqual(calls[2], [path + '/read-position', '"old"'])
  view.click('確認解決')
  await nextTick()
  view.click('送出驗收')
  await settle()
  assert.deepEqual(calls.at(-1), [path + '/acceptance', '"fresh"'])
  assert.doesNotMatch(view.text(), /原文|驗收/)
  assert.match(view.text(), /已清除/)
})

test('草稿只帶同一草稿的附件，送出結果不明時保留同鍵重試', async t => {
  globalThis.document = { activeElement: null }
  t.after(() => delete globalThis.document)
  const aid = crypto.randomUUID()
  const file = { attachmentId: aid, draftId: draft.draftId, visibility: 'internal', name: '私人.png' }
  const writes = []
  const events = []
  const view = mount(t, Thread, {
    ticket, team: true, etag: '"v"', signal, messages: [],
    onReload: () => events.push('reload'),
    request: async (url, options) => {
      if (url.endsWith('/drafts')) return { data: { items: [{ ...draft, attachmentIds: [aid] }] } }
      if (url.endsWith('/attachments')) return { data: { items: [file, { ...file, attachmentId: crypto.randomUUID(), name: '別張.png' }] } }
      writes.push([url, options])
      if (writes.length === 1) throw new ApiError(503)
      return { data: { operationId: crypto.randomUUID(), state: 'recorded' } }
    },
  })
  await settle()
  assert.match(view.text(), /私人.png/)
  assert.doesNotMatch(view.text(), /別張.png/)
  view.click('編輯草稿')
  await nextTick()
  const submit = () => view.node('form').props.onSubmit({ preventDefault() {} })
  submit()
  submit()
  await settle()
  assert.equal(writes.length, 1)
  assert.match(view.text(), /重試送出/)
  assert.equal(view.node('fieldset').props.disabled, true)
  submit()
  await settle()
  assert.deepEqual(writes[0], writes[1])
  assert.equal(writes[0][0], path + '/drafts/' + draft.draftId)
  assert.deepEqual(writes[0][1].body, { body: draft.body, attachmentIds: [aid] })
  assert.deepEqual(events, ['reload'])
})

test('跨單收據拒讀，取消後不可送出舊操作', async () => {
  let calls = 0
  const controller = new AbortController()
  const send = prepare(async () => {
    calls++
    return { data: { operationId: crypto.randomUUID(), ticketId: crypto.randomUUID(), state: 'accepted' } }
  }, ticket, false, '"v"', { kind: 'reply' }, input, controller.signal)
  await assert.rejects(send(), { status: 403 })
  controller.abort()
  await assert.rejects(send(), { name: 'AbortError' })
  assert.equal(calls, 1)
})

test('補件追問顯示四種來源，跨頁重複留言只呈現一次', t => {
  const messages = ['ai_generated', 'ai_confirmed', 'ai_assisted', 'human'].map(origin => ({
    ...message, origin, visibility: 'public', commentId: crypto.randomUUID(), body: '同一段文字',
  }))
  const view = mount(t, Thread, {
    ticket: { ...ticket, progress: 'waiting_input' }, etag: '"v"', signal,
    messages: [...messages, messages[0]], request: assert.fail,
  })
  assert.match(view.text(), /AI 產生.*AI 草擬・人工確認.*AI 輔助編輯.*人工回覆/)
  assert.equal(view.text().match(/同一段文字/g).length, 4)
  assert.match(view.text(), /針對追問補充資料/)
})

test('AI 草稿編修與人工確認分開，發布不重送，過期或失權清空', async t => {
  globalThis.document = { activeElement: null }
  t.after(() => delete globalThis.document)
  for (const [origin, edit, status] of [
    ['ai_generated', true, 200], ['ai_generated', false, 200], ['ai_assisted', false, 200],
    ['ai_assisted', false, 409], ['ai_generated', false, 403],
  ]) {
    const writes = []
    const events = []
    const item = { ...draft, origin }
    const view = mount(t, Thread, {
      ticket, team: true, etag: '"v"', signal, messages: [],
      onReload: () => events.push('reload'), onDenied: () => events.push('denied'),
      async request(url, options) {
        if (url.endsWith('/drafts')) return { data: { items: [item, item] } }
        writes.push([url, options.method, options.body, options.match])
        if (status !== 200) throw new ApiError(status)
        return { data: { operationId: crypto.randomUUID(), state: 'recorded' } }
      },
    })
    await settle()
    assert.equal(view.text().match(/私人草稿/g).length, 1)
    view.click(edit ? '編輯草稿' : '公開發布草稿')
    await nextTick()
    if (edit) {
      assert.match(view.text(), /AI 輔助編輯.*仍須確認發布/)
      view.node('textarea').props.onInput({ target: { value: '修訂' } })
      await nextTick()
    } else {
      assert.match(view.text(), origin === 'ai_generated' ? /發布後 · AI 草擬・人工確認/ : /發布後 · AI 輔助編輯/)
    }
    const submit = () => view.node('form').props.onSubmit({ preventDefault() {} })
    submit()
    submit()
    await settle()
    const url = path + '/drafts/' + draft.draftId
    assert.deepEqual(writes, [edit ? [url, 'PUT', { body: '修訂', attachmentIds: [] }, '"v"']
      : [url + '/actions', 'POST', { action: 'publish' }, '"v"']])
    assert.deepEqual(events, [status === 403 ? 'denied' : 'reload'])
    assert.equal(view.text(), '')
  }
})

test('接手、停止或輸入變動後阻擋 AI 草稿與舊重試，保留人工處理', async () => {
  for (const state of [{ control: 'manual_takeover' }, { control: 'awaiting_human' }, { progress: 'received' }, { inputRevision: 'new' },
    { tasks: [{ state: 'stopping' }] }, { tasks: [{ state: 'reconciling' }] }]) {
    const current = { ...ticket }
    const ai = { ...draft, origin: 'ai_assisted' }
    const send = prepare(assert.fail, current, true, '"v"', { kind: 'publish', draft: ai }, input, signal)
    Object.assign(current, state)
    await assert.rejects(send(), { status: 409 })
    if (!state.inputRevision) assert.equal(permitted(current, true, { kind: 'draft', draft: ai }), false)
    assert.ok(permitted(current, true, { kind: 'discard', draft: ai }))
    assert.ok(permitted(current, true, { kind: 'publish', draft }))
    assert.ok(permitted(current, true, { kind: 'reply' }))
  }
})

test('撤權後忽略晚到的草稿發布收據，不呈現成功或重新載入', async t => {
  globalThis.document = { activeElement: null }
  t.after(() => delete globalThis.document)
  const controller = new AbortController()
  const receipt = Promise.withResolvers()
  const events = []
  const view = mount(t, Thread, {
    ticket, team: true, etag: '"v"', signal: controller.signal, messages: [message],
    onReload: () => events.push('reload'),
    async request(url) {
      if (url.endsWith('/drafts')) return { data: { items: [{ ...draft, origin: 'ai_generated' }] } }
      events.push(url)
      return receipt.promise
    },
  })
  await settle()
  view.click('公開發布草稿')
  await nextTick()
  view.node('form').props.onSubmit({ preventDefault() {} })
  controller.abort()
  receipt.resolve({ data: { operationId: crypto.randomUUID(), state: 'recorded' } })
  await settle()
  assert.equal(view.text(), '')
  assert.deepEqual(events, [path + '/drafts/' + draft.draftId + '/actions'])
})

const external = {
  ...ticket, sourceKind: 'gitlab', sourceRevision: 'r1',
  source: { connectionId: crypto.randomUUID(), externalId: '42', sourceRevision: 'r1' },
  allowedActions: ['close', 'reopen', 'reply', 'reconcile', 'resolved', 'supplement'],
}

test('U7 外部原單逐項縮減操作，角色與結案限制不可由多餘的 allowedActions 放寬', async () => {
  const { readDetail } = await import('./src/unified/desk-data.ts')
  for (const [role, allowed] of [['developer', ['reply', 'reconcile']], ['reviewer', ['reply']], ['viewer', []]]) {
    const result = await readDetail({ page: 'tickets', workspace: { roles: [role] },
      request: async url => ({ data: url === path ? external : { items: [message] } }),
    }, ticketId, signal)
    assert.deepEqual(result.messages, [])
    assert.deepEqual(result.ticket.allowedActions, allowed)
  }
  for (const kind of ['close', 'reopen', 'supplement', 'internal', 'draft', 'takeover'])
    assert.equal(permitted(external, true, { kind }), false)
  for (const change of [{ sourceState: 'closed' }, { sourceRevision: 'new' }, { control: 'blocked' }])
    assert.equal(permitted({ ...external, ...change }, true, { kind: 'reply' }), false)
})

test('U7 外部公開純文字留言只送一次，待對帳用原操作強版本，記錄後重讀', async t => {
  globalThis.document = { activeElement: null }
  t.after(() => delete globalThis.document)
  const operationId = crypto.randomUUID()
  const op = '/operations/' + operationId
  const comments = new Map(), calls = []
  let notice
  const view = mount(t, Thread, {
    ticket: external, team: true, developer: true, etag: '"t"', signal, messages: [message], comments,
    onReload: text => { notice = text },
    request: async (url, options) => {
      calls.push([url, options.match, options.body])
      const state = url === op ? 'reconciling' : url === op + '/reconcile' ? 'recorded' : 'accepted'
      return { data: { ticketId, operationId, state, action: 'postMessage' }, etag: '"op"' }
    },
  })
  assert.doesNotMatch(view.text(), /內部|草稿|結案|補件|重開/)
  view.click('公開回覆')
  await nextTick()
  assert.match(view.text(), /公開至來源原單/)
  assert.equal(view.node('input'), undefined)
  view.node('textarea').props.onInput({ target: { value: '合成留言' } })
  await nextTick()
  view.node('form').props.onSubmit({ preventDefault() {} })
  await settle()
  assert.equal(comments.get(ticketId), operationId)
  assert.doesNotMatch(view.text(), /公開回覆|重試送出/)
  await view.click('留言對帳')
  assert.deepEqual(calls, [
    [path + '/messages', '"t"', { visibility: 'public', body: '合成留言' }],
    [op, undefined, undefined], [op, undefined, undefined],
    [op + '/reconcile', '"op"', { reason: '核對來源原單的公開留言' }],
  ])
  assert.match(notice(), /已記錄/)
  assert.equal(comments.size, 0)
})

test('V27 外部卡片只能確認對帳。弱版本、撤權、過期與失去動作均不重送', async () => {
  const { useBoard } = await import('./src/unified/board.ts')
  for (const mode of ['ok', 'weak', 'removed', 403, 412]) {
    const writes = []
    let denied = false
    const board = useBoard({ page: 'tickets', signal, workspace: { roles: ['developer'] },
      request: async (url, opts) => {
        if (url === path) return { data: mode === 'removed' ? { ...external, allowedActions: ['close'] } : external,
          etag: mode === 'weak' ? 'W/"v"' : '"v"' }
        writes.push([url, opts.body, opts.match])
        if (typeof mode === 'number') throw new ApiError(mode)
        return { data: { ticketId, state: 'accepted' } }
      },
    }, async () => {}, () => { denied = true })
    const card = board.card(external, false)
    assert.equal(card.drag, undefined)
    assert.equal(card.control.children, '來源對帳')
    await card.control.props.onClick({ currentTarget: {} })
    const confirm = board.drawer().children[0].children.at(-1).children.at(-1)
    assert.equal(confirm.children, '確認對帳')
    await Promise.all([confirm.props.onClick(), confirm.props.onClick()])
    assert.deepEqual(writes, ['weak', 'removed'].includes(mode) ? [] : [[path + '/actions', { action: 'reconcile' }, '"v"']])
    assert.equal(denied, mode === 403)
    assert.equal(board.drawer(), undefined)
  }
})

test('U7 頁面與個人設定使用同一工作區，引用外部單只送來源三欄', async t => {
  globalThis.localStorage = { getItem: () => null }
  t.after(() => delete globalThis.localStorage)
  const writes = [], destinations = []
  const ctx = { signal, workspace: {}, principal: {}, allowed: new Set(['tickets']),
    go: (...args) => destinations.push(args),
    request: async (url, opts) => {
      if (url === '/workbench/sources') return { data: { items: [{ ...external.source, kind: 'gitlab', name: '合成' }] } }
      writes.push([url, opts.method, opts.body, opts.expected])
      return { data: { state: 'accepted', ticketId } }
    },
  }
  for (const [page, component] of [['sources', Sources], ['cases', Cases], ['knowledge', Knowledge], ['documents', Knowledge]]) {
    const target = { ...ctx, page }, vnode = content(target)
    assert.equal(vnode.type, component)
    assert.equal(vnode.props.ctx, target)
  }
  assert.ok(content({ ...ctx, page: 'profile' }).some(node => node.type === SourceProfile))
  const intake = content({ ...ctx, page: 'new' })[0]
  const view = mount(t, intake.type, intake.props)
  await view.click('查詢可用來源')
  await nextTick()
  view.node('select').props.onChange({ target: { value: external.source.connectionId } })
  const fields = view.node('fieldset').children.filter(el => el.tag === 'label')
  fields[0].children.at(-1).props.onInput({ target: { value: '42' } })
  fields[1].children.at(-1).props.onInput({ target: { value: 'r1' } })
  await nextTick()
  await view.click('引用原單')
  assert.deepEqual(writes, [['/tickets', 'POST', external.source, 202]])
  assert.deepEqual(destinations, [['tickets', undefined, ticketId]])
})

test('U7 原報案人不見驗收、代關與內部留言，查詢收據撤權或跨單即清空詳情', async t => {
  globalThis.matchMedia = () => ({ matches: true, addEventListener() {}, removeEventListener() {} })
  t.after(() => delete globalThis.matchMedia)
  for (const mode of ['revoked', 'other']) {
    const operationId = crypto.randomUUID(), comments = new Map([[ticketId, operationId]])
    const receipt = Promise.withResolvers()
    let denied = false
    const ctx = { signal, page: 'reports', workspace: { roles: ['reporter'] }, desk: { comments },
      request: async url => {
        if (url === path) return { data: external, etag: '"v"' }
        if (url === path + '/messages') return { data: { items: [message] } }
        assert.equal(url, '/operations/' + operationId)
        return receipt.promise
      },
    }
    const view = mount(t, Detail, { ctx, ticketId, mode: 'page', onDenied: () => { denied = true } })
    await settle()
    assert.match(view.text(), /GitLab 原單/)
    assert.doesNotMatch(view.text(), /報案驗收|人工結案|來源對帳|內部內容|留言對帳/)
    if (mode === 'revoked') receipt.reject(new ApiError(403))
    else receipt.resolve({ data: { operationId, ticketId: crypto.randomUUID(), action: 'postMessage', state: 'recorded' } })
    await settle()
    assert.equal(denied, true)
    assert.equal(comments.size, 0)
    assert.doesNotMatch(view.text(), /原文|合成報案|公開回覆|操作編號/)
  }
})

test('U7 外部詳情依團隊角色掛載案例與知識，撤權清除原文與引用', async t => {
  globalThis.matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {} })
  t.after(() => delete globalThis.matchMedia)
  for (const role of ['developer', 'reviewer', 'viewer']) {
    const controller = new AbortController(), calls = []
    const ctx = {
      signal: controller.signal, page: 'tickets', principal: { userId: crypto.randomUUID(), kind: 'human' },
      workspace: { workspaceId: crypto.randomUUID(), roles: [role], state: 'active' },
      request: async url => {
        calls.push(url)
        if (url === path) return { data: external, etag: '"v"' }
        if (url === path + '/messages') return { data: { items: [message] } }
        if (url === path + '/resolution') return { data: { ticketId, cases: [], deliveries: [] }, etag: '"r"' }
        throw new ApiError(403)
      },
    }
    const view = mount(t, Detail, { ctx, ticketId, mode: 'page' })
    await settle()
    assert.match(view.text(), /工單知識引用/)
    assert.equal(view.text().includes('問題案例'), role === 'developer')
    assert.equal(view.text().includes('來源對帳'), role === 'developer')
    assert.equal(view.text().includes('公開回覆'), role !== 'viewer')
    assert.deepEqual(calls, [path, path + '/messages', ...(role === 'developer' ? [path + '/resolution'] : [])])
    controller.abort()
    await settle()
    assert.doesNotMatch(view.text(), /原文|知識引用|問題案例|公開回覆|來源對帳/)
  }
})

test('U7 外部當期初判限團隊，摘要與本機接手限開發者，重驗失權即清除', async t => {
  globalThis.matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {} })
  t.after(() => delete globalThis.matchMedia)
  const classification = { severity: 'S2', priority: 'P1', rationale: '合成初判', impact: '測試' }
  const current = { ...external, progress: 'manual', inputRevision: 'i1', classification, allowedActions: ['takeover', 'close'] }
  for (const role of ['developer', 'viewer', 'reviewer', 'reporter']) {
    let reads = 0, analyses = 0
    const ctx = {
      signal, principal: { userId: crypto.randomUUID(), kind: 'human' },
      page: role === 'reporter' ? 'reports' : 'tickets',
      workspace: { workspaceId: crypto.randomUUID(), state: 'active', roles: [role] },
      request: async url => {
        if (url === path) {
          if (++reads > 3) throw new ApiError(403)
          return { data: current, etag: '"v"' }
        }
        if (url === path + '/analysis') {
          analyses++
          if (analyses === 2) return { data: { ticketId, inputRevision: 'i1', sourceRevision: 'r1', gaps: [] } }
          return { data: { ticketId, inputRevision: 'i1', sourceRevision: analyses === 1 ? 'r1' : 'old', suggestedClassification: classification,
            pm: { summary: '開發摘要' }, gaps: [] } }
        }
        if (url === path + '/resolution') return { data: { ticketId, cases: [], deliveries: [] }, etag: '"r"' }
        return { data: { items: [] } }
      },
    }
    const view = mount(t, Detail, { ctx, ticketId, mode: 'page' })
    await settle()
    assert.equal(view.text().includes('合成初判'), role !== 'reporter')
    assert.equal(analyses, Number(role === 'developer'))
    assert.equal(view.text().includes('開發摘要'), role === 'developer')
    assert.equal(view.text().includes('人工接手並停止本機 AI'), role === 'developer')
    assert.doesNotMatch(view.text(), /人工結案|人工覆寫|啟動分析|報案驗收/)
    if (role === 'developer') {
      for (const message of [/尚無當期初判/, /版本已變更/]) {
        view.click('重新讀取')
        await settle()
        assert.match(view.text(), message)
        assert.doesNotMatch(view.text(), /合成初判|開發摘要/)
      }
      await view.click('人工接手並停止本機 AI')
      await view.click('確認接手')
      await settle()
      assert.match(view.text(), /已清除/)
      assert.doesNotMatch(view.text(), /原文|初判|開發摘要|接手/)
    }
  }
})

test('U7 本機接手重讀當期權限與強版本，只送一次 takeover，保留原站流程', async () => {
  const { useBoard } = await import('./src/unified/board.ts')
  const row = { ...external, allowedActions: ['takeover', 'close'], version: '1' }
  for (const change of [null, { version: '2' }, { allowedActions: [] }, { sourceState: 'closed' },
    { control: 'manual_takeover' }, { sourceRevision: 'r2' }, 'weak']) {
    const writes = []
    const board = useBoard({ signal, page: 'tickets', workspace: { roles: ['developer'] },
      request: async (url, opts) => {
        if (url === path) return { data: { ...row, ...change }, etag: change === 'weak' ? 'W/"v"' : '"fresh"' }
        writes.push([url, opts.method, opts.body, opts.match, opts.expected])
        return { data: { ticketId, state: 'stopping', operationId: crypto.randomUUID() } }
      },
    }, async () => {}, assert.fail)
    assert.equal(board.externalTakeover(external), undefined)
    await board.externalTakeover(row).props.onClick({ currentTarget: {} })
    const confirm = board.drawer().children[0].children.at(-1).children.at(-1)
    await Promise.all([confirm.props.onClick(), confirm.props.onClick()])
    assert.deepEqual(writes, change ? [] : [[path + '/actions', 'POST', { action: 'takeover' }, '"fresh"', 202]])
    if (!change) assert.match(board.notice.value, /AI 停止中/)
  }
})
