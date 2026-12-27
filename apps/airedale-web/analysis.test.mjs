import assert from 'node:assert/strict'
import test from 'node:test'
import { setImmediate as settle } from 'node:timers/promises'
import { createRenderer, h } from 'vue'
import { ApiError } from './src/unified/api.ts'
import { Analysis } from './src/unified/analysis.ts'
import { permits, retryOperation } from './src/unified/analysis-data.ts'

const ticketId = crypto.randomUUID()
const path = '/tickets/' + ticketId
const ticket = {
  ticketId, inputRevision: 'i2', sourceRevision: '3', round: 1, controlVersion: 2,
  sourceState: 'open', sourceKind: 'builtin', control: 'active', progress: 'manual',
  tasks: [], allowedActions: ['classify', 'analyze', 'reconcile'],
}
const analysis = {
  ticketId, inputRevision: 'i2', sourceRevision: '3', gaps: ['未提供工具'],
  suggestedClassification: { severity: 'S2', priority: 'P1', origin: 'ai_generated', confidence: 0.86,
    kind: 'defect', impact: '合成影響', rationale: '合成理由', gaps: ['缺乏紀錄'] },
  appliedClassification: { severity: 'S3', priority: 'P2', origin: 'human', reason: '人工理由' },
  pm: { summary: '內部初判', evidenceRefs: ['原單引用'], questions: ['可否重現？'] },
}

// A small Vue host exercises actual render handlers and abort/unmount behavior.
async function mount(t, props = {}) {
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
  renderer.render(h(Analysis, {
    ticket, etag: '"ticket"', signal: controller.signal, developer: true,
    onDenied: () => events.push('denied'), onReload: () => events.push('reload'), onEditing: v => events.push(v),
    ...props,
    async request(url, options) {
      calls.push([url, options])
      if (props.request) return props.request(url, options)
      return { data: url === path + '/analysis' ? analysis : { ticketId, state: 'accepted' } }
    },
  }), root)
  t.after(() => renderer.render(null, root))
  await settle()
  return {
    calls, events, controller, text: () => all(root).map(el => el.text).join(''),
    node: (tag, text) => all(root).find(el => el.tag === tag && (!text || el.text === text))?.props,
    select: (label, value) => all(root).find(el => el.props.title === label).props.onChange({ target: { value } }),
  }
}

test('人工分級與建議分開，限處理人讀取分析', async t => {
  const plain = await mount(t)
  for (const text of ['S3 · P2', '人工指定', 'S2 · P1', '信心 86%', '原單引用', '缺乏紀錄', '未提供工具'])
    assert.ok(plain.text().includes(text), text)
  const viewer = await mount(t, { developer: false })
  assert.equal(viewer.calls.length, 0)
  assert.equal(viewer.node('button'), undefined)
})

test('初判與工程風險各自顯示，缺值不互補，任一高風險展開證據', async t => {
  const assessment = Object.fromEntries(['cause_or_requirement', 'implementation', 'impact', 'scope_and_checks', 'verification']
    .map(key => [key, { score: 1, reason: '依據', evidence_refs: ['測試引用'] }]))
  for (const [pmRisk, rdRisk, warning] of [
    [undefined, undefined, ''], ['R0', undefined, ''], ['R3', undefined, '獨立 AI 審查'],
    [undefined, 'R3', '獨立 AI 審查'], ['R4', 'R1', '僅限分析與建議'], ['R3', 'R4', '僅限分析與建議'],
  ]) {
    const data = {
      ...analysis, pm: pmRisk ? { ...analysis.pm, risk: pmRisk } : analysis.pm,
      rd: rdRisk && { summary: '技術分析', risk: rdRisk, total: 5, assessment },
    }
    const ui = await mount(t, { request: () => ({ data }) })
    assert.ok(ui.text().includes('初判風險 ' + (pmRisk ?? '資料未提供')))
    assert.ok(ui.text().includes('工程風險 ' + (rdRisk ?? '資料未提供')))
    assert.equal(ui.node('details').open, !!warning)
    if (warning) assert.ok(ui.text().includes(warning))
    else assert.doesNotMatch(ui.text(), /⚠/)
    if (rdRisk) assert.match(ui.text(), /測試引用/)
  }
})

test('覆寫使用原 ETag 與人工理由，編輯鎖定重讀，重複送出只寫一次', async t => {
  const ui = await mount(t)
  ui.node('button', '人工覆寫分級').onClick()
  await settle()
  assert.equal(ui.node('button', '儲存人工分級').disabled, true)
  ui.select('優先度', 'P0')
  ui.node('textarea').onInput({ target: { value: '  重大影響  ' } })
  await settle()
  const send = ui.node('button', '儲存人工分級').onClick
  await Promise.all([send(), send(), send()])
  assert.deepEqual(ui.events, [true, false, 'reload'])
  assert.deepEqual(ui.calls.map(([url]) => url), [path + '/analysis', path + '/actions'])
  const [, { body, method, match, key, expected }] = ui.calls[1]
  assert.deepEqual([method, match, expected], ['POST', '"ticket"', 202])
  assert.ok(key)
  assert.deepEqual(body, { action: 'classify', severity: 'S3', priority: 'P0', reason: '重大影響' })
})

test('啟動、停止及對帳分別送出，接手、結案和待對帳拒絕派工', async t => {
  for (const [action, label] of [['analyze', '啟動分析'], ['cancel', '要求停止 AI'], ['reconcile', '核對執行收據']]) {
    const ui = await mount(t, { ticket: { ...ticket, allowedActions: [action], tasks: action === 'cancel' ? [{ state: 'running' }] : [] } })
    await ui.node('button', label).onClick()
    assert.deepEqual(ui.calls[1][1].body, { action })
    assert.deepEqual(ui.events, ['reload'])
  }
  for (const patch of [{ control: 'manual_takeover' }, { sourceState: 'closed' }, { progress: 'completed' },
    { tasks: [{ state: 'reconciling' }] }, { tasks: [{ state: 'stopping' }] }, { allowedActions: [] }]) {
    assert.equal(permits({ ...ticket, ...patch }, 'analyze'), false)
  }
})

test('過期拒寫，失權與離頁清除證據，舊按鈕不能重送', async t => {
  for (const data of [{ ...analysis, sourceRevision: '2' }, { ...analysis, inputRevision: 'i1' }]) {
    const stale = await mount(t, { request: () => ({ data }) })
    assert.equal(stale.node('button'), undefined)
    assert.doesNotMatch(stale.text(), /內部初判/)
  }
  for (const status of [403, 412, 409, 0]) {
    const ui = await mount(t, { request(url) {
      if (url === path + '/analysis') return { data: analysis }
      throw new ApiError(status)
    } })
    const send = ui.node('button', '啟動分析').onClick
    if (!status) ui.controller.abort()
    await send()
    await send()
    assert.equal(ui.calls.length, status ? 2 : 1)
    assert.doesNotMatch(ui.text(), /內部初判/)
    assert.deepEqual(ui.events, status === 403 ? ['denied'] : [])
  }
})

test('重試依同一任務及嘗試的跨頁收據送出 operationId，拒絕舊版、缺證與撤權', async t => {
  const taskId = crypto.randomUUID()
  const resourceId = crypto.randomUUID()
  const proof = {
    ticketId, jobId: taskId, resourceId, action: 'reconcile', state: 'recorded', actorRef: 'worker',
    operationId: crypto.randomUUID(), receiptId: crypto.randomUUID(), checkedAt: new Date().toISOString(),
  }
  const stop = { ...proof, action: 'stop', receiptId: crypto.randomUUID() }
  const release = { ...proof, action: 'release', receiptId: crypto.randomUUID() }
  const stopped = { taskId, state: 'stopped', stopReceiptId: stop.receiptId, releaseReceiptId: release.receiptId }
  const failed = { taskId, state: 'failed', receiptId: proof.receiptId }
  const retry = { ...ticket, allowedActions: ['retry'], tasks: [stopped] }
  function request(status, last = proof, patch = {}) {
    return url => {
      if (url === path + '/analysis') return { data: analysis }
      if (url === '/tasks/' + taskId) return { data: { ...ticket, stage: 'pm', taskId, status, ...patch } }
      if (url === path + '/receipts') return { data: { items: [stop, release], nextCursor: 'a+b' } }
      if (url === path + '/receipts?cursor=a%2Bb') return { data: { items: [last], nextCursor: null } }
      assert.equal(url, path + '/actions')
      return { data: { ticketId } }
    }
  }
  for (const task of [failed, stopped]) {
    const ui = await mount(t, { ticket: { ...retry, tasks: [task] }, request: request(task) })
    await ui.node('button', '重試分析').onClick()
    assert.deepEqual(ui.calls.at(-1)[1].body, { action: 'retry', operationId: proof.operationId })
    assert.deepEqual(ui.events, ['reload'])
  }
  const signal = new AbortController().signal
  for (const send of [request(stopped, { ...proof, resourceId: crypto.randomUUID() }),
    request(stopped, { ...proof, state: 'reconciling' }), request(stopped, proof, { controlVersion: 1 }),
    request({ ...stopped, releaseReceiptId: stop.receiptId })]) {
    await assert.rejects(retryOperation(send, retry, signal), { status: 409 })
  }
  const denied = await mount(t, { ticket: retry, request(url) {
    if (url.includes('?cursor')) throw new ApiError(403)
    return request(stopped)(url)
  } })
  await denied.node('button', '重試分析').onClick()
  assert.deepEqual(denied.events, ['denied'])
  assert.equal(denied.calls.some(([url]) => url.endsWith('/actions')), false)
  assert.doesNotMatch(denied.text(), /原單引用/)
})

test('工單關閉畫面後晚到的分析及寫入收據都不恢復內容或觸發重讀', async t => {
  for (const writing of [false, true]) {
    const pending = Promise.withResolvers()
    const ui = await mount(t, { request(url) {
      if (writing && url === path + '/analysis') return { data: analysis }
      return pending.promise
    } })
    const sent = writing && ui.node('button', '啟動分析').onClick()
    ui.controller.abort()
    pending.resolve({ data: writing ? { ticketId, state: 'accepted' } : analysis })
    await sent
    await settle()
    assert.deepEqual(ui.events, [])
    assert.equal(ui.text(), '')
  }
})
