const assert = require('node:assert/strict')
const { randomUUIDv7 } = require('node:crypto')
const { suite } = require('./desk-browser.cjs')

suite('D11 MEM-101 三庫缺證、查回、人工放行及來源結案', async ({ page, login, button, tickets, workspace }) => {
  const { project, receipt } = await import('./delivery-fixture.mjs')
  const { detail, blocked, view } = project(workspace.workspaceId)
  const original = { ...tickets[0], ...detail }
  const base = '/' + detail.ticketId
  const writes = []
  let current = blocked
  await login('tickets', (path, _, req) => {
    if (!path) return { json: { items: [original] } }
    if (path === base) return { json: original }
    if (path === base + '/deliveries') return { headers: { ETag: '"d' + current.revision + '"' }, json: current }
    if (path === base + '/resolution') return { headers: { ETag: '"resolution"' }, json: {
      ticketId: detail.ticketId, inputRevision: 'i1', deliveryRevision: current.revision, checks: [], deliveries: [], cases: [],
    } }
    if (req.method() === 'POST') {
      assert.ok(req.headers()['idempotency-key'])
      assert.equal(req.headers()['if-match'], '"d' + current.revision + '"')
      const body = req.postDataJSON()
      assert.ok(body.synthetic)
      writes.push(body)
      if (path === base + '/deliveries/actions') {
        assert.deepEqual(body.step, blocked.rows[0].allowedActions[0])
        current = structuredClone(blocked)
        current.rows[0] = view.rows[0]
        current.requests[0].state = 'observed'
      } else {
        assert.equal(path, base + '/deliveries/decisions')
        assert.equal(body.decision, 'approve')
        assert.equal(body.gate.environmentId, view.rows[2].environments[1].environmentId)
        assert.equal(body.evidenceDigest, current.evidenceDigest)
        current = structuredClone(view)
        current.decisions.push({ request: body, decidedAt: detail.updatedAt, reviewerId: randomUUIDv7(), receipt: receipt() })
      }
      current.revision++
      return { json: { revision: current.revision, versionId: randomUUIDv7(), receipt: receipt() } }
    }
    return { json: { items: [] } }
  })
  await page.locator('[data-ticket]').first().click()
  await button('逐庫工程交付').click()
  const section = page.getByRole('region', { name: '逐庫工程交付' })
  const table = section.locator('table')
  await table.getByText(/member-db/).waitFor()
  assert.equal(await table.locator('tbody tr').count(), 3)
  await section.getByText('尚未提交', { exact: true }).waitFor()
  assert.equal(await button('清理副本').count(), 0)
  await section.getByRole('button', { name: /^查回原操作/ }).click()
  await section.getByText(/已記錄/).waitFor()
  await section.getByRole('button', { name: /^缺少結構指紋/ }).click()
  await section.getByRole('tabpanel').getByText('缺少結構指紋', { exact: true }).waitFor()
  await section.getByRole('tab', { name: '驗收紀錄' }).click()
  await section.getByLabel('選擇驗證環境').waitFor()
  assert.equal(await button('邀請報案人驗收').count(), 0)
  await section.getByRole('tab', { name: 'CI/CD' }).click()
  await section.getByRole('checkbox').check()
  await button('核准 · 環境 · UAT').click()
  await section.getByRole('button', { name: /^缺少結構指紋/ }).waitFor({ state: 'detached' })
  await section.getByRole('tab', { name: '驗收紀錄' }).click()
  await button('邀請報案人驗收').click()
  await section.getByLabel('修復摘要').fill('已核准的公開摘要')
  await page.evaluate(() => window.dogstackLocale.set('en'))
  const english = page.getByRole('region', { name: 'Engineering delivery' })
  assert.equal(await english.getByLabel('Repair summary').inputValue(), '已核准的公開摘要')
  await page.evaluate(() => window.dogstackLocale.set('zh-TW'))
  Object.assign(current, { revision: 5, acceptance: 'accepted', canInvite: false, acceptanceProofId: randomUUIDv7() })
  await button('重新核對交付').click()
  await section.getByText(current.acceptanceProofId).waitFor()
  Object.assign(current, { revision: 6, source: 'closed', sourceProofId: randomUUIDv7() })
  await button('重新核對交付').click()
  await section.getByText(current.sourceProofId).waitFor()
  assert.equal(await button('邀請報案人驗收').count(), 0)
  assert.equal(writes.length, 2)
})
