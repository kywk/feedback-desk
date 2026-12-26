// Run after vite build. Use a locally installed Playwright and intercept every request.
import { createRequire } from 'node:module'
import assert from 'node:assert/strict'
const require = createRequire(import.meta.url)
const engines = require(process.env.PLAYWRIGHT_PATH || 'playwright')
const { Analysis, Policy, RepositoryInput, Receipt } = require('../../../contracts/agents/r7.examples.json').valid
const r6 = require('../../../contracts/agents/r6-admin.examples.json')
const id = Policy.routes[0].definitionId
const provider = { ...r6.ProviderInput[0], id, kind: 'external', enabled: true }
const definition = { ...r6.DefinitionInput[0], id: RepositoryInput.grantId, role: 'rd', providerId: id, capabilities: ['text','read','modify'] }
const instance = { ...r6.Instance[0], state: 'paired', definitionId: definition.id }
const space = { workspaceId: 'w', organizationId: 'o', state: 'active', name: '測試', slug: 'demo', roles: ['workspace_admin', 'reviewer'], missing: [] }
const ticket = { ticketId: Analysis.ticketId, displayKey: 'T1', summary: '測試工單', updatedAt: '2026-01-01T00:00:00Z', status: 'open',
  allowedActions: ['approve', 'reject'], version: 1, sourceRevision: Analysis.sourceRevision, inputRevision: Analysis.inputRevision }
const repo = { repositoryId: id, ruleVersion: 1, config: RepositoryInput }
const responses = {
  local: { accessToken: 'synthetic', userId: 'u', expiresAt: new Date(Date.now() + 600000).toISOString() },
  me: { displayName: '測試人員', kind: 'human', userId: 'u' }, organizations: { items: [space] }, u: {}, workspaces: { items: [space] }, w: space,
  workbench: { workspaceId: 'w', aiConfigured: true, capabilities: [], missing: [] }, sources: { items: [] },
  tickets: { items: [ticket] }, [ticket.ticketId]: ticket, messages: { items: [] }, analysis: Analysis, actions: Receipt,
  'connection-grants': { items: [{ grantId: provider.grantId, workspaceId: 'w', actions: ['invoke'], serviceName: '北區服務', serviceKind: 'bridge', resourceRef: '合成服務' },
    { grantId: RepositoryInput.grantId, workspaceId: 'w', actions: ['read'], resourceRef: '程式庫' }] },
  'agent-rules': { role: 'rd', phase: 'repair', version: 0, candidates: [] },
  'agent-trials': { taskId: 'trial', mode: 'execution' },
  'agent-providers': { resourceId: id }, agents: { providers: [provider], definitions: [definition], instances: [instance] },
  pairings: { resourceId: instance.id, code: 'hidden-synthetic' }, [instance.id]: instance,
  'analysis-policy': { policyRevision: '3', policy: Policy }, repositories: [repo],
}
for (const engine of process.argv.length > 2 ? process.argv.slice(2) : ['chromium', 'webkit']) {
  const browser = await engines[engine].launch({ executablePath: process.env[engine.toUpperCase() + '_BIN'] })
  try {
    for (const width of [375, 768, 1280]) {
      const page = await browser.newPage({ viewport: { width, height: 900 }, serviceWorkers: 'block' })
      const writes = [], errors = []
      let registered = false, defined = false
      page.on('pageerror', e => errors.push(e.message))
      page.setDefaultTimeout(3500)
      await page.route('**/*', route => {
        const req = route.request()
        const { origin, pathname } = new URL(req.url())
        if (origin !== 'https://collie.invalid') return route.abort()
        if (pathname === '/' || /^\/assets\/[\w.-]+$/.test(pathname))
          return route.fulfill({ path: 'dist' + (pathname === '/' ? '/index.html' : pathname) })
        const name = pathname.split('/').pop()
        if (name !== 'local' && req.headers().authorization !== 'Bearer synthetic') errors.push('auth')
        if (req.method() !== 'GET') writes.push({ name, body: req.postDataJSON(), headers: req.headers() })
        if (name === 'agent-providers' && req.method() === 'POST') registered = true
        if (name === 'agents' && req.method() === 'POST') defined = true
        const json = name === 'agents' ? req.method() === 'POST' ? { resourceId: definition.id } : {
          providers: registered ? [provider] : [], definitions: defined ? [definition, { ...definition, id, role: 'pm' }] : [], instances: defined ? [instance] : [],
        } : pathname.includes('/agents/') && name === definition.id ? definition : name === id ? pathname.includes('/agent-providers/') ? {
          providerId: id, registration: provider, binding: { state: 'active' }, sync: { state: 'never' }, version: 1,
        } : pathname.includes('/agents/') ? definition : repo : responses[name]
        if (!json) return route.abort()
        return route.fulfill({ json, headers: { etag: '"v1"' }, status: name === 'actions' ? 202 : 200 })
      })
      const click = name => page.getByRole('button', { name, exact: true }).click()
      const input = name => page.locator('[name="' + name + '"]')
      async function check() {
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth &&
          [...document.querySelectorAll('button')].every(b => b.scrollWidth <= b.clientWidth + 1)), true)
        assert.doesNotMatch(await page.content(), /hidden-synthetic/)
        assert.deepEqual(errors, [])
      }
      try {
        await page.goto('https://collie.invalid/')
        await input('login').fill('demo')
        await input('password').fill('synthetic')
        await click('本機登入')
        if (width <= 960) await page.click('.mobile-menu-btn')
        await page.click('.workspace-nav-item')
        await page.click('.ws-settings-btn')
        await page.getByRole('menuitem', { name: 'AI 代理與政策' }).click()
        await page.getByRole('tab', { name: 'Agent 管理' }).click()
        await input('grantId').selectOption({ label: '北區服務 · 合成服務 · 可呼叫' })
        await input('type').selectOption('bridge')
        await click('新增服務')
        await input('phase').selectOption('repair')
        assert.deepEqual(writes.at(-1).body, r6.ProviderInput[0])
        await page.getByText('更多能力與指引').click()
        await page.locator('[value="modify"]').check()
        await click('建立角色定義')
        await page.getByText('已建立角色，尚未變更派工規則。').waitFor()
        assert.deepEqual(writes.at(-1).body.capabilities, ['text', 'read', 'modify'])
        await click('試跑範例')
        await page.keyboard.press('Escape')
        await page.locator('dialog').waitFor({ state: 'detached' })
        assert.equal(writes.some(w => w.name === 'agent-trials'), false)
        await click('試跑範例')
        await click('確認試跑')
        await page.getByText(/已受理試跑/).waitFor()
        assert.deepEqual(writes.at(-1).body, { definitionId: definition.id, sampleId: 'synthetic_basic', confirmed: true })
        await input('instanceName').fill('runner-2')
        await click('建立實例並發碼')
        await page.getByText('複製一次性配對碼').waitFor()
        await page.getByText('已儲存。').waitFor()
        assert.equal(writes.at(-1).headers['if-match'], '"v1"')
        await check()
        await page.getByText('配對實例', { exact: true }).click()
        await click('撤銷實例')
        await click('確認撤銷實例')
        await page.locator('dialog').waitFor({ state: 'detached' })
        await page.waitForFunction(() => !document.querySelector('.agents button').disabled)
        assert.equal(writes.at(-1).name, instance.id)
        await page.getByRole('tab', { name: '分析政策' }).click()
        await input('mode').selectOption('controlled_repair')
        await input('minutes').fill('42')
        await click('新增路由')
        await page.getByText('移除路由').last().click()
        await click('發布分析政策')
        await page.getByText('已儲存。').waitFor()
        assert.deepEqual(writes.at(-1).body, { ...Policy, mode: 'controlled_repair', minutes: 42 })
        await check()
        await page.getByRole('tab', { name: '程式庫' }).click()
        await click('編輯規則')
        await input('path0').fill('src/test/**')
        await click('新增規則')
        await page.getByText('移除規則').last().click()
        await click('發布新版規則')
        await page.getByText('已儲存。').waitFor()
        assert.equal(writes.at(-1).body.rules[0].pathPattern, 'src/test/**')
        await check()
        if (width <= 960) await page.click('.mobile-menu-btn')
        await page.click('.workspace-nav-item')
        await page.click('.ticket-link')
        for (const [action, label] of [['approve', '核准方案'], ['reject', '退回方案']]) {
          const trigger = page.getByRole('button', { name: label, exact: true })
          await trigger.click()
          assert.equal(await page.locator('dialog button:focus').count(), 1)
          await page.keyboard.press('Escape')
          await page.locator('dialog').waitFor({ state: 'detached' })
          assert.equal(await trigger.evaluate(button => button === document.activeElement), true)
          if (action === 'approve') {
            await page.keyboard.press(engine === 'webkit' ? 'Alt+Tab' : 'Tab')
            assert.equal(await page.locator('button:focus').textContent(), '退回方案')
          }
          await trigger.press('Enter')
          await click('返回')
          assert.equal(await trigger.evaluate(button => button === document.activeElement), true)
          await click(label)
          await input('reason').fill('核對')
          await check()
          await click('確認' + label)
          await page.getByText(/已受理/).waitFor()
          assert.deepEqual(writes.at(-1).body, { action, planId: Analysis.plan.planId, planRevision: '1', policyRevision: '3', reason: '核對' })
        }
        console.log(engine, width, 'OK')
      } catch (error) {
        console.log(engine, width, errors, (await page.locator('body').innerText()).slice(-450))
        throw error
      } finally { await page.close() }
    }
  } finally { await browser.close() }
}
