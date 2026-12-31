import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, readdirSync } from 'node:fs'
import { createRenderer, h, nextTick } from 'vue'
import { count, dates, list, locale, messages, note } from './src/locale.ts'
import { mark, time } from './src/unified/controls.ts'
import { meterItem, taskItem } from './src/unified/monitor-data.ts'
import { creation, FieldError } from './src/unified/workspace-fields.ts'
import { templateFields } from './src/unified/workspace-template.ts'

const han = /[\u3000-\u303f\u4e00-\u9fff\uff00-\uffef]/
const folder = new URL('./src/locales/', import.meta.url)
const english = run => { locale.value = 'en'; try { return run() } finally { locale.value = 'zh-TW' } }

test('兩種語言鍵值相同且皆有內容，英文不殘留中文', async () => {
  // The stored title prefix is data. The hint quotes it as it is.
  const quoted = '【文件與規格】'
  // The first navigation group has no heading.
  const blank = ['navigation.ts sections.start']
  function check(place, zh, en) {
    assert.equal(typeof en, typeof zh, place)
    if (typeof zh === 'function') {
      assert.doesNotMatch(String(en).replaceAll(quoted, ''), han, place)
      return assert.ok(zh.length >= en.length, place)
    }
    if (typeof zh === 'string') {
      assert.equal(!zh || !en, blank.includes(place), place)
      return assert.doesNotMatch(en.replaceAll(quoted, ''), han, place)
    }
    assert.deepEqual(Object.keys(en), Object.keys(zh), place)
    for (const key of Object.keys(zh)) check(place + '.' + key, zh[key], en[key])
  }
  const files = readdirSync(folder)
  assert.ok(files.length > 40)
  for (const file of files) for (const [name, table] of Object.entries(await import(new URL(file, folder))))
    check(file + ' ' + name, { ...table }, english(() => ({ ...table })))
})

test('介面文字只寫在對照表', () => {
  const data = new Set([
    "'【文件與規格】'", // Stored in the title of a document.
    "'繁體中文'", // Each language keeps its own name.
    "'核對來源原單的公開留言'", // Audit reason sent to the API.
    "'、'", // locale.ts joins names with it.
  ])
  const root = new URL('./src/', import.meta.url)
  for (const file of readdirSync(root, { recursive: true })) {
    // Synthetic cases stay Chinese. The browser test covers the preview around them.
    if (!file.endsWith('.ts') || /^(locales|preview)\//.test(file)) continue
    const code = readFileSync(new URL(file, root), 'utf8').replace(/^\s*\/\/.*$/gm, '').replace(/\/[^/\n]*[，][^/\n]*\/[a-z]*/g, '')
    for (const [text] of code.matchAll(/'[^'\n]*'|`[^`]*`|"[^"\n]*"/g))
      if (han.test(text)) assert.ok(data.has(text), file + ' ' + text)
  }
})

test('切換語言後，已保留的訊息、狀態與資料列改用新語言', () => {
  const copy = messages({ saved: '已儲存' }, { saved: 'Saved' })
  const message = note(() => copy.saved)
  const state = mark('check', () => copy.saved)
  const task = taskItem({ taskId: crypto.randomUUID(), ticketId: crypto.randomUUID(), round: 1, attempt: 2, status: { state: 'queued', dispatchedAt: '2026-01-01T00:00:00Z' } })
  const cost = meterItem({ trial: true, unit: 'cost', quality: 'measured', amount: 12, currency: 'USD', source: 'managed', attemptId: crypto.randomUUID() })
  const words = () => [message.value, state.text, task.state.text, task.detail[0](), cost.title()]
  assert.deepEqual(words(), ['已儲存', '已儲存', '排隊中', '第 1 輪 · 第 2 次嘗試', '試跑 · 成本 12 USD'])
  assert.deepEqual(english(words), ['Saved', 'Saved', 'Queued', 'Round 1 · Attempt 2', 'Trial · Cost 12 USD'])
  assert.deepEqual(words()[0], '已儲存')
})

test('日期、列舉與單複數依語言，時區與時刻不變', () => {
  const at = '2026-03-04T05:06:07Z', hour = String(new Date(at).getHours()).padStart(2, '0')
  assert.match(time(at), /^2026\/03\/0[345]/)
  assert.match(english(() => time(at)), /^03\/0[345]\/2026/)
  for (const text of [time(at), english(() => time(at))]) assert.ok(text.includes(hour + ':'), text)
  assert.equal(time(''), '時間不明')
  assert.equal(english(() => time('')), 'Unknown time')
  assert.equal(list(['甲', '乙']), '甲、乙')
  assert.equal(english(() => list(['A', 'B'])), 'A, B')
  assert.deepEqual([0, 1, 2].map(n => count(n, 'ticket')), ['0 tickets', '1 ticket', '2 tickets'])
  assert.equal(english(() => dates({ month: 'long', timeZone: 'UTC' })(new Date(at))), 'March')
})

test('送往後端的值與選項值不隨語言改變', () => {
  const values = nodes => [nodes].flat(9).flatMap(node => node && typeof node === 'object'
    ? [[node.type, node.props?.name, node.props?.value], ...values(node.children ?? [])] : [])
  const template = values(templateFields())
  assert.ok(template.some(([, , value]) => value === 'hosted_llm'))
  assert.deepEqual(english(() => values(templateFields())), template)
  const form = new FormData()
  form.set('slug', 'demo'); form.set('name', 'Demo')
  assert.deepEqual(english(() => creation(form)), { name: 'Demo', slug: 'demo' })
  form.set('slug', 'X')
  assert.throws(() => creation(form), error => error instanceof FieldError &&
    han.test(error.text()) && !han.test(english(error.text)))
})

test('切換語言只更新文字，不重建元件', async t => {
  const make = tag => ({ tag, children: [], text: '' })
  const root = make('root')
  const { render } = createRenderer({
    createElement: make, createText: text => ({ ...make(), text }), createComment: () => make(), patchProp() {},
    setText(el, text) { el.text = text }, setElementText(el, text) { el.text = text },
    insert(el, parent) { parent.children.push(el) }, remove() {}, parentNode: () => root, nextSibling: () => null,
  })
  const copy = messages({ name: '名稱' }, { name: 'Name' })
  render(h({ render: () => h('label', [copy.name, h('input')]) }), root)
  t.after(() => { locale.value = 'zh-TW'; render(null, root) })
  const [label, input] = root.children[0].children
  assert.equal(label.text, '名稱')
  locale.value = 'en'
  await nextTick()
  assert.equal(label.text, 'Name')
  assert.equal(root.children[0].children[1], input)
})
