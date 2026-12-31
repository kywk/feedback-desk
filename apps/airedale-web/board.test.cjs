const assert = require('node:assert/strict')
const { suite } = require('./desk-browser.cjs')

suite('V27 看板移動', async ({ login, tickets, page, button, width }) => {
  const row = tickets[0]
  row.allowedActions = ['takeover', 'request_confirmation', 'close']
  const external = { ...tickets[1], sourceKind: 'jira', allowedActions: ['close', 'reconcile'] }
  const writes = []
  let reads = 0, lists = 0, failure = 0
  let etag = 'W/"weak"', override = {}
  await login('tickets', (path, params, req) => {
    if (!path) {
      lists++
      return { json: { items: [row, external, tickets[2]] } }
    }
    if (path === '/' + row.ticketId) {
      reads++
      return { json: { ...row, ...override }, headers: { ETag: etag } }
    }
    assert.equal(path, '/' + row.ticketId + '/actions')
    assert.equal(req.method(), 'POST')
    assert.equal(req.headers()['if-match'], etag)
    const key = req.headers()['idempotency-key']
    assert.ok(key && !writes.some(w => w.key === key))
    writes.push({ key, body: req.postDataJSON() })
    if (failure) return { status: failure, json: {} }
    row.progress = 'waiting_confirmation'
    return { status: 202, json: { ticketId: row.ticketId, state: 'accepted' } }
  })
  await button('看板').click()
  const move = page.getByLabel('移動 QA-0')
  const drawer = page.getByRole('dialog', { name: '確認移動 QA-0' })
  const confirm = button('確認移動')
  const focus = page.locator('[data-ticket="' + row.ticketId + '"]:focus')
  assert.equal(await page.locator('.ds-board select').count(), 1)
  assert.equal(await page.locator('.ds-board [draggable=true]').count(), 1)
  await button('來源對帳').waitFor()
  if (width === 1280) {
    await page.locator('.ds-board [draggable=true]').dragTo(page.getByRole('heading', { name: /處理中/ }))
  } else {
    await move.selectOption('takeover')
  }
  await drawer.waitFor()
  const cancel = button('取消')
  await cancel.focus()
  assert.equal(await cancel.evaluate(el => el === document.activeElement), true)
  // macOS WebKit uses Option+Tab to include buttons in keyboard navigation.
  const macWebKit = process.platform === 'darwin' && page.context().browser().browserType().name() === 'webkit'
  await page.keyboard.press(macWebKit ? 'Alt+Tab' : 'Tab')
  assert.equal(await confirm.evaluate(el => el === document.activeElement), true)
  await page.keyboard.press('Escape')
  await page.locator('.ds-board select:focus').waitFor()
  assert.equal(reads, 0)

  async function submit(action) {
    await move.selectOption(action)
    await confirm.click()
    await focus.waitFor()
  }
  await submit('takeover')
  await page.getByText(/未取得有效版本/).waitFor()
  etag = '"fresh"'
  override = { allowedActions: [] }
  await submit('close')
  override = { inputRevision: 'i2' }
  await submit('close')
  assert.equal(writes.length, 0)
  override = {}
  await move.selectOption('request_confirmation')
  assert.equal(await confirm.isDisabled(), true)
  await drawer.getByRole('textbox').fill('  公開解答內容  ')
  await confirm.focus()
  await page.keyboard.press('Enter')
  await focus.waitFor()
  assert.deepEqual(writes[0].body, { action: 'request_confirmation', body: '公開解答內容' })
  assert.deepEqual(await page.locator('.ds-lane-count').allTextContents(), ['1', '0', '2', '0'])
  failure = 412
  await submit('takeover')
  await page.getByText(/案件或權限已變更/).waitFor()
  assert.equal(lists, 6)
  failure = 403
  await move.selectOption('close')
  await confirm.click()
  await page.getByRole('alert').filter({ hasText: '權限' }).waitFor()
  assert.equal(await page.locator('[data-ticket], dialog[open]').count(), 0)
  assert.equal(reads, 6)
  assert.equal(lists, 6)
  assert.deepEqual(writes.map(w => w.body.action), ['request_confirmation', 'takeover', 'close'])
})

suite('V27 唯讀身分', async ({ login, tickets, page, button, workspace, width }) => {
  const reports = width === 375
  if (!reports) workspace.roles = [width === 768 ? 'viewer' : 'reviewer']
  tickets[0].allowedActions = ['close']
  await login(reports ? 'reports' : 'tickets', () => ({ json: { items: [tickets[0]] } }))
  await button('看板').click()
  await page.locator('.ds-card').waitFor()
  assert.equal(await page.locator('.ds-board select, .ds-board [draggable=true]').count(), 0)
})

suite('V27 重開後重讀失敗不留舊卡', async ({ login, tickets, page, button, width }) => {
  const row = { ...tickets[0], progress: 'completed', sourceState: 'closed',
    control: width === 375 ? 'active' : 'paused', allowedActions: ['reopen'] }
  let writes = 0
  await login('tickets', (path, params, req) => {
    if (!path) return writes ? { status: 503, json: {} } : { json: { items: [row] } }
    if (path === '/' + row.ticketId) return { json: row }
    assert.equal(path, '/' + row.ticketId + '/actions')
    assert.deepEqual(req.postDataJSON(), { action: 'reopen' })
    writes++
    return { status: 202, json: { ticketId: row.ticketId, state: 'accepted' } }
  })
  await button('看板').click()
  const move = page.getByLabel('移動 QA-0')
  await move.selectOption({ label: row.control === 'active' ? '待處理' : '處理中' })
  await button('確認移動').click()
  await page.locator('[role=alert]:focus').waitFor()
  assert.equal(writes, 1)
  assert.equal(await page.locator('[data-ticket]').count(), 0)
})

// WebKit 27 lays out nested grid items twice per level. The board froze here.
suite('看板搜尋取得焦點後仍可操作', async ({ login, tickets, page, button }) => {
  await login('reports?filter=waiting_input', () => ({ json: { items: tickets } }))
  await button('看板').click()
  await page.getByLabel('搜尋').fill('A')
  // The editor lays the page out again shortly after focus.
  await page.waitForTimeout(400)
  const wait = await page.evaluate(() => {
    const start = performance.now()
    document.querySelector('.ds-board').style.width = '90%'
    document.querySelector('.ds-board').getBoundingClientRect()
    return performance.now() - start
  })
  assert(wait < 1000, wait + ' ms')
})
