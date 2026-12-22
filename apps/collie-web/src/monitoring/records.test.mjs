import test from 'node:test'
import assert from 'node:assert/strict'
import { usageRows, auditRows } from './records.ts'

const id = '01900000-0000-7000-8000-000000000001'
const meter = { attemptId: id, trial: false, source: 'managed', unit: 'cost', quality: 'measured', amount: 0, currency: 'USD' }

test('逐次覆寫累計值，保留幣別、試跑、實測零與最小估算值', () => {
  const rows = usageRows([{ ...meter, amount: 4 }, meter, meter,
    { ...meter, currency: 'TWD', quality: 'estimated', amount: 1e-8 },
    { ...meter, trial: true, unit: 'tokens', currency: undefined, quality: 'unknown', amount: null }])
  assert.deepEqual(rows.map(row => [row[0], row[3]]), [
    ['試跑', '未知'], ['正式', '0.00000001 TWD （估算）'], ['正式', '0 USD （實測）'],
  ])
  assert.equal(usageRows([{ ...meter, amount: null }])[0][3], '未知')
  assert.deepEqual(usageRows([]), [])
})

test('稽核按請求去重，不輸出未識別原文', () => {
  const item = { requestId: id, actorRef: id, action: 'agent.sync', outcome: 'success', occurredAt: '2026-12-22T00:00:00Z' }
  const rows = auditRows([item, item])
  assert.equal(rows.length, 1)
  assert.deepEqual(rows[0].slice(1), ['同步目錄', '成功', id, id])
  const unsafe = 'synthetic raw text'
  assert.ok(!JSON.stringify(auditRows([{ ...item, actorRef: unsafe, action: unsafe, outcome: unsafe }])).includes(unsafe))
})
