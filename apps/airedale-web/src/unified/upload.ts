import { ApiError, id, type Schema } from './api.ts'
import type { WorkspaceRequest } from './intake.ts'

export const maxBytes = 32 * 1024 * 1024
export const image = /^image\/(png|jpeg|gif|webp|bmp)$/
export const video = /^video\/(mp4|webm)$/

// Match the server's DetectContentType on bytes, including files with an
// empty or misleading browser MIME (clipboard, office archives, phone video).
const signatures: [string, string][] = [
  ['%PDF-', 'application/pdf'], ['%!PS-Adobe-', 'application/postscript'],
  ['\x89PNG\r\n\x1a\n', 'image/png'], ['\xff\xd8\xff', 'image/jpeg'],
  ['GIF87a', 'image/gif'], ['GIF89a', 'image/gif'], ['BM', 'image/bmp'],
  ['\x1aE\xdf\xa3', 'video/webm'], ['ID3', 'audio/mpeg'], ['OggS\0', 'application/ogg'],
  ['MThd\0\0\0\x06', 'audio/midi'], ['PK\x03\x04', 'application/zip'],
  ['\x1f\x8b\x08', 'application/x-gzip'], ['\0asm', 'application/wasm'],
  ['\0\x01\0\0', 'font/ttf'], ['OTTO', 'font/otf'], ['ttcf', 'font/collection'],
  ['wOFF', 'font/woff'], ['wOF2', 'font/woff2'],
]

export function mediaType(buffer: ArrayBuffer) {
  const head = String.fromCharCode(...new Uint8Array(buffer, 0, Math.min(buffer.byteLength, 512)))
  const trimmed = head.replace(/^[\t\n\f\r ]+/, '')
  if (/^<(?:!DOCTYPE HTML|HTML|HEAD|SCRIPT|IFRAME|H1|DIV|FONT|TABLE|A|STYLE|TITLE|B|BODY|BR|P|!--)[ >]/i.test(trimmed)) return 'text/html'
  if (trimmed.startsWith('<?xml')) return 'text/xml'
  if (head.length >= 4 && /^(?:\xff\xfe|\xfe\xff|\xef\xbb\xbf)/.test(head)) return 'text/plain'
  if (/^\0\0[\x01\x02]\0/.test(head)) return 'image/x-icon'
  for (const [prefix, type] of signatures) if (head.startsWith(prefix)) return type
  if (head.startsWith('RIFF')) {
    if (head.startsWith('WEBPVP', 8)) return 'image/webp'
    if (head.startsWith('WAVE', 8)) return 'audio/wave'
    if (head.startsWith('AVI ', 8)) return 'video/avi'
  }
  if (head.startsWith('FORM') && head.startsWith('AIFF', 8)) return 'audio/aiff'
  if (head.startsWith('ftyp', 4)) {
    const size = new DataView(buffer).getUint32(0)
    if (size <= head.length && size % 4 === 0)
      for (let i = 8; i < size; i += 4) if (i !== 12 && head.startsWith('mp4', i)) return 'video/mp4'
  }
  if (/^Rar!\x1a\x07(?:\0|\x01\0)/.test(head)) return 'application/x-rar-compressed'
  if (head.startsWith('LP', 34)) return 'application/vnd.ms-fontobject'
  return /[\0-\x08\x0b\x0e-\x1a\x1c-\x1f]/.test(head) ? 'application/octet-stream' : 'text/plain'
}

type Attempt = {
  attachmentId: string
  expires: number
  digest: string
  token: string
  match: string
  key: string
  ready: boolean
}
const attempts = new WeakMap<WorkspaceRequest, WeakMap<File, Attempt>>()

async function start(request: WorkspaceRequest, file: File, signal: AbortSignal): Promise<Attempt> {
  const bytes = await file.arrayBuffer()
  signal.throwIfAborted()
  const hash = await crypto.subtle.digest('SHA-256', bytes)
  signal.throwIfAborted()
  const digest = Array.from(new Uint8Array(hash), b => b.toString(16).padStart(2, '0')).join('')
  const body: Schema['ReportingUploadInput'] = { name: file.name, size: file.size, mediaType: mediaType(bytes), digest }
  // The allocation token is returned once only. A lost allocation expires
  // server-side, while PUT and complete can replay their exact key and ETag.
  const options = { method: 'POST', body, signal } as const
  const { data, etag } = await request<Schema['ReportingUpload']>('/attachments', options)
  signal.throwIfAborted()
  const expires = Date.parse(data.expiresAt)
  if (!data.uploadToken || !etag || !(expires > Date.now())) throw new ApiError(409)
  return { attachmentId: id(data.attachmentId), expires, digest, token: data.uploadToken,
    match: etag, key: crypto.randomUUID(), ready: false }
}

export async function uploadFiles(request: WorkspaceRequest, files: File[], signal: AbortSignal): Promise<string[]> {
  signal.throwIfAborted()
  for (const file of files) {
    if (!file.size || !file.name.trim()) throw new ApiError(400)
    if (file.size > maxBytes) throw new ApiError(413)
  }
  const cache = attempts.get(request) ?? new WeakMap<File, Attempt>()
  attempts.set(request, cache)
  const ids: string[] = []
  for (const file of new Set(files)) {
    signal.throwIfAborted()
    let a = cache.get(file)
    // Preserve completed IDs for a lost ticket receipt, even after the staging TTL.
    if (!a || (!a.ready && a.expires <= Date.now())) {
      a = await start(request, file, signal)
      cache.set(file, a)
    }
    const path = '/attachments/' + a.attachmentId
    if (a.token) {
      const put = { method: 'PUT', body: file, uploadToken: a.token, match: a.match, key: a.key, signal } as const
      const { data, etag } = await request<Schema['ReportingUploadState']>(path + '/content', put)
      signal.throwIfAborted()
      if (!etag || data.attachmentId !== a.attachmentId || data.state !== 'pending') throw new ApiError(422)
      a.token = ''
      a.match = etag
      a.key = crypto.randomUUID()
    }
    if (!a.ready) {
      const complete = { method: 'POST', body: { digest: a.digest }, match: a.match, key: a.key, signal } as const
      const { data } = await request<Schema['ReportingUploadState']>(path + '/complete', complete)
      signal.throwIfAborted()
      if (data.attachmentId !== a.attachmentId || data.state !== 'available') throw new ApiError(422)
      a.ready = true
    }
    ids.push(a.attachmentId)
  }
  return ids
}
