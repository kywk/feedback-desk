const assert = require('node:assert/strict')
const { suite } = require('./desk-browser.cjs')
const { sample } = require('./run-fixture.mjs')
const fixture = require('./agent-fixture.cjs')

suite('D09 監控清單、待查限制、決策草稿、Esc 重驗定位與撤權', async ({ page, button, login, tickets, responses, workspace, session, width }) => {
  const root = '/workspaces/' + workspace.workspaceId
  const { data, list, run, runId, reservation, item, summary, detail, receipt } = sample(workspace.workspaceId, session.userId)
  const path = root + '/runs/' + runId
  const stop = { state: 'unknown', runId, attemptId: reservation.attemptId }
  Object.assign(run, { state: 'pending', stop, allowedActions: ['reconcile'],
    incident: { code: 'CONNECTION_LOST', reason: 'missed_heartbeats' } })
  summary.state = 'checking'
  detail.nextStep = 'check_stop'
  detail.stops = item.detail.stops = [stop]
  item.state = 'reconciliation_required'
  item.allowedActions = detail.allowedActions = ['reconcile']
  let reads = 0, writes = 0, denied = false
  responses[root + '/runs'] = () => { reads++; return { json: list } }
  responses[path] = () => denied ? { status: 403, json: {} } : { json: data, headers: { ETag: '"run"' } }
  responses[path + '/actions'] = req => {
    assert.equal(req.headers()['if-match'], '"run"')
    assert.ok(req.headers()['idempotency-key'])
    assert.deepEqual(req.postDataJSON(), { action: 'reconcile', synthetic: true, attemptId: reservation.attemptId, expected: run.context })
    writes++
    return { json: { receipt, run } }
  }
  responses[root + '/decisions/' + summary.ref.decisionId] = detail
  responses[root + '/work-items/' + item.current.workItemId] = item
  await login('tickets', () => ({ json: { items: tickets } }))
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.evaluate(id => { location.hash = '#/' + id + '/tasks' }, workspace.workspaceId)
  const row = button('dba · ' + runId)
  await page.getByLabel('執行狀態', { exact: true }).selectOption('check')
  await row.focus()
  const y = await page.evaluate(() => scrollY)
  await row.press('Enter')
  const modal = page.getByRole('dialog')
  await modal.getByText('事件時間軸').waitFor()
  assert.equal(await modal.evaluate(el => getComputedStyle(el).animationName), 'none')
  assert.ok(await modal.evaluate(el => el.scrollWidth <= el.clientWidth))
  const rect = await modal.boundingBox()
  assert.ok(width > 960 ? Math.abs(rect.x + rect.width - width) < 2 : Math.abs(rect.x * 2 + rect.width - width) < 2)
  assert.equal(await button('重派').count(), 0)
  assert.equal(await button('停止').count(), 0)
  await button('查核對帳').click()
  await button('確認查核對帳').click()
  await modal.getByText(new RegExp(receipt.receiptId)).waitFor()
  assert.equal(writes, 1)
  const link = button('查看對應決策')
  await link.click()
  const note = page.getByLabel('查核理由')
  await note.fill('查核原嘗試')
  await page.keyboard.press('Escape')
  await page.waitForFunction(() => document.activeElement?.textContent === '查看對應決策')
  await link.click()
  assert.equal(await note.inputValue(), '查核原嘗試')
  await page.keyboard.press('Escape')
  await link.waitFor()
  await page.keyboard.press('Escape')
  await page.locator('[data-run-row]:focus').waitFor()
  assert.equal(reads, 2)
  assert.equal(await page.evaluate(() => scrollY), y)
  assert.equal(await page.getByLabel('執行狀態', { exact: true }).inputValue(), 'check')
  assert.equal(await row.getAttribute('aria-pressed'), 'true')
  await row.click()
  await link.click()
  await note.waitFor()
  denied = true
  await page.keyboard.press('Escape')
  await modal.waitFor({ state: 'detached' })
  assert.equal(await row.count(), 0)
  assert.equal(await note.count(), 0)
  assert.equal(writes, 1)
})

suite('D08 工作區政策與階段覆寫預覽，矛盾期限禁止送出', async ({ page, button, workspace, responses, login, tickets }) => {
  workspace.roles.push('workspace_admin')
  const { resources, skill, impact } = fixture(workspace.workspaceId)
  const path = '/workspaces/' + workspace.workspaceId
  const { policy } = sample().data
  resources.policy.runPolicy = policy
  responses[path + '/agent-resources'] = resources
  responses[path + '/skills'] = { items: [skill] }
  const changes = []
  responses[path + '/agent-resources/preview'] = req => {
    changes.push(req.postDataJSON())
    return { json: impact }
  }
  await login('tickets', () => ({ json: { items: tickets } }))
  await page.evaluate(id => { location.hash = '#/' + id + '/settings?filter=agents:work' }, workspace.workspaceId)
  await page.getByLabel('覆寫工作區執行政策').check()
  const lease = page.getByLabel('短租期（秒）')
  await lease.fill('90')
  assert.ok(await button('預覽階段變更').isDisabled())
  await lease.fill('135')
  await button('預覽階段變更').click()
  await button('取消預覽').click()
  assert.deepEqual(changes[0].stage.runPolicy, { ...policy, leaseSeconds: 135 })
  await page.getByLabel('資源管理', { exact: true }).selectOption('派工政策')
  assert.equal(await lease.inputValue(), '120')
  await page.getByLabel('無進展警告（秒）').fill('1200')
  assert.ok(await button('預覽政策變更').isDisabled())
  await page.getByLabel('無進展警告（秒）').fill('550')
  await button('預覽政策變更').click()
  await button('確認套用').waitFor()
  assert.deepEqual(changes[1].policy.runPolicy, { ...policy, warnSeconds: 550 })
  assert.equal(changes[1].policy.organizationConcurrency, undefined)
})
