import test from 'node:test'
import assert from 'node:assert/strict'
import { execFileSync, spawn } from 'node:child_process'
import { createServer } from 'node:http'
import { createHash, randomUUID } from 'node:crypto'
import { mkdtemp, readFile, writeFile, stat, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { once } from 'node:events'

const id = () => randomUUID().replace(/^(.{14})./, (_, prefix) => prefix + '7')
const workspaceId = id(), ticketId = id(), attachmentId = id(), userId = id(), organizationId = id()
const reportToken = randomUUID(), claimToken = randomUUID()
const ticket = { workspaceId, ticketId }
const base = '/api/v1/workspaces/' + workspaceId
const item = base + '/tickets/' + ticketId
const session = randomUUID(), secret = createHash('sha256').update(randomUUID()).digest('hex'), password = randomUUID()
const expiresAt = '2030-01-02T00:00:00Z'
const receipt = { operationId: id(), receiptId: id(), resourceId: ticketId, ticketId,
  sourceRevision: 's1', inputRevision: 'i1', controlVersion: 1, round: 1, state: 'accepted' }
const created = { ...receipt, displayKey: 'TEST-1' }
const action = { ...receipt, control: 'active' }
const etag = '"first"'
const page = { items: [], nextCursor: null }

test('獨立產物只走公開 HTTP，憑證與錯誤本文不進輸出', async t => {
  const queue = []
  const calls = []
  const server = createServer(async (req, res) => {
    const buffers = []
    for await (const b of req) buffers.push(b)
    const bytes = Buffer.concat(buffers)
    calls.push({ method: req.method, path: req.url, headers: req.headers, bytes })
    const [status, data, headers] = queue.shift() ?? [500, {}]
    res.writeHead(status, { 'Content-Type': 'application/json', ...headers })
    res.end(Buffer.isBuffer(data) ? data : JSON.stringify(data))
  })
  server.listen(0, '127.0.0.1')
  await once(server, 'listening')
  t.after(() => server.close())
  const origin = 'http://127.0.0.1:' + server.address().port
  async function cli(op, input, { issue = false, fail = false, url = origin, token = session, option, report = reportToken, claim = claimToken, replay = false } = {}) {
    const child = spawn(process.execPath, ['dist/index.js', op, ...(issue ? ['--credential-fd3'] : option ? [option] : [])], {
      env: { AIREDALE_URL: url, AIREDALE_TOKEN: token, AIREDALE_REPORT_TOKEN: report, AIREDALE_CLAIM_TOKEN: claim },
      stdio: ['pipe', 'pipe', 'pipe', 'pipe'],
    })
    let stdout = '', stderr = '', issued = ''
    child.stdout.on('data', b => stdout += b)
    child.stderr.on('data', b => stderr += b)
    child.stdio[3].on('data', b => issued += b)
    child.stdin.end(typeof input === 'string' ? input : JSON.stringify(input))
    const [code] = await once(child, 'close')
    for (const value of [session, secret, password, reportToken, claimToken]) assert.ok(!(stdout + stderr).includes(value))
    assert.equal(code, fail ? 1 : 0, op + ' ' + stderr)
    assert.equal(issued, issue && !fail && !replay ? secret : '')
    if (fail) { assert.equal(stdout, ''); return stderr }
    return JSON.parse(stdout)
  }
  async function run(op, input, method, path, data, options = {}) {
    const { status = 200, headers, anonymous, ...opts } = options
    queue.push([status, data, headers])
    const before = calls.length
    const result = await cli(op, input, opts)
    assert.equal(calls.length, before + 1)
    const call = calls.at(-1)
    assert.equal(call.path, path)
    assert.equal(call.method, method)
    assert.equal(call.headers.authorization, anonymous ? undefined : 'Bearer ' + (op === 'claimMcp' ? claimToken : op === 'reportMcp' ? reportToken : opts.token ?? session))
    if (op.endsWith('Mcp')) assert.equal(call.headers['idempotency-key'], undefined)
    else if (method !== 'GET') assert.ok(call.headers['idempotency-key'])
    if (input['Idempotency-Key']) assert.equal(call.headers['idempotency-key'], input['Idempotency-Key'])
    assert.equal(call.headers['if-match'], input['If-Match'])
    if (input.body) assert.deepEqual(JSON.parse(call.bytes), input.body)
    return result
  }

  {
    const data = { protocolMajor: 1, loginMethods: ['local'], features: [], minimumClientVersion: '1.0.0' }
    const result = await run('readClientCapabilities', {}, 'GET', '/api/client-capabilities', data, { anonymous: true })
    assert.deepEqual(result.data, data)
    assert.equal(calls.at(-1).bytes.length, 0)
    assert.equal(calls.at(-1).headers.cookie, undefined)
    await run('readClientCapabilities', {}, 'GET', '/api/client-capabilities', {}, { anonymous: true, status: 404, fail: true })
  }

  const credential = { accessToken: secret, expiresAt }
  const login = { body: { login: 'sample', password } }
  const principal = { userId, displayName: 'Sample', kind: 'human', platformAdmin: false }
  const headers = { etag }
  const connectionId = id()
  await run('listSources', { workspaceId, limit: 2 }, 'GET', base + '/sources?limit=2', page, { headers })
  const history = { workspaceId, connectionId, 'If-Match': etag, 'Idempotency-Key': 'import-1',
    body: { from: '2026-01-01T00:00:00Z', until: '2026-01-02T00:00:00Z' } }
  const recorded = { operationId: id(), resourceId: id(), state: 'recorded' }
  await run('importSource', history, 'POST', base + '/sources/' + connectionId + '/imports', recorded)
  await run('readOperation', { workspaceId, operationId: recorded.operationId }, 'GET',
    base + '/operations/' + recorded.operationId, { ...recorded, receiptId: recorded.operationId,
      actorRef: userId, action: 'importSource', updatedAt: expiresAt }, { headers })
  const link = { ...ticket, 'If-Match': etag, body: { action: 'confirm', caseId: id() } }
  await run('changeCaseLink', link, 'POST', item + '/case-links', { ...recorded, resourceId: ticketId }, { status: 202 })
  await cli('changeCaseLink', { ...link, 'If-Match': undefined }, { fail: true })
  const auth = '/api/v1/auth/session'
  await run('loginLocal', login, 'POST', '/api/v1/auth/local',
    { ...credential, userId }, { issue: true, anonymous: true })
  await run('listWorkspaces', { organizationId }, 'GET',
    '/api/v1/organizations/' + organizationId + '/workspaces', page, { headers })
  const read = await run('readSession', {}, 'GET', auth, principal, { headers })
  const switchInput = { 'If-Match': read.etag, 'Idempotency-Key': 'switch-1', body: { workspaceId } }
  await run('switchWorkspace', switchInput, 'POST', auth + '/workspace', { ...credential, userId }, { issue: true })
  await run('readPrincipal', {}, 'GET', '/api/v1/me', { ...principal, workspaceId, organizationId }, { headers, token: secret })
  await run('switchWorkspace', switchInput, 'POST', auth + '/workspace', { message: secret }, { issue: true, status: 401, fail: true })
  await run('readSession', {}, 'GET', auth, principal, { fail: true })
  await run('readSession', {}, 'GET', auth, principal, { headers: { etag: 'W/"weak"' }, fail: true })
  const repositories = base + '/repositories'
  const config = { name: 'sample', mode: 'local', locator: '/synthetic', baseBranch: 'main',
    purpose: 'test', stack: [], dependencies: [], rules: [{ action: 'read', effect: 'allow',
      pathPattern: 'src/**', riskFloor: 0, sources: [], modules: [], keywords: [] }] }
  const repository = { repositoryId: id(), ruleVersion: 1, config }
  const registered = await run('createRepository', { workspaceId, body: config }, 'POST', repositories,
    repository, { status: 201, headers })
  assert.equal(registered.etag, etag)
  const listed = await run('listRepositories', { workspaceId }, 'GET', repositories, [repository], { headers })
  assert.deepEqual(listed.data, [repository])
  const grantId = id()
  await run('revokeConnectionGrant', { workspaceId, grantId, 'If-Match': etag }, 'DELETE',
    base + '/connection-grants/' + grantId, { operationId: id(), resourceId: grantId, state: 'recorded' })
  assert.equal(calls.at(-1).bytes.length, 0)
  const policy = { enabled: true, mode: 'collaborative', maxRounds: 2, questionsPerRound: 3,
    routes: [{ role: 'pm', definitionId: id(), priority: 0, enabled: true }],
    autoScore: 8, maxRisk: 0, maxAttempts: 3, minutes: 30, maxParallel: 1, tokenBudget: 0, costLimit: '0' }
  const policyPath = base + '/analysis-policy'
  const view = await run('readAnalysisPolicy', { workspaceId }, 'GET', policyPath, { policyRevision: '1', policy }, { headers })
  await run('replaceAnalysisPolicy', { workspaceId, 'If-Match': view.etag, body: policy }, 'PUT', policyPath,
    { policyRevision: '2', policy }, { headers })
  await run('readAnalysis', ticket, 'GET', item + '/analysis', { ticketId, inputRevision: 'i1', sourceRevision: '1',
    mode: 'collaborative', capabilities: [], gaps: ['尚無初判，可由人工處理'], deliveredRounds: 0, history: [] }, { headers })
  const body = { userId, kind: 'cli', scopes: ['tickets:read'], expiresAt }
  await run('issueToken', { workspaceId, body }, 'POST', base + '/tokens',
    { metadata: { ...body, tokenId: id(), workspaceId }, accessToken: secret }, { issue: true })
  const issueHelp = JSON.parse(execFileSync(process.execPath, ['dist/index.js', 'help', 'issueToken']))
  const mcpHelp = JSON.parse(execFileSync(process.execPath, ['dist/index.js', 'help', 'reportMcp']))
  const mcpEnabled = mcpHelp.availability.startsWith('local')
  assert.equal(issueHelp.input.properties.body.oneOf[0].properties.scopes.items.enum.includes('mcp'), mcpEnabled)
  for (const kind of ['api', 'cli', 'service']) {
    const grant = { ...body, kind, scopes: ['mcp'] }
    if (mcpEnabled && kind !== 'service') {
      await run('issueToken', { workspaceId, body: grant }, 'POST', base + '/tokens',
        { metadata: { ...grant, tokenId: id(), workspaceId }, accessToken: secret }, { issue: true })
    } else {
      const before = calls.length
      await cli('issueToken', { workspaceId, body: grant }, { issue: true, fail: true })
      assert.equal(calls.length, before)
    }
  }
  await run('startPublicReport', { workspaceId }, 'POST', base + '/public/sessions',
    credential, { issue: true, anonymous: true })
  const report = { workspaceId, body: { summary: 'sample', description: 'synthetic' } }
  await run('createPublicTicket', report, 'POST', base + '/public/tickets',
    { ...created, ticketToken: secret, expiresAt }, { status: 202, issue: true, token: secret })
  await run('createPublicTicket', report, 'POST', base + '/public/tickets', created,
    { status: 202, issue: true, replay: true })
  await run('createTicket', report, 'POST', base + '/tickets', created, { status: 202 })
  const external = { connectionId: id(), externalId: 'A-1', sourceRevision: 'r1' }
  await run('createTicket', { workspaceId, body: external }, 'POST', base + '/tickets',
    { message: secret }, { status: 403, fail: true })
  await run('listTickets', { workspaceId, unread: true, keyword: 'a&b' },
    'GET', base + '/tickets?unread=true&keyword=a%26b', { items: [] }, { headers })
  const detail = { ticketId, displayKey: 'TEST-1', sourceRevision: 's1', inputRevision: 'i1',
    controlVersion: 1, round: 1, summary: report.body.summary, original: report.body,
    sourceKind: 'builtin', sourceState: 'open', progress: 'received', control: 'active', updatedAt: expiresAt,
    allowedActions: ['help'], waitingFor: 'team', nextStep: '等待處理', tasks: [], timeline: [] }
  const current = await run('readTicket', ticket, 'GET', item, detail, { headers })
  assert.equal(current.etag, etag)
  await run('readTicket', ticket, 'GET', item, { ...detail, ticketId: id() }, { headers, fail: true })
  const write = { ...ticket, 'If-Match': etag, 'Idempotency-Key': 'fixed' }
  await run('controlTicket', { ...write, body: { action: 'takeover' } }, 'POST', item + '/actions',
    { ...action, control: 'manual_takeover' }, { status: 202 })
  await run('controlTicket', { ...write, body: { action: 'takeover' } }, 'POST', item + '/actions',
    { message: secret }, { status: 412, fail: true })
  await run('acceptTicket', { ...write, body: { outcome: 'help' } }, 'POST',
    item + '/acceptance', { ...action, control: 'awaiting_human' }, { status: 202 })
  await run('listDrafts', ticket, 'GET', item + '/drafts', { message: secret }, { fail: true, status: 403 })

  const pairing = { workspaceId, id: id(), 'If-Match': etag, body: { instanceName: 'test', concurrency: 1 } }
  const instanceRef = id()
  await run('issueAgentPairing', pairing, 'POST', base + '/agents/' + pairing.id + '/pairings',
    { resourceId: instanceRef, code: secret }, { issue: true })
  await run('exchangeAgentPairing', { body: { code: password, instanceRef } }, 'POST',
    '/api/v1/agent-pairings/exchange', { credential: secret }, { issue: true, anonymous: true })
  const rpc = { jsonrpc: '2.0', id: 1 }
  const claim = { body: { ...rpc, method: 'tools/call', params: { name: 'task_list', arguments: { cursor: '' } } } }
  const submit = { body: { ...rpc, method: 'tools/call', params: { name: 'create_ticket',
    arguments: { workspaceId, idempotencyKey: 'sample', report: report.body } } } }
  const claims = '/api/v1/agents/claims'
  const init = { protocolVersion: '2025-06-18', capabilities: { tools: {} } }
  const info = { name: 'Airedale', version: '1.0.0' }
  await run('reportMcp', { body: { ...rpc, method: 'initialize', params: { ...init, clientInfo: info } } },
    'POST', '/mcp', { ...rpc, result: { ...init, serverInfo: info } })
  await run('reportMcp', { body: { jsonrpc: '2.0', method: 'notifications/initialized' } },
    'POST', '/mcp', Buffer.alloc(0), { status: 202 })
  await run('reportMcp', { body: { ...rpc, method: 'tools/list' } },
    'POST', '/mcp', { ...rpc, result: { tools: [] } })
  const tools = [{ name: 'create_ticket', inputSchema: { type: 'object' } }]
  const discovery = await run('reportMcp', { body: { ...rpc, method: 'tools/list' } },
    'POST', '/mcp', { ...rpc, result: { tools } })
  assert.deepEqual(discovery.data.result.tools, tools)
  await run('reportMcp', submit, 'POST', '/mcp', { message: password }, { fail: true, status: 403 })
  await run('claimMcp', claim, 'POST', claims, { message: password }, { fail: true, status: 403 })
  const attemptId = id()
  const beat = { body: { ...rpc, method: 'tools/call', params: { name: 'task_heartbeat',
    arguments: { attemptId, leaseToken: 1 } } } }
  await run('claimMcp', beat, 'POST', claims, { ...rpc,
    result: { content: [], structuredContent: { decision: 'stop', expiresAt } } })
  await run('claimMcp', beat, 'POST', claims, { ...rpc,
    result: { content: [], structuredContent: { decision: 'continue', expiresAt } }, id: 2 }, { fail: true })
  await run('claimMcp', claim, 'POST', claims, { ...rpc,
    result: { content: [], structuredContent: { taskIds: [], cursor: '' } } })
  await run('reportMcp', submit, 'POST', '/mcp', { ...rpc,
    result: { content: [{ type: 'text', text: JSON.stringify(created) }], isError: false } })
  await run('reportMcp', submit, 'POST', '/mcp', { ...rpc, error: { code: -1, message: password } }, { fail: true })
  for (const [option, path, variable] of [['report', '/mcp', 'AIREDALE_REPORT_TOKEN'], ['claim', claims, 'AIREDALE_CLAIM_TOKEN']]) {
    const config = await cli('mcp-config', {}, { option })
    assert.deepEqual(config.mcpServers, { ['airedale-' + option]: { type: 'http', url: origin + path,
      headers: { Authorization: 'Bearer ${env:' + variable + '}' } } })
  }
  const count = calls.length
  await cli('reportMcp', '{"body":{"jsonrpc":"2.0","id":2,"\\u0069d":1,"method":"tools/list"}}', { fail: true })
  await cli('reportMcp', claim, { fail: true })
  await cli('claimMcp', claim, { fail: true, claim: reportToken })
  await cli('claimMcp', claim, { fail: true, claim: session })
  await cli('reportMcp', submit, { fail: true, report: claimToken })
  await cli('claimMcp', submit, { fail: true })
  await cli('reportMcp', submit, { fail: true, report: '' })
  await cli('claimMcp', claim, { fail: true, claim: '' })
  await cli('createTicket', { workspaceId, body: { ...report.body, ...external } }, { fail: true })
  await cli('switchWorkspace', { ...switchInput, 'If-Match': '*' }, { issue: true, fail: true })
  await cli('switchWorkspace', { ...switchInput, body: { workspaceId: randomUUID() } }, { issue: true, fail: true })
  await cli('loginLocal', login, { fail: true })
  await cli('listOrganizations', {}, { fail: true, url: 'http://example.invalid' })
  await cli('listTickets', { workspaceId, keyword: session }, { fail: true })
  await cli('listTickets', { workspaceId, accessToken: secret }, { fail: true })
  for (const op of ['login', 'listProjects', 'actOnTicket', 'readChanges', 'backup', 'rescue', 'deploy'])
    await cli(op, {}, { fail: true })
  assert.equal(count, calls.length)

  const dir = await mkdtemp(join(tmpdir(), 'airedale-cli-'))
  t.after(() => rm(dir, { recursive: true }))
  const file = join(dir, 'sample.bin')
  const bytes = Buffer.from([0, 255, 7])
  await writeFile(file, bytes)
  const digest = createHash('sha256').update(bytes).digest('hex')
  const state = { attachmentId, expiresAt }
  queue.push([200, { ...state, uploadToken: secret }, { etag }],
    [200, { ...state, state: 'pending' }, { etag: '"next"' }],
    [200, { ...state, state: 'available' }])
  const mediaType = 'application/octet-stream'
  await cli('upload', { workspaceId, file, mediaType })
  const [start, put, finish] = calls.slice(-3)
  assert.deepEqual(JSON.parse(start.bytes), { name: 'sample.bin', mediaType, size: 3, digest })
  assert.equal(put.path, base + '/attachments/' + attachmentId + '/content')
  assert.equal(put.headers['upload-token'], secret)
  assert.deepEqual(put.bytes, bytes)
  assert.equal(put.headers['if-match'], etag)
  assert.equal(finish.headers['if-match'], '"next"')
  assert.deepEqual(JSON.parse(finish.bytes), { digest })
  await run('postMessage', { ...write, body: { body: 'sample', visibility: 'public', attachmentIds: [attachmentId] } },
    'POST', item + '/messages', action, { status: 202 })
  const download = { ...ticket, attachmentId, file: file + '.out' }
  const path = item + '/attachments/' + attachmentId
  await run('downloadAttachment', download, 'GET', path, bytes, { headers: { 'Content-Type': mediaType, etag } })
  assert.deepEqual(await readFile(download.file), bytes)
  assert.equal((await stat(download.file)).mode & 0o777, 0o600)
  await run('downloadAttachment', download, 'GET', path, { message: secret }, { status: 404, fail: true })
  await run('readSession', {}, 'GET', auth, {}, {
    status: 307, headers: { location: origin + '/leak' }, fail: true,
  })
})
