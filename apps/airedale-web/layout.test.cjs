const assert = require('node:assert/strict')
const { suite } = require('./desk-browser.cjs')

suite('工具列等高、拖放標示與狀態圖示', async ({ login, tickets, page, button, width }) => {
  const rows = tickets.slice(0, 3)
  rows[0].allowedActions = ['takeover', 'close']
  await login('tickets', path => path ? { status: 503, json: {} } : { json: { items: rows } })
  const controls = page.locator('.ds-switch, .ds-toolbar-end > *')
  const boxes = await controls.evaluateAll(all => all.map(el => {
    const { top, height } = el.getBoundingClientRect()
    return [height, top]
  }))
  assert.equal(boxes.length, 8)
  assert.ok(boxes.every(([height]) => height === 36), JSON.stringify(boxes))
  if (width === 1280) assert.equal(new Set(boxes.map(([, top]) => top)).size, 1)
  for (const name of ['搜尋', '來源', '進度', '重大、期限或優先度', '只看未讀']) assert.equal(await page.getByLabel(name, { exact: true }).count(), 1)
  assert.equal(await page.locator('.ds-status:not(:has(svg))').count(), 0)
  await button('看板').click()
  assert.deepEqual(await page.locator('.ds-lane h2').allTextContents(), ['待處理', '處理中', '等待回覆', '已完成'])
  assert.equal(await page.locator('.ds-status:not(:has(svg))').count(), 0)
  assert.equal(await page.locator('[data-drop]').count(), 0)
  const drag = type => page.locator('.ds-card[draggable=true]').evaluate((el, type) =>
    el.dispatchEvent(new DragEvent(type, { bubbles: true, dataTransfer: new DataTransfer() })), type)
  await drag('dragstart')
  await page.locator('[data-drop]').first().waitFor()
  assert.deepEqual(await page.locator('[data-drop] h2').allTextContents(), ['處理中', '已完成'])
  await drag('dragend')
  await page.locator('[data-drop]').first().waitFor({ state: 'detached' })
  await button('開啟 QA-0 詳情').click()
  await page.locator('dialog.ticket-detail').waitFor()
})

suite('詳情分頁鍵盤操作保留輸入，設定分頁使用網址', async ({ login, tickets, page, button, workspace }) => {
  workspace.roles = ['developer', 'workspace_admin']
  const ticket = { ...tickets[0], unread: false, original: { summary: '合成原文', description: '合成內容' },
    waitingFor: 'team', nextStep: '接手', tasks: [], timeline: [], attachmentCount: 0 }
  await login('tickets', path => {
    if (!path) return { json: { items: tickets } }
    if (path.endsWith('/analysis')) return { status: 503, json: {} }
    if (/\/(messages|drafts|resolution)$/.test(path)) return { json: { items: [], ticketId: ticket.ticketId, cases: [], deliveries: [] } }
    return { json: ticket }
  })
  await page.locator('[data-ticket]').first().click()
  const tab = name => page.getByRole('tab', { name })
  await tab('關聯與知識').click()
  const keyword = page.getByLabel('搜尋最新已確認版本')
  await keyword.fill('尚未送出')
  await tab('關聯與知識').focus()
  for (const [key, name] of [['ArrowRight', '案件與對話'], ['ArrowLeft', '關聯與知識'], ['Home', '案件與對話'], ['End', '關聯與知識']]) {
    await page.keyboard.press(key)
    assert.ok(await tab(name).evaluate(el => el.matches(':focus[aria-selected=true][tabindex="0"]')), key)
    assert.equal(await page.getByRole('tabpanel').count(), 1)
    assert.equal(await page.getByRole('tabpanel', { name }).count(), 1)
  }
  assert.equal(await keyword.inputValue(), '尚未送出')
  await button('返回清單').click()

  await page.evaluate(id => { location.hash = '#/' + id + '/settings?filter=members' }, workspace.workspaceId)
  const link = name => page.getByRole('navigation', { name: '工作區設定分區' }).getByRole('link', { name })
  await link('連線與授權').press('Enter')
  await page.waitForURL(/filter=integration$/)
  await page.locator('.ds-tab[aria-current=page]').filter({ hasText: '連線與授權' }).waitFor()
  await page.goBack()
  await page.locator('.ds-tab[aria-current=page]').filter({ hasText: '成員與角色' }).waitFor()
})

suite('高風險提示不因分頁而隱藏，無權檢視分析時不出現', async ({ login, tickets, page, button, workspace, width }) => {
  const role = { 375: 'reporter', 768: 'viewer', 1280: 'reviewer' }[width]
  const risk = { 375: 'R3', 768: 'R4', 1280: 'R3' }[width]
  const text = risk === 'R4' ? '僅限分析與建議' : '需人工核准及獨立 AI 審查'
  let current = risk, reads = 0
  const ticket = { ...tickets[0], unread: false, original: { summary: '合成原文', description: '合成內容' },
    waitingFor: 'team', nextStep: '接手', tasks: [], timeline: [], attachmentCount: 0 }
  const { ticketId, displayKey, updatedAt } = ticket
  const publicTicket = { ticketId, displayKey, updatedAt, publicProgress: {
    stage: 'processing', questions: [], results: [], allowedActions: [],
    approvedSummary: { text: '合成公開摘要', origin: 'human' },
  } }
  const respond = (path, params) => {
    if (path.endsWith('/analysis')) reads++
    if (workspace.roles.includes('reporter')) {
      if (!path) {
        assert.equal(params.get('reportedByMe'), 'true')
        return { json: { items: [publicTicket] } }
      }
      if (path === '/' + ticketId) return { json: publicTicket }
      if (/\/(messages|attachments)$/.test(path)) return { json: { items: [] } }
      return { status: 403, json: {} }
    }
    if (!path) return { json: { items: tickets } }
    if (path.endsWith('/analysis')) {
      return { json: { ticketId: ticket.ticketId, inputRevision: '1', sourceRevision: '1', gaps: [],
        pm: { summary: '合成摘要', risk: current, missing: [], evidenceRefs: [] } } }
    }
    if (/\/(messages|drafts|resolution)$/.test(path)) return { json: { items: [], ticketId: ticket.ticketId, cases: [], deliveries: [] } }
    return { json: ticket }
  }
  await login('tickets', respond)
  await page.locator('[data-ticket]').first().click()
  const warning = page.locator('.next-step .ds-status[data-tone=danger]:has(svg)')
  const tab = page.getByRole('tab', { name: 'AI 分析與修復 高風險', exact: true })
  await tab.waitFor()
  for (const name of ['案件與對話', '關聯與知識', 'AI 分析與修復']) {
    await page.getByRole('tab', { name }).click()
    assert.equal(await warning.innerText(), text)
    assert.ok(await warning.isVisible() && await tab.isVisible())
  }
  current = 'R1'
  await button('重新讀取').click()
  await page.getByRole('tab', { name: 'AI 分析與修復', exact: true }).waitFor()
  await page.getByText('初判風險 R1').waitFor()
  assert.equal(await warning.count() + await tab.count(), 0)

  current = risk
  const before = reads
  workspace.roles = [role]
  await page.reload()
  await login(role === 'reporter' ? 'reports' : 'tickets', respond)
  await page.locator('[data-ticket]').first().click()
  const detail = page.locator('.ticket-detail')
  await detail.getByText(role === 'reporter' ? '合成公開摘要' : '合成內容').waitFor()
  await page.waitForLoadState('networkidle')
  assert.equal(reads, before)
  assert.equal(await page.locator('.ticket-detail [data-tone=danger], .tab-alert').count(), 0)
  assert.equal(await page.locator('.ticket-detail').getByText(text).count(), 0)
  if (role === 'reporter') {
    assert.equal(await detail.getByRole('tab', { includeHidden: true }).count(), 0)
    assert.equal(await detail.getByText('合成內容').count(), 0)
  }
})
