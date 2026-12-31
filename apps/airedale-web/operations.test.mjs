import assert from 'node:assert/strict'
import { randomUUIDv7 as uuid } from 'node:crypto'
import { registerHooks } from 'node:module'
import test from 'node:test'
import { setImmediate as settle } from 'node:timers/promises'
import { mount } from './test-renderer.mjs'
import { sample } from './run-fixture.mjs'
import { locale } from './src/locale.ts'
import { ApiError } from './src/unified/api.ts'
import { Notifications } from './src/unified/notifications.ts'
import { permitted } from './src/unified/routes.ts'

const hooks = registerHooks({ load(url, context, next) {
  if (url.endsWith('.css')) return { format: 'module', source: '', shortCircuit: true }
  return next(url, context)
} })
const { Metrics } = await import('./src/unified/metrics.ts')
hooks.deregister()

function context(roles, page) {
  const controller = new AbortController(), nav = []
  const workspace = { workspaceId: uuid(), organizationId: uuid(), state: 'active', roles }
  return { workspace, page, principal: { ...workspace, userId: uuid(), kind: 'human' }, allowed: permitted(roles, false),
    controller, signal: controller.signal, workspaceAdmin: roles.includes('workspace_admin'), nav, go: (...args) => nav.push(args) }
}

async function notifications(t, roles = ['reporter'], intercept = () => {}) {
  const ctx = context(roles, 'profile'), calls = [], first = uuid(), second = uuid()
  const workspace = { topics: ['decision'], channels: ['in_app'], minimumImportance: 'important',
    mutedUntil: null, mergeSeconds: 5, escalateAfterSeconds: null }
  const prefs = { workspace, personal: null, effective: workspace, revision: 1, canEditWorkspace: true, externalEnabled: false }
  const events = [uuid(), uuid()], now = new Date().toISOString()
  const receipt = { operationId: uuid(), receiptId: uuid(), eventId: uuid(), state: 'recorded' }
  ctx.request = async (path, options) => {
    calls.push({ path, ...options })
    const result = intercept(path, options, prefs, receipt)
    if (result) return result
    if (path.startsWith('/inbox?')) {
      const cursor = new URLSearchParams(path.split('?')[1]).get('cursor')
      return { data: { items: [{ ticketId: cursor ? second : first, notificationId: uuid(), occurredAt: now, escalated: true,
        escalatedAt: now, topic: 'decision', importance: 'critical', sourceEventIds: events }], nextCursor: cursor ? undefined : 'a&b' } }
    }
    assert.equal(path, '/notification-preferences')
    if (options.method === 'PUT') {
      const { scope, policy } = options.body
      prefs[scope] = policy
      prefs.effective = prefs.personal ?? prefs.workspace
      return { data: { versionId: uuid(), revision: ++prefs.revision, receipt } }
    }
    return { data: structuredClone(prefs), etag: '"' + prefs.revision + '"' }
  }
  const ui = mount(t, Notifications, { ctx })
  await settle()
  return { ...ui, ctx, calls, prefs, first, second, events, receipt, writes: () => calls.filter(c => c.method === 'PUT') }
}
const change = (node, value) => node.props.onChange({ target: { value, checked: value } })
const check = (ui, n, on) => change(ui.nodes('input').filter(el => el.props.type === 'checkbox')[n], on)

test('D12 personal replacement, mandatory inbox, locale switch, strong versions and inheritance', async t => {
  const ui = await notifications(t)
  assert.equal(ui.nodes('select').length, 0)
  check(ui, 0, false)
  await settle()
  assert.equal(ui.node('select').props['aria-label'], '最低重要度')
  assert.equal(ui.nodes('input')[1].props.disabled, true)
  check(ui, 2, true)
  change(ui.node('select'), 'critical')
  const [merge, escalation] = ui.nodes('input').filter(n => n.props.type === 'number')
  merge.props.onInput({ target: { value: '0', valueAsNumber: 0 } })
  escalation.props.onInput({ target: { value: '19', valueAsNumber: 19 } })
  change(ui.nodes('input').find(n => n.props.type === 'datetime-local'), '2030-02-10T12:00')
  locale.value = 'en'
  t.after(() => { locale.value = 'zh-TW' })
  await settle()
  assert.equal(ui.node('select').props.value, 'critical')
  assert.match(ui.text(), /External delivery is off/)
  await ui.click('Save notification preferences')
  await settle()
  const [write] = ui.writes()
  assert.deepEqual(write.body, { scope: 'personal', policy: { topics: ['decision'], channels: ['in_app', 'email'],
    minimumImportance: 'critical', mergeSeconds: 0, escalateAfterSeconds: 19, mutedUntil: new Date('2030-02-10T12:00').toISOString() } })
  assert.equal(write.match, '"1"')
  assert.ok(write.key)
  assert.ok(ui.text().includes(ui.receipt.receiptId))
  check(ui, 0, true)
  await settle()
  await ui.click('Save notification preferences')
  const next = ui.writes()[1]
  assert.deepEqual(next.body, { scope: 'personal', policy: null })
  assert.equal(next.match, '"2"')
  assert.notEqual(next.key, write.key)
})

test('D12 workspace requires both grants and a fresh strong ETag, stale input is cleared', async t => {
  const ui = await notifications(t, ['workspace_admin'])
  assert.doesNotMatch(ui.text(), /開啟原單/)
  change(ui.node('select'), 'workspace')
  await settle()
  check(ui, 2, true)
  await ui.click('儲存通知偏好')
  await settle()
  assert.equal(ui.writes()[0].body.scope, 'workspace')
  ui.prefs.revision++
  await ui.click('儲存通知偏好')
  await settle()
  assert.equal(ui.writes().length, 1)
  assert.match(ui.text(), /設定已變更/)
  assert.equal(ui.nodes('input').length, 0)
  ui.prefs.canEditWorkspace = false
  ui.click('重新讀取')
  await settle()
  assert.equal(ui.nodes('select').length, 0)
  const weak = await notifications(t, ['developer'], (path, _, data) =>
    path === '/notification-preferences' && { data, etag: 'W/"v"' })
  assert.equal(weak.nodes('input').length, 0)
})

test('D12 lost response never uses operation key as receipt ID, incomplete receipt uses original operation', async t => {
  for (const lost of [true, false]) {
    const ui = await notifications(t, ['developer'], (path, options, prefs, receipt) => {
      if (options.method === 'PUT') {
        if (lost) throw new TypeError()
        return { data: { receipt } }
      }
      if (path.startsWith('/operations/')) return { data: { ...receipt, action: 'setNotificationPreferences' } }
    })
    check(ui, 0, false)
    await settle()
    await ui.click('儲存通知偏好')
    await settle()
    assert.match(ui.text(), /結果不明/)
    assert.equal(ui.nodes('input').length, 0)
    ui.click('查核儲存結果')
    await settle()
    assert.equal(ui.writes().length, 1)
    assert.deepEqual(ui.calls.filter(c => c.path.startsWith('/operations/')).map(c => c.path),
      lost ? [] : ['/operations/' + ui.receipt.operationId])
    assert.match(ui.text(), lost ? /已重讀/ : /已儲存/)
  }
})

test('D12 inbox follows opaque cursors, resolves by role, clears on revocation and drops late replies', async t => {
  let deny = false
  const ui = await notifications(t, ['reporter'], () => { if (deny) throw new ApiError(403) })
  for (const event of ui.events) assert.ok(ui.text().includes(event))
  assert.match(ui.text(), /已升級/)
  await ui.click('下一頁')
  await settle()
  assert.match(ui.calls.at(-1).path, /cursor=a%26b/)
  assert.ok(!ui.text().includes(ui.first))
  ui.click('開啟原單')
  assert.deepEqual(ui.ctx.nav, [['reports', undefined, ui.second]])
  deny = true
  await ui.click('上一頁')
  await settle()
  assert.match(ui.text(), /無法存取/)
  assert.ok(!ui.text().includes(ui.second))
  let finish
  const late = await notifications(t, ['viewer'], path => path.startsWith('/inbox') && new Promise(r => { finish = r }))
  late.ctx.controller.abort()
  finish({ data: { items: [] } })
  await settle()
  assert.equal(late.nodes('input').length, 0)
})

async function dashboard(t, roles) {
  const ctx = context(roles, 'metrics')
  const { data, runId, run } = sample(ctx.workspace.workspaceId, ctx.principal.userId)
  const { ticket, current } = run.context
  const target = { ticketId: ticket.ticketId, workItemId: current.workItemId, runId, reason: 'stalled', since: current.visit.enteredAt }
  const metric = { section: 'delivery', name: 'closed', definition: 'source closures', numerator: 3, denominator: 1, value: 3, unit: 'count' }
  const sdlc = { current: [target], asOf: target.since, metrics: [metric,
    { ...metric, section: 'quality', name: 'acceptance_passed', definition: 'explicit only', numerator: 1, value: 1 },
    { ...metric, section: 'quality', name: 'acceptance_rate', definition: 'no samples', unit: 'ratio', numerator: null, denominator: 0, value: null },
    { ...metric, section: 'knowledge', name: 'skill_success_rate', groupId: 'skill-v7', unit: 'ratio', numerator: 1, denominator: 2, value: 0.5 }],
    costs: [{ currency: 'USD', known: 1, unknown: 1, knownMicros: 0, totalMicros: null, coverage: 0.5 },
      { currency: 'TWD', known: 0, unknown: 0, knownMicros: null, totalMicros: null, coverage: null },
      { currency: 'EUR', known: 1, unknown: 0, knownMicros: 1, totalMicros: 1, coverage: 1 }] }
  ctx.request = async path => {
    if (path === '/work-items/' + current.workItemId) return { data: { workspaceId: ctx.workspace.workspaceId, ticket, current } }
    if (path === '/runs/' + runId) return { data }
    return { data: { ...Object.fromEntries(new URLSearchParams(path.split('?')[1])), timeZone: 'UTC', metrics: [], sdlc } }
  }
  const ui = mount(t, Metrics, { ctx })
  await settle()
  const tabs = ui.nodes('button').filter(b => b.props.role === 'tab')
  return { ...ui, ctx, target, data, latestEvidenceId: data.latestEvidenceId, tabs, tab: async i => { tabs[i].props.onClick(); await settle() } }
}

test('V28 six sections, definitions, group, known zero, absent denominator and separate current links', async t => {
  const ui = await dashboard(t, ['viewer'])
  assert.equal(ui.tabs.length, 6)
  assert.match(ui.text(), /來源結案3.*3 \/ 1.*source closures/)
  assert.doesNotMatch(ui.text(), /查閱執行詳情/)
  ui.click('開啟原單')
  await ui.click('開啟工作項目')
  assert.deepEqual(ui.ctx.nav, [['tickets', undefined, ui.target.ticketId], ['board', undefined, ui.target.workItemId]])
  await ui.tab(3)
  assert.match(ui.text(), /涵蓋率50%已知小計0 USD費用總額未知/)
  assert.match(ui.text(), /涵蓋率無資料已知小計未知費用總額未知/)
  assert.match(ui.text(), /費用總額0.000001 EUR/)
  await ui.tab(4)
  assert.match(ui.text(), /驗收通過1.*explicit only.*驗收通過率無資料.*未知 \/ 0/)
  assert.doesNotMatch(ui.text(), /source closures/)
  await ui.tab(5)
  assert.match(ui.text(), /50%.*1 \/ 2.*skill-v7/)
})

test('V28 rechecks run and ticket binding, drops report on mismatch', async t => {
  const ui = await dashboard(t, ['reviewer'])
  await ui.click('查閱執行詳情')
  await settle()
  assert.ok(ui.text().includes(ui.latestEvidenceId))
  ui.click('收起詳情')
  await settle()
  ui.data.run.context.ticket.ticketId = uuid()
  await ui.click('查閱執行詳情')
  await settle()
  assert.match(ui.text(), /無法存取/)
  assert.ok(!ui.text().includes(ui.target.ticketId))
})
