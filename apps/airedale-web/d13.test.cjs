const { test } = require('node:test')
const assert = require('node:assert/strict')
const { chromium, webkit } = require('playwright-core')
const { visit, scenario, repair, workflow } = require('./d13-fixture.cjs')

async function templates(browser, config) {
  const s = workflow()
  await visit(browser, config, s, 'workspace_admin', 'workflow', async ({ page, label, activate, button }) => {
    const select = page.getByLabel(label('流程範本', 'Workflow template'))
    for (const [value, name, stages] of [['bugfix', label('修錯', 'Bug fix'), ['Repair']],
      ['feature', label('功能開發', 'Feature development'), ['Design', 'Integration']]]) {
      await select.selectOption({ label: name })
      assert.equal(await select.inputValue(), value)
      await activate(button(label('套用範本', 'Apply template')))
      if (value === 'bugfix') await activate(button(label('看板', 'Board')))
      assert.deepEqual(await page.locator('.ds-lane-title :is(h2,h3)').allTextContents(), stages)
    }
  })
}

async function fix(browser, config) {
  const s = await repair()
  const { ticketId } = s.detail
  await visit(browser, config, s, 'developer', 'tickets/' + ticketId, async ({ page, label, button, activate, writes }) => {
    const title = label('逐庫工程交付', 'Engineering delivery')
    await activate(button(title))
    const panel = page.getByRole('region', { name: title })
    await panel.getByText('FIX-13-1 · Export').waitFor()
    assert.equal(await panel.locator('tbody tr').count(), 1)
    await activate(panel.getByRole('tab', { name: label('驗收紀錄', 'Acceptance records') }))
    await activate(button(label('邀請報案人驗收', 'Invite reporter to confirm')))
    const send = button(label('確認邀請報案人驗收', 'Confirm: Invite reporter to confirm'))
    await panel.getByLabel(label('修復摘要', 'Repair summary')).fill('Restored export order')
    assert.ok(await send.isDisabled())
    await panel.getByLabel(label('驗收步驟（每行一步）', 'Confirmation steps (one per line)')).fill('Export CSV\nCheck header')
    await activate(send)
    await page.getByText(label('已記錄，請核對最新收據。', 'Recorded. Check the latest receipt.')).waitFor()
    assert.equal(writes[0].resource, s.ticket + '/invitations')
    const v = s.view
    assert.deepEqual(writes[0].body, { planId: v.planId, environmentId: v.rows[0].environments[0].environmentId,
      deliveryRevision: v.revision, evidenceDigest: v.evidenceDigest, version: v.deploymentDigest,
      summary: 'Restored export order', steps: ['Export CSV', 'Check header'] })
  })
  await visit(browser, config, s, 'reporter', 'reports/' + ticketId, async ({ page, label, button, activate, writes }) => {
    await page.getByText('Restored export order', { exact: true }).waitFor()
    assert.equal(await button(label('逐庫工程交付', 'Engineering delivery')).count(), 0)
    await activate(button(label('確認解決', 'Confirm resolved')))
    await activate(button(label('送出驗收', 'Send reply')))
    await page.getByRole('heading', { name: 'FIX-13 · ' + label('驗收通過', 'Accepted') }).waitFor()
    assert.equal(writes[0].resource, s.ticket + '/acceptance')
    assert.deepEqual(writes[0].body, { outcome: 'resolved' })
    assert.equal(await button(label('確認解決', 'Confirm resolved')).count(), 0)
  })
}

async function dependencies(browser, config) {
  const s = await scenario()
  const [web, api, db] = s.detail.workItems
  for (const role of ['viewer', 'developer']) await visit(browser, config, s, role, 'board',
    async ({ page, label, button, activate, writes }) => {
      const board = page.locator('.ds-board')
      await board.locator('.ds-card').first().waitFor()
      assert.equal(await board.evaluate(el => getComputedStyle(el).gridAutoFlow), config.width <= 752 ? 'row' : 'column')
      assert.deepEqual(await board.locator('.ds-lane-head .ds-lane-title .ds-lane-count').allTextContents(), ['1', '1', '1'])
      const cards = board.locator('.ds-lane > .ds-cards > .ds-card')
      assert.equal(await cards.locator('.ds-card-top:has(.ds-card-key) ~ .ds-card-title ~ .ds-card-note ~ .ds-card-meta:has(.ds-card-status):has(time)').count(), 3)
      await cards.nth(0).getByText(label('人工處理中', 'In progress (human)')).waitFor()
      await cards.nth(1).getByText(label('等待相依任務', 'Waiting for dependencies')).waitFor()
      await cards.nth(2).getByText(label('有問題待確認', 'Question pending')).waitFor()
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
      await activate(button(web.title))
      const dialog = page.getByRole('dialog', { name: label('工作項目詳情', 'Work item details') })
      await dialog.getByRole('tab', { name: label('工作內容', 'Work'), exact: true }).waitFor()
      const submit = button(label('提交成果', 'Submit result'))
      assert.equal(await submit.count(), role === 'developer' ? 1 : 0)
      if (config.touch) await activate(button(label('返回看板', 'Back to board')))
      else await page.keyboard.press('Escape')
      await dialog.waitFor({ state: 'detached' })
      if (!config.touch) assert.ok(await button(web.title).evaluate(el => el === document.activeElement))
      await activate(button(api.title))
      await dialog.getByText(label('須全部完成', 'All must finish')).waitFor()
      assert.equal(await submit.count(), 0)
      await activate(button(db.current.workItemId))
      await page.waitForURL('**/board/' + db.current.workItemId)
      await page.getByRole('heading', { name: db.displayKey + ' · ' + db.title }).waitFor()
      assert.equal(await button(label('回答', 'Answer')).count(), role === 'developer' ? 1 : 0)
      if (role === 'developer') {
        await activate(button(label('回答', 'Answer')))
        await page.getByRole('textbox', { name: label('回答內容', 'Answer'), exact: true }).fill('Use schema v2')
        await activate(button(label('確認回答', 'Confirm answer')))
        await page.getByText(label('操作已記錄，已重新查詢。', 'Action recorded. Results refreshed.')).waitFor()
        assert.equal(writes[0].resource, s.answerPath)
        assert.deepEqual(writes[0].body, { action: 'answer', answer: 'Use schema v2', ticket: db.ticket, expected: db.current })
        assert.equal(await button(label('回答', 'Answer')).count(), 0)
      }
      await activate(button(label('查看原單', 'View original ticket')))
      await button(api.displayKey + ' · ' + api.title).waitFor()
      assert.equal(await button(label('逐庫工程交付', 'Engineering delivery')).count(), role === 'developer' ? 1 : 0)
    })
}

async function review(browser, config) {
  const s = await scenario()
  s.detail.delivery.development = 'completed'
  for (const card of s.detail.workItems) Object.assign(card, { state: 'completed', allowedActions: [] })
  await visit(browser, config, s, 'reviewer', 'tickets/' + s.detail.ticketId, async ({ page, label, button, activate, writes }) => {
    const title = label('逐庫工程交付', 'Engineering delivery')
    await activate(button(title))
    const panel = page.getByRole('region', { name: title })
    const rows = panel.locator('tbody tr')
    await rows.nth(2).waitFor()
    assert.equal(await rows.first().locator('.delivery-label').first().isVisible(),
      await panel.locator('.delivery-overview').evaluate(el => el.clientWidth <= 760))
    assert.equal(await button(label('規劃交付', 'Plan delivery')).count(), 0)
    await panel.getByText(label('請先完成所有必要交付與驗證，再邀請驗收。', 'Complete all required deliveries and checks before inviting acceptance.')).waitFor()
    for (const [i, row] of s.blocked.rows.entries()) {
      const select = rows.nth(i).getByRole('button')
      await activate(select)
      assert.equal(await select.getAttribute('aria-pressed'), 'true')
      await panel.locator('h3').filter({ hasText: row.target.repositoryId }).waitFor()
      const history = panel.getByRole('tabpanel').locator('details').filter({ hasText: row.history[0].adapterReceiptId })
      await activate(history.locator('summary'))
      await history.getByText(row.history[0].adapterReceiptId, { exact: true }).waitFor()
      if (config.touch) await activate(panel.getByRole('tab', { name: 'CI/CD' }))
      else await panel.getByRole('tab', { name: label('Git 變更', 'Git changes') }).press('ArrowRight')
      assert.equal(await panel.getByRole('tab', { name: 'CI/CD' }).getAttribute('aria-selected'), 'true')
      await panel.getByRole('tabpanel').getByText(row.ci.buildId, { exact: true }).first().waitFor()
    }
    await panel.getByRole('tabpanel').getByText(label('缺少結構指紋', 'Missing schema fingerprint'), { exact: true }).waitFor()
    const reject = button(label('退回 · 環境 · UAT', 'Reject · Environment · UAT'))
    assert.ok(await reject.isDisabled())
    const confirm = panel.getByRole('checkbox')
    if (config.touch) await confirm.tap()
    else await confirm.press('Space')
    await activate(reject)
    await panel.getByRole('status').filter({ hasText: s.receipt.receiptId }).waitFor()
    const db = s.blocked.rows[2]
    assert.equal(writes[0].resource, s.ticket + '/deliveries/decisions')
    assert.deepEqual(writes[0].body, { synthetic: true, confirmed: true, decision: 'reject', ticket: s.blocked.ticket,
      planId: s.blocked.planId, evidenceDigest: s.blocked.evidenceDigest, gate: { kind: 'environment',
        workItemId: db.target.expected.current.workItemId, repositoryId: db.target.repositoryId,
        environmentId: db.environments[1].environmentId } })
  })
}

for (const engine of [chromium, webkit]) test('D13 ' + engine.name(), async t => {
  const browser = await engine.launch({ executablePath: engine === webkit ? process.env.WEBKIT_EXECUTABLE : process.env.CHROMIUM_EXECUTABLE })
  t.after(() => browser.close())
  for (const width of [375, 768, 1280]) for (const lang of ['zh-TW', 'en'])
    for (const theme of ['light', 'dark']) for (const touch of [false, true]) {
      const config = { width, lang, theme, touch }
      for (const run of [templates, fix, dependencies, review])
        await t.test([width, lang, theme, touch ? 'touch' : 'keyboard', run.name].join(' '), () => run(browser, config))
    }
})
