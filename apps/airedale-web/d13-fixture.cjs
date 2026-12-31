const { randomUUIDv7: id } = require('node:crypto')
const assert = require('node:assert/strict')
const path = require('node:path')

// Follow desk-browser.cjs with an explicit hasTouch context per input mode
// and a separate identity for each role. No request can fall through to HTTP.
async function visit(browser, config, scenario, role, destination, check) {
  const { width, lang, theme, touch } = config
  const page = await browser.newPage({ viewport: { width, height: 800 }, hasTouch: touch,
    offline: true, serviceWorkers: 'block' })
  const errors = [], writes = []
  page.on('pageerror', e => errors.push(e.message))
  page.setDefaultTimeout(5000)
  const { workspaceId, organizationId, data } = scenario
  const userId = id(), root = '/workspaces/' + workspaceId
  const session = { userId, accessToken: 'synthetic', expiresAt: new Date(Date.now() + 120000).toISOString() }
  const workspace = { workspaceId, organizationId, roles: [role], slug: 'qa', name: 'D13', state: 'active' }
  const auth = {
    '/auth/local': session, '/auth/session/workspace': session,
    '/auth/session': { kind: 'human', userId, workspaceId, organizationId },
    '/organizations': { items: [{ organizationId, state: 'active', name: 'QA' }] },
    ['/organizations/' + organizationId + '/workspaces']: { items: [workspace] },
    ['/organizations/' + organizationId + '/me/overview']: { organizationId, asOf: new Date().toISOString(),
      workspaces: [{ workspaceId, favorite: false, pendingCount: 0 }], total: 0, filteredTotal: 0, items: [] },
    ['/organizations/' + organizationId + '/me/favorites']: { workspaceIds: [] },
    [root]: workspace,
    [root + '/workbench']: { workspaceId, capabilities: [], missing: ['ai'], aiConfigured: false },
  }
  const label = (zh, en) => lang === 'en' ? en : zh
  const button = name => page.getByRole('button', { name, exact: true })
  const activate = target => touch ? target.tap() : target.press('Enter')
  try {
    await page.addInitScript(({ lang, theme }) => {
      localStorage.setItem('dogstack.locale', lang)
      localStorage.setItem('dogstack.theme', theme)
    }, { lang, theme })
    await page.route('**/*', route => {
      const req = route.request(), url = new URL(req.url()), p = url.pathname
      if (url.origin !== 'https://airedale.invalid') return route.abort()
      if (p === '/' || /^\/(theme\.js|assets\/[\w.-]+)$/.test(p))
        return route.fulfill({ path: path.join(__dirname, 'dist', p === '/' ? 'index.html' : p) })
      const key = p.slice('/api/v1'.length)
      const etag = '"' + key + '-' + writes.length + '"'
      const reply = (json, status = 200) => route.fulfill({ json, status, headers: { ETag: etag } })
      if (auth[key]) return reply(auth[key])
      if (!key.startsWith(root + '/') || req.headers().authorization !== 'Bearer synthetic') return reply({}, 403)
      const resource = key.slice(root.length)
      if (req.method() !== 'GET') {
        writes.push({ resource, method: req.method(), body: req.postDataJSON(), headers: req.headers() })
        if (role === 'developer' && resource === scenario.answerPath) {
          const item = data[resource.slice(0, -'/actions'.length)]
          const resumed = { state: 'human_running', allowedActions: [] }
          Object.assign(item, resumed)
          Object.assign(scenario.detail.workItems[2], resumed)
          return reply({ item, receipt: scenario.receipt })
        }
        if (role === 'reviewer' && resource === scenario.ticket + '/deliveries/decisions') {
          const { blocked, receipt } = scenario
          blocked.decisions.push({ request: writes[0].body, reviewerId: userId, decidedAt: scenario.detail.updatedAt, receipt })
          return reply({ revision: ++blocked.revision, versionId: id(), receipt })
        }
        if (role === 'developer' && resource === scenario.ticket + '/invitations') {
          scenario.publicTicket.publicProgress.approvedSummary = { origin: 'human', text: writes[0].body.summary }
          return reply({ resourceId: scenario.detail.ticketId, operationId: id(), state: 'recorded' }, 202)
        }
        if (role === 'reporter' && resource === scenario.ticket + '/acceptance') {
          Object.assign(scenario.publicTicket.publicProgress, { stage: 'accepted', allowedActions: [] })
          const { ticketId, sourceRevision, inputRevision, controlVersion, round, control } = scenario.detail
          return reply({ ticketId, sourceRevision, inputRevision, controlVersion, round, control,
            resourceId: ticketId, operationId: id(), receiptId: id(), state: 'accepted' }, 202)
        }
        return reply({}, 403)
      }
      if (role === 'reporter' && resource === scenario.ticket) return reply(scenario.publicTicket)
      if (role === 'reporter' && !/\/(messages|attachments)$/.test(resource)) errors.push(resource)
      if (/\/(messages|attachments|drafts|handoffs)$/.test(resource)) return reply({ items: [] })
      if (data[resource]) return reply(data[resource])
      return reply({}, 404)
    })
    await page.goto('https://airedale.invalid/#/' + workspaceId + '/' + destination)
    await page.locator('[name=login]').fill(role)
    await page.locator('[name=password]').fill('synthetic')
    await activate(button(label('登入', 'Sign in')))
    await activate(button('D13 · qa'))
    await check({ page, label, activate, button, writes })
    assert.deepEqual(errors, [])
    const match = { reviewer: scenario.ticket + '/deliveries', reporter: scenario.ticket,
      developer: scenario.publicTicket ? scenario.ticket + '/resolution' : scenario.answerPath?.slice(0, -'/actions'.length) }[role]
    if (match) {
      assert.equal(writes.length, 1)
      assert.equal(writes[0].method, 'POST')
      assert.equal(writes[0].headers['if-match'], '"' + root + match + '-0"')
      assert.ok(writes[0].headers['idempotency-key'])
    } else assert.deepEqual(writes, [])
    assert.deepEqual(await page.evaluate(() => [document.documentElement.lang,
      getComputedStyle(document.documentElement).colorScheme, document.documentElement.scrollWidth <= innerWidth]),
    [lang, theme, true])
  } catch (error) {
    throw new Error([role, destination, ...errors, error.message].join(' '), { cause: error })
  } finally { await page.close() }
}

async function scenario() {
  const { project, receipt } = await import('./delivery-fixture.mjs')
  const { workspaceId, detail, blocked } = project()
  const ticket = '/tickets/' + detail.ticketId
  detail.sourceKind = 'jira'
  detail.source = { connectionId: id(), externalId: detail.displayKey, sourceRevision: detail.sourceRevision }
  detail.allowedActions = []
  detail.delivery.development = 'pending'
  const [web, api, db] = detail.workItems
  web.allowedActions = ['submit']
  api.state = 'waiting_dependency'
  api.dependencies.itemIds = [db.current.workItemId]
  db.state = 'needs_help'
  db.allowedActions = ['answer']
  const version = detail.workflowVersionId
  const data = { [ticket]: detail, [ticket + '/deliveries']: blocked }
  data[ticket + '/analysis'] = { ticketId: detail.ticketId, inputRevision: detail.inputRevision,
    sourceRevision: detail.sourceRevision, mode: 'observe', capabilities: [], gaps: [], deliveredRounds: 0, history: [] }
  data[ticket + '/resolution'] = { ticketId: detail.ticketId, inputRevision: detail.inputRevision,
    checks: [], deliveries: [], cases: [] }
  const columns = detail.workItems.map(card => {
    const nodeId = card.current.visit.nodeId = card.title
    data['/work-items/' + card.current.workItemId] = { ...card, detail: {
      requirements: 'MEM-101', acceptanceCriteria: 'QA', results: [], decisions: [], runs: [],
    } }
    return { nodeId, name: nodeId, processor: 'human', processorName: 'QA', legacy: false,
      versionIds: [version], count: 1, cards: [card] }
  })
  data['/board'] = { workspaceId, activeVersionId: version, columns }
  // Delivery is a later snapshot. Keep the same version and card identities.
  for (const [i, row] of blocked.rows.entries()) row.target.expected.current.visit.nodeId = columns[i].nodeId
  return { workspaceId, organizationId: id(), data, ticket, detail, blocked, receipt: receipt(),
    answerPath: '/work-items/' + db.current.workItemId + '/actions' }
}

async function repair() {
  const { project } = await import('./delivery-fixture.mjs')
  const { workspaceId, detail, view } = project()
  const { ticketId, updatedAt, inputRevision } = detail
  const ticket = '/tickets/' + ticketId
  Object.assign(detail.delivery, { delivery: 'delivered', verification: 'passed' })
  detail.displayKey = 'FIX-13'
  detail.summary = detail.original.summary = 'Export order'
  detail.original.description = 'Restore column order'
  detail.workItems.length = 1
  view.rows.length = 1
  Object.assign(detail.workItems[0], { displayKey: 'FIX-13-1', title: 'Export', state: 'completed' })
  const publicTicket = { ticketId, updatedAt, displayKey: detail.displayKey, publicProgress: {
    stage: 'waiting_confirmation', questions: [], results: [], allowedActions: ['resolved', 'unresolved'] } }
  const data = { [ticket]: detail, [ticket + '/deliveries']: view,
    [ticket + '/resolution']: { ticketId, inputRevision, deliveryRevision: view.revision, checks: [], deliveries: [], cases: [] } }
  return { workspaceId, organizationId: id(), ticket, detail, data, publicTicket, view }
}

function workflow() {
  const definition = names => ({
    entryNodeId: 'step0',
    nodes: [...names.map((name, i) => ({ name, nodeId: 'step' + i, kind: 'stage', inputs: ['ticket'], outputs: [],
      processor: { type: 'human', role: 'developer', approvalRequired: false }, ruleVersionIds: [] })),
    { nodeId: 'end', kind: 'end' }],
    edges: names.map((_, i) => ({ from: 'step' + i, to: i + 1 < names.length ? 'step' + (i + 1) : 'end',
      event: 'complete', priority: 0 })),
  })
  const workspaceId = id()
  const editor = { draft: { workspaceId, workflowId: id(), draftRevision: 1,
    definition: { nodes: [], edges: [] } }, versions: [],
    templates: { manual: definition(['Manual']), bugfix: definition(['Repair']), feature: definition(['Design', 'Integration']),
      ai_sdlc: definition(['Intake']), code_review: definition(['Review']), research: definition(['Research']),
      maintenance: definition(['Maintenance']), blank: { nodes: [], edges: [] } } }
  return { workspaceId, organizationId: id(), data: { '/workflow/draft': editor } }
}

module.exports = { visit, scenario, repair, workflow }
