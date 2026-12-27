import assert from 'node:assert/strict'
import test from 'node:test'
import { createRenderer, h, nextTick } from 'vue'
import { ApiError } from './src/unified/api.ts'
import { Review } from './src/unified/review.ts'

const ticketId = crypto.randomUUID(), workspaceId = crypto.randomUUID()
const actions = ['approve', 'reject', 'request_changes']
const plan = {
  planId: crypto.randomUUID(), planRevision: '2', policyRevision: '3', inputRevision: 'i4',
  bases: [{ repositoryId: crypto.randomUUID(), revision: 'abc' }], risk: 'R3',
  summary: '調整權限', evidence: ['合成紀錄', '獨立審查'], impact: '影響群組', actions,
}
const ticket = {
  ticketId, sourceState: 'open', control: 'active', inputRevision: 'i4', sourceRevision: '5',
  round: 1, controlVersion: 2, allowedActions: actions, review: plan,
}

function mount(t, { kind = 'human', roles = ['reviewer'], detail = ticket, read, write } = {}) {
  const node = (text = '') => ({ text, children: [] })
  const root = node(), calls = [], events = [], controller = new AbortController()
  const renderer = createRenderer({
    createElement: tag => ({ ...node(), tag }), createText: node, createComment: node,
    setElementText(el, text) { el.text = text },
    patchProp(el, key, _, value) { el[key] = value },
    insert(el, parent, anchor) {
      el.parent = parent
      parent.children.splice(anchor ? parent.children.indexOf(anchor) : parent.children.length, 0, el)
    },
    remove(el) { const list = el.parent.children; list.splice(list.indexOf(el), 1) },
    parentNode: el => el.parent,
    nextSibling(el) { const list = el.parent.children; return list[list.indexOf(el) + 1] },
  })
  const signal = controller.signal
  async function request(path, options) {
    calls.push([path, options])
    if (options.method === 'POST') return write ? write() : { data: { ticketId, resourceId: plan.planId } }
    return read ? read() : { data: detail, etag: '"v1"' }
  }
  renderer.render(h(Review, {
    ctx: { signal, principal: { kind }, workspace: { workspaceId, roles, state: 'active' }, request },
    ticket: detail, signal, etag: '"v1"', workbench: { workspaceId },
    onEditing: v => events.push(v), onDenied: () => events.push('denied'), onReload: () => events.push('reload'),
  }), root)
  t.after(() => renderer.render(null, root))
  const all = el => [el, ...el.children.flatMap(all)]
  const find = text => all(root).find(el => el.text === text)
  async function expand() {
    find('展開風險依據與決策影響').onClick()
    await nextTick()
    all(root).find(el => el.tag === 'textarea').onInput({ target: { value: '  合成理由  ' } })
    await nextTick()
  }
  return { find, expand, events, calls, controller }
}

for (const [label, action] of [['核准', 'approve'], ['拒絕', 'reject'], ['要求修改', 'request_changes']]) {
  test(label + '須先展開，再重讀並一次送出完整版本', async t => {
    const { find, expand, calls, events } = mount(t)
    assert.equal(find(label), undefined)
    await expand()
    assert.ok(find('合成紀錄') && find('影響群組'))
    const send = find(label).onClick
    await Promise.all([send(), send()])
    assert.deepEqual(calls.map(([path]) => path), ['/tickets/' + ticketId, '/tickets/' + ticketId + '/actions'])
    const { planId, planRevision, inputRevision, policyRevision, bases } = plan
    const post = calls[1][1]
    assert.equal(post.match, '"v1"')
    assert.deepEqual(post.body, { action, planId, planRevision, inputRevision, policyRevision, bases, reason: '合成理由' })
    assert.deepEqual(events, [true, false, 'reload'])
  })
}

test('限真人審查者，R4 或缺少工單授權不顯示核准', async t => {
  for (const opts of [{ kind: 'service' }, { roles: ['developer'] }])
    assert.equal(mount(t, opts).find('待審查方案'), undefined)
  for (const detail of [{ ...ticket, review: { ...plan, risk: 'R4' } }, { ...ticket, allowedActions: ['reject'] }]) {
    const ui = mount(t, { detail })
    await ui.expand()
    assert.equal(ui.find('核准'), undefined)
    assert.ok(ui.find('拒絕'))
  }
})

test('重讀後版本、基準、授權或控制改變即阻擋寫入', async t => {
  for (const data of [{ ...ticket, review: { ...plan, bases: [] } }, { ...ticket, allowedActions: [] },
    { ...ticket, control: 'manual_takeover' }, ticket]) {
    const ui = mount(t, { read: () => ({ data, etag: data === ticket ? '"v2"' : '"v1"' }) })
    await ui.expand()
    await ui.find('核准').onClick()
    assert.equal(ui.calls.length, 1)
    assert.deepEqual(ui.events, [true, false, 'reload'])
  }
})

test('403、412 與錯單收據清除舊操作且不重送', async t => {
  for (const status of [403, 412, 202]) {
    const ui = mount(t, { write() {
      if (status === 202) return { data: { ticketId, resourceId: ticketId } }
      throw new ApiError(status)
    } })
    await ui.expand()
    const send = ui.find('拒絕').onClick
    await send()
    await send()
    assert.equal(ui.calls.length, 2)
    assert.equal(ui.find('合成紀錄'), undefined)
    assert.deepEqual(ui.events, [true, false, status === 412 ? 'reload' : 'denied'])
  }
})

test('重讀期間離開不送決策', async t => {
  const ui = mount(t)
  await ui.expand()
  const pending = ui.find('核准').onClick()
  ui.controller.abort()
  await pending
  assert.equal(ui.calls.length, 1)
  assert.deepEqual(ui.events, [true, false])
})
