const assert = require('node:assert/strict')
const fs = require('node:fs')
const yaml = require('yaml')
const Ajv = require('ajv/dist/2020')
const ajv = require('ajv-formats')(new Ajv({ strictRequired: false }))
const read = file => yaml.parse(fs.readFileSync(__dirname + '/' + file, 'utf8'))
const api = read('r9.openapi.yaml')
const r7 = read('r7.openapi.yaml')
const fixtures = read('r9.examples.yaml')
const prefix = '/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/'
const collie = read('../collie/openapi.yaml')
const body = op => op.requestBody.content['application/json'].schema
const schemas = {
  ...api.components.schemas,
  Acceptance: body(collie.paths[prefix + 'acceptance'].post),
  Reopen: body(collie.paths[prefix + 'actions'].post)
}
assert.deepEqual(schemas.Acceptance, body(read('../airedale/openapi.yaml').paths[prefix + 'acceptance'].post))
for (const [path, name] of Object.entries({
  resolution: 'Resolution', 'case-links': 'Link', verifications: 'Verify', invitations: 'Invitation'
})) {
  const item = api.paths[prefix + path]
  const schema = item.post ? body(item.post) : item.get.responses[200].content['application/json'].schema
  assert.equal(schema.$ref, '#/components/schemas/' + name)
  const headers = [...item.parameters, ...(item.post?.parameters ?? [])].map(p =>
    r7.components.parameters[p.$ref.split('/').pop()].name)
  assert.deepEqual(headers, ['workspaceId', 'ticketId', ...(item.post ? ['Idempotency-Key', 'If-Match'] : [])])
  const validate = ajv.compile(schemas[name])
  for (const value of fixtures.valid[name]) assert.ok(validate(value), ajv.errorsText(validate.errors))
  for (const value of fixtures.invalid[name]) assert.ok(!validate(value), name)
}
for (const name of ['Acceptance', 'Reopen']) {
  const validate = ajv.compile(schemas[name])
  for (const value of fixtures.valid[name]) assert.ok(validate(value))
  for (const value of fixtures.invalid[name]) assert.ok(!validate(value))
}

// Cross-check only the synthetic release manifest, never a runtime authorization decision.
const { valid, delivery } = fixtures
const invite = valid.Invitation[0]
const view = valid.Resolution[0]
assert.deepEqual(view.cases[0].ticketIds, [view.ticketId])
assert.equal(view.checks[0].evidenceDigest, invite.evidenceDigest)
const manual = valid.Verify[2].manual
assert.equal(view.checks[0].deploymentDigest, manual.deploymentDigest)
const same = (a, b) => assert.deepEqual([...a].sort(), [...b].sort())
function check({ required, actual, runs, qa }) {
  same(actual.map(d => d.repo), required)
  for (const d of actual) {
    assert.equal(d.receipt, 'recorded')
    assert.equal(d.env, invite.environmentId)
    assert.equal(d.deployed, d.commit)
  }
  same(runs.map(r => r.test), manual.coverage)
  same(qa.coverage, manual.coverage)
  same(qa.run_refs, runs.map(r => r.run))
  assert.equal(qa.outcome, 'passed')
  assert.deepEqual(qa.gaps, [])
  for (const r of runs) {
    assert.equal(r.result, 'passed')
    assert.equal(r.attempt, r.artifactAttempt)
  }
}
check(delivery)
for (const change of [
  d => d.actual.pop(), d => { d.actual[1].deployed = 'api1' },
  d => { d.actual[0].receipt = 'accepted' }, d => { d.actual[1].env = 'other' },
  d => d.runs.pop(), d => { d.runs[0].artifactAttempt = 'old' },
  d => { d.runs[1].result = 'cancelled' }, d => d.qa.gaps.push('detail')
]) {
  const copy = structuredClone(delivery)
  change(copy)
  assert.throws(() => check(copy), assert.AssertionError)
}
console.log('R9 contract examples OK')
