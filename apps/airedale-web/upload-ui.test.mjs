import assert from 'node:assert/strict'
import { registerHooks } from 'node:module'
import { setImmediate } from 'node:timers/promises'
import { test } from 'node:test'
import { createRenderer, h, markRaw, ref } from 'vue'
import { ApiError } from './src/unified/api.ts'

const hooks = registerHooks({
  load(url, context, next) {
    if (url.endsWith('.css')) return { format: 'module', source: '', shortCircuit: true }
    return next(url, context)
  },
})
const { UploadPicker } = await import('./src/unified/upload-picker.ts')
const { Album } = await import('./src/unified/album.ts')
hooks.deregister()

// Minimal Vue host for component events and object URL lifecycle. Layout and
// native dialog interaction belong to the browser suite.
function mount(t, render) {
  const form = new EventTarget()
  const root = { children: [] }
  const renderer = createRenderer({
    createElement: tag => markRaw({ tag, children: [], form, focus() {},
      showModal() { this.open = true }, close() { this.open = false } }),
    createComment: () => ({}), createText: text => ({ text }),
    setText(el, text) { el.text = text },
    setElementText(el, text) { el.text = text; el.children = [] },
    patchProp(el, key, _, value) { el[key] = value },
    insert(el, parent, before) {
      el.parent = parent
      parent.children.splice(before ? parent.children.indexOf(before) : parent.children.length, 0, el)
    },
    remove(el) { el.parent.children.splice(el.parent.children.indexOf(el), 1) },
    parentNode: el => el.parent,
    nextSibling: el => el.parent.children[el.parent.children.indexOf(el) + 1],
  })
  const app = renderer.createApp({ render })
  app.mount(root)
  t.after(() => app.unmount())
  const walk = el => [el, ...(el.children ?? []).flatMap(walk)]
  return { form, all: tag => walk(root).filter(el => el.tag === tag) }
}

test('貼圖及拖放保留文字貼上、移除不送出、停用時不收件', async t => {
  const files = ref([]), disabled = ref(false)
  const { form, all } = mount(t, () => h(UploadPicker, {
    files: files.value, disabled: disabled.value, onChange: list => { files.value = list },
  }))
  const file = new File([Buffer.from('89504e470d0a1a0a', 'hex')], '貼圖.png')
  const paste = items => form.dispatchEvent(Object.assign(new Event('paste', { cancelable: true }),
    { clipboardData: { files: items } }))
  assert.equal(paste([]), true)
  assert.equal(paste([file]), false)
  await setImmediate()
  const src = all('img')[0].src
  assert.ok(URL.canParse(src))
  const remove = all('button')[0]
  assert.equal(remove.type, 'button')
  remove.onClick()
  await setImmediate()
  assert.equal(files.value.length, 0)
  await assert.rejects(fetch(src))
  form.dispatchEvent(Object.assign(new Event('drop'), { dataTransfer: { types: ['Files'], files: [file] } }))
  await setImmediate()
  assert.equal(files.value.length, 1)
  disabled.value = true
  await setImmediate()
  paste([file])
  assert.equal(files.value.length, 1)
})

test('限單相簿排除內部與草稿，撤回後再次下載拒讀並清除縮圖與預覽', async t => {
  const ticketId = crypto.randomUUID()
  const item = { attachmentId: crypto.randomUUID(), visibility: 'public', name: '截圖', mediaType: 'image/png' }
  const base = '/tickets/' + ticketId + '/attachments'
  let reads = 0
  const request = async path => {
    if (path === base) return { data: { items: [{ ...item, visibility: 'internal' }, { ...item, draftId: crypto.randomUUID() }], nextCursor: 'next' } }
    if (path === base + '?cursor=next') return { data: { items: [item] } }
    assert.equal(path, base + '/' + item.attachmentId)
    if (++reads === 3) throw new ApiError(404)
    return { data: new Blob(['sample']) }
  }
  const signal = new AbortController().signal
  const { all } = mount(t, () => h(Album, { request, signal, ticketId }))
  await setImmediate()
  assert.equal(all('button').filter(b => b.title).length, 1)
  all('button')[0].onClick({ currentTarget: all('button')[0] })
  await setImmediate()
  const urls = all('img').map(img => img.src)
  assert.equal(urls.length, 2)
  await all('button').find(b => b.text === '下載附件').onClick()
  await setImmediate()
  assert.equal(reads, 3)
  assert.equal(all('dialog')[0].open, false)
  assert.equal(all('button').length, 0)
  assert.equal(all('img').length, 0)
  for (const src of urls) await assert.rejects(fetch(src))
})
