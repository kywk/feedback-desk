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
      async function login(destination, respond) {
        await page.route('**/*', async route => {
          const req = route.request()
          const { pathname, searchParams } = new URL(req.url())
          if (pathname === '/' || /^\/assets\/[\w.-]+$/.test(pathname))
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
        await page.goto('https://airedale.invalid/#/' + workspaceId + '/' + destination)
        await page.locator('[name=login]').fill('qa')
        await page.locator('[name=password]').fill('synthetic')
        await button('登入').click()
        await button('測試 · qa').click()
        await page.locator('[data-ticket]').first().waitFor()
      }
      await run({ login, tickets, button, page, width, workspace, responses, session })
      assert.deepEqual(errors, [])
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
    })
  })
}
module.exports = { suite }
