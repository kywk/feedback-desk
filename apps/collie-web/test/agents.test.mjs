import test from 'node:test'
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { sessionApi } from '../src/api.ts'
const require = createRequire(import.meta.url)
const { Analysis, Policy, RepositoryInput } = require('../../../contracts/agents/r7.examples.json').valid
const { Instance, DefinitionInput, Pairing, ProviderInput } = require('../../../contracts/agents/r6-admin.examples.json')
const api = sessionApi({ accessToken: 'synthetic' }).agents('w')
function mock(t, ...responses) {
  const calls = []
  t.mock.method(globalThis, 'fetch', async (url, init) => {
    calls.push({ url, ...init })
    const [json, status = 200, etag = '"3"'] = responses.shift()
    return Response.json(json, { status, headers: { etag } })
  })
  return calls
}

test('管理使用工作階段、冪等鍵和單筆強版本，撤權拒絕舊清單', async t => {
  const instance = Instance[0]
  const calls = mock(t, [{}], [{}], [{ id: instance.definitionId }], [{ resourceId: instance.id }],
    [{ ...instance, version: 4 }], [instance], [{}])
  await api.provider(ProviderInput[0], 'k1')
  await api.define(DefinitionInput[0], 'k2')
  const replay = await api.pair(instance.definitionId, Pairing[0], 'k3')
  assert.equal(replay.code, '')
  await assert.rejects(api.revoke(instance), { status: 412 })
  await api.revoke(instance)
  assert.deepEqual(calls.map(c => c.method || 'GET'), ['POST', 'POST', 'GET', 'POST', 'GET', 'GET', 'DELETE'])
  for (const c of calls) {
    assert.equal(c.headers.Authorization, 'Bearer synthetic')
    assert.equal(c.cache, 'no-store')
    assert.match(c.url, /^\/api\/v1\/workspaces\/w\//)
  }
  assert.deepEqual(calls.filter(c => c.method === 'POST').map(c => c.headers['Idempotency-Key']), ['k1', 'k2', 'k3'])
  assert.equal(calls[3].headers['If-Match'], '"3"')
  assert.equal(calls[6].headers['If-Match'], '"3"')
})

test('拒絕敏感欄位、跨單、過期輸入和失權回應', async t => {
  mock(t, [Instance[1]], [{ ...Analysis, ticketId: 'other' }], [{ ...Analysis, inputRevision: 'i3' }],
    [{ ...Analysis, pm: { ...Analysis.pm, summary: 'Bearer synthetic' } }], [{ raw: 'private' }, 403])
  await assert.rejects(api.registry(), { status: 422 })
  for (const status of [403, 412, 422, 403]) await assert.rejects(api.analysis(Analysis), { status })
})

test('政策及程式庫拒絕弱版本、夾帶帳密或越界路徑', async t => {
  const calls = mock(t, [{}, 200, 'W/"1"'], [{}, 412], [{}, 201], [{}])
  await assert.rejects(api.policy(), { status: 428 })
  await assert.rejects(api.publish(Policy, '"3"'), { status: 412 })
  for (const config of [
    { ...RepositoryInput, locator: 'https://user@git.invalid/repo' },
    { ...RepositoryInput, rules: [] },
    { ...RepositoryInput, rules: [{ ...RepositoryInput.rules[0], pathPattern: '../private' }] },
  ]) await assert.rejects(api.create(config, 'k'), { status: 422 })
  await api.create(RepositoryInput, 'k')
  await api.replace('r', RepositoryInput, '"1"')
  assert.equal(calls.length, 4)
  assert.equal(calls[2].headers['Idempotency-Key'], 'k')
  assert.equal(calls[3].headers['If-Match'], '"1"')
})
