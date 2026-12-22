const assert = require('node:assert/strict')
const fs = require('node:fs')
const YAML = require('yaml')
const Ajv = require('ajv/dist/2020')
const api = YAML.parse(fs.readFileSync(__dirname + '/r6-admin.openapi.yaml', 'utf8'))
const examples = require('./r6-admin.examples.json')
const ajv = new Ajv()
const ops = new Set()
function checkRefs(value) {
  if (!value || typeof value !== 'object') return
  if (value.$ref) assert.ok(value.$ref.split('/').slice(1).reduce((x, k) => x[k], api), value.$ref)
  Object.values(value).forEach(checkRefs)
}
checkRefs(api)
for (const [path, item] of Object.entries(api.paths)) {
  const names = (item.parameters || []).map(p => api.components.parameters[p.$ref.split('/').pop()].name)
  assert.deepEqual(names, [...path.matchAll(/{([^}]+)}/g)].map(m => m[1]))
  for (const [method, op] of Object.entries(item)) {
    if (method === 'parameters') continue
    assert.ok(op.operationId && !ops.has(op.operationId))
    ops.add(op.operationId)
  }
}
assert.equal(ops.size, 8)
for (const name of Object.keys(api.components.schemas)) {
  const schema = JSON.parse(JSON.stringify({$defs: api.components.schemas, $ref: '#/$defs/' + name})
    .replaceAll('#/components/schemas/', '#/$defs/'))
  const validate = ajv.compile(schema)
  if (name === 'DefinitionInput' || name === 'Definition') {
    const definition = {...examples.DefinitionInput[0], targetAlias: 'target-b'}
    if (name === 'Definition') definition.id = definition.providerId
    assert(validate(definition))
    assert(!validate({...definition, targetAlias: ' '}))
  }
  if (name === 'ProviderInput') {
    const sources = require('./operations.json').sources
    for (const [kind, allowed] of Object.entries(sources)) {
      for (const protocol of new Set(Object.values(sources).flat())) {
        assert.equal(validate({...examples[name][0], kind, protocol}), allowed.includes(protocol))
      }
    }
  }
  // First example must pass. All subsequent examples must fail.
  examples[name]?.forEach((value, i) => assert.equal(validate(value), i === 0, name + ' ' + i))
}
console.log('R6 admin schemas and examples OK')
