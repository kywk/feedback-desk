import test from 'node:test'
import assert from 'node:assert/strict'
import { setImmediate as settle } from 'node:timers/promises'
import { mount } from './test-renderer.mjs'
import { scenario } from './context-fixture.mjs'
import { locale } from './src/locale.ts'
import { ApiError } from './src/unified/api.ts'
import { ContextCenter } from './src/unified/context.ts'
import { applicable, validBudget } from './src/unified/context-rules.ts'
import { RunContext, checkHistory } from './src/unified/context-run.ts'
import { permitted, resolve } from './src/unified/routes.ts'

function start(t, run = false, admin = true) {
  const x = scenario(), scope = new AbortController(), calls = [], path = '/runs/' + x.runId
  const responses = { '/rules': x.rules, '/rules/preview': x.preview, '/memory?view=review': x.memory,
    '/memory?view=search': { ...x.memory, view: 'search' }, [path]: x.data, [path + '/context']: x.history,
    [path + '/handoff']: x.handoff, '/markdown': { targets: [{ kind: 'rule', versionId: x.outcome.versionId }] } }
  const roles = admin ? ['workspace_admin', 'developer'] : ['developer']
  const ctx = { page: 'context', signal: scope.signal, allowed: permitted(roles, false), workspaceAdmin: admin,
    principal: { kind: 'human', workspaceId: x.workspaceId, userId: x.userId },
    workspace: { workspaceId: x.workspaceId, state: 'active', roles },
    async request(url, options) {
      calls.push({ url, ...options })
      const data = responses[url]
      if (typeof data === 'function') return data(options)
      return { data: options.method && url !== '/rules/preview' ? x.outcome : data, etag: '"' + url + '"' }
    } }
  const errors = []
  const ui = mount(t, run ? RunContext : ContextCenter, { ctx, ...(run && { detail: x.data, fail: e => errors.push(e) }) })
  const input = (tag, value, i = 0) => ui.nodes(tag)[i].props.onInput({ target: { value } })
  if (run) ui.click('查看輸入與交接')
  return { ...x, ctx, scope, calls, responses, ui, input, path, errors, writes: () => calls.filter(c => c.method === 'POST') }
}

test('D13 切換語言保留規範草稿，記憶審查沿用原文且不重讀', async t => {
  t.after(() => { locale.value = 'zh-TW' })
  const { ui, input, calls } = start(t)
  await settle()
  input('textarea', '合成草稿')
  locale.value = 'en'
  await settle()
  assert.match(ui.text(), /Workspace rules/)
  assert.doesNotMatch(ui.text(), /工作區|記憶審查/)
  assert.equal(ui.node('textarea').props.value, '合成草稿')
  ui.click('Memory review')
  await settle()
  assert.match(ui.text(), /Proposals and review history.*待審原文/)
  locale.value = 'zh-TW'
  await settle()
  assert.match(ui.text(), /提案與審查紀錄.*待審原文/)
  assert.deepEqual(calls.map(c => c.url), ['/rules', '/memory?view=review'])
})

test('D10 規範預覽綁草稿，變更失效，確認僅送預覽 ID 與強版本', async t => {
  const { ui, input, writes, preview, rules } = start(t)
  await settle()
  assert.ok(validBudget(rules.budgets[0]))
  assert.ok(!validBudget({ ...rules.budgets[0], limit: 99 }))
  assert.ok(!applicable(preview, 'inspect'))
  assert.ok(!applicable({ ...preview, expiresAt: '2000-01-01' }, 'create'))
  input('textarea', '合成修改')
  ui.click('建立待審版本預覽')
  await settle()
  assert.match(ui.text(), /確認建立待審版本/)
  input('textarea', '第二版')
  await settle()
  assert.doesNotMatch(ui.text(), /確認建立待審版本/)
  ui.click('建立待審版本預覽')
  await settle()
  ui.click('確認建立待審版本')
  await settle()
  assert.deepEqual(writes()[1].body, { change: { action: 'create', scope: { layer: 'workspace' }, mandatory: false, markdown: '第二版' } })
  assert.deepEqual(writes()[2].body, { previewId: preview.previewId, confirmed: true })
  assert.equal(new Set(writes().map(w => w.key)).size, 3)
  assert.ok(writes().every(w => w.match === '"/rules"'))
  assert.match(ui.text(), /已記錄版本/)
})

test('D10 強制衝突不提供確認，非管理員無審查與工作區編輯', async t => {
  const { ui, input, preview } = start(t)
  preview.conflicts = [{ code: 'mandatory_conflict' }]
  preview.applicable = false
  const other = start(t, false, false)
  await settle()
  assert.equal(resolve('#/w/context', 'w', permitted(['reporter'], false)), undefined)
  assert.doesNotMatch(other.ui.text(), /記憶審查|建立待審版本/)
  input('textarea', '測試')
  ui.click('建立待審版本預覽')
  await settle()
  assert.match(ui.text(), /強制規範衝突/)
  assert.doesNotMatch(ui.text(), /確認建立/)
})

test('D10 正式檢索排除待審與失效，審查沿用對應 ETag 及修訂', async t => {
  const { ui, input, responses, memory, writes } = start(t)
  responses['/memory?view=search'].matches = [{ state: 'revoked', markdown: '不可見' }]
  await settle()
  ui.click('正式記憶')
  await settle()
  assert.doesNotMatch(ui.text(), /待審原文|不可見/)
  ui.click('記憶審查')
  await settle()
  assert.match(ui.text(), /待審原文/)
  input('input', '核實', 1)
  ui.click('確認核准')
  await settle()
  assert.equal(writes()[0].match, '"/memory?view=review"')
  assert.deepEqual(writes()[0].body, { proposalVersionId: memory.proposals[0].proposalVersionId, revision: 3,
    reason: '核實', decision: { action: 'approve' } })
})

test('D10 切頁後丟棄晚到預覽，撤權清掉匯出及草稿', async t => {
  const { ui, input, responses, preview, outcome, writes } = start(t)
  const late = Promise.withResolvers()
  responses['/rules/preview'] = () => late.promise
  responses['/markdown/export'] = () => { throw new ApiError(403) }
  await settle()
  input('textarea', '合成草稿')
  ui.click('建立待審版本預覽')
  ui.click('Markdown 匯出')
  await settle()
  late.resolve({ data: preview })
  await settle()
  assert.ok(writes()[0].signal.aborted)
  ui.click('匯出規範 · ' + outcome.versionId)
  await settle()
  assert.match(ui.text(), /已清除內容/)
  assert.ok(!ui.text().includes(outcome.versionId))
  assert.doesNotMatch(ui.text(), /確認建立/)
})

test('D10 各版用量與阻擋、排除項不顯示內容，拒絕跨嘗試及失權交接', async t => {
  const { ui, run, history, handoff, errors } = start(t, true)
  history.versions[0].entries[1].summary = '不可見'
  await settle()
  assert.equal(ui.nodes('meter').length, 14)
  assert.match(ui.text(), /必要內容超量/)
  assert.match(ui.text(), /未載入 · 待審/)
  assert.doesNotMatch(ui.text(), /不可見|保存交接/)
  assert.throws(() => checkHistory(run, history, { ...handoff, attemptId: 'wrong' }), { status: 403 })
  handoff.status = 'restricted'
  ui.click('重讀最新資料')
  await settle()
  assert.equal(errors[0].status, 403)
  assert.doesNotMatch(ui.text(), /合成摘要/)
})

test('D09 中斷重建先重讀原執行，禁止自填證據及再派工', async t => {
  const { ui, run, calls, writes, reservation, path } = start(t, true)
  Object.assign(run, { state: 'pending', allowedActions: ['reconcile'] })
  await settle()
  ui.click('依最近可信證據重建交接')
  await settle()
  const [w] = writes()
  assert.equal(calls[calls.indexOf(w) - 1].url, path)
  assert.equal(w.match, '"' + path + '/handoff"')
  assert.deepEqual(w.body, { action: 'rebuild', attemptId: reservation.attemptId, contextVersionId: reservation.contextVersionId,
    expected: run.context, runRevision: run.revision })
  assert.equal(writes().length, 1)
})

test('D10 切區後的晚到清單不顯示，補充只送最新評估與來源', async t => {
  const { ui, path, history, source, input, writes, scope, responses } = start(t, true)
  await settle()
  ui.click('新增來源')
  await settle()
  input('input', source.sourceId)
  input('input', 'v1', 1)
  input('input', '補充', 2)
  ui.click('重新評估')
  await settle()
  assert.equal(writes()[0].body.baseVersionId, history.versions[1].versionId)
  assert.equal(writes()[0].url, path + '/context')
  const late = Promise.withResolvers()
  responses[path + '/context'] = () => late.promise
  ui.click('重讀最新資料')
  scope.abort()
  late.resolve({ data: history, etag: '"late"' })
  await settle()
  assert.doesNotMatch(ui.text(), /合成摘要|重新評估/)
})

test('D09 保存交接只送結構化內容，歷史交接與機器資料共用同一份回應', async t => {
  const { ui, input, writes, history, handoff, run, reservation, source, outcome } = start(t, true)
  history.versions.pop()
  await settle()
  ui.click('新增交接引用')
  await settle()
  input('input', '測試目標', 1)
  input('input', '離線', 2)
  input('input', source.sourceId, 3)
  input('input', 'v2', 4)
  input('textarea', '完成甲\n完成乙')
  ui.click('保存交接')
  await settle()
  const { body } = writes()[0]
  assert.deepEqual(body.expected, run.context)
  assert.equal(body.contextVersionId, reservation.contextVersionId)
  assert.equal(body.action, 'save')
  assert.deepEqual(body.content.done, ['完成甲', '完成乙'])
  assert.deepEqual(body.content.sources, [{ kind: 'evidence', sourceId: source.sourceId, version: 'v2' }])
  Object.assign(handoff, { status: 'available', handoff: { ...outcome, trigger: 'finish', runRevision: run.revision,
    content: body.content, contextVersionId: body.contextVersionId, createdAt: new Date().toISOString() } })
  ui.click('重讀最新資料')
  await settle()
  assert.match(ui.text(), /完成甲、完成乙/)
  assert.deepEqual(JSON.parse(ui.node('pre').text).content, body.content)
})

test('D10 退回後以原提案建立新版，重新核對來源執行與工單', async t => {
  const { ui, memory, writes, run, path, calls } = start(t)
  const pending = memory.proposals[0]
  pending.state = 'returned'
  await settle()
  ui.click('記憶審查')
  await settle()
  ui.click('送交人工審查')
  await settle()
  const [w] = writes()
  assert.equal(calls[calls.indexOf(w) - 1].url, path)
  assert.equal(w.url, '/memory/proposals')
  assert.equal(w.body.previousProposalVersionId, pending.proposalVersionId)
  assert.deepEqual(w.body.expected, run.context)
  assert.deepEqual(w.body.evidence, pending.proposal.evidence)
})

test('D10 檢查重新派工的最新輸入，必要超量不送控制要求', async t => {
  const { control } = await import('./src/unified/run-data.ts')
  const { ctx, runId, run, data, path, writes, reservation, history, responses, outcome } = start(t)
  const stop = { runId, attemptId: reservation.attemptId, state: 'stopped',
    stopReceiptId: crypto.randomUUID(), releaseReceiptId: crypto.randomUUID(), reconciliationId: crypto.randomUUID() }
  Object.assign(run, { state: 'released', allowedActions: ['reassign'], stop })
  const reassign = () => control(ctx, { data, etag: '"' + path + '"' }, 'reassign', ctx.signal)
  await assert.rejects(reassign(), { status: 412 })
  assert.equal(writes().length, 0)
  history.versions.pop()
  responses[path + '/actions'] = () => ({ data: { run, receipt: outcome.receipt } })
  await reassign()
  assert.equal(writes().length, 1)
})

test('D10 弱版本拒絕寫入，結果不明先重讀，不自動重送', async t => {
  const { ui, responses, rules, writes, input } = start(t)
  await settle()
  responses['/rules/apply'] = () => { throw new Error('offline') }
  input('textarea', '合成草稿')
  ui.click('建立待審版本預覽')
  await settle()
  ui.click('確認建立待審版本')
  await settle()
  assert.match(ui.text(), /勿重複送出/)
  assert.doesNotMatch(ui.text(), /確認建立待審版本/)
  responses['/rules'] = () => ({ data: rules, etag: 'W/"rules"' })
  ui.click('重讀最新資料')
  await settle()
  assert.doesNotMatch(ui.text(), /合成原文|建立待審版本預覽/)
  assert.equal(writes().length, 2)
})

test('D10 必要內容超量禁止新預留，不再讀候選資源', async t => {
  const { default: fixture } = await import('./agent-fixture.cjs')
  const { useClaim } = await import('./src/unified/agent-claim.ts')
  const { item, view } = fixture(), paths = []
  view.contextBlockers = ['required_overflow', 'rule_conflict']
  const ctx = { principal: { kind: 'human' }, workspace: { state: 'active', roles: ['developer'] },
    async request(path) { paths.push(path); return { data: view, etag: '"claim"' } } }
  const claim = useClaim(ctx, { item }, new AbortController().signal, assert.fail)
  const ui = mount(t, { setup: () => claim.render }, {})
  await ui.click('查核合成領件')
  await settle()
  assert.match(ui.text(), /禁止新預留.*必要內容超量.*規範衝突/)
  assert.doesNotMatch(ui.text(), /選擇 RD/)
  assert.deepEqual(paths, ['/work-items/' + item.current.workItemId + '/claim'])
})

test('D10 程式庫匯入保留獨立來源，試算不能確認套用', async t => {
  const { ui, source, writes } = start(t)
  await settle()
  ui.click('帶入來源與原文')
  await settle()
  assert.doesNotMatch(ui.text(), /建立待審版本預覽/)
  ui.click('匯入待審版本預覽')
  await settle()
  assert.deepEqual(writes()[0].body.change, { action: 'import', scope: { layer: 'workspace' }, mandatory: false,
    markdown: '目錄規範', sources: [source] })
  ui.click('試算有效規範')
  await settle()
  assert.deepEqual(writes()[1].body, { change: { action: 'inspect' } })
  assert.doesNotMatch(ui.text(), /確認匯入|確認試算/)
})
