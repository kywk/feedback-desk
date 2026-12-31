import assert from 'node:assert/strict'
import test from 'node:test'
import { h } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { acceptanceSender } from './src/unified/api.ts'
import { nextStep, origins, publishedSummary, taskState, ticketProgress, timeline } from './src/unified/controls.ts'

const taskLabel = task => taskState(task).text
const at = '2026-12-27T08:00:00Z'
const ticket = {
  ticketId: crypto.randomUUID(), sourceKind: 'builtin', progress: 'manual', control: 'awaiting_human',
  nextStep: '等待人工接手', waitingFor: 'team', updatedAt: at, allowedActions: ['help'],
  tasks: [{ state: 'stopping', taskId: crypto.randomUUID(), blocked: true }],
}

test('派工、執行與停止分別依時間、執行確認及雙收據顯示', () => {
  assert.match(taskLabel({ state: 'queued', dispatchedAt: at }), /AI 排隊中/)
  assert.doesNotMatch(taskLabel({ state: 'queued' }), /排隊中/)
  const running = { state: 'running', executionConfirmed: true, startedAt: at }
  assert.match(taskLabel(running), /AI 分析中/)
  for (const change of [{ startedAt: '' }, { executionConfirmed: false }])
    assert.match(taskLabel({ ...running, ...change }), /待確認執行/)
  const stopped = { state: 'stopped', blocked: true, stopReceiptId: crypto.randomUUID(), releaseReceiptId: crypto.randomUUID() }
  assert.match(taskLabel(stopped), /已停止/)
  for (const key of ['stopReceiptId', 'releaseReceiptId', 'blocked'])
    assert.match(taskLabel({ ...stopped, [key]: undefined }), /待對帳/)
  assert.match(taskLabel({ state: 'failed', receiptId: crypto.randomUUID() }), /分析未完成/)
  assert.match(taskLabel({ state: 'completed', receiptId: crypto.randomUUID() }), /分析完成/)
})

test('等待接手與停止中並存，尚未接手不顯示人工處理中，無委派不假造進度', async () => {
  const html = await renderToString(h('div', [...ticketProgress(ticket), nextStep(ticket)]))
  assert.match(html, /等待人工接手.*AI 停止中.*最後更新.*處理團隊.*下一步/)
  assert.doesNotMatch(html, /人工處理中|已停止|%/)
  const manual = { ...ticket, control: 'manual_takeover', progress: 'waiting_confirmation', tasks: [] }
  const body = await renderToString(h('div', ticketProgress(manual)))
  assert.match(body, /人工處理中.*待驗收/)
  assert.doesNotMatch(body, /AI/)
})

test('已發布摘要與歷史事件各自標明四種來源，不渲染內部分級', async () => {
  assert.deepEqual(origins, {
    ai_generated: 'AI 產生', ai_confirmed: 'AI 草擬・人工確認', ai_assisted: 'AI 輔助編輯', human: '人工回覆',
  })
  for (const [origin, label] of Object.entries(origins)) {
    const t = { ...ticket, publishedSummary: { origin, text: '摘要內容' }, classification: { rationale: '內部' },
      timeline: [{ origin, at, progress: 'waiting_input', text: '歷史內容' }] }
    const html = await renderToString(h('div', [publishedSummary(t), ...timeline(t)]))
    assert.match(html, new RegExp(label + '.*摘要內容.*待補件.*' + label + '.*歷史內容'))
    assert.doesNotMatch(html, /內部/)
  }
})

test('人工協助僅送至原單，保留停止中收據且不再用舊版本寫入', async () => {
  const signal = new AbortController().signal
  const send = async (path, options) => {
    assert.equal(path, '/tickets/' + ticket.ticketId + '/acceptance')
    assert.equal(options.match, '"v2"')
    assert.deepEqual(options.body, { outcome: 'help' })
    return { data: { ticketId: ticket.ticketId, state: 'stopping' } }
  }
  const accept = acceptanceSender(send, { ...ticket, control: 'active' }, '"v2"', signal)
  assert.equal(await accept({ outcome: 'help' }), 'stopping')
  await assert.rejects(accept({ outcome: 'help' }), { status: 412 })
})
