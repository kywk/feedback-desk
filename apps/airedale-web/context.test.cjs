const assert = require('node:assert/strict')
const { suite } = require('./desk-browser.cjs')
const { scenario } = require('./context-fixture.mjs')

suite('D10 分層預覽、人工審查、歷次用量及交接撤權', async ({ login, tickets, workspace, session, responses, page, button }) => {
  workspace.roles = ['workspace_admin', 'developer']
  const root = '/workspaces/' + workspace.workspaceId
  const x = scenario(workspace.workspaceId, session.userId)
  const path = root + '/runs/' + x.runId
  const headers = { ETag: '"s7"' }
  const keys = new Set()
  const write = req => {
    assert.equal(req.method(), 'POST')
    assert.equal(req.headers()['if-match'], headers.ETag)
    const key = req.headers()['idempotency-key']
    assert.ok(key && !keys.has(key))
    keys.add(key)
    return req.postDataJSON()
  }
  responses[root + '/rules'] = () => ({ json: x.rules, headers })
  responses[root + '/rules/preview'] = req => {
    const { change } = write(req)
    assert.equal(change.scope.layer, 'workspace')
    assert.equal(change.markdown, '# 合成規範')
    return { json: { ...x.preview, applicable: false, conflicts: [{ code: 'mandatory_conflict' }] } }
  }
  responses[root + '/memory'] = req => {
    const view = new URL(req.url()).searchParams.get('view')
    return { json: view === 'review' ? x.memory : { ...x.memory, view, proposals: [] }, headers }
  }
  responses[root + '/memory/reviews'] = req => {
    const body = write(req)
    assert.equal(body.revision, 3)
    assert.deepEqual(body.decision, { action: 'edit_approve', markdown: '修訂內容' })
    return { json: x.outcome }
  }
  responses[root + '/runs'] = x.list
  responses[path] = x.data
  responses[path + '/context'] = x.history
  responses[path + '/handoff'] = x.handoff
  await login('tickets', () => ({ json: { items: tickets } }))
  await page.evaluate(id => { location.hash = '#/' + id + '/context' }, workspace.workspaceId)
  const tab = name => page.getByRole('tab', { name, exact: true }).click()
  await page.getByLabel('Markdown 原始碼').fill('# 合成規範')
  await button('建立待審版本預覽').click()
  await page.getByText(/強制規範衝突/).waitFor()
  assert.equal(await button('確認建立待審版本').count(), 0)
  await tab('正式記憶')
  await page.getByText('沒有符合的有效記憶。').waitFor()
  assert.equal(await page.getByText('待審原文').count(), 0)
  await tab('記憶審查')
  await page.locator('summary').filter({ hasText: '待審 · 新增' }).click()
  await page.getByLabel('審查決定').selectOption('edit_approve')
  await page.getByLabel('Markdown 原始碼').fill('修訂內容')
  await page.getByLabel('裁決理由').fill('已核對')
  await button('確認修改後核准').click()
  await page.getByText(/已記錄版本/).waitFor()
  assert.equal(keys.size, 2)
  await tab('執行紀錄')
  await button('dba · ' + x.runId).click()
  await button('查看輸入與交接').click()
  const modal = page.getByRole('dialog')
  await modal.getByText('未載入 · 待審').first().waitFor({ state: 'attached' })
  await modal.locator('summary').filter({ hasText: '評估 · 修訂' }).click()
  await modal.getByText(/必要內容超量/).waitFor()
  assert.equal(await modal.locator('meter').count(), 14)
  responses[path + '/handoff'] = { ...x.handoff, status: 'restricted' }
  await button('重讀最新資料').click()
  await page.getByText(/已清除內容/).waitFor()
  assert.equal(await page.getByText('合成摘要').count(), 0)
})
