import test from 'node:test'
import assert from 'node:assert/strict'
import { registerHooks } from 'node:module'
import { setImmediate as settle } from 'node:timers/promises'
import { createRenderer, h } from 'vue'
import { ApiError } from './src/unified/api.ts'

const css = registerHooks({
  load(url, ctx, next) {
    return url.endsWith('/vault.css') ? { format: 'module', source: '', shortCircuit: true } : next(url, ctx)
  },
})
const { Vault } = await import('./src/unified/vault.ts')
css.deregister()

const secret = { secretId: crypto.randomUUID(), provider: 'builtin', keyVersion: 's1' }
const result = data => ({ data, etag: '"rev1"' })
const page = (items, nextCursor = null) => result({ items, nextCursor })

async function mount(t, handler, orgAdmin = true, platformAdmin = false) {
  const make = text => ({ text, children: [], props: {} })
  const root = make('')
  const host = createRenderer({
    createElement: tag => ({ ...make(''), tag, focus() {} }), createText: make, createComment: () => make(''),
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
  const controller = new AbortController()
  const calls = []
  const request = kind => async (path, options) => {
    calls.push({ kind, path, ...options })
    return handler(path, options)
  }
  const ctx = {
    principal: { userId: crypto.randomUUID(), kind: 'human', platformAdmin },
    organization: { organizationId: crypto.randomUUID(), name: '合成組織', state: 'active' },
    workspace: { workspaceId: crypto.randomUUID(), state: 'active' },
    signal: controller.signal, orgAdmin, orgRequest: request('org'), platformRequest: request('platform'),
  }
  host.render(h(Vault, { ctx }), root)
  t.after(() => host.render(null, root))
  await settle()
  const walk = el => [el, ...el.children.flatMap(walk)]
  const find = tag => walk(root).find(el => el.tag === tag)
  return {
    calls, controller, text: () => walk(root).map(el => el.text).join(''),
    async click(label) {
      const el = walk(root).find(el => el.tag === 'button' && el.text === label)
      assert.ok(el, label)
      el.props.onClick()
      await settle()
    },
    fill(value) {
      const input = find('input')
      input.value = value
      const check = walk(root).find(el => el.props.type === 'checkbox')
      const submit = find('form').props.onSubmit
      return { input, submit(allowed = true) { check.checked = allowed; submit({ preventDefault() {} }) } }
    },
  }
}

test('unauthorized users cannot read either scope', async t => {
  const v = await mount(t, null, false)
  assert.equal(v.calls.length, 0)
  assert.match(v.text(), /沒有 Vault/)
})

test('write-only creation requires confirmation, consumes once, and keeps pagination unique', async t => {
  const v = await mount(t, (path, options) => options.method ? result(secret) :
    path === '/secrets' ? page([], 'a+b') : page([secret]))
  await v.click('新增內建秘密')
  const form = v.fill(' synthetic ')
  assert.equal(form.input.props.type, 'password')
  form.submit(false)
  assert.equal(v.calls.length, 1)
  form.submit()
  assert.equal(form.input.value, '')
  form.submit()
  await settle()
  assert.deepEqual(v.calls[1].body, { provider: 'builtin', value: ' synthetic ' })
  assert.equal(v.calls[1].method, 'POST')
  await v.click('載入更多')
  assert.deepEqual(v.calls.map(c => c.path), ['/secrets', '/secrets', '/secrets?cursor=a%2Bb'])
  assert.ok(v.calls.every(c => c.kind === 'org'))
  assert.equal(v.text().split('輪替秘密').length, 2)
  assert.doesNotMatch(v.text(), /synthetic|主版本/)
})

test('external rotation pins provider and detail ETag, clears stale data without replay', async t => {
  const row = { ...secret, provider: 'external' }
  const v = await mount(t, (path, options) => {
    if (options.method) throw new ApiError(412)
    return path === '/secrets' ? page([row]) : result(row)
  })
  await v.click('輪替秘密')
  assert.match(v.text(), /連線可能中斷/)
  const form = v.fill('demo/ref')
  form.submit()
  await settle()
  assert.equal(v.calls[2].path, '/secrets/' + secret.secretId + '/rotate')
  assert.deepEqual(v.calls[2].body, { provider: 'external', secretRef: 'demo/ref' })
  assert.equal(v.calls[2].match, '"rev1"')
  assert.equal(form.input.value, '')
  assert.match(v.text(), /重新讀取/)
  assert.ok(!v.text().includes(secret.secretId))
  assert.equal(v.calls.length, 3)
})

test('only platform requests for master, no raw key, fresh read after rotation', async t => {
  let version = 'v1'
  const v = await mount(t, (_, options) => {
    if (options.method) version = options.body.targetVersion
    return result({ keyVersion: version })
  }, false, true)
  await v.click('輪替主版本')
  assert.match(v.text(), /全平台/)
  v.fill('v1').submit()
  await settle()
  assert.equal(v.calls.length, 1)
  await v.click('輪替主版本')
  v.fill('v2').submit()
  await settle()
  assert.ok(v.calls.every(c => c.kind === 'platform'))
  assert.deepEqual(v.calls.map(c => c.path), ['/master-key', '/master-key/rotate', '/master-key'])
  assert.deepEqual(v.calls[1].body, { targetVersion: 'v2' })
  assert.equal(v.calls[1].match, '"rev1"')
  assert.match(v.text(), /目前主版本 v2/)
})

test('cancel and abort wipe detached fields and block old submit handlers', async t => {
  const v = await mount(t, () => page([secret]))
  await v.click('新增外部參照')
  const first = v.fill('demo/ref')
  await v.click('取消')
  assert.equal(first.input.value, '')
  await v.click('新增內建秘密')
  const second = v.fill('synthetic')
  v.controller.abort()
  assert.equal(second.input.value, '')
  second.submit()
  await settle()
  assert.equal(v.calls.length, 1)
  assert.equal(v.text(), '')
})

test('late detail and forbidden responses cannot restore metadata', async t => {
  for (const deny of [true, false]) {
    const pending = Promise.withResolvers()
    const v = await mount(t, path => path === '/secrets' ? page([secret]) : pending.promise)
    await v.click('輪替秘密')
    if (deny) pending.reject(new ApiError(403))
    else { v.controller.abort(); pending.resolve(result(secret)) }
    await settle()
    assert.doesNotMatch(v.text(), /輪替秘密|新秘密值/)
    assert.ok(!v.text().includes(secret.secretId))
  }
})

test('dual admin sees both scopes, missing detail ETag blocks rotation until reread', async t => {
  const v = await mount(t, path => {
    if (path === '/master-key') return result({ keyVersion: 'v1' })
    if (path === '/secrets') return page([secret])
    return { data: secret, etag: '' }
  }, true, true)
  assert.match(v.text(), /目前主版本 v1/)
  await v.click('輪替秘密')
  assert.doesNotMatch(v.text(), /新秘密值|輪替秘密/)
  assert.match(v.text(), /重新讀取/)
  await v.click('重新讀取')
  assert.deepEqual(v.calls.map(c => c.kind), ['org', 'platform', 'org', 'org', 'platform'])
  assert.ok(v.calls.every(c => !c.method))
})

test('invalid reference is cleared and never sent or echoed', async t => {
  const v = await mount(t, () => page([]))
  await v.click('新增外部參照')
  const form = v.fill('synthetic invalid')
  form.submit()
  await settle()
  assert.equal(form.input.value, '')
  assert.equal(v.calls.length, 1)
  assert.doesNotMatch(v.text(), /synthetic/)
})
