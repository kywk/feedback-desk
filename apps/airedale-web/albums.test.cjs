const assert = require('node:assert/strict')
const { suite } = require('./desk-browser.cjs')

suite('相簿延遲載入、重驗與鍵盤', async ({ login, tickets, button, page }) => {
  for (const ticket of tickets) ticket.attachmentCount = 4
  const files = ['一', '二', '三', '四', '私人', '草稿'].map(name => ({
    name, mediaType: 'image/png', attachmentId: crypto.randomUUID(),
    visibility: name === '私人' ? 'internal' : 'public',
    ...(name === '草稿' ? { draftId: crypto.randomUUID() } : {}),
  }))
  const requests = [], downloads = []
  let denied = false
  await login('reports', path => {
    if (!path) return { json: { items: tickets } }
    if (path.endsWith('/attachments')) {
      requests.push(path.split('/')[1])
      return { json: { items: files, nextCursor: null } }
    }
    if (path.includes('/attachments/')) {
      if (denied) return { status: 403, json: {} }
      downloads.push(path)
      return { contentType: 'application/octet-stream',
        body: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64') }
    }
    if (path.endsWith('/messages')) return { json: { items: [{ visibility: 'internal', body: '隱藏筆記' }] } }
    return { json: { ...tickets[0], unread: false, original: { description: '公開內容' },
      tasks: [], timeline: [], waitingFor: 'none', nextStep: '等待' } }
  })
  const first = page.locator('article.ticket').first()
  await first.locator('img').nth(2).waitFor()
  assert.ok(requests.length < 15 && !requests.includes(tickets.at(-1).ticketId))
  await page.locator('article.ticket').last().scrollIntoViewIfNeeded()
  await page.locator('article.ticket').last().getByText('另有 1 件').waitFor()
  await first.scrollIntoViewIfNeeded()
  assert.equal(requests.filter(id => id === tickets[0].ticketId).length, 1)
  const trigger = first.getByRole('button', { name: '附件 一' })
  await trigger.click()
  await page.locator('dialog[open] img').waitFor()
  assert.equal(downloads.filter(path => path === '/' + tickets[0].ticketId + '/attachments/' + files[0].attachmentId).length, 2)
  await page.keyboard.press('ArrowLeft')
  await page.locator('dialog[open]').getByText('4 / 4 · 四').waitFor()
  await page.keyboard.press('ArrowRight')
  await page.locator('dialog[open]').getByText('1 / 4 · 一').waitFor()
  await page.keyboard.press('Escape')
  await first.locator('.attachments button:focus').waitFor()
  await first.locator('[data-ticket]').click()
  await button('面板').click()
  await page.locator('.floating').getByRole('button', { name: '附件 一' }).click()
  await page.locator('.floating dialog[open] img').waitFor()
  assert.doesNotMatch(await page.locator('.floating').innerText(), /私人|草稿|隱藏筆記/)
  await page.keyboard.press('Escape')
  await page.locator('.floating .attachments button:focus').waitFor()
  denied = true
  await page.keyboard.press('Enter')
  await page.getByRole('alert').filter({ hasText: '權限' }).waitFor()
  assert.equal(await page.locator('article.ticket, .attachments').count(), 0)
})
