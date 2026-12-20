import assert from 'node:assert/strict'
import { spawn } from 'node:child_process'
import { randomUUID } from 'node:crypto'
import { once } from 'node:events'
import { createServer } from 'node:net'

const [pg, cwd] = process.argv.slice(2)
assert.match(pg, /^[a-f0-9]{64}$/)
let input = ''
for await (const chunk of process.stdin) input += chunk
const [seed, { workspaceId, memberIds }] = input.trim().split('\n').map(JSON.parse)

// Forward TCP bytes only. No published ports or simulated HTTP responses.
const sockets = new Set()
const proxy = createServer(socket => {
  sockets.add(socket)
  const relay = spawn('docker', ['exec', '-i', pg, 'nc', '-w', '30', '127.0.0.1', '8080'],
    { stdio: ['pipe', 'pipe', 'ignore'] })
  socket.on('error', () => socket.destroy())
  relay.stdin.on('error', () => socket.destroy())
  relay.on('error', () => socket.destroy())
  relay.on('close', () => socket.end())
  socket.on('close', () => {
    sockets.delete(socket)
    relay.kill()
  })
  socket.pipe(relay.stdin)
  relay.stdout.pipe(socket)
})
proxy.listen(0, '127.0.0.1')
await once(proxy, 'listening')
const origin = 'http://127.0.0.1:' + proxy.address().port

async function cli(op, args, token, denied = false) {
  const login = op === 'login'
  const env = { AIREDALE_URL: origin }
  if (token) env.AIREDALE_TOKEN = token
  const child = spawn(process.execPath, ['airedale.mjs', op, ...(login ? ['--credential-fd3'] : [])], {
    cwd, env, timeout: 35000, stdio: ['pipe', 'pipe', 'pipe', 'pipe'],
  })
  const output = ['', '', '']
  child.stdio.slice(1).forEach((stream, i) => {
    stream.setEncoding('utf8').on('data', chunk => { output[i] += chunk })
  })
  child.stdin.end(JSON.stringify(args))
  const [code] = await once(child, 'close')
  const [out, err, credential] = output
  const status = /HTTP (\d{3})/.exec(err)?.[1]
  assert.equal(code, denied ? 1 : 0, op + ' HTTP ' + (status ?? 'unknown'))
  if (denied) {
    assert.ok(status === '403' && !out && !credential, op + ' expected empty denial')
    return
  }
  if (login) {
    assert.ok(/^[a-f0-9]{64}$/.test(credential) && !(out + err).includes(credential))
    return credential
  }
  return JSON.parse(out)
}

async function scenario() {
  const login = ({ login, password }) => cli('login', { body: { login, password }, key: randomUUID() })
  const admin = await login(seed.admin)
  const reporter = await login(seed.members[0])
  // Bootstrap returns organization IDs. Assignment uses workspace membership IDs.
  const lookup = memberId => cli('readMember', { workspaceId, memberId }, admin)
  const owner = await lookup(memberIds[0])
  const { data, etag } = await lookup(memberIds[2])
  const member = { workspaceId, memberId: data.memberId }
  await cli('setMember', { ...member, etag, body: { roles: ['developer'], state: 'active' } }, admin)
  const developer = await login(seed.members[1])

  const created = await cli('createTicket', {
    workspaceId, key: randomUUID(), body: { summary: 'R3 test', description: 'Synthetic report' },
  }, reporter)
  const ticket = { workspaceId, ticketId: created.data.resourceId }
  const read = token => cli('readTicket', ticket, token)
  const act = async (token, body, denied) =>
    cli('actOnTicket', { ...ticket, etag: (await read(token)).etag, body }, token, denied)
  assert.equal((await read(reporter)).data.status, 'open')
  await act(reporter, { action: 'claim' }, true)
  await act(admin, { action: 'claim' })
  assert.equal((await read(admin)).data.assigneeId, owner.data.memberId)
  const note = 'R3 internal note'
  await act(admin, { action: 'handoff', assigneeId: member.memberId, body: note })
  assert.equal((await read(developer)).data.assigneeId, member.memberId)
  const history = await cli('listHandoffs', ticket, developer)
  assert.deepEqual(history.data.items.map(item => item.body), [note])
  await cli('listHandoffs', ticket, reporter, true)
  console.log('PASS R3 create, claim, handoff, reporter denied claim and history (403)')

  await act(developer, { action: 'request_confirmation', body: 'Check resolution' })
  const waiting = await read(reporter)
  assert.equal(waiting.data.status, 'waiting')
  await cli('acceptTicket', { ...ticket, etag: waiting.etag, body: { outcome: 'resolved' } }, reporter)
  assert.equal((await read(reporter)).data.status, 'resolved')
  console.log('PASS R3 confirmation and acceptance (waiting -> resolved)')
}

try {
  console.log('R3 CLI Node ' + process.version)
  await scenario()
} finally {
  proxy.close()
  for (const socket of sockets) socket.destroy()
}
