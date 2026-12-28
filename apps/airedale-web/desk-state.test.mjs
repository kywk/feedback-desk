import test from 'node:test'
import assert from 'node:assert/strict'

const ticketId = crypto.randomUUID()
const row = { ticketId, summary: '測試', description: '內容', unread: true, latestActivityAt: '2026-01-01T00:00:00Z' }

test('相簿共用觀察器，接近畫面只載入一次，移除後忽略已排程的通知', async () => {
  const { observeAlbum } = await import('./src/album-visibility.ts')
  const first = {}, last = {}
  const watching = new Set()
  let notify
  const calls = []
  class Observer {
    constructor(callback) { assert.equal(notify, undefined); notify = callback }
    observe(target) { watching.add(target) }
    unobserve(target) { watching.delete(target) }
  }
  const watch = observeAlbum(Observer)
  const stop = watch(first, () => calls.push('first'))
  const cancel = watch(last, () => calls.push('last'))
  assert.equal(watching.size, 2)
  notify([{ target: first, isIntersecting: false }])
  assert.deepEqual(calls, [])
  cancel()
  const entries = [first, last].map(target => ({ target, isIntersecting: true }))
  notify(entries)
  notify(entries)
  stop()
  assert.equal(watching.size, 0)
  assert.deepEqual(calls, ['first'])
})

test('瀏覽器沒有可視範圍觀察器時仍會載入相簿', async () => {
  const { observeAlbum } = await import('./src/album-visibility.ts')
  let calls = 0
  const stop = observeAlbum(undefined)({}, () => calls++)
  stop()
  assert.equal(calls, 1)
})

test('翻頁只替換目前頁，重試保留位置，返回重查並更新後續游標', async () => {
  const { useTicketPages } = await import('./src/ticket-pages.ts')
  const cursors = []
  const replies = [
    { items: [row], nextCursor: 'second' }, Error('offline'),
    { items: [{ ticketId: 'two' }], nextCursor: 'third' },
    { items: [], nextCursor: null },
    { items: [{ ticketId: 'changed' }], nextCursor: 'new' },
    { items: [row], nextCursor: null },
  ]
  const pages = useTicketPages(async cursor => {
    cursors.push(cursor)
    const reply = replies.shift()
    if (reply instanceof Error) throw reply
    return reply
  })
  await pages.first()
  await assert.rejects(pages.next(), /offline/)
  assert.equal(pages.number.value, 1)
  assert.deepEqual(pages.rows.value, [row])
  await pages.next()
  assert.deepEqual(pages.rows.value, [{ ticketId: 'two' }])
  await pages.next()
  assert.equal(pages.number.value, 3)
  assert.deepEqual(pages.rows.value, [])
  assert.equal(pages.hasNext.value, false)
  await pages.previous()
  assert.equal(pages.number.value, 2)
  assert.equal(pages.rows.value[0].ticketId, 'changed')
  await pages.next()
  assert.deepEqual(cursors, [null, 'second', 'second', 'third', 'second', 'new'])
})

test('拒絕循環游標，清空後丟棄未完成的舊頁回應', async () => {
  const { useTicketPages } = await import('./src/ticket-pages.ts')
  const delayed = Promise.withResolvers()
  const replies = [
    { items: [row], nextCursor: 'a' }, { items: [], nextCursor: 'b' },
    { items: [], nextCursor: 'a' }, { items: [], nextCursor: '' }, delayed.promise,
  ]
  const pages = useTicketPages(async () => replies.shift())
  await pages.first()
  await pages.next()
  await assert.rejects(pages.next(), { status: 503 })
  await assert.rejects(pages.next(), { status: 503 })
  assert.equal(pages.number.value, 2)
  const loading = pages.next()
  pages.clear()
  delayed.resolve({ items: [row], nextCursor: 'late' })
  await loading
  assert.deepEqual(pages.rows.value, [])
  assert.equal(pages.number.value, 1)
  assert.equal(pages.hasNext.value, false)
})

test('時間以本機時區顯示到分鐘，無效值不中斷畫面', async () => {
  const { time } = await import('./src/unified/controls.ts')
  assert.equal(time(new Date(2026, 11, 29, 0, 5).toISOString()).replace(/\s+/g, ' '), '2026/12/29 00:05')
  assert.equal(time(''), '時間不明')
})
