// S1-01 的基準為 d7feba9。sdlc.tsv 按 inventory.cjs 的 target 去重，
// callers 與 E 案例取自 U 契約。wave 為 S 系列責任波次，tests 為待驗案例。
const assert = require('node:assert/strict')
const fs = require('node:fs')
const read = file => fs.readFileSync(__dirname + '/' + file, 'utf8')

function table(file, header) {
  const [first, ...lines] = read(file).replace(/\r?\n$/, '').split(/\r?\n/)
  const keys = header.split(' ')
  assert.equal(first, keys.join('\t'), file)
  const rows = new Map()
  for (const [index, line] of lines.entries()) {
    const fields = line.split('\t')
    const where = file + ':' + (index + 2)
    assert.equal(fields.length, keys.length, where)
    assert(fields.every(value => value && value.trim() === value), where)
    const row = Object.fromEntries(keys.map((key, i) => [key, fields[i]]))
    const id = row.operationId
    assert.match(id, /^[a-z][a-zA-Z0-9]*$/, where)
    assert(!rows.has(id), where + ' 重複 ' + id)
    const hub = file === 'sdlc-new.tsv' && ['W3', 'W5', 'W6'].includes(row.wave)
    if (!hub) assert.match(row.wave, /^S[1-9]$/, id)
    const tests = row.tests.split(',')
    assert.equal(new Set(tests).size, tests.length, id)
    if (row.wave === 'W6') assert.deepEqual(tests, ['WA11', 'WA12'], id)
    else if (row.wave === 'W5') assert.deepEqual(tests, ['WA09', 'WA10'], id)
    else if (hub) assert.deepEqual(tests, id === 'readOverview' ? ['WA05', 'WA06', 'WA07', 'WA08'] : ['WA05', 'WA06'], id)
    else assert(tests.some(test => test.startsWith('D')), id)
    for (const test of tests) {
      if (hub) continue
      if (id === 'readBoard' && ['WA03', 'WA04', 'WA07', 'WA08'].includes(test)) continue
      assert.match(test, /^(E(0[1-9]|1[0-2])|D(0[1-9]|1[0-3]))$/, id)
    }
    rows.set(id, row)
  }
  return rows
}

function scopeOf(path) {
  if (path === 'webhooks.ticketStatus') return 'outbound'
  if (path.startsWith('/ops/')) return 'maintenance'
  if (path.startsWith('/webhooks/') || path.startsWith('/api/v1/connections/')) return 'relay'
  return 'api'
}

module.exports = function checkMap(doc) {
  const existing = table('sdlc.tsv', 'scope method path operationId action target callers wave tests check')
  const added = table('sdlc-new.tsv', 'operationId method consumer wave tests check')
  const counts = { api: 0, relay: 0, maintenance: 0, outbound: 0 }
  for (const [id, row] of existing) {
    assert.equal(row.scope, scopeOf(row.path), id)
    counts[row.scope]++
    assert(['沿用', '修改', '取代', '移除'].includes(row.action), id)
    if (row.action === '移除') assert.equal(row.target, '-', id)
    else if (row.action === '取代') assert(added.has(row.target), id)
    else assert.equal(row.target, id, id)
  }
  assert.deepEqual(counts, { api: 158, relay: 7, maintenance: 5, outbound: 1 })
  assert.equal(existing.get('notifyTicketStatus')?.scope, 'outbound')
  const baseline = [...added.values()].filter(row => row.wave === 'S1')
  assert.equal(baseline.length, 10)
  assert.equal(added.get('actOnWorkItem')?.wave, 'S2')
  for (const [id, row] of added) {
    assert(!existing.has(id), id)
    assert.match(row.method, /^(GET|PUT|POST|PATCH|DELETE)$/, id)
  }

  // 兩個方向都核對，避免一增一減或跨入口重複使用同一識別。
  const expected = new Map([...existing, ...added])
  const seen = new Set()
  function check(path, method, op) {
    const id = op.operationId
    const row = expected.get(id)
    assert(row, '未列入對照 ' + method + ' ' + path + ' ' + id)
    assert(!seen.has(id), '重複 operationId ' + id)
    seen.add(id)
    assert.equal(row.method, method.toUpperCase(), id)
    if (added.has(id)) {
      if (['W3', 'W5', 'W6'].includes(row.wave)) {
        assert.equal(op['x-wave'], row.wave, id)
        assert.deepEqual(op['x-acceptance'], row.tests.split(','), id)
        return
      }
      assert.match(op['x-wave'], /^S[1-9]$/, id)
      assert(row.wave <= op['x-wave'], id)
      assert.deepEqual(row.tests.split(','), op['x-acceptance'], id)
      assert.match(path, /^\/api\/v1\/workspaces\/\{workspaceId\}\//, id)
      return
    }
    assert.equal(row.path, path, id)
    const callers = row.scope === 'outbound' ? ['subscriber'] : op['x-callers']
    assert.deepEqual(row.callers.split(',').sort(), [...callers].sort(), id)
    const cases = row.tests.split(',').filter(test => test.startsWith('E'))
    assert.deepEqual(cases.sort(), op['x-acceptance'].filter(test => test.startsWith('E')).sort(), id)
  }
  for (const [path, item] of Object.entries(doc.paths)) {
    for (const [method, op] of Object.entries(item)) check(path, method, op)
  }
  assert.deepEqual(Object.keys(doc.webhooks), ['ticketStatus'])
  assert.deepEqual(Object.keys(doc.webhooks.ticketStatus), ['post'])
  check('webhooks.ticketStatus', 'post', doc.webhooks.ticketStatus.post)
  const missing = [...expected.keys()].filter(id => !seen.has(id))
  assert.equal(missing.length, 0, 'OpenAPI 缺少 ' + missing.join(', '))
  return added
}
