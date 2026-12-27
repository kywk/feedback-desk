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
    if (path === '/decisions') {
      assert.equal(params.get('kind'), 'handover')
      return { json: { items: [{ ticketId: row.ticketId, background: row.summary, kind: 'handover',
        reason: '等待人工接手', suggestion: '確認報案內容', risk: 'R3', impact: '指派不解除暫停' }] } }
    }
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
  await page.getByText('決策影響 · 指派不解除暫停').waitFor()
  await button('篩選等待接手的工單').click()
  const trigger = page.locator('[data-ticket]').nth(32)
  await trigger.waitFor()
  await trigger.focus()
  const y = await page.evaluate(() => scrollY)
  await page.keyboard.press('Enter')
  await page.getByText('僅限團隊').waitFor()
  await page.locator('.ticket-detail .unread').waitFor({ state: 'detached' })
  await page.getByText('可用能力 · 指派、接手').waitFor()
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

suite('審查佇列返回同頁，重讀失權清空背景與詳情', async ({ login, workspace, tickets, button, page }) => {
  workspace.roles = ['reviewer']
  let denied = false
  await login('reviews', (path, params) => {
    if (denied) return { status: 403, json: {} }
    if (path === '/decisions') {
      assert.equal(params.get('kind'), 'review')
      const next = params.has('cursor')
      if (next) assert.equal(params.get('cursor'), 'a+b')
      const row = tickets[Number(next)]
      return { json: { items: [{ ticketId: row.ticketId, background: row.summary, kind: 'review',
        reason: '審查方案', suggestion: '核對證據', risk: 'R3', impact: '變更權限' }], nextCursor: next ? undefined : 'a+b' } }
    }
    if (path.endsWith('/messages') || path.endsWith('/drafts')) return { json: { items: [] } }
    return { json: { ...tickets[1], unread: false, original: { summary: '合成原文', description: '合成內容' },
      waitingFor: 'reviewer', nextStep: '核對方案', tasks: [], timeline: [], attachmentCount: 0 } }
  })
  await button('下一頁').first().click()
  await button('案件 1').click()
  await button('單頁').click()
  await page.getByText('合成原文').waitFor()
  await button('返回清單').click()
  await page.locator('[data-ticket]:focus').waitFor()
  await page.getByText('第 2 頁', { exact: false }).waitFor()
  await button('案件 1').click()
  await page.getByText('合成原文').waitFor()
  denied = true
  await button('重新讀取').click()
  await page.getByRole('alert').filter({ hasText: '權限' }).waitFor()
  assert.equal(await page.locator('.decision,.ticket-detail').count(), 0)
})
