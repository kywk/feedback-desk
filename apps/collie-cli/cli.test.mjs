import r6 from '../../contracts/agents/r6-admin.examples.json' with { type: 'json' }
import r7 from '../../contracts/agents/r7.examples.json' with { type: 'json' }
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { spawn } from 'node:child_process'
import { createServer } from 'node:http'
import { once } from 'node:events'
import { randomUUID } from 'node:crypto'

// 管理 API 要求 UUIDv7 格式，測試固定合成時間部分。
const fixtureId = () => '01900000-0000-7' + randomUUID().slice(15)

const workspaceId = fixtureId(), ticketId = fixtureId(), connectionId = fixtureId()
const token = fixtureId(), password = fixtureId()
const key = { 'Idempotency-Key': fixtureId() }
const version = { 'If-Match': '"v1"' }
const base = '/api/v1/workspaces/' + workspaceId
const ticket = { workspaceId, ticketId }
const receipt = { resourceId: ticketId, operationId: fixtureId(), state: 'accepted' }

const pairingCode = fixtureId(), credential = 'ab'.repeat(32)

async function loopback(t) {
  const requests = []
  let reply
  const server = createServer(async (req, res) => {
    let raw = ''
    for await (const chunk of req) raw += chunk
    requests.push({ method: req.method, url: req.url, headers: req.headers, body: raw && JSON.parse(raw) })
    res.writeHead(reply.status ?? 500, { 'Content-Type': 'application/json', ...reply.headers })
    res.end(JSON.stringify(reply.data))
  })
  server.listen(0, '127.0.0.1')
  await once(server, 'listening')
  t.after(() => server.close())
  const origin = 'http://127.0.0.1:' + server.address().port

  async function run(command, input, status, data, headers, ok = [200, 201, 202].includes(status), pipe = true) {
    const before = requests.length
    reply = { status, data, headers }
    const child = spawn(process.execPath, ['dist/index.js', command], {
      env: { COLLIE_URL: origin, COLLIE_TOKEN: token }, stdio: ['pipe', 'pipe', 'pipe', pipe ? 'pipe' : 'ignore'],
    })
    const output = ['', '', '']
    child.stdio.slice(1).forEach((stream, i) => stream?.setEncoding('utf8').on('data', s => output[i] += s))
    child.stdin.end(JSON.stringify(input))
    const [code] = await once(child, 'close')
    const [out, err, secret] = output
    assert.equal(code, ok ? 0 : 1, err)
    assert.equal(requests.length, before + Number(Boolean(status)))
    const expected = { loginLocal: token, issueAgentPairing: data?.code, exchangeAgentPairing: credential }
    assert.ok(secret === (ok ? expected[command] ?? '' : ''))
    for (const value of [token, password, pairingCode, credential]) assert.ok(!(out + err).includes(value))
    if (!ok) assert.equal(out, '')
    if (!status) return
    const request = requests.at(-1)
    assert.equal(request.headers.authorization, ['loginLocal', 'exchangeAgentPairing'].includes(command) ? undefined : 'Bearer ' + token)
    assert.equal(request.headers['idempotency-key'], input['Idempotency-Key'])
    assert.equal(request.headers['if-match'], input['If-Match'])
    assert.deepEqual(request.body, input.body ?? '')
    return { ...request, result: ok && JSON.parse(out) }
  }

  return run
}

test('T09、T10 公開 API 與拒絕路徑', async t => {
  const run = await loopback(t)
  const login = await run('loginLocal', { ...key, body: { login: 'tester', password } }, 200,
    { userId: fixtureId(), accessToken: token, expiresAt: '2030-01-01T00:00:00Z' })
  assert.equal(login.url, '/api/v1/auth/local')
  const page = { items: [], nextCursor: null }
  const organizationId = fixtureId()
  assert.equal((await run('listWorkspaces', { organizationId }, 200, page)).url,
    '/api/v1/organizations/' + organizationId + '/workspaces')
  assert.equal((await run('listSources', { workspaceId }, 200, page)).url, base + '/sources')
  const native = { deployment: 'jira_cloud', ingress: 'direct', verifySecretRef: fixtureId() }
  const settings = { native, mode: 'webhook', trigger: { kind: 'manual' }, permissions: { level: 'read' }, filters: {}, enabled: true }
  const source = { ...settings, connectionRef: fixtureId(), projectRef: 'fixture' }
  const binding = { ...source, connectionId, grantId: fixtureId(), kind: 'jira', health: 'ready', capabilities: { level: 'comment' },
    webhookUrl: 'https://fixture.invalid/hook' }
  const createdSource = await run('createSource', { workspaceId, ...key, body: source }, 200, binding)
  assert.equal(createdSource.result.data.webhookUrl, undefined)
  await run('createSource', { workspaceId, ...key, body: { ...source, mode: 'api' } })
  await run('listConnectionGrants', { workspaceId }, 200, page)
  const rotated = { ...native, ingress: 'receiver', verifySecretRef: fixtureId() }
  const updated = await run('updateSource', { workspaceId, connectionId, ...version,
    body: { ...settings, native: rotated, enabled: false } }, 200, { ...binding, native: rotated, enabled: false })
  assert.equal(updated.method, 'PUT')
  assert.equal(updated.url, base + '/sources/' + connectionId)
  const deleted = await run('deleteSource', { workspaceId, connectionId, ...version }, 200,
    { ...receipt, resourceId: connectionId, state: 'recorded' })
  assert.equal(deleted.method, 'DELETE')
  assert.equal(deleted.url, base + '/sources/' + connectionId)

  const builtin = { workspaceId, ...key, body: { summary: '合成', description: '測試' } }
  const external = { workspaceId, 'Idempotency-Key': fixtureId(), body: { connectionId, externalId: 'X', sourceRevision: '1' } }
  for (const input of [builtin, builtin, external]) {
    const created = await run('createTicket', input, 202, receipt)
    assert.equal(created.method, 'POST')
    assert.equal(created.url, base + '/tickets')
    assert.deepEqual(created.result, { status: 202, data: receipt })
  }
  const list = await run('listTickets', { workspaceId, sourceKind: 'builtin', cursor: 'x&y' }, 200, page)
  assert.equal(list.url, base + '/tickets?cursor=x%26y&sourceKind=builtin')
  const read = await run('readTicket', ticket, 200, { ...builtin.body, ticketId, displayKey: 'T',
    sourceState: 'new', progress: 'open', version: '1', control: 'active', reporterRef: 'tester' }, { ETag: '"v1"' })
  assert.equal(read.result.etag, version['If-Match'])
  const message = { ...ticket, ...key, ...version, body: { visibility: 'public', body: '補件' } }
  assert.equal((await run('postMessage', message, 202, receipt)).url, base + '/tickets/' + ticketId + '/messages')
  await run('postMessage', message, 412, { message: password })
  await run('createTicket', external, 403, { message: token })
  await run('createTicket', external, 409, {})
  await run('readTicket', ticket, 307, {}, { Location: '/redirect' })
  await run('readTicket', ticket, 200, { accessToken: token }, {}, false)
  await run('createTicket', { ...builtin, body: { ...builtin.body, ...external.body } })
  await run('postMessage', { ...message, 'If-Match': '*' })
  await run('listSources', { workspaceId: '../' })
  await run('unknown', {})

  const path = base + '/tickets/' + ticketId
  const write = { ...ticket, ...key, ...version }
  for (const body of [{ action: 'assign', userId: fixtureId() }, { action: 'takeover' },
    { action: 'return_ai' }, { action: 'reconcile', reason: '核對' },
    { action: 'approve', planId: fixtureId(), planRevision: '1', policyRevision: '2', reason: '核准' }]) {
    assert.equal((await run('controlTicket', { ...write, 'Idempotency-Key': fixtureId(), body }, 202, receipt)).url, path + '/actions')
  }
  await run('controlTicket', { ...write, body: { action: 'assign' } })
  await run('controlTicket', { ...write, body: { action: 'reject', reason: '缺版本' } })
  await run('controlTicket', { ...write, body: { action: 'cancel', reason: '停止' } }, 412, { message: token })
  const accept = { ...write, body: { outcome: 'help' } }
  assert.equal((await run('acceptTicket', accept, 202, receipt)).url, path + '/acceptance')
  await run('acceptTicket', accept, 403, { message: password })
  const taskId = fixtureId()
  const task = { workspaceId, taskId }
  const taskRead = await run('readTask', task, 200, { taskId, role: 'rd', state: 'running' }, { ETag: '"t2"' })
  const stop = { ...task, ...key, 'If-Match': taskRead.result.etag, body: { reason: '接手' } }
  assert.equal((await run('cancelTask', stop, 202, { ...receipt, resourceId: taskId })).url, base + '/tasks/' + taskId + '/cancel')
  await run('cancelTask', { ...stop, 'If-Match': 'W/"t2"' })
  const operationId = receipt.operationId
  const record = { ...receipt, actorRef: 'tester', action: 'assign', updatedAt: '2030-01-01T00:00:00Z' }
  assert.equal((await run('readOperation', { workspaceId, operationId }, 200, record, { ETag: '"r1"' })).url, base + '/operations/' + operationId)
  await run('readOperation', { workspaceId, operationId }, 404, { message: token })
  assert.equal((await run('listTicketReceipts', { ...ticket, operationId }, 200, { ...page, items: [record] })).url,
    path + '/receipts?operationId=' + operationId)
  assert.equal((await run('listTicketEvents', ticket, 200, page)).url, path + '/events')
  assert.equal((await run('listTicketJobs', { ...ticket, state: 'leased', eventId: 'a&b' }, 200, page)).url,
    path + '/jobs?state=leased&eventId=a%26b')
})

test('R6 登記、私有配對管線與撤權', async t => {
  const run = await loopback(t)
  const id = fixtureId(), instanceId = fixtureId()
  const provider = { workspaceId, ...key, body: r6.ProviderInput[0] }
  const body = r6.DefinitionInput[0]
  const definition = { id, ...body }
  const instance = { id: instanceId, definitionId: id, ...r6.Pairing[0], state: 'paired', version: 1, lastSeenAt: null }
  const created = await run('registerAgentProvider', provider, 200, { resourceId: body.providerId })
  assert.equal(created.url, base + '/agent-providers')
  await run('registerAgentProvider', { ...provider, body: r6.ProviderInput[1] })
  const define = { workspaceId, ...key, body }
  assert.equal((await run('defineAgent', define, 200, { resourceId: id })).url, base + '/agents')
  await run('defineAgent', { ...define, body: { ...body, credential } })
  await run('defineAgent', { ...define, body: r6.DefinitionInput[1] })
  const registry = { providers: [], definitions: [definition], instances: [instance] }
  assert.equal((await run('listAgentRegistry', { workspaceId }, 200, registry)).url, base + '/agents')
  const headers = { ETag: '"v1"' }
  const agent = { workspaceId, id }
  const read = await run('readAgentDefinition', agent, 200, definition, headers)
  assert.equal(read.url, base + '/agents/' + id)
  const issue = { ...agent, ...key, 'If-Match': read.result.etag, body: r6.Pairing[0] }
  const resource = { resourceId: instanceId }
  const issued = await run('issueAgentPairing', issue, 200, { ...resource, code: pairingCode })
  assert.equal(issued.url, read.url + '/pairings')
  assert.deepEqual(issued.result.data, resource)
  await run('issueAgentPairing', issue, 200, resource)
  await run('issueAgentPairing', issue, 403, { message: pairingCode })
  await run('issueAgentPairing', issue, undefined, undefined, {}, false, false)
  const exchange = { body: { instanceRef: instanceId, code: pairingCode } }
  const paired = await run('exchangeAgentPairing', exchange, 200, { credential })
  assert.equal(paired.url, '/api/v1/agent-pairings/exchange')
  assert.deepEqual(paired.result.data, {})
  await run('exchangeAgentPairing', exchange, 401, { message: credential })
  const target = { workspaceId, id: instanceId }
  const current = await run('readAgentInstance', target, 200, instance, headers)
  assert.equal(current.url, base + '/agent-instances/' + instanceId)
  const revoke = { ...target, 'If-Match': current.result.etag }
  const revoked = await run('revokeAgentInstance', revoke, 200, resource)
  assert.equal(revoked.method, 'DELETE')
  assert.equal(revoked.url, current.url)
  await run('revokeAgentInstance', { ...target, 'If-Match': '*' })
})

test('R7 政策、程式庫、分析與既有工單動作', async t => {
  const run = await loopback(t)
  const { Policy: policy, RepositoryInput: config, Analysis, Review } = r7.valid
  const headers = { ETag: '"v1"' }
  const view = { policyRevision: '1', policy }
  const read = await run('readAnalysisPolicy', { workspaceId }, 200, view, headers)
  assert.equal(read.url, base + '/analysis-policy')
  const update = { workspaceId, 'If-Match': read.result.etag, body: policy }
  assert.equal((await run('replaceAnalysisPolicy', update, 200, view, headers)).method, 'PUT')
  await run('replaceAnalysisPolicy', update, 403, { message: token })
  await run('replaceAnalysisPolicy', { ...update, body: { ...policy, credential } })
  const repositoryId = fixtureId()
  const repo = { repositoryId, ruleVersion: 1, config }
  const create = { workspaceId, ...key, body: config }
  const created = await run('createRepository', create, 201, repo, headers)
  assert.equal(created.url, base + '/repositories')
  assert.equal(created.method, 'POST')
  await run('createRepository', { ...create, body: { ...config, locator: 'https://user:pass@fixture.invalid/repo' } })
  assert.deepEqual((await run('listRepositories', { workspaceId }, 200, [repo])).result.data, [repo])
  const target = { workspaceId, repositoryId }
  const current = await run('readRepository', target, 200, repo, headers)
  assert.equal(current.url, created.url + '/' + repositoryId)
  const replace = { ...target, 'If-Match': current.result.etag, body: config }
  assert.equal((await run('replaceRepository', replace, 200, repo, headers)).method, 'PUT')
  await run('replaceRepository', replace, 412, { message: token })
  const analysis = await run('readAnalysis', ticket, 200, { ...Analysis, ticketId })
  assert.equal(analysis.url, base + '/tickets/' + ticketId + '/analysis')
  await run('readAnalysis', ticket, 404, { message: password })
  await run('readAnalysis', ticket, 403, { message: token })
  for (const body of [{ action: 'analyze' }, Review, { ...Review, action: 'reject' }]) {
    await run('controlTicket', { ...ticket, ...key, ...version, body }, 202, receipt)
  }
})

test('R9 原單投影、案例、部署驗證與邀驗', async t => {
  const { readFileSync } = await import('node:fs')
  const { parse } = await import('yaml')
  const { valid, invalid } = parse(readFileSync('../../contracts/agents/r9.examples.yaml', 'utf8'))
  const run = await loopback(t)
  const view = valid.Resolution[0]
  const target = { workspaceId, ticketId: view.ticketId }
  const path = base + '/tickets/' + view.ticketId
  const headers = { ETag: '"snapshot"' }
  const read = await run('readResolution', target, 200, view, headers)
  assert.equal(read.method, 'GET')
  assert.equal(read.url, path + '/resolution')
  assert.deepEqual(read.result, { status: 200, etag: headers.ETag, data: view })
  await run('readResolution', target, 200, view, {}, false)
  await run('readResolution', target, 200, invalid.Resolution[0], headers, false)
  await run('readResolution', target, 200, { ...view, ticketId }, headers, false)

  const write = { ...target, 'If-Match': read.result.etag }
  const accepted = { ...receipt, resourceId: view.ticketId }
  for (const [command, suffix, schema] of [
    ['changeCaseLink', 'case-links', 'Link'],
    ['verifyDeployment', 'verifications', 'Verify'],
    ['inviteAcceptance', 'invitations', 'Invitation'],
  ]) {
    for (const body of valid[schema]) {
      const response = await run(command, { ...write, 'Idempotency-Key': fixtureId(), body }, 202, accepted)
      assert.equal(response.method, 'POST')
      assert.equal(response.url, path + '/' + suffix)
      assert.deepEqual(response.result, { status: 202, data: accepted })
    }
    for (const body of invalid[schema]) await run(command, { ...write, ...key, body })
    const body = valid[schema][0]
    await run(command, { ...write, body })
    await run(command, { ...target, ...key, body })
  }
  const invite = { ...write, ...key, body: valid.Invitation[0] }
  await run('inviteAcceptance', invite, 412, { message: token })
  await run('inviteAcceptance', invite, 202, receipt, {}, false)
})
