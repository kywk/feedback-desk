import test from 'node:test'
import assert from 'node:assert/strict'
import { sourceTrigger, sourceUpdate } from '../src/sources.ts'
import { sessionApi } from '../src/api.ts'

test('Airedale 預選自動且省略原生設定，原生來源預選標籤，保留明選與既有觸發', () => {
  for (const deployment of ['jira_cloud', 'jira_data_center', 'gitlab_com', 'gitlab_self_managed']) {
    assert.equal(sourceTrigger(deployment, ''), 'label')
    assert.equal(sourceTrigger(deployment, 'automatic'), 'automatic')
  }
  assert.equal(sourceTrigger('airedale', 'manual'), 'manual')
  assert.equal(sourceTrigger('', 'command'), 'command')
  const data = new FormData()
  data.set('mode', 'hybrid')
  data.set('level', 'comment')
  data.set('trigger', sourceTrigger('airedale', ''))
  data.set('value', 'AI')
  data.set('ingress', 'receiver')
  data.set('verify', 'ref')
  const input = sourceUpdate(data, 'airedale')
  assert.deepEqual(input.trigger, { kind: 'automatic' })
  assert.equal('native' in input, false)
})

test('切回 API 不帶入口與密鑰，降權清除欄位與轉換', () => {
  const data = new FormData()
  for (const [name, text] of Object.entries({
    mode: 'hybrid', ingress: 'receiver', verify: 'ref', trigger: 'label', value: 'AI',
    level: 'transition', fields: 'priority\nlabels', transitions: 'close', query: 'open',
    labels: 'A\nB', interval: '90', enabled: 'on',
  })) data.set(name, text)
  const input = sourceUpdate(data, 'gitlab_com')
  assert.deepEqual(input.native, { deployment: 'gitlab_com', ingress: 'receiver', verifySecretRef: 'ref' })
  assert.deepEqual(input.filters, { labels: ['A', 'B'], query: 'open' })
  assert.equal(input.intervalSeconds, 90)
  assert.deepEqual(input.permissions, { level: 'transition', fields: ['priority', 'labels'], transitions: ['close'] })
  data.set('mode', 'api')
  data.set('level', 'read')
  const api = sourceUpdate(data, 'gitlab_com')
  assert.deepEqual(api.native, { deployment: 'gitlab_com' })
  assert.deepEqual(api.permissions, { level: 'read' })
})

test('編輯、撤權與輪替使用各資源強 ETag，拒絕弱版本', async t => {
  const api = sessionApi({ accessToken: 'synthetic' })
  const calls = []
  const queue = [{ connectionId: 'b', kind: 'jira' }, {}, { grantId: 'g', workspaceId: 'w' }, {},
    { connectionId: 'c', kind: 'jira', secretRef: 'old', endpoint: 'https://fixture.invalid', name: 'Jira', enabled: true }, {}]
  t.mock.method(globalThis, 'fetch', async (url, init) => {
    calls.push({ url, ...init })
    return Response.json(queue.shift(), { headers: { ETag: '"v' + calls.length + '"' } })
  })
  const { tag } = await api.binding('w', 'b')
  await api.changeSource('w', 'b', tag, { enabled: false })
  await assert.rejects(api.changeSource('w', 'b', 'W/"v1"'), { status: 428 })
  await api.revokeGrant('w', 'g', () => true)
  await api.rotateConnection('o', 'c', 'new', () => true)
  assert.deepEqual(calls.filter(c => c.method).map(c => [c.method, c.headers['If-Match']]),
    [['PUT', '"v1"'], ['DELETE', '"v3"'], ['PUT', '"v5"']])
  assert.equal(JSON.parse(calls[5].body).secretRef, 'new')
})
