const { randomUUIDv7: uuid } = require('node:crypto')
const assert = require('node:assert/strict')
const { suite } = require('./desk-browser.cjs')

suite('D03 混合編輯、診斷定位、比較與同版發布', async ({ workspace, login, page, responses, button, tickets }) => {
  workspace.roles.push('workspace_admin')
  const { workspaceId } = workspace
  const root = '/workspaces/' + workspaceId + '/workflow'
  const workflowId = uuid(), activeVersionId = uuid(), validationId = uuid()
  const receipt = { state: 'recorded', receiptId: uuid(), operationId: uuid(), eventId: uuid() }
  const manual = { entryNodeId: 'entry', nodes: [
    { nodeId: 'entry', kind: 'stage', name: '人工核對', processor: { type: 'human', role: 'developer', approvalRequired: false },
      inputs: ['ticket'], outputs: [], ruleVersionIds: [] }, { nodeId: 'done', kind: 'end' },
  ], edges: [{ from: 'entry', event: 'complete', priority: 0, to: 'done' }] }
  const blank = { nodes: [], edges: [] }
  const draft = { workspaceId, workflowId, activeVersionId, draftRevision: 1, definition: blank }
  const versions = [{ workflowVersionId: activeVersionId, version: 1, publishedAt: new Date().toISOString() }]
  const keys = new Set()
  function check(req) {
    assert.equal(req.headers()['if-match'], '"draft-' + draft.draftRevision + '"')
    const key = req.headers()['idempotency-key']
    assert.ok(key && !keys.has(key))
    keys.add(key)
    const body = req.postDataJSON()
    assert.equal(body.draftRevision, draft.draftRevision)
    return body
  }
  responses[root + '/draft'] = req => {
    let json = { draft, versions, templates: { blank, manual } }
    const compare = new URL(req.url()).searchParams.get('compareVersionId')
    if (compare) {
      assert.equal(compare, activeVersionId)
      json.comparison = { workflowVersionId: compare, definition: manual, changes: [] }
    }
    if (req.method() === 'PUT') {
      const body = check(req)
      assert.deepEqual(Object.keys(body).sort(), ['definition', 'draftRevision'])
      draft.definition = body.definition
      draft.draftRevision++
      json = { draft, receipt }
    }
    return { headers: { ETag: compare ? '"comparison"' : '"draft-' + draft.draftRevision + '"' }, json }
  }
  responses[root + '/validation'] = req => {
    const { draftRevision } = check(req)
    const valid = draft.definition.nodes[0].name === '已修正'
    return { json: { draftRevision, valid, receipt, ...(valid ? { validationId, diagnostics: [] } :
      { diagnostics: [{ code: 'missing_manual', pointer: '/nodes/0/name', relatedPointers: ['/edges/0'], message: '合成診斷' }] }) } }
  }
  responses[root + '/versions'] = req => {
    const body = check(req)
    assert.equal(body.validationId, validationId)
    const version = { version: 2, workflowVersionId: uuid(), publishedAt: new Date().toISOString() }
    versions.push(version)
    draft.activeVersionId = version.workflowVersionId
    return { status: 201, json: { ...version, ...body, workflowId, workspaceId, definition: draft.definition, receipt } }
  }
  await login('tickets', () => ({ json: { items: tickets } }))
  await page.evaluate(id => { location.hash = '#/' + id + '/workflow' }, workspaceId)
  await button('套用範本').click()
  assert.equal(await page.getByRole('tab').count(), 6)
  await page.getByRole('tab', { name: '基本設定' }).press('End')
  await page.getByLabel('心跳間隔（秒）').fill('30')
  await button('全螢幕編輯').click()
  await button('收合列表').click()
  await button('看板').click()
  assert.equal(await page.locator('.ds-lane').count(), 1)
  await button('YAML').click()
  const yaml = page.getByLabel('流程 YAML')
  const text = await yaml.inputValue()
  assert.match(text, /heartbeatSeconds: 30/)
  await yaml.fill(text + '\nsecret: test')
  await page.getByText(/未知欄位/).waitFor()
  assert.ok(await button('儲存草稿').isDisabled())
  await yaml.fill(text)
  await page.getByText('版本比較與複製').click()
  await button('比較版本').click()
  await page.getByText('差異共 1 項').waitFor()
  await button('儲存草稿').click()
  await button('驗證草稿').click()
  await page.getByRole('button', { name: /\/nodes\/0\/name/ }).click()
  assert.equal(await yaml.evaluate(el => el.value.slice(el.selectionStart, el.selectionEnd)), '人工核對')
  await yaml.fill(text.replace('人工核對', '已修正'))
  await button('儲存草稿').click()
  await button('驗證草稿').click()
  await button('發布版本').click()
  await button('確認發布').click()
  await page.getByText(/已發布版本 2/).waitFor()
  assert.equal(keys.size, 5)
})

suite('D03 搜尋零筆保留舊欄，清空後依新投影移除', async ({ workspace, login, page, responses, button, tickets }) => {
  const { workspaceId } = workspace
  const activeVersionId = uuid(), old = uuid()
  const lane = { nodeId: 'review', name: '新版審查', processor: 'human', processorName: '審查人', legacy: false,
    versionIds: [activeVersionId], count: 0, cards: [] }
  const legacy = { ...lane, name: '舊版審查', processor: 'ai', processorName: '審查群組', legacy: true, versionIds: [old] }
  let empty = false
  responses['/workspaces/' + workspaceId + '/board'] = () => ({ json: { workspaceId, activeVersionId,
    columns: empty ? [lane] : [lane, legacy] } })
  await login('tickets', () => ({ json: { items: tickets } }))
  await page.evaluate(id => { location.hash = '#/' + id + '/board' }, workspaceId)
  await page.getByRole('searchbox').fill('無結果')
  await button('查詢').click()
  await page.getByText('舊版 ' + old).waitFor()
  empty = true
  await page.getByRole('searchbox').fill('')
  await button('查詢').click()
  await page.getByText('新版審查').waitFor()
  await page.getByText('舊版 ' + old).waitFor({ state: 'detached' })
})

suite('D03 舊單移轉先查對帳，再確認影響並重讀', async ({ workspace, login, page, responses, button, tickets }) => {
  workspace.roles.push('workspace_admin')
  const { workspaceId } = workspace, activeVersionId = uuid(), ticketId = uuid()
  const binding = { ticketId, workflowVersionId: uuid(), sourceRevision: '1', inputRevision: '1', round: 1, controlVersion: 1 }
  const current = { workItemId: uuid(), inputRevision: '1', controlVersion: 1,
    visit: { visitId: uuid(), nodeId: 'old', sequence: 1, enteredAt: tickets[0].updatedAt } }
  const card = { workspaceId, ticket: binding, current, displayKey: 'QA-0-A', title: '舊版工作', priority: 'P1',
    summary: '人工核對', nextStep: '人工確認', processor: 'human', state: 'human_running', warnings: [],
    dependencies: { mode: 'all', itemIds: [] }, nextSteps: [], allowedActions: [], updatedAt: tickets[0].updatedAt }
  Object.assign(tickets[0], binding, { unread: false, attachmentCount: 0, progress: 'manual', waitingFor: 'team', nextStep: '核對' })
  const original = { ...tickets[0], workItems: [card], tasks: [], timeline: [],
    original: { summary: '合成原單', description: '合成需求' },
    delivery: { development: 'pending', delivery: 'pending', verification: 'pending', acceptance: 'not_requested' } }
  responses['/workspaces/' + workspaceId + '/workflow/draft'] = {
    draft: { workspaceId, activeVersionId }, versions: [{ workflowVersionId: activeVersionId, version: 2 }] }
  const receipt = { state: 'recorded', receiptId: uuid(), eventId: uuid(), operationId: uuid() }
  const previewId = uuid(), resultId = uuid()
  let previews = 0, transfers = 0
  await login('tickets', (path, _, req) => {
    if (!path) return { json: { items: tickets } }
    if (path === '/' + ticketId) return { json: original }
    if (path.endsWith('/resolution')) return { json: { ticketId, inputRevision: '1', cases: [], deliveries: [], checks: [] } }
    if (!path.includes('/workflow-')) return { json: { items: [] } }
    assert.equal(req.headers()['if-match'], '"ticket"')
    assert.ok(req.headers()['idempotency-key'])
    const body = req.postDataJSON()
    assert.deepEqual(body.ticket, binding)
    assert.equal(body.targetVersionId, activeVersionId)
    if (path.endsWith('/workflow-preview')) {
      previews++
      return { json: { previewId, previewRevision: previews, ticket: binding, targetVersionId: activeVersionId, receipt,
        expiresAt: new Date(Date.now() + 60000).toISOString(), impacts: [{ current, targetNodeId: 'new',
          reconciliationRequired: previews === 1, pendingTaskIds: [uuid()], invalidatedResults: [{ resultId, revision: 3 }],
          invalidatedApprovalIds: [uuid()] }] } }
    }
    assert.deepEqual(body, { previewId, previewRevision: 2, ticket: binding, targetVersionId: activeVersionId, reason: '確認退修' })
    transfers++
    Object.assign(binding, { workflowVersionId: activeVersionId, controlVersion: 2 })
    Object.assign(original, binding)
    return { json: { previewId, ticket: binding, items: [current], receipt } }
  })
  await page.evaluate(path => { location.hash = path }, '#/' + workspaceId + '/tickets/' + ticketId)
  await button('移轉整單流程').click()
  await page.getByLabel('old 的目標階段 ID').fill('new')
  await button('預覽移轉影響').click()
  await page.getByText('待對帳', { exact: true }).waitFor()
  assert.equal(await button('確認整單移轉').count(), 0)
  await button('預覽移轉影響').click()
  await page.getByText(resultId + ' v3').waitFor()
  await page.getByLabel('移轉理由').fill('確認退修')
  await page.getByLabel('已核對各卡影響與失效範圍').check()
  await button('確認整單移轉').click()
  await page.getByText('整單流程已移轉。').waitFor()
  assert.equal(transfers, 1)
})
