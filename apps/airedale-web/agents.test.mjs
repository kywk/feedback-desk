import { randomUUIDv7 as uuid } from 'node:crypto'
import assert from 'node:assert/strict'
import test from 'node:test'
import { setImmediate as settle } from 'node:timers/promises'
import { mount } from './test-renderer.mjs'
import fixture from './agent-fixture.cjs'
import { Agents } from './src/unified/agents.ts'
import { locale } from './src/locale.ts'
import { ApiError } from './src/unified/api.ts'
import { useClaim, validateClaim } from './src/unified/agent-claim.ts'
import { permitted, resolve } from './src/unified/routes.ts'

function setup(t, overrides = {}, respond) {
  const data = fixture(), calls = [], controller = new AbortController()
  const ctx = { signal: controller.signal, page: 'settings', workspaceAdmin: true, principal: { kind: 'human', userId: uuid() },
    workspace: { state: 'active', roles: ['workspace_admin'] }, ...overrides,
    async request(path, options) {
      calls.push({ path, ...options })
      if (path === '/agent-resources') return { data: data.resources, etag: '"resources"' }
      if (path === '/skills' && !options.method) return { data: { items: [data.skill] }, etag: '"skills"' }
      if (respond) return respond(path, options, data)
      if (path.endsWith('/preview')) return { data: data.impact }
      return { data: { receipt: data.receipt, previewId: data.impact.previewId, resourceId: uuid() } }
    } }
  const ui = mount(t, Agents, { ctx })
  const pick = async (title, value) => {
    const select = ui.nodes('select').find(n => n.props.title === title)
    if (title === '資源管理') value = select.children.find(option => option.text === value).props.value
    select.props.onChange({ target: { value } })
    await settle()
  }
  const click = async name => { await ui.click(name); await settle() }
  return { ui, ...data, controller, pick, click, calls, ctx }
}

test('切換語言保留代理設定分頁與未送出的角色代號', async t => {
  const { ui, pick, calls } = setup(t)
  await settle()
  await pick('資源管理', '角色與綁定')
  const input = ui.node('input')
  input.props.onInput({ target: { value: 'qa_role' } })
  const requests = calls.length
  try {
    locale.value = 'en'
    await settle()
    assert.equal(ui.node('select').props.value, 'bindings')
    assert.match(ui.text(), /Workspace roles/)
    assert.equal(ui.node('input'), input)
    assert.equal(input.props.value, 'qa_role')
  } finally {
    locale.value = 'zh-TW'
    await settle()
  }
  assert.match(ui.text(), /工作區角色/)
  assert.equal(ui.node('input').props.value, 'qa_role')
  assert.equal(calls.length, requests)
})

test('設定預設資源總覽，階段直達限管理員與合法節點', () => {
  const route = (role, filter) => resolve('#/w/settings' + filter, 'w', permitted([role], false))
  assert.equal(route('workspace_admin', '').filter, 'agents')
  assert.equal(route('workspace_admin', '?filter=agents:work').filter, 'agents:work')
  assert.equal(route('workspace_admin', '?filter=agents:../'), undefined)
  assert.equal(route('developer', '?filter=agents:work'), undefined)
})

test('V16、19 草稿修訂、完整影響與確認，套用後重讀', async t => {
  const { ui, calls, click, pick, impact, resources } = setup(t)
  await settle()
  assert.match(ui.text(), /RD-02.*缺少技能版本/)
  await click('配置階段 work')
  await pick('指定代理', resources.definitions[0].definitionId)
  await pick('拆分權限', 'L0')
  await click('預覽階段變更')
  assert.deepEqual(calls.at(-1).body, { action: 'bind_stage', draftRevision: 3,
    stage: { ...resources.stages[0], definitionId: resources.definitions[0].definitionId, delegation: 'L0', maxDepth: 0 } })
  assert.match(ui.text(), /legacy-tool/)
  assert.ok(ui.text().includes(impact.affectedWorkItemIds[0]))
  assert.equal(ui.nodes('select').length, 0)
  await click('確認套用')
  assert.deepEqual(calls[3].body, { previewId: impact.previewId, confirmed: true })
  assert.ok(calls[2].key && calls[3].key && calls[2].key !== calls[3].key)
  assert.equal(calls[2].match, '"resources"')
  assert.equal(calls[3].match, '"resources"')
  assert.equal(calls.length, 6)
})

test('V17 合成試跑比對實例與節點，政策排除組織上限', async t => {
  const { ui, click, calls, pick, resources } = setup(t, {}, (_, { body }, { receipt, resources }) =>
    ({ data: body.action ? fixture().impact : { receipt, synthetic: true, controlModelCalls: 0, eligibility: resources.eligibility[0] } }))
  await settle()
  await pick('資源管理', '代理目錄')
  await click('合成試跑')
  assert.deepEqual(calls.at(-1).body, { synthetic: true, nodeId: 'work', sampleId: 'synthetic_basic', instanceId: resources.instances[0].instanceId })
  assert.match(ui.text(), /試跑結果.*符合資格/)
  await pick('資源管理', '派工政策')
  await click('預覽政策變更')
  const { organizationConcurrency, organizationCostMicros, ...policy } = resources.policy
  assert.deepEqual(calls.at(-1).body, { action: 'set_policy', policy })
})

test('V18 新版送待審，使用技能目錄版本且不沿用核准', async t => {
  const { ui, click, calls, pick, skill } = setup(t)
  await settle()
  await pick('資源管理', '技能目錄')
  await click('比對 · 1 · 外部 · 已核准 · 啟用中')
  await click('編輯為新版')
  ui.nodes('input').find(n => n.props.value === '').props.onInput({ target: { value: '2' } })
  await settle()
  await click('建立待審版本')
  assert.equal(calls[2].match, '"skills"')
  assert.deepEqual(calls[2].body, { ...skill.draft, version: '2', previousVersionId: skill.skillVersionId })
})

test('個人登記不查技能、不指定所有人，撤權不接受晚到預覽', async t => {
  const wait = Promise.withResolvers()
  const { calls, controller, ui, click, pick, impact, resources } = setup(t,
    { page: 'profile', workspace: { state: 'active', roles: ['developer'] }, workspaceAdmin: false }, () => wait.promise)
  await click('管理個人代理')
  assert.doesNotMatch(ui.text(), /RD-02/)
  ui.node('input').props.onInput({ target: { value: '本人' } })
  ui.nodes('input')[1].props.onChange()
  await pick('連線與綁定版本', '0')
  ui.click('預覽個人登記')
  assert.deepEqual(calls[1].body, { action: 'register_personal', name: '本人', roles: ['engineer'], key: resources.catalogs[0].key })
  controller.abort()
  wait.resolve({ data: impact })
  await settle()
  assert.doesNotMatch(ui.text(), /確認套用|本人|legacy-tool/)
})

test('服務帳號無入口，412 清除舊草稿，過期預覽不套用', async t => {
  assert.equal(setup(t, { principal: { kind: 'service' } }).calls.length, 0)
  for (const stale of [false, true]) {
    const { click, calls, ui } = setup(t, { filter: 'agents:work' }, (_, opts, { impact }) => {
      if (stale) throw new ApiError(412)
      return { data: { ...impact, expiresAt: new Date(0).toISOString() } }
    })
    await settle()
    await click('預覽階段變更')
    assert.match(ui.text(), /重新讀取/)
    assert.doesNotMatch(ui.text(), /確認套用|RD-02/)
    assert.equal(calls.length, 3)
  }
})

test('領件核對原單、造訪及受理綁定', () => {
  const { view, item, reservation } = fixture()
  validateClaim(view, { item })
  for (const edit of [v => v.context.ticket.round++, v => v.context.current.visit.sequence++,
    v => v.context.current.controlVersion++, v => { v.context.current.workItemId = uuid() }]) {
    const copy = structuredClone(view)
    edit(copy)
    assert.throws(() => validateClaim(copy, { item }), ApiError)
  }
  assert.throws(() => validateClaim({ ...view, decision: { state: 'reserved', reservation },
    acceptance: { ...reservation, state: 'sent_unknown', attemptId: uuid() } }, { item }), ApiError)
})

test('單卡人工指定只發一次，未確認受理不可再派', async t => {
  const { resources, view, item, reservation, receipt } = fixture()
  const calls = []
  const ctx = { principal: { kind: 'human' }, workspace: { state: 'active', roles: ['developer'], workspaceId: item.workspaceId },
    async request(path, opts) {
      if (opts.method) {
        calls.push(opts)
        view.decision = { state: 'reserved', reservation }
        view.acceptance = { ...reservation, state: 'sent_unknown' }
        return { data: { decision: view.decision, receipt } }
      }
      if (path === '/agent-resources') return { data: resources }
      if (path.endsWith('/claim')) return { data: view, etag: '"claim"' }
      return { data: item, etag: '"item"' }
    } }
  const claim = useClaim(ctx, { item, etag: '"item"' }, new AbortController().signal, assert.fail)
  const ui = mount(t, { setup: () => claim.render }, {})
  await ui.click('查核合成領件')
  await settle()
  assert.doesNotMatch(ui.text(), /選擇 RD-02/)
  const name = 'RD-01 · ' + reservation.instanceId
  ui.click('選擇 ' + name)
  await settle()
  await Promise.all([ui.click('確認人工指定 ' + name), ui.click('確認人工指定 ' + name)])
  await settle()
  assert.equal(calls.length, 1)
  assert.equal(calls[0].match, '"claim"')
  assert.deepEqual(calls[0].body, { synthetic: true, expected: view.context, mode: 'manual', instanceId: reservation.instanceId, key: reservation.key })
  assert.match(ui.text(), /受理不明/)
  assert.doesNotMatch(ui.text(), /確認人工指定|已受理/)
})

test('角色、共用代理綁定及個人核准均先預覽，不直接修改定義', async t => {
  const { ui, pick, click, resources, calls } = setup(t)
  const personal = { ...resources.definitions[0], scope: 'personal', ownerId: uuid(), definitionId: uuid(), approval: 'pending' }
  resources.definitions.push(personal)
  await settle()
  await pick('資源管理', '角色與綁定')
  await pick('編輯角色', 'engineer')
  await click('預覽角色變更')
  assert.deepEqual(calls.at(-1).body, { action: 'save_role', role: resources.roles[0] })
  await click('取消預覽')
  const definitionId = resources.definitions[0].definitionId
  await pick('代理定義', definitionId)
  await pick('連線與綁定版本', '0')
  await click('預覽代理綁定')
  assert.deepEqual(calls.at(-1).body, { action: 'bind_agent', definitionId, key: resources.catalogs[0].key, capacity: 1, priority: 0 })
  await click('取消預覽')
  await pick('代理定義', personal.definitionId)
  assert.doesNotMatch(ui.text(), /預覽代理綁定/)
  ui.nodes('input').at(-1).props.onInput({ target: { value: '已核對' } })
  await settle()
  await click('預覽核准代理')
  assert.deepEqual(calls.at(-1).body, { action: 'approve_agent', definitionId: personal.definitionId, reason: '已核對' })
  assert.equal(calls.filter(c => c.method).every(c => c.path.endsWith('/preview')), true)
})

test('待審技能不可啟用，來源及安全證據須為 UUIDv7', async t => {
  const { skill, ui, pick, click, calls } = setup(t)
  skill.enabled = false
  skill.review = 'pending'
  delete skill.reviewEvidenceId
  await settle()
  await pick('資源管理', '技能目錄')
  await click('比對 · 1 · 外部 · 待審 · 未啟用')
  assert.doesNotMatch(ui.text(), /預覽啟用技能/)
  const evidence = id => ui.nodes('input')[1].props.onInput({ target: { value: id } })
  const disabled = () => ui.nodes('button').find(n => n.text === '預覽核准技能').props.disabled
  ui.node('input').props.onInput({ target: { value: '來源已核對' } })
  evidence(crypto.randomUUID())
  await settle()
  assert.equal(disabled(), true)
  const reviewEvidenceId = uuid()
  evidence(reviewEvidenceId)
  await settle()
  assert.equal(disabled(), false)
  await click('預覽拒絕技能')
  assert.deepEqual(calls.at(-1).body, { action: 'reject_skill', skillVersionId: skill.skillVersionId, reviewEvidenceId, reason: '來源已核對' })
  assert.equal(calls.at(-1).match, '"resources"')
})

test('S6 工作區與階段 runPolicy 分離，套用前驗證，取消覆寫沿用預設', async t => {
  const { ui, calls, pick, click, resources } = setup(t)
  await settle()
  await pick('資源管理', '派工政策')
  const toggle = async () => { ui.nodes('input').find(n => n.props.type === 'checkbox').props.onChange(); await settle() }
  await toggle()
  const lease = ui.nodes('input').find(n => n.props.value === 120)
  lease.props.onInput({ target: { valueAsNumber: 90 } })
  await settle()
  assert.ok(ui.nodes('button').find(n => n.text === '預覽政策變更').props.disabled)
  lease.props.onInput({ target: { valueAsNumber: 135 } })
  await settle()
  await click('預覽政策變更')
  const policy = calls.at(-1).body.policy.runPolicy
  assert.equal(Object.keys(policy).length, 14)
  assert.equal(policy.leaseSeconds, 135)
  assert.equal(resources.policy.runPolicy, undefined)
  await click('取消預覽')
  await pick('資源管理', '階段配置')
  const override = ui.nodes('input').filter(n => n.props.type === 'checkbox').at(-1)
  override.props.onChange()
  await settle()
  await click('預覽階段變更')
  assert.equal(calls.at(-1).body.stage.runPolicy.leaseSeconds, 120)
  await click('取消預覽')
  ui.nodes('input').filter(n => n.props.type === 'checkbox').at(-1).props.onChange()
  await settle()
  await click('預覽階段變更')
  assert.ok(!('runPolicy' in calls.at(-1).body.stage))
})
