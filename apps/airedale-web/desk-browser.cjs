// Run against the production build. No passthrough to the network.
const { test } = require('node:test')
const assert = require('node:assert/strict')
const path = require('node:path')
const { chromium, webkit } = require('playwright-core')

function suite(name, run) {
  for (const engine of [chromium, webkit]) test(engine.name() + ' ' + name, async t => {
    const browser = await engine.launch({ executablePath: engine === webkit
      ? process.env.WEBKIT_EXECUTABLE : process.env.CHROMIUM_EXECUTABLE })
    t.after(() => browser.close())
    for (const width of [375, 768, 1280]) await t.test(String(width), async t => {
      const page = await browser.newPage({ viewport: { width, height: 800 }, offline: true, serviceWorkers: 'block' })
      t.after(() => page.close())
      page.setDefaultTimeout(5000)
      const errors = []
      page.on('pageerror', e => errors.push(e.message))
      const workspaceId = crypto.randomUUID(), organizationId = crypto.randomUUID(), userId = crypto.randomUUID()
      const session = { userId, accessToken: 'synthetic', expiresAt: new Date(Date.now() + 120000).toISOString() }
      const workspace = { workspaceId, organizationId, name: '測試', slug: 'qa', state: 'active', roles: ['developer'] }
      const root = '/workspaces/' + workspaceId + '/tickets'
      const responses = {
        '/auth/local': session, '/auth/session/workspace': session,
        '/auth/session': { kind: 'human', userId, workspaceId, organizationId },
        '/organizations': { items: [{ organizationId, state: 'active', name: '組織' }] },
        ['/organizations/' + organizationId + '/workspaces']: { items: [workspace] },
        ['/organizations/' + organizationId + '/me/overview']: { organizationId, asOf: new Date().toISOString(),
          workspaces: [{ workspaceId, favorite: false, pendingCount: 0 }], total: 0, filteredTotal: 0, items: [] },
        ['/organizations/' + organizationId + '/me/favorites']: { workspaceIds: [] },
        ['/workspaces/' + workspaceId]: workspace,
        ['/workspaces/' + workspaceId + '/workbench']: {
          workspaceId, capabilities: ['assign', 'takeover'], missing: ['ai'], aiConfigured: false,
        },
      }
      const tickets = Array.from({ length: 50 }, (_, i) => ({
        ticketId: crypto.randomUUID(), displayKey: 'QA-' + i, summary: '案件 ' + i, unread: true,
        sourceKind: 'builtin', sourceState: 'open', progress: i % 2 ? 'waiting_input' : 'received',
        control: 'active', updatedAt: '2026-01-01T00:00:00Z', allowedActions: [], round: 1,
        controlVersion: 1, sourceRevision: '1', inputRevision: '1',
      }))
      const button = name => page.getByRole('button', { name, exact: true })
      async function open(destination, respond) {
        await page.route('**/*', async route => {
          const req = route.request()
          const { pathname, searchParams } = new URL(req.url())
          if (pathname === '/' || /^\/(theme\.js|assets\/[\w.-]+)$/.test(pathname))
            return route.fulfill({ path: path.join(__dirname, 'dist', pathname === '/' ? 'index.html' : pathname) })
          const key = pathname.slice('/api/v1'.length)
          const known = responses[key]
          if (typeof known === 'function') return route.fulfill(await known(req))
          if (known) return route.fulfill({ json: known, headers: { ETag: '"session"' } })
          if (key === '/workspaces/' + workspaceId + '/decisions')
            return route.fulfill(await respond('/decisions', searchParams, req))
          if (!key.startsWith(root)) return route.abort()
          assert.equal(req.headers().authorization, 'Bearer synthetic')
          const reply = await respond(key.slice(root.length), searchParams, req)
          return route.fulfill({ headers: { ETag: '"ticket"' }, ...reply })
        })
        await page.goto('https://airedale.invalid/#/' + destination)
      }
      async function login(destination, respond) {
        await open(workspaceId + '/' + destination, respond)
        await page.locator('[name=login]').fill('qa')
        await page.locator('[name=password]').fill('synthetic')
        await button('登入').click()
        await button('測試 · qa').click()
        await page.locator('[data-ticket]').first().waitFor()
      }
      await run({ open, login, tickets, button, page, width, workspace, responses, session })
      assert.deepEqual(errors, [])
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
    })
  })
}
async function checkPanel(page, expanded) {
  const name = expanded ? '收合側欄' : '展開側欄'
  const toggle = page.getByRole('button', { name, exact: true })
  assert.equal(await toggle.getAttribute('aria-expanded'), String(expanded))
  const x = (expanded ? 248 : 68) + 20
  assert.deepEqual(await toggle.boundingBox(), { x, y: 14, width: 36, height: 36 })
  const icon = toggle.locator('svg')
  assert.deepEqual(await icon.boundingBox(), { x: x + 7, y: 21, width: 22, height: 22 })
  for (const [key, value] of Object.entries({
    viewBox: '0 0 24 24', fill: 'none', stroke: 'currentColor', 'stroke-width': '1.8',
    'stroke-linecap': 'round', 'stroke-linejoin': 'round', 'aria-hidden': 'true',
  })) assert.equal(await icon.getAttribute(key), value)
  const arrow = expanded ? 'm6-12-3 3 3 3' : 'm4-12 3 3-3 3'
  assert.equal(await icon.locator('path').getAttribute('d'),
    'M3 5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2ZM9 3v18' + arrow)
}

module.exports = { suite, checkPanel }
