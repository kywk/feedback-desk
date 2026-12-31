const assert = require('node:assert/strict')
const { randomUUIDv7: id } = require('node:crypto')
const { suite } = require('./desk-browser.cjs')

async function start({ page, workspace, open, button, responses, session, width }) {
  const { organizationId } = workspace
  const root = '/organizations/' + organizationId
  const spaces = [workspace, ...['訂單', '支付', '共用'].map((name, i) =>
    ({ ...workspace, name, slug: 'ws-' + i, workspaceId: id() }))]
  const me = root + '/me'
  const ids = spaces.map(s => s.workspaceId)
  responses[root + '/workspaces'] = { items: spaces.map(({ roles, ...s }) => s) }
  for (const s of spaces) responses['/workspaces/' + s.workspaceId] = s
  const summary = responses[me + '/overview']
  summary.workspaces = ids.map((workspaceId, i) => ({ workspaceId, favorite: i < 2, pendingCount: [2, 2, 1, 0][i] }))
  summary.total = summary.filteredTotal = 5
  summary.items = [0, 0, 1, 1, 2].map((index, i) => ({
    workspaceId: ids[index], ticketId: id(), workItemId: id(), visitId: id(), displayKey: 'QA-' + i, title: '合成工作' + i,
    priority: 'P1', nodeName: '處理', nodeId: 'work', state: 'human_running', nextStep: '下一步',
    responsibility: { kind: 'execute', waitingSince: null, target: 'work_item', decisionCount: 0 },
  }))
  responses[me + '/favorites'] = { workspaceIds: ids.slice(0, 2) }
  const exchanges = []
  responses['/auth/session/workspace'] = req => {
    const { workspaceId } = req.postDataJSON()
    assert.equal(req.headers()['if-match'], '"session"')
    assert.ok(req.headers()['idempotency-key'])
    assert.equal(req.headers().authorization, 'Bearer ' + (exchanges.at(-1) ?? session.accessToken))
    exchanges.push(workspaceId)
    responses['/auth/session'].workspaceId = workspaceId
    return { json: { ...session, accessToken: workspaceId } }
  }
  await open('login')
  await page.locator('[name=login]').fill('qa')
  await page.locator('[name=password]').fill('synthetic')
  await button('登入').click()
  await button('測試 · qa').click()
  await button('合成工作0').waitFor()
  const rail = async () => { if (width <= 960) await button('開啟側欄').click() }
  return { me, ids, exchanges, rail, summary }
}

suite('WA05 本人總數、續頁、跨區重驗與零待辦收藏對帳', async ctx => {
  const { page, responses, button } = ctx
  const { me, ids, rail, summary } = await start(ctx)
  await rail()
  const nav = page.getByRole('navigation')
  for (const [name, count] of [['工作總覽', 5], ['測試', 2], ['訂單', 2], ['支付', 1]])
    assert.match(await nav.getByRole('button', { name, exact: true }).innerText(), new RegExp(count + '$'))
  assert.equal(await button('共用').count(), 0)
  await button('所有工作區').click()
  await page.getByRole('searchbox').fill('ws-2')
  await page.getByText('開發者').waitFor()
  let key, writes = 0
  responses[me + '/favorites'] = req => {
    if (req.method() === 'PUT') {
      writes++
      assert.equal(req.headers()['if-match'], '"session"')
      key = req.headers()['idempotency-key']
      assert.deepEqual(req.postDataJSON().workspaceIds, [ids[0], ids[1], ids[3]])
      return { status: 503, json: {} }
    }
    return { headers: { ETag: '"next"' }, json: { workspaceIds: [ids[0], ids[1], ids[3]] } }
  }
  responses[me + '/favorites/receipt-lookup'] = req => {
    assert.equal(req.headers()['idempotency-key'], undefined)
    assert.equal(req.postDataJSON().idempotencyKey, key)
    return { json: { receiptId: id(), operation: 'replaceFavorites', target: 'me/favorites', status: 'committed' } }
  }
  await button('收藏').click()
  await page.getByText('已確認收藏變更。').waitFor()
  assert.equal(writes, 1)
  responses[me + '/favorites'] = req => {
    if (req.method() === 'PUT') {
      writes++
      assert.equal(req.headers()['if-match'], '"next"')
      return { status: 412, json: {} }
    }
    return { headers: { ETag: '"new"' }, json: { workspaceIds: ids.slice(0, 2) } }
  }
  await button('取消收藏').click()
  await page.getByText('收藏已變更，請核對最新順序。').waitFor()
  await button('收藏').waitFor()
  assert.equal(writes, 2)
  const pageOne = Array.from({ length: 50 }, (_, i) => ({
    ...summary.items[0], title: '續頁工作' + i, workItemId: id(), visitId: id(),
  }))
  const many = { ...summary, total: 51, filteredTotal: 51,
    workspaces: summary.workspaces.map((s, i) => ({ ...s, pendingCount: [50, 0, 1, 0][i] })) }
  let invalid = true
  responses[me + '/overview'] = req => {
    const params = new URL(req.url()).searchParams
    if (!params.has('cursor')) return { json: { ...many, items: pageOne, nextCursor: 'a+b' } }
    assert.equal(params.get('cursor'), 'a+b')
    assert.equal(params.get('kind'), 'execute')
    if (invalid) {
      invalid = false
      return { status: 400, json: {} }
    }
    return { json: { ...many, items: summary.items.slice(4) } }
  }
  await rail()
  await button('工作總覽').click()
  await page.getByLabel('責任類別').selectOption('execute')
  await button('載入更多').click()
  await page.getByText('資料已變更，請重新整理。').waitFor()
  await button('載入更多').click()
  await button('合成工作4').waitFor()
  assert.equal(await page.getByRole('button', { name: /^續頁工作/ }).count(), 50)
  const item = summary.items[4]
  responses['/workspaces/' + ids[2] + '/work-items/' + item.workItemId] = {
    ...item, title: '已過期的造訪', ticket: { ticketId: item.ticketId }, current: { workItemId: item.workItemId, visit: { visitId: id() } },
  }
  await button('合成工作4').click()
  await page.waitForURL('**/' + ids[2] + '/overview')
  await button('合成工作4').waitFor()
  assert.equal(await page.getByLabel('責任類別').inputValue(), 'execute')
  assert.equal(await page.getByText('已過期的造訪').count(), 0)
})

suite('WA06 取消保留草稿，連點序列換證，遺失回應不重送', async ctx => {
  const { page, responses, button } = ctx
  const { ids, rail, exchanges } = await start(ctx)
  await rail()
  await button('我要報案').click()
  const field = page.locator('main textarea').first()
  await field.fill('未送出內容')
  await rail()
  page.once('dialog', dialog => dialog.dismiss())
  await page.getByRole('navigation').getByRole('button', { name: '訂單', exact: true }).click()
  assert.equal(await field.inputValue(), '未送出內容')
  assert.deepEqual(exchanges, [ids[0]])
  const hold = Promise.withResolvers(), sent = Promise.withResolvers()
  const exchange = responses['/auth/session/workspace']
  responses['/auth/session/workspace'] = async req => {
    const reply = exchange(req)
    if (exchanges.length === 2) {
      sent.resolve()
      await hold.promise
    }
    return reply
  }
  await rail()
  page.once('dialog', dialog => dialog.accept())
  await button('訂單').click()
  await sent.promise
  await page.getByRole('combobox', { name: '工作區', exact: true }).selectOption(ids[2])
  assert.equal(await field.count(), 0)
  assert.equal(exchanges.length, 2)
  hold.resolve()
  await page.waitForURL('**/' + ids[2] + '/board')
  assert.deepEqual(exchanges, ids.slice(0, 3))
  responses['/auth/session/workspace'] = req => { exchange(req); return { json: {}, status: 503 } }
  await rail()
  await button('訂單').click()
  await page.locator('[name=login]').waitFor()
  assert.equal(exchanges.length, 4)
})

suite('WA06 決策重讀造訪、返回重驗、服務失敗及撤權清空', async ctx => {
  const { page, responses, session, button } = ctx
  const { me, ids, summary } = await start(ctx)
  const root = '/workspaces/' + ids[1]
  const { item, detail, binding } = require('./decision-fixture.mjs').example(ids[1], session.userId)
  const { decisionId } = binding.decision
  responses[root + '/work-items/' + item.current.workItemId] = item
  responses[root + '/decisions/' + decisionId] = detail
  Object.assign(summary.items[2], { title: item.title, ticketId: item.ticket.ticketId,
    workItemId: item.current.workItemId, visitId: item.current.visit.visitId,
    responsibility: { kind: 'required_vote', waitingSince: null, target: 'decision', decisionId, decisionCount: 1 } })
  await button('重新讀取').click()
  await button('資料庫').click()
  await page.getByText(detail.help.question).waitFor()
  responses[me + '/overview'] = () => ({ status: 503, json: {} })
  await button('返回工作總覽').click()
  await page.getByText('無法取得資料，請重試。').waitFor()
  assert.equal(await page.getByText(detail.help.question).count(), 0)
  assert.equal(await page.getByText(/等我處理 · 0/).count(), 0)
  responses[me + '/overview'] = summary
  await button('重新讀取').click()
  await button('資料庫').waitFor()
  responses[me + '/overview'] = () => ({ status: 403, json: {} })
  await page.evaluate(() => window.dispatchEvent(new Event('focus')))
  await page.getByText('無法存取，請重新確認權限。').waitFor()
  assert.equal(await button('資料庫').count(), 0)
  responses[me + '/overview'] = () => ({ status: 401, json: {} })
  await button('重新讀取').click()
  await page.locator('[name=login]').waitFor()
})

suite('WA08 零卡異常換證後重驗版本、排隊及監控權', async ctx => {
  const { page, responses, button } = ctx
  const { me, ids, summary, exchanges } = await start(ctx)
  const workspaceId = ids[3], workflowVersionId = id(), nodeId = 'test'
  const root = '/workspaces/' + workspaceId
  const alert = { workspaceId, workflowVersionId, nodeId, status: 'offline', queued: 2 }
  responses[me + '/overview'] = req => ({ json: new URL(req.url()).searchParams.get('include') === 'alerts'
    ? { ...summary, alerts: [alert] } : summary })
  const lane = { nodeId, name: '測試池', processor: 'ai', processorName: 'QA', legacy: false,
    versionIds: [workflowVersionId], count: 0, cards: [], health: [{ workflowVersionId, status: 'partial_offline',
      observedAt: new Date().toISOString(), expiresAt: new Date(Date.now() + 60000).toISOString(),
      shared: false, online: 1, total: 2, reserved: 0, capacity: 2, available: 1, queued: 1 }] }
  responses[root + '/board'] = req => {
    assert.equal(req.headers().authorization, 'Bearer ' + workspaceId)
    assert.match(new URL(req.url()).searchParams.get('include'), /health/)
    return { json: { workspaceId, activeVersionId: workflowVersionId, columns: [lane] } }
  }
  const queued = [workflowVersionId, id()].map(version => ({ ticket: { workflowVersionId: version },
    current: { workItemId: id(), visit: { nodeId, visitId: id() } } }))
  const { run } = require('./run-fixture.mjs').sample(workspaceId)
  run.context.ticket.workflowVersionId = workflowVersionId
  run.context.current.visit.nodeId = nodeId
  run.incident = { code: 'QA', reason: 'no_progress' }
  let reads = 0
  responses[root + '/runs'] = () => {
    reads++
    return { json: { instances: [], runs: [run], queued } }
  }
  await button('重新讀取').click()
  await button('查看執行監控').click()
  await page.getByText(new RegExp(queued[0].current.workItemId)).waitFor()
  assert.equal(exchanges.at(-1), workspaceId)
  assert.equal(await page.getByText(new RegExp(queued[1].current.workItemId)).count(), 0)
  await page.getByText(/服務 · 部分離線/).waitFor()
  assert.match(await page.locator('.run-list').textContent(), /無新進展.*最後心跳.*有效進展/)
  await page.goBack()
  await button('查看執行監控').waitFor()
  await page.evaluate(id => { location.hash = '#/' + id + '/board' }, workspaceId)
  await page.locator('.ds-lane-head .node-health').waitFor()
  run.context.current.visit.nodeId = 'other'
  queued.length = 0
  await button('查看執行監控').click()
  await page.getByText('沒有相符的執行或排隊項目。').waitFor()
  await page.getByText(/服務 · 部分離線/).waitFor()
  await page.goBack()
  await page.locator('.ds-lane-head .node-health').waitFor()
  delete lane.health
  await button('查看執行監控').click()
  await page.locator('.run-center [role=alert]').waitFor()
  assert.equal(reads, 2)
})
