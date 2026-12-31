import test from 'node:test'
import assert from 'node:assert/strict'
import { randomUUIDv7 as id } from 'node:crypto'
import { setImmediate as settle } from 'node:timers/promises'
import { mount } from './test-renderer.mjs'
import { locale } from './src/locale.ts'
import { ApiError } from './src/unified/api.ts'
import { Engineering } from './src/unified/delivery.ts'
import { allowedSteps, ready } from './src/unified/delivery-data.ts'
import { validPolicy } from './src/unified/delivery-forms.ts'
import { repositoryForm } from './src/unified/integration-forms.ts'
import { project, receipt } from './delivery-fixture.mjs'

const click = async (ui, text) => { await ui.click(text); await settle() }
const input = (el, value) => el.props.onInput({ target: { value } })
async function setup(t, blocked = true) {
  const { view, detail, workspaceId, ...rest } = project()
  const writes = [], controller = new AbortController()
  const state = { current: blocked ? rest.blocked : view, denied: false, writes, controller, detail, view }
  const organizationId = id(), signal = controller.signal
  const ctx = { workspace: { workspaceId, organizationId, roles: ['developer'], state: 'active' },
    principal: { kind: 'human', workspaceId, organizationId }, page: 'tickets', signal,
    async request(path, opts) {
      if (opts.method) {
        writes.push({ path, ...opts })
        if (state.unknown) throw new Error()
        if (opts.expected === 202) return { data: { resourceId: detail.ticketId, state: 'accepted' } }
        state.current = view
        return { data: { versionId: id(), receipt: receipt(), revision: 3 } }
      }
      if (path.endsWith('/deliveries')) {
        if (state.wait) await state.wait
        if (state.fail) throw new ApiError(403)
        return { data: structuredClone(state.current), etag: '"v' + state.current.revision + '"' }
      }
      if (path.endsWith('/resolution')) return { etag: '"resolution"', data: { ticketId: detail.ticketId,
        inputRevision: 'i1', checks: state.checks ?? [], deliveries: [], cases: [], deliveryRevision: state.revision ?? state.current.revision } }
      return { data: detail, etag: '"ticket"' }
    } }
  const ui = mount(t, Engineering, { ctx, ticket: detail, etag: '"ticket"', signal, onDenied: () => state.denied = true })
  await settle()
  return Object.assign(state, { ui })
}

test('D11 三庫缺指紋、部分失敗、未提交保留及原操作查回', async t => {
  const { ui, current, writes } = await setup(t)
  assert.match(ui.text(), /member-web.*member-api.*member-db/s)
  assert.match(ui.text(), /尚未提交/)
  const agent = current.rows[0].history[0].actor
  for (const key of [agent.reservation.runId, agent.reservation.contextVersionId, ...agent.memoryVersionIds,
    ...agent.reservation.ruleVersionIds, ...agent.reservation.skillVersionIds]) assert.ok(ui.text().includes(key))
  assert.doesNotMatch(ui.text(), /清理副本/)
  const gap = ui.nodes('button').find(b => b.text.startsWith('缺少結構指紋'))
  await click(ui, gap.text)
  assert.match(ui.text(), /SIT.*缺少結構指紋/s)
  await click(ui, '驗收紀錄')
  assert.doesNotMatch(ui.text(), /邀請報案人驗收/)
  await click(ui, 'MEM-101-1 · member-web')
  const row = current.rows[0]
  await click(ui, '查回原操作 · ' + row.unknownOperationId)
  assert.equal(writes.length, 1)
  assert.equal(writes[0].match, '"v2"')
  assert.ok(writes[0].key)
  assert.deepEqual(writes[0].body, { synthetic: true, planId: current.planId, repositoryId: row.target.repositoryId,
    expected: row.target.expected, step: row.allowedActions[0] })
  assert.match(ui.text(), /已記錄/)
})

test('D11 核准綁定目標、證據與人工確認，不觸發正式部署', async t => {
  const { ui, current, writes } = await setup(t)
  await click(ui, 'MEM-101-3 · member-db')
  await click(ui, 'CI/CD')
  ui.node('input').props.onChange({ target: { checked: true } })
  await settle()
  await click(ui, '核准 · 環境 · UAT')
  const { target, environments } = current.rows[2]
  assert.equal(writes.length, 1)
  assert.match(writes[0].path, /deliveries\/decisions$/)
  assert.deepEqual(writes[0].body, { ...current.decisions[0].request, gate: { kind: 'environment',
    workItemId: target.expected.current.workItemId, repositoryId: target.repositoryId, environmentId: environments[1].environmentId } })
})

test('D11 邀驗綁定全案摘要、交付修訂與驗證強版本，切語言保留輸入', async t => {
  const { ui, view, writes } = await setup(t, false)
  await click(ui, '驗收紀錄')
  await click(ui, '邀請報案人驗收')
  input(ui.node('textarea'), '公開摘要')
  locale.value = 'en'
  t.after(() => locale.value = 'zh-TW')
  await settle()
  assert.equal(ui.node('textarea').props.value, '公開摘要')
  input(ui.nodes('textarea')[1], 'Check')
  await click(ui, 'Confirm: Invite reporter to confirm')
  assert.equal(writes.length, 1)
  assert.equal(writes[0].match, '"resolution"')
  assert.match(writes[0].path, /\/invitations$/)
  assert.deepEqual(writes[0].body, { planId: view.planId, environmentId: view.rows[0].environments[0].environmentId,
    deliveryRevision: 3, evidenceDigest: view.evidenceDigest, version: view.deploymentDigest, summary: '公開摘要', steps: ['Check'] })
})

test('D11 過期、撤權、遲到、送出結果不明時清空且不重送', async t => {
  for (const kind of ['revision', 'fail', 'wait', 'unknown']) {
    const s = await setup(t)
    const action = '查回原操作 · ' + s.current.rows[0].unknownOperationId
    if (kind === 'revision') {
      s.revision = 1
      await click(s.ui, '驗收紀錄')
    } else if (kind === 'wait') {
      const { promise, resolve } = Promise.withResolvers()
      s.wait = promise
      const pending = click(s.ui, action)
      await settle()
      s.controller.abort()
      resolve()
      await pending
    } else {
      s[kind] = true
      await click(s.ui, action)
    }
    assert.doesNotMatch(s.ui.text(), /member-web/)
    assert.equal(s.denied, kind === 'fail')
    assert.equal(s.writes.length, kind === 'unknown' ? 1 : 0)
  }
})

test('D11 逐庫指紋、真人正式交付、清理與未知結果不可越權', () => {
  const { view, blocked } = project()
  assert.ok(ready(view))
  assert.ok(!ready(blocked))
  const db = view.rows[2]
  db.environments[2].executedBy = { kind: 'agent' }
  assert.ok(!ready(view))
  db.environments[2].executedBy = db.history[0].actor
  delete db.environments[0].schemaFingerprint
  assert.ok(!ready(view))
  const web = blocked.rows[0]
  web.allowedActions.push({ action: 'cleanup' }, { action: 'reconcile', operationId: id() }, { action: 'push_branch' })
  assert.deepEqual(allowedSteps(blocked, web), [web.allowedActions[0]])
  web.state = 'verified'
  web.allowedActions = [{ action: 'cleanup' }]
  web.copy.cleanupAllowed = true
  assert.deepEqual(allowedSteps(blocked, web), [])
})

test('逐庫設定沿用既有資料，拒絕強推、命令、正式代理及自動 UAT', () => {
  const env = { environmentId: id(), tier: 'uat', gate: 'human_approval', agents: [], operators: [id()],
    provider: 'runner', credentialRefId: id(), verifierId: id(), fingerprintRequired: true }
  const engineering = { buildProfileId: id(), testProfileId: id(), agents: [], forcePush: false,
    grants: [{ principalId: id(), permissions: ['read', 'commit'] }], environments: [env] }
  const config = { name: 'member-db', mode: 'local', locator: '/synthetic/db', baseBranch: 'main', purpose: 'test',
    stack: [], rules: [{ pathPattern: '*', sources: [] }], dependencies: [], engineering }
  const form = repositoryForm([], [], { config })
  assert.deepEqual(form.body().engineering, engineering)
  assert.ok(!validPolicy({ ...engineering, forcePush: true }))
  assert.ok(!validPolicy({ ...engineering, testProfileId: 'echo test' }))
  assert.ok(!validPolicy({ ...engineering, environments: [{ ...env, gate: 'automatic' }] }))
  assert.ok(!validPolicy({ ...engineering, environments: [{ ...env, tier: 'production', gate: 'human_execution', agents: [id()] }] }))
})

test('D11 重規劃按原順序送出三庫與完整工作項目版本', async t => {
  const { ui, current, writes } = await setup(t)
  await click(ui, '規劃交付')
  const version = id()
  input(ui.node('input'), version)
  await click(ui, '確認')
  assert.equal(writes.length, 1)
  assert.equal(writes[0].match, '"v2"')
  assert.match(writes[0].path, /\/deliveries\/plans$/)
  assert.deepEqual(writes[0].body, { synthetic: true, ticket: current.ticket, requirementVersionId: version,
    targets: current.rows.map(r => r.target) })
})

test('D11 逐環境核對使用驗證強版本，送出前換版即中止', async t => {
  for (const stale of [true, false]) {
    const s = await setup(t)
    await click(s.ui, '驗收紀錄')
    const environmentId = s.current.rows[2].environments[1].environmentId
    s.ui.node('select').props.onChange({ target: { value: environmentId } })
    await click(s.ui, '核對部署版本')
    if (stale) s.current = s.view
    await click(s.ui, '確認核對部署版本')
    if (stale) assert.equal(s.writes.length, 0)
    else {
      assert.match(s.writes[0].path, /\/verifications$/)
      assert.equal(s.writes[0].match, '"resolution"')
      assert.deepEqual(s.writes[0].body, { mode: 'inspect', environmentId, deliveryRevision: 2, planId: s.current.planId })
    }
  }
})

test('D11 驗收後才可清理到期專用副本，來源另行結案', async t => {
  const s = await setup(t, false)
  const web = s.current.rows[0]
  web.allowedActions = [{ action: 'cleanup' }]
  web.copy = { ownership: 'dedicated', changes: 'clean', phase: 'expired', capacity: 'released',
    copyId: id(), branch: 'task/MEM-101-web', retainUntil: '2020-01-01T00:00:00Z', cleanupAllowed: true }
  assert.deepEqual(allowedSteps(s.current, web), [])
  Object.assign(s.current, { canInvite: false, acceptance: 'accepted', acceptanceProofId: id(), revision: 4 })
  await click(s.ui, '重新核對交付')
  assert.match(s.ui.text(), /清理副本/)
  assert.match(s.ui.text(), /未結案/)
  Object.assign(s.current, { source: 'closed', sourceProofId: id(), revision: 5 })
  await click(s.ui, '驗收紀錄')
  assert.ok(s.ui.text().includes(s.current.acceptanceProofId))
  assert.ok(s.ui.text().includes(s.current.sourceProofId))
  assert.doesNotMatch(s.ui.text(), /邀請報案人驗收/)
})

test('D11 歷史跨庫、重複目標或造訪換版時拒絕整份', async t => {
  for (const tamper of [
    rows => rows[0].history[0].repositoryId = rows[1].target.repositoryId,
    rows => rows.push(rows[0]),
    rows => rows[0].target.expected.current.visit.visitId = id(),
  ]) {
    const s = await setup(t)
    tamper(s.current.rows)
    await click(s.ui, '重新核對交付')
    assert.doesNotMatch(s.ui.text(), /member-web|member-api|member-db/)
    assert.equal(s.writes.length, 0)
  }
})
