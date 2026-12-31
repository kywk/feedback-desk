const assert = require('node:assert/strict')
const { randomUUIDv7: uuid } = require('node:crypto')
const { suite } = require('./desk-browser.cjs')
const { sample } = require('./run-fixture.mjs')
const { example } = require('./decision-fixture.mjs')

suite('V12、V14 並排與清單共用草稿，執行返回重驗選取、焦點與位置', async ({ login, page, button, responses, session, workspace }) => {
  const root = '/workspaces/' + workspace.workspaceId
  workspace.roles = ['reviewer']
  const one = sample(workspace.workspaceId, session.userId), two = example(workspace.workspaceId, session.userId)
  two.row.reason = '核對部署'
  two.detail.help.question = '部署版本正確嗎？'
  two.detail.missingEvidence = ['部署收據']
  two.detail.allowedActions = ['return', 'request_evidence']
  two.detail.nextStep = 'supply_evidence'
  responses[root + '/runs/' + one.runId] = one.data
  const reads = [], votes = []
  let denied = false
  for (const x of [one, two]) {
    const path = root + '/decisions/' + x.summary.ref.decisionId
    responses[path] = () => {
      reads.push(x.row.reason)
      return denied ? { status: 403, json: {} } : { json: x.detail, headers: { ETag: '"vote"' } }
    }
    responses[root + '/work-items/' + x.item.current.workItemId] = () => ({ json: x.item, headers: { ETag: '"card"' } })
    responses[path + '/votes'] = req => {
      assert.equal(req.headers()['if-match'], '"vote"')
      assert.ok(req.headers()['idempotency-key'])
      votes.push(req.postDataJSON())
      return { json: { decision: x.detail, receipt: x.receipt } }
    }
  }
  await login('reviews', (path, params) => {
    assert.equal(path, '/decisions')
    assert.equal(params.get('kind'), 'review')
    return { json: { items: [one.row, two.row] } }
  })
  const note = page.getByLabel('答覆或操作理由')
  assert.equal(await button('並排').getAttribute('aria-pressed'), 'true')
  await page.getByLabel('決策排序').selectOption('blocked')
  await button('檢視證據與決策影響').click()
  await note.fill('第一筆意見')
  await button('清單').click()
  await button('核對部署').click()
  await button('檢視缺證與補件').click()
  assert.equal(await button('核准').count(), 0)
  assert.equal(await note.inputValue(), '')
  await note.fill('第二筆意見')
  await button('確認欄位').click()
  await button('檢視證據與決策影響').click()
  assert.equal(await note.inputValue(), '第一筆意見')
  const run = button('查看對應執行')
  await run.focus()
  const y = await page.evaluate(() => scrollY), count = reads.length
  await run.press('Enter')
  await page.getByRole('dialog').getByText('合成工程師').waitFor()
  await page.getByRole('dialog').getByText('事件時間軸').waitFor()
  await page.keyboard.press('Escape')
  await page.locator('[data-run]:focus').waitFor()
  assert.equal(reads.length, count + 2)
  assert.equal(await page.evaluate(() => scrollY), y)
  assert.equal(await page.getByLabel('決策排序').inputValue(), 'blocked')
  assert.equal(await note.inputValue(), '第一筆意見')
  await button('核對部署').click()
  await button('檢視缺證與補件').click()
  await button('要求更多證據').click()
  await page.getByText(new RegExp(two.receipt.receiptId)).waitFor()
  assert.deepEqual(votes, [{ vote: 'request_evidence', expected: two.binding, reason: '第二筆意見' }])
  await button('確認欄位').click()
  await run.click()
  denied = true
  await button('返回決策').click()
  await page.locator('.decision').first().waitFor({ state: 'detached' })
  assert.equal(await note.count(), 0)
})

suite('V15 待查只允許對帳，完整收據後明確交回', async ({ login, page, button, session, workspace, responses }) => {
  const root = '/workspaces/' + workspace.workspaceId
  const { row, detail, item, summary, receipt } = example(workspace.workspaceId, session.userId)
  delete detail.approval
  delete detail.policy.approval
  summary.kind = detail.policy.kind = 'takeover'
  row.kind = 'handover'
  summary.state = 'checking'
  detail.nextStep = 'check_stop'
  detail.stops = [{ state: 'unknown', runId: summary.runId, attemptId: uuid() }]
  item.detail.stops = detail.stops
  item.state = 'reconciliation_required'
  item.allowedActions = detail.allowedActions = ['reconcile']
  const path = root + '/work-items/' + item.current.workItemId
  responses[root + '/decisions/' + summary.ref.decisionId] = () => ({ json: detail, headers: { ETag: '"d' + summary.ref.revision + '"' } })
  responses[path] = () => ({ json: item, headers: { ETag: '"c' + summary.ref.revision + '"' } })
  const writes = []
  responses[path + '/actions'] = req => {
    const body = req.postDataJSON()
    assert.equal(req.headers()['if-match'], '"c' + summary.ref.revision + '"')
    assert.ok(req.headers()['idempotency-key'])
    assert.deepEqual(body, { ticket: item.ticket, expected: item.current, decision: summary.ref,
      action: writes.length ? 'return_ai' : 'reconcile', reason: '核對原嘗試' })
    writes.push(body)
    summary.ref.revision++
    Object.assign(detail.stops[0], { state: 'stopped', stopReceiptId: uuid(), releaseReceiptId: uuid(), reconciliationId: uuid() })
    summary.state = 'pending'
    item.state = 'human_running'
    detail.nextStep = 'wait'
    item.allowedActions = []
    item.decisionActions = detail.allowedActions = writes.length === 1 ? ['return_ai'] : []
    return { json: { item, receipt } }
  }
  await login('handoffs', () => ({ json: { items: [row] } }))
  await page.getByLabel('查核理由').fill('核對原嘗試')
  assert.equal(await button('交回 AI').count(), 0)
  await button('查核對帳').click()
  await page.getByText('已停止並完成對帳').waitFor()
  await button('檢視證據與決策影響').click()
  await page.getByLabel('答覆或操作理由').fill('核對原嘗試')
  await button('交回 AI').click()
  await button('交回 AI').waitFor({ state: 'detached' })
  assert.equal(writes.length, 2)
})

suite('D05 流程圖設定雙人核准及逐級通知，YAML 保留政策', async ({ login, page, button, workspace, responses, tickets }) => {
  workspace.roles.push('workspace_admin')
  const { workspaceId } = workspace
  const definition = { entryNodeId: 'review', nodes: [
    { nodeId: 'review', kind: 'stage', name: '人工審核', processor: { type: 'human', role: 'reviewer', approvalRequired: false },
      inputs: ['ticket'], outputs: [], ruleVersionIds: [] }, { nodeId: 'done', kind: 'end' },
  ], edges: [{ from: 'review', event: 'approve', priority: 0, to: 'done' }] }
  responses['/workspaces/' + workspaceId + '/workflow/draft'] = {
    draft: { workspaceId, workflowId: uuid(), draftRevision: 1, definition }, versions: [], templates: { manual: definition } }
  await login('tickets', () => ({ json: { items: tickets } }))
  await page.evaluate(id => { location.hash = '#/' + id + '/workflow' }, workspaceId)
  await page.getByRole('tab', { name: 'Agent 與 Skills' }).click()
  await page.getByLabel('設定人工決策政策').check()
  await page.getByLabel('決策類別').selectOption('approval')
  await page.getByLabel('備援群組 ID').fill(uuid())
  await page.getByLabel('工作日曆 ID').fill(uuid())
  await button('新增逐級通知').click()
  await page.getByLabel('第 1 級通知時間').fill('60')
  await page.getByLabel('核准方式').selectOption('quorum')
  await button('新增核准人').click()
  await page.getByLabel('核准人 1 · 指定人員 ID').fill(uuid())
  await page.getByLabel('核准人 2 · 指定人員 ID').fill(uuid())
  await page.getByLabel('最低核准人數').fill('2')
  await button('YAML').click()
  const yaml = await page.getByLabel('流程 YAML').inputValue()
  for (const value of ['approvalRequired: true', 'decisionPolicy:', 'afterMinutes: 60', 'mode: quorum', 'minimum: 2'])
    assert.ok(yaml.includes(value))
})
