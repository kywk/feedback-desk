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

test('監控與目錄讀完所有分頁，游標編碼且拒絕循環', async t => {
  const pages = [[{ items: [1], nextCursor: 'a&b' }], [{ items: [2], nextCursor: null }]]
  const calls = mock(t, ...pages, ...pages, ...pages, ...pages, pages[0], pages[0])
  assert.deepEqual(await api.events('t'), [1, 2])
  assert.deepEqual(await api.usage(), [1, 2])
  assert.deepEqual(await api.audit(), [1, 2])
  assert.deepEqual(await api.catalog('p'), [1, 2])
  assert.deepEqual(calls.filter((_, i) => i % 2).map(c => c.url.split('/w/')[1]),
    ['tasks/t/events', 'agent-usage', 'agent-audit', 'agent-providers/p/catalog'].map(p => p + '?cursor=a%26b'))
  await assert.rejects(api.events('t'), { status: 503 })
})

test('工單人工指定只用工單清單與版本，不索取管理權', async t => {
  const { ticketChoice, verifyChoices } = await import('../src/agents/Selection.ts')
  const candidate = { definitionId: 'd', name: '分類助手', phase: 'triage', role: 'pm', policyVersion: 2,
    dataLevel: 'basic', mode: 'consultation' }
  const calls = mock(t, [{ items: [candidate] }, 200, '"v7"'], [{ mode: 'consultation' }], [{}, 403])
  const { item, tag } = await api.choices('t')
  assert.throws(() => verifyChoices(tag, 'v6'), { status: 412 })
  verifyChoices(tag, 'v7')
  await api.choose('t', ticketChoice(item.items[0]), tag, 'pick')
  assert.equal(calls[1].headers['If-Match'], '"v7"')
  assert.deepEqual(JSON.parse(calls[1].body), { role: 'pm', phase: 'triage', definitionId: 'd', policyVersion: 2 })
  await assert.rejects(api.choices('t'), { status: 403 })
  assert.ok(calls.every(c => c.url.endsWith('/tickets/t/agent-selection')))
})

test('未確認試跑零請求，確認後取定義版本且只送合成樣本', async t => {
  const calls = mock(t, [{ id: 'd' }, 200, '"v3"'], [{ taskId: 'trial' }])
  const input = { definitionId: 'd', sampleId: 'synthetic_basic', confirmed: true }
  await assert.rejects(api.trial({ ...input, confirmed: false }, 'try'), { status: 422 })
  assert.equal(calls.length, 0)
  assert.equal((await api.trial(input, 'try')).taskId, 'trial')
  assert.equal(calls[1].headers['If-Match'], '"v3"')
  assert.deepEqual(JSON.parse(calls[1].body), input)
})

test('草稿集合與生效版本分離，衝突後不重送', async t => {
  const body = { phase: 'verification', role: 'qa', candidates: [] }
  const calls = mock(t, [{ ...body, version: 0 }, 200, '"v0"'], [{ version: 1 }], [{}, 412])
  const draft = await api.rules('qa', 'verification', 'draft')
  assert.match(calls[0].url, /agent-rules\?role=qa&phase=verification&state=draft$/)
  const revision = await api.save(body, draft.tag, 'save')
  await assert.rejects(api.activate({ role: body.role, phase: body.phase, ...revision }, '"v1"', 'enable'), { status: 412 })
  assert.deepEqual(calls.slice(1).map(c => c.headers['If-Match']), ['"v0"', '"v1"'])
  assert.equal(calls.length, 3)
})

test('連線檢查不傳內容，與綁定、同步各用自己的版本', async t => {
  const client = sessionApi({ accessToken: 'synthetic' })
  const checks = { transport: 'allowed', invoke: 'unknown' }
  const calls = mock(t, [{ connectionId: 'c' }, 200, '"conn"'], [{ connectionId: 'c', checks }],
    [{ providerId: 'p' }, 200, '"v1"'], [{}], [{}])
  assert.deepEqual(await client.probe('o', 'c', 'probe'), checks)
  assert.equal(calls[1].body, undefined)
  assert.match(calls[1].url, /connections\/c\/probe$/)
  const service = await api.service('p')
  await api.bind('p', { enabled: true, parentRef: 'demo' }, service.tag, 'bind')
  await api.sync('p', 2, '"v2"', 'sync')
  assert.deepEqual(calls.filter(c => c.method === 'POST').map(c => c.headers['If-Match']), ['"conn"', '"v1"', '"v2"'])
  assert.deepEqual(JSON.parse(calls[4].body), { version: 2 })
})

test('工作區管理員缺組織權限時不向組織索取連線或憑證', async t => {
  const client = sessionApi({ accessToken: 'synthetic', userId: 'u' })
  const calls = mock(t, [{ organizationId: 'o', workspaceId: 'w', state: 'active' }],
    [{ userId: 'u', state: 'active', kind: 'human', role: 'member' }])
  await client.workspace('o', 'w')
  assert.deepEqual(await client.serviceNames('w'), [])
  assert.equal(calls.length, 2)
  assert.match(calls[1].url, /members\/u$/)
})

test('引導只在試跑對話框確認後送件，取消及加入草稿都不派工', async () => {
  const { createRenderer, h } = await import('vue')
  const { AgentSettings } = await import('../src/agent-settings.ts')
  // Minimal Vue host. Browser focus and native Escape are covered by agents.browser.
  const element = (type, text = '') => ({
    type, text, props: {}, children: [],
    showModal() { this.modal = true },
    close() { this.props.onClose() },
  })
  const renderer = createRenderer({
    createElement: type => element(type), createComment: t => element('comment', t), createText: t => element('text', t),
    setText(e, t) { e.text = t },
    setElementText(e, t) { e.text = t; e.children = [] },
    patchProp(e, k, old, v) { e.props[k] = v },
    parentNode: e => e.parent, nextSibling: e => e.parent.children[e.parent.children.indexOf(e) + 1],
    insert(e, p, anchor) {
      e.parent = p
      p.children.splice(anchor ? p.children.indexOf(anchor) : p.children.length, 0, e)
    },
    remove(e) { e.parent.children.splice(e.parent.children.indexOf(e), 1) },
  })
  const tree = element('root')
  const flatten = e => [e, ...e.children.flatMap(flatten)]
  async function act(name, value) {
    const e = flatten(tree).find(e => e.text === name || e.props.name === name)
    assert.ok(e, name)
    if (value) e.props.onChange({ target: { value } })
    else e.props.onClick()
    await new Promise(resolve => setImmediate(resolve))
  }
  const trials = []
  const manager = {
    registry: async () => ({ providers: [{ id: 'p', grantId: 'g' }], instances: [],
      definitions: [{ role: 'pm', id: 'd', providerId: 'p', capabilities: ['text'] }] }),
    service: async () => ({ tag: '"v1"', item: { registration: { grantId: 'g', protocol: 'responses' },
      providerId: 'p', binding: { state: 'active' } } }),
    rules: async () => ({ item: { version: 0, candidates: [] }, tag: '"v0"' }),
    trial: async input => { trials.push(input); return { mode: 'execution' } },
  }
  const client = { agents: () => manager, serviceNames: async () => [],
    grants: async () => [{ grantId: 'g', resourceRef: 'demo', actions: ['invoke'] }] }
  renderer.render(h(AgentSettings, { client, id: 'w', denied: assert.fail }), tree)
  await act('開始設定')
  await act('grantId', 'g')
  await act('phase', 'triage')
  await act('definitionId', 'd')
  await act('加入所選助手')
  await act('試跑範例')
  assert.ok(flatten(tree).find(e => e.modal))
  await act('取消')
  assert.equal(trials.length, 0)
  await act('試跑範例')
  await act('確認試跑')
  assert.deepEqual(trials, [{ definitionId: 'd', sampleId: 'synthetic_basic', confirmed: true }])
  renderer.render(null, tree)
})
