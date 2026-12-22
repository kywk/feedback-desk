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
