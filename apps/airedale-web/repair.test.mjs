import assert from 'node:assert/strict'
import test from 'node:test'
import { setImmediate as settle } from 'node:timers/promises'
import { createRenderer, h } from 'vue'
import { ApiError } from './src/unified/api.ts'
import { Repair } from './src/unified/repair.ts'

function uuid() {
  const value = crypto.randomUUID()
  return value.slice(0, 14) + '7' + value.slice(15)
}
const ticketId = uuid(), planId = uuid(), environmentId = uuid(), workspaceId = uuid(), proofId = uuid()
const deploymentDigest = 'sha256:' + 'a'.repeat(64), evidenceDigest = 'sha256:' + 'b'.repeat(64)
const path = '/tickets/' + ticketId, executedAt = '2026-12-27T08:00:00Z'
const ticket = {
  ticketId, inputRevision: 'i2', sourceRevision: '3', round: 1, controlVersion: 2,
  sourceState: 'open', sourceKind: 'builtin', control: 'active', progress: 'verification',
  allowedActions: ['request_confirmation'],
}
const targets = [2, 1].map(deployOrder => ({
  repositoryId: uuid(), deployOrder, baseCommit: String(deployOrder).repeat(40), ruleVersion: 1, allowedPaths: ['src/main.go'],
}))
const analysis = {
  ticketId, inputRevision: 'i2', sourceRevision: '3',
  plan: { planId, planRevision: '2', targets, scope: '兩個程式庫', strategy: '合成策略', verification: '回歸', acceptance: '人工比對' },
  engineeringSteps: ['analysis', 'plan', 'repair', 'diff', 'qa'].map(stage => ({
    stage, state: 'passed', summary: '合成摘要',
    ...(stage === 'repair' && { proofs: [{ repositoryId: targets[0].repositoryId, status: 'passed', passedChecks: ['合成檢查'], reclaimed: true }] }),
    ...(stage === 'diff' && { verdict: 'pass', findings: ['合成審查'] }),
    ...(stage === 'qa' && { outcome: 'passed', coverage: ['合成範圍'] }),
  })),
}
const deliveries = targets.map(({ repositoryId, deployOrder, baseCommit }) => ({
  planId, repositoryId, deployOrder, baseCommit, headCommit: 'a'.repeat(40), state: 'open', branch: 'repair/demo', mrRef: 'mr-' + deployOrder,
}))
const deployed = {
  planId, environmentId, deploymentDigest, mode: 'inspect', state: 'deployed', invited: false, createdAt: '2026-12-27T07:00:00Z',
  targets: deliveries.map(({ repositoryId, headCommit }) => ({
    repositoryId, headCommit, mergedCommit: 'b'.repeat(40), deployedCommit: 'b'.repeat(40), deployedAt: '2026-12-27T06:00:00Z',
  })),
}
const passed = { ...deployed, mode: 'manual', state: 'passed', proofId, evidenceDigest }
const resolution = { ticketId, inputRevision: 'i2', deliveries, checks: [deployed], cases: [] }

async function mount(t, options = {}) {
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
  const events = []
  const calls = []
  const controller = new AbortController()
  const { signal } = controller
  const request = async (url, params) => {
    calls.push([url, params])
    if (params.method === 'POST') {
      if (options.status) throw new ApiError(options.status)
      return { data: { resourceId: ticketId, state: 'recorded' } }
    }
    if (url === path) return { data: options.fresh ?? ticket, etag: '"ticket"' }
    assert.equal(url, path + '/resolution')
    return { data: { ...resolution, ...options.data }, etag: calls.length > 1 && options.stale ? '"new"' : options.tag ?? '"resolution"' }
  }
  renderer.render(h(Repair, {
    ticket: options.ticket ?? ticket, etag: '"ticket"', analysis: options.analysis ?? analysis, signal, workbench: { workspaceId },
    ctx: { signal, principal: { kind: 'human' }, workspace: { workspaceId, state: 'active', roles: options.roles ?? ['developer'] }, request },
    onDenied: () => events.push('denied'), onReload: () => events.push('reload'), onEditing: v => events.push(v),
  }), root)
  t.after(() => renderer.render(null, root))
  await settle()
  const button = label => all(root).find(el => el.tag === 'button' && el.text === label)?.props
  const click = async label => {
    assert.equal(button(label)?.disabled, false, label)
    button(label).onClick()
    await settle()
  }
  async function fill(...values) {
    const inputs = all(root).filter(el => ['input', 'textarea', 'select'].includes(el.tag))
    assert.equal(inputs.length, values.length)
    inputs.forEach(({ props }, i) => (props.onInput ?? props.onChange)({ target: { value: values[i] } }))
    await settle()
  }
  return { calls, events, controller, button, click, fill, text: () => all(root).map(el => el.text).join('') }
}

test('依部署順序呈現兩庫、差異審查、測試與 MR，核對部署只送環境與方案', async t => {
  const ui = await mount(t, { data: { checks: [] } })
  const text = ui.text()
  assert.ok(text.indexOf('mr-1') >= 0 && text.indexOf('mr-1') < text.indexOf('mr-2'))
  for (const v of ['合成策略', '合成檢查', '合成審查', '合成範圍']) assert.ok(text.includes(v))
  await ui.click('核對部署版本')
  await ui.fill(environmentId)
  await ui.click('確認核對部署版本')
  assert.deepEqual(ui.calls.at(-1)[1].body, { planId, environmentId, mode: 'inspect' })
})

test('人工驗證綁定部署摘要與強 ETag，必選結果且不重複送出', async t => {
  const ui = await mount(t)
  assert.ok(!ui.button('邀請報案人驗收'))
  await ui.click('登錄人工驗證')
  assert.ok(ui.button('確認登錄人工驗證').disabled)
  await ui.fill(proofId, executedAt, ' case-1\ncase-1\ncase-2', 'failed')
  const submit = ui.button('確認登錄人工驗證').onClick
  await Promise.all([submit(), submit()])
  assert.deepEqual(ui.calls.map(([url]) => url), [path + '/resolution', path, path + '/resolution', path + '/verifications'])
  const params = ui.calls.at(-1)[1]
  assert.equal(params.match, '"resolution"')
  assert.equal(params.expected, 202)
  assert.ok(params.key)
  assert.deepEqual(params.body, { planId, environmentId, mode: 'manual',
    manual: { deploymentDigest, executedAt, proofId, coverage: ['case-1', 'case-2'], result: 'failed' } })
  assert.deepEqual(ui.events, [true, false, 'reload'])
})

test('僅最新已通過的證據可邀請，版本不可自行指定', async t => {
  const ui = await mount(t, { data: { checks: [passed] } })
  await ui.click('邀請報案人驗收')
  await ui.fill('修復說明', '登入\n查詢')
  await ui.click('確認邀請報案人驗收')
  assert.equal(ui.calls.at(-1)[0], path + '/invitations')
  assert.deepEqual(ui.calls.at(-1)[1].body, { planId, environmentId, version: deploymentDigest, evidenceDigest,
    summary: '修復說明', steps: ['登入', '查詢'] })
  for (const options of [
    { data: { checks: [{ ...deployed, environmentId: uuid() }, passed] } },
    { data: { checks: [{ ...passed, invited: true }] } },
    { data: { checks: [passed] }, ticket: { ...ticket, allowedActions: [] } },
    { data: { checks: [passed], deliveries: deliveries.slice(1) } },
  ]) assert.ok(!(await mount(t, options)).button('邀請報案人驗收'))
})

test('撤權、接手、舊輸入、弱版本及送出前版本改變均封鎖寫入', async t => {
  for (const roles of [['reviewer'], ['viewer']]) assert.equal((await mount(t, { roles })).calls.length, 0)
  for (const options of [{ tag: 'W/"weak"' }, { data: { inputRevision: 'old' } }, { ticket: { ...ticket, control: 'manual_takeover' } }])
    assert.ok(!(await mount(t, options)).button('核對部署版本'))
  for (const options of [{ stale: true }, { fresh: { ...ticket, control: 'manual_takeover' } }, { fresh: { ...ticket, round: 3 } }]) {
    const ui = await mount(t, options)
    await ui.click('核對 Whippet 收據')
    await ui.click('確認核對 Whippet 收據')
    assert.ok(!ui.calls.some(([, p]) => p.method === 'POST'))
    assert.ok(!ui.button('核對部署版本'))
  }
  for (const status of [403, 412]) {
    const ui = await mount(t, { status })
    await ui.click('核對 Whippet 收據')
    await ui.click('確認核對 Whippet 收據')
    assert.equal(ui.calls.at(-1)[1].body.mode, 'whippet')
    assert.ok(!ui.text().includes(deploymentDigest))
    if (status === 403) assert.ok(ui.events.includes('denied'))
    else assert.match(ui.text(), /重新讀取/)
  }
})

test('邀請後無有效分析方案時仍可查詢歷史 MR 與驗證，不能再寫入', async t => {
  const ui = await mount(t, {
    analysis: { ticketId, inputRevision: 'i2', sourceRevision: '3' },
    ticket: { ...ticket, progress: 'waiting_confirmation' }, data: { checks: [{ ...passed, invited: true }] },
  })
  assert.match(ui.text(), /mr-2/)
  assert.match(ui.text(), /已邀請報案人驗收/)
  assert.ok(!ui.button('核對部署版本'))
  assert.ok(!ui.button('邀請報案人驗收'))
})

test('預先授權過期、審查失敗、交付停止或上下文中止均不可操作', async t => {
  for (const options of [
    { analysis: { ...analysis, plan: { ...analysis.plan, preauthorization: { expiresAt: '2000-01-01T00:00:00Z' } } } },
    { analysis: { ...analysis, engineeringSteps: analysis.engineeringSteps.map(s => s.stage === 'diff' ? { ...s, state: 'failed' } : s) } },
    { data: { deliveries: deliveries.map(d => ({ ...d, state: 'stopped' })) } },
  ]) assert.ok(!(await mount(t, options)).button('核對部署版本'))
  const ui = await mount(t)
  await ui.click('核對 Whippet 收據')
  const submit = ui.button('確認核對 Whippet 收據').onClick
  ui.controller.abort()
  await submit()
  await settle()
  assert.equal(ui.calls.length, 1)
  assert.equal(ui.text(), '')
})
