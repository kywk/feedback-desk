const assert = require('node:assert/strict')
const { suite } = require('./desk-browser.cjs')

suite('E01/E05 詳情與返回', async ({ login, tickets, button, page, width }) => {
  const row = tickets[32]
  const ticket = {
    ...row, original: { summary: row.summary, description: '<原文>' },
    publishedSummary: { text: '已發布內容', origin: 'ai_confirmed' },
    control: 'awaiting_human', waitingFor: 'team', nextStep: '由團隊接手', timeline: [],
    tasks: [{ state: 'stopping', blocked: true, taskId: crypto.randomUUID() }],
    attachmentCount: 0,
  }
  const writes = []
  let stale = false
  await login('handoffs', (path, params, req) => {
    if (!path) {
      assert.equal(params.get('awaitingHuman'), 'true')
      return { json: { items: tickets } }
    }
    if (path.endsWith('/messages')) return { json: { items: [{ visibility: 'internal', body: '僅限團隊', origin: 'human' }] } }
    if (path.endsWith('/read-position')) {
      assert.equal(req.method(), 'PUT')
      assert.equal(req.headers()['if-match'], '"ticket"')
      assert.ok(req.headers()['idempotency-key'])
      writes.push(req.postDataJSON())
      if (stale) return { status: 412, json: {} }
      ticket.unread = row.unread = false
      return { json: { state: 'recorded', operationId: crypto.randomUUID(), resourceId: row.ticketId } }
    }
    return { json: ticket }
  })
  const trigger = page.locator('[data-ticket]').nth(32)
  await trigger.focus()
  const y = await page.evaluate(() => scrollY)
  await page.keyboard.press('Enter')
  await page.getByText('僅限團隊').waitFor()
  await page.locator('.ticket-detail .unread').waitFor({ state: 'detached' })
  assert.deepEqual(writes, [{ through: row.updatedAt }])
  for (const text of ['等待人工接手', 'AI 停止中', '<原文>', '已發布內容', 'AI 草擬・人工確認']) {
    await page.locator('.ticket-detail').getByText(text).waitFor()
  }
  assert.equal(await page.locator('.progress').evaluate(el => el.open), width >= 1088)
  await button('面板').click()
  await page.locator('dialog.floating').waitFor()
  await page.keyboard.press('Escape')
  await page.locator('[data-ticket]:focus').waitFor()
  assert.ok(await trigger.evaluate(el => el === document.activeElement && getComputedStyle(el).outlineStyle !== 'none'))
  assert.equal(await page.evaluate(() => scrollY), y)
  await page.keyboard.press('Enter')
  await button('單頁').click()
  await page.locator('section.ticket-detail').getByText('<原文>').waitFor()
  await button('返回清單').click()
  await page.locator('[data-ticket]:focus').waitFor()
  assert.equal(await page.evaluate(() => scrollY), y)
  stale = ticket.unread = true
  await page.keyboard.press('Enter')
  await page.getByText('案件已更新，請重新讀取。').waitFor()
  assert.equal(writes.length, 2)
})
