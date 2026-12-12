// npm dependencies: yaml@2, ajv@8, ajv-formats@3
const fs = require('node:fs')
const path = require('node:path')
const assert = require('node:assert/strict')
const read = name => fs.readFileSync(path.join(__dirname, name), 'utf8')
const json = name => JSON.parse(read(name))
const Ajv = require('ajv/dist/2020')
const ajv = require('ajv-formats')(new Ajv({strict: true, strictRequired: false, allErrors: true}))
for (const [dir, schema] of [['agent-results', 'agent-result'], ['events', 'ticket-event']]) {
  const file = './' + dir + '/' + schema + '.schema.json'
  ajv.addSchema(json(file), file)
  const validate = ajv.getSchema(file)
  const sample = json(dir + '/valid.json')
  assert(validate(sample), ajv.errorsText(validate.errors))
  assert(!validate(json(dir + '/invalid.json')))
  assert(!validate({...sample, schema_version: '2.0'}))
}

require('./agent-results/verify.cjs')(ajv, json)

const api = require('yaml').parse(read('openapi-v1.yaml'))
assert.equal(api.openapi, '3.1.0')
const ids = new Set()
function walk(o) {
  if (!o || typeof o !== 'object') return
  if (o.$ref) {
    if (o.$ref.startsWith('#/')) assert(o.$ref.slice(2).split('/').reduce((x,k) => x[k],api))
    else assert(ajv.getSchema(o.$ref))
  }
  Object.values(o).forEach(walk)
}
walk(api)
for (const [url, spec] of Object.entries(api.paths)) {
  for (const [method, op] of Object.entries(spec)) {
    if (method === 'parameters') continue
    assert(op.operationId && !ids.has(op.operationId) && op.responses.default)
    ids.add(op.operationId)
    const names = [...spec.parameters || [], ...op.parameters || []].map(p => p.$ref ? api.components.parameters[p.$ref.split('/').at(-1)] : p).filter(p=>p.in==='path' && p.required).map(p=>p.name)
    assert.deepEqual(names, [...url.matchAll(/{([^}]+)}/g)].map(m=>m[1]))
  }
}
const action = ajv.compile(api.components.schemas.Action)
assert(action({action:'approve', proposal_digest:'a'.repeat(64)}))
assert(!action({action:'approve'}))
assert(action({action:'assign', assignee_id:'member-1'}))
assert(!action({action:'assign', assignee_id:'member-1', control:'manual_takeover'}))
ajv.compile(api.components.schemas.Ticket)
console.log('PASS: JSON Schemas, fixtures, OpenAPI references, operations and path parameters')
