import { randomUUID } from 'node:crypto'
import Ajv from 'ajv'
import addFormats from 'ajv-formats'
import type { operations } from '@airedale/airedale-client'

type Operation = Exclude<keyof operations, 'reportMcp' | 'readChanges'>
type Schema = { properties: Record<string, object>, required: string[] }
type Route = {
  method: string, path: string, summary: string, status: number,
  auth: boolean, input: Schema, output?: object
}
declare const __ROUTES__: Record<Operation, Route>
export const routes = __ROUTES__
export type Input = Record<string, unknown>
export class Usage extends Error {}
const validator = addFormats(new Ajv({ strict: false, ownProperties: true }))
const strong = /^"[^"\s]+"$/

export function origin() {
  const endpoint = process.env.AIREDALE_URL
  if (!endpoint) throw new Usage('請設定 AIREDALE_URL')
  const url = new URL(endpoint)
  if (url.username || url.password || url.href !== url.origin + '/' ||
      !(url.protocol === 'https:' || (url.protocol === 'http:' &&
        ['127.0.0.1', '[::1]', 'localhost'].includes(url.hostname)))) {
    throw new Usage('AIREDALE_URL 限 HTTPS 站點根網址，本機回送可用 HTTP')
  }
  return url.origin
}

function check(schema: object, data: unknown) {
  if (!validator.validate(schema, data)) throw new Usage('輸入不符合契約，請查看 help 命令')
}

export async function request(op: Operation, input: Input, key: string, token?: string,
                              upload?: { bytes: Uint8Array<ArrayBuffer>, grant: string }) {
  const route = routes[op]
  check(route.input, input)
  const headers = new Headers()
  if (route.auth) {
    if (!token || /\s/.test(token)) throw new Usage('需要有效的 AIREDALE_TOKEN')
    headers.set('Authorization', 'Bearer ' + token)
  }
  if (route.method !== 'GET') headers.set('Idempotency-Key', key || randomUUID())
  if (input.etag) headers.set('If-Match', String(input.etag))
  const url = new URL(origin() + route.path.replace(/\{(\w+)\}/g, (_, k) => encodeURIComponent(String(input[k]))))
  for (const [k, v] of Object.entries(input)) {
    if (!['etag', 'body'].includes(k) && !route.path.includes('{' + k + '}')) url.searchParams.set(k, String(v))
  }
  if (token && [...url.searchParams.values()].some(v => v.includes(token)))
    throw new Usage('查詢不得包含憑證')
  let body
  if (upload) {
    headers.set('Upload-Token', upload.grant)
    headers.set('Content-Type', 'application/octet-stream')
    body = upload.bytes
  } else if (input.body) {
    headers.set('Content-Type', 'application/json')
    body = JSON.stringify(input.body)
  }
  const res = await fetch(url, { method: route.method, headers, body, redirect: 'error',
    cache: 'no-store', signal: AbortSignal.timeout(30000) })
  if (res.status !== route.status) throw new Usage('API 拒絕或非預期回應 HTTP ' + res.status)
  const etag = res.headers.get('etag') ?? undefined
  if (etag && !strong.test(etag)) throw new Usage('無效的資源版本')
  if (!route.output) return { data: {} as Input, etag, binary: res }
  const data: Input = await res.json()
  if (!validator.validate(route.output, data)) throw new Usage('回應不符合公開契約')
  return { data, etag }
}
