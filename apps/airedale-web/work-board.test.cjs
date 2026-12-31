const crypto = require('node:crypto')
const assert = require('node:assert/strict')
const { suite } = require('./desk-browser.cjs')

// Reuse the offline production shell, both engines and all three viewport widths.
suite('D02 無 AI 看板開卡、提交成果與原單互連', async ({ page, login, button, tickets, workspace, responses, session }) => {
  const { workspaceId } = workspace
  const root = '/workspaces/' + workspaceId
  Object.assign(tickets[0], { ticketId: crypto.randomUUIDv7(), inputRevision: 'i1' })
  const { ticketId, inputRevision, sourceRevision, controlVersion, round, updatedAt } = tickets[0]
  const workflowVersionId = crypto.randomUUIDv7(), workItemId = crypto.randomUUIDv7()
  const ticket = { ticketId, inputRevision, sourceRevision, controlVersion, round, workflowVersionId }
  const visit = { visitId: crypto.randomUUIDv7(), nodeId: 'manual', sequence: 1, enteredAt: updatedAt }
  const current = { workItemId, inputRevision, controlVersion, visit }
  const card = { workspaceId, ticket, current, displayKey: 'QA-0-A', title: '人工核對匯出', priority: 'P1',
    summary: '檢查報表欄位', nextStep: '人工確認', processor: 'human', state: 'human_running',
    assignee: '工程師甲', warnings: [], dependencies: { mode: 'all', itemIds: [] }, nextSteps: [], allowedActions: ['submit'], updatedAt }
  const detail = { requirements: '保留原欄位', acceptanceCriteria: '欄位逐一相符', results: [], decisions: [], runs: [] }
  const original = { ...tickets[0], workflowVersionId, workItems: [card], unread: false, attachmentCount: 0,
    progress: 'manual', waitingFor: 'team', nextStep: '處理工作項目', tasks: [], timeline: [],
    original: { summary: '合成原單', description: '合成匯出需求' },
    delivery: { development: 'pending', delivery: 'pending', verification: 'pending', acceptance: 'not_requested' } }
  const item = root + '/work-items/' + workItemId
  responses[root + '/board'] = req => {
    assert.equal(new URL(req.url()).searchParams.get('filter'), 'all')
    return { headers: { ETag: '"board"' }, json: { workspaceId, activeVersionId: workflowVersionId, columns: [
      { nodeId: 'manual', name: '人工處理', processor: 'human', processorName: '工程師', legacy: false,
        versionIds: [workflowVersionId], count: 1, cards: [card] },
    ] } }
  }
  responses[item] = () => ({ headers: { ETag: detail.results.length ? '"item-2"' : '"item-1"' }, json: { ...card, detail } })
  responses[item + '/actions'] = req => {
    assert.equal(req.method(), 'POST')
    assert.equal(req.headers()['if-match'], '"item-1"')
    assert.ok(req.headers()['idempotency-key'])
    assert.equal(detail.results.length, 0)
    const body = req.postDataJSON()
    assert.deepEqual(body.ticket, ticket)
    assert.deepEqual(body.expected, current)
    assert.equal(body.action, 'submit')
    assert.equal(body.result.summary, '合成驗證完成')
    const runId = crypto.randomUUIDv7()
    detail.results.push({ version: { resultId: crypto.randomUUIDv7(), revision: 1 }, ticket, current,
      runId, authorId: session.userId, submittedAt: updatedAt, result: body.result, valid: true })
    detail.runs.push({ runId, visitId: visit.visitId, processor: 'human', startedAt: updatedAt, endedAt: updatedAt })
    return { json: { item: { ...card, detail }, receipt: { state: 'recorded', eventId: crypto.randomUUIDv7(),
      operationId: crypto.randomUUIDv7(), receiptId: crypto.randomUUIDv7() } } }
  }
  await login('tickets', path => {
    if (!path) return { json: { items: [tickets[0]] } }
    if (path === '/' + ticketId) return { json: original }
    if (path.endsWith('/resolution')) return { json: { ticketId, inputRevision, cases: [], deliveries: [], checks: [] } }
    assert.ok(!path.endsWith('/analysis'), '人工流程不讀 AI 初判')
    return { json: { items: [] } }
  })
  await page.evaluate(id => { location.hash = '#/' + id + '/board' }, workspaceId)
  await button(card.title).click()
  const dialog = page.getByRole('dialog', { name: '工作項目詳情' })
  await dialog.getByText(detail.acceptanceCriteria).waitFor()
  await button('提交成果').click()
  await dialog.getByLabel('內部成果摘要').fill('合成驗證完成')
  await button('確認提交成果').click()
  await page.getByText(/操作已記錄/).waitFor()
  await button(card.title).click()
  const results = page.getByRole('tab', { name: '成果與決策' })
  await results.click()
  await dialog.getByText('合成驗證完成').waitFor()
  await button('查看原單').click()
  await page.getByText('合成匯出需求').waitFor()
  await page.getByRole('heading', { name: '工作項目與整單交付' }).waitFor()
  await button(card.displayKey + ' · ' + card.title).click()
  await page.waitForURL('**/#/' + workspaceId + '/board/' + workItemId)
  await results.click()
  await page.getByText('合成驗證完成').waitFor()
  assert.equal(detail.results.length, 1)
})
