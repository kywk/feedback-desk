import assert from 'node:assert/strict'
import { registerHooks } from 'node:module'
import test from 'node:test'
import { setImmediate as settle } from 'node:timers/promises'
import { createRenderer, h } from 'vue'
import { ApiError } from './src/unified/api.ts'

const hooks = registerHooks({
  load(url, context, next) {
    if (url.endsWith('.css')) return { format: 'module', source: '', shortCircuit: true }
    return next(url, context)
  },
})
const { Monitor } = await import('./src/unified/monitor.ts')
hooks.deregister()

const scope = { workspaceId: crypto.randomUUID(), organizationId: crypto.randomUUID() }
const ticketId = crypto.randomUUID(), taskId = crypto.randomUUID(), receiptId = crypto.randomUUID()
const task = { ticketId, taskId, stage: 'analysis', round: 1, attempt: 2, status: { state: 'reconciling' } }
const hidden = 'synthetic-private'
const page = (items, nextCursor = null) => ({ data: { items, nextCursor } })

async function mount(t, request, options = {}) {
  const node = (text = '') => ({ text, children: [] })
  const root = node(), events = [], calls = [], controller = new AbortController()
  const renderer = createRenderer({
    createElement: tag => ({ ...node(), tag }), createText: node, createComment: node,
    setText(el, text) { el.text = text },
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
  const ctx = {
    principal: { ...scope, kind: 'human', userId: crypto.randomUUID() },
    workspace: { ...scope, roles: ['developer'], state: 'active' },
    page: 'tasks', signal: controller.signal, allowed: new Set(['tasks', 'tickets', 'runs', 'metrics']),
    request(path, opts) { calls.push([path, opts]); return request(path) },
    go(...args) { events.push(args) },
    ...options,
  }
  const render = changes => renderer.render(h(Monitor, { ctx: { ...ctx, ...changes } }), root)
  render()
  t.after(() => renderer.render(null, root))
  await settle()
  const all = (el = root) => [el, ...el.children.flatMap(all)]
  const text = () => all().map(el => el.text).join(' ')
  async function click(label) {
    const el = all().find(el => el.tag === 'button' && (el.text || el['aria-label']) === label)
    assert.ok(el && !el.disabled, label)
    el.onClick()
    await settle()
  }
  return { calls, events, controller, render, text, click }
}
const admin = { page: 'runs', workspaceAdmin: true, workspace: { ...scope, state: 'active', roles: ['workspace_admin'] } }

test('依工作區與角色拒絕越權，不發請求', async t => {
  for (const options of [
    { ...admin, page: 'tasks' }, { page: 'runs' }, { ...admin, workspaceAdmin: false },
    { principal: { ...scope, kind: 'service' } }, { allowed: new Set() },
    { principal: { ...scope, kind: 'human', workspaceId: crypto.randomUUID() } },
  ]) {
    const ui = await mount(t, () => page([task]), options)
    assert.equal(ui.calls.length, 0)
    assert.match(ui.text(), /無查看權限/)
  }
})

test('平行任務跨頁篩選，領件、停止與對帳各自有證據，僅查詢', async t => {
  const queued = { ...task, taskId: crypto.randomUUID(), status: { state: 'queued' } }
  const ui = await mount(t, path => {
    if (path === '/tasks') return page([queued], 'a+b')
    if (path === '/tasks?cursor=a%2Bb') return page([task])
    if (path === '/tasks/' + taskId + '/events') return page([{
      attemptId: taskId, eventKey: 'stopping', summary: hidden, stopVerified: true, releaseVerified: false,
    }])
    if (path === '/tickets/' + ticketId + '/jobs') return page([{ jobId: taskId, state: 'leased' }])
    if (path === '/tickets/' + ticketId + '/receipts') return page([{
      ticketId, operationId: taskId, receiptId, state: 'reconciling', actorRef: hidden,
      recovery: { phase: 'sent_unknown', retryAllowed: false },
    }])
    throw new Error(path)
  }, { filter: 'attention' })
  assert.match(ui.text(), /待對帳/)
  assert.ok(!ui.text().includes(queued.taskId))
  await ui.click('全部任務')
  assert.ok(ui.text().includes(queued.taskId) && ui.text().includes(taskId))
  await ui.click('失敗或停滯')
  assert.equal(ui.calls.length, 2)
  await ui.click('執行與收據')
  assert.match(ui.text(), /停止已確認 · 回收未確認/)
  assert.ok(!ui.text().includes(hidden))
  await ui.click('工單佇列')
  assert.match(ui.text(), /已領件/)
  assert.doesNotMatch(ui.text(), /執行中/)
  await ui.click('工單收據')
  assert.ok(ui.text().includes(receiptId) && !ui.text().includes(hidden))
  assert.match(ui.text(), /送件結果未知.*禁止重試/)
  await ui.click('返回任務')
  await ui.click('查看工單')
  assert.deepEqual(ui.events, [['tickets', undefined, ticketId]])
  assert.ok(ui.calls.every(([, opts]) => !opts.method && !opts.body))
})

test('管理紀錄只顯示去敏欄位，未知成本不當零值，試跑分列', async t => {
  const audit = { operationId: taskId, requestId: receiptId, actorRef: hidden, action: hidden, outcome: hidden }
  const meter = { trial: true, attemptId: taskId, unit: 'cost', source: hidden, amount: null, quality: 'unknown' }
  const ui = await mount(t, path => ({
    '/sources': page([{ connectionId: taskId, kind: 'jira', health: 'degraded', webhookUrl: hidden }]),
    '/audit': page([audit]), '/agent-audit': page([{ ...audit, action: 'replaceBudget' }]),
    '/agent-usage': page([meter], 'next'),
    '/agent-usage?cursor=next': page([{ ...meter, trial: false, amount: 0, quality: 'measured', currency: 'TWD' }]),
  })[path], admin)
  assert.match(ui.text(), /部分異常/)
  for (const [tab, pattern] of [['工作區稽核', /其他操作/], ['AI 稽核', /更新預算/], ['AI 用量', /試跑 · 成本 未知/],
    ['下一頁', /正式 · 成本 0 TWD/], ['上一頁', /試跑 · 成本 未知/]]) {
    assert.ok(!ui.text().includes(hidden))
    await ui.click(tab)
    assert.match(ui.text(), pattern)
  }
  await ui.click('查看成本覆蓋率')
  assert.deepEqual(ui.events, [['metrics', 'usage']])
})

test('撤權清空、逾時回應不覆蓋新頁，離開工作區立即移除資料', async t => {
  const pending = Promise.withResolvers()
  let denied = false
  const ui = await mount(t, path => {
    if (path === '/sources') return pending.promise
    if (denied) throw new ApiError(403)
    return page([{ operationId: receiptId, action: 'controlTicket' }])
  }, admin)
  await ui.click('工作區稽核')
  pending.resolve(page([{ connectionId: taskId, health: 'ready' }]))
  await settle()
  assert.ok(ui.text().includes(receiptId) && !ui.text().includes(taskId))
  denied = true
  await ui.click('重新整理')
  assert.ok(!ui.text().includes(receiptId))
  assert.match(ui.text(), /無查看權限/)
  denied = false
  await ui.click('重新整理')
  assert.ok(ui.text().includes(receiptId))
  ui.controller.abort()
  await settle()
  assert.ok(!ui.text().includes(receiptId))
})

test('跨單收據不顯示，重複游標中止且不留下部分計數', async t => {
  const ui = await mount(t, path => {
    if (path === '/runs') return { data: { runs: [], instances: [], queued: [] } }
    if (path === '/tasks') return page([task])
    if (path.endsWith('/events')) return page([])
    return page([{ ticketId: crypto.randomUUID(), receiptId, operationId: taskId, state: 'accepted' }])
  })
  await ui.click('全部任務')
  await ui.click('執行與收據')
  await ui.click('工單收據')
  assert.match(ui.text(), /無法讀取/)
  assert.ok(!ui.text().includes(receiptId) && !ui.text().includes(ticketId))
  const cycle = await mount(t, () => page([task], 'same'), { filter: 'attention' })
  assert.equal(cycle.calls.length, 2)
  assert.match(cycle.text(), /無法讀取/)
  assert.doesNotMatch(cycle.text(), /本頁/)
  assert.ok(!cycle.text().includes(taskId))
})

test('失敗和停止分列，停止需雙收據，執行中不顯示外部參照', async t => {
  const stopReceiptId = crypto.randomUUID(), releaseReceiptId = crypto.randomUUID()
  const ui = await mount(t, () => page([
    { ...task, status: { state: 'failed', receiptId } },
    { ...task, taskId: crypto.randomUUID(), status: { state: 'stopped', stopReceiptId, releaseReceiptId } },
    { ...task, taskId: crypto.randomUUID(), status: { state: 'running', executionRef: hidden, leaseId: hidden } },
  ]), { filter: 'attention' })
  await ui.click('全部任務')
  assert.match(ui.text(), /失敗.*已停止.*執行中/)
  assert.ok([receiptId, stopReceiptId, releaseReceiptId].every(value => ui.text().includes(value)))
  assert.ok(!ui.text().includes(hidden))
  await ui.click('失敗或停滯')
  assert.doesNotMatch(ui.text(), /已停止|執行中/)
  ui.render({ allowed: new Set() })
  await settle()
  assert.ok(!ui.text().includes(receiptId))
})
