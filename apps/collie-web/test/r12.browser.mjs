import assert from 'node:assert/strict'
import { createRequire } from 'node:module'

const engines = createRequire(import.meta.url)(process.env.PLAYWRIGHT_PATH || 'playwright')
for (const engine of process.argv.length > 2 ? process.argv.slice(2) : ['chromium', 'webkit']) {
  const browser = await engines[engine].launch({ executablePath: process.env[engine.toUpperCase() + '_BIN'] })
  try {
    for (const [role, width, orgAdmin] of [
      ['developer', 375, false], ['reviewer', 768, false], ['viewer', 960, false], ['viewer', 1280, false],
      ['reporter', 1280, false], ['workspace_admin', 768, false], ['workspace_admin', 1280, true],
    ]) {
      const page = await browser.newPage({ viewport: { width, height: 900 } })
      page.setDefaultTimeout(4000)
      const space = { organizationId: 'o', workspaceId: 'w', name: '工作區', roles: [role], state: 'active', missing: [] }
      const ticket = { ticketId: 't', displayKey: 'T1', summary: '測試', status: 'open', sourceKind: 'jira',
        control: 'active', progress: 'approval', updatedAt: '2026-01-01T00:00:00Z', allowedActions: ['reconcile'] }
      const data = {
        local: { accessToken: 'synthetic', userId: 'u', expiresAt: new Date(Date.now() + 600000).toISOString() },
        me: { displayName: '測試', kind: 'human', userId: 'u' }, organizations: { items: [space] },
        u: orgAdmin ? { userId: 'u', kind: 'human', state: 'active', role: 'organization_admin' } : {},
        workspaces: { items: [space] }, w: space, workbench: { workspaceId: 'w', capabilities: [], missing: [] },
        sources: { items: [] }, tickets: { items: [ticket] }, t: ticket,
      }
      const writes = []
      let reads = 0
      await page.route('**/*', route => {
        const req = route.request()
        const { pathname, origin } = new URL(req.url())
        if (origin !== 'https://collie.invalid') return route.abort()
        if (pathname === '/' || /^\/assets\/[\w.-]+$/.test(pathname))
          return route.fulfill({ path: 'dist' + (pathname === '/' ? '/index.html' : pathname) })
        const name = pathname.split('/').pop()
        if (name !== 'local' && req.method() === 'POST') {
          writes.push({ headers: req.headers(), body: req.postDataJSON() })
          return route.fulfill({ status: width === 768 ? 403 : 412 })
        }
        if (name === 't') reads++
        return route.fulfill({ json: data[name] ?? {}, headers: { etag: '"fresh"' } })
      })
      const click = name => page.getByRole('button', { name, exact: true }).click()
      await page.goto('https://collie.invalid/')
      await page.fill('[name=login]', 'demo')
      await page.fill('[name=password]', 'synthetic')
      await click('本機登入')
      if (width <= 960) await page.click('.mobile-menu-btn')
      await page.click('.workspace-nav-item')
      await page.waitForSelector('.ticket-row')
      assert.equal(await page.locator('.sidebar-admin-section').count(), Number(orgAdmin))
      assert.equal(await page.locator('.ws-settings-btn').count(), Number(role === 'workspace_admin'))
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
      if (width === 1280) assert.ok(await page.locator('.table-wrapper').evaluate(el => el.scrollWidth <= el.clientWidth))
      const tabs = page.getByRole('tab')
      await tabs.first().focus()
      for (const [key, name] of [['ArrowLeft', '已解決'], ['ArrowRight', '全部工單'], ['End', '已解決'], ['Home', '全部工單'], ['ArrowRight', '待人工介入']]) {
        await page.keyboard.press(key)
        const current = page.locator('[role=tab][aria-selected=true]:focus')
        assert.ok((await current.innerText()).includes(name))
        assert.equal(await page.locator('[role=tab][tabindex="0"]').count(), 1)
      }
      assert.equal(await page.getByRole('tabpanel', { name: /待人工介入/ }).count(), 1)
      assert.equal(await page.locator('.ticket-row').count(), 1, 'approval 工單須列入待人工介入')
      await click('看板')
      assert.equal(await page.locator('.kanban-col').count(), 4)
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
      const move = page.locator('.kanban-move-select')
      if (role === 'developer' || role === 'workspace_admin') {
        if (width === 1280) await page.locator('.kanban-card').dragTo(page.locator('.kanban-col').last())
        else await move.selectOption('done')
        await page.waitForSelector('dialog:modal')
        assert.deepEqual(await page.locator('[name=moveAction] option').evaluateAll(nodes => nodes.map(n => n.value)), ['reconcile'])
        await click('確認移動')
        assert.equal(reads, 0)
        await page.fill('[name=reason]', '同步原單')
        await click('確認移動')
        if (width === 768) await page.waitForSelector('.kanban-card', { state: 'detached' })
        else await page.getByText(/版本已變更/).waitFor()
        assert.equal(reads, 1)
        assert.equal(writes.length, 1)
        assert.equal(writes[0].headers['if-match'], '"fresh"')
        assert.ok(writes[0].headers['idempotency-key'])
        assert.deepEqual(writes[0].body, { action: 'reconcile', reason: '同步原單' })
      } else {
        assert.equal(await move.count(), 0)
        assert.equal(await page.locator('[draggable=true]').count(), 0)
      }
      console.log(engine, role, width, 'PASS')
      await page.close()
    }
  } finally { await browser.close() }
}
