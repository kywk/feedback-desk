const assert = require('node:assert/strict')
const fs = require('node:fs')

const discovery = '/api/client-capabilities'
const columns = ['operationId', 'method', 'path', 'wave', 'status', 'access', 'callers', 'tests',
  'security', 'idempotency', 'ifMatch', 'responses']

// Compare the complete set independently of YAML ordering. Never infer the
// expected operations from x-status, which is itself under test.
function collect(doc) {
  assert.equal(doc.info?.version, '2.0.0', 'info.version')
  const legacy = {}
  const seen = new Set([doc.webhooks?.ticketStatus?.post?.operationId])
  const duke = new Map()
  const actual = []
  const waves = new Set()
  for (const [path, methods] of Object.entries(doc.paths)) {
    const modern = path === discovery || /^\/(oauth|api\/v2)\/[^/]/.test(path)
    if (!modern) legacy[path] = methods
    assert(Object.keys(methods).length, path)
    for (const [method, op] of Object.entries(methods)) {
      const id = op.operationId
      assert(!seen.has(id), '重複 operationId ' + id)
      seen.add(id)
      if (!modern) {
        assert(!/^A/.test(op['x-wave']), path)
        assert.notEqual(id, 'readClientCapabilities', path)
        continue
      }
      assert.match(id, /^[a-z][a-zA-Z0-9]*$/, path)
      assert.match(method, /^(get|post|put|patch|delete)$/, id)
      const status = op['x-status']
      const wave = op['x-wave']
      assert.match(wave, /^A[1-5]$/, id)
      waves.add(wave)
      assert(['planned', 'local'].includes(status), id)
      if (path === discovery) {
        assert.equal(method, 'get', id)
        assert.equal(id, 'readClientCapabilities')
      }
      const security = op.security === undefined ? doc.security : op.security
      assert(Array.isArray(security), id)
      for (const key of ['x-callers', 'x-acceptance']) {
        const values = op[key]
        assert(Array.isArray(values) && values.length, id)
        assert(values.every(v => typeof v === 'string' && v && v.trim() === v && !v.includes(',')), id)
        assert.equal(new Set(values).size, values.length, id)
      }
      const row = [id, method.toUpperCase(), path, wave, status, op['x-access'], op['x-callers'].join(','),
        op['x-acceptance'].join(','), JSON.stringify(security), op['x-idempotency'],
        op['x-if-match-source'] ?? '-', Object.keys(op.responses).sort().join(',')]
      assert(row.every(value => typeof value === 'string' && value && !/[\t\r\n]/.test(value)), id)
      actual.push(row.join('\t'))
      duke.set(id, op)
    }
  }
  assert(duke.size, '缺少 A1–A5 操作')
  assert(doc.paths[discovery]?.get, discovery)
  assert(Object.keys(doc.paths).some(path => path.startsWith('/oauth/')), '/oauth/')
  assert(Object.keys(doc.paths).some(path => path.startsWith('/api/v2/')), '/api/v2/')
  assert.deepEqual(waves, new Set(['A1', 'A2', 'A3', 'A4', 'A5']), '缺少 A1–A5 波次')
  return { legacy, duke, actual }
}

function partition(doc, inventory = fs.readFileSync(__dirname + '/duke.tsv', 'utf8')) {
  const { legacy, duke, actual } = collect(doc)
  const [header, ...expected] = inventory.replace(/\r?\n$/, '').split(/\r?\n/)
  assert(expected.length, 'duke.tsv 不可為空')
  assert.equal(header, columns.join('\t'), 'duke.tsv')
  assert.deepEqual(actual.sort(), expected.sort(), 'duke.tsv 與 OpenAPI 不符')
  return { legacy, duke }
}

// Print a candidate for review only. Verification always reads the checked-in table.
if (require.main === module) {
  const yaml = require('yaml')
  const doc = yaml.parse(fs.readFileSync(process.argv[2] ?? __dirname + '/openapi.yaml', 'utf8'))
  const { actual } = collect(doc)
  console.log([columns.join('\t'), ...actual].join('\n'))
}

module.exports = partition
module.exports.checkMounted = function checkMounted(paths, duke, mounted) {
  const byTarget = new Map()
  for (const [path, methods] of Object.entries(paths)) {
    for (const [method, op] of Object.entries(methods)) {
      const id = op.operationId
      if (!duke.has(id)) assert(mounted.has(id), id + ' v1 must stay local')
      assert.equal(op['x-status'], mounted.has(id) ? 'local' : 'planned', id + ' x-status')
      byTarget.set(id, { path, method: method.toUpperCase() })
    }
  }
  for (const [id, route] of mounted) assert.deepEqual(byTarget.get(id), route, 'Mounted route: ' + id)
  return byTarget
}
