// Run from apps/collie-web after building. All traffic is intercepted.
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
const engines = createRequire(import.meta.url)(process.env.PLAYWRIGHT_PATH || 'playwright')
const caseId = '01900000-0000-7000-8000-000000000001'
const item = { id: '01900000-0000-7000-8000-000000000002', category: 'log', caseId, bytes: 42 }
const space = { workspaceId: 'w', organizationId: 'o', state: 'active', name: '合成', slug: 'test', roles: ['workspace_admin'], missing: [] }
const other = { ...space, workspaceId: 'x', roles: [] }
const expires = () => new Date(Date.now() + 240000).toISOString()
const responses = {
  local: { accessToken: 'session-only', userId: 'u', expiresAt: expires() },
  me: { displayName: '測試', kind: 'human', userId: 'u', platformAdmin: true },
  organizations: { items: [space] }, workspaces: { items: [space, other] }, w: space, x: other, u: {},
  workbench: { workspaceId: 'w', aiConfigured: false, capabilities: [], missing: [] },
  sources: { items: [] }, tickets: { items: [] },
}
for (const engine of process.argv.length > 2 ? process.argv.slice(2) : ['chromium', 'webkit']) {
  const browser = await engines[engine].launch({ executablePath: process.env[engine.toUpperCase() + '_BIN'] })
  try {
    for (const width of [375, 768, 1280]) {
      const page = await browser.newPage({ viewport: { width, height: 900 }, serviceWorkers: 'block' })
      page.setDefaultTimeout(4000)
      const errors = [], writes = [], keys = new Set()
      page.on('pageerror', e => errors.push(e.message))
      const policy = { category: 'log', days: 30, enabled: false }
      const data = {
        categories: [{ ...policy, bytes: 84, count: 2, cleanable: true },
          { category: 'ticket', days: null, count: 1, bytes: 18, cleanable: false, enabled: false }],
        organizationPolicy: policy, canManageOrganization: false, workspaceOverride: false, holds: [], audit: [],
      }
      let conflict = true, denied = false
      await page.route('**/*', async route => {
        const req = route.request()
        const { origin, pathname } = new URL(req.url())
        if (origin !== 'https://collie.invalid') {
          errors.push('外部請求')
          return route.abort()
        }
        if (pathname === '/' || /^\/assets\/[\w.-]+$/.test(pathname))
          return route.fulfill({ path: 'dist' + (pathname === '/' ? '/index.html' : pathname) })
        const name = pathname.split('/').pop()
        if (!pathname.includes('/retention')) return route.fulfill({ json: responses[name] ?? {} })
        if (!pathname.startsWith('/api/v1/workspaces/w/retention') || req.headers().authorization !== 'Bearer session-only')
          errors.push('範圍或身分錯誤')
        if (denied) return route.fulfill({ status: 403, json: { code: 'hidden-value' } })
        if (name === 'retention') return route.fulfill({ json: data })
        const key = req.headers()['idempotency-key']
        if (!key || keys.has(key) || req.headers()['content-type'] !== 'application/json') errors.push('寫入標頭錯誤')
        keys.add(key)
        const body = req.postDataJSON()
        writes.push([req.method(), name, body])
        if (name === 'organization-policy') data.organizationPolicy = body
        if (name === 'policy') {
          Object.assign(data.categories[0], body)
          data.workspaceOverride = true
        }
        if (name === 'hold') data.holds = body.held ? [body.caseId] : []
        if (name === 'preview') return route.fulfill({ json: {
          items: [item, { ...item, id: caseId }], previewId: 'preview-only', expiresAt: expires(),
        } })
        if (name === 'execute') {
          if (conflict) {
            conflict = false
            return route.fulfill({ status: 409, json: { code: 'hidden-value' } })
          }
          data.audit = [{ action: 'retention.purge', actorId: caseId, target: item.id, at: expires() },
            { action: 'hidden-value', actorId: 'hidden-value', target: 'hidden-value', at: expires() }]
          data.categories[0].bytes = 42
          return route.fulfill({ json: { items: [item] } })
        }
        return route.fulfill({ json: { ok: true } })
      })
      const panel = page.locator('.retention')
      const click = name => page.getByRole('button', { name, exact: true }).click()
      const see = text => panel.getByText(text).first().waitFor()
      async function workspace(index) {
        if (width <= 960) await page.click('.mobile-menu-btn')
        await page.locator('.workspace-nav-item').nth(index).click()
        if (!index) {
          await page.click('.ws-settings-btn')
          await page.getByRole('menuitem', { name: '保存與合規' }).click()
        }
      }
      async function check() {
        assert.equal(await panel.evaluate(el => document.documentElement.scrollWidth <= innerWidth &&
          [...el.querySelectorAll('button,input,select')].filter(b => b.offsetHeight).every(b =>
            b.scrollWidth <= b.clientWidth + 1 && (b.tagName === "BUTTON" ? [32, 36] : [32, 40]).includes(b.offsetHeight))), true)
        assert.doesNotMatch(await page.content(), /session-only|preview-only|hidden-value/)
        assert.equal(await page.evaluate(() => localStorage.length + sessionStorage.length), 0)
        assert.deepEqual(errors, [])
      }
      await page.goto('https://collie.invalid/')
      await page.fill('[name=login]', 'demo')
      await page.fill('[name=password]', 'demo')
      await click('本機登入')
      await workspace(0)
      await panel.locator('summary').press('Enter')
      await see('長期保存')
      assert.equal(await panel.getByText('儲存組織政策').count(), 0)
      data.canManageOrganization = true
      await click('重新整理用量')
      await panel.getByLabel('組織保存天數').fill('45')
      await click('儲存組織政策')
      await see('已儲存')
      assert.deepEqual(writes.at(-1), ['PUT', 'organization-policy', { ...policy, days: 45 }])
      await panel.getByLabel('工作區定期清理').selectOption('yes')
      await click('儲存工作區政策')
      await see('目前採用工作區設定')
      assert.deepEqual(writes.at(-1), ['PUT', 'policy', { ...policy, enabled: true }])
      await panel.getByLabel('工單 UUID').fill(caseId)
      await click('保留案件')
      await click('解除保留')
      await see('目前沒有保留案件')
      assert.deepEqual(writes.slice(-2), [true, false].map(held => ['PUT', 'hold', { caseId, held }]))
      await click('預覽清理')
      await see('預計清理（2 筆）')
      await check()
      await click('清理所列項目')
      await page.keyboard.press('Escape')
      assert.deepEqual(writes.at(-1), ['POST', 'preview', {}])
      await click('清理所列項目')
      await click('確認清理')
      await see('預覽已失效')
      assert.equal(await panel.locator('dialog').count(), 0)
      await click('預覽清理')
      await click('清理所列項目')
      await click('確認清理')
      await see('實際清理（1 筆）')
      await see('清理項目')
      assert.deepEqual(writes.at(-1), ['POST', 'execute', { previewId: 'preview-only' }])
      await check()
      await click('預覽清理')
      await see('預計清理')
      await workspace(1)
      await panel.waitFor({ state: 'detached' })
      assert.ok(!(await page.content()).includes(caseId))
      await workspace(0)
      await panel.locator('summary').click()
      await see('清理項目')
      assert.equal(await panel.locator('dialog').count(), 0)
      denied = true
      await click('重新整理用量')
      await page.getByText('存取權已變更', { exact: false }).waitFor()
      assert.ok(!(await page.content()).includes(caseId))
      assert.deepEqual(errors, [])
      await page.close()
      console.log(engine, width, 'OK')
    }
  } finally { await browser.close() }
}
