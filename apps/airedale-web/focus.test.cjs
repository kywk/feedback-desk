// Run after make build-airedale-web with Playwright available on NODE_PATH.
const { chromium, webkit } = require('playwright')
const { test } = require('node:test')
const assert = require('node:assert/strict')
const path = require('node:path')

for (const engine of [chromium, webkit]) {
  test(engine.name(), async t => {
    const browser = await engine.launch({ executablePath: engine === webkit ? process.env.WEBKIT_EXECUTABLE : undefined })
    t.after(() => browser.close())
    for (const width of [375, 768, 1280]) await t.test(String(width), async t => {
      const page = await browser.newPage({ viewport: { width, height: 800 } })
      t.after(() => page.close())
      page.setDefaultTimeout(3000)
      const workspaceId = crypto.randomUUID()
      const ticket = { ticketId: crypto.randomUUID(), displayKey: 'QA-1', summary: '測試', status: 'open', version: 1 }
      const tickets = '/workspaces/' + workspaceId + '/tickets'
      const replies = {
        'POST /auth/local': { accessToken: 'synthetic' },
        'GET /auth/session': { displayName: '測試', expiresAt: new Date(Date.now() + 60000).toISOString() },
        'GET /workspaces': { items: [{ workspaceId, name: '測試', state: 'active', roles: ['workspace_admin'] }], nextCursor: null },
        ['GET ' + tickets]: { items: [ticket], nextCursor: null },
        ['GET ' + tickets + '/' + ticket.ticketId]: ticket,
        ['DELETE ' + tickets + '/' + ticket.ticketId]: { state: 'recorded' },
      }
      await page.route('**/*', route => {
        const request = route.request()
        const { pathname } = new URL(request.url())
        if (pathname === '/' || /^\/assets\/[\w.-]+$/.test(pathname))
          return route.fulfill({ path: path.join(__dirname, 'dist', pathname === '/' ? 'index.html' : pathname) })
        const json = replies[request.method() + ' ' + pathname.slice('/api/v1'.length)]
        return json ? route.fulfill({ json, headers: { ETag: '"v1"' } }) : route.abort()
      })
      async function checkFocus(locator) {
        assert.ok(await locator.isVisible())
        assert.ok(await locator.evaluate(el => {
          const style = getComputedStyle(el)
          return document.activeElement === el && style.outlineStyle !== 'none' && parseFloat(style.outlineWidth) > 0
        }), 'Expected visible focus on ' + locator)
      }
      const button = name => page.getByRole('button', { name, exact: true })
      await page.goto('https://airedale.invalid/')
      await page.locator('nav').waitFor({ state: 'attached' })
      await page.keyboard.press('Tab')
      if (width <= 800) {
        await checkFocus(button('切換導覽選單'))
        await page.keyboard.press('Enter')
      }
      await checkFocus(button('公開報案'))
      await page.keyboard.press('Alt+Tab')
      await checkFocus(button('限單查詢'))
      await page.locator('nav').getByText('登入').click()
      await page.getByLabel('帳號').fill('admin')
      await page.getByLabel('密碼').fill('synthetic')
      await page.locator('form button').click()
      const trigger = button('刪單')
      await trigger.click()
      await page.locator('dialog').waitFor()
      await page.keyboard.press('Tab')
      await checkFocus(button('取消'))
      await page.keyboard.press('Alt+Tab')
      await checkFocus(button('確認刪單'))
      await page.keyboard.press('Escape')
      await page.locator('dialog').waitFor({ state: 'hidden' })
      await checkFocus(trigger)
      await trigger.click()
      await button('確認刪單').click()
      await page.getByText('已刪除案件 QA-1').waitFor()
      await checkFocus(page.getByRole('combobox', { name: '專案' }))
    })
  })
}
