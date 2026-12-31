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
  const search = page.getByLabel('搜尋')
  await search.fill('A+B')
  await button('清單').click()
  assert.equal(await search.inputValue(), 'A+B')
  assert.equal(calls.length, 1)
  await button('看板').click()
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

suite('無結果時清除篩選，保留我的報案範圍與看板', async ({ login, tickets, page, button }) => {
  const calls = []
  await login('reports?filter=waiting_input', (_, params) => {
    calls.push(Object.fromEntries(params))
    return { json: { items: params.has('keyword') ? [] : tickets } }
  })
  await button('看板').click()
  const search = page.getByRole('searchbox')
  await search.fill('查無此單')
  await search.press('Enter')
  await page.getByRole('status').filter({ hasText: '沒有符合' }).waitFor()
  const reset = button('清除篩選')
  await reset.focus()
  await reset.press('Enter')
  await page.locator('.ds-board').waitFor()
  assert.equal(await search.inputValue(), '')
  assert.deepEqual(calls.at(-1), { reportedByMe: 'true', limit: '50' })
  assert.equal(calls.length, 3)
  assert.equal(await page.locator('.results:focus').count(), 1)
})
