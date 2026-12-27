import assert from 'node:assert/strict'
import test from 'node:test'
import { setImmediate as settle } from 'node:timers/promises'
import { createRenderer, h, reactive } from 'vue'
import { ApiError } from './src/unified/api.ts'
import { Human } from './src/unified/human.ts'
import { permitted, prepare } from './src/unified/thread-data.ts'

const id = () => crypto.randomUUID()
const ticketId = id()
const path = '/tickets/' + ticketId
const ticket = {
  ticketId, control: 'manual_takeover', progress: 'manual', sourceKind: 'builtin', sourceState: 'open',
  inputRevision: 'i2', round: 1, tasks: [], allowedActions: ['assign', 'reply', 'takeover', 'return_ai'],
}
const suggestion = { kind: 'draft', method: 'local_rules', inputRevision: 'i2', body: '合成建議' }
const receipt = { operationId: id(), ticketId, state: 'accepted' }

function mount(t, request, changes = {}, capabilities = ['takeover', 'comment', 'analyze']) {
  const make = text => ({ text, children: [], props: {}, showModal() {} })
  const root = make('')
  const host = createRenderer({
    createElement: tag => ({ ...make(''), tag }), createText: make, createComment: () => make(''),
    setText(el, text) { el.text = text }, setElementText(el, text) { el.text = text },
    patchProp(el, key, _, value) { el.props[key] = value },
    insert(el, parent, before) {
      el.parent = parent
      parent.children.splice(before ? parent.children.indexOf(before) : parent.children.length, 0, el)
    },
    remove(el) { const list = el.parent.children; list.splice(list.indexOf(el), 1) },
    parentNode: el => el.parent,
    nextSibling(el) { const list = el.parent.children; return list[list.indexOf(el) + 1] },
  })
  const events = []
  const controller = new AbortController()
  const scope = { workspaceId: id(), organizationId: id() }
  const current = reactive({ ...ticket, ...changes })
  host.render(h(Human, {
    ticket: current, etag: '"v"', signal: controller.signal, workbench: { ...scope, capabilities },
    ctx: { request, signal: controller.signal, principal: { ...scope, kind: 'human' },
      workspace: { ...scope, roles: ['developer'], state: 'active' } },
    onEditing: value => events.push(value), onReload: () => events.push('reload'), onDenied: () => events.push('denied'),
  }), root)
  t.after(() => host.render(null, root))
  const walk = el => [el, ...el.children.flatMap(walk)]
  return {
    current, controller, events, text: () => walk(root).map(el => el.text).join(''),
    button: label => walk(root).find(el => el.tag === 'button' && el.text === label),
    click(label) { return this.button(label).props.onClick() },
    input: value => walk(root).find(el => el.tag === 'textarea').props.onInput({ target: { value } }),
  }
}

test('指派不解鎖，交回須有授權、停止與釋放證明，報案人要求人工時不得直接交回', async () => {
  const stopped = { state: 'stopped', blocked: true, stopReceiptId: id(), releaseReceiptId: id() }
  const can = changes => permitted({ ...ticket, ...changes }, true, { kind: 'return_ai' })
  for (const task of [{ state: 'running' }, { state: 'queued' }, { state: 'stopping' }, { state: 'reconciling' },
    { state: 'failed' }, { ...stopped, blocked: false }, { ...stopped, releaseReceiptId: stopped.stopReceiptId }])
    assert.equal(can({ tasks: [stopped, task] }), false)
  assert.ok(can({ tasks: [stopped] }))
  assert.ok(!can({ control: 'awaiting_human' }))
  assert.ok(!can({ allowedActions: ['assign'] }))
  const assigneeId = id()
  const assigned = { ...ticket, control: 'awaiting_human', allowedActions: ['assign', 'takeover'] }
  await prepare(async (_, options) => {
    assert.deepEqual(options.body, { action: 'assign', assigneeId })
    return { data: receipt }
  }, assigned, true, '"v"', { kind: 'assign' }, { assigneeId }, new AbortController().signal)()
  assert.ok(!permitted(assigned, true, { kind: 'guide' }))
})

test('暫停、內部指導和交回須明確確認，沿用工單版本且防重送', async t => {
  for (const [control, action, label] of [
    ['active', 'pause', '暫停自動作業'], ['awaiting_human', 'guide', '指導 AI'], ['paused', 'return_ai', '交回 AI'],
  ]) {
    const calls = []
    const view = mount(t, async (url, opts) => { calls.push([url, opts]); return { data: receipt } },
      { control, allowedActions: [action] })
    view.click(label)
    await settle()
    if (action === 'guide') view.input('核對權限')
    assert.equal(calls.length, 0)
    view.click('確認' + label)
    view.click('確認' + label)
    await settle()
    assert.equal(calls.length, 1)
    const [[url, opts]] = calls
    assert.equal(url, path + '/actions')
    assert.equal(opts.match, '"v"')
    assert.ok(opts.key)
    assert.deepEqual(opts.body, action === 'guide' ? { action, body: '核對權限' } : { action })
    assert.deepEqual(view.events, [true, false, 'reload'])
  }
})

test('無 AI 派工能力仍可用本機規則，採用並編修只存團隊草稿', async t => {
  const calls = []
  const view = mount(t, async (url, opts) => {
    calls.push([url, opts.body, opts.match])
    return { data: url.endsWith('/assist') ? { ...suggestion, ...opts.body } : { operationId: id(), state: 'recorded' } }
  }, {}, ['takeover', 'comment'])
  assert.equal(view.button('交回 AI'), undefined)
  view.click('分析案件')
  await settle()
  assert.match(view.text(), /本機規則.*合成建議/)
  view.click('關閉')
  await settle()
  view.click('草擬回覆')
  await settle()
  view.click('採用並編修')
  await settle()
  view.input('人工修訂')
  view.click('儲存團隊草稿')
  await settle()
  assert.deepEqual(calls, [
    [path + '/assist', { kind: 'analysis' }, '"v"'], [path + '/assist', { kind: 'draft' }, '"v"'],
    [path + '/drafts', { body: '人工修訂', attachmentIds: [] }, '"v"'],
  ])
  assert.equal(view.events.at(-1), 'reload')
})

test('失權、版本過期或來源不符時清空，忽略中止後的回應', async t => {
  for (const error of [403, 412, 'revision', 'method', 'abort', 'change']) {
    const view = mount(t, async () => {
      if (typeof error === 'number') throw new ApiError(error)
      const data = { ...suggestion }
      if (error === 'revision') data.inputRevision = 'i1'
      if (error === 'method') data.method = 'other'
      return { data }
    })
    view.click('草擬回覆')
    if (error === 'abort') view.controller.abort()
    if (error === 'change') view.current.inputRevision = 'i3'
    await settle()
    assert.equal(view.text(), '')
    assert.deepEqual(view.events, ['abort', 'change'].includes(error) ? [true, false] : [true, false, error === 403 ? 'denied' : 'reload'])
  }
})

test('採用中撤權即清除內容，舊按鈕無法儲存', async t => {
  let calls = 0
  const view = mount(t, async () => { calls++; return { data: suggestion } })
  view.click('草擬回覆')
  await settle()
  view.click('採用並編修')
  await settle()
  view.input('合成私稿')
  const save = view.button('儲存團隊草稿').props.onClick
  view.current.allowedActions = []
  await save()
  await settle()
  assert.equal(view.text(), '')
  assert.equal(calls, 1)
  assert.deepEqual(view.events, [true, false])
})

test('失權或過期時丟棄已編修草稿，不重送', async t => {
  for (const status of [403, 412]) {
    const calls = []
    const view = mount(t, async url => {
      calls.push(url)
      if (url.endsWith('/assist')) return { data: suggestion }
      throw new ApiError(status)
    })
    view.click('草擬回覆')
    await settle()
    view.click('採用並編修')
    await settle()
    view.input('合成編修')
    await view.click('儲存團隊草稿')
    await settle()
    assert.equal(view.text(), '')
    assert.deepEqual(calls, [path + '/assist', path + '/drafts'])
    assert.deepEqual(view.events, [true, false, status === 403 ? 'denied' : 'reload'])
  }
})
