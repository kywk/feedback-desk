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
const { Knowledge, KnowledgeLinks } = await import('./src/unified/knowledge.ts')
hooks.deregister()

const ticketId = '01923456-0000-7000-8000-000000000001'
const other = '01923456-0000-7000-8000-000000000002'
const ticket = { ticketId, inputRevision: '1', sourceRevision: '2', displayKey: 'TEST-1' }
const entry = {
  knowledgeId: crypto.randomUUID(), title: '合成問題', body: '合成片段', sourceRefs: [ticketId, other],
  state: 'confirmed', revision: '3',
}
const candidate = { ...entry, state: 'candidate' }
const result = data => ({ data, etag: '"rev"' })

function mount(t, request, { page = 'knowledge', roles = ['reviewer'], host, kind = 'human' } = {}) {
  const node = (text = '') => ({ text, children: [] })
  const root = node(), events = [], calls = [], controller = new AbortController()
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
    principal: { kind }, workspace: { roles, state: 'active' }, signal: controller.signal, page,
    request(path, options) { calls.push([path, options]); return request(path, options) },
    go(...args) { events.push(args) },
  }
  const render = value => renderer.render(value ? h(KnowledgeLinks, {
    ctx, ticket: value, onDenied: () => events.push('denied'), onChanged: () => events.push('changed'),
  }) : h(Knowledge, { ctx }), root)
  render(host)
  t.after(() => renderer.render(null, root))
  const all = (el = root) => [el, ...el.children.flatMap(all)]
  const text = () => all().map(el => el.text || el.value || '').join(' ')
  const find = label => all().find(el => el.text === label)
  async function click(label) {
    const el = find(label)
    assert.ok(el && !el.disabled, label)
    el.onClick()
    await settle()
  }
  async function input(label, value) {
    const control = all().find(el => el.tag === 'label' && el.children[0].text.startsWith(label))
    control.children[1].onInput({ target: { value } })
    await settle()
  }
  async function search() {
    all().find(el => el.tag === 'form').onSubmit({ preventDefault() {} })
    await settle()
  }
  return { calls, events, controller, render, text, find, click, input, search }
}

test('文件依標題分類，保留搜尋字串及游標，版本變更時不顯示正文', async t => {
  const doc = { ...entry, title: '【文件與規格】操作' }
  const ui = mount(t, path => path.startsWith('/knowledge/') ? result({ ...doc, revision: '4' }) :
    result(path.includes('cursor=') ? { items: [doc] } : { items: [entry, { ...doc, state: 'candidate' }], nextCursor: 'a+b' }),
  { page: 'documents', roles: ['viewer'] })
  await ui.input('搜尋', 'a & b')
  await ui.search()
  assert.doesNotMatch(ui.text(), /合成問題|操作|合成片段|編修|送交/)
  await ui.click('下一頁')
  assert.equal(ui.calls[1][0], '/knowledge?limit=25&keyword=a+%26+b&cursor=a%2Bb')
  await ui.click(doc.title + ' · 版本 3')
  assert.match(ui.text(), /版本已失效/)
  assert.doesNotMatch(ui.text(), /合成片段/)
})

test('文件提案去重工單，重試沿用同一金鑰，回條不展示候選正文', async t => {
  let count = 0
  const ui = mount(t, () => {
    if (!count++) throw new ApiError(503)
    return result(candidate)
  }, { page: 'documents', roles: ['developer'] })
  await ui.input('標題', '合成文件')
  await ui.input('提案內容', '操作步驟')
  await ui.input('來源工單', 'https://invalid.example')
  assert.ok(ui.find('送交人工審查').disabled)
  await ui.input('來源工單', ticketId + '，' + ticketId + '\n' + other)
  await ui.click('送交人工審查')
  await ui.click('送交人工審查')
  const [path, options] = ui.calls[0]
  assert.equal(path, '/knowledge')
  assert.equal(options.expected, 202)
  assert.equal(options.method, 'POST')
  assert.deepEqual(options.body, { title: '【文件與規格】合成文件', body: '操作步驟', sourceRefs: [ticketId, other] })
  assert.ok(options.key && options.key === ui.calls[1][1].key)
  assert.match(ui.text(), /待人工審查/)
  assert.doesNotMatch(ui.text(), /合成片段|操作步驟|確認入庫/)
})

for (const [action, label] of [['confirm', '確認入庫'], ['reject', '拒絕'], ['edit', '送出修訂，重新待審']]) {
  test('人工審查綁定讀取版本與理由 ' + action, async t => {
    const ui = mount(t, (_, opt) => {
      if (opt.method === 'POST') throw new ApiError(412)
      return result(action === 'edit' ? entry : candidate)
    })
    await ui.input('知識 ID', entry.knowledgeId)
    await ui.click('讀取版本')
    if (action === 'edit') {
      await ui.click('編修')
      assert.equal(ui.find('確認入庫'), undefined)
      await ui.input('修訂內容', '新的內容')
    }
    assert.ok(ui.find(label).disabled)
    await ui.input('審查理由', '已核對')
    await ui.click(label)
    const [path, options] = ui.calls[1]
    assert.equal(path, '/knowledge/' + entry.knowledgeId + '/reviews')
    assert.equal(options.match, '"rev"')
    assert.deepEqual(options.body, { action, reason: '已核對', ...(action === 'edit' && { body: '新的內容' }) })
    assert.doesNotMatch(ui.text(), /合成片段|新的內容|確認入庫|已核對/)
    assert.match(ui.text(), /版本已失效/)
  })
}

test('逐單重驗，引用失權隱藏片段，只有目前工單失權才通知外層', async t => {
  let status = 0
  const ui = mount(t, path => {
    if (path === '/tickets/' + ticketId) {
      if (status === 403) throw new ApiError(status)
      return result(ticket)
    }
    if (status) throw new ApiError(status)
    if (path.includes('?')) return result({ items: [entry, { ...entry, title: '其他工單', sourceRefs: [other] }] })
    return result(entry)
  }, { host: ticket })
  await ui.search()
  assert.doesNotMatch(ui.text(), /其他工單|合成片段/)
  await ui.click('合成問題 · 版本 3')
  assert.match(ui.text(), /合成片段/)
  assert.doesNotMatch(ui.text(), /編修/)
  status = 404
  await ui.click('重新讀取')
  assert.doesNotMatch(ui.text(), /合成片段|合成問題/)
  assert.deepEqual(ui.events, [])
  status = 403
  await ui.search()
  assert.deepEqual(ui.events, ['denied'])
  assert.ok(ui.calls.every(([path, opt]) => !opt.body && !path.includes('合成')))
})

test('切換工單取消舊請求，延遲結果不得回填，過期輸入不得提案', async t => {
  const pending = Promise.withResolvers()
  const ui = mount(t, path => path.startsWith('/tickets/') ? result(ticket) : pending.promise,
    { host: ticket, roles: ['developer'] })
  await ui.search()
  ui.render({ ...ticket, inputRevision: '0' })
  pending.resolve(result({ items: [entry] }))
  await settle()
  assert.ok(ui.calls[1][1].signal.aborted)
  assert.doesNotMatch(ui.text(), /合成問題/)
  await ui.input('標題', '合成提案')
  await ui.input('提案內容', '未驗證')
  await ui.click('送交人工審查')
  assert.deepEqual(ui.events, ['changed'])
  assert.ok(ui.calls.every(([, opt]) => !opt.body))
})

test('缺少 ETag、拒絕終態不可寫入，工作階段終止清除內容', async t => {
  let reads = 0
  const ui = mount(t, () => reads++ ? result({ ...entry, state: 'rejected' }) : { data: candidate, etag: '' })
  await ui.input('知識 ID', entry.knowledgeId)
  await ui.click('讀取版本')
  assert.doesNotMatch(ui.text(), /編修|確認入庫/)
  await ui.click('重新讀取')
  assert.match(ui.text(), /已拒絕/)
  assert.doesNotMatch(ui.text(), /編修|確認入庫/)
  ui.controller.abort()
  await settle()
  assert.doesNotMatch(ui.text(), /合成片段|合成問題/)
})

test('工單提案只傳人工輸入與本單 ID，引用跳轉不帶正文', async t => {
  const ui = mount(t, (path, options) => {
    if (path.startsWith('/tickets/')) return result({ ...ticket, original: '不可複製' })
    if (options.method === 'POST') return result({ ...candidate, sourceRefs: [ticketId] })
    return result(path.includes('?') ? { items: [entry] } : entry)
  }, { host: ticket, roles: ['developer'] })
  await ui.input('標題', '人工提案')
  await ui.input('提案內容', '核准摘要')
  await ui.click('送交人工審查')
  assert.deepEqual(ui.calls[1][1].body, { title: '人工提案', body: '核准摘要', sourceRefs: [ticketId] })
  await ui.search()
  await ui.click('合成問題 · 版本 3')
  await ui.click(other)
  assert.deepEqual(ui.events, [['tickets', undefined, other]])
  assert.doesNotMatch(ui.text(), /合成片段/)
})
