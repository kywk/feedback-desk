import assert from 'node:assert/strict'
import test from 'node:test'
import { setImmediate as settle } from 'node:timers/promises'
import { mount } from './test-renderer.mjs'
import { sample } from './run-fixture.mjs'
import { actions, control, originOf, readRun, validate } from './src/unified/run-data.ts'
import { policyError } from './src/unified/run-policy.ts'
import { describe } from './src/unified/run-view.ts'
import { RunCenter } from './src/unified/run-center.ts'
import { ApiError } from './src/unified/api.ts'

function scenario() {
  const x = sample(), { workspaceId } = x.summary
  const scope = new AbortController(), calls = []
  const snapshot = { data: x.data, etag: '"run"' }
  const ctx = { page: 'tasks', signal: scope.signal, allowed: new Set(['tasks', 'board']),
    principal: { kind: 'human', workspaceId, userId: x.voter }, workspace: { workspaceId, roles: ['developer'], state: 'active' },
    async request(path, opts) {
      calls.push({ path, ...opts })
      if (path === '/runs') return { data: x.list }
      if (path === '/runs/' + x.runId) return structuredClone(snapshot)
      if (path === '/decisions/' + x.summary.ref.decisionId) return { data: x.detail, etag: '"d"' }
      if (path === '/work-items/' + x.item.current.workItemId) return { data: x.item, etag: '"i"' }
      if (path === '/runs/' + x.runId + '/actions') return { data: { run: x.run, receipt: x.receipt } }
      assert.fail(path)
    } }
  return { ...x, ctx, scope, calls, snapshot }
}

test('D08 心跳不計進展，政策須完整且查證窗早於短租期', () => {
  const { data: { events, policy } } = sample()
  assert.equal(policyError(policy), '')
  for (const patch of [{ leaseSeconds: 90 }, { warnSeconds: 1200 }, { sameErrorLimit: 0 }, { toolLimit: undefined },
    { costLimitMicros: -1 }, { maxRetries: 1.5 }]) assert.ok(policyError({ ...policy, ...patch }))
  assert.match(describe(events[0]), /有效進展/)
  assert.match(describe({ ...events[0], effectiveProgress: false }), /未計入進展/)
  assert.match(describe(events[1]), /心跳/)
  assert.match(describe(events[2]), /重啟對帳/)
})

test('D09 僅核銷同一次嘗試且三份收據齊全可重派', () => {
  const { run, runId, reservation: { attemptId } } = sample()
  run.allowedActions = ['pause', 'stop', 'reassign', 'reconcile']
  for (const state of ['sent_unknown', 'probing', 'verifying', 'stopping', 'pending'])
    assert.deepEqual(actions({ ...run, state }), ['reconcile'])
  const stop = { state: 'stopped', runId, attemptId, stopReceiptId: crypto.randomUUID(),
    releaseReceiptId: crypto.randomUUID(), reconciliationId: crypto.randomUUID() }
  Object.assign(run, { state: 'released', stop })
  assert.deepEqual(actions(run), ['reassign'])
  for (const key of Object.keys(stop)) assert.deepEqual(actions({ ...run, stop: { ...stop, [key]: undefined } }), [])
  assert.throws(() => validate({ ...run, stop: { ...stop, attemptId: crypto.randomUUID() } }), { status: 403 })
  assert.deepEqual(actions({ ...run, allowedActions: [] }), [])
})

test('D09 重驗執行後僅送意圖與完整預期版本，每次使用新鍵', async () => {
  const { ctx, calls, snapshot, run, runId, receipt } = scenario()
  for (const action of ['pause', 'stop']) {
    assert.deepEqual(await control(ctx, snapshot, action, ctx.signal), receipt)
    const req = calls.at(-1)
    assert.equal(calls.at(-2).path, '/runs/' + runId)
    assert.equal(req.path, '/runs/' + runId + '/actions')
    assert.equal(req.match, snapshot.etag)
    assert.ok(req.key)
    assert.deepEqual(req.body, { synthetic: true, action, attemptId: run.reservation.attemptId, expected: run.context })
  }
  assert.notEqual(calls[1].key, calls[3].key)
})

test('D09 錯誤造訪、版本、弱 ETag、失權與晚到讀取不送寫入', async () => {
  for (const patch of [x => { x.etag = 'W/"old"' }, x => { x.data.run.context.current.visit.visitId = crypto.randomUUID() },
    x => { x.data.run.revision++ }, x => { x.data.run.allowedActions = [] }, x => { x.data.run.context.ticket.controlVersion++ }]) {
    const { ctx, calls, snapshot } = scenario()
    const before = structuredClone(snapshot)
    patch(snapshot)
    await assert.rejects(control(ctx, before, 'pause', ctx.signal))
    assert.ok(!calls.some(x => x.method))
  }
  const { ctx, run, scope } = scenario()
  const loading = readRun(ctx, originOf(run), ctx.signal)
  scope.abort()
  await assert.rejects(loading, { name: 'AbortError' })
})

test('D09 監控至決策保留草稿，Esc 重讀，撤權清除兩側', async t => {
  const { ctx, runId, calls, data, summary } = scenario()
  const ui = mount(t, RunCenter, { ctx })
  const click = async s => { await ui.click(s); await settle() }
  const esc = async () => { ui.node('dialog').props.onCancel({ preventDefault() {} }); await settle() }
  globalThis.window = { scrollY: 0 }
  t.after(() => { delete globalThis.window })
  await settle()
  await click('dba · ' + runId)
  assert.match(ui.text(), /剩餘費用（微單位）未知/)
  assert.ok(ui.text().includes(data.latestEvidenceId))
  await click('查看對應決策')
  await click('檢視證據與決策影響')
  ui.node('textarea').props.onInput({ target: { value: '合成意見' } })
  await esc()
  assert.equal(calls.at(-1).path, '/runs/' + runId)
  await click('查看對應決策')
  await click('檢視證據與決策影響')
  assert.equal(ui.node('textarea').props.value, '合成意見')
  await esc()
  summary.ref.revision++
  ctx.request = async () => { throw new ApiError(403) }
  await click('查看對應決策')
  assert.doesNotMatch(ui.text(), /欄位是否必填|合成意見|dba|有效進展/)
  assert.equal(ui.node('dialog'), undefined)
})

test('D09 遺失回應先按原單查收據再重讀事件，不用無關控制解除封鎖', async t => {
  const { ctx, runId, run, data, calls } = scenario()
  const send = ctx.request, receiptId = crypto.randomUUID(), other = crypto.randomUUID()
  ctx.request = async (path, opts) => {
    if (path === '/tickets/' + run.context.ticket.ticketId + '/receipts') {
      calls.push({ path, ...opts })
      return { data: { items: [runId, other].map(resourceId => ({ ticketId: run.context.ticket.ticketId,
        resourceId, receiptId: resourceId === runId ? receiptId : other })) } }
    }
    const result = await send(path, opts)
    if (opts.method) {
      data.events.push({ revision: ++run.revision, kind: 'control', action: 'pause', recordedAt: run.clock.lastHeartbeatAt })
      throw new Error('synthetic timeout')
    }
    return result
  }
  const { useRunDialog } = await import('./src/unified/run-dialog.ts')
  const dialog = useRunDialog(ctx, ctx.signal, assert.fail, assert.fail)
  const ui = mount(t, { setup: () => () => dialog.render('返回') }, {})
  await dialog.open(originOf(run))
  await ui.click('停止')
  await ui.click('確認停止')
  await settle()
  assert.equal(calls.filter(x => x.method).length, 1)
  assert.match(calls.at(-2).path, /receipts$/)
  assert.equal(calls.at(-1).path, '/runs/' + runId)
  assert.ok(ui.text().includes(receiptId) && !ui.text().includes(other))
  assert.ok(ui.nodes('button').find(x => x.text === '停止').props.disabled)
})

test('D09 待查執行進入決策時，舊的放行權限不可使用', async t => {
  const { ctx, run, runId } = scenario()
  run.state = 'pending'
  run.stop = { runId, attemptId: run.reservation.attemptId, state: 'unknown' }
  globalThis.window = { scrollY: 0 }
  t.after(() => { delete globalThis.window })
  const ui = mount(t, RunCenter, { ctx })
  await settle()
  await ui.click('dba · ' + runId)
  await settle()
  await ui.click('查看對應決策')
  await settle()
  assert.match(ui.text(), /只能查核/)
  assert.ok(!ui.nodes('button').some(n => n.text === '核准'))
})

test('D09 Esc 待清單重驗後才還原原列焦點、捲動及篩選', async t => {
  const { ctx, runId, list } = scenario()
  const restored = []
  globalThis.window = { scrollY: 240, scrollTo: (x, y) => restored.push([x, y]) }
  t.after(() => { delete globalThis.window })
  const ui = mount(t, RunCenter, { ctx })
  await settle()
  ui.node('select').props.onChange({ target: { value: 'running' } })
  await ui.click('dba · ' + runId)
  await settle()
  const late = Promise.withResolvers()
  ctx.request = () => late.promise
  ui.node('h2').parentElement.querySelector = selector => {
    assert.equal(selector, '[data-run-row="' + runId + '"]')
    const row = ui.nodes('button').find(n => n.props['data-run-row'] === runId)
    assert.ok(!row.props.disabled && row.props['aria-pressed'])
    return { focus: opts => restored.push(opts) }
  }
  ui.node('dialog').props.onCancel({ preventDefault() {} })
  await settle()
  assert.deepEqual(restored, [])
  late.resolve({ data: list })
  await settle()
  assert.deepEqual(restored, [{ preventScroll: true }, [0, 240]])
  assert.equal(ui.node('select').props.value, 'running')
})
