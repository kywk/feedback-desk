// Run after vite build. No live API or external resources.
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { readFileSync } from 'node:fs'
import { parse } from 'yaml'

const engines = createRequire(import.meta.url)(process.env.PLAYWRIGHT_PATH || 'playwright')
const { Resolution: [projection], Invitation: [invite], Verify, Link } =
  parse(readFileSync('../../contracts/agents/r9.examples.yaml', 'utf8')).valid
const { ticketId, checks: [passed] } = projection
const space = { workspaceId: 'w', organizationId: 'o', state: 'active', name: '測試', missing: [] }
const ticket = { ticketId, displayKey: 'T1', summary: '合成工單', status: 'open', control: 'active', version: 1,
  updatedAt: '2026-01-01T00:00:00Z' }
for (const engine of process.argv.length > 2 ? process.argv.slice(2) : ['chromium', 'webkit']) {
  const browser = await engines[engine].launch({ executablePath: process.env[engine.toUpperCase() + '_BIN'] })
  try {
    for (const width of [375, 768, 1280]) {
      const page = await browser.newPage({ viewport: { width, height: 900 }, serviceWorkers: 'block', timezoneId: 'UTC' })
      page.setDefaultTimeout(4000)
      const errors = [], writes = []
      page.on('pageerror', e => errors.push(e.message))
      const { evidenceDigest, ...deployment } = passed
      const resolution = structuredClone(projection)
      resolution.checks = [{ ...deployment, state: 'deployed' }]
      const workspace = { ...space, roles: ['developer'] }
      const data = {
        local: { accessToken: 'synthetic', userId: 'u', expiresAt: new Date(Date.now() + 600000).toISOString() },
        me: { displayName: '測試', kind: 'human', userId: 'u' }, organizations: { items: [space] }, u: {},
        workspaces: { items: [workspace] }, w: workspace, workbench: { workspaceId: 'w', capabilities: ['comment'], missing: [] },
        sources: { items: [] }, tickets: { items: [ticket] }, [ticketId]: ticket, messages: { items: [] }, resolution,
      }
      await page.route('**/*', route => {
        const req = route.request()
        const { origin, pathname } = new URL(req.url())
        if (origin !== 'https://collie.invalid') return route.abort()
        if (pathname === '/' || /^\/assets\/[\w.-]+$/.test(pathname))
          return route.fulfill({ path: 'dist' + (pathname === '/' ? '/index.html' : pathname) })
        const name = pathname.split('/').pop()
        if (name !== 'local' && req.headers().authorization !== 'Bearer synthetic') errors.push('auth')
        if (name !== 'local' && req.method() === 'POST') {
          writes.push({ pathname, body: req.postDataJSON(), headers: req.headers() })
          if (name === 'invitations') return route.fulfill({ status: 412 })
          if (name === 'verifications') resolution.checks = [passed]
          return route.fulfill({ status: 202, json: { operationId: ticketId, resourceId: ticketId, state: 'reconciling' } })
        }
        if (!data[name]) return route.abort()
        return route.fulfill({ json: data[name], headers: { etag: name === 'resolution' ? '"snapshot"' : '"ticket"' } })
      })
      const click = name => page.getByRole('button', { name, exact: true }).click()
      const input = name => page.locator('[name="' + name + '"]')
      async function open() {
        await page.goto('https://collie.invalid/')
        await input('login').fill('demo')
        await input('password').fill('synthetic')
        await click('本機登入')
        if (width <= 960) await page.click('.mobile-menu-btn')
        await page.click('.workspace-nav-item')
        await page.click('.ticket-link')
        await page.getByRole('heading', { name: ticket.summary }).waitFor()
      }
      async function layout() {
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth &&
          [...document.querySelectorAll('button')].every(b => b.scrollWidth <= b.clientWidth + 1)))
      }
      await open()
      await click('查看案例與驗證')
      await click('解除本單關聯')
      await page.getByText(/reconciling/).waitFor()
      assert.deepEqual(writes[0].body, Link[2])
      assert.equal(await input('steps').count(), 0)
      await page.locator('summary').filter({ hasText: '登錄人工實測' }).focus()
      await page.keyboard.press('Enter')
      const { manual } = Verify[2]
      await input('executedAt').fill(manual.executedAt.slice(0, 16))
      await input('proofId').fill(manual.proofId)
      await input('coverage').fill(manual.coverage.join('\n'))
      await input('result').selectOption('passed')
      await layout()
      await click('送出人工實測')
      await input('steps').waitFor()
      assert.deepEqual(writes[1].body, { ...Verify[2], manual: { ...manual, executedAt: '2030-01-01T01:00:00.000Z' } })
      await layout()
      await input('summary').fill(invite.summary)
      await input('version').fill(invite.version)
      await input('steps').fill(invite.steps.join('\n'))
      await click('請求本單驗收')
      await page.getByText(/版本已變更/).waitFor()
      assert.equal(await input('steps').count(), 0)
      assert.deepEqual(writes[2].body, invite)
      const keys = new Set()
      for (const [i, path] of ['case-links', 'verifications', 'invitations'].entries()) {
        assert.equal(writes[i].pathname, '/api/v1/workspaces/w/tickets/' + ticketId + '/' + path)
        assert.equal(writes[i].headers['if-match'], '"snapshot"')
        assert.ok(writes[i].headers['idempotency-key'])
        keys.add(writes[i].headers['idempotency-key'])
      }
      assert.equal(keys.size, 3)
      data.workbench.capabilities = []
      await open()
      await click('查看案例與驗證')
      await page.getByText('目前工單僅供查閱。').waitFor()
      assert.equal(await input('steps').count(), 0)
      assert.equal(await input('title').count(), 0)
      workspace.roles = ['reporter']
      await open()
      assert.equal(await page.getByText('查看案例與驗證').count(), 0)
      assert.deepEqual(errors, [])
      console.log(engine, width, 'OK')
      await page.close()
    }
  } finally { await browser.close() }
}
