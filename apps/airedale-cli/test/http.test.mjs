import test from 'node:test'
import assert from 'node:assert/strict'
import { spawn } from 'node:child_process'
import { createServer } from 'node:http'
import { createHash, randomUUID } from 'node:crypto'
import { mkdtemp, readFile, writeFile, stat } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { once } from 'node:events'

const workspaceId = randomUUID(), ticketId = randomUUID(), attachmentId = randomUUID()
const ticket = { workspaceId, ticketId }
const base = '/api/v1/workspaces/' + workspaceId
const item = base + '/tickets/' + ticketId
const session = randomUUID(), secret = randomUUID(), password = randomUUID()
const expiresAt = '2030-01-02T00:00:00Z'
const receipt = { operationId: randomUUID(), resourceId: ticketId, state: 'recorded' }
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
  async function cli(op, input, { issue = false, fail = false, url = origin, token = session } = {}) {
    const child = spawn(process.execPath, ['dist/index.js', op, ...(issue ? ['--credential-fd3'] : [])], {
      env: { AIREDALE_URL: url, AIREDALE_TOKEN: token, AIREDALE_MCP_TOKEN: secret },
      stdio: ['pipe', 'pipe', 'pipe', 'pipe'],
    })
    let stdout = '', stderr = '', issued = ''
    child.stdout.on('data', b => stdout += b)
    child.stderr.on('data', b => stderr += b)
    child.stdio[3].on('data', b => issued += b)
    child.stdin.end(JSON.stringify(input))
    const [code] = await once(child, 'close')
    for (const value of [session, secret, password]) assert.ok(!(stdout + stderr).includes(value))
    assert.equal(code, fail ? 1 : 0, op + ' ' + stderr)
    assert.equal(issued, issue && !fail ? secret : '')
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
    assert.equal(call.headers.authorization, anonymous ? undefined : 'Bearer ' + (opts.token ?? session))
    if (method !== 'GET') assert.ok(call.headers['idempotency-key'])
    if (input.key) assert.equal(call.headers['idempotency-key'], input.key)
    assert.equal(call.headers['if-match'], input.etag)
    if (input.body) assert.deepEqual(JSON.parse(call.bytes), input.body)
    return result
  }

  const credential = { accessToken: secret, expiresAt }
  await run('login', { body: { login: 'sample', password } }, 'POST', '/api/v1/auth/local',
    credential, { issue: true, anonymous: true })
  await run('listProjects', {}, 'GET', '/api/v1/workspaces', page)
  const tokenId = randomUUID()
  await run('issueToken', { workspaceId, body: { kind: 'cli', scopes: ['tickets:read'], expiresAt } },
    'POST', base + '/tokens', { tokenId, ...credential }, { issue: true })
  await run('revokeToken', { workspaceId, tokenId, etag }, 'DELETE', base + '/tokens/' + tokenId, receipt)
  const project = { name: 'Sample', slug: 'sample', keyPrefix: 'TEST', publicReporting: true, state: 'active' }
  const organizationId = randomUUID()
  await run('createProject', { organizationId, body: project }, 'POST',
    '/api/v1/organizations/' + organizationId + '/workspaces', { ...project, organizationId, workspaceId })
  await run('startPublicReport', { workspaceId }, 'POST', base + '/public/sessions',
    credential, { issue: true, anonymous: true })
  const report = { workspaceId, body: { summary: 'sample', description: 'synthetic' } }
  await run('createPublicTicket', report, 'POST', base + '/public/tickets',
    { ticketId, displayKey: 'TEST-1', ticketToken: secret, expiresAt }, { issue: true, token: secret })
  await run('createTicket', report, 'POST', base + '/tickets', receipt, { status: 202 })
  await run('listTickets', { workspaceId, unread: true, keyword: 'a&b' },
    'GET', base + '/tickets?unread=true&keyword=a%26b', page)
  const read = await run('readTicket', ticket, 'GET', item, {
    ticketId, displayKey: 'TEST-1', ...report.body, sourceState: 'open', progress: 'open',
    version: '1', reporterRef: 'sample', control: 'active',
  }, { headers: { etag } })
  assert.equal(read.etag, etag)
  const action = { ...ticket, etag, key: 'fixed', body: { action: 'handoff', assigneeId: randomUUID(), body: 'sample' } }
  await run('actOnTicket', action, 'POST', item + '/actions', receipt)
  for (const action of ['claim', 'takeover', 'release', 'request_confirmation', 'close', 'reopen']) {
    const body = action === 'request_confirmation' ? { action, body: 'sample' } : { action }
    await run('actOnTicket', { ...ticket, etag, body }, 'POST', item + '/actions', receipt)
  }
  const commentId = randomUUID()
  await run('editMessage', { ...ticket, etag, commentId, body: { body: 'sample' } },
    'PATCH', item + '/messages/' + commentId, receipt)
  await run('withdrawMessage', { ...ticket, etag, commentId }, 'DELETE', item + '/messages/' + commentId, receipt)
  await run('markRead', { ...ticket, etag, body: { through: expiresAt } }, 'PUT', item + '/read-position', receipt)
  await run('actOnTicket', action, 'POST', item + '/actions', { message: secret }, { status: 412, fail: true })
  await run('acceptTicket', { ...ticket, etag, body: { outcome: 'help' } }, 'POST',
    item + '/acceptance', receipt, { status: 202 })
  await run('inspectTickets', { workspaceId }, 'GET', base + '/inspection/tickets', page)
  const inspect = { ...ticket, etag, body: { action: 'reply', body: 'sample' } }
  await run('inspectTicketAction', inspect, 'POST', base + '/inspection/tickets/' + ticketId + '/actions', receipt)
  await run('listDrafts', ticket, 'GET', item + '/drafts', { message: secret }, { fail: true, status: 403 })

  const dir = await mkdtemp(join(tmpdir(), 'airedale-cli-'))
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
  await run('postMessage', { ...ticket, etag, body: { body: 'sample', visibility: 'public', attachmentIds: [attachmentId] } },
    'POST', item + '/messages', receipt, { status: 202 })
  const download = { ...ticket, attachmentId, file: file + '.out' }
  const path = item + '/attachments/' + attachmentId
  await run('downloadAttachment', download, 'GET', path, bytes, { headers: { 'Content-Type': mediaType } })
  assert.deepEqual(await readFile(download.file), bytes)
  assert.equal((await stat(download.file)).mode & 0o777, 0o600)
  await run('downloadAttachment', download, 'GET', path, { message: secret }, { status: 404, fail: true })
  await run('listProjects', {}, 'GET', '/api/v1/workspaces', {}, {
    status: 307, headers: { location: origin + '/leak' }, fail: true,
  })
  const count = calls.length
  assert.equal((await cli('mcp-config', {})).mcpServers.airedale.url, origin + '/mcp')
  await cli('listProjects', {}, { fail: true, url: 'http://example.invalid' })
  await cli('login', { body: { login: 'sample', password } }, { fail: true })
  await cli('inspectTicketAction', action, { fail: true })
  await cli('actOnTicket', { ...action, etag: '*' }, { fail: true })
  await cli('listTickets', { workspaceId, keyword: session }, { fail: true })
  await cli('listTickets', { workspaceId, accessToken: secret }, { fail: true })
  for (const op of ['readChanges', 'backup', 'rescue', 'deploy']) await cli(op, {}, { fail: true })
  assert.equal(count, calls.length)
})
