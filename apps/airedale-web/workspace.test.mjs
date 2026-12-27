import test from 'node:test'
import assert from 'node:assert/strict'
import { registerHooks } from 'node:module'
import { setImmediate as settle } from 'node:timers/promises'
import { createRenderer, h } from 'vue'
import { ApiError } from './src/unified/api.ts'
import { reporting, update } from './src/unified/workspace-fields.ts'
import { templateInput } from './src/unified/workspace-template.ts'

const hook = registerHooks({
  load(url, ctx, next) {
    return url.endsWith('/workspace.css') ? { format: 'module', source: '', shortCircuit: true } : next(url, ctx)
  },
})
const { Workspace, WorkspaceSetup } = await import('./src/unified/workspace.ts')
hook.deregister()

const id = () => crypto.randomUUID()
const organizationId = id(), workspaceId = id()
const org = { organizationId, name: '合成組織', slug: 'demo', state: 'active' }
const workspace = { organizationId, workspaceId, name: '合成工作區', slug: 'lab', state: 'active',
  roles: ['workspace_admin'], missing: ['credentials', 'verification'] }
const template = { name: '合成範本', role0: 'qa', mode0: 'external_a2a', minimumConfidence: '0.9',
  riskCeiling: 'low', repair: 'proposal', mergeRequest: 'draft', repositorySelection: 'manual',
  analysisTriggers: 'manual', testCommands: 'make test' }
const product = '01912345-6789-7abc-8abc-123456789abc'
function data(fields) {
  const form = new FormData()
  for (const [k, v] of Object.entries(fields)) form.append(k, v)
  return form
}

test('public intake needs a product, reminders can be disabled, state changes require confirmation', () => {
  assert.throws(() => reporting(data({ publicReporting: 'on' })))
  assert.throws(() => reporting(data({ defaultProductId: id() })))
  assert.throws(() => reporting(data({}), { defaultProductId: product }))
  assert.throws(() => reporting(data({ reminderDays: '2,2' })))
  assert.throws(() => reporting(data({ expireAfterDays: '-1' })))
  assert.deepEqual(reporting(data({})).confirmationPolicy, { reminderDays: [], expireAfterDays: null })
  assert.throws(() => update(data({ name: 'new', changeState: 'on' }), org))
  assert.deepEqual(update(data({ name: 'new', changeState: 'on', confirm: 'demo' }), org), { name: 'new', state: 'disabled' })
})

test('portable defaults reject arbitrary commands, duplicate routes and exclude grant fields', () => {
  const result = templateInput(data({ ...template, grants: 'hidden', members: 'hidden', credentials: 'hidden' }))
  assert.equal(JSON.stringify(result).includes('hidden'), false)
  assert.equal(Object.keys(result.defaults).length, 10)
  for (const invalid of [{ role1: 'qa', mode1: 'external_a2a' }, { minimumConfidence: '1.2' },
    { buildCommands: 'make build && echo bad' }, { repair: 'automatic' }])
    assert.throws(() => templateInput(data({ ...template, ...invalid })))
})

async function mount(t, options = {}) {
  const make = text => ({ text, children: [], props: {} })
  const root = make('')
  const host = createRenderer({
    createElement: tag => ({ ...make(''), tag }), createText: make, createComment: () => make(''),
    setText(el, text) { el.text = text }, setElementText(el, text) { el.text = text; el.children = [] },
    patchProp(el, key, _, value) { el.props[key] = value },
    insert(el, parent, before) {
      el.parent = parent
      parent.children.splice(before ? parent.children.indexOf(before) : parent.children.length, 0, el)
    },
    remove(el) { const list = el.parent.children; list.splice(list.indexOf(el), 1) },
    parentNode: el => el.parent,
    nextSibling(el) { const list = el.parent.children; return list[list.indexOf(el) + 1] },
  })
  const calls = [], controller = new AbortController()
  let refreshed = 0
  const request = scope => async (path, opts) => {
    calls.push({ scope, path, ...opts })
    if (opts.method) return options.write?.(opts) ?? { data: org }
    if (path === '/templates') return { data: { items: [], nextCursor: 'a+b' } }
    if (path === '/templates?cursor=a%2Bb') return { data: { items: [options.template].filter(Boolean), nextCursor: null } }
    if (scope === 'org') return { data: org, etag: '"org"' }
    return { data: options.read?.() ?? workspace, etag: '"space"' }
  }
  const ctx = {
    principal: { userId: id(), kind: 'human', organizationId, workspaceId, platformAdmin: false },
    signal: controller.signal, organization: org, orgAdmin: true, orgRequest: request('org'),
    platformRequest: request('platform'), refreshDirectory: () => refreshed++,
    ...(!options.setup && { page: 'settings', workspace, workspaceAdmin: true, request: request('space') }),
    ...options.ctx,
  }
  host.render(h(options.setup ? WorkspaceSetup : Workspace, { ctx }), root)
  t.after(() => host.render(null, root))
  await settle()
  const walk = el => [el, ...el.children.flatMap(walk)]
  const text = el => walk(el).map(n => n.text).join('')
  const form = title => walk(root).find(n => n.tag === 'form' && text(n).startsWith(title))
  const Native = globalThis.FormData
  t.mock.method(globalThis, 'FormData', function (fields) {
    const body = new Native()
    for (const [k, v] of Object.entries(fields)) body.append(k, v)
    return body
  })
  return {
    async replaceSession() {
      host.render(h(Workspace, { ctx: { ...ctx, signal: new AbortController().signal } }), root)
      await settle()
    },
    calls, controller, form, refreshed: () => refreshed, text: () => text(root),
    async select(id) {
      walk(root).find(n => n.props.name === 'templateId').props.onChange({ target: { value: id } })
      await settle()
    },
    async submit(title, fields) {
      const node = typeof title === 'string' ? form(title) : title
      await node.props.onSubmit({ currentTarget: fields, preventDefault() {} })
      await settle()
    },
  }
}

test('platform bootstrap without membership and versioned organization update', async t => {
  const principal = { kind: 'human', userId: id(), platformAdmin: true }
  const ui = await mount(t, { setup: true, ctx: { principal, orgAdmin: false } })
  assert.equal(ui.form('建立工作區'), undefined)
  assert.ok(ui.form('建立組織'))
  await ui.submit('修改組織', { name: 'new' })
  assert.equal(ui.calls.at(-1).match, '"org"')
  assert.equal(ui.calls.at(-1).scope, 'org')
  assert.equal(ui.refreshed(), 1)
})

test('first organization is created without a selected organization', async t => {
  const ui = await mount(t, { setup: true, ctx: { organization: undefined, orgAdmin: false,
    principal: { kind: 'human', userId: id(), platformAdmin: true } } })
  await ui.submit('建立組織', { name: 'Demo', slug: 'demo' })
  assert.equal(ui.calls.length, 1)
  assert.equal(ui.calls[0].path, '/organizations')
  assert.equal(ui.calls[0].scope, 'platform')
})

test('organization admin applies an exact paginated template only on creation', async t => {
  const templateId = id()
  const ui = await mount(t, { setup: true, template: { ...templateInput(data(template)), templateId, version: 2 } })
  await ui.select(templateId)
  assert.match(ui.text(), /最低信心值 0.9/)
  await ui.submit('建立工作區', { name: 'Demo', slug: 'demo', templateId, publicReporting: 'on', defaultProductId: product })
  const write = ui.calls.at(-1)
  assert.equal(write.path, '/workspaces')
  assert.equal(write.scope, 'org')
  assert.equal(write.body.templateId, templateId)
  assert.equal(write.body.defaultProductId, product)
  assert.equal(write.body.publicReporting, true)
  assert.equal(ui.refreshed(), 1)
})

test('workspace administrator can publish but cannot update workspace without organization role', async t => {
  const ui = await mount(t, { ctx: { orgAdmin: false },
    write: () => ({ data: { templateId: id(), name: 'Demo', version: 3 } }) })
  assert.equal(ui.form('修改工作區'), undefined)
  assert.match(ui.text(), /公告功能尚未開放/)
  await ui.submit('建立範本', template)
  assert.match(ui.text(), /第 3 版/)
  assert.deepEqual(ui.calls.map(c => c.path), ['', '/templates', ''])
  assert.ok(ui.calls.every(c => c.scope === 'space'))
})

test('system allows org-only workspace update and rejects stale forms after 412', async t => {
  const ui = await mount(t, { ctx: { page: 'system', workspaceAdmin: false },
    read: () => ({ ...workspace, roles: ['developer'] }), write() { throw new ApiError(412) } })
  const original = ui.form('修改工作區')
  assert.equal(ui.form('建立範本'), undefined)
  await ui.submit(original, { name: 'Demo', reminderDays: '3，7', expireAfterDays: '14', autoTriage: 'on' })
  assert.match(ui.text(), /已重讀/)
  await ui.submit(original, { name: 'stale' })
  const writes = ui.calls.filter(c => c.method)
  assert.equal(writes.length, 1)
  assert.equal(writes[0].match, '"space"')
  assert.equal(writes[0].method, 'PUT')
  assert.deepEqual(writes[0].body.confirmationPolicy, { reminderDays: [3, 7], expireAfterDays: 14 })
  assert.equal(ui.calls.filter(c => !c.method && c.scope === 'space').length, 2)
})

test('switch aborts old forms and hides the previous workspace', async t => {
  const ui = await mount(t)
  const old = ui.form('修改工作區')
  ui.controller.abort()
  await ui.submit(old, { name: 'stale' })
  assert.equal(ui.text(), '')
  assert.equal(ui.calls.length, 1)
})

test('wrong workspace response never enters the editor', async t => {
  const ui = await mount(t, { read: () => ({ ...workspace, workspaceId: id() }) })
  assert.doesNotMatch(ui.text(), /合成工作區|建立範本/)
})

test('revocation clears data and all actions', async t => {
  const ui = await mount(t, { write() { throw new ApiError(403) } })
  await ui.submit('修改工作區', { name: 'Demo' })
  assert.doesNotMatch(ui.text(), /合成工作區|建立範本|修改工作區/)
})

test('a new session in the same workspace reads again and cancels the previous editor', async t => {
  const ui = await mount(t)
  const previous = ui.form('修改工作區')
  await ui.replaceSession()
  assert.equal(ui.calls[0].signal.aborted, true)
  assert.notEqual(ui.form('修改工作區'), previous)
  await ui.submit(previous, { name: 'stale' })
  assert.deepEqual(ui.calls.map(c => c.method ?? 'GET'), ['GET', 'GET'])
})

test('non-admin settings cannot issue requests or render workspace controls', async t => {
  const ui = await mount(t, { ctx: { orgAdmin: false, workspaceAdmin: false } })
  assert.equal(ui.text(), '')
  assert.deepEqual(ui.calls, [])
})
