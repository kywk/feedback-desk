import test from 'node:test'
import assert from 'node:assert/strict'
import { setImmediate } from 'node:timers/promises'
import { h } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { useTicketSession } from '../src/workbench/session.ts'
import { conversation } from '../src/workbench/TicketDetail.ts'

const ticket = { ticketId: 't', displayKey: 'T1', sourceKind: 'builtin', status: 'open',
  reporterRef: 'u', progress: 'acceptance', summary: '修復驗收', control: 'active', allowedActions: ['close'] }

async function session(roles, overrides = {}) {
  const client = {
    userId: 'u',
    workbench: async () => ({ capabilities: ['comment'], aiConfigured: false }),
    sources: async () => [],
    tickets: async () => ({ items: [ticket] }),
    detail: async () => ({ item: ticket, tag: '"fresh"' }),
    messages: async () => [],
    ...overrides,
  }
  let state
  await renderToString(h({ setup() {
    state = useTicketSession({ space: { workspaceId: 'w', roles }, client, denied: assert.fail })
    return () => null
  } }))
  await state.start()
  return state
}

test('詳情依角色顯示分析、部署與本人驗收，返回清單清空工單內容', async () => {
  for (const role of ['viewer', 'reviewer', 'developer', 'workspace_admin', 'reporter']) {
    const state = await session([role])
    await state.inspector.read('t')
    const html = await renderToString(conversation(state.inspector, state.board.value, state.detail.value))
    assert.equal(html.includes('查看內部分析'), ['reviewer', 'developer', 'workspace_admin'].includes(role))
    assert.equal(html.includes('共用案例與部署驗證'), ['developer', 'workspace_admin'].includes(role))
    assert.equal(html.includes('報案人最終驗收'), role === 'reporter')
    assert.doesNotMatch(html, /核准方案|退回方案/)
    await state.queue.load()
    assert.equal(state.detail.value, undefined)
    assert.deepEqual(state.inspector.messages.value, [])
  }
})

test('重讀時改派人工或失去結案權，禁止寫入', async () => {
  for (const changed of [{ control: 'paused' }, { allowedActions: [] }]) {
    const writes = []
    const state = await session(['developer'], {
      detail: async () => ({ item: { ...ticket, ...changed }, tag: '"fresh"' }),
      control: async (...args) => writes.push(args),
    })
    state.queue.requestMove(ticket, 'done')
    const data = new FormData()
    data.set('moveAction', 'close')
    data.set('reason', '完成')
    state.queue.submitMove(state.queue.pendingMove.value, data)
    await setImmediate()
    assert.deepEqual(writes, [])
    assert.match(state.message.value, /狀態或可用操作已變更/)
  }
})

test('結案使用最新強版本並保留原查詢，不採用重複點擊', async () => {
  const writes = [], queries = []
  const state = await session(['workspace_admin'], {
    tickets: async (_, query) => { queries.push(query); return { items: [ticket] } },
    control: async (...args) => { writes.push(args); return { operationId: 'op', state: 'accepted' } },
  })
  const filter = { keyword: '驗收', cursor: 'opaque' }
  await state.queue.load(filter)
  state.queue.requestMove(ticket, 'done')
  const intent = state.queue.pendingMove.value
  const data = new FormData()
  data.set('moveAction', 'close')
  data.set('reason', '  已完成  ')
  state.queue.submitMove(intent, data)
  state.queue.submitMove(intent, data)
  await setImmediate()
  assert.equal(writes.length, 1)
  assert.deepEqual(writes[0].slice(0, 4), ['w', 't', '"fresh"', { action: 'close', reason: '已完成' }])
  assert.ok(writes[0][4])
  assert.deepEqual(queries, [{}, filter, filter])
  assert.match(state.message.value, /已受理/)
})

test('任務事件只供內部角色，取消另驗開發者，文字不解析為 HTML', async () => {
  for (const role of ['reporter', 'viewer', 'developer', 'reviewer', 'workspace_admin']) {
    const internal = !['viewer', 'reporter'].includes(role)
    const state = await session([role], {
      task: async (id, taskId) => {
        assert.notEqual(role, 'reporter')
        return { item: { taskId, state: 'running', role: 'pm' } }
      },
      agents: id => {
        assert.ok(internal)
        assert.equal(id, 'w')
        return { events: async taskId => {
          assert.equal(taskId, 'job')
          return [{ summary: '<b>合成紀錄</b>', occurredAt: '2026-01-02T00:00:00Z',
            waitReason: '需要補件', nextAction: '確認輸入' }]
        } }
      },
    })
    await state.inspector.read('t')
    await state.inspector.tracking.inspect('job')
    const html = await renderToString(conversation(state.inspector, state.board.value, state.detail.value))
    assert.equal(html.includes('取消任務'), role === 'developer')
    assert.equal(html.includes('合成紀錄'), internal)
    if (internal) assert.match(html, /&lt;b&gt;合成紀錄.*需要補件.*下一步 · 確認輸入/)
  }
})

test('取消收據與單項證據不能解除停止等待，重讀同單仍阻擋交回', async () => {
  let status = 'running', evidence = []
  const state = await session(['developer'], {
    task: async (id, taskId) => ({ item: { taskId, state: status, role: 'rd' }, tag: '"v4"' }),
    agents: () => ({ events: async () => evidence }),
    cancel: async (id, taskId, tag) => {
      assert.deepEqual([id, taskId, tag], ['w', 'job', '"v4"'])
      status = 'cancelling'
      return { operationId: 'op', state: 'recorded' }
    },
  })
  const { tracking, read, apply } = state.inspector
  const html = () => renderToString(conversation(state.inspector, state.board.value, state.detail.value))
  await read('t')
  await tracking.inspect('job')
  apply({ reason: '合成取消' })
  await setImmediate()
  assert.match(await html(), /已送出停止要求，等待確認/)
  await read('t')
  assert.equal(tracking.pendingStop.value, true)
  const both = { stopVerified: true, releaseVerified: true, occurredAt: '2026-01-02T00:00:00Z' }
  evidence = [both]
  await tracking.inspect('job')
  assert.equal(tracking.pendingStop.value, true)
  status = 'cancelled'
  evidence = [{ ...both, releaseVerified: false }, { ...both, stopVerified: false }]
  await tracking.inspect('job')
  assert.doesNotMatch(await html(), /已確認停止/)
  evidence = [both]
  await tracking.inspect('job')
  assert.match(await html(), /已確認停止/)
  assert.equal(tracking.pendingStop.value, false)
})

test('無 AI 接手保留同單補件草稿，切換工單即清空', async () => {
  let control = 'active'
  const state = await session(['developer'], {
    workbench: async () => ({ capabilities: ['comment', 'takeover'], aiConfigured: false }),
    detail: async (_, ticketId) => ({ tag: '"v3"', item: { ...ticket, ticketId, progress: 'triage',
      allowedActions: ['takeover', 'return_ai'], control } }),
    control: async (id, tid, tag, input) => {
      assert.deepEqual([id, tid, tag, input], ['w', 't', '"v3"', { action: 'takeover' }])
      control = 'manual_takeover'
      return { operationId: 'op', state: 'recorded' }
    },
  })
  const { read, supplementDraft, apply } = state.inspector
  await read('t')
  supplementDraft.value = '尚未公開的補件'
  apply({ action: 'takeover' })
  await setImmediate()
  const html = await renderToString(conversation(state.inspector, state.board.value, state.detail.value))
  assert.match(html, /尚未公開的補件/)
  assert.match(html, /由接手人繼續處理/)
  assert.doesNotMatch(html, /交回 AI|開始分析/)
  await read('other')
  assert.equal(supplementDraft.value, '')
})

test('接手後及從看板重開都先查核全部任務，歷史完成不需停止證據', async () => {
  const item = { ...ticket, control: 'manual_takeover', progress: 'handoff', allowedActions: ['return_ai'] }
  const jobs = ['old', 'a', 'b'].map(taskId => ({ taskId, state: 'cancelled' }))
  const first = Promise.withResolvers()
  let listing = first.promise
  const states = { old: 'completed', a: 'cancelling', b: 'cancelled' }
  const verified = new Set()
  const writes = []
  const state = await session(['developer'], {
    workbench: async () => ({ aiConfigured: true, capabilities: [] }),
    detail: async () => ({ item, tag: '"v2"' }),
    jobs: () => listing,
    task: async (_, taskId) => ({ item: { taskId, state: states[taskId], role: 'pm' } }),
    agents: () => ({
      analysis: async () => undefined,
      events: async id => {
        assert.notEqual(id, 'old')
        return [{ stopVerified: true, releaseVerified: verified.has(id), occurredAt: '2026-01-02T00:00:00Z' }]
      },
    }),
    control: async (...args) => writes.push(args),
  })
  const { read, tracking, apply } = state.inspector
  const view = () => renderToString(conversation(state.inspector, state.board.value, state.detail.value))
  const opening = read('t')
  await setImmediate()
  assert.doesNotMatch(await view(), /交回 AI/)
  first.resolve(jobs)
  await opening
  assert.doesNotMatch(await view(), /交回 AI/)
  states.a = 'cancelled'
  verified.add('a')
  await tracking.inspect('a')
  assert.doesNotMatch(await view(), /交回 AI/)
  apply({ action: 'return_ai' })
  assert.deepEqual(writes, [])
  verified.add('b')
  await tracking.inspect('b')
  assert.match(await view(), /交回 AI/)

  await state.queue.load()
  listing = Promise.resolve(jobs)
  verified.delete('a')
  state.queue.requestMove(item, 'ai')
  await setImmediate()
  assert.equal(state.queue.pendingMove.value, undefined)
  assert.doesNotMatch(await view(), /交回 AI/)
  verified.add('a')
  await read('t')
  assert.match(await view(), /交回 AI/)
})

test('接手查排程或任務失敗時禁止交回，可重試查核', async () => {
  let failure = 'jobs'
  const state = await session(['developer'], {
    workbench: async () => ({ aiConfigured: true, capabilities: [] }),
    detail: async () => ({ item: { ...ticket, control: 'manual_takeover', allowedActions: ['return_ai'] } }),
    jobs: async () => {
      if (failure === 'jobs') throw Error('jobs')
      return [{ taskId: 'a', state: 'cancelled' }]
    },
    task: async () => {
      if (failure === 'task') throw Error('task')
      return { item: { taskId: 'a', state: 'completed' } }
    },
  })
  const { read, tracking } = state.inspector
  await assert.rejects(read('t'), /jobs/)
  assert.equal(tracking.pendingStop.value, true)
  failure = 'task'
  await assert.rejects(tracking.jobs('t'), /task/)
  assert.equal(tracking.pendingStop.value, true)
  failure = ''
  await tracking.jobs('t')
  assert.equal(tracking.pendingStop.value, false)
})
