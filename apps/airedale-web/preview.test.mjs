import test from 'node:test'
import assert from 'node:assert/strict'
import { build } from 'vite'
import {
  claim,
  current,
  lookup,
  pause,
  publish,
  reconcile,
  restart,
  resume,
  seed,
  stopReceipt,
  submit,
  supplement,
} from './src/preview/model.ts'

function fixture() {
  const s = seed('空白')
  const original = { summary: '測試工單', description: '原始說明' }
  const key = crypto.randomUUID()
  const t = submit(s, key, original, [])
  return { s, t, original, key }
}

test('E01 重送、重讀與領件，保留原文，舊版不可發布', () => {
  const { s, t, original, key } = fixture()
  assert.equal(submit(s, key, original, []), t)
  assert.throws(() => submit(s, key, { ...original, summary: '異動' }, []))
  assert.equal(s.cases.length, 1)
  assert.equal(t.tasks.length, 1)
  assert.equal(t.tasks[0].state, 'queued')
  assert.equal(publish(s, t, current(t)), false)
  assert.ok(claim(s, t))
  const snapshot = JSON.parse(JSON.stringify(s))
  const item = snapshot.cases[0]
  assert.equal(item.tasks[0].executionConfirmed, true)
  assert.ok(publish(snapshot, item, current(item), true))
  assert.equal(item.progress, 'waiting_input')
  const version = current(item)
  supplement(snapshot, item, '已補充')
  assert.ok(claim(snapshot, item))
  assert.equal(publish(snapshot, item, version), false)
  assert.ok(publish(snapshot, item, current(item)))
  assert.deepEqual(item.original, original)
  assert.equal(item.classification.priority, 'P1')
  assert.equal(item.timeline.length, 2)
})

test('公開憑證只讀單一報案，失權、過期與跨單均拒絕', () => {
  const { s, t, original } = fixture()
  const guest = submit(s, crypto.randomUUID(), original, [], true)
  const token = guest.receipt.ticketToken
  assert.equal(lookup(s, guest.displayKey, token), guest)
  assert.ok(!lookup(s, t.displayKey, token))
  assert.ok(!lookup(s, guest.displayKey, ''))
  s.access = false
  assert.ok(!lookup(s, guest.displayKey, token))
  s.access = true
  guest.receipt.expiresAt = new Date(0).toISOString()
  assert.ok(!lookup(s, guest.displayKey, token))
})

test('E06 先封鎖再取消，停止失聯、撤權與停用 AI 均不得派工', () => {
  const { s, t } = fixture()
  claim(s, t)
  const v = current(t)
  pause(t, 'awaiting_human')
  assert.deepEqual(t.log.slice(-2), ['已封鎖寫入及新派工', '已請求停止'])
  assert.equal(t.tasks[0].state, 'stopping')
  assert.equal(publish(s, t, v), false)
  pause(t, 'manual_takeover')
  assert.equal(resume(s, t), false)
  restart(t, 'stopping')
  stopReceipt(t)
  assert.equal(t.tasks[0].state, 'reconciling')
  assert.equal(resume(s, t), false)
  reconcile(t)
  assert.ok(t.tasks[0].stopReceiptId && t.tasks[0].releaseReceiptId)
  s.access = false
  assert.equal(resume(s, t), false)
  s.access = true
  s.ai = false
  assert.equal(resume(s, t), false)
  s.ai = true
  assert.ok(resume(s, t))
  assert.ok(claim(s, t))
  assert.equal(publish(s, t, v), false)
  assert.equal(t.publishedSummary, undefined)
})

for (const phase of ['claimed', 'sent_unknown', 'stopping', 'committed_unacked']) {
  test('E12 重啟 · ' + phase, () => {
    const { s, t } = fixture()
    claim(s, t)
    if (phase === 'stopping') pause(t, 'manual_takeover')
    if (phase === 'committed_unacked') publish(s, t, current(t), true)
    const task = structuredClone(t.tasks[0])
    const messages = structuredClone(t.timeline)
    restart(t, phase)
    assert.equal(t.recovery.retryAllowed, false)
    assert.equal(resume(s, t), false)
    assert.equal(publish(s, t, current(t)), false)
    reconcile(t)
    const once = structuredClone(t)
    reconcile(t)
    assert.deepEqual(t, once)
    assert.equal(t.tasks.length, 1)
    assert.deepEqual(t.timeline, messages)
    if (phase === 'committed_unacked') assert.deepEqual(t.tasks[0], task)
    else assert.ok(t.tasks[0].stopReceiptId)
    t.blockedVersion = true
    assert.equal(claim(s, t), false)
    assert.equal(resume(s, t), false)
  })
}

test('Vite 預覽及正式模組分離，正式輸出不含情境或切換入口', async () => {
  for (const preview of [false, true]) {
    const result = await build({
      logLevel: 'silent',
      // Exclude Vite's modulepreload fetch so any transport below belongs to the app.
      build: { write: false, modulePreload: { polyfill: false }, ...(preview ? { rolldownOptions: { input: 'preview.html' } } : {}) },
    })
    const files = result.output
    const chunks = files.filter((f) => f.type === 'chunk')
    const modules = chunks.flatMap((c) => Object.keys(c.modules))
    assert.equal(
      files.some((f) => f.fileName === 'preview.html'),
      preview,
    )
    assert.equal(
      modules.some((m) => m.includes('/src/preview/')),
      preview,
    )
    // Desk shares ApiError and UUID checks. Only the release may contain the HTTP client.
    const code = chunks.map(c => c.code).join('\n')
    assert.equal(code.includes('/api/v1'), !preview)
    assert.equal(code.includes('Idempotency-Key'), !preview)
    assert.equal(/\bfetch\s*\(/.test(code), !preview)
    if (preview) {
      assert.doesNotMatch(code, /XMLHttpRequest|WebSocket|EventSource|sendBeacon/)
      assert.match(files.find(f => f.fileName === 'preview.html').source, /connect-src 'none'/)
    } else assert.ok(modules.some(m => m.endsWith('/src/unified/api.ts')))
    assert.equal(
      chunks.some((c) => /airedale\.preview|模擬撤權|合成預覽|晨光實驗室|遠山設計|合成檔名/.test(c.code)),
      preview,
    )
  }
})

test('Vue 合成情境皆可獨立重置及渲染', async (t) => {
  const { createServer } = await import('vite')
  const { renderToString } = await import('vue/server-renderer')
  const { h } = await import('vue')
  const server = await createServer({
    server: { middlewareMode: true, hmr: false, watch: null },
    logLevel: 'silent',
  })
  t.after(async () => {
    await server.close()
  })
  const store = new Map()
  const globals = {
    sessionStorage: { getItem: (k) => store.get(k), setItem: (k, v) => store.set(k, v) },
    matchMedia: () => ({ matches: false }),
  }
  for (const [name, value] of Object.entries(globals)) {
    const descriptor = Object.getOwnPropertyDescriptor(globalThis, name)
    Object.defineProperty(globalThis, name, { value, configurable: true })
    t.after(() => (descriptor ? Object.defineProperty(globalThis, name, descriptor) : delete globalThis[name]))
  }
  const { Preview, reset } = await server.ssrLoadModule('/src/preview/app.ts')
  const labels = [
    '登入 Airedale',
    '待補件與待驗收',
    '問題描述',
    '無法下載電子收據',
    '搜尋單號或標題',
    '覆寫優先度',
    '退回方案',
    '已送未回重啟',
    '停用 AI',
    '確認候選',
    '決策演練',
  ]
  for (const [index, label] of labels.entries()) {
    reset(index)
    const html = await renderToString(h(Preview))
    assert.ok(html.includes(label), label)
    if (index < 4) assert.doesNotMatch(html, /內部討論|內部草稿/)
    if (index === 0) assert.doesNotMatch(html, /主導覽/)
  }
})

test('來源修訂後即使重讀目前版本，也不能套用舊領件結果', () => {
  const { s, t } = fixture()
  claim(s, t)
  t.sourceRevision = '2'
  assert.equal(publish(s, t, current(t)), false)
  assert.equal(t.publishedSummary, undefined)
})

test('停用 AI 可受理及人工接手，結案後不得再派', () => {
  const s = seed('燈塔')
  s.ai = false
  const t = submit(s, crypto.randomUUID(), { summary: '合成', description: '人工處理' }, [])
  assert.equal(t.tasks.length, 0)
  pause(t, 'manual_takeover')
  supplement(s, t, '補件')
  assert.equal(t.timeline.length, 1)
  assert.equal(resume(s, t), false)
  t.sourceState = 'closed'
  s.ai = true
  assert.equal(resume(s, t), false)
  assert.equal(t.tasks.length, 0)
})
