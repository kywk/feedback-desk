const assert = require('node:assert/strict')
const path = require('node:path')
const { suite } = require('./desk-browser.cjs')

const preview = path.resolve(__dirname, '../../local/u104-preview')
const stored = page => page.evaluate(() => [localStorage.getItem('dogstack.locale'), document.documentElement.lang])

// Every visible word, name, hint and option that is still Chinese, and every control whose words are cut off.
function audit(selector) {
  const han = /[\u3000-\u303f\u4e00-\u9fff\uff00-\uffef]/, found = [], cut = []
  for (const el of document.querySelector(selector).querySelectorAll('*')) {
    // Each language keeps its own name.
    if (el.closest('svg, .ds-pref .ds-option')) continue
    if (!el.checkVisibility({ visibilityProperty: true }) && !el.closest('select')) continue
    for (const name of ['aria-label', 'title', 'placeholder', 'alt', 'label']) if (han.test(el.getAttribute(name) ?? '')) found.push(el.getAttribute(name))
    for (const node of el.childNodes) if (node.nodeType === 3 && han.test(node.data)) found.push(node.data.trim())
    if (el.matches('button, .ds-tab, .ds-status, th, dt, h1, h2, select') && el.clientWidth > 1 &&
      !el.matches('.ticket-link, .ds-card-title') && el.scrollWidth > el.clientWidth + 1) cut.push(el.localName + ' ' + el.textContent)
  }
  return { found: [...new Set(found)], cut }
}
async function english(page, place, data = [], selector = 'body') {
  const { found, cut } = await page.evaluate(audit, selector)
  assert.deepEqual(found.filter(text => !data.some(item => typeof item === 'string' ? text.includes(item) : item.test(text))), [], place)
  assert.deepEqual(cut, [], place)
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), place)
}
const set = (page, value) => page.evaluate(value => window.dogstackLocale.set(value), value)

suite('語言在登入頁與側欄切換，保留輸入並記住選擇', async ({ open, page, button, width, responses, session }) => {
  let body
  responses['/auth/local'] = request => { body = request.postDataJSON(); return { status: 401, json: {} } }
  await open('login')
  await page.locator('[name=login]').fill('qa')
  await page.locator('[name=password]').fill('synthetic')
  await button('登入').click()
  await page.getByRole('alert').filter({ hasText: '帳號或密碼不正確' }).waitFor()
  assert.deepEqual(await stored(page), [null, 'zh-TW'])
  // Typed but not sent, so nothing but the field holds it.
  await page.locator('[name=login]').fill('someone')
  await page.locator('[name=password]').fill('synthetic')
  await button('顯示設定').click()
  const rows = page.locator('.ds-prefs .ds-pref')
  assert.deepEqual(await rows.locator('> span').allTextContents(), ['主題', '語言'])
  await button('English').click()
  assert.deepEqual(await rows.locator('> span').allTextContents(), ['Theme', 'Language'])
  assert.ok(await rows.last().isVisible())
  assert.deepEqual(await stored(page), ['en', 'en'])
  assert.deepEqual([await page.locator('[name=login]').inputValue(), await page.locator('[name=password]').inputValue()], ['someone', 'synthetic'])
  assert.match(await page.getByRole('alert').innerText(), /password/)
  assert.match(await page.title(), /Sign in/)
  await english(page, 'login')
  await page.keyboard.press('Escape')
  await button('Sign in').click()
  await page.waitForFunction(() => document.querySelector('[name=password]').value === '')
  assert.deepEqual(body, { login: 'someone', password: 'synthetic' })

  responses['/auth/local'] = session
  await page.reload()
  await page.getByRole('heading', { name: 'Sign in to Airedale' }).waitFor()
  await page.locator('[name=login]').fill('qa')
  await page.locator('[name=password]').fill('synthetic')
  await button('Sign in').click()
  await button('測試 · qa').waitFor()
  await english(page, 'choose', ['測試', '組織'])
  await button('測試 · qa').click()
  await page.locator('h1').waitFor()
  if (width <= 960) await button('Open sidebar').click()
  await button('Settings').press('Enter')
  const language = page.getByRole('group', { name: 'Language', exact: true })
  assert.equal(await language.locator('[aria-pressed=true]').innerText(), 'English')
  await language.getByRole('button', { name: '繁體中文' }).press('Enter')
  assert.deepEqual(await stored(page), ['zh-TW', 'zh-TW'])
  assert.ok(await page.getByRole('group', { name: '語言', exact: true }).isVisible())
  assert.ok(await page.getByRole('navigation', { name: '主導覽' }).isVisible())
})

suite('公開頁可由顯示設定換語言，保留輸入', async ({ open, page, button, workspace }) => {
  await open('public')
  await page.locator('h1').waitFor()
  await button('顯示設定').click()
  await button('English').click()
  await page.keyboard.press('Escape')
  await english(page, 'public')
  const [display, link] = await Promise.all([button('Display').boundingBox(), page.getByRole('link', { name: 'Sign in' }).boundingBox()])
  assert.ok(link.x + link.width <= display.x || link.y >= display.y + display.height, JSON.stringify([display, link]))
  await page.locator('input').first().fill(workspace.workspaceId)
  await set(page, 'zh-TW')
  assert.equal(await page.locator('input').first().inputValue(), workspace.workspaceId)
  await set(page, 'en')
  await page.evaluate(() => { location.hash = '#/lookup' })
  await page.getByRole('heading', { name: 'Look up a report' }).waitFor()
  await english(page, 'lookup')
})

suite('正式頁面即時切換後不殘留中文', async ({ login, tickets, page, button, width, workspace, responses }) => {
  workspace.roles = ['developer', 'reviewer', 'workspace_admin']
  tickets.forEach((t, i) => { t.summary = 'Case ' + i })
  tickets[0].allowedActions = ['takeover', 'close', 'assign']
  const queries = []
  const ticket = { ...tickets[0], unread: false, original: { summary: 'Original', description: 'Text' }, waitingFor: 'team', nextStep: 'Take over',
    tasks: [], timeline: [{ at: tickets[0].updatedAt, progress: 'received', origin: 'human', text: 'Text' }], attachmentCount: 0 }
  const message = (commentId, visibility) => ({ commentId, visibility, authorName: 'A', occurredAt: ticket.updatedAt, body: 'Message', origin: 'human' })
  responses['/organizations'].items[0].name = 'Org'
  Object.assign(workspace, { name: '測試', missing: ['grants', 'sources'], autoTriage: true, publicReporting: false,
    confirmationPolicy: { reminderDays: [3], expireAfterDays: 14 } })
  await login('tickets', (path, query) => {
    if (!path) { queries.push(String(query)); return { json: { items: tickets.slice(0, 4) } } }
    if (path.endsWith('/analysis')) return { json: { ticketId: ticket.ticketId, inputRevision: '1', sourceRevision: '1', gaps: ['Setup'],
      pm: { summary: 'Summary', risk: 'R3', missing: [], evidenceRefs: [] } } }
    if (path.endsWith('/messages')) return { json: { items: [message('a', 'public'), message('b', 'internal')] } }
    if (/\/(drafts|resolution)$/.test(path)) return { json: { items: [], ticketId: ticket.ticketId, cases: [], deliveries: [] } }
    return { json: ticket }
  })
  const data = ['測試']
  // Load in Chinese, then switch, so that words kept from before the switch show up.
  async function scan(place, selector) {
    await set(page, 'en')
    await english(page, place, data, selector)
    await set(page, 'zh-TW')
  }
  await scan('list')
  assert.match(await page.title(), /全部工單/)
  await button('看板').click()
  await page.locator('.ds-board').waitFor()
  await set(page, 'en')
  assert.deepEqual(await page.locator('.ds-board h2').evaluateAll(all => all.map(el => el.textContent.replace(/\d+/, '').trim())), ['To do', 'In progress', 'Waiting', 'Done'])
  await english(page, 'board', data)
  await page.getByLabel('Move QA-0').selectOption({ index: 1 })
  await page.locator('dialog.board-move').waitFor()
  await english(page, 'move', data)
  await page.keyboard.press('Escape')
  await set(page, 'zh-TW')
  await button('開啟 QA-0 詳情').click()
  await page.getByText('Message').first().waitFor()
  for (const name of ['案件與對話', 'AI 分析與修復', '關聯與知識']) {
    await page.getByRole('tab', { name }).click()
    await scan(name, 'dialog.ticket-detail')
  }
  await button('面板').click()
  await page.locator('dialog.floating').waitFor()
  await scan('panel', 'dialog.floating')
  await button('返回清單').click()
  for (const place of ['home', 'reports', 'todo', 'handoffs', 'reviews', 'new', 'cases', 'knowledge', 'documents', 'metrics', 'runs', 'tasks', 'profile', 'sources',
    ...['workspace', 'members', 'integration', 'providers', 'policy', 'identity', 'retention'].map(f => 'settings?filter=' + f)]) {
    await page.evaluate(hash => { location.hash = hash }, '#/' + workspace.workspaceId + '/' + place)
    await page.locator('main[aria-busy=false]').waitFor()
    await page.waitForLoadState('networkidle')
    await scan(place)
    // The title stays beside the sign-out button.
    await set(page, 'en')
    assert.ok((await page.locator('.bar').boundingBox()).height < 72, place)
    if (width > 960) assert.ok(await page.locator('.ds-tabs').evaluateAll(all => all.every(el => el.scrollWidth <= el.clientWidth)), place)
    await set(page, 'zh-TW')
  }
  // The query keeps the codes of the API in both languages.
  assert.ok(queries.every(query => !/[^\x20-\x7e]/.test(decodeURIComponent(query))), queries.join('\n'))
})

suite('合成預覽各情境在英文下只留合成內容', async ({ page, button }) => {
  await page.route('**/*', route => {
    const { pathname } = new URL(route.request().url())
    return /^\/(preview\.html|theme\.js|assets\/[\w.-]+)$/.test(pathname)
      ? route.fulfill({ path: path.join(preview, pathname) }) : route.abort()
  })
  await page.goto('https://airedale.invalid/preview.html')
  await button('顯示設定').click()
  await button('English').click()
  await page.keyboard.press('Escape')
  const scenario = page.getByLabel('Scenario (switching resets it)')
  assert.equal(await scenario.locator('option').count(), 11)
  const chrome = new Set()
  for (let index = 0; index < 11; index++) {
    await scenario.selectOption({ index })
    await page.locator('h1').waitFor()
    // Text of the synthetic cases stays Chinese. Names, hints, headings and actions around it do not.
    const { cut } = await page.evaluate(audit, 'body')
    assert.deepEqual(cut, [], String(index))
    for (const text of await page.evaluate(() => [...document.querySelectorAll('nav.rail button, .ds-tab, .tools > *, h1, h2, dt, summary, label, th, .ds-status, .ds-column h2, button:not([data-ticket])')]
      .filter(el => el.checkVisibility() && !el.closest('.ds-prefs, .rail-menu .ds-pref'))
      .map(el => [...el.childNodes].filter(n => n.nodeType === 3).map(n => n.data).join('')))) chrome.add(text)
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), String(index))
  }
  const left = [...chrome].filter(text => /[\u4e00-\u9fff]/.test(text))
  const synthetic = ['無法下載電子收據', '匯入欄位順序錯誤', '成員無法開啟共用資料夾', '報表無法匯出', '清單篩選失效', '訂單明細未顯示', '通知重複寄送', '搜尋結果未更新', '權限排查指南']
  assert.deepEqual(left.filter(text => !synthetic.includes(text)), [])
})
