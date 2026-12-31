const assert = require('node:assert/strict')
const { randomUUIDv7: uuid } = require('node:crypto')
const { suite } = require('./desk-browser.cjs')

suite('D12 個人訂閱、合併來源、升級、報表分母與原單定位', async ({ page, open, workspace, responses, tickets, button }) => {
  const { workspaceId } = workspace
  const root = '/workspaces/' + workspaceId
  const at = '2026-12-30T08:00:00Z', ticket = tickets[0], events = [uuid(), uuid()]
  const defaults = { channels: ['in_app'], topics: ['run'], minimumImportance: 'normal',
    mergeSeconds: 30, escalateAfterSeconds: 900, mutedUntil: null }
  let revision = 1, personal = null
  const writes = []
  responses[root + '/notification-preferences'] = req => {
    if (req.method() === 'PUT') {
      assert.equal(req.headers()['if-match'], '"1"')
      assert.ok(req.headers()['idempotency-key'])
      const body = req.postDataJSON()
      assert.equal(body.scope, 'personal')
      personal = body.policy
      writes.push(body)
      return { json: { versionId: uuid(), revision: ++revision,
        receipt: { operationId: uuid(), eventId: uuid(), receiptId: uuid(), state: 'recorded' } } }
    }
    return { headers: { ETag: '"' + revision + '"' }, json: { revision, workspace: defaults, personal,
      effective: personal ?? defaults, canEditWorkspace: false, externalEnabled: false } }
  }
  responses[root + '/inbox'] = { items: [{ notificationId: uuid(), ticketId: ticket.ticketId, topic: 'run',
    importance: 'critical', sourceEventIds: events, occurredAt: at, escalated: true, escalatedAt: at }] }
  responses[root + '/reports'] = req => {
    const query = new URL(req.url()).searchParams
    assert.equal(query.get('includeSdlc'), 'true')
    const metric = { section: 'delivery', name: 'closed', definition: 'Source closures', unit: 'count', numerator: 2, denominator: 1, value: 2 }
    return { json: { from: query.get('from'), until: query.get('until'), timeZone: 'Asia/Taipei', metrics: [],
      sdlc: { asOf: at, current: [{ ticketId: ticket.ticketId, reason: 'overdue', since: at }],
        metrics: [metric, { ...metric, section: 'quality', name: 'acceptance_rate', definition: 'Explicit responses',
          numerator: 1, denominator: 4, value: 0.25, unit: 'ratio' }],
        costs: [{ currency: 'USD', known: 1, unknown: 1, knownMicros: 0, totalMicros: null, coverage: 0.5 }] } } }
  }
  await open(workspaceId + '/profile', path => path === '/' + ticket.ticketId ? { json: ticket } : { json: { items: [] } })
  await page.locator('[name=login]').fill('qa')
  await page.locator('[name=password]').fill('synthetic')
  await button('登入').click()
  await button('測試 · qa').click()
  const inbox = page.getByRole('region', { name: '站內通知' })
  await inbox.getByText('已升級', { exact: true }).waitFor()
  await inbox.locator('summary').filter({ hasText: '來源事件' }).click()
  for (const event of events) await inbox.getByText(event, { exact: true }).waitFor()
  await inbox.getByText('通知偏好', { exact: true }).click()
  await inbox.getByLabel('沿用工作區預設').uncheck()
  await inbox.getByLabel('Slack').check()
  await inbox.getByLabel('合併秒數').fill('0')
  await page.evaluate(() => { window.dogstackTheme.set('dark'); window.dogstackLocale.set('en') })
  const en = page.getByRole('region', { name: 'Notifications' })
  assert.equal(await en.getByLabel('Merge window (seconds)').inputValue(), '0')
  await en.getByRole('button', { name: 'Save notification preferences' }).click()
  await en.getByText('Notification preferences saved.').waitFor()
  assert.deepEqual(writes, [{ scope: 'personal', policy: { ...defaults, channels: ['in_app', 'slack'], mergeSeconds: 0 } }])
  const fits = () => page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)
  assert.ok(await fits())
  await page.evaluate(id => { location.hash = '#/' + id + '/metrics' }, workspaceId)
  const tabs = page.getByRole('tab')
  await tabs.first().waitFor()
  assert.equal(await tabs.count(), 6)
  await page.getByText('Source closures', { exact: true }).waitFor()
  await tabs.first().press('End')
  await tabs.last().press('ArrowLeft')
  const panel = page.getByRole('tabpanel')
  await panel.getByText('1 / 4', { exact: true }).waitFor()
  await panel.getByText('25%', { exact: true }).waitFor()
  await page.getByRole('tab', { name: 'Usage and cost' }).click()
  for (const text of ['0 USD', 'Unknown', '50%']) await panel.getByText(text, { exact: true }).waitFor()
  await page.evaluate(() => window.dogstackLocale.set('zh-TW'))
  await panel.getByText('未知', { exact: true }).waitFor()
  assert.ok(await fits())
  await button('開啟原單').click()
  await page.waitForURL('**/#/' + workspaceId + '/tickets/' + ticket.ticketId)
})
