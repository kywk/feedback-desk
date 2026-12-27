import assert from 'node:assert/strict'
import { test } from 'node:test'
import { createHash } from 'node:crypto'
import { mediaType, uploadFiles, maxBytes } from './src/unified/upload.ts'

const png = Buffer.from('89504e470d0a1a0a', 'hex')
const file = new File([png], '貼圖.txt', { type: 'text/plain' })
const signal = new AbortController().signal
const attachmentId = crypto.randomUUID()
const start = { data: { attachmentId, uploadToken: 'synthetic', expiresAt: new Date(Date.now() + 900000).toISOString() }, etag: '"v1"' }
const put = { data: { attachmentId, state: 'pending' }, etag: '"v2"' }
const complete = { data: { attachmentId, state: 'available' }, etag: '"v3"' }

test('辨識內容，忽略副檔名與瀏覽器 MIME', () => {
  for (const [data, expected] of [
    [png, 'image/png'], [Buffer.from('ffd8ff', 'hex'), 'image/jpeg'],
    ['RIFF1234WEBPVP', 'image/webp'], [Buffer.from('1a45dfa3', 'hex'), 'video/webm'],
    [Buffer.from('000000146674797069736f6d000000006d703432', 'hex'), 'video/mp4'],
    ['%PDF-1.7', 'application/pdf'], ['PK\x03\x04', 'application/zip'],
    ['{"ok":true}', 'text/plain'], [' \n<ScRiPt>', 'text/html'], ['\0x', 'application/octet-stream'],
  ]) assert.equal(mediaType(new Uint8Array(Buffer.from(data)).buffer), expected)
})

test('三步上傳，PUT 與完成回應遺失分別重試，建單重送維持同一附件', async () => {
  const calls = []
  const replies = [start, null, put, null, complete]
  const request = async (path, options) => {
    calls.push({ path, ...options })
    const reply = replies.shift()
    if (!reply) throw new Error('lost')
    return reply
  }
  const send = () => uploadFiles(request, [file], signal)
  await assert.rejects(send, /lost/)
  await assert.rejects(send, /lost/)
  assert.deepEqual(await send(), [attachmentId])
  assert.deepEqual(await send(), [attachmentId])
  assert.equal(calls.length, 5)
  const [init, first, retry, finish, replay] = calls
  const digest = createHash('sha256').update(png).digest('hex')
  assert.equal(init.path, '/attachments')
  assert.deepEqual(init.body, { name: file.name, size: png.length, mediaType: 'image/png', digest })
  assert.equal(first.path, '/attachments/' + attachmentId + '/content')
  assert.equal(first.method, 'PUT')
  assert.equal(first.body, file)
  assert.equal(first.uploadToken, 'synthetic')
  assert.equal(first.match, start.etag)
  assert.deepEqual(first, retry)
  assert.equal(finish.path, '/attachments/' + attachmentId + '/complete')
  assert.equal(finish.method, 'POST')
  assert.deepEqual(finish.body, { digest })
  assert.equal(finish.uploadToken, undefined)
  assert.equal(finish.match, put.etag)
  assert.notEqual(first.key, finish.key)
  assert.deepEqual(finish, replay)
  assert.ok(calls.every(c => c.signal === signal))
})

test('空檔與過大檔整批拒收，取消後不再傳送，未驗證或錯單不得認領', async () => {
  const never = () => assert.fail('unexpected request')
  await assert.rejects(uploadFiles(never, [file, new File([], 'empty')], signal), { status: 400 })
  await assert.rejects(uploadFiles(never, [{ size: maxBytes + 1, name: 'large' }], signal), { status: 413 })
  const cancel = new AbortController()
  await assert.rejects(uploadFiles(async () => { cancel.abort(); return start }, [file], cancel.signal), { name: 'AbortError' })
  for (const bad of [{ state: 'quarantined' }, { state: 'failed' }, { attachmentId: crypto.randomUUID() }]) {
    const replies = [start, put, { data: { ...complete.data, ...bad } }]
    await assert.rejects(uploadFiles(async () => replies.shift(), [file], signal), { status: 422 })
  }
})
