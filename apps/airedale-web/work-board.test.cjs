const crypto = require('node:crypto')
const assert = require('node:assert/strict')
const { suite } = require('./desk-browser.cjs')

function fixture(workspace, tickets) {
  const { workspaceId } = workspace
  const root = '/workspaces/' + workspaceId
  Object.assign(tickets[0], { ticketId: crypto.randomUUIDv7(), inputRevision: 'i1' })
  const { ticketId, inputRevision, sourceRevision, controlVersion, round, updatedAt } = tickets[0]
  const workflowVersionId = crypto.randomUUIDv7(), workItemId = crypto.randomUUIDv7()
  const ticket = { ticketId, inputRevision, sourceRevision, controlVersion, round, workflowVersionId }
  const visit = { visitId: crypto.randomUUIDv7(), nodeId: 'manual', sequence: 1, enteredAt: updatedAt }
  const current = { workItemId, inputRevision, controlVersion, visit }
  const card = { workspaceId, ticket, current, displayKey: 'QA-0-A', title: '人工核對匯出', priority: 'P1',
    summary: '檢查報表欄位', nextStep: '人工確認', processor: 'human', state: 'human_running',
    assignee: '工程師甲', warnings: [], dependencies: { mode: 'all', itemIds: [] }, nextSteps: [], allowedActions: ['submit'], updatedAt }
  const detail = { requirements: '保留原欄位', acceptanceCriteria: '欄位逐一相符', results: [], decisions: [], runs: [] }
  return { workspaceId, root, ticket, current, card, detail }
}

// Reuse the offline production shell, both engines and all three viewport widths.
suite('D02 無 AI 看板開卡、提交成果與原單互連', async ({ page, login, button, tickets, workspace, responses, session }) => {
  const { workspaceId, root, ticket, current, card, detail } = fixture(workspace, tickets)
  const { ticketId, inputRevision, workflowVersionId } = ticket
  const { workItemId, visit } = current
  const { updatedAt } = card
  const original = { ...tickets[0], workflowVersionId, workItems: [card], unread: false, attachmentCount: 0,
    progress: 'manual', waitingFor: 'team', nextStep: '處理工作項目', tasks: [], timeline: [],
    original: { summary: '合成原單', description: '合成匯出需求' },
    delivery: { development: 'pending', delivery: 'pending', verification: 'pending', acceptance: 'not_requested' } }
  const item = root + '/work-items/' + workItemId
  responses[root + '/board'] = req => {
    assert.equal(new URL(req.url()).searchParams.get('filter'), 'all')
    return { headers: { ETag: '"board"' }, json: { workspaceId, activeVersionId: workflowVersionId, columns: [
      { nodeId: 'manual', name: '人工處理', processor: 'human', processorName: '工程師', legacy: false,
        versionIds: [workflowVersionId], count: 1, cards: [card] },
    ] } }
  }
  responses[item] = () => ({ headers: { ETag: detail.results.length ? '"item-2"' : '"item-1"' }, json: { ...card, detail } })
  responses[item + '/actions'] = req => {
    assert.equal(req.method(), 'POST')
    assert.equal(req.headers()['if-match'], '"item-1"')
    assert.ok(req.headers()['idempotency-key'])
    assert.equal(detail.results.length, 0)
    const body = req.postDataJSON()
    assert.deepEqual(body.ticket, ticket)
    assert.deepEqual(body.expected, current)
    assert.equal(body.action, 'submit')
    assert.equal(body.result.summary, '合成驗證完成')
    const runId = crypto.randomUUIDv7()
    detail.results.push({ version: { resultId: crypto.randomUUIDv7(), revision: 1 }, ticket, current,
      runId, authorId: session.userId, submittedAt: updatedAt, result: body.result, valid: true })
    detail.runs.push({ runId, visitId: visit.visitId, processor: 'human', startedAt: updatedAt, endedAt: updatedAt })
    return { json: { item: { ...card, detail }, receipt: { state: 'recorded', eventId: crypto.randomUUIDv7(),
      operationId: crypto.randomUUIDv7(), receiptId: crypto.randomUUIDv7() } } }
  }
  await login('tickets', path => {
    if (!path) return { json: { items: [tickets[0]] } }
    if (path === '/' + ticketId) return { json: original }
    if (path.endsWith('/resolution')) return { json: { ticketId, inputRevision, cases: [], deliveries: [], checks: [] } }
    assert.ok(!path.endsWith('/analysis'), '人工流程不讀 AI 初判')
    return { json: { items: [] } }
  })
  await page.evaluate(id => { location.hash = '#/' + id + '/board' }, workspaceId)
  await button(card.title).click()
  const dialog = page.getByRole('dialog', { name: '工作項目詳情' })
  await dialog.getByText(detail.acceptanceCriteria).waitFor()
  await button('提交成果').click()
  await dialog.getByLabel('內部成果摘要').fill('合成驗證完成')
  await button('確認提交成果').click()
  await page.getByText(/操作已記錄/).waitFor()
  await button(card.title).click()
  const results = page.getByRole('tab', { name: '成果與決策' })
  await results.click()
  await dialog.getByText('合成驗證完成').waitFor()
  await button('查看原單').click()
  await page.getByText('合成匯出需求').waitFor()
  await page.getByRole('heading', { name: '工作項目與整單交付' }).waitFor()
  await button(card.displayKey + ' · ' + card.title).click()
  await page.waitForURL('**/#/' + workspaceId + '/board/' + workItemId)
  await results.click()
  await page.getByText('合成驗證完成').waitFor()
  assert.equal(detail.results.length, 1)
})

suite('WA01～02 同批工作切換分組、移轉重驗與撤權', async ({ page, login, button, tickets, workspace, responses }) => {
  const { workspaceId, root, ticket, current, card, detail } = fixture(workspace, tickets)
  const activeVersionId = ticket.workflowVersionId
  const old = crypto.randomUUIDv7()
  function sibling(nodeId, displayKey, title) {
    return { ...card, displayKey, title, current: { ...current, workItemId: crypto.randomUUIDv7(),
      visit: { ...current.visit, nodeId, visitId: crypto.randomUUIDv7() } } }
  }
  card.allowedActions = ['transition']
  card.nextSteps = [{ event: 'complete', targetNodeId: 'review' }]
  const stopped = { ...sibling('review', 'QA-0-B', '核對待查結果'), state: 'stopping',
    warnings: ['stop_unconfirmed'], assignee: undefined, nextStep: '等待停止收據',
    nextSteps: [{ event: 'complete', targetNodeId: 'done' }] }
  const legacy = { ...sibling('previous', 'QA-1-A', '核對舊版資料'), allowedActions: [], nextSteps: [],
    ticket: { ...ticket, ticketId: crypto.randomUUIDv7(), workflowVersionId: old } }
  function lane(nodeId, name, cards, version = activeVersionId) {
    return { nodeId, name, processor: 'human', processorName: '工程師', legacy: version !== activeVersionId,
      versionIds: [version], count: cards.length, cards }
  }
  const finished = { ...sibling('end', 'QA-0-C', '核對已完成工作'), state: 'completed',
    allowedActions: [], nextSteps: [], nextStep: '查看原單交付進度' }
  const columns = [lane('manual', '人工處理', [card, finished]), lane('review', '複核', [stopped]),
    lane('done', '結案區', []), lane('previous', '人工處理', [legacy], old)]
  const requests = [], prefix = '/api/v1' + root
  page.on('request', req => {
    const { pathname, searchParams } = new URL(req.url())
    if (pathname === prefix + '/board') requests.push(searchParams.get('search'))
    if (pathname.startsWith(prefix + '/work-items/')) requests.push(pathname.slice(prefix.length))
  })
  responses[root + '/board'] = () => ({ json: { workspaceId, activeVersionId, columns } })
  const item = '/work-items/' + current.workItemId
  let denied = false
  responses[root + item] = () => denied ? { status: 403, json: {} }
    : { headers: { ETag: '"item"' }, json: { ...card, detail } }
  await login('tickets', () => ({ json: { items: [tickets[0]] } }))
  await page.evaluate(id => { location.hash = '#/' + id + '/board' }, workspaceId)
  const names = [card.title, stopped.title, legacy.title, finished.title].sort()
  const titles = page.getByRole('button', { name: new RegExp('^(' + names.join('|') + ')$') })
  async function checkCards() {
    assert.deepEqual((await titles.allTextContents()).sort(), names)
    assert.equal(await button('移轉').count(), 1)
    await page.getByText('停止未確認').first().waitFor()
  }
  await button(card.title).waitFor()
  await checkCards()
  await page.getByRole('heading', { name: '結案區' }).waitFor()
  await page.getByText(/舊版 /).first().waitFor()
  const search = page.getByLabel('搜尋代號、標題或處理者')
  await search.fill('核對')
  await button('查詢').click()
  await button(card.title).waitFor()
  await search.fill('尚未送出')
  const group = page.getByLabel('分組', { exact: true })
  await button('清單').press('Enter')
  assert.equal(await group.inputValue(), 'node')
  const toggles = page.locator('summary, button[aria-expanded]')
  for (const [mode, label] of [['node', '人工處理'], ['state', '停止中'], ['owner', '未指派'], ['flat', null]]) {
    await group.selectOption(mode)
    await checkCards()
    await page.getByText(/等待停止收據/).first().waitFor()
    if (!label) {
      assert.equal(await toggles.filter({ hasText: /人工處理|停止中|未指派/ }).count(), 0)
      for (const text of ['複核', '停止中', '人工處理中']) await page.getByText(text).first().waitFor()
    } else {
      const matches = toggles.filter({ hasText: label })
      assert.equal(await matches.count(), mode === 'node' ? 2 : 1)
      await matches.first().click()
      assert.ok(await button(mode === 'node' ? card.title : stopped.title).isHidden())
      assert.equal(await button(finished.title).isHidden(), mode === 'node')
      assert.ok(await button(legacy.title).isVisible())
      await matches.first().click()
    }
  }
  await button('看板').click()
  assert.equal(await group.count(), 0)
  assert.equal(await search.inputValue(), '尚未送出')
  await checkCards()
  await button('清單').click()
  assert.deepEqual(requests, [null, '核對'])
  await button(card.title).click()
  const dialog = page.getByRole('dialog', { name: '工作項目詳情' })
  await dialog.getByText(detail.acceptanceCriteria).waitFor()
  await dialog.getByRole('button', { name: /返回/ }).click()
  await button('看板').click()
  const pending = '/work-items/' + stopped.current.workItemId
  const late = Promise.withResolvers()
  await page.route('**' + prefix + pending, route => late.resolve(route))
  await page.getByRole('region', { name: '複核' }).getByRole('button', { name: '展開' }).click()
  await page.getByText('讀取中…', { exact: true }).waitFor()
  const route = await late.promise
  await button('移轉').click()
  await dialog.getByLabel('操作理由（必填）').fill('送交複核')
  denied = true
  await button('確認移轉').click()
  await dialog.waitFor({ state: 'detached' })
  await route.fulfill({ headers: { ETag: '"late"' }, json: { ...stopped, detail } })
  await page.getByRole('alert').filter({ hasText: '權限' }).waitFor()
  assert.equal(await titles.count(), 0)
  assert.deepEqual(requests, [null, '核對', item, pending, item, item])
})

suite('WA03～04 本人責任跨欄平鋪、保留分組與投票後重算', async ({ page, login, button, tickets, workspace, responses, session }) => {
  const { workspaceId } = workspace, root = '/workspaces/' + workspaceId
  const { item, summary, detail, receipt } = require('./decision-fixture.mjs').example(workspaceId, session.userId)
  const { detail: work, ...card } = item
  const activeVersionId = item.ticket.workflowVersionId
  const next = structuredClone(detail)
  next.summary.ref.decisionId = crypto.randomUUIDv7()
  next.help.question = '是否建立索引？'
  work.pendingDecisions.unshift(next.summary)
  let pending = [summary, next.summary]
  function task(title, priority, waitingSince) {
    const current = { ...card.current, workItemId: crypto.randomUUIDv7(),
      visit: { ...card.current.visit, nodeId: 'manual', visitId: crypto.randomUUIDv7() } }
    return { ...card, title, current, priority, state: 'human_running', allowedActions: ['submit'],
      responsibility: { target: 'work_item', kind: 'execute', waitingSince, decisionCount: 0 } }
  }
  const urgent = task('緊急處理', 'critical', null)
  const older = task('先受派', 'high', '2026-12-30T23:00:00Z')
  const unknown = task('時間不明', 'P1', null)
  const candidate = task('僅可接手', 'P1', null)
  delete candidate.responsibility
  candidate.allowedActions = ['takeover']
  const lane = (nodeId, cards) => ({ nodeId, name: nodeId, processor: 'human', processorName: '工程師',
    legacy: false, versionIds: [activeVersionId], count: cards.length, cards })
  responses[root + '/board'] = req => {
    const params = new URL(req.url()).searchParams
    assert.equal(params.get('include'), 'responsibility,health')
    const responsibility = { target: 'decision', kind: 'required_vote', decisionId: pending[0].ref.decisionId,
      decisionCount: pending.length, waitingSince: summary.openedAt }
    assert.ok(['mine', 'requires_me'].includes(params.get('filter')))
    const columns = params.get('filter') === 'mine' ? [lane('manual', [candidate, urgent, older])]
      : [lane('dba', [{ ...card, responsibility }]), lane('manual', [urgent, older, unknown])]
    return { json: { workspaceId, activeVersionId, columns } }
  }
  responses[root + '/work-items/' + item.current.workItemId] = item
  for (const d of [detail, next]) responses[root + '/decisions/' + d.summary.ref.decisionId] = d
  responses[root + '/decisions/' + summary.ref.decisionId + '/votes'] = req => {
    assert.equal(req.postDataJSON().vote, 'approve')
    pending = [next.summary]
    work.pendingDecisions = pending
    return { json: { decision: detail, receipt } }
  }
  await login('tickets', () => ({ json: { items: [tickets[0]] } }))
  await page.evaluate(id => { location.hash = '#/' + id + '/board?filter=mine' }, workspaceId)
  await button(candidate.title).waitFor()
  await button('清單').click()
  const group = page.getByLabel('分組', { exact: true })
  await group.selectOption('owner')
  await button('等我處理').click()
  await page.getByText('待我決策 2 件').waitFor()
  assert.equal(await group.inputValue(), 'flat')
  assert.deepEqual(await page.getByRole('button', { name: /^(緊急處理|先受派|資料庫|僅可接手|時間不明)$/ }).allTextContents(),
    [urgent.title, older.title, item.title, unknown.title])
  assert.equal(await page.getByText('等待時間未知').count(), 2)
  await group.selectOption('state')
  await button('可操作（含接手）').click()
  await button(candidate.title).waitFor()
  assert.equal(await group.inputValue(), 'owner')
  await button('看板').click()
  await button('等我處理').click()
  await button('我須投票').click()
  await page.getByText(detail.help.question).waitFor()
  await button('檢視證據與決策影響').click()
  await page.getByLabel('答覆或操作理由').fill('核對完成')
  await button('核准').click()
  await page.getByText('待我決策 1 件').waitFor()
  await button('清單').click()
  assert.equal(await group.inputValue(), 'state')
  await button('我須投票').click()
  await page.getByText(next.help.question).waitFor()
  await button('返回清單').click()
  work.pendingDecisions = structuredClone(pending)
  next.summary.ref.revision++
  await button('我須投票').click()
  await page.getByText(/版本或狀態已變更/).waitFor()
  assert.equal(await button(item.title).count(), 0)
})
