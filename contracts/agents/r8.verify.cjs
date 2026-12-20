// Offline conformance of one autonomous, required-review delivery trace.
const assert = require('node:assert/strict')
const {valid, invalid} = require('./r8.examples.json')
const uuid = /^([0-9a-f]{8})-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/
const digest = /^sha256:[0-9a-f]{64}$/
const oid = /^(?:[0-9a-f]{40}|[0-9a-f]{64})$/
const start = Date.parse('2030-01-01T00:00:00Z')

function fields(value, names) {
  assert.deepEqual(Object.keys(value).sort(), names.split(' ').sort())
  for (const [key, item] of Object.entries(value)) {
    if (key.endsWith('Id')) assert.match(item, uuid)
    if (key.endsWith('Digest')) assert.match(item, digest)
  }
}

function paths(items) {
  assert.ok(Array.isArray(items) && items.length && new Set(items).size === items.length)
  for (const path of items) {
    assert.match(path, /^[^\\:\x00-\x1f]+$/)
    for (const part of path.split('/')) assert.ok(!['', '.', '..', '.git'].includes(part.toLowerCase()))
  }
}

function checkExecution(e) {
  fields(e, 'workspaceId ticketId versionId sourceRevision runId planId planDigest policyId writerEpoch baseBranch targetId target approvalId repairId taskId risk request')
  assert.match(e.sourceRevision, /\S/)
  assert.ok(Number.isSafeInteger(e.writerEpoch) && e.writerEpoch >= 0)
  assert.ok(['R1','R2','R3'].includes(e.risk))
  const {target: t, request: r} = e
  fields(t, 'repositoryId baseCommit allowedPaths ruleVersion deployOrder')
  assert.match(t.baseCommit, oid)
  assert.ok(Number.isSafeInteger(t.ruleVersion) && t.ruleVersion > 0)
  assert.ok(Number.isSafeInteger(t.deployOrder) && t.deployOrder >= 0)
  paths(t.allowedPaths)
  fields(r, 'version attemptId number baseCommit allowedPaths patchDigest checks deadline network')
  assert.equal(r.version, '1')
  assert.equal(r.network, 'none')
  assert.ok([1,2,3].includes(r.number))
  assert.equal(r.baseCommit, t.baseCommit)
  assert.deepEqual(r.allowedPaths, t.allowedPaths)
  assert.deepEqual(r.checks, ['unit','regression'])
  const budget = Date.parse(r.deadline) - start
  assert.ok(budget > 0 && budget <= 1800000)

  assert.equal(e.baseBranch, 'main')
  return budget
}

function verify({execution: e, second, output, stopped, review, lookup, unknown, recorded}) {
  const budget = checkExecution(e)
  checkExecution(second)
  for (const key of ['workspaceId','ticketId','versionId','sourceRevision','runId','planId','planDigest','policyId','writerEpoch','risk']) {
    assert.equal(second[key], e[key])
  }
  for (const key of ['targetId','approvalId','repairId','taskId']) assert.notEqual(second[key], e[key])
  assert.notEqual(second.request.attemptId, e.request.attemptId)
  const {target: t, request: r} = e
  assert.notEqual(second.target.repositoryId, t.repositoryId)
  assert.ok(second.target.deployOrder > t.deployOrder)

  const common = 'version attemptId baseCommit status changedPaths passedChecks elapsedMs reclaimed'
  fields(output, common + ' diffDigest reportDigest')
  fields(stopped, common)
  for (const result of [output, stopped]) {
    for (const key of ['version','attemptId','baseCommit']) assert.equal(result[key], r[key])
    assert.equal(result.reclaimed, true)
    assert.ok(Number.isSafeInteger(result.elapsedMs) && result.elapsedMs >= 0)
  }
  assert.equal(stopped.status, 'cancelled')
  assert.deepEqual(stopped.changedPaths, [])
  assert.deepEqual(stopped.passedChecks, [])
  assert.equal(output.status, 'passed')
  assert.ok(output.elapsedMs < budget)
  paths(output.changedPaths)
  for (const path of output.changedPaths) assert.ok(t.allowedPaths.includes(path))
  assert.deepEqual(output.passedChecks, r.checks)

  fields(review, 'repairId attemptId taskId diffDigest reportDigest verdict findings')
  assert.equal(review.repairId, e.repairId)
  assert.notEqual(review.taskId, e.taskId)
  for (const key of ['attemptId','diffDigest','reportDigest']) assert.equal(review[key], output[key])
  assert.equal(review.verdict, 'pass')
  assert.ok(Array.isArray(review.findings))
  for (const finding of review.findings) assert.match(finding, /\S/)

  fields(lookup, 'operationId requestDigest repositoryId baseBranch branch baseCommit commit')
  assert.equal(lookup.repositoryId, t.repositoryId)
  assert.equal(lookup.baseBranch, e.baseBranch)
  assert.equal(lookup.branch, 'repair/' + e.repairId)
  assert.equal(lookup.baseCommit, t.baseCommit)
  assert.match(lookup.commit, oid)
  assert.notEqual(lookup.commit, t.baseCommit)
  fields(unknown, 'lookup state')
  assert.equal(unknown.state, 'reconciling')
  fields(recorded, 'lookup state mrRef')
  assert.equal(recorded.state, 'recorded')
  assert.match(recorded.mrRef, /^[A-Za-z0-9_-]+$/)
  for (const receipt of [unknown, recorded]) assert.deepEqual(receipt.lookup, lookup)
}

verify(valid)
assert.ok(invalid.length)
for (const [path, replacement] of invalid) {
  const trace = structuredClone(valid)
  const keys = path.split('.')
  const key = keys.pop()
  const parent = keys.reduce((value, part) => value[part], trace)
  if (replacement === null) delete parent[key]
  else parent[key] = replacement
  assert.throws(() => verify(trace), assert.AssertionError, path)
}
console.log('R8 delivery and cancellation examples passed, rejected', invalid.length)
