// Build airedale-web first. Intercept every request, including attachment contents.
const { test } = require('node:test')
const assert = require('node:assert/strict')
const path = require('node:path')
const { chromium, webkit } = require('playwright')

for (const engine of [chromium, webkit]) for (const width of [375, 768, 1280]) {
  test(engine.name() + ' 長清單相簿 ' + width, { timeout: 45000 }, t => checkAlbums(t, engine, width))
}

async function checkAlbums(t, engine, width) {
  const browser = await engine.launch()
  t.after(() => browser.close())
  const page = await browser.newPage({ viewport: { width, height: 800 } })
  page.setDefaultTimeout(10000)
  const projects = ['甲', '乙'].map(name => ({
    workspaceId: crypto.randomUUID(), state: 'active', name, roles: ['reporter'],
  }))
  const tickets = Array.from({ length: 100 }, (_, i) => ({
    ticketId: crypto.randomUUID(), displayKey: 'QA-' + i, summary: '案件 ' + i,
    status: 'open', version: 1, attachmentCount: 1,
  }))
  const file = { attachmentId: crypto.randomUUID(), visibility: 'public', mediaType: 'image/png', name: '測試.png' }
  const requests = []
  let denied = false
  let pending
  const delayed = Promise.withResolvers()
  const replies = {
    local: { accessToken: 'synthetic' },
    session: { displayName: '測試', expiresAt: new Date(Date.now() + 600000).toISOString() },
    workspaces: { items: projects, nextCursor: null },
  }
  await page.route('**/*', route => {
    const { origin, pathname } = new URL(route.request().url())
    if (origin !== 'https://airedale.invalid') return route.abort()
    if (pathname === '/' || /^\/assets\/[\w.-]+$/.test(pathname))
      return route.fulfill({ path: path.join(__dirname, 'dist', pathname === '/' ? 'index.html' : pathname) })
    const name = pathname.split('/').pop()
    if (name === 'tickets') return route.fulfill({ json: {
      items: pathname.includes(projects[0].workspaceId) ? tickets : [{ ...tickets[0], summary: '乙案' }], nextCursor: null,
    } })
    if (name === 'attachments') {
      requests.push(pathname.split('/').at(-2))
      if (pending && pathname.includes(projects[0].workspaceId)) {
        pending.resolve()
        return delayed.promise.then(() => route.fulfill({ status: 403, json: {} }))
      }
      return route.fulfill({ status: denied ? 403 : 200, json: { items: [file], nextCursor: null } })
    }
    if (name === file.attachmentId) return route.fulfill({ contentType: 'image/png',
      body: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64') })
    return replies[name] ? route.fulfill({ json: replies[name] }) : route.abort()
  })

  const button = name => page.getByRole('button', { name, exact: true })
  await page.goto('https://airedale.invalid/')
  if (width <= 800) await button('切換導覽選單').click()
  await page.locator('nav').getByText('登入').click()
  await page.getByLabel('帳號').fill('qa')
  await page.getByLabel('密碼').fill('synthetic')
  await page.locator('form button').click()
  const row = i => page.locator('[data-ticket="' + tickets[i].ticketId + '"]').locator('..')
  await row(0).locator('button.tile').waitFor()
  await page.waitForLoadState('networkidle')
  t.diagnostic('100 列初始相簿查詢 ' + requests.length)
  assert.ok(requests.length < 15)
  assert.ok(!requests.includes(tickets[99].ticketId))
  await row(99).scrollIntoViewIfNeeded()
  await row(99).locator('button.tile').click()
  await page.getByRole('dialog', { name: '附件預覽' }).waitFor()
  await page.locator('dialog img').waitFor()
  await button('關閉').click()
  await row(0).scrollIntoViewIfNeeded()
  await page.waitForLoadState('networkidle')
  assert.equal(requests.filter(id => id === tickets[0].ticketId).length, 1)

  requests.length = 0
  await button('看板').click()
  await page.locator('.board button.tile').first().waitFor()
  await page.waitForLoadState('networkidle')
  assert.ok(!requests.includes(tickets[99].ticketId))
  pending = Promise.withResolvers()
  await row(99).scrollIntoViewIfNeeded()
  await pending.promise
  await page.getByLabel('專案').selectOption(projects[1].workspaceId)
  await page.getByText('乙案', { exact: true }).waitFor()
  await row(0).locator('button.tile').waitFor()
  const oldResponse = page.waitForResponse(res => res.url().includes(projects[0].workspaceId) && res.status() === 403)
  delayed.resolve()
  await oldResponse
  await page.waitForLoadState('networkidle')
  assert.equal(await page.locator('.case').count(), 1)
  assert.equal(await page.getByRole('alert').count(), 0)
  denied = true
  await button('重新整理').click()
  await page.getByRole('alert').filter({ hasText: '無權' }).waitFor()
  assert.equal(await page.locator('.case, .tile').count(), 0)
}
