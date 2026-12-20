const assert = require('node:assert/strict')
const fs = require('node:fs')
const yaml = require('yaml')
const Ajv = require('ajv/dist/2020')
const read = name => fs.readFileSync(__dirname + '/' + name, 'utf8')
const api = yaml.parse(read('r7.openapi.yaml'))
const core = yaml.parse(read('../collie/openapi.yaml'))
const {valid, invalid} = require('./r7.examples.json')
const {schemas} = api.components
const ajv = new Ajv({strictTypes: false})
require('ajv-formats')(ajv)
const checks = {}
for (const [name, schema] of Object.entries(schemas)) {
  const local = JSON.stringify({$defs: schemas, ...schema}).replaceAll('#/components/schemas/', '#/$defs/')
  checks[name] = ajv.compile(JSON.parse(local))
}
function check(name, value, expected = true) {
  const test = checks[name]
  assert.equal(test(value), expected, name + ' ' + ajv.errorsText(test.errors))
}
for (const [name, value] of Object.entries(valid)) check(name, value)
assert.ok(invalid.length)
for (const [name, path, replacement] of invalid) {
  const value = structuredClone(valid[name])
  const parts = path.split('.')
  const key = parts.pop()
  const parent = parts.reduce((obj, field) => obj[field], value)
  if (replacement === null) assert.ok(Object.hasOwn(parent, key) && delete parent[key])
  else parent[key] = replacement
  check(name, value, false)
}

const resolve = obj => obj.$ref ? obj.$ref.split('/').slice(1).reduce((o,k) => o[k], api) : obj
const json = obj => resolve(obj).content['application/json'].schema
const ids = new Set()
for (const [path, item] of Object.entries(api.paths)) {
  for (const [method, op] of Object.entries(item)) {
    if (method === 'parameters') continue
    assert.ok(op.operationId && !ids.has(op.operationId))
    ids.add(op.operationId)
    const params = [...item.parameters, ...op.parameters || []].map(resolve)
    for (const [,name] of path.matchAll(/\{(\w+)\}/g))
      assert.ok(params.some(p => p.in === 'path' && p.required && p.name === name))
    const header = name => params.some(p => p.in === 'header' && p.name === name && p.required)
    if (method === 'post') assert.ok(header('Idempotency-Key'))
    if (method === 'put' || path.endsWith('/actions')) assert.ok(header('If-Match'))
    if (method !== 'get') assert.ok(resolve(op.requestBody).required && resolve(json(op.requestBody)))
    for (const response of Object.values(op.responses)) assert.ok(resolve(json(response)))
    if (op.operationId === 'controlTicket') {
      const existing = core.paths[path].post
      const review = ajv.compile(json(existing.requestBody))
      const receipt = ajv.compile(json(existing.responses['202']))
      for (const action of ['approve', 'reject']) {
        const request = {...valid.Review, action}
        check('Review', request)
        assert.ok(review(request))
      }
      assert.ok(receipt(valid.Receipt))
    }
  }
}
assert.equal(ids.size, 8)
const result = require('./result.schema.json')
assert.deepEqual(schemas.Assessment.required, result.$defs.assessment.required)
assert.deepEqual(schemas.PM.properties.classification.enum, result.oneOf[0].properties.classification.enum)
assert.deepEqual([...schemas.PM.properties.nextAction.enum].sort(), [...result.oneOf[0].properties.next_action.enum].sort())
check('Tag', '"v2"')
check('Tag', 'W/"v2"', false)
check('PM', {classification:'explanation', summary:'已查閱說明', nextAction:'reply',
  questions:[], evidenceRefs:['doc'], replyDraft:'請先清除篩選條件。'})
const {grantId, ...repo} = valid.RepositoryInput
check('RepositoryInput', {...repo, mode:'local', locator:'/synthetic/repo'})
check('RepositoryInput', {...repo, mode:'local', locator:'/synthetic/../private'}, false)
check('RepositoryInput', {...repo, mode:'external', instanceId:grantId, locator:'sample'})
const candidate = structuredClone(valid.Analysis)
candidate.mode = 'autonomous_repair'
Object.assign(candidate.rd, {risk:'R1', decision:'repair_candidate', summary:'一般顯示修正', proposedChanges:['修正標籤']})
candidate.plan.strategy = '修正標籤'
candidate.plan.acceptance = '顯示正確標籤'
candidate.rd.acceptanceCriteria = [candidate.plan.acceptance]
check('Analysis', candidate)
check('Analysis', {...candidate, mode:'collaborative'}, false)
for (const risk of ['R0','R3','R4']) check('RD', {...candidate.rd, risk}, false)
for (const total of [4,5,7,8]) {
  const rd = structuredClone(candidate.rd)
  rd.total = total
  Object.values(rd.assessment).forEach((f,i) => { f.score = Math.floor((total+i)/5) })
  check('RD', rd, total === 8)
  if (total < 8) check('RD', {...rd, decision:'engineer_review'}, total >= 5)
}
const go = read('../../services/collie/internal/analysis/contract.go')
for (const [name, schema] of Object.entries(schemas)) {
  if (!schema.properties) continue
  const body = go.split('type ' + name + ' struct {')[1].split('\n}')[0]
  const tags = [...body.matchAll(/json:"([^"]+)"/g)].map(m => m[1])
  const fields = Object.keys(schema.properties).map(k => schema.required.includes(k) ? k : k + ',omitempty')
  assert.deepEqual(tags.sort(), fields.sort(), name)
}
candidate.rd.assessment.impact.evidence_refs = []
check('Analysis', candidate, false)
candidate.rd.assessment.impact = {...valid.Analysis.rd.assessment.impact, score:0}
candidate.rd.total = 8
check('Analysis', candidate, false)
console.log('R7 schema examples, operations and R6/ticket compatibility OK')
