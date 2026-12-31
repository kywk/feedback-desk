const crypto = require('node:crypto')
const assert = require('node:assert/strict')
const { suite, checkPanel } = require('./desk-browser.cjs')

suite('登入失敗保留帳號並清除密碼，換頁保留側欄', async ({ login, tickets, page, button, width, workspace, responses, session }) => {
  let attempts = 0
  responses['/auth/local'] = () => attempts++ ? { json: session } : { status: 401, json: {} }
  const signIn = page.locator('[name=login]')
  const first = login('tickets', path => path ? { status: 503, json: {} } : { json: { items: tickets } }).catch(e => e)
  await page.getByRole('alert').filter({ hasText: '帳號或密碼不正確' }).waitFor()
  assert.equal(await signIn.inputValue(), 'qa')
  assert.equal(await page.locator('[name=password]').inputValue(), '')
  await page.locator('[name=password]').fill('synthetic')
  await button('登入').click()
  assert.equal(await first, undefined)

  if (width > 960) {
    await checkPanel(page, true)
    await button('收合側欄').press('Enter')
    await checkPanel(page, false)
    await button('設定').press('Enter')
    assert.deepEqual(await page.locator('.rail-menu > button').allTextContents(), ['個人設定'])
    assert.deepEqual(await page.locator('.rail-menu .ds-option').allTextContents(), ['系統', '淺色', '深色', '繁體中文', 'English'])
    await page.keyboard.press('Escape')
    await button('展開側欄').press('Enter')
  }

  // Hold the next verification open. Case data must be gone while the shell stays.
  const key = '/workspaces/' + workspace.workspaceId
  let release
  responses[key] = async () => {
    await new Promise(resolve => { release = resolve })
    return { json: workspace, headers: { ETag: '"session"' } }
  }
  const nav = width > 960 ? page.locator('nav.rail') : page.locator('header.bar')
  await nav.evaluate(el => { el.dataset.kept = 'yes' })
  const open = async label => {
    if (width <= 960) await button('開啟側欄').click()
    await button(label).click()
  }
  await open('我要報案')
  await page.locator('main[aria-busy=true] h1').filter({ hasText: '我要報案' }).waitFor()
  assert.equal(await page.locator('[data-ticket]').count(), 0)
  // A second choice wins over the pending one.
  await open('首頁')
  responses[key] = workspace
  release()
  await open('全部工單')
  await page.locator('[data-ticket]').first().waitFor()
  assert.equal(await nav.getAttribute('data-kept'), 'yes')
  // The whole row opens the case.
  await page.locator('article.ticket').first().click({ position: { x: 4, y: 4 } })
  await page.locator('dialog.ticket-detail').getByRole('alert').waitFor()
  await button('返回清單').click()
  await page.locator('[data-ticket="' + tickets[0].ticketId + '"]:focus').waitFor()
})

suite('頁面無法呈現時改顯示提示，導覽仍可使用', async ({ login, tickets, page, button, width, workspace, responses }) => {
  workspace.roles = ['developer', 'workspace_admin']
  const key = '/workspaces/' + workspace.workspaceId
  // A response of the wrong shape breaks rendering, not the request.
  responses[key + '/analysis-policy'] = { items: [] }
  await login('tickets', () => ({ json: { items: tickets } }))
  await page.evaluate(id => { location.hash = '#/' + id + '/settings?filter=policy' }, workspace.workspaceId)
  const alert = page.getByRole('alert').filter({ hasText: '此頁面發生錯誤，內容已清除' })
  await alert.getByRole('button', { name: '重新整理頁面' }).waitFor()
  if (width <= 960) await button('開啟側欄').click()
  await button('全部工單').click()
  await page.locator('[data-ticket]').first().waitFor()
  assert.equal(await alert.count(), 0)
})

suite('V25 管理員僅讀流程草稿，撤權後清空並拒收舊驗權結果', async ({ login, tickets, page, workspace, responses }) => {
  workspace.roles = ['developer', 'workspace_admin']
  await login('tickets', () => ({ json: { items: tickets } }))
  const root = '/workspaces/' + workspace.workspaceId
  responses[root + '/workflow/draft'] = { draft: { workspaceId: workspace.workspaceId, workflowId: crypto.randomUUIDv7(),
    draftRevision: 1, definition: { nodes: [], edges: [] } }, versions: [], templates: {} }
  const calls = []
  page.on('request', req => {
    const path = new URL(req.url()).pathname
    if (path.startsWith('/api/v1' + root + '/')) calls.push(path)
  })
  await page.evaluate(id => { location.hash = '#/' + id + '/workflow' }, workspace.workspaceId)
  await page.getByRole('button', { name: '套用範本' }).waitFor()
  assert.equal(await page.locator('[data-ticket]').count(), 0)
  assert.deepEqual(calls, ['/api/v1' + root + '/workflow/draft'])

  const pending = Promise.withResolvers()
  responses[root] = async () => {
    responses[root] = { ...workspace, roles: ['reporter'] }
    return pending.promise
  }
  const checking = page.waitForRequest(req => new URL(req.url()).pathname === '/api/v1' + root)
  await page.evaluate(() => window.dispatchEvent(new Event('focus')))
  await checking
  await page.evaluate(() => { location.hash = '#/choose' })
  await page.getByRole('heading', { name: '選擇工作區' }).waitFor()
  pending.resolve({ json: workspace })
  await page.getByRole('button', { name: '測試 · qa' }).click()
  await page.getByRole('heading', { name: '首頁' }).waitFor()
  await page.evaluate(id => { location.hash = '#/' + id + '/workflow' }, workspace.workspaceId)
  await page.waitForURL('**/#/' + workspace.workspaceId + '/home')
  assert.equal(await page.getByRole('button', { name: '套用範本' }).count(), 0)
  await page.evaluate(id => { location.hash = '#/' + id + '/board/' + crypto.randomUUID() }, workspace.workspaceId)
  await page.waitForURL('**/#/' + workspace.workspaceId + '/home')
  assert.equal(await page.getByRole('button', { name: '工作看板' }).count(), 0)
  assert.equal(calls.some(path => path.includes('/work-items/') || path.endsWith('/board')), false)
  responses[root] = { ...workspace, roles: ['viewer'] }
  await page.evaluate(id => { location.hash = '#/' + id + '/board' }, workspace.workspaceId)
  await page.getByRole('heading', { name: '選擇工作區' }).waitFor()
  await page.getByRole('button', { name: '測試 · qa' }).click()
  await page.getByRole('heading', { name: '工作總覽' }).waitFor()
  responses[root] = () => ({ status: 403, json: {} })
  await page.evaluate(() => window.dispatchEvent(new Event('focus')))
  await page.getByRole('heading', { name: '選擇工作區' }).waitFor()
  assert.equal(await page.locator('nav.rail, header.bar, [data-ticket]').count(), 0)
})
