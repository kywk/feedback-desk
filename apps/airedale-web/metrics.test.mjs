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
const { Metrics } = await import('./src/unified/metrics.ts')
hooks.deregister()

const metric = (name, value, unit = 'ratio', group = 'all', coverage = null) =>
  ({ name, value, unit, group, numerator: value == null ? null : value * 4, denominator: 4, coverage })

async function mount(t, metrics, { filter, roles = ['viewer'], zone = 'Asia/Taipei', respond } = {}) {
  const node = (text = '') => ({ text, children: [] })
  const root = node(), calls = [], controller = new AbortController()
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
  const ids = { workspaceId: crypto.randomUUID(), organizationId: crypto.randomUUID() }
  const ctx = {
    page: 'metrics', allowed: new Set(['metrics']), workspace: { ...ids, roles, state: 'active' },
    principal: { ...ids, userId: crypto.randomUUID(), kind: 'human' }, signal: controller.signal, filter,
    request(path, { signal }) {
      assert.match(path, /^\/reports\?/)
      const query = Object.fromEntries(new URLSearchParams(path.split('?')[1]))
      calls.push({ query, signal })
      const result = { data: { from: query.from, until: query.until, timeZone: zone, metrics } }
      return respond ? respond(result, calls.length) : result
    },
  }
  renderer.render(h(Metrics, { ctx }), root)
  t.after(() => renderer.render(null, root))
  await settle()
  const all = (el = root) => [el, ...el.children.flatMap(all)]
  const tags = tag => all().filter(el => el.tag === tag)
  const text = (el = root) => all(el).map(n => n.text).join(' ')
  const input = (i, value) => tags('input')[i].onInput({ target: { value } })
  async function submit() {
    tags('form')[0].onSubmit({ preventDefault() {} })
    await settle()
  }
  return { calls, controller, text, tags, submit, input }
}

test('separate AI answer, confirmation and expiry with accessible ratios and distributions', async t => {
  const ui = await mount(t, [
    metric('auto_answer_rate', 0.75), metric('resolution_rate', 0.25),
    metric('expired', 2, 'count'), metric('confirmed', 1, 'count'),
    metric('distribution', 0.5, 'ratio', 'product:合成產品'),
    metric('distribution', 0.5, 'ratio', 'severity:unknown'),
    metric('distribution', 0.5, 'ratio', 'type:合成類別'),
    { ...metric('triage_rate', null), numerator: 0, denominator: 0 },
  ])
  const rows = ui.tags('tr').map(ui.text)
  for (const pattern of [/逾期結案 +2/, /報案人確認解決 +1/, /自動發布解答率 +75% +3 \/ 4/,
    /確認解決率 +25%/, /初判率 +無資料 +0 \/ 0/, /合成產品 +50%/, /未分類 +50%/, /合成類別 +50%/])
    assert.ok(rows.some(row => pattern.test(row)), String(pattern))
  assert.equal(ui.tags('table').length, 5)
  assert.ok(ui.tags('table').every(el => el['aria-label']))
  assert.equal(ui.tags('th').filter(el => el.scope === 'row').length, 8)
  assert.equal(ui.tags('span').filter(el => el['aria-hidden']).length, 5)
})

test('usage preserves missing values, partial coverage, known zero and currency groups', async t => {
  const ui = await mount(t, [
    metric('new', 1, 'count'), metric('cost', 0, 'USD', 'currency:USD', 0.5),
    metric('cost_per_case', 0.000001, 'TWD', 'currency:TWD', 0.5),
    metric('tokens', null, 'tokens', 'all', 0), metric('cost_coverage', 0.5),
  ], { filter: 'usage' })
  assert.equal(ui.tags('table')[0]['aria-label'], 'AI 執行與成本')
  assert.match(ui.text(), /模型費用（USD） +0 +0 \/ 4 +50%/)
  assert.match(ui.text(), /每案已知成本（TWD） +0.000001/)
  assert.match(ui.text(), /Token 用量 +無資料 +— \/ 4 +0%/)
})

test('workspace time range checks order and daylight saving gap before submission', async t => {
  const ui = await mount(t, [], { zone: 'America/New_York' })
  assert.equal(ui.calls[0].query.includeSdlc, 'true')
  assert.match(ui.text(), /此期間無資料/)
  ui.input(0, '2026-03-08T02:30')
  ui.input(1, '2026-03-09T00:00')
  await ui.submit()
  assert.equal(ui.calls.length, 1)
  ui.input(0, '2026-03-09T00:00')
  await ui.submit()
  assert.equal(ui.calls.length, 1)
  ui.input(0, '2026-03-08T00:00')
  await ui.submit()
  assert.deepEqual(ui.calls[1].query, { from: '2026-03-08T05:00:00.000Z', until: '2026-03-09T04:00:00.000Z', includeSdlc: 'true' })
})

test('admin alone cannot read, denial clears earlier rows and never retries', async t => {
  const denied = await mount(t, [], { roles: ['workspace_admin'] })
  assert.equal(denied.calls.length, 0)
  const ui = await mount(t, [metric('new', 5, 'count')], {
    respond(result, n) { if (n > 1) throw new ApiError(403); return result },
  })
  assert.equal(ui.tags('table').length, 1)
  await ui.submit()
  assert.equal(ui.tags('table').length, 0)
  assert.match(ui.text(), /無法存取/)
  assert.equal(ui.calls.length, 2)
})

test('abort discards a late workspace reply', async t => {
  let finish
  const ui = await mount(t, [metric('new', 6, 'count')], {
    respond: result => new Promise(resolve => { finish = () => resolve(result) }),
  })
  ui.controller.abort()
  assert.ok(ui.calls[0].signal.aborted)
  finish()
  await settle()
  assert.equal(ui.tags('table').length, 0)
})

test('rejects a mismatched report period and clears a loaded report on abort', async t => {
  const ui = await mount(t, [metric('repair_success_rate', 0.5)], {
    respond(result, n) {
      if (n === 1) result.data.until = result.data.from
      return result
    },
  })
  assert.equal(ui.tags('table').length, 0)
  assert.match(ui.text(), /無法讀取/)
  await ui.submit()
  const { from, until } = ui.calls[1].query
  assert.deepEqual(ui.tags('time').map(el => el.datetime), [from, until])
  assert.match(ui.text(), /修復成功率 +50%/)
  ui.controller.abort()
  await settle()
  assert.equal(ui.tags('table').length, 0)
})
