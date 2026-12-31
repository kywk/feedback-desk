const assert = require('node:assert/strict')
const { randomUUIDv7: uuid } = require('node:crypto')
const { suite } = require('./desk-browser.cjs')
const fixture = require('./agent-fixture.cjs')

function reply(json, etag = '"resources"') {
  return { json, headers: { ETag: etag } }
}

suite('D06 資源缺口直達草稿，試跑、預覽、套用及待審阻擋', async ({ page, login, workspace, responses, tickets, button }) => {
  workspace.roles.push('workspace_admin')
  const root = '/workspaces/' + workspace.workspaceId
  const path = root + '/agent-resources'
  const { resources, skill, impact, receipt } = fixture(workspace.workspaceId)
  const pending = { ...skill, draft: { ...skill.draft, version: '2', previousVersionId: skill.skillVersionId, instructions: '# 合成新版' },
    skillVersionId: uuid(), review: 'pending', enabled: false, reviewEvidenceId: undefined }
  const keys = new Set()
  function payload(req) {
    const headers = req.headers(), key = headers['idempotency-key']
    assert.ok(key && !keys.has(key))
    assert.equal(headers['if-match'], '"resources"')
    keys.add(key)
    return req.postDataJSON()
  }
  responses[path] = () => reply(resources)
  responses[root + '/skills'] = () => reply({ items: [skill, pending] }, '"skills"')
  responses[path + '/trials'] = req => {
    assert.deepEqual(payload(req), { synthetic: true, instanceId: resources.instances[1].instanceId,
      nodeId: 'work', sampleId: 'synthetic_basic' })
    return reply({ synthetic: true, eligibility: resources.eligibility[1], controlModelCalls: 0, receipt })
  }
  const definitionId = resources.definitions[0].definitionId
  responses[path + '/preview'] = req => {
    assert.deepEqual(payload(req), { action: 'bind_stage', draftRevision: 3, stage: { ...resources.stages[0], definitionId } })
    return reply(impact)
  }
  responses[path + '/apply'] = req => {
    assert.deepEqual(payload(req), { previewId: impact.previewId, confirmed: true })
    resources.draftRevision++
    resources.stages[0].definitionId = definitionId
    return reply({ receipt, previewId: impact.previewId, resourceId: uuid() })
  }
  await login('tickets', () => ({ json: { items: tickets } }))
  await page.evaluate(id => { location.hash = '#/' + id + '/settings' }, workspace.workspaceId)
  await page.getByText(/RD-02.*缺少技能版本/).waitFor()
  await button('配置階段 work').click()
  await page.getByLabel('指定代理', { exact: true }).selectOption(definitionId)
  await button('查看代理與試跑').click()
  await page.getByRole('button', { name: /RD-02/ }).click()
  await button('合成試跑').click()
  await page.getByText(/試跑結果.*缺少技能版本/).waitFor()
  const menu = page.getByLabel('資源管理', { exact: true })
  await menu.selectOption('階段配置')
  await button('預覽階段變更').click()
  await page.getByText('RD-02 → RD-01').waitFor()
  await page.getByText('legacy-tool', { exact: true }).waitFor()
  await button('確認套用').click()
  await page.getByText(/草稿修訂 4/).waitFor()
  await menu.selectOption('技能目錄')
  await button('比對 · 2 · 外部 · 待審 · 未啟用').click()
  await page.getByText('與前版差異').waitFor()
  assert.equal(await button('預覽啟用技能').count(), 0)
  assert.ok(await button('預覽核准技能').isDisabled())
  await button('編輯為新版').click()
  await page.getByLabel('SKILL.md', { exact: true }).fill('# 調整合成指令')
  await page.getByText('調整合成指令', { exact: true }).waitFor()
  assert.equal(keys.size, 3)
})

suite('D06 單卡排除缺技能實例，人工指定後受理不明禁止重派', async ({ page, login, workspace, responses, tickets, button }) => {
  const root = '/workspaces/' + workspace.workspaceId
  const { resources, item, view, reservation, receipt } = fixture(workspace.workspaceId)
  const path = root + '/work-items/' + item.current.workItemId
  let writes = 0
  responses[path] = () => reply({ ...item, detail: { requirements: '合成需求', acceptanceCriteria: '比對',
    results: [], decisions: [], runs: [] } }, '"item"')
  responses[root + '/agent-resources'] = () => reply(resources)
  responses[path + '/claim'] = req => {
    if (req.method() === 'GET') return reply(view, '"claim"')
    writes++
    assert.equal(req.headers()['if-match'], '"claim"')
    assert.ok(req.headers()['idempotency-key'])
    const { instanceId, key, attemptId, reservationId } = reservation
    assert.deepEqual(req.postDataJSON(), { expected: view.context, mode: 'manual', synthetic: true, instanceId, key })
    view.decision = { state: 'reserved', reservation }
    view.acceptance = { state: 'sent_unknown', instanceId, key, attemptId, reservationId }
    return reply({ decision: view.decision, receipt })
  }
  await login('tickets', () => ({ json: { items: tickets } }))
  await page.evaluate(route => { location.hash = route }, '#/' + workspace.workspaceId + '/board/' + item.current.workItemId)
  await button('查核合成領件').click()
  await page.getByText(/RD-02.*缺少技能版本/).waitFor()
  assert.equal(await page.getByRole('button', { name: /選擇 RD-02/ }).count(), 0)
  const name = 'RD-01 · ' + reservation.instanceId
  await button('選擇 ' + name).click()
  await button('確認人工指定 ' + name).click()
  await page.getByText(/受理不明，保留預留/).waitFor()
  assert.equal(await button('選擇 ' + name).count(), 0)
  assert.equal(writes, 1)
})

suite('V17 工程師個人代理登記與待審回讀', async ({ page, login, workspace, session, responses, tickets, button }) => {
  const root = '/workspaces/' + workspace.workspaceId
  const path = root + '/agent-resources'
  const { resources, impact, receipt } = fixture(workspace.workspaceId)
  Object.assign(resources, { definitions: [], instances: [], eligibility: [], stages: [] })
  responses[root + '/external-accounts'] = { items: [] }
  responses[root + '/tokens'] = { items: [] }
  responses[path] = () => reply(resources)
  responses[path + '/preview'] = req => {
    assert.deepEqual(req.postDataJSON(), { action: 'register_personal', name: '我的代理',
      roles: ['engineer'], key: resources.catalogs[0].key })
    assert.equal(req.headers()['if-match'], '"resources"')
    return reply({ ...impact, affectedNodes: [], candidates: [], affectedWorkItemIds: [], lostCapabilities: [] })
  }
  responses[path + '/apply'] = req => {
    assert.deepEqual(req.postDataJSON(), { previewId: impact.previewId, confirmed: true })
    const definitionId = uuid()
    resources.definitions.push({ name: '我的代理', definitionId, roles: ['engineer'], scope: 'personal',
      ownerId: session.userId, approval: 'pending' })
    return reply({ previewId: impact.previewId, resourceId: definitionId, receipt })
  }
  await login('tickets', () => ({ json: { items: tickets } }))
  await page.evaluate(id => { location.hash = '#/' + id + '/profile' }, workspace.workspaceId)
  await button('管理個人代理').click()
  await page.getByLabel('個人代理名稱').fill('我的代理')
  await page.getByRole('checkbox', { name: '工程師 · engineer' }).check()
  await page.getByLabel('連線與綁定版本').selectOption('0')
  await button('預覽個人登記').click()
  await button('確認套用').click()
  await page.getByText('我的代理 · 待審 · engineer').waitFor()
  assert.equal(await page.getByLabel('資源管理').count(), 0)
})
