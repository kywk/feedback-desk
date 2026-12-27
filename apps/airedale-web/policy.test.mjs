import assert from 'node:assert/strict'
import { registerHooks } from 'node:module'
import test from 'node:test'
import { setImmediate as settle } from 'node:timers/promises'
import { createRenderer, h } from 'vue'
import { ApiError } from './src/unified/api.ts'

const hooks = registerHooks({
  load(url, context, next) {
    if (url.endsWith('.css')) return { format: 'module', source: '', shortCircuit: true }
    return next(url, context)
  },
})
const { Policy } = await import('./src/unified/policy.ts')
hooks.deregister()

const definitionId = crypto.randomUUID()
const policy = {
  routes: [], enabled: false, mode: 'collaborative', maxRounds: 2, questionsPerRound: 3, autoScore: 8,
  maxRisk: 0, maxAttempts: 3, minutes: 30, maxParallel: 1, tokenBudget: 20, costLimit: '0.00000001',
}
function response(path) {
  if (path === '/analysis-policy') return { policyRevision: '1', policy }
  if (path === '/budget') return { maxCost: 100, maxTokens: 20, currency: 'USD' }
  if (path.startsWith('/agent-rules?')) {
    const { role, phase, state } = Object.fromEntries(new URLSearchParams(path.split('?')[1]))
    return { role, phase, version: state === 'draft' ? 3 : 2, candidates: [] }
  }
  if (path === '/agent-usage') return {
    items: [{ trial: true, source: 'managed', quality: 'unknown', amount: null, unit: 'cost', attemptId: definitionId }],
    nextCursor: 'a+b',
  }
  throw Error('unexpected request')
}

async function mount(t, handler = response, workspaceAdmin = true) {
  const node = (text = '') => ({ text, children: [] })
  const root = node(), calls = [], controller = new AbortController()
  const renderer = createRenderer({
    createElement: tag => ({ ...node(), tag }), createText: node, createComment: node,
    setElementText(el, text) { el.text = text },
    patchProp(el, key, _, value) { el[key] = value },
    insert(el, parent, anchor) {
      el.parent = parent
      parent.children.splice(anchor ? parent.children.indexOf(anchor) : parent.children.length, 0, el)
    },
    remove(el) { const list = el.parent.children; list.splice(list.indexOf(el), 1) },
    parentNode: el => el.parent,
    nextSibling(el) { const list = el.parent.children; return list[list.indexOf(el) + 1] },
  })
  const ctx = {
    workspaceAdmin, workspace: { state: 'active', autoTriage: false }, principal: { kind: 'human' },
    signal: controller.signal,
    async request(path, options) {
      calls.push([path, options])
      return { data: await handler(path, options), etag: '"v1"' }
    },
  }
  renderer.render(h(Policy, { ctx }), root)
  t.after(() => renderer.render(null, root))
  await settle()
  const all = (el = root) => [el, ...el.children.flatMap(all)]
  const find = label => all().find(el => el['aria-label'] === label) ?? all().find(el => el.text === label)
  const submit = async label => { find(label).parent.onSubmit({ preventDefault() {} }); await settle() }
  const click = async label => { assert.equal(find(label).disabled, false); find(label).onClick(); await settle() }
  const change = async (label, value) => { find(label).onChange({ target: { value } }); await settle() }
  const input = async (label, value) => {
    find(label).parent.children[1].onInput({ target: { value, valueAsNumber: Number(value) } })
    await settle()
  }
  return { calls, controller, find, submit, click, change, input, text: () => all().map(n => n.text).join(' '),
    writes: () => calls.filter(([, o]) => o?.method) }
}

test('人工處理不受停用影響，四種模式、風險及路由使用政策版本', async t => {
  const ui = await mount(t, (path, o) => o ? {} : response(path))
  assert.match(ui.text(), /仍可人工處理/)
  assert.match(ui.text(), /已停用/)
  assert.match(ui.text(), /工作區已關閉/)
  for (const mode of ['observe', 'collaborative', 'controlled_repair', 'autonomous_repair']) {
    await ui.change('分析模式', mode)
    assert.equal(ui.find('分析模式').value, mode)
  }
  await ui.change('風險上限', 'R2')
  await ui.click('新增路由')
  await ui.submit('儲存分析政策')
  assert.equal(ui.writes().length, 0)
  await ui.input('Agent 定義 ID', definitionId)
  await ui.submit('儲存分析政策')
  const [[path, o]] = ui.writes()
  assert.equal(path, '/analysis-policy')
  assert.equal(o.method, 'PUT')
  assert.equal(o.match, '"v1"')
  assert.ok(o.key)
  assert.deepEqual(o.body, { ...policy, mode: 'autonomous_repair', maxRisk: 2,
    routes: [{ role: 'pm', definitionId, priority: 0, enabled: false }] })
})

test('切換角色後僅啟用已讀草稿，修改時禁止啟用', async t => {
  const ui = await mount(t, (path, o) => o ? {} : response(path))
  await ui.change('規則角色', 'rd')
  await ui.click('新增候選')
  assert.equal(ui.find('啟用草稿版 3').disabled, true)
  await ui.input('Agent 定義 ID', definitionId)
  await ui.submit('儲存規則草稿')
  const [[path, o]] = ui.writes()
  assert.equal(path, '/agent-rules')
  assert.equal(o.body.role, 'rd')
  assert.deepEqual(o.body.candidates[0].tools, ['read'])
  await ui.click('啟用草稿版 3')
  const [activate, options] = ui.writes()[1]
  assert.equal(activate, '/agent-rules/activate')
  assert.deepEqual(options.body, { role: 'rd', phase: 'rd', version: 3 })
  assert.equal(options.match, '"v1"')
  assert.notEqual(o.key, options.key)
})

test('預算接受 202，過期時重讀且不重送', async t => {
  const ui = await mount(t, (path, o) => {
    if (o) throw new ApiError(412)
    return response(path)
  })
  await ui.input('工作區 Token 上限', '65')
  await ui.submit('儲存預算')
  assert.equal(ui.writes().length, 1)
  const [[path, o]] = ui.writes()
  assert.equal(path, '/budget')
  assert.equal(o.expected, 202)
  assert.equal(o.body.maxTokens, 65)
  assert.equal(o.match, '"v1"')
  assert.match(ui.text(), /衝突，已重讀/)
  assert.equal(ui.find('工作區 Token 上限').parent.children[1].value, 20)
})

test('用量保留未知，游標編碼，撤權後清除所有區段', async t => {
  const ui = await mount(t, path => {
    if (path.includes('cursor=')) throw new ApiError(403)
    return response(path)
  })
  assert.match(ui.text(), /未知/)
  assert.ok(ui.text().includes(definitionId))
  await ui.click('下一頁用量')
  assert.equal(ui.calls.at(-1)[0], '/agent-usage?cursor=a%2Bb')
  assert.match(ui.text(), /無權/)
  assert.doesNotMatch(ui.text(), /執行 ID|分析政策|工作區預算/)
})

test('非管理員不讀取，離頁後禁止舊寫入', async t => {
  const denied = await mount(t, response, false)
  assert.equal(denied.calls.length, 0)
  const ui = await mount(t)
  const activate = ui.find('啟用草稿版 3').onClick
  ui.controller.abort()
  activate()
  await settle()
  assert.equal(ui.writes().length, 0)
  assert.doesNotMatch(ui.text(), /執行 ID/)
})

test('切換規則角色及修改候選後，舊啟用操作均失效', async t => {
  const ui = await mount(t)
  const oldRole = ui.find('啟用草稿版 3').onClick
  await ui.change('規則角色', 'qa')
  oldRole()
  const oldDraft = ui.find('啟用草稿版 3').onClick
  await ui.click('新增候選')
  oldDraft()
  assert.equal(ui.writes().length, 0)
})
