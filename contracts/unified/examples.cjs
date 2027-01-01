const assert = require('node:assert/strict')

module.exports = ({ doc, ops, compile, resolve }) => {
  const json = item => resolve(item).content['application/json']
  const request = id => compile(json(ops.get(id).requestBody).schema)
  const response = (id, code = 200) => compile(json(ops.get(id).responses[code]).schema)
  const schema = name => compile({ $ref: '#/components/schemas/' + name })
  const valid = (check, value) => assert(check(value), JSON.stringify(check.errors))
  const reject = (check, value) => assert(!check(value), 'Unexpectedly valid: ' + JSON.stringify(value))
  const id = n => '01900000-0000-7000-8000-' + String(n).padStart(12, '0')
  const at = '2026-12-27T01:00:00Z'
  {
    const capabilities = response('readClientCapabilities')
    const current = { protocolMajor: 1, loginMethods: ['local'], features: [], minimumClientVersion: '1.0.0' }
    valid(capabilities, current)
    reject(capabilities, { ...current, features: ['desktopGrant.v1'] })
    reject(capabilities, { ...current, workspaceId: id(1) })

    const authorize = doc.paths['/oauth/authorize'].get
    const query = authorize.parameters.map(resolve)
    const required = name => {
      const param = query.find(p => p.in === 'query' && p.name === name)
      assert.equal(param?.required, true, name)
      return compile(param.schema)
    }
    const method = required('code_challenge_method')
    valid(method, 'S256')
    for (const value of ['plain', 's256', '']) reject(method, value)
    const challenge = required('code_challenge')
    valid(challenge, 'A'.repeat(43))
    for (const value of ['', 'A'.repeat(42), 'A'.repeat(42) + '+']) reject(challenge, value)
    const token = ops.get('exchangeDesktopCode').requestBody.content['application/x-www-form-urlencoded']
    const exchange = compile(token.schema)
    const grant = { grant_type: 'authorization_code', client_id: 'duke-desktop', code: 'sample',
      redirect_uri: 'http://127.0.0.1:49152/duke/callback', code_verifier: 'a'.repeat(43) }
    valid(exchange, grant)
    reject(exchange, { ...grant, code_verifier: 'a'.repeat(42) })
    const redirect = required('redirect_uri')
    for (const host of ['127.0.0.1:1', '[::1]:65535']) {
      const url = 'http://' + host + '/duke/callback'
      valid(redirect, url)
      valid(exchange, { ...grant, redirect_uri: url })
    }
    for (const host of ['example.invalid:49152', '127.0.0.1:0', '[::1]:65536']) {
      const url = 'http://' + host + '/duke/callback'
      reject(redirect, url)
      reject(exchange, { ...grant, redirect_uri: url })
    }
    reject(exchange, { ...grant, client_secret: 'forbidden' })
    const etag = compile(doc.components.parameters['If-Match'].schema)
    valid(etag, '"revision-2"')
    for (const value of ['*', 'revision-2', 'W/"revision-2"']) reject(etag, value)
  }
  {
    const note = compile(doc.components.schemas.CodeAnnotationImport)
    const context = { source: 'lint', scope: 'file', role: 'context', text: '單位為分鐘' }
    valid(note, { ...context, filePath: 'src/time.rs' })
    for (const filePath of [undefined, 'src/../time.rs', 'https://example.invalid/a', '/absolute']) {
      reject(note, { ...context, filePath })
    }
    reject(note, { ...context, scope: 'general' })
    const post = request('postThreadMessage')
    const ref = { annotationId: id(1), revision: 2, artifactId: id(2), artifactRevision: 3 }
    const message = { visitId: id(3), body: '請補測試', annotationRefs: [ref] }
    valid(post, message)
    for (const extra of [{ verdict: 'approve' }, { vote: 'approve' }, { visibility: 'public' },
      { visitId: undefined }, { annotationRefs: [{ ...ref, artifactRevision: undefined }] }]) {
      reject(post, { ...message, ...extra })
    }

    const claim = request('claimWorkItemV2')
    const ticket = { ticketId: id(4), workflowVersionId: id(5), sourceRevision: 'r1',
      inputRevision: 'i1', controlVersion: 1, round: 1 }
    const current = { workItemId: id(6), inputRevision: 'i1', controlVersion: 1,
      visit: { visitId: id(3), nodeId: 'build', sequence: 1, enteredAt: at } }
    const input = { synthetic: true, expected: { ticket, current }, mode: 'pull', instanceId: id(7),
      key: { connectionId: id(8), bindingVersion: 1 } }
    valid(claim, input)
    reject(claim, { ...input, expected: { ticket, current: { ...current, visit: undefined } } })
    reject(claim, { ...input, expected: { ticket: { ...ticket, sourceRevision: undefined }, current } })
    reject(claim, { ...input, accepted: true })
  }
  {
    const params = ops.get('readAccessMatrix').parameters.map(resolve)
    const window = params.find(p => p.name === 'workspaceIds')
    assert.equal(window.style, 'form')
    assert.equal(window.explode, false)
    const ids = Array.from({ length: 21 }, (_, i) => id(i + 1))
    valid(compile(window.schema), ids.slice(1))
    for (const value of [[], ids, [id(1), id(1)], ['all']]) reject(compile(window.schema), value)
    const search = compile(params.find(p => p.name === 'search').schema)
    valid(search, '人員')
    for (const text of ['', ' ', 'a'.repeat(129)]) reject(search, text)
    const matrix = response('readAccessMatrix')
    const member = { userId: id(1), displayName: '測試人員', kind: 'human', role: 'member', state: 'active' }
    const granted = { workspaceId: id(2), canManage: false, state: 'granted', roles: ['viewer', 'developer'] }
    const none = { workspaceId: id(3), canManage: true, state: 'none' }
    const disabled = { workspaceId: id(4), canManage: false, state: 'disabled' }
    const row = { member, groupIds: [id(5)], cells: [granted, none, disabled] }
    const page = { organizationId: id(6), workspaceIds: row.cells.map(c => c.workspaceId), items: [row] }
    valid(matrix, { ...page, nextCursor: 'page2' })
    valid(matrix, { ...page, workspaceIds: [], items: [{ ...row, cells: [] }] })
    reject(matrix, { ...page, items: [{ ...row, pendingCount: 0 }] })
    reject(matrix, { ...page, items: [{ ...row, member: { ...member, role: 'workspace_admin' } }] })
    const cell = schema('AccessMatrixCell')
    for (const roles of [[], ['organization_admin'], ['viewer', 'viewer'], undefined]) reject(cell, { ...granted, roles })
    for (const c of [none, disabled]) reject(cell, { ...c, roles: ['viewer'] })
    reject(cell, { ...none, state: 'unloaded' })
    reject(cell, { ...none, canManage: undefined })

    const group = { name: '測試群組', userIds: [member.userId] }
    const groupId = id(5)
    valid(response('listOrganizationGroups'), { items: [{ groupId, name: group.name, memberCount: 1 }] })
    valid(response('readOrganizationGroup'), { groupId, ...group })
    for (const op of ['createOrganizationGroup', 'replaceOrganizationGroup']) {
      const input = request(op)
      valid(input, group)
      valid(input, { ...group, userIds: [] })
      for (const change of [{ name: ' ' }, { name: 'a'.repeat(129) }, { userIds: [id(1), id(1)] },
        { userIds: ['bad'] }, { userIds: undefined }, { roles: ['viewer'] }, { organizationId: id(6) }]) {
        reject(input, { ...group, ...change })
      }
    }
    const lookup = request('lookupOrganizationGroupReceipt')
    const result = response('lookupOrganizationGroupReceipt')
    for (const operation of ['createOrganizationGroup', 'replaceOrganizationGroup', 'deleteOrganizationGroup']) {
      const create = operation === 'createOrganizationGroup'
      const query = { operation, target: create ? 'groups' : groupId, idempotencyKey: 'synthetic-1' }
      const receipt = { operation, target: groupId, receiptId: id(7), status: 'committed' }
      valid(lookup, query)
      valid(result, receipt)
      valid(response(operation), receipt)
      reject(response(operation), { ...receipt, operation: create ? 'deleteOrganizationGroup' : 'createOrganizationGroup' })
      for (const change of [{ target: create ? groupId : 'groups' }, { operation: 'putOrganizationMember' },
        { actor: id(1) }, { idempotencyKey: 'a b' }]) reject(lookup, { ...query, ...change })
      for (const change of [{ target: 'groups' }, { status: 'pending' }, { receiptId: undefined },
        { operation: 'putOrganizationMember' }, { idempotencyKey: query.idempotencyKey }]) reject(result, { ...receipt, ...change })
    }
  }
  {
    const person = { userId: id(1), displayName: '測試人員' }
    const view = response('readWorkspaceMember')
    valid(view, { ...person, state: 'eligible' })
    valid(view, { ...person, roles: ['developer', 'reviewer'] })
    reject(view, { ...person, state: 'eligible', roles: ['viewer'] })
    const put = request('putWorkspaceMember')
    valid(put, { roles: ['workspace_admin', 'developer', 'reviewer', 'viewer', 'reporter'] })
    for (const roles of [[], ['viewer', 'viewer'], ['organization_admin']]) reject(put, { roles })

    for (const scope of ['Workspace', 'Organization']) {
      const lookup = 'lookup' + scope + 'MembershipReceipt'
      const input = request(lookup)
      const output = response(lookup)
      const other = scope === 'Workspace' ? 'putOrganizationMember' : 'removeWorkspaceMember'
      for (const verb of ['put', 'remove']) {
        const pair = { operation: verb + scope + 'Member', target: person.userId }
        const query = { ...pair, idempotencyKey: 'synthetic-1' }
        const receipt = { ...pair, receiptId: id(2), status: 'committed' }
        valid(input, query)
        valid(output, receipt)
        for (const change of [{ operation: other }, { operation: 'replaceFavorites' }, { target: 'me' },
          { target: undefined }, { actor: id(3) }, { roles: ['viewer'] }]) {
          reject(input, { ...query, ...change })
          reject(output, { ...receipt, ...change })
        }
        for (const idempotencyKey of [undefined, '', 'a b', 'x'.repeat(129)]) reject(input, { ...pair, idempotencyKey })
        reject(output, { ...receipt, status: 'pending' })
        reject(output, { ...receipt, receiptId: undefined })
        reject(output, { ...receipt, idempotencyKey: query.idempotencyKey })
      }
    }
  }
  {
    const overview = response('readOverview')
    const params = ops.get('readOverview').parameters.map(resolve)
    const query = name => params.find(p => p.in === 'query' && p.name === name && !p.required).schema
    assert.equal(query('limit').default, 50)
    for (const n of [1, 50, 100]) valid(compile(query('limit')), n)
    for (const n of [0, 101, 1.5]) reject(compile(query('limit')), n)
    valid(compile(query('kind')), 'required_vote')
    reject(compile(query('kind')), 'mine')
    reject(compile(query('cursor')), ' ')
    const item = {
      workspaceId: id(1), ticketId: id(5), workItemId: id(6), visitId: id(7),
      displayKey: 'AD-1', title: '測試訂單', nodeId: 'review', nodeName: '審查',
      state: 'waiting_approval', priority: 'P1', nextStep: '核對結果',
      responsibility: { kind: 'required_vote', target: 'decision', decisionId: id(8), decisionCount: 2, waitingSince: null },
    }
    const page = {
      organizationId: id(9), asOf: at, total: 5, filteredTotal: 3, items: [item], nextCursor: 'page-2',
      workspaces: [2, 2, 1, 0].map((pendingCount, i) => ({ workspaceId: id(i + 1), favorite: i < 2, pendingCount })),
    }
    valid(overview, page)
    valid(overview, { ...page, total: 0, filteredTotal: 0, items: [], nextCursor: undefined,
      workspaces: [{ workspaceId: id(4), favorite: true }] })
    const manual = { kind: 'review', target: 'work_item', decisionCount: 0, waitingSince: at }
    valid(overview, { ...page, items: [{ ...item, state: 'waiting_human', responsibility: manual }] })
    for (const change of [{ comments: [] }, { attachments: [] }, { token: 'forbidden' }, { state: 'completed' },
      { visitId: undefined }, { responsibility: undefined }, { responsibility: { ...manual, decisionId: id(8) } },
      { responsibility: { ...item.responsibility, decisionId: undefined } }]) {
      reject(overview, { ...page, items: [{ ...item, ...change }] })
    }
    reject(overview, { ...page, nextCursor: '' })
    reject(overview, { ...page, total: -1 })
    const alertsQuery = compile(query('include'))
    valid(alertsQuery, 'alerts')
    for (const value of ['', 'health', 'alerts,alerts', ['alerts']]) reject(alertsQuery, value)
    const alert = { workspaceId: id(1), workflowVersionId: id(10), nodeId: 'test', status: 'offline', queued: 2 }
    for (const alerts of [[], null, [alert], [{ ...alert, status: 'partial_offline', queued: null }]]) {
      valid(overview, { ...page, alerts })
    }
    valid(overview, { ...page, total: 0, filteredTotal: 0, workspaces: [{ workspaceId: id(1), favorite: false, pendingCount: 0 }],
      items: [], nextCursor: undefined, alerts: [{ ...alert, queued: 0 }] })
    reject(overview, { ...page, alerts: [alert, alert] })
    for (const patch of [{ status: 'busy' }, { status: 'unknown' }, { status: 'online' }, { queued: -1 },
      { workflowVersionId: undefined }, { instanceId: id(2) }, { capacity: 1 }, { title: '不可見' }]) {
      reject(overview, { ...page, alerts: [{ ...alert, ...patch }] })
    }
    reject(overview, { ...page, workspaces: [{ ...page.workspaces[0], roles: [] }] })
    const replace = request('replaceFavorites')
    const favorites = response('readFavorites')
    for (const check of [replace, favorites]) {
      valid(check, { workspaceIds: [] })
      valid(check, { workspaceIds: [id(2), id(1)] })
      reject(check, { workspaceIds: [id(1)], userId: id(2) })
      reject(check, { workspaceIds: ['invalid'] })
    }
    valid(replace, { workspaceIds: [id(1), id(1)] })
    reject(favorites, { workspaceIds: [id(1), id(1)] })
    const match = compile(doc.components.parameters['If-Match'].schema)
    valid(match, '"collection-1"')
    for (const tag of ['*', 'W/"old"', '"a","b"']) reject(match, tag)
    const target = { operation: 'replaceFavorites', target: 'me/favorites' }
    const lookup = request('lookupFavoritesReceipt')
    valid(lookup, { ...target, idempotencyKey: 'synthetic-1' })
    for (const change of [{ userId: id(1) }, { operation: 'switchWorkspace' }, { target: id(1) },
      { idempotencyKey: '' }, { idempotencyKey: undefined }]) {
      reject(lookup, { ...target, idempotencyKey: 'synthetic-1', ...change })
    }
    for (const name of ['replaceFavorites', 'lookupFavoritesReceipt']) {
      const receipt = { ...target, receiptId: id(3), status: 'committed' }
      valid(response(name), receipt)
      reject(response(name), { ...receipt, idempotencyKey: 'synthetic-1' })
      reject(response(name), { ...receipt, workspaceIds: [] })
    }
  }
  for (const name of ['setRetention', 'setOrganizationRetention', 'setRetentionForReceiver']) {
    const policy = request(name)
    valid(policy, { days: 1 })
    valid(policy, { days: 3650 })
    reject(policy, { days: 0 })
    reject(policy, { days: 3651 })
    const scheduled = { days: 30, enabled: true }
    if (name === 'setRetentionForReceiver') valid(policy, scheduled)
    else reject(policy, scheduled)
  }
  const policyState = { days: 30, holds: [id(1)] }
  valid(response('readRetention'), policyState)
  valid(response('readRetentionForReceiver'), { ...policyState, enabled: false })
  reject(response('readRetentionForReceiver'), policyState)
  for (const suffix of ['', 'ForReceiver']) {
    const preview = response('previewCleanup' + suffix, 202)
    valid(preview, { previewId: id(2), count: 0 })
    reject(preview, { operationId: id(1), receiptId: id(2), resourceId: id(3) })
    valid(request('executeCleanup' + suffix), { previewId: id(2) })
    reject(request('executeCleanup' + suffix), { before: at })
  }

  const reportWindow = { from: at, until: '2026-12-28T01:00:00Z', timeZone: 'UTC' }
  const ratio = { name: 'resolution_rate', group: 'all', unit: 'ratio',
    numerator: 0, denominator: 0, value: null, coverage: null }
  const includeSdlc = ops.get('readReport').parameters.map(resolve).find(p => p.name === 'includeSdlc')
  assert.equal(includeSdlc.in, 'query')
  assert(!includeSdlc.required)
  assert.equal(includeSdlc.schema.default, false)
  valid(compile(includeSdlc.schema), true)
  reject(compile(includeSdlc.schema), 'yes')
  const statistics = response('readReport')
  valid(statistics, { ...reportWindow, metrics: [ratio, { ...ratio, value: 0, denominator: 1 }] })
  reject(statistics, { ...reportWindow, metrics: [{ ...ratio, denominator: undefined }] })
  reject(statistics, { ...reportWindow, metrics: [{ ...ratio, coverage: 2 }] })
  const auditRow = { operationId: id(1), at, actorRef: 'a'.repeat(64), action: 'createTicket' }
  const auditPage = response('readAudit')
  valid(auditPage, { items: [auditRow] })
  const trace = { eventRef: 'b'.repeat(64), runRef: 'c'.repeat(64) }
  valid(auditPage, { items: [{ ...auditRow, sdlc: trace }] })
  reject(auditPage, { items: [{ ...auditRow, sdlc: { ...trace, runRef: id(2) } }] })
  reject(auditPage, { items: [{ ...auditRow, sdlc: { ...trace, body: 'private' } }] })
  reject(auditPage, { items: [{ ...auditRow, actorRef: id(2) }] })
  reject(auditPage, { items: [{ ...auditRow, targetRef: 'synthetic' }] })
  const workspace = { workspaceId: id(2) }
  const scope = { organizationId: id(1), ...workspace }
  const jira = { webhookEvent: 'jira:issue_created', issue: { id: 1, fields: { project: { key: 'TEST' }, created: at } } }
  valid(request('receivejira'), jira)
  reject(request('receivejira'), { ...jira, issue: { id: 1 } })
  const gitlab = { object_kind: 'issue', project: { id: 1 }, object_attributes: { id: 2, iid: 1, action: 'open' } }
  reject(request('receivegitlab'), gitlab)
  valid(request('receivegitlab'), { ...gitlab, object_attributes: { ...gitlab.object_attributes, updated_at: at } })
  valid(request('ackDelivery'), { receiptId: id(3), leaseToken: 'synthetic' })
  reject(request('ackDelivery'), { receiptId: id(3) })
  const metadata = { secretId: id(4), provider: 'builtin', keyVersion: id(5) }
  for (const op of ['createSecret', 'rotateSecret']) {
    valid(request(op), { provider: 'builtin', value: 'synthetic' })
    valid(request(op), { provider: 'external', secretRef: 'test/key' })
    reject(request(op), { provider: 'external', secretRef: 'test/key', value: 'synthetic' })
    valid(response(op), metadata)
    reject(response(op), { ...metadata, value: 'synthetic' })
    reject(response(op), { ...metadata, secretRef: 'test/key' })
  }
  reject(request('rotateMasterKey'), { targetVersion: 'v2', key: 'synthetic' })
  const grant = { connectionId: id(6), resourceRef: 'test', actions: ['read'] }
  valid(request('grantConnection'), grant)
  reject(request('grantConnection'), { ...grant, actions: ['read', 'read'] })
  assert.equal(ops.get('probeConnection').requestBody, undefined)
  valid(response('listRepositories'), [])
  reject(response('listRepositories'), { items: [] })
  const change = request('switchWorkspace')
  valid(change, workspace)
  reject(change, {})
  reject(change, scope)
  reject(change, { workspaceId: id(2).replace('-7000-', '-4000-') })
  const match = compile(doc.components.parameters['If-Match'].schema)
  valid(match, '"session-1"')
  reject(match, 'W/"session-1"')
  reject(match, '*')
  reject(match, 'session-1')
  const session = response('switchWorkspace')
  valid(session, { accessToken: 'synthetic', expiresAt: at, userId: id(3) })
  reject(session, { expiresAt: at, userId: id(3) })
  const principal = { userId: id(3), displayName: 'Test', kind: 'human', platformAdmin: false }
  for (const op of ['readSession', 'readPrincipal']) {
    const check = response(op)
    valid(check, principal)
    valid(check, { ...principal, ...scope })
    reject(check, { ...principal, ...workspace })
    reject(check, { ...principal, organizationId: id(1) })
    reject(check, { ...principal, ...scope, workspaceId: null })
  }
  valid(response('readPrincipal'), { ...principal, ...scope, kind: 'service' })
  reject(response('readPrincipal'), { ...principal, kind: 'service' })

  const examples = json(ops.get('createTicket').requestBody).examples
  const direct = { ...examples.direct.value, sourceSystem: 'test', externalRef: 'run-4', attachmentIds: [id(3)] }
  const external = examples.external.value
  const create = request('createTicket')
  valid(create, direct)
  valid(create, external)
  valid(request('createPublicTicket'), direct)
  reject(request('createPublicTicket'), external)
  for (const key of Object.keys(external)) {
    reject(create, { ...direct, [key]: external[key] })
    reject(create, { ...external, [key]: undefined })
  }
  for (const key of Object.keys(direct)) reject(create, { ...external, [key]: direct[key] })
  for (const field of ['workspaceId', 'organizationId', 'actorRef', 'ticketToken', 'control']) {
    reject(create, { ...direct, [field]: id(7) })
  }
  reject(create, { ...direct, summary: ' ' })
  const rpc = report => ({ jsonrpc: '2.0', id: 1, method: 'tools/call', params: {
    name: 'create_ticket', arguments: { workspaceId: id(2), idempotencyKey: 'request1', report },
  } })
  const report = request('reportMcp')
  const init = { jsonrpc: '2.0', id: 'req', method: 'initialize', params: {
    protocolVersion: '2025-06-18', clientInfo: { name: 'test', version: '1' }, capabilities: {},
  } }
  valid(report, init)
  reject(report, { ...init, params: { ...init.params, capabilities: undefined } })
  const list = { jsonrpc: '2.0', id: 1, method: 'tools/list' }
  valid(report, list)
  reject(report, { ...list, params: {} })
  valid(report, rpc(direct))
  const flat = rpc(direct)
  flat.params.arguments = { workspaceId: id(2), summary: 'QA', description: '合成資料' }
  reject(report, flat)
  reject(request('reportMcp'), rpc(external))
  const discovery = name => ({ jsonrpc: '2.0', id: 1, result: { tools: [{ name, inputSchema: { type: 'object' } }] } })
  const reportReply = response('reportMcp')
  for (const name of Object.keys(ops.get('reportMcp')['x-tools'])) valid(reportReply, discovery(name))
  reject(reportReply, discovery('task_claim'))
  reject(reportReply, discovery('unknown_tool'))
  const supplement = { jsonrpc: '2.0', id: 2, method: 'tools/call', params: {
    name: 'supplement_ticket', arguments: { workspaceId: id(2), ticketId: id(1),
      idempotencyKey: 'supplement', ifMatch: '"i1"', body: '補充步驟' },
  } }
  valid(request('reportMcp'), supplement)
  reject(request('claimMcp'), supplement)
  const filters = ops.get('listTickets').parameters.map(resolve)
  for (const name of ['unread', 'replyNeeded', 'reportedByMe', 'overdue', 'criticalOrOverdue', 'awaitingHuman']) {
    const filter = filters.find(p => p.in === 'query' && p.name === name)
    assert(filter && !filter.required, name)
    const check = compile(filter.schema)
    valid(check, true)
    valid(check, false)
    reject(check, 'false')
    reject(check, 1)
  }
  for (const field of ['control', 'status', 'sourceKind', 'sourceState', 'progress']) {
    const check = compile(filters.find(p => p.in === 'query' && p.name === field).schema)
    for (const value of doc.components.schemas.TicketSummary.properties[field].enum) valid(check, value)
    reject(check, true)
  }
  reject(compile(filters.find(p => p.name === 'control').schema), 'awaitingHuman')
  const claim = request('claimMcp')
  const call = { jsonrpc: '2.0', id: 1, method: 'tools/call', params: {
    name: 'task_claim', arguments: { taskId: id(6), operationKey: 'synthetic' },
  } }
  valid(claim, call)
  reject(claim, rpc(direct))
  reject(request('reportMcp'), call)
  for (const { input, output } of Object.values(require('../agents/examples.json'))) {
    valid(schema('AgentInput'), input)
    valid(schema('AgentResult'), output)
    reject(schema('AgentInput'), { ...input, credential: 'hidden' })
    reject(schema('AgentResult'), { ...output, attempt_ref: '' })
    const args = { attemptId: output.attempt_ref, leaseToken: 1, operationKey: 'submit', result: output }
    valid(claim, { ...call, params: { name: 'task_submit', arguments: args } })
    reject(claim, { ...call, params: { name: 'task_submit', arguments: { ...args, leaseToken: 0 } } })
  }
  const tag = compile(doc.components.parameters['If-Match'].schema)
  valid(tag, '"v1"')
  for (const bad of ['*', 'W/"v1"', 'v1', '""', '"v1", "v2"']) reject(tag, bad)
  const conflict = { requestId: id(3), code: 'conflict', message: '內容衝突' }
  valid(response('createTicket', 409), conflict)
  reject(response('createTicket', 409), { ...conflict, body: direct })
  reject(response('controlTicket', 412), conflict)

  // E01. A persisted report may have zero tasks. Only an actual claim can show execution.
  const ticketId = id(1)
  const versions = { sourceRevision: 'r1', inputRevision: 'i1', controlVersion: 1, round: 1 }
  const ids = { operationId: id(4), receiptId: id(5), resourceId: ticketId }
  const receipt = { ...ids, ...versions, ticketId, displayKey: 'BUG-1', state: 'accepted' }
  const accepted = response('createTicket', 202)
  valid(accepted, receipt)
  for (const key of Object.keys(receipt)) reject(accepted, { ...receipt, [key]: undefined })
  const first = { ...receipt, ticketToken: 'synthetic', expiresAt: at }
  valid(response('createPublicTicket', 202), first)
  valid(response('createPublicTicket', 202), receipt)
  reject(accepted, first)
  const detail = response('readTicket')
  const ticket = { ticketId, displayKey: 'BUG-1', ...versions, summary: direct.summary, original: direct,
    sourceKind: 'builtin', sourceState: 'open', progress: 'received', control: 'active', updatedAt: at,
    allowedActions: ['help'], waitingFor: 'team', nextStep: '等待處理', tasks: [], timeline: [] }
  const taskId = id(6)
  const queued = { taskId, state: 'queued', dispatchedAt: at }
  const running = { taskId, state: 'running', executionConfirmed: true, startedAt: at }
  valid(detail, ticket)
  // S1-01 synthetic wire examples. Authorization, locking and replay require service tests.
  {
    const draftRevision = 2
    const workflowId = id(20)
    const workflowVersionId = id(21)
    const validationId = id(22)
    const processor = { type: 'human', role: 'developer', approvalRequired: false }
    const output = { key: 'summary', source: 'summary', required: true, format: 'text', verification: 'nonempty' }
    const stage = { nodeId: 'work', kind: 'stage', name: '處理', processor,
      inputs: ['ticket'], outputs: [output], ruleVersionIds: [] }
    const edge = { from: 'work', to: 'end', event: 'complete', priority: 1 }
    const definition = { entryNodeId: 'work', nodes: [stage, { kind: 'end', nodeId: 'end' }], edges: [edge] }
    const draft = { ...workspace, workflowId, draftRevision, definition }
    const ai = { type: 'ai', roles: ['engineer'], skillVersionIds: [], manualNodeId: 'work', exceptionNodeId: 'work' }
    valid(schema('WorkflowProcessor'), ai)
    for (const key of ['manualNodeId', 'exceptionNodeId']) reject(schema('WorkflowProcessor'), { ...ai, [key]: undefined })
    reject(schema('WorkflowProcessor'), { ...processor, roles: ['engineer'] })
    reject(schema('WorkflowEdge'), { ...edge, event: 'return' })
    const retry = { ...edge, event: 'return', to: 'work', maxVisits: 2, maxSeconds: 600,
      maxCostMicros: 50000, escalationNodeId: 'review' }
    for (const field of ['maxVisits', 'maxSeconds', 'maxCostMicros', 'escalationNodeId']) {
      reject(schema('WorkflowEdge'), { ...retry, [field]: undefined })
      reject(schema('WorkflowEdge'), { ...edge, [field]: retry[field] })
    }
    valid(schema('WorkflowEdge'), { ...retry,
      condition: { operator: 'and', conditions: [{ artifact: 'summary' }, { field: 'result', operator: 'equals', value: 'retry' }] } })
    reject(schema('WorkflowEdge'), { ...edge, condition: { script: 'synthetic' } })
    // S3 D03. Only the definition travels through YAML. The editor envelope stays local.
    const { parse, stringify } = require('yaml')
    const route = (from, to) => ({ ...edge, from, to })
    const end = definition.nodes[1]
    const start = (nodeId, processor) => ({
      entryNodeId: nodeId, nodes: [{ ...stage, nodeId, name: nodeId, processor }, stage, end],
      edges: [route(nodeId, 'work'), edge],
    })
    const templates = {
      manual: definition, bugfix: start('triage', ai), feature: start('design', processor),
      ai_sdlc: start('interview', processor), code_review: start('review', ai),
      research: start('research', ai), maintenance: start('maintenance', processor), blank: { nodes: [], edges: [] },
    }
    const editor = { draft, templates, versions: [] }
    const readDraft = response('readWorkflowDraft')
    valid(readDraft, editor)
    const compare = compile(ops.get('readWorkflowDraft').parameters.find(p => p.name === 'compareVersionId').schema)
    valid(compare, workflowVersionId)
    reject(compare, 'invalid')
    reject(readDraft, { ...editor, templates: { ...templates, manual: templates.bugfix } })
    reject(readDraft, { ...editor, draft: { ...draft, draftRevision: 0 } })
    reject(readDraft, { ...editor, templates: { ...templates, blank: definition } })
    for (const [name, value] of Object.entries(templates)) {
      reject(readDraft, { ...editor, templates: { ...templates, [name]: undefined } })
      assert.deepEqual(parse(stringify(value, { aliasDuplicateObjects: false })), value)
      valid(request('saveWorkflowDraft'), { draftRevision, definition: value })
    }
    reject(request('saveWorkflowDraft'), { draftRevision, definition: { ...definition, credentials: 'forbidden' } })
    reject(schema('WorkflowSnapshot'), templates.blank)
    reject(schema('WorkflowSnapshot'), { ...definition, entryNodeId: undefined })
    reject(schema('WorkflowSnapshot'), { ...definition, nodes: [] })
    const comparison = { workflowVersionId, definition, changes: [
      { kind: 'changed', before: '/entryNodeId', after: '/entryNodeId' },
      { kind: 'added', after: '/nodes/0' }, { kind: 'added', after: '/edges/0' },
    ] }
    valid(readDraft, { ...editor, draft: { ...draft, activeVersionId: workflowVersionId, definition: templates.feature },
      versions: [{ version: 1, workflowVersionId, publishedAt: at }], comparison })
    valid(schema('WorkflowComparison'), { ...comparison, changes: [
      { kind: 'removed', before: '/nodes/0' }, { kind: 'moved', before: '/nodes/1', after: '/nodes/0' },
    ] })
    for (const change of [{ kind: 'changed', before: '/nodes/0' }, { kind: 'added', after: 'invalid' },
      { kind: 'removed', before: '/nodes/0', after: '/nodes/1' }]) {
      reject(schema('WorkflowComparison'), { ...comparison, changes: [change] })
    }
    const condition = { operator: 'or', conditions: [{ field: 'sourceKind', operator: 'in', values: ['builtin'] },
      { operator: 'and', conditions: [{ artifact: 'summary' }, { field: 'priority', operator: 'equals', value: 'normal' }] }] }
    const review = { ...stage, nodeId: 'review', processor: { ...ai, skillVersionIds: [id(91)] },
      completion: condition, helpRole: 'developer', ruleVersionIds: [id(92)], contextSources: ['agents_md', 'upstream'],
      limits: { heartbeatSeconds: 30, missedHeartbeats: 3, stallSeconds: 1200, totalSeconds: 3600, maxRetries: 1 } }
    for (const invalid of [{ limits: { totalSeconds: 0 } }, { outputs: ['summary'] },
      { outputs: [{ ...output, verification: 'script' }] }, { contextSources: ['secret'] }]) {
      reject(schema('WorkflowNode'), { ...review, ...invalid })
    }
    for (const invalid of [{ ...condition, conditions: [] }, { ...condition.conditions[0], values: [1] },
      { ...condition, conditions: [{ script: 'forbidden' }] }]) reject(schema('WorkflowCondition'), invalid)
    valid(schema('WorkflowNode'), { ...stage, outputs: [output,
      { key: 'tests', source: 'tests', format: 'test_report', required: false, verification: 'human_review' }] })
    const fork = { kind: 'fork', nodeId: 'split', joinNodeId: 'join' }
    const any = { kind: 'join_any', nodeId: 'join', remaining: 'independent' }
    reject(schema('WorkflowNode'), { ...fork, joinNodeId: undefined })
    reject(schema('WorkflowNode'), { ...any, remaining: undefined })
    reject(schema('WorkflowNode'), { ...any, kind: 'join_all' })
    const members = ['frontend', 'backend', 'dba']
    for (const join of [any, { ...any, remaining: 'stop' }, { nodeId: 'join', kind: 'join_all' }]) {
      const graph = { entryNodeId: 'review',
        nodes: [review, stage, { kind: 'branch', nodeId: 'choose' }, fork,
          ...members.map(nodeId => ({ ...stage, nodeId })), join, end],
        edges: [route('review', 'choose'), route('work', 'choose'),
          { ...route('choose', 'split'), condition }, { ...route('choose', 'end'), priority: 2 },
          ...members.flatMap(name => [route('split', name), route(name, 'join')]), route('join', 'end')] }
      const restored = parse(stringify(graph, { aliasDuplicateObjects: false }))
      assert.deepEqual(restored, graph)
      valid(request('saveWorkflowDraft'), { draftRevision, definition: restored })
    }
    const publish = { draftRevision, validationId }
    const validation = { ...publish, valid: true, diagnostics: [] }
    const published = { ...draft, ...publish, workflowVersionId, version: 1, publishedAt: at }
    const binding = { ticketId, workflowVersionId, ...versions }
    reject(detail, { ...ticket, workflowVersionId })
    reject(detail, { ...ticket, workflowVersionId: 'invalid' })
    const visit = { visitId: id(23), nodeId: 'work', sequence: 1, enteredAt: at }
    const current = { workItemId: id(24), inputRevision: 'i1', controlVersion: 1, visit }
    const dependencies = { mode: 'all', itemIds: [] }
    const transition = { event: 'complete', targetNodeId: 'end' }
    const item = { ...workspace, ticket: binding, current, displayKey: 'AD-1', title: '人工處理', priority: 'normal',
      summary: '確認匯出', nextStep: '核對成果', warnings: [],
      processor: 'human', state: 'waiting_human', waitingReason: '待認領', dependencies, nextSteps: [transition],
      allowedActions: ['transition'], updatedAt: at }
    const sibling = { ...item, displayKey: 'AD-2', current: { ...current, workItemId: id(25),
      visit: { ...visit, visitId: id(26) } } }
    const targetVersionId = id(27)
    const column = { nodeId: 'work', name: '處理', processor: 'human', processorName: '工程師', legacy: true,
      versionIds: [workflowVersionId], cards: [item, sibling], count: 2 }
    const board = { ...workspace, activeVersionId: targetVersionId, columns: [column] }
    valid(response('readBoard'), board)
    reject(response('readBoard'), { ...board, columns: [{ ...column, processor: 'fork' }] })
    valid(response('readWorkItem'), item)
    reject(response('readWorkItem'), { ...item, processor: 'ai' })
    reject(response('readWorkItem'), { ...item, waitingReason: undefined })
    for (const state of ['stopping', 'reconciliation_required']) {
      reject(response('readWorkItem'), { ...item, state })
      valid(response('readWorkItem'), { ...item, state, nextSteps: [], allowedActions: ['reconcile'] })
    }
    const preview = { ticket: binding, targetVersionId }
    const mapping = { from: 'work', to: 'review' }
    valid(request('previewWorkflowTransfer'), { ...preview, mappings: [mapping] })
    reject(request('previewWorkflowTransfer'), { ...preview, mappings: [mapping, mapping] })
    const ref = { previewId: id(28), previewRevision: 1 }
    const impact = { current, targetNodeId: 'review', pendingTaskIds: [], invalidatedApprovalIds: [id(29)], invalidatedResults: [{ resultId: id(90), revision: 1 }],
      reconciliationRequired: false }
    const transferred = { ...binding, workflowVersionId: targetVersionId, controlVersion: 2 }
    const moved = { ...current, visit: { ...visit, nodeId: 'review', visitId: id(30) } }
    const completed = { ...item, state: 'completed', waitingReason: undefined, nextSteps: [], allowedActions: [] }
    const move = { ticket: binding, expected: current, transition, reason: '成果已確認' }
    const create = { ticket: binding, title: item.title, dependencies }
    reject(request('createWorkItem'), { ...create, dependencies: { mode: 'any', itemIds: [] } })
    reject(request('transitionWorkItem'), { ...move, reason: ' ', transition: { event: 'return', targetNodeId: 'work' } })
    for (const change of [{ visit: undefined }, { visit: { ...visit, sequence: 0 } }, { controlVersion: 0 }, { inputRevision: 'i0' }]) {
      reject(request('transitionWorkItem'), { ...move, expected: { ...current, ...change } })
    }
    // S2 D02. One ticket, two independent cards, one authorized manual result.
    const version = { resultId: id(80), revision: 1 }
    const runId = id(81)
    const result = { summary: '完成匯出', changes: '修正欄位', tests: '合成資料通過', evidenceIds: [id(82)] }
    const base = { ticket: binding, expected: current }
    const submit = { ...base, action: 'submit', result }
    const record = { version, runId, ticket: binding, current, authorId: id(83), submittedAt: at, result, valid: true }
    const card = { ...item, detail: { requirements: '匯出', acceptanceCriteria: '欄位完整', results: [record],
      runs: [{ runId, visitId: visit.visitId, processor: 'human', startedAt: at }], decisions: [] } }
    const read = response('readWorkItem')
    valid(read, card)
    const group = { groupId: id(93), round: 1, joinNodeId: 'join', mode: 'any',
      memberIds: [current.workItemId, sibling.current.workItemId, id(94)], completedIds: [id(94)], joined: true }
    const joinedCard = join => ({ ...card, detail: { ...card.detail, joins: [join],
      results: [{ ...record, upstreamResults: impact.invalidatedResults, valid: false }] } })
    valid(read, joinedCard(group))
    valid(read, joinedCard({ ...group, mode: 'all', joined: false }))
    valid(read, joinedCard({ ...group, mode: 'all', completedIds: group.memberIds }))
    valid(request('createWorkItem'), { ...create, dependencies: { mode: 'any', itemIds: group.memberIds } })
    for (const invalid of [{ round: 0 }, { memberIds: [] }, { completedIds: [] }, { memberIds: [id(94), id(94)] }]) {
      reject(read, joinedCard({ ...group, ...invalid }))
    }
    reject(request('transitionWorkItem'), { ...move, joined: true })
    reject(read, { ...card, detail: { ...card.detail, results: [{ ...record, version: { ...version, revision: 0 } }] } })
    reject(read, { ...item, nextSteps: [] })
    reject(read, { ...item, allowedActions: [] })
    reject(read, { ...item, warnings: ['stop_unconfirmed'] })
    reject(read, { ...completed, allowedActions: ['submit'] })
    valid(read, { ...item, warnings: ['result_unknown'], nextSteps: [], allowedActions: ['reconcile'] })
    const boardRead = response('readBoard')
    valid(boardRead, { ...board, columns: [{ ...column, count: 0, cards: [] }] })
    for (const invalid of [{ processorName: undefined }, { cards: [card] }, { cards: [{ ...item, summary: undefined }] }]) {
      reject(boardRead, { ...board, columns: [{ ...column, ...invalid }] })
    }
    const boardParams = ops.get('readBoard').parameters.map(resolve)
    const [filter, search] = ['filter', 'search'].map(name => compile(boardParams.find(p => p.name === name).schema))
    for (const mode of ['all', 'mine', 'exception', 'requires_me']) valid(filter, mode)
    assert.equal(boardParams.find(p => p.name === 'filter').schema.default, 'all')
    const expansion = boardParams.find(p => p.name === 'include')
    assert.equal(expansion.in, 'query')
    assert.equal(expansion.style, 'form')
    assert.equal(expansion.explode, false)
    assert(!expansion.required)
    const include = compile(expansion.schema)
    valid(include, ['responsibility'])
    valid(include, ['health'])
    valid(include, ['responsibility', 'health'])
    valid(include, ['health', 'responsibility'])
    for (const value of [[], [''], ['alerts'], ['health', 'health'], ['responsibility', 'responsibility']]) reject(include, value)

    {
      const busy = { workflowVersionId, status: 'busy', observedAt: at, expiresAt: '2026-12-27T01:01:00Z',
        shared: true, online: 1, total: 1, reserved: 1, capacity: 1, available: 0, queued: 2 }
      const offline = { ...busy, workflowVersionId: targetVersionId, status: 'offline', shared: false,
        online: 0, total: 2, capacity: 2, reserved: 0 }
      const aiColumn = { ...column, legacy: false, processor: 'ai', processorName: '測試池',
        versionIds: [targetVersionId, workflowVersionId], count: 0, cards: [] }
      const projected = health => ({ ...board, columns: [{ ...aiColumn, health }] })
      valid(boardRead, { ...board, columns: [aiColumn] })
      valid(boardRead, projected([offline, busy]))
      valid(boardRead, projected([{ ...offline, status: 'partial_offline', online: 1, available: 1 }]))
      valid(boardRead, projected([{ ...offline, status: 'online', online: 2, available: 2, queued: 0 }]))
      const unknown = { ...busy, status: 'unknown', online: null, total: null, reserved: null, capacity: null,
        available: null, queued: null, shared: null }
      valid(boardRead, projected([unknown]))
      for (const status of ['unknown', 'disabled', 'unconfigured', 'no_eligible']) {
        valid(boardRead, projected([{ ...unknown, status, observedAt: null, expiresAt: null }]))
      }
      reject(boardRead, { ...board, columns: [{ ...column, health: [busy] }] })
      for (const health of [null, [], [busy, busy], [{ ...unknown, online: 0 }], [{ ...offline, online: 1 }],
        [{ ...busy, available: 1 }], [{ ...busy, status: 'partial_offline' }], [{ ...busy, status: 'online' }],
        [{ ...busy, queued: -1 }], [{ ...busy, expiresAt: null }], [{ ...busy, observedAt: 'invalid' }],
        [{ ...busy, endpoint: 'forbidden' }], [{ ...busy, workflowVersionId: undefined }]]) {
        reject(boardRead, projected(health))
      }
    }

    // WA03–04. Legacy cards stay closed outside the board projection.
    const assigned = { ...item, assignee: '工程師甲', waitingReason: '待處理', allowedActions: ['submit', 'answer', 'transition'] }
    const duty = { kind: 'execute', target: 'work_item', decisionCount: 0, waitingSince: null }
    const voteDuty = { kind: 'required_vote', target: 'decision', decisionId: id(81), decisionCount: 2, waitingSince: at }
    const approvalCard = { ...item, state: 'waiting_approval', waitingReason: '待核准', nextSteps: [], allowedActions: [] }
    const withCards = (...cards) => ({ ...board, columns: [{ ...column, cards, count: cards.length }] })
    valid(boardRead, withCards(assigned, sibling))
    valid(boardRead, withCards({ ...approvalCard, priority: 'P0', responsibility: voteDuty },
      { ...sibling, assignee: '工程師甲', responsibility: duty }))
    for (const kind of ['reply', 'execute', 'review']) {
      valid(boardRead, withCards({ ...assigned, responsibility: { ...duty, kind } }))
    }
    for (const kind of ['direct', 'escalated']) {
      const help = { ...approvalCard, processor: 'ai', state: 'needs_help', waitingReason: '待回答',
        responsibility: { ...voteDuty, kind, decisionCount: 1, waitingSince: null } }
      valid(boardRead, { ...board, columns: [{ ...column, processor: 'ai', count: 1, cards: [help] }] })
      reject(schema('BoardCard'), { ...help, assignee: '工程師甲', responsibility: duty })
    }
    for (const responsibility of [null, { ...voteDuty, decisionId: undefined }, { ...voteDuty, decisionId: 'invalid' },
      { ...voteDuty, decisionCount: 0 }, { ...voteDuty, decisionCount: 1.5 }, { ...voteDuty, target: 'work_item' },
      { ...voteDuty, kind: 'candidate' }, { ...voteDuty, waitingSince: 'unknown' }, { ...voteDuty, voters: [] },
      { ...duty, waitingSince: undefined }, { ...duty, decisionCount: 1 }, { ...duty, decisionId: id(81) }]) {
      reject(boardRead, withCards({ ...assigned, responsibility }))
    }
    reject(boardRead, withCards({ ...item, responsibility: duty }))
    reject(boardRead, withCards({ ...approvalCard, responsibility: voteDuty, warnings: ['result_unknown'] }))
    for (const state of ['waiting_dependency', 'paused', 'completed', 'stopping', 'reconciliation_required', 'agent_running']) {
      const card = { ...approvalCard, state, processor: state === 'agent_running' ? 'ai' : 'human' }
      valid(schema('BoardCard'), card)
      reject(schema('BoardCard'), { ...card, responsibility: voteDuty })
    }
    reject(read, { ...assigned, responsibility: duty })
    reject(schema('WorkItemCard'), { ...assigned, responsibility: duty })
    reject(filter, 'other')
    valid(search, item.displayKey)
    reject(search, ' ')
    const action = request('actOnWorkItem')
    for (const name of ['takeover', 'pause', 'terminate', 'reconcile', 'resume']) {
      valid(action, { ...base, action: name, reason: '人工查核' })
      reject(action, { ...base, action: name, reason: ' ' })
    }
    valid(action, { ...base, action: 'answer', answer: '需要匯出' })
    for (const patch of [{ scope: 'ticket' }, { action: 'answer' }, { action: 'approve' }, { result: { summary: ' ' } },
      { result: { ...result, publish: true } }, { expected: { ...current, visit: undefined } }]) {
      reject(action, { ...submit, ...patch })
    }
    const delivery = { development: 'completed', delivery: 'delivered', verification: 'passed', acceptance: 'requested' }
    const internal = { ...ticket, workflowVersionId, workItems: [completed, sibling], delivery: {
      ...delivery, development: 'pending', delivery: 'pending', verification: 'pending', acceptance: 'not_requested' } }
    valid(detail, internal)
    const help = { ...internal, control: 'awaiting_human', controlVersion: 2, allowedActions: ['takeover'] }
    reject(detail, help)
    valid(detail, { ...help, workItems: [item, sibling].map(entry => ({ ...entry,
      ticket: { ...binding, controlVersion: 2 }, state: 'stopping', warnings: ['stop_unconfirmed'],
      nextSteps: [], allowedActions: ['reconcile'] })) })
    reject(detail, { ...internal, workflowVersionId: undefined })
    reject(detail, { ...internal, workItems: [card] })
    valid(detail, { ...internal, workItems: [completed, { ...sibling, state: 'completed', nextSteps: [], allowedActions: [] }], delivery })
    reject(detail, { ...internal, delivery: { ...delivery, acceptance: 'accepted', verification: 'failed' } })
    const invite = { action: 'request_confirmation', body: '請核對匯出', delivery: {
      results: [version], target: '合成環境', verification: '核對成功', confirmed: true,
      publicResults: [{ version, summary: '可匯出' }] } }
    valid(request('controlTicket'), invite)
    for (const patch of [{ results: [] }, { confirmed: false }, { verification: ' ' }, { publicResults: [record] }]) {
      reject(request('controlTicket'), { ...invite, delivery: { ...invite.delivery, ...patch } })
    }
    const publicId = id(84)
    const publicText = text => ({ text, origin: 'human' })
    const publicProgress = { stage: 'waiting_confirmation', questions: [], approvedSummary: publicText(invite.body),
      results: [{ publicId, summary: publicText('可匯出') }], allowedActions: ['resolved', 'unresolved', 'help'] }
    const visible = { ticketId, displayKey: ticket.displayKey, publicProgress, updatedAt: at }
    valid(detail, visible)
    valid(detail, { ...visible, publicProgress: { stage: 'waiting_input', questions: [publicText('需哪些欄位？')],
      results: [], allowedActions: ['reply', 'help'] } })
    reject(detail, { ...visible, publicProgress: { ...publicProgress, approvedSummary: { text: '缺出處' } } })
    reject(detail, { ...visible, publicProgress: { ...publicProgress, stage: 'processing', allowedActions: ['unresolved'] } })
    valid(response('listTickets'), { items: [visible] })
    for (const field of ['workItems', 'tasks', 'review', 'workflowVersionId', 'source', 'delivery']) {
      reject(detail, { ...visible, [field]: internal[field] ?? id(85) })
    }
    for (const patch of [{ results: [record] }, { allowedActions: ['takeover'] }, { stage: 'processing' },
      { stage: 'waiting_input', allowedActions: ['reply'] }, { cost: 1 }, { repositoryId: id(85) }]) {
      reject(detail, { ...visible, publicProgress: { ...publicProgress, ...patch } })
    }
    const back = { outcome: 'unresolved', publicResultIds: [publicId], comment: '缺一欄' }
    valid(request('acceptTicket'), back)
    const accept = acceptance => ({ ...supplement, params: { name: 'accept_ticket', arguments: {
      workspaceId: id(2), ticketId, idempotencyKey: 'return', ifMatch: '"i2"', acceptance } } })
    valid(report, accept(back))
    reject(report, accept({ ...back, outcome: 'help' }))
    const change = { eventId: 'event-1', ticketId, sourceRevision: 'r1', kind: 'ticket.updated', occurredAt: at, publicProgress }
    valid(response('readChanges'), { changes: [change], nextCursor: 'next' })
    reject(response('readChanges'), { changes: [{ ...change, publicProgress: internal }], nextCursor: 'next' })
    for (const patch of [{ comment: undefined }, { outcome: 'help' }, { outcome: 'resolved' }, { publicResultIds: [] },
      { publicResultIds: [publicId, publicId] }, { workItemId: current.workItemId }]) {
      reject(request('acceptTicket'), { ...back, ...patch })
    }
    // S4 D04。DBA 求助，後端等待，前端仍可繼續。受阻集合由伺服器計算。
    const backend = sibling.current.workItemId
    const frontend = id(94)
    const question = { background: '資料表調整', question: '欄位是否可空？', options: ['可空', '必填'],
      suggestion: '必填', evidenceIds: [id(82)], impact: '影響後端驗證', waitingItemIds: [backend] }
    const ask = { ...base, action: 'help', help: question }
    valid(action, ask)
    valid(read, { ...card, decisionActions: ['help'] })
    reject(read, { ...card, state: 'stopping', nextSteps: [], allowedActions: ['reconcile'], decisionActions: ['return_ai'] })
    for (const key of Object.keys(question)) reject(action, { ...ask, help: { ...question, [key]: undefined } })
    reject(action, { ...ask, blockedItemIds: [frontend] })
    const ref4 = { decisionId: id(101), revision: 2, round: 1 }
    const owner = { type: 'person', id: id(102) }
    const pending = { ref: ref4, workspaceId: item.workspaceId, current, kind: 'approval', urgency: 'high',
      openedAt: at, dueAt: '2026-12-27T02:00:00Z', overdue: false, blockedItemIds: [current.workItemId, backend],
      scope: 'item', runId, state: 'pending' }
    const waitingBackend = { ...sibling, state: 'waiting_dependency', dependencies: { mode: 'all', itemIds: [current.workItemId] },
      waitingReason: '待 DBA', nextSteps: [], allowedActions: [] }
    const independent = { ...item, displayKey: 'AD-3', current: { ...current, workItemId: frontend, visit: { ...visit, visitId: id(95) } } }
    valid(detail, { ...internal, workItems: [
      { ...item, state: 'needs_help', nextSteps: [], allowedActions: ['answer'] }, waitingBackend, independent] })
    const handoff = { handoffId: id(114), authorRef: 'dev', authorName: '工程師', occurredAt: at, body: '待釐清' }
    valid(schema('ReportingHandoff'), handoff)
    valid(schema('ReportingHandoff'), { ...handoff, scope: 'item', current, decision: ref4, runId })
    reject(schema('ReportingHandoff'), { ...handoff, scope: 'item' })
    const oldRow = { ticketId, background: '欄位', suggestion: '必填', reason: '檢查', risk: '高', impact: '後端', kind: 'review' }
    const list = response('listDecisions')
    valid(list, { items: [oldRow, { ...oldRow, decision: pending }] })
    reject(list, { items: [{ ...oldRow, decision: { ...pending, dueAt: 'soon' } }] })
    const taskAction = { ...base, decision: ref4 }
    for (const assignee of [owner, { type: 'role', role: 'developer' }, { type: 'group', id: id(103) },
      { type: 'repository_maintainer', id: id(104) }, ...['ticket_owner', 'item_owner', 'agent_owner', 'reporter',
        'workspace_admin'].map(type => ({ type }))]) valid(action, { ...taskAction, action: 'assign', assignee })
    reject(action, { ...taskAction, action: 'assign', assignee: { ...owner, grant: true } })
    valid(action, { ...taskAction, action: 'choose', option: '必填' })
    valid(action, { ...taskAction, action: 'answer', answer: '使用預設值' })
    for (const name of ['supplement', 'request_evidence', 'return_ai', 'reconcile', 'takeover']) {
      const input = { ...taskAction, action: name, reason: '確認欄位' }
      valid(action, input)
      for (const key of ['stopReceiptId', 'releaseReceiptId', 'stopped', 'stops']) reject(action, { ...input, [key]: id(107) })
    }
    reject(request('controlTicket'), { action: 'reconcile', stopReceiptId: id(107) })
    reject(request('reconcileOperation'), { reason: '查核', releaseReceiptId: id(108) })

    // D05。投票者取自登入主體。兩名獨立人員，改版後原票只供稽核。
    const second = id(105)
    const rule = { mode: 'quorum', minimum: 2, targets: [owner, { type: 'person', id: second }],
      independentReview: true, prohibitSelfApproval: true, requiredEvidence: ['測試'] }
    const policy = { kind: 'approval', owner, fallbackGroupId: id(103), calendarId: id(106), dueMinutes: 60,
      reminderMinutes: [30], escalations: [{ afterMinutes: 60, target: { type: 'workspace_admin' } }], approval: rule }
    valid(schema('WorkflowProcessor'), { ...processor, approvalRequired: true, decisionPolicy: policy })
    for (const mode of ['single', 'any', 'all', 'sequential']) {
      valid(schema('ApprovalRule'), { ...rule, mode, minimum: undefined, targets: mode === 'single' ? [owner] : rule.targets })
      reject(schema('ApprovalRule'), { ...rule, mode })
    }
    for (const patch of [{ minimum: 0 }, { minimum: undefined }, { targets: [owner, owner] },
      { mode: 'single', minimum: undefined, targets: [{ type: 'reporter' }] }]) reject(schema('ApprovalRule'), { ...rule, ...patch })
    for (const patch of [{ dueMinutes: 0 }, { reminderMinutes: [-1] }, { approval: undefined }, { autoApprove: true }]) {
      reject(schema('DecisionPolicy'), { ...policy, ...patch })
    }
    const expected = { decision: ref4, ticket: binding, current, results: [version], scope: '欄位契約',
      policyVersionId: id(109), repositoryBases: [{ repositoryId: id(104), baseRevision: 'synthetic-1' }] }
    const ballot = { expected, vote: 'approve', reason: '已驗證' }
    // 固定本例的最新授權版本。過期輸入仍可符合一般格式，須與伺服器快照比對。
    const currentVote = compile({ allOf: [json(ops.get('voteDecision').requestBody).schema,
      { properties: { expected: { const: expected } } }] })
    valid(currentVote, ballot)
    for (const change of [{ current: { ...current, controlVersion: 2 } }, { results: [{ ...version, revision: 2 }] },
      { decision: { ...ref4, revision: 1 } }, { policyVersionId: id(113) }, { repositoryBases: [] }]) {
      reject(currentVote, { ...ballot, expected: { ...expected, ...change } })
    }
    const vote = request('voteDecision')
    for (const choice of ['approve', 'return', 'reject', 'request_evidence']) valid(vote, { ...ballot, vote: choice })
    for (const field of Object.keys(expected)) reject(vote, { ...ballot, expected: { ...expected, [field]: undefined } })
    for (const patch of [{ voterId: id(83) }, { approved: true }, { reason: ' ' }, { stopReceiptId: id(107) }]) {
      reject(vote, { ...ballot, ...patch })
    }
    const approval = { proposerId: id(83), eligibleIds: [owner.id, second], approvedBy: [owner.id],
      remaining: 1, independentReviewPending: true }
    const decision = { summary: pending, binding: expected, help: question, policy, sourceNodeId: visit.nodeId,
      suggestedReturnNodeId: 'work', assignee: owner, escalationLevel: 0, stops: [], missingEvidence: [],
      approval, allowedActions: ['approve', 'return'], nextStep: 'wait' }
    const readDecision = response('readDecision')
    valid(readDecision, decision)
    valid(readDecision, { ...decision, summary: { ...pending, overdue: true }, escalationLevel: 1 })
    valid(readDecision, { ...decision, missingEvidence: ['測試'], allowedActions: ['request_evidence'], nextStep: 'supply_evidence' })
    reject(readDecision, { ...decision, missingEvidence: ['測試'] })
    reject(readDecision, { ...decision, summary: { ...pending, state: 'invalidated' } })
    const unknown = { runId, attemptId: id(110), state: 'unknown' }
    const checking = { ...decision, stops: [unknown], summary: { ...pending, state: 'checking' },
      allowedActions: ['reconcile'], nextStep: 'check_stop' }
    valid(readDecision, checking)
    valid(read, { ...card, state: 'reconciliation_required', nextSteps: [], allowedActions: ['reconcile'],
      detail: { ...card.detail, pendingDecisions: [checking.summary], stops: [unknown] } })
    valid(readDecision, { ...decision, policy: { ...policy, kind: 'clarification', approval: undefined },
      summary: { ...pending, kind: 'clarification' }, approval: undefined, allowedActions: ['choose', 'answer'] })
    for (const name of ['approve', 'takeover', 'return_ai', 'resume']) reject(readDecision, { ...checking, allowedActions: [name] })
    reject(read, { ...card, detail: { ...card.detail, stops: [unknown] } })
    const confirmed = { ...unknown, state: 'stopped', stopReceiptId: id(107), releaseReceiptId: id(108), reconciliationId: id(111) }
    for (const key of ['stopReceiptId', 'releaseReceiptId', 'reconciliationId']) {
      reject(readDecision, { ...decision, stops: [{ ...confirmed, [key]: undefined }] })
    }
    const votedRef = { ...ref4, revision: ref4.revision + 1 }
    const approved = { ...decision, stops: [confirmed], summary: { ...pending, ref: votedRef, state: 'approved' },
      binding: { ...expected, decision: votedRef },
      history: [{ decision: votedRef, actorId: second, action: 'approve', at, reason: ballot.reason }],
      approval: { ...approval, remaining: 0, independentReviewPending: false, approvedBy: [owner.id, second] },
      allowedActions: [], nextStep: 'released' }
    valid(readDecision, approved)
    // 本輪兩票且禁止自批。動態門檻和人員資格由服務端依當輪政策查驗。
    const quorum = compile({ allOf: [json(ops.get('readDecision').responses[200]).schema,
      { properties: { approval: { properties: { approvedBy: { minItems: rule.minimum,
        items: { enum: approval.eligibleIds, not: { const: approval.proposerId } } } } } } }] })
    valid(quorum, approved)
    for (const approvedBy of [[owner.id], [owner.id, approval.proposerId], [owner.id, owner.id]]) {
      reject(quorum, { ...approved, approval: { ...approved.approval, approvedBy } })
    }
    for (const patch of [{ remaining: 1 }, { approvedBy: [owner.id, owner.id] }, { independentReviewPending: true }]) {
      reject(readDecision, { ...approved, approval: { ...approved.approval, ...patch } })
    }
    for (const patch of [{ missingEvidence: ['測試'] }, { stops: [unknown] }, { summary: { ...pending, state: 'invalidated' } }]) {
      reject(readDecision, { ...approved, ...patch })
    }

    const writes = []
    {
      // S9 D12。沿用 U3 端點及重播請求，偏好不接受地址或指定收件人。
      valid(request('createSubscription'), { endpointRef: id(410) })
      valid(response('readSubscription'), { subscriptionId: id(411), endpointRef: id(410), enabled: true })
      const replay = request('replayNotification')
      valid(replay, { reason: '已核對原操作' })
      reject(replay, { reason: '重播', eventId: id(412) })
      const policy = { channels: ['in_app', 'teams'], topics: ['decision', 'run'], minimumImportance: 'important',
        mutedUntil: null, mergeSeconds: 60, escalateAfterSeconds: 300 }
      const change = { scope: 'personal', policy }
      const version = { versionId: id(413), revision: 2 }
      writes.push(['setNotificationPreferences', change, version, { scope: change.scope, ...version }])
      const set = request('setNotificationPreferences')
      valid(set, { scope: 'workspace', policy })
      valid(set, { scope: 'personal', policy: null })
      reject(set, { scope: 'workspace', policy: null })
      reject(set, { ...change, userId: id(414) })
      for (const patch of [{ channels: ['email'] }, { channels: ['in_app', 'in_app'] }, { topics: [] },
        { minimumImportance: 'all' }, { mutedUntil: 'later' }, { mergeSeconds: -1 },
        { escalateAfterSeconds: 0 }, { endpointRef: id(410) }]) reject(set, { ...change, policy: { ...policy, ...patch } })
      const prefs = response('readNotificationPreferences')
      const view = { revision: 1, workspace: policy, personal: null, effective: policy,
        canEditWorkspace: false, externalEnabled: false }
      valid(prefs, view)
      reject(prefs, { ...view, externalEnabled: true })

      const sourceEventIds = [id(415), id(416)]
      const entry = { notificationId: id(417), ticketId, topic: 'decision', importance: 'important',
        occurredAt: at, escalated: false, sourceEventIds }
      const inbox = response('listInbox')
      valid(inbox, { items: [entry] })
      valid(inbox, { items: [{ ...entry, escalated: true, escalatedAt: reportWindow.until }] })
      for (const patch of [{ sourceEventIds: [] }, { sourceEventIds: [id(415), id(415)] }, { escalated: true },
        { escalatedAt: at }, { body: 'private' }]) reject(inbox, { items: [{ ...entry, ...patch }] })
      const notification = { eventId: id(418), state: 'quarantined', attempts: 2 }
      const list = response('listNotifications')
      valid(list, { items: [notification, { ...notification, eventId: id(419), sourceEventIds }] })
      reject(list, { items: [{ ...notification, sourceEventIds: [id(415), id(415)] }] })

      const closed = { section: 'delivery', name: 'closed', unit: 'count', definition: '來源結案事件',
        numerator: 2, denominator: 1, value: 2 }
      const passed = { ...closed, section: 'quality', name: 'acceptance_passed', definition: '明確驗收通過',
        numerator: 0, value: 0 }
      const rate = { ...passed, name: 'acceptance_rate', unit: 'ratio', definition: '通過占明確回應比例',
        denominator: 0, value: null }
      const cost = { currency: 'TWD', known: 1, unknown: 1, knownMicros: 200, totalMicros: null, coverage: 0.5 }
      const missing = { ...cost, known: 0, knownMicros: null, coverage: 0 }
      const zero = { ...cost, knownMicros: 0, unknown: 0, totalMicros: 0, coverage: 1 }
      const metrics = [closed, passed, rate,
        { ...closed, section: 'human', name: 'wait_seconds', definition: '已解除等待平均秒數', unit: 'seconds' },
        { ...closed, section: 'agent', name: 'agent_successes', definition: '成功嘗試數' },
        { ...closed, section: 'usage', name: 'tokens', definition: '可信收據用量', unit: 'tokens' },
        { ...rate, section: 'knowledge', name: 'skill_success_rate', definition: '使用該技能的終局成敗中成功占比',
          groupId: id(420), numerator: 1, denominator: 2, value: 0.5 }]
      const sdlc = { asOf: reportWindow.until, metrics, costs: [cost],
        current: [{ ticketId, reason: 'missing_evidence', since: at }] }
      const report = patch => ({ ...reportWindow, metrics: [ratio], sdlc: { ...sdlc, ...patch } })
      valid(statistics, report({}))
      for (const row of [missing, zero, { ...missing, unknown: 0, coverage: null }]) {
        valid(statistics, report({ costs: [row] }))
      }
      for (const row of [{ ...cost, totalMicros: 200 }, { ...missing, knownMicros: 0 }, { ...missing, totalMicros: 0 },
        { ...zero, coverage: 0 }, { ...cost, unknown: -1 }]) reject(statistics, report({ costs: [row] }))
      for (const patch of [{ value: 0 }, { unit: 'count', denominator: 1, value: 0 },
        { denominator: 1, value: 2 }, { section: 'delivery' }, { definition: '' }]) {
        reject(statistics, report({ metrics: [{ ...rate, ...patch }] }))
      }
      reject(statistics, report({ current: [closed] }))
      reject(statistics, report({ aiAnalysis: true }))
    }
    {
      // S5 D06、D07。固定資料只驗傳輸限制，競爭與冷熱查詢量留給實庫驗收。
      const skillVersionId = id(120)
      const skillDraft = { skillKey: 'review', name: '檢查', purpose: '合成檢查', version: '2',
        source: 'external', sourceRef: 'fixture', instructions: '檢查合成輸入', references: [], scripts: [],
        tools: [], capabilities: ['diff'], roles: ['engineer'], stages: ['work'], expectedInput: 'diff', expectedOutput: 'summary' }
      const skill = { skillVersionId, draft: skillDraft, review: 'pending', enabled: false,
        compatibleInstanceIds: [], usedByDefinitionIds: [], workflowVersionIds: [] }
      const activeSkill = { ...skill, review: 'approved', enabled: true, reviewEvidenceId: id(121),
        compatibleInstanceIds: [id(122)], workflowVersionIds: [workflowVersionId] }
      valid(response('listSkills'), { items: [activeSkill] })
      for (const review of ['pending', 'rejected', 'revoked']) {
        reject(response('listSkills'), { items: [{ ...activeSkill, review }] })
      }
      reject(schema('SkillVersion'), { ...activeSkill, reviewEvidenceId: undefined })
      reject(request('createSkillVersion'), { ...skillDraft, enabled: true })
      const catalogKey = { connectionId: id(123), bindingVersion: 2 }
      const adapter = { channel: 'bridge', handshake: 'pull', dynamicSkills: false, query: false,
        cancel: false, subscribe: false, heartbeat: true }
      const catalog = { key: catalogKey, adapter, state: 'ready', lastSuccessAt: at, validUntil: '2026-12-27T01:05:00Z' }
      const outage = { key: { ...catalogKey, connectionId: id(124) }, state: 'timeout',
        adapter: { ...adapter, channel: 'a2a_1.0', handshake: 'push', query: true } }
      for (const channel of ['mcp', 'bridge', 'a2a_1.0', 'corgi']) {
        const handshake = ['mcp', 'bridge'].includes(channel) ? 'pull' : 'push'
        valid(schema('AdapterCapabilities'), { ...adapter, channel, handshake })
        reject(schema('AdapterCapabilities'), { ...adapter, channel, handshake: handshake === 'push' ? 'pull' : 'push' })
      }
      reject(schema('AgentDiscovery'), { ...catalog, validUntil: undefined })
      reject(schema('AgentDiscovery'), { ...catalog, key: { ...catalogKey, bindingVersion: 0 } })
      const role = { key: 'engineer', name: '工程師', capabilities: ['diff'], tools: [] }
      const personal = { definitionId: id(125), roles: ['engineer'], name: 'RD-01', scope: 'personal',
        ownerId: id(126), approval: 'approved' }
      const rd1 = { definitionId: personal.definitionId, instanceId: id(122), key: catalogKey, status: 'online',
        capacity: 1, reserved: 0, priority: 1, installedSkillVersionIds: [skillVersionId], capabilities: ['diff'], tools: [] }
      const rd2 = { ...rd1, definitionId: id(127), instanceId: id(128), installedSkillVersionIds: [id(129)] }
      const shared = { definitionId: rd2.definitionId, name: 'RD-02', roles: ['engineer'], scope: 'organization', approval: 'approved' }
      const dispatchStage = { nodeId: 'work', roles: ai.roles, skillVersionIds: [skillVersionId], mode: 'hybrid',
        autoReassign: false, timeoutSeconds: 30, maxRetries: 1, delegation: 'L2', maxDepth: 2 }
      valid(schema('WorkflowProcessor'), { ...ai, skillVersionIds: dispatchStage.skillVersionIds })
      reject(schema('StageDispatch'), { ...dispatchStage, delegation: 'L0' })
      const eligible = { nodeId: 'work', instanceId: rd1.instanceId, eligible: true, reasons: [], missingSkillVersionIds: [] }
      const missing = { ...eligible, instanceId: rd2.instanceId, eligible: false, reasons: ['missing_skill'],
        missingSkillVersionIds: dispatchStage.skillVersionIds }
      const policy = { strategy: 'default', workspaceConcurrency: 2, workspaceTokens: 500, workspaceCostMicros: 200,
        itemSeconds: 90, itemCostMicros: 100 }
      const resources = { synthetic: true, draftRevision, roles: [role], definitions: [personal, shared],
        instances: [rd1, rd2], catalogs: [catalog, outage], stages: [dispatchStage], eligibility: [eligible, missing],
        policy: { ...policy, organizationConcurrency: 4, organizationCostMicros: 400 } }
      valid(response('readAgentResources'), resources)
      reject(response('readAgentResources'), { ...resources, synthetic: false })
      reject(schema('DispatchDefinition'), { ...personal, ownerId: undefined })
      reject(schema('DispatchDefinition'), { ...shared, ownerId: personal.ownerId })
      reject(schema('StageEligibility'), { ...missing, eligible: true })
      reject(schema('StageEligibility'), { ...missing, missingSkillVersionIds: [] })
      const change = request('previewAgentChange')
      const registration = { action: 'register_personal', name: 'RD-01', roles: ai.roles, key: catalogKey }
      valid(change, registration)
      reject(change, { ...registration, approval: 'approved' })
      valid(change, { action: 'save_role', role: role })
      valid(change, { action: 'set_policy', policy: policy })
      reject(change, { action: 'set_policy', policy: resources.policy })
      valid(change, { action: 'bind_agent', definitionId: personal.definitionId, key: catalogKey, capacity: 1, priority: 1 })
      valid(change, { action: 'approve_agent', definitionId: personal.definitionId, reason: '合成核准' })
      valid(change, { action: 'bind_stage', stage: dispatchStage, draftRevision })
      valid(change, { action: 'enable_skill', skillVersionId, reason: '核准後啟用' })
      const skillReview = { action: 'approve_skill', skillVersionId, reviewEvidenceId: id(121), reason: '來源與安全通過' }
      const agentPreview = { previewId: id(130) }
      const trial = { synthetic: true, nodeId: 'work', instanceId: rd2.instanceId, sampleId: 'synthetic_basic' }
      reject(request('trialAgentBinding'), { ...trial, sampleId: 'production' })
      const context = { ticket: binding, current }
      const claim = { synthetic: true, expected: context, mode: 'pull', instanceId: rd1.instanceId, key: catalogKey }
      for (const mode of ['manual', 'push', 'pull']) valid(request('claimWorkItem'), { ...claim, mode })
      for (const patch of [{ synthetic: false }, { mode: 'hybrid' }, { depth: 0 }, { expected: { current } }]) {
        reject(request('claimWorkItem'), { ...claim, ...patch })
      }
      const attempt = { attemptId: id(131), reservationId: id(132), instanceId: rd1.instanceId, key: catalogKey }
      const reservation = { ...attempt, runId, skillVersionIds: dispatchStage.skillVersionIds }
      const reserved = { state: 'reserved', reservation }
      const unconfirmed = { ...attempt, state: 'sent_unknown' }
      const acceptance = { ...attempt, state: 'accepted', externalWorkId: 'fixture-1', acceptanceVersion: 1 }
      // 固定當輪資格與預留，驗證不能拿另一個候選或另一版綁定的確認當作收據。
      const sameAttempt = compile({ allOf: [json(ops.get('confirmAgentAcceptance').requestBody).schema,
        { properties: { expected: { const: context }, acceptance: { properties:
          Object.fromEntries(Object.entries(attempt).map(([field, value]) => [field, { const: value }])) } } }] })
      const confirmation = { synthetic: true, expected: context, acceptance }
      valid(sameAttempt, confirmation)
      for (const patch of [{ instanceId: rd2.instanceId }, { key: outage.key }, { attemptId: id(133) },
        { key: { ...catalogKey, bindingVersion: 1 } }, { reservationId: id(134) }]) {
        reject(sameAttempt, { ...confirmation, acceptance: { ...acceptance, ...patch } })
      }
      const claimView = { synthetic: true, context, candidates: [eligible, missing], decision: reserved }
      valid(response('readAgentClaim'), claimView)
      valid(response('readAgentClaim'), { ...claimView, acceptance })
      valid(response('readAgentClaim'), { ...claimView, acceptance: unconfirmed })
      reject(response('readAgentClaim'), { ...claimView, decision: undefined, acceptance: unconfirmed })
      valid(schema('ClaimDecision'), { state: 'queued', reason: 'capacity' })
      valid(schema('ClaimDecision'), { state: 'manual', reason: 'depth' })
      reject(schema('ClaimDecision'), { state: 'queued', reason: 'depth' })
      reject(schema('ClaimDecision'), { state: 'manual', reason: 'budget', reservation })
      reject(schema('ClaimDecision'), { state: 'reserved', reservation: { ...reservation, reservationId: undefined } })
      reject(schema('AdapterAcceptance'), { ...acceptance, externalWorkId: undefined })
      reject(schema('AdapterAcceptance'), { ...acceptance, state: 'sent_unknown' })
      reject(schema('AdapterAcceptance'), { ...acceptance, acceptanceVersion: 0 })
      // S6 D07～D09。固定已受理的 S5 預留、S4 決策及伺服器時鐘。
      const defaults = { heartbeatSeconds: 30, missedHeartbeats: 3, leaseSeconds: 120,
        warnSeconds: 600, stallSeconds: 1200, timeoutSeconds: 3600, maxRetries: 2, sameErrorLimit: 3 }
      for (const [key, value] of Object.entries(defaults)) {
        assert.equal(doc.components.schemas.RunPolicy.properties[key].default, value)
      }
      const limits = { ...defaults, unchangedFailureLimit: 2, roundTripLimit: 4, toolLimit: 50,
        maxDepth: 2, tokenLimit: 400, costLimitMicros: 70 }
      valid(schema('WorkspaceDispatchPolicy'), { ...policy, itemSeconds: 7200, runPolicy: limits })
      valid(schema('StageDispatch'), { ...dispatchStage, timeoutSeconds: 3600, maxRetries: 2, runPolicy: limits })
      for (const key of Object.keys(limits)) reject(schema('RunPolicy'), { ...limits, [key]: -1 })
      const usage = { elapsedSeconds: 30, humanWaitSeconds: 0, retries: 0, reassignments: 0, sameErrors: 0,
        unchangedFailures: 0, roundTrips: 0, toolCalls: 1, depth: 0, tokens: 10, remainingTokens: 390, controlModelCalls: 0 }
      const after = seconds => new Date(Date.parse(at) + seconds * 1000).toISOString()
      const clock = { startedAt: at, lastHeartbeatAt: after(30), leaseExpiresAt: after(150), probeAt: after(120),
        warnAt: after(600), stallAt: after(1200), deadlineAt: after(3600) }
      const run = { synthetic: true, context, reservation, revision: 2, state: 'running', health: 'busy',
        usage, clock, allowedActions: ['pause', 'stop'] }
      const list = response('listRuns')
      const instances = [{ instanceId: rd1.instanceId, health: 'busy', capacity: 1, reserved: 1 }]
      valid(list, { instances, runs: [run], queued: [] })
      valid(list, { instances: [], runs: [], queued: [context] })
      reject(list, { instances, runs: [{ ...run, usage: { ...usage, controlModelCalls: 1 } }], queued: [] })
      const heartbeat = { kind: 'heartbeat' }
      const leaseId = id(135)
      const report = { synthetic: true, expected: context, reservation, leaseId, sequence: 1, signal: heartbeat }
      const eventInput = request('reportRunEvent')
      const nextReport = compile({ allOf: [json(ops.get('reportRunEvent').requestBody).schema,
        { properties: { expected: { const: context }, reservation: { const: reservation },
          leaseId: { const: leaseId }, sequence: { minimum: 2 } } }] })
      const evidenceId = id(136)
      const progress = { kind: 'progress', source: 'test', evidenceId }
      const next = { ...report, sequence: 2, signal: progress }
      valid(nextReport, next)
      for (const patch of [{ sequence: 1 }, { leaseId: id(137) }, { reservation: { ...reservation, key: outage.key } },
        { expected: { ...context, current: { ...current, controlVersion: 2 } } }]) reject(nextReport, { ...next, ...patch })
      for (const source of ['stage', 'tool', 'test', 'artifact', 'checkpoint']) {
        valid(eventInput, { ...next, signal: { ...progress, source } })
      }
      const resultSignal = { kind: 'result', reasonId: id(138), evidenceId, receiptId: id(139) }
      for (const result of ['COMPLETED', 'NEEDS_INPUT', 'NEEDS_DECISION', 'NEEDS_APPROVAL', 'BLOCKED',
        'VALIDATION_FAILED', 'FAILED', 'CANCELLED']) valid(eventInput, { ...next, signal: { ...resultSignal, result } })
      valid(eventInput, { ...next, signal: { kind: 'error', errorId: id(140), evidenceId } })
      const queryId = id(141)
      for (const status of ['running', 'completed', 'stopped', 'unknown']) {
        valid(eventInput, { ...next, signal: { kind: 'probe', queryId, status, evidenceId } })
      }
      for (const signal of [{ ...heartbeat, evidenceId }, { ...progress, evidenceId: undefined },
        { ...resultSignal, result: 'TIMEOUT' }, { ...resultSignal, result: 'COMPLETED', nextNode: 'end' },
        { kind: 'probe', status: 'running', evidenceId }, { kind: 'released' }]) reject(eventInput, { ...next, signal })
      for (const patch of [{ synthetic: false }, { sequence: 0 }, { deadlineAt: after(7200) }]) {
        reject(eventInput, { ...report, ...patch })
      }
      const entry = { revision: 2, recordedAt: after(30), kind: 'report', sequence: 1, signal: heartbeat, effectiveProgress: false }
      const detail = { run, policy: limits, lastSequence: 1, events: [entry], leaseId }
      valid(response('readRun'), detail)
      reject(response('readRun'), { ...detail, events: [{ ...entry, effectiveProgress: true }] })
      const timeline = schema('RunTimelineEvent')
      for (const effectiveProgress of [true, false]) valid(timeline, { ...entry, signal: progress, effectiveProgress })
      const stamp = { revision: 3, recordedAt: after(120) }
      for (const kind of ['warning', 'restart_reconcile', 'fenced', 'stop_requested', 'released']) {
        valid(timeline, { ...stamp, kind, evidenceId })
      }
      const reminder = { ...stamp, kind: 'notified', reason: 'no_progress', notificationId: id(145) }
      valid(timeline, reminder)
      reject(timeline, { ...reminder, notificationId: undefined })
      for (const kind of ['probe_requested', 'cleanup_requested']) valid(timeline, { ...stamp, kind, queryId })
      for (const [code, reason] of [['TIMEOUT', 'deadline'], ['CONNECTION_LOST', 'missed_heartbeats'],
        ['STALLED', 'unchanged_test'], ['BUDGET_EXCEEDED', 'cost']]) {
        valid(timeline, { ...stamp, kind: 'incident', incident: { code, reason } })
      }
      reject(timeline, { ...stamp, kind: 'incident', incident: { code: 'TIMEOUT', reason: 'tokens' } })
      const control = { synthetic: true, expected: context, attemptId: attempt.attemptId, action: 'stop' }
      for (const action of ['pause', 'stop', 'reconcile', 'reassign']) valid(request('controlRun'), { ...control, action })
      const stop = { runId, attemptId: attempt.attemptId, state: 'unknown' }
      const checking = { ...run, revision: 3, state: 'pending', decision: ref4, allowedActions: ['reconcile'], stop }
      const checkRun = schema('RunSummary')
      valid(checkRun, checking)
      for (const state of ['sent_unknown', 'probing', 'verifying', 'stopping', 'pending']) {
        const waiting = { ...checking, state, clock: state === 'sent_unknown' ? undefined : clock,
          stop: ['stopping', 'pending'].includes(state) ? stop : undefined }
        valid(checkRun, waiting)
        reject(checkRun, { ...waiting, allowedActions: ['reassign'] })
      }
      const proof = { stopReceiptId: id(142), releaseReceiptId: id(143), reconciliationId: id(144) }
      const cleanup = { kind: 'cleanup', queryId, ...proof }
      valid(eventInput, { ...next, signal: cleanup })
      for (const patch of [{ action: 'release' }, { ...proof }, { synthetic: false }]) {
        reject(request('controlRun'), { ...control, ...patch })
      }
      const released = { ...checking, revision: 4, state: 'released', allowedActions: ['reassign'],
        stop: { ...stop, state: 'stopped', ...proof } }
      valid(checkRun, released)
      // 模擬伺服器查回同次嘗試的三份收據。一般 JSON Schema 不會比對跨資源的識別。
      const verifiedRelease = compile({ allOf: [{ $ref: '#/components/schemas/RunSummary' },
        { required: ['stop'], properties: { reservation: { const: reservation }, stop: { const: released.stop } } }] })
      valid(verifiedRelease, released)
      for (const field of ['runId', 'attemptId', ...Object.keys(proof)]) {
        reject(verifiedRelease, { ...released, stop: { ...released.stop, [field]: id(146) } })
      }
      reject(checkRun, { ...released, stop })
      for (const field of Object.keys(proof)) {
        reject(checkRun, { ...released, stop: { ...released.stop, [field]: undefined } })
        reject(eventInput, { ...next, signal: { ...cleanup, [field]: undefined } })
      }
      // S7 D09、D10。共用同一次 S5 預留與 S6 查證，寫入一併驗收據及事件。
      {
        const versionId = id(150)
        const version = { versionId, revision: 1 }
        const markdown = '# 合成規範\n僅使用合成資料'
        const repo = { kind: 'directory', sourceId: id(151), version: 'fixture-v1' }
        const evidence = { kind: 'evidence', sourceId: id(152), version: '1' }
        const nodeId = current.visit.nodeId
        const allocation = { rules: 4800, roleSkills: 4800, task: 8000, memory: 6400, artifacts: 6400, reserve: 1600 }
        const budget = { nodeId, limit: 32000, allocation }
        const rule = { versionId, scope: { layer: 'stage', nodeId }, mandatory: true, markdown,
          sources: [repo], state: 'active', reviewerId: id(153), reason: '人工確認', createdAt: at }
        const rules = { revision: 1, versions: [rule], repositoryRules: [{ source: repo, markdown }], budgets: [budget] }
        valid(response('readRules'), rules)
        reject(response('readRules'), { ...rules, repositoryRules: [{ source: evidence, markdown }] })
        reject(response('readRules'), { ...rules, versions: [{ ...rule, reviewerId: undefined }] })
        for (const scope of [{ layer: 'organization' }, { layer: 'workspace' }, rule.scope,
          { layer: 'role', role: 'RD' }, { layer: 'work_item', workItemId: current.workItemId }]) {
          valid(schema('RuleScope'), scope)
        }
        for (const scope of [{ layer: 'stage' }, { layer: 'workspace', nodeId }, { layer: 'directory' }]) {
          reject(schema('RuleScope'), scope)
        }
        const change = { action: 'import', scope: rule.scope, mandatory: true, markdown, sources: [repo] }
        const preview = { nodeId, instanceId: attempt.instanceId, change }
        valid(request('previewRuleChange'), preview)
        reject(request('previewRuleChange'), { ...preview, nodeId: undefined })
        const itemChange = { ...change, scope: { layer: 'work_item', workItemId: current.workItemId } }
        reject(request('previewRuleChange'), { change: itemChange })
        valid(request('previewRuleChange'), { change: itemChange, expected: context })
        const previewId = id(154)
        const impact = { previewId, expiresAt: catalog.validUntil, applicable: true, ruleVersionIds: [versionId],
          repositoryRules: [repo], effectiveMarkdown: markdown, conflicts: [], affectedNodes: [nodeId],
          affectedWorkItemIds: [current.workItemId] }
        const conflict = { ...impact, conflicts: [{ code: 'repository_conflict', sources: [repo] }] }
        const previewSchema = schema('RulePreview')
        const receipt = { operationId: id(155), receiptId: id(156), eventId: id(157), state: 'recorded' }
        reject(previewSchema, { ...conflict, receipt })
        valid(previewSchema, { ...conflict, receipt, applicable: false })
        reject(request('applyRuleChange'), { previewId, confirmed: false })
        reject(schema('RuleChange'), { ...change, sources: [] })
        valid(schema('RuleChange'), { action: 'budget', budget })
        reject(schema('ContextBudget'), { ...budget, limit: 0 })
        for (const action of ['approve', 'reject', 'revoke']) {
          valid(schema('RuleChange'), { action, versionId, reason: '核對影響' })
        }

        const proposal = { change: { action: 'add', markdown }, category: 'engineering', scope: 'workspace',
          expected: context, runId, evidence: [evidence], reason: '重複驗證', conflicts: [], openQuestions: [] }
        const proposalVersionId = id(158)
        const pending = { proposalVersionId, revision: 1, proposal, state: 'pending', createdAt: at, impacts: [], reviews: [] }
        const review = { proposalVersionId, revision: 1, decision: { action: 'approve' }, reason: '驗證通過' }
        const memory = { ...version, proposalVersionId, category: proposal.category, scope: proposal.scope,
          markdown, state: 'active', sources: [evidence], lastVerifiedAt: at, reviewId: id(159) }
        const search = { view: 'search', revision: 1, matches: [memory], proposals: [], history: [] }
        const read = response('readMemory')
        valid(read, search)
        valid(read, { ...search, view: 'review', proposals: [pending] })
        reject(read, { ...search, proposals: [pending] })
        for (const state of ['pending', 'rejected', 'revoked', 'superseded', 'reconfirm']) {
          reject(read, { ...search, matches: [{ ...memory, state }] })
        }
        for (const action of ['amend', 'replace', 'revoke', 'question']) {
          const draft = { action, targetVersionId: versionId }
          if (['amend', 'replace'].includes(action)) draft.markdown = markdown
          valid(schema('MemoryDraft'), draft)
          reject(schema('MemoryDraft'), { ...draft, targetVersionId: undefined })
        }
        for (const decision of [{ action: 'return' }, { action: 'reject' }, { action: 'edit_approve', markdown },
          { action: 'merge', targetVersionId: versionId, markdown }]) {
          valid(request('reviewMemory'), { ...review, decision })
        }
        reject(request('reviewMemory'), { ...review, decision: { action: 'merge', markdown } })
        reject(request('proposeMemory'), { ...proposal, evidence: [] })
        reject(request('proposeMemory'), { ...proposal, state: 'active' })
        const target = { kind: 'memory', versionId }
        valid(response('listMarkdownSources'), { targets: [target] })
        reject(request('exportMarkdown'), { target, format: 'markdown', gitPush: true })
        reject(request('exportMarkdown'), { target: { ...target, kind: 'proposal' }, format: 'markdown' })

        const { attemptId, reservationId } = attempt
        const contextVersionId = id(160)
        const withContext = { ...reservation, contextVersionId, ruleVersionIds: [versionId] }
        valid(schema('ClaimReservation'), withContext)
        reject(schema('ClaimReservation'), { ...reservation, contextVersionId })
        const loaded = { status: 'loaded', category: 'rules', source: repo, required: true, tokens: 20 }
        const snapshot = { versionId: contextVersionId, revision: 1, capturedAt: at, expected: context,
          attemptId, reservationId, budget, used: { rules: 20, roleSkills: 0, task: 0, memory: 0, artifacts: 0, reserve: 0 },
          totalTokens: 20, entries: [loaded], state: 'ready', blockers: [] }
        valid(response('readRunContext'), { runId, versions: [snapshot] })
        reject(schema('ContextSnapshot'), { ...snapshot, entries: [] })
        for (const reason of ['pending', 'revoked', 'unauthorized', 'cross_workspace', 'other_agent_log']) {
          const excluded = { status: 'excluded', reason }
          valid(schema('ContextEntry'), excluded)
          for (const patch of [{ source: repo }, { summary: markdown }, { tokens: 10 }]) {
            reject(schema('ContextEntry'), { ...excluded, ...patch })
          }
        }
        for (const blocker of ['required_overflow', 'rule_conflict', 'source_denied', 'revoked_rule']) {
          const blockers = [blocker]
          reject(schema('ContextSnapshot'), { ...snapshot, blockers })
          valid(schema('ContextSnapshot'), { ...snapshot, state: 'blocked', blockers, entries: [] })
          reject(response('readAgentClaim'), { ...claimView, contextBlockers: blockers })
          valid(response('readAgentClaim'), { ...claimView, decision: undefined, contextBlockers: blockers })
        }
        reject(schema('ContextSnapshot'), { ...snapshot, state: 'blocked' })
        reject(schema('ContextEntry'), { ...loaded, reasoning: 'private' })
        const supplement = { expected: context, attemptId, baseVersionId: contextVersionId,
          sources: [evidence], reason: '補充驗證' }
        const rebuild = { action: 'rebuild', expected: context, attemptId, contextVersionId, runRevision: checking.revision }
        const content = { goal: '驗收', done: ['比對版本'], remaining: ['重驗'], decisions: ['因失聯暫停'],
          files: [], branches: [], commits: [], environment: 'synthetic', artifacts: [], verification: ['通過'],
          blockers: ['待查'], openQuestions: [], nextSteps: ['核對收據'], sources: [evidence] }
        const handoff = { ...version, createdAt: at, contextVersionId, runRevision: checking.revision,
          trigger: 'interruption', latestEvidenceId: evidence.sourceId, content }
        const view = { runId, attemptId, expected: context, status: 'available', handoff, stop }
        const readHandoff = response('readRunHandoff')
        valid(readHandoff, view)
        valid(readHandoff, { ...view, stop: released.stop })
        reject(readHandoff, { ...view, stop: { ...stop, state: 'stopped' } })
        reject(readHandoff, { ...view, handoff: { ...handoff, latestEvidenceId: undefined } })
        reject(readHandoff, { ...view, status: 'restricted' })
        valid(readHandoff, { ...view, status: 'restricted', handoff: undefined })
        for (const trigger of ['pause', 'finish', 'reassign', 'session_switch']) {
          valid(request('recordRunHandoff'), { action: 'save', expected: context, attemptId, contextVersionId, trigger, content })
        }
        for (const patch of [{ content }, { stop: released.stop }, { reassign: true }]) {
          reject(request('recordRunHandoff'), { ...rebuild, ...patch })
        }
        // S8 D11。MEM-101 的三張卡分別綁定 member-web、member-api、member-db。
        {
          const read = response('readDeliveries')
          const human = { kind: 'human', principalId: id(500) }
          const agent = { kind: 'agent', reservation: withContext, acceptanceReceiptId: id(501),
            leaseId, runRevision: run.revision, memoryVersionIds: [id(502)] }
          const planId = id(503)
          const requirementVersionId = id(504)
          const digest = 'sha256:' + 'a'.repeat(64)
          const environments = ['sit', 'uat', 'production'].map((tier, i) => ({
            tier, environmentId: id(510 + i), gate: ['automatic', 'human_approval', 'human_execution'][i],
            credentialRefId: id(520 + i), verifierId: id(530 + i), agents: i === 2 ? [] : [rd1.instanceId],
            operators: [human.principalId], fingerprintRequired: i === 0, provider: 'runner',
          }))
          const policy = { buildProfileId: id(540), testProfileId: id(541), forcePush: false,
            grants: [{ principalId: human.principalId, permissions: ['read', 'modify', 'test'] }],
            agents: [rd1.instanceId], environments }
          const repoInput = { name: 'member-db', mode: 'local', locator: '/synthetic/member-db',
            baseBranch: 'main', purpose: 'schema', stack: ['sql'], dependencies: [], engineering: policy,
            rules: [{ action: 'read', effect: 'allow', pathPattern: 'schema/*', riskFloor: 1,
              sources: [], modules: [], keywords: [] }] }
          valid(request('createRepository'), repoInput)
          valid(request('replaceRepository'), repoInput)
          valid(response('readRepository'), { repositoryId: id(562), ruleVersion: 1, config: repoInput })
          valid(schema('EngineeringPolicy'), policy)
          reject(schema('EngineeringPolicy'), { ...policy, forcePush: true })
          reject(schema('EngineeringPolicy'), { ...policy, grants: [{ principalId: id(500), permissions: ['merge'] }] })
          for (const env of environments.slice(1)) reject(schema('DeliveryEnvironment'), { ...env, gate: 'automatic' })
          reject(schema('DeliveryEnvironment'), { ...environments[2], agents: [rd1.instanceId] })
          const targets = [0, 1, 2].map(i => ({
            expected: i ? { ticket: binding, current: { ...current, workItemId: id(550 + i) } } : context,
            repositoryId: id(560 + i), ruleVersion: 1, baseCommit: '1'.repeat(40),
            isolation: ['worktree', 'clone', 'remote_copy'][i], executor: ['local', 'container', 'remote'][i],
            locationId: id(570 + i), scopeIds: [id(580 + i)], overlap: i === 2 ? 'exclusive' : 'queue',
            environmentIds: environments.map(e => e.environmentId), dependsOn: i === 1 ? [id(562)] : [],
          }))
          const plan = { synthetic: true, ticket: binding, requirementVersionId, targets }
          const decision = { synthetic: true, ticket: binding, planId, evidenceDigest: digest,
            confirmed: true, decision: 'approve', gate: { kind: 'plan' } }
          const action = { synthetic: true, planId, expected: context, repositoryId: targets[0].repositoryId,
            step: { action: 'build' } }
          const ci = { buildId: id(590), commit: '2'.repeat(40), build: 'passed', tests: 'passed', artifactDigest: digest }
          const report = { synthetic: true, planId, expected: context, repositoryId: action.repositoryId,
            actor: agent, operationId: id(600), adapterReceiptId: id(601), sequence: 1, observedAt: at,
            result: 'observed', ci }
          const event = { ticketId, ...version }
          writes.push(['planDelivery', plan, version, event], ['actOnDelivery', action, version, event],
            ['decideDelivery', decision, version, event], ['reportDeliveryEvidence', report, version, event])
          reject(request('planDelivery'), { ...plan, targets: [] })
          reject(request('planDelivery'), { ...plan, targets: [targets[0], targets[0]] })
          reject(request('planDelivery'), { ...plan, targets: [{ ...targets[0], scopeIds: [] }] })
          reject(request('decideDelivery'), { ...decision, confirmed: false })
          reject(request('decideDelivery'), { ...decision, gate: { kind: 'environment' } })
          for (const step of [{ action: 'merge' }, { action: 'force_push' }, { action: 'reconcile' },
            { action: 'deploy', tier: 'production', environmentId: id(512) }]) {
            reject(request('actOnDelivery'), { ...action, step })
          }
          const checkReport = request('reportDeliveryEvidence')
          for (const patch of [{ synthetic: false }, { url: 'private' }, { sequence: 0 }, { actor: { ...agent, reservation } },
            { actor: { ...agent, leaseId: undefined } }, { result: 'sent_unknown' }, { ci: undefined }]) {
            reject(checkReport, { ...report, ...patch })
          }
          const copy = { copyId: id(610), branch: 'task/MEM-101-web', ownership: 'dedicated', changes: 'clean',
            phase: 'expired', capacity: 'released', retainUntil: at, cleanupAllowed: true }
          valid(schema('WorkCopy'), copy)
          for (const patch of [{ changes: 'uncommitted' }, { changes: 'unknown' }, { ownership: 'shared' },
            { phase: 'running' }, { phase: 'waiting' }, { capacity: 'held' }, { retainUntil: undefined }]) {
            reject(schema('WorkCopy'), { ...copy, ...patch })
          }
          const git = { diffDigest: digest, actualScopeIds: targets[0].scopeIds, conflict: 'clear', review: 'passed',
            tests: 'passed', dependencyTests: 'passed', commit: '3'.repeat(40), requestId: id(611),
            requestKind: 'mr', mergedBy: human.principalId, mergeCommit: ci.commit }
          for (const patch of [{ review: 'pending' }, { tests: 'failed' }, { conflict: 'manual' }]) {
            reject(schema('GitEvidence'), { ...git, ...patch })
          }
          const rows = targets.map((target, i) => {
            const build = { ...ci, buildId: id(590 + i) }
            const history = [{ ...report, actor: i ? human : agent, expected: target.expected,
              repositoryId: target.repositoryId, operationId: id(600 + i * 2), adapterReceiptId: id(601 + i * 2), ci: build }]
            return { target, history, allowedActions: [], state: 'verified', ci: build,
              git: { ...git, actualScopeIds: target.scopeIds, requestId: id(611 + i) },
              environments: environments.map(({ tier, gate, environmentId }, j) => ({
                tier, gate, environmentId, fingerprintRequired: i === 2 && j === 0,
                ...(i === 2 && j === 0 ? { schemaFingerprint: digest } : {}),
                ...(j ? { approvalReceiptId: id(620 + i * 3 + j) } : {}),
                buildId: build.buildId, deploymentId: id(630 + i * 3 + j), deployedDigest: digest, executedBy: human,
                proofId: id(640 + i * 3 + j), deployment: 'passed', versionCheck: 'passed', verification: 'passed',
              })) }
          })
          const [web, api, db] = rows
          const [sit, uat, production] = db.environments
          const beforeRequest = { ...web, state: 'pending', allowedActions: [{ action: 'open_request' }],
            git: { ...git, requestId: undefined, requestKind: undefined, mergeCommit: undefined, mergedBy: undefined } }
          valid(schema('DeliveryRow'), beforeRequest)
          reject(schema('DeliveryRow'), { ...beforeRequest, git: { ...beforeRequest.git, review: 'pending' } })
          const verified = { ticket: binding, revision: 3, planId, requirementVersionId, evidenceDigest: digest,
            deploymentDigest: digest, development: 'complete', delivery: 'verified', acceptance: 'pending',
            source: 'open', canInvite: true, rows, gaps: [],
            requests: [{ request: action, receipt: { ...receipt, operationId: report.operationId }, actor: agent,
              requestedAt: at, state: 'observed' }],
            decisions: [{ request: decision, reviewerId: human.principalId, decidedAt: at, receipt }] }
          valid(read, verified)
          reject(read, { ...verified, requests: [{ ...verified.requests[0], state: 'sent_unknown' }] })
          const missing = { ...sit, schemaFingerprint: undefined }
          reject(schema('DeploymentEvidence'), missing)
          reject(schema('DeploymentEvidence'), { ...uat, approvalReceiptId: undefined })
          reject(schema('DeploymentEvidence'), { ...production, executedBy: agent })
          const gap = { repositoryId: db.target.repositoryId, workItemId: db.target.expected.current.workItemId,
            environmentId: sit.environmentId, tab: 'ci_cd', reason: 'fingerprint' }
          const incomplete = { ...db, state: 'blocked', environments: [{ ...missing, verification: 'pending' },
            ...[uat, production].map(({ tier, gate, environmentId }) => ({ tier, gate, environmentId,
              fingerprintRequired: false, deployment: 'pending', versionCheck: 'pending', verification: 'pending' }))] }
          const blocked = { ...verified, delivery: 'blocked', canInvite: false, gaps: [gap], rows: [web, api, incomplete] }
          valid(read, blocked)
          reject(read, { ...blocked, canInvite: true })
          reject(read, { ...blocked, acceptance: 'invited' })
          reject(read, { ...verified, rows: blocked.rows })
          reject(read, { ...verified, gaps: [gap] })
          reject(read, { ...verified, rows: [web, { ...api, ci: { ...ci, tests: 'failed' } }, db] })
          const unknown = { ...web, state: 'sent_unknown', unknownOperationId: report.operationId,
            copy: { ...copy, phase: 'waiting', cleanupAllowed: false, changes: 'uncommitted' },
            allowedActions: [{ action: 'reconcile', operationId: report.operationId }] }
          valid(read, { ...blocked, rows: [unknown, api, incomplete] })
          for (const action of ['push_branch', 'cleanup']) {
            reject(read, { ...blocked, rows: [{ ...unknown, allowedActions: [{ action }] }, api, incomplete] })
          }
          const accepted = { ...verified, canInvite: false, acceptance: 'accepted', acceptanceProofId: id(660),
            rows: [{ ...web, copy, allowedActions: [{ action: 'cleanup' }] }, api, db] }
          valid(read, accepted)
          valid(read, { ...accepted, source: 'closed', sourceProofId: id(661) })
          reject(read, { ...accepted, source: 'closed' })
          reject(read, { ...verified, rows: accepted.rows })
        }
        const runVersion = { runId, attemptId, ...version }
        writes.push(
          ['previewRuleChange', { change }, impact, { previewId }],
          ['applyRuleChange', { previewId, confirmed: true }, version, version],
          ['proposeMemory', proposal, { ...version, versionId: proposalVersionId }, { ...version, versionId: proposalVersionId }],
          ['reviewMemory', review, version, version],
          ['exportMarkdown', { target, format: 'markdown' }, { target, markdown }, { versionId }],
          ['supplementRunContext', supplement, version, runVersion],
          ['recordRunHandoff', rebuild, version, runVersion],
        )
      }
      const runEvent = { runId, attemptId: attempt.attemptId, revision: run.revision, state: run.state }
      writes.push(
        ['reportRunEvent', report, { run }, runEvent],
        ['controlRun', control, { run: checking }, { ...runEvent, revision: checking.revision, state: checking.state }],
      )
      writes.push(
        ['createSkillVersion', skillDraft, { skill }, { skillVersionId }],
        ['previewAgentChange', skillReview, { ...agentPreview, expiresAt: catalog.validUntil, affectedNodes: ['work'],
          candidates: [eligible, missing], affectedWorkItemIds: [current.workItemId], lostCapabilities: [] }, agentPreview],
        ['applyAgentChange', { ...agentPreview, confirmed: true }, { ...agentPreview, resourceId: skillVersionId }, agentPreview],
        ['trialAgentBinding', trial, { synthetic: true, eligibility: missing, controlModelCalls: 0 },
          { nodeId: 'work', instanceId: rd2.instanceId }],
        ['claimWorkItem', claim, { decision: reserved }, { context, decision: reserved }],
        ['confirmAgentAcceptance', confirmation, { acceptance },
          { context, attemptId: attempt.attemptId, state: 'accepted' }],
      )
    }
    writes.push(
      ['voteDecision', ballot, { decision: approved }, { ticket: binding, current, decision: votedRef, vote: 'approve' }],
      ['saveWorkflowDraft', { draftRevision: 1, definition }, { draft }, { workflowId, draftRevision }],
      ['validateWorkflowDraft', { draftRevision }, validation, { workflowId, draftRevision, valid: true }],
      ['publishWorkflowVersion', publish, published, { workflowId, draftRevision, workflowVersionId }, 201],
      ['previewWorkflowTransfer', preview, { ...preview, ...ref, expiresAt: '2026-12-27T01:15:00Z', impacts: [impact] },
        { ticket: binding, previewId: ref.previewId, targetVersionId }],
      ['transferTicketWorkflow', { ...preview, ...ref, reason: '改用新版' },
        { previewId: ref.previewId, ticket: transferred, items: [moved] }, { ticket: transferred, previewId: ref.previewId }],
      ['createWorkItem', create, { item }, { ticket: binding, current }, 201],
      ['actOnWorkItem', submit, { item: card }, { ticket: binding, current, action: 'submit', version, runId }],
      ['transitionWorkItem', move, { item: completed }, { ticket: binding, current }],
    )
    const error = (name, status, code) => {
      const check = response(name, status)
      const body = { requestId: id(31), code, message: '操作遭拒' }
      valid(check, body)
      reject(check, { ...body, ticketId })
      reject(check, { ...body, code: 'recorded' })
    }
    // verify.cjs checks each operation references these shared responses.
    error('setNotificationPreferences', 403, 'denied')
    error('setNotificationPreferences', 412, 'stale')
    error('setNotificationPreferences', 428, 'precondition_required')
    error('listInbox', 404, 'hidden')
    error('readDeliveries', 404, 'hidden')
    error('planDelivery', 428, 'precondition_required')
    error('actOnDelivery', 409, 'conflict')
    error('decideDelivery', 403, 'denied')
    error('reportDeliveryEvidence', 412, 'stale')
    error('reportRunEvent', 409, 'lease_lost')
    error('reportRunEvent', 412, 'stale')
    error('controlRun', 428, 'precondition_required')
    error('controlRun', 409, 'conflict')
    error('readRun', 404, 'hidden')
    error('reviewMemory', 412, 'stale')
    error('exportMarkdown', 403, 'denied')
    error('readRunContext', 404, 'hidden')
    error('recordRunHandoff', 409, 'conflict')
    error('claimWorkItem', 409, 'conflict')
    error('confirmAgentAcceptance', 412, 'stale')
    error('applyAgentChange', 428, 'precondition_required')
    error('voteDecision', 403, 'denied')
    error('voteDecision', 409, 'conflict')
    error('voteDecision', 412, 'stale')
    error('readBoard', 403, 'denied')
    error('readWorkItem', 404, 'hidden')
    error('createWorkItem', 409, 'conflict')
    error('transitionWorkItem', 412, 'stale')
    error('saveWorkflowDraft', 428, 'precondition_required')
    const key = compile(doc.components.parameters['Idempotency-Key'].schema)
    valid(key, 'synthetic-key')
    reject(key, '')
    for (const [index, [name, input, output, payload, status = 200]] of writes.entries()) {
      const check = request(name)
      valid(check, input)
      for (const field of Object.keys(input)) reject(check, { ...input, [field]: undefined })
      const base = 200 + 4 * index
      const receipt = { operationId: id(base), receiptId: id(base + 1), eventId: id(base + 2), state: 'recorded' }
      const success = response(name, status)
      const result = { ...output, receipt }
      valid(success, result)
      reject(success, output)
      reject(success, { ...result, receipt: { ...receipt, receiptId: undefined } })
      // 同鍵同內容重播的回應須沿用原收據與事件識別。
      const replay = compile({ allOf: [json(ops.get(name).responses[status]).schema,
        { properties: { receipt: { const: receipt } } }] })
      valid(replay, result)
      reject(replay, { ...result, receipt: { ...receipt, eventId: id(base + 3) } })
      const event = { ...scope, schemaVersion: '1.0', occurredAt: at, kind: ops.get(name)['x-event'],
        operationId: receipt.operationId, receiptId: receipt.receiptId, eventId: receipt.eventId, ...payload }
      valid(schema('SdlcEvent'), event)
      reject(schema('SdlcEvent'), { ...event, [Object.keys(payload)[0]]: undefined })
      reject(schema('SdlcEvent'), { ...event, body: 'private' })
      if (name === 'previewWorkflowTransfer') {
        valid(success, { ...result, impacts: [{ ...impact, targetNodeId: null, reconciliationRequired: true }] })
        reject(success, { ...result, impacts: [{ ...impact, invalidatedResults: [{ resultId: id(90), revision: 0 }] }] })
        reject(request('transferTicketWorkflow'), { ...preview, ...ref, reason: '移轉', mappings: [mapping] })
      }
      if (name === 'validateWorkflowDraft') {
        const diagnostics = [{ code: 'conflict', pointer: '/edges/0', relatedPointers: ['/edges/1'], message: '相同優先序' },
          ...['missing_manual', 'unbounded', 'invalid_join', 'revoked_skill'].map(code =>
            ({ code, nodeId: 'review', pointer: '/nodes/0', message: '合成診斷' }))]
        reject(success, { draftRevision, valid: false, diagnostics: [], receipt })
        reject(success, { ...result, diagnostics })
        reject(success, { draftRevision, valid: false, diagnostics: [{ ...diagnostics[0], pointer: 'bad' }], receipt })
        valid(success, { draftRevision, valid: false, diagnostics, receipt })
        reject(success, { ...result, valid: false, diagnostics })
        reject(success, { ...result, validationId: undefined })
      }
    }
  }
  valid(detail, { ...ticket, currentReport: { ...direct, description: '更新內容' } })
  reject(detail, { ...ticket, currentReport: { ...direct, ticketToken: 'forbidden' } })
  valid(detail, { ...ticket, tasks: [queued] })
  reject(detail, { ...ticket, progress: 'analysis', tasks: [queued] })
  const worker = response('readTask')
  const status = { state: 'running', leaseId: id(7), executionRef: 'run-1', startedAt: at }
  const task = { ...versions, ticketId, taskId, stage: 'triage', target: 'ticket', attempt: 1, status }
  valid(worker, task)
  reject(worker, { ...task, status: { ...status, leaseId: undefined } })
  reject(detail, { ...ticket, tasks: [{ ...running, leaseToken: 'private' }] })
  const analysis = { ...ticket, progress: 'analysis', tasks: [running], waitingFor: 'worker' }
  valid(detail, analysis)
  for (const k of ['startedAt', 'executionConfirmed']) reject(detail, { ...analysis, tasks: [{ ...running, [k]: undefined }] })
  const classification = { kind: 'test', severity: 'S3', priority: 'P2', confidence: 0.8, impact: '部分使用者',
    gaps: [], possibleMisunderstanding: false, needsAnalysis: true, rationale: '合成證據', origin: 'ai_generated' }
  const assessed = { ...ticket, classification, publishedSummary: { text: '待查證', origin: 'ai_confirmed' } }
  valid(detail, assessed)
  reject(detail, { ...assessed, publishedSummary: { text: '缺標示' } })
  reject(detail, { ...assessed, privateDraft: 'hidden' })
  reject(detail, { ...ticket, sourceKind: 'jira' })
  valid(request('supplementTicket'), { body: '補充步驟' })
  reject(request('supplementTicket'), { body: '補充', inputRevision: 'i2' })
  for (const outcome of ['help', 'resolved', 'unresolved']) valid(request('acceptTicket'), { outcome })
  reject(request('acceptTicket'), { outcome: 'expired' })

  // E06. A stop request is not a stop receipt. A delayed result cannot reopen dispatch.
  const blocked = { ...ticket, control: 'awaiting_human', progress: 'manual', controlVersion: 2, allowedActions: [] }
  const stopping = { taskId, state: 'stopping', blocked: true }
  const stopped = { taskId, state: 'stopped', blocked: true, stopReceiptId: id(8), releaseReceiptId: id(9) }
  valid(detail, { ...blocked, tasks: [stopping] })
  valid(detail, { ...blocked, control: 'manual_takeover', tasks: [stopped] })
  for (const task of [running, queued, { ...stopped, stopReceiptId: undefined }, { ...stopped, releaseReceiptId: undefined }]) {
    reject(detail, { ...blocked, tasks: [task] })
  }
  for (const action of ['retry', 'return_ai', 'analyze']) reject(detail, { ...blocked, tasks: [stopping], allowedActions: [action] })
  for (const action of ['takeover', 'analyze', 'cancel', 'reconcile', 'pause', 'return_ai']) valid(request('controlTicket'), { action })
  valid(request('controlTicket'), { action: 'retry', operationId: id(12) })
  reject(request('controlTicket'), { action: 'retry' })
  valid(request('controlTicket'), { action: 'guide', body: '檢查權限' })
  reject(request('controlTicket'), { action: 'guide', body: ' ' })
  const plan = { planId: id(8), planRevision: 'v1', inputRevision: 'i1', policyRevision: '2',
    bases: [{ repositoryId: id(9), revision: 'base' }] }
  const review = { ...plan, summary: '合成方案', evidence: ['artifact'], impact: '資料結構',
    risk: 'R4', actions: ['reject', 'request_changes'] }
  valid(detail, { ...ticket, review })
  reject(detail, { ...ticket, review: { ...review, actions: ['approve'] } })
  for (const action of ['approve', 'reject', 'request_changes']) {
    valid(request('controlTicket'), { ...plan, action, reason: '已核對' })
  }
  valid(request('assistTicket'), { kind: 'draft' })
  reject(request('assistTicket'), { kind: 'draft', publish: true })
  const inspect = { kind: 'inspection', userId: id(4), expiresAt: at }
  valid(request('issueToken'), { ...inspect, scopes: ['inspection:read', 'inspection:reply', 'inspection:confirm'] })
  reject(request('issueToken'), { ...inspect, scopes: ['inspection:write'] })
  const grade = { severity: 'S2', priority: 'P0', reason: '人工分級' }
  valid(request('controlTicket'), { action: 'classify', ...grade })
  const appliedClassification = { ...grade, origin: 'human' }
  valid(detail, { ...ticket, appliedClassification })
  const analysisView = { ticketId, policyRevision: '1', inputRevision: 'i1', sourceRevision: '1', mode: 'observe',
    suggestedClassification: classification, appliedClassification, history: [], deliveredRounds: 0, capabilities: [], gaps: [] }
  const readAnalysis = response('readAnalysis')
  valid(readAnalysis, analysisView)
  {
    const endpoint = { planId: id(80), environmentId: id(81) }
    const deploymentDigest = 'sha256:' + 'a'.repeat(64)
    const evidenceDigest = 'sha256:' + 'b'.repeat(64)
    const target = { repositoryId: id(82), headCommit: '1'.repeat(40), mergedCommit: '2'.repeat(40),
      deployedCommit: '2'.repeat(40), deployedAt: at }
    const row = { ...endpoint, deploymentDigest, evidenceDigest, mode: 'manual', state: 'passed',
      proofId: id(83), targets: [target], createdAt: at, invited: false }
    const detail = { ticketId, inputRevision: 'i1', cases: [], checks: [row], deliveries: [
      { planId: endpoint.planId, repositoryId: target.repositoryId, deployOrder: 1, branch: 'repair/synthetic',
        baseCommit: '3'.repeat(40), headCommit: target.headCommit, state: 'open', mrRef: 'mr-1' }] }
    const read = response('readResolution')
    valid(read, detail)
    reject(read, { ...detail, checks: [{ ...row, state: 'failed' }] })
    reject(read, { ...detail, checks: [{ ...row, targets: [{ ...target, grant: 'private' }] }] })
    const invite = { ...endpoint, evidenceDigest, summary: '合成修復', version: deploymentDigest, steps: ['登入'] }
    valid(read, { ...detail, deliveryRevision: 3 })
    valid(request('verifyDeployment'), { ...endpoint, mode: 'inspect', deliveryRevision: 3 })
    valid(request('inviteAcceptance'), { ...invite, deliveryRevision: 3 })
    reject(request('inviteAcceptance'), { ...invite, deliveryRevision: 0 })
    valid(request('inviteAcceptance'), invite)
    reject(request('inviteAcceptance'), { ...invite, version: 'latest' })
    valid(request('verifyDeployment'), { ...endpoint, mode: 'inspect' })
    reject(request('verifyDeployment'), { ...endpoint, mode: 'manual' })
  }
  const pm = { classification: 'bug', summary: '合成初判', evidenceRefs: [], nextAction: 'handoff', questions: [] }
  valid(readAnalysis, { ...analysisView, pm })
  const proof = { repositoryId: id(5), attemptId: id(6), status: 'failed', reclaimed: true, passedChecks: ['unit'] }
  const step = { stage: 'repair', state: 'failed', taskId: id(7), attemptId: id(6), proofs: [proof] }
  valid(readAnalysis, { ...analysisView, pm, engineeringSteps: [step] })
  reject(readAnalysis, { ...analysisView, pm, engineeringSteps: [{ ...step, snapshot: {} }] })
  reject(readAnalysis, { ...analysisView, pm, engineeringSteps: [{ ...step, proofs: [{ ...proof, patch: 'raw' }] }] })
  for (const risk of ['R0', 'R1', 'R2', 'R3', 'R4']) valid(readAnalysis, { ...analysisView, pm: { ...pm, risk } })
  for (const risk of [null, 0, 'R5']) reject(readAnalysis, { ...analysisView, pm: { ...pm, risk } })
  reject(request('controlTicket'), { action: 'classify', ...grade, origin: 'ai_generated' })
  reject(request('controlTicket'), { action: 'approve', planId: id(7) })
  valid(request('cancelTask'), { reason: '接手' })
  const action = { ...ids, ticketId, ...versions, controlVersion: 2, state: 'stopping', control: 'awaiting_human' }
  valid(response('acceptTicket', 202), action)
  const cancel = response('cancelTask', 202)
  for (const state of ['stopping', 'reconciling']) {
    valid(cancel, { ...action, state, control: 'paused' })
    reject(cancel, { ...action, state, control: 'active' })
  }
  for (const state of ['accepted', 'recorded', 'stopped']) {
    reject(cancel, { ...action, state, control: 'active' })
    reject(cancel, { ...action, state, control: 'paused' })
  }
  valid(response('postMessage', 202), { ...action, state: 'accepted', control: 'active' })

  // E12. Check recovery evidence at the API and event boundaries.
  const operation = response('readOperation')
  const record = { ...ids, actorRef: 'worker', action: 'publish', updatedAt: at, state: 'reconciling' }
  reject(operation, record)
  const envelope = { schemaVersion: '1.0', eventId: id(10), organizationId: id(11), workspaceId: id(12),
    bindingId: id(13), externalId: '17', occurredAt: at }
  const source = { ...envelope, kind: 'comment.created', sourceRevision: 'r2', commentId: 'c1' }
  const imported = { ...envelope, kind: 'ticket.imported', sourceRevision: 'r2' }
  valid(schema('SourceEvent'), imported)
  valid(schema('SourceEvent'), { ...imported, kind: 'ticket.created' })
  for (const patch of [{ eventId: ' ' }, { sourceRevision: undefined }, { dispatch: true }, { ticketId }, { commentId: 'c1' }]) {
    reject(schema('SourceEvent'), { ...imported, ...patch })
  }
  valid(schema('SourceEvent'), source)
  reject(schema('SourceEvent'), { ...source, kind: 'ticket.created' })
  reject(schema('SourceEvent'), { ...source, bindingId: undefined })
  const event = { ...envelope, ...versions, ticketId, operationId: ids.operationId, receiptId: ids.receiptId }
  const workflow = schema('WorkflowEvent')
  valid(workflow, { ...event, kind: 'ticket.accepted' })
  reject(workflow, { ...event, kind: 'ticket.accepted', schemaVersion: '0.9' })
  for (const phase of ['claimed', 'sent_unknown', 'stopping', 'committed_unacked']) {
    const recovery = { phase, retryAllowed: false }
    if (phase === 'committed_unacked') {
      reject(operation, { ...record, recovery })
      recovery.replayReceiptId = ids.receiptId
    }
    const state = phase === 'committed_unacked' ? 'recorded' : 'reconciling'
    valid(operation, { ...record, state, recovery })
    valid(workflow, { ...event, kind: 'operation.recovered', recovery })
    reject(operation, { ...record, state, recovery: { ...recovery, retryAllowed: true } })
    const incompatible = phase === 'committed_unacked' ? ['pending', 'reconciling'] : ['recorded']
    for (const other of [...incompatible, 'accepted', 'failed']) {
      reject(operation, { ...record, state: other, recovery })
    }
  }
  const safe = { phase: 'released', reconciliationId: id(14), retryAllowed: true,
    stopReceiptId: id(8), releaseReceiptId: id(9) }
  reject(operation, { ...record, recovery: safe })
  valid(operation, { ...record, state: 'failed', recovery: safe })
  reject(schema('Recovery'), { ...safe, reconciliationId: undefined })
  const notify = compile(json(doc.webhooks.ticketStatus.post.requestBody).schema)
  const notice = { eventId: id(10), ticketId, displayKey: 'BUG-1', visibleRevision: 'r1', occurredAt: at }
  valid(notify, notice)
  for (const field of ['ticketToken', 'body', 'leaseToken', 'organizationId']) reject(notify, { ...notice, [field]: 'private' })
}
