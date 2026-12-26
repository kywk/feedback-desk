// Build both web apps first. All requests stay inside Playwright.
const { chromium, webkit } = require('playwright')
const assert = require('node:assert/strict')
const path = require('node:path')
const { mkdirSync } = require('node:fs')

const sizes = [[1440, 900], [390, 844], [1024, 768], [1280, 800], [1920, 1080], [375, 800], [768, 900], [720, 450], [320, 568]]
const screens = process.env.UI_SCREENS
const space = { organizationId: 'o', workspaceId: crypto.randomUUID(), name: '線上服務', slug: 'online',
  roles: ['workspace_admin'], state: 'active', missing: [] }
const tickets = ['訂閱通知未送達', '無法選取取貨日期', '訂單頁面的數量沒有更新', '手機版搜尋結果重複', '聯絡資料儲存後未顯示'].map((summary, i) => ({
  ticketId: crypto.randomUUID(), displayKey: 'WEB-' + (420 - i), summary, description: '操作後重新整理頁面，仍然看不到最新結果。',
  category: ['通知', '物流', '訂單', '搜尋', '會員'][i], status: ['open', 'in_progress', 'waiting', 'resolved', 'closed'][i],
  reporterRef: '測試成員', reporterName: '測試成員', latestActivityAt: '2026-12-25T02:30:00Z',
  version: 1, sourceKind: 'builtin', control: 'active', allowedActions: [],
  createdAt: '2026-12-2' + (5 - i) + 'T02:30:00Z', updatedAt: '2026-12-25T02:30:00Z',
}))

async function verify(browser, product, width, height) {
  const air = product === 'airedale'
  const page = await browser.newPage({ viewport: { width, height }, deviceScaleFactor: width === 720 ? 2 : 1, reducedMotion: 'reduce' })
  const origin = 'https://' + product + '.invalid'
  const errors = []
  page.on('pageerror', error => errors.push(error.message))
  page.setDefaultTimeout(5000)
  const user = { displayName: '陳小澄', kind: 'human', userId: 'u', expiresAt: new Date(Date.now() + 600000).toISOString() }
  const data = {
    local: { accessToken: 'synthetic', userId: 'u', expiresAt: user.expiresAt },
    session: user, me: user, organizations: { items: [{ organizationId: 'o', state: 'active', name: '測試團隊' }] },
    u: { ...user, role: 'organization_admin', state: 'active' },
    workspaces: { items: [space], nextCursor: null }, [space.workspaceId]: space,
    workbench: { workspaceId: space.workspaceId, capabilities: [], missing: [] },
    tickets: { items: tickets, nextCursor: null }, [tickets[0].ticketId]: tickets[0],
  }
  let rejectLogin = true
  await page.route('**/*', route => {
    const url = new URL(route.request().url())
    if (url.origin !== origin) return route.abort()
    const name = url.pathname.split('/').pop()
    if (!name || /^\/assets\/[\w.-]+$/.test(url.pathname))
      return route.fulfill({ path: path.resolve(__dirname, '../../apps', product + '-web/dist', name ? 'assets/' + name : 'index.html') })
    if (name === 'local' && rejectLogin) return route.fulfill({ status: 401, json: {} })
    return route.fulfill({ json: data[name] ?? { items: [], nextCursor: null }, headers: { etag: '"v1"' } })
  })
  const button = name => page.getByRole('button', { name, exact: true })
  const more = button('更多功能')
  const drawer = button('切換導覽選單')
  const popup = page.locator(air ? '.account .open' : '.account-popover')
  async function clickOutsideField(field) {
    await popup.waitFor()
    await field.click()
    await popup.waitFor({ state: 'hidden' })
    await field.and(page.locator(':focus')).waitFor()
  }
  async function shot(scene) {
    assert.doesNotMatch(await page.locator('body').innerText(), /undefined|Invalid Date/)
    await page.evaluate(() => Promise.all([...document.images].map(i => i.decode())))
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), product + ' ' + scene + ' overflow ' + width)
    if (screens && browser.browserType() === chromium && sizes.slice(0, 5).some(([w]) => width === w))
      await page.screenshot({ path: path.join(screens, [product, scene, width].join('-') + '.png') })
  }
  async function escape(trigger) {
    await page.keyboard.press('Escape')
    await trigger.and(page.locator(':focus')).waitFor()
  }
  await page.goto(origin)
  if (air) {
    await page.locator('form').waitFor()
    await shot('public')
    if (width <= 800) await drawer.click()
    await button('限單查詢').click()
    await page.locator('[name=token]').waitFor()
    if (width <= 800) await drawer.click()
    await page.locator('nav').getByText('登入').click()
  }
  await page.locator('[name=login]').waitFor()
  await shot('login')
  if (!air && width === 1280) {
    await button('進入互動預覽').click()
    const toast = page.locator('.success-toast').filter({ hasText: '已重新整理預覽權限（合成範例）。' })
    async function refreshPreview() {
      await more.click()
      await page.getByRole('menuitem', { name: '重新整理權限' }).click()
      await toast.waitFor()
    }
    await refreshPreview()
    await toast.waitFor({ state: 'hidden' })
    await refreshPreview()
    await more.click()
    await page.getByRole('menuitem', { name: '離開預覽返回登入' }).click()
  }
  for (const fail of [true, false]) {
    rejectLogin = fail
    await page.fill('[name=login]', 'demo')
    await page.fill('[name=password]', 'synthetic')
    await page.locator(air ? 'form button' : '.auth-form .primary').click()
    if (fail) {
      await page.locator(air ? '.error' : '.status-banner:not(:empty)').waitFor()
      await shot('error')
    }
  }
  const mobile = width <= 960
  if (!air) {
    await page.locator('.app-shell').waitFor()
    if (mobile) await drawer.click()
    else if (width < 1280) await button('組織與工作區').click()
    await page.locator('.workspace-nav-item').click()
  }
  await page.locator(air ? '.case' : '.ticket-row').first().waitFor()
  await shot('home')
  if (air) {
    assert.equal(await button('清單').getAttribute('aria-pressed'), 'true')
    await button('看板').click()
    assert.equal(await button('看板').getAttribute('aria-pressed'), 'true')
    assert.equal(await button('清單').getAttribute('aria-pressed'), 'false')
    await page.locator('.board').waitFor()
    await shot('board')
    await button('清單').click()
    if (width <= 800) await drawer.click()
    await page.locator('header nav').getByText('新增報案').click()
    await page.locator('form [name=summary]').waitFor()
    await shot('new')
    if (width === 1280) {
      await more.click()
      await clickOutsideField(page.locator('form [name=summary]'))
    }
    await button('返回案件').click()
    await page.locator('.case').first().waitFor()
  }
  if (!air) {
    if (mobile) {
      await drawer.click()
      await shot('drawer')
    } else {
      assert.equal(await page.locator('.sidebar').evaluate(el => el.offsetWidth), 248)
      await more.click()
      await shot('expanded')
      await clickOutsideField(page.locator('[name=keyword]'))
      await button('收合左側欄').click()
      await shot('rail')
      assert.equal(await page.evaluate(() => localStorage.getItem('collie.sidebar.collapsed')), 'true')
      await page.setViewportSize({ width: 960, height })
      await drawer.waitFor()
      await page.setViewportSize({ width, height })
      await button('展開左側欄').waitFor()
      assert.equal(await page.locator('.sidebar').evaluate(el => el.offsetWidth), 68)
    }
  }
  await more.click()
  await button('登出').or(page.getByRole('menuitem', { name: '登出' })).waitFor()
  await shot('menu')
  await escape(more)
  await more.click()
  await page.mouse.click(5, 10)
  await popup.waitFor({ state: 'hidden' })
  await more.and(page.locator(':focus')).waitFor()
  if (!air && mobile) await escape(drawer)
  if (!air) {
    await button('工作區設定').click()
    await page.keyboard.press('ArrowDown')
    await page.getByRole('menuitem', { name: 'AI 代理與政策' }).and(page.locator(':focus')).waitFor()
    await escape(button('工作區設定'))
  }
  await page.locator(air ? '.case' : '.ticket-link').first().click()
  await page.locator(air ? 'dialog' : '.detail-layout').waitFor()
  await shot('detail')
  if (!air) {
    if (mobile) await drawer.click()
    await button('Collie 工作區首頁').click()
    await page.locator('.ticket-row').first().waitFor()
  }
  assert.deepEqual(errors, [])
  await page.close()
  console.log(browser.browserType().name(), product, width, 'PASS')
}

async function run() {
  if (screens) mkdirSync(screens, { recursive: true })
  for (const engine of [chromium, webkit]) {
    const browser = await engine.launch()
    try {
      for (const [width, height] of engine === chromium ? sizes : sizes.filter(([w]) => [375, 768, 1280].includes(w))) {
        for (const product of ['airedale', 'collie']) await verify(browser, product, width, height)
      }
    } finally { await browser.close() }
  }
}
run().catch(error => { console.error(error); process.exitCode = 1 })
