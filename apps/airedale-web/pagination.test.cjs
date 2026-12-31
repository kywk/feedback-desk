const assert = require('node:assert/strict')
const { suite } = require('./desk-browser.cjs')

suite('分頁與撤權', async ({ login, tickets, page, button }) => {
  const calls = []
  let failure = 0
  await login('reports?filter=waiting_input', (_, params) => {
    calls.push(Object.fromEntries(params))
    if (failure) return { status: failure, json: {} }
    return { json: params.has('cursor') ? { items: [] } : { items: tickets, nextCursor: 'a+b' } }
  })
  assert.deepEqual(calls, [{ reportedByMe: 'true', progress: 'waiting_input', limit: '50' }])
  await button('看板').click()
  assert.deepEqual(await page.locator('.ds-lane-count').allTextContents(), ['25', '0', '25', '0'])
  assert.equal(calls.length, 1)
  await page.getByLabel('搜尋').fill('A+B')
  await page.getByLabel('來源').selectOption('jira')
  await page.getByLabel('只看未讀').check()
  await button('清單').click()
  failure = 503
  await button('下一頁').last().click()
  await page.locator('[role=alert]:focus').waitFor()
  assert.equal(await page.locator('[data-ticket]').count(), 50)
  failure = 0
  await button('下一頁').first().click()
  await page.getByText('本頁沒有符合條件的案件。').waitFor()
  assert.deepEqual(calls.at(-1), { ...calls[0], cursor: 'a+b', keyword: 'A+B', sourceKind: 'jira', unread: 'true' })
  assert.equal(await page.locator('.page-summary:focus').count(), 1)
  tickets[0].summary = '已更新'
  await button('上一頁').click()
  await page.getByText('已更新').waitFor()
  failure = 403
  await button('下一頁').first().click()
  await page.getByRole('alert').filter({ hasText: '權限' }).waitFor()
  assert.equal(await page.locator('[data-ticket], .pager').count(), 0)
})
