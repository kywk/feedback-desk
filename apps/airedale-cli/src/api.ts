import { randomUUID } from 'node:crypto'
import Ajv from 'ajv/dist/2020.js'
import addFormats from 'ajv-formats'
import type { operations } from '@airedale/airedale-client/unified'

type Operation = keyof operations
type Schema = { properties: Record<string, object>, required: string[] }
type Route = {
  method: string, path: string, summary: string, status: number,
  auth: boolean, etag: boolean, access: string, availability: 'local' | 'planned', wave: string,
  parameters: { name: string, location: 'path' | 'query' | 'header' }[],
  input: Schema, output?: object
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

export const mcpTokens = {
  reportMcp: 'AIREDALE_REPORT_TOKEN',
  claimMcp: 'AIREDALE_CLAIM_TOKEN',
} as const

export function availability(route: Route) {
  if (route.availability !== 'local') return 'planned 尚未掛載 ' + route.wave
  if (route.access === 'report-mcp-and-tool') return 'local 依授權列出報案工具，呼叫時逐次驗權'
  if (route.access === 'paired-instance') return 'local 限有效配對實例，逐次驗權，僅開放合成 PM 任務'
  return 'local 本機已掛載'
}

export async function request(op: Operation, input: Input, token?: string, bytes?: Uint8Array<ArrayBuffer>) {
  const route = routes[op]
  const mcp = op === 'reportMcp' || op === 'claimMcp'
  if (mcp || route.availability === 'planned') process.stderr.write(op + ' ' + availability(route) + '\n')
  if (route.input.required.includes('Idempotency-Key') && !Object.hasOwn(input, 'Idempotency-Key'))
    input['Idempotency-Key'] = randomUUID()
  if (!validator.validate(route.input, input)) throw new Usage('輸入不符合契約，請查看 help 命令')

  const headers = new Headers()
  if (route.auth) {
    const variable = mcp ? mcpTokens[op] : 'AIREDALE_TOKEN'
    const bearer = mcp ? process.env[variable] : token
    if (!bearer || !/^[!-~]+$/.test(bearer)) throw new Usage('需要有效的 ' + variable)
    if (mcp && (bearer === process.env[mcpTokens[op === 'claimMcp' ? 'reportMcp' : 'claimMcp']] ||
        (op === 'claimMcp' && bearer === token))) throw new Usage('領件憑證須與報案及一般 API 權杖分開')
    headers.set('Authorization', 'Bearer ' + bearer)
  }
  const url = new URL(route.path, origin())
  let path = route.path
  for (const { name, location } of route.parameters) {
    if (!Object.hasOwn(input, name)) continue
    const value = String(input[name])
    if (location === 'header') {
      if (!/^[!-~]+$/.test(value)) throw new Usage('無效的標頭')
      headers.set(name, value)
    } else if (location === 'path') {
      path = path.replace('{' + name + '}', encodeURIComponent(value))
    } else {
      if ([token, process.env.AIREDALE_REPORT_TOKEN, process.env.AIREDALE_CLAIM_TOKEN]
        .some(secret => secret && value.includes(secret))) throw new Usage('查詢不得包含憑證')
      url.searchParams.set(name, value)
    }
  }
  url.pathname = path
  if (bytes || input.body) headers.set('Content-Type', bytes ? 'application/octet-stream' : 'application/json')
  const res = await fetch(url, { method: route.method, headers, body: bytes ?? JSON.stringify(input.body),
    redirect: 'error', cache: 'no-store', signal: AbortSignal.timeout(30000) })
  const rpc = input.body as Input
  const notification = mcp && rpc.method === 'notifications/initialized'
  if (res.status !== (notification ? 202 : route.status))
    throw new Usage('API 拒絕或非預期回應 HTTP ' + res.status)
  const status = res.status
  const etag = res.headers.get('etag') ?? undefined
  if ((route.etag || etag !== undefined) && !strong.test(etag ?? '')) throw new Usage('缺少或無效的資源版本')
  if (notification) return { status, data: {} as Input }
  if (!route.output) return { status, data: {} as Input, etag, binary: res }
  const data: Input = await res.json()
  if (!validator.validate(route.output, data)) throw new Usage('回應不符合公開契約')
  if (mcp && (data.id !== rpc.id || data.error || (data.result as Input)?.isError))
    throw new Usage('MCP 操作失敗或回應識別碼不符')
  if ((input.ticketId && data.ticketId && data.ticketId !== input.ticketId) ||
      (['changeCaseLink', 'verifyDeployment', 'inviteAcceptance'].includes(op) && data.resourceId !== input.ticketId))
    throw new Usage('回應與原單不符')
  return { status, data, etag }
}
