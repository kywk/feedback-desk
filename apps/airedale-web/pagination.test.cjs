// Run after building airedale-web. Use synthetic API pages, including a changed previous page.
const { test } = require('node:test')
const assert = require('node:assert/strict')
const path = require('node:path')
const { chromium, webkit } = require('playwright')

for (const engine of [chromium, webkit]) test(engine.name() + ' 案件分頁', async t => {
  const browser = await engine.launch()
  t.after(() => browser.close())
  for (const width of [375, 768, 1280]) await t.test(String(width), async t => {
    const page = await browser.newPage({ viewport: { width, height: 800 } })
    t.after(() => page.close())
    page.setDefaultTimeout(6000)
    const projects = ['甲', '乙'].map(name => ({
      workspaceId: crypto.randomUUID(), name, state: 'active', roles: ['workspace_admin'],
    }))
    const tickets = Array.from({ length: 500 }, (_, i) => ({
      ticketId: crypto.randomUUID(), displayKey: 'QA-' + i, summary: '案件 ' + i,
      status: i % 2 ? 'waiting' : 'open', version: 1,
    }))
    const calls = []
    let failure = 0
    await page.route('**/*', route => {
      const { origin, pathname, searchParams } = new URL(route.request().url())
      if (origin !== 'https://airedale.invalid') return route.abort()
      if (pathname === '/' || /^\/assets\/[\w.-]+$/.test(pathname))
        return route.fulfill({ path: path.join(__dirname, 'dist', pathname === '/' ? 'index.html' : pathname) })
      const name = pathname.split('/').pop()
      if (name === 'local') return route.fulfill({ json: { accessToken: 'synthetic' } })
      if (name === 'session') return route.fulfill({ json: { expiresAt: new Date(Date.now() + 600000).toISOString() } })
      if (name === 'workspaces') return route.fulfill({ json: { items: projects, nextCursor: null } })
      if (name === 'tickets') {
        const cursor = searchParams.get('cursor')
        calls.push(cursor)
        if (failure) return route.fulfill({ status: failure, json: {} })
        if (pathname.includes(projects[1].workspaceId))
          return route.fulfill({ json: { items: [], nextCursor: null } })
        const start = cursor ? tickets.findIndex(row => row.ticketId === cursor) + 1 : 0
        const items = tickets.slice(start, start + 50)
        return route.fulfill({ json: { items, nextCursor: start + 50 < tickets.length ? items.at(-1).ticketId : null } })
      }
      if (name === tickets[100]?.ticketId) {
        if (route.request().method() === 'DELETE') {
          tickets.pop()
          return route.fulfill({ json: { state: 'recorded' } })
        }
        return route.fulfill({ json: tickets[100], headers: { ETag: '"v1"' } })
      }
      return route.abort()
    })
    const button = name => page.getByRole('button', { name, exact: true })
    await page.goto('https://airedale.invalid/')
    if (width <= 800) await button('切換導覽選單').click()
    await page.locator('nav').getByText('登入').click()
    await page.getByLabel('帳號').fill('qa')
    await page.getByLabel('密碼').fill('synthetic')
    await page.locator('form button').click()
    await page.locator('.case').first().waitFor()
    t.diagnostic('首次案件查詢 ' + calls.length + '，畫面列數 ' + await page.locator('.case').count())
    assert.deepEqual(calls, [null])
    assert.equal(await page.locator('.case').count(), 50)
    await button('看板').click()
    assert.deepEqual(await page.locator('.board h2 small').allTextContents(), ['25', '0', '25', '0'])
    assert.equal(calls.length, 1)
    await button('下一頁').last().click()
    await page.getByText('案件 50', { exact: true }).waitFor()
    assert.equal(await page.locator('.case').count(), 50)
    assert.equal(await page.locator('.case strong').getByText('案件 0', { exact: true }).count(), 0)
    assert.equal(await page.locator('.page-summary:focus').count(), 1)
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
    await button('清單').click()
    failure = 503
    await button('下一頁').first().click()
    await page.getByRole('alert').waitFor()
    assert.equal(await page.locator('.case').count(), 50)
    failure = 0
    await button('下一頁').first().click()
    await page.getByText('案件 100', { exact: true }).waitFor()
    tickets[50].summary = '已更新'
    await button('上一頁').first().click()
    await page.getByText('已更新', { exact: true }).waitFor()
    assert.deepEqual(calls, [null, tickets[49].ticketId, tickets[99].ticketId, tickets[99].ticketId, tickets[49].ticketId])
    tickets.length = 101
    await button('下一頁').first().click()
    await page.getByText('案件 100', { exact: true }).waitFor()
    await button('刪單').click()
    await button('確認刪單').click()
    await page.locator('.empty').waitFor()
    assert.equal(await button('下一頁').count(), 0)
    await button('上一頁').first().click()
    await page.getByText('已更新', { exact: true }).waitFor()
    await page.getByLabel('專案').selectOption(projects[1].workspaceId)
    await page.locator('.empty').waitFor()
    assert.equal(calls.at(-1), null)
    assert.equal(await button('上一頁').count(), 0)
    await page.getByLabel('專案').selectOption(projects[0].workspaceId)
    await page.locator('.case').first().waitFor()
    failure = 403
    await button('下一頁').first().click()
    await page.getByRole('alert').filter({ hasText: '無權' }).waitFor()
    assert.equal(await page.locator('.case, .page-summary').count(), 0)
  })
})
