#!/usr/bin/env node
import { fstatSync, writeSync } from 'node:fs'
import Ajv from 'ajv/dist/2020.js'
import addFormats from 'ajv-formats'
import type { operations } from '@airedale/collie-client'

interface Route {
  method: string
  path: string
  status: number
  summary: string
  parameters: { name: string, location: 'path' | 'query' | 'header' }[]
  input: { required: string[], properties: Record<string, object> }
  output: object
  etag: boolean
}
declare const COLLIE_ROUTES: Record<string, Route>
const routes = COLLIE_ROUTES
class CliError extends Error {}

function origin() {
  const url = new URL(process.env.COLLIE_URL ?? '')
  const local = ['127.0.0.1', '[::1]'].includes(url.hostname)
  if ((url.protocol !== 'https:' && !(local && url.protocol === 'http:')) ||
      url.href !== url.origin + '/') throw new CliError('COLLIE_URL 須為 HTTPS 原點或本機回送位址')
  return url.origin
}

async function readInput() {
  if (process.stdin.isTTY) throw new CliError('請從標準輸入傳入 JSON')
  let raw = ''
  for await (const chunk of process.stdin.setEncoding('utf8')) {
    raw += chunk
    if (raw.length > 1024 * 1024) throw new CliError('輸入過大')
  }
  try {
    return JSON.parse(raw || '{}')
  } catch {
    throw new CliError('無效的 JSON')
  }
}

async function main() {
  const [command, ...extra] = process.argv.slice(2)
  if (!command || command === '--help') {
    console.log('collie <operationId> < JSON，* 為必填。登入、發碼及交換需以管線接收 fd 3，詳見 README。')
    for (const [name, route] of Object.entries(routes)) {
      const fields = Object.keys(route.input.properties).map(k => k + (route.input.required.includes(k) ? '*' : ''))
      console.log(name, route.summary, fields.join(' '))
    }
    return
  }
  if (extra.length || !Object.hasOwn(routes, command)) throw new CliError('不支援的命令或參數')
  const route = routes[command]
  const url = new URL(route.path, origin())
  const headers = new Headers({ Accept: 'application/json' })
  const exchange = command === 'exchangeAgentPairing'
  const issue = command === 'issueAgentPairing'
  if (command === 'loginLocal' || exchange || issue) {
    let pipe = false
    try {
      const fd = fstatSync(3)
      // An unassigned fd 3 can be a read-only internal Node pipe on macOS.
      pipe = (fd.isFIFO() || fd.isSocket()) && writeSync(3, Buffer.alloc(0)) === 0
    } catch {}
    if (!pipe) throw new CliError('需要 fd 3 私有管線')
  }
  if (command !== 'loginLocal' && !exchange) {
    const token = process.env.COLLIE_TOKEN
    if (!token || !/^[!-~]+$/.test(token)) throw new CliError('需要 COLLIE_TOKEN')
    headers.set('Authorization', 'Bearer ' + token)
  }

  const ajv = addFormats(new Ajv({ strict: false, ownProperties: true }))
  const input = await readInput()
  if (!ajv.validate(route.input, input)) throw new CliError('輸入不符合 API 契約')
  let path = route.path
  for (const { name, location } of route.parameters) {
    if (!Object.hasOwn(input, name)) continue
    const value = String(input[name])
    if (location === 'path') path = path.replace('{' + name + '}', encodeURIComponent(value))
    if (location === 'query') url.searchParams.set(name, value)
    if (location === 'header') {
      if (!/^[!-~]+$/.test(value)) throw new CliError('無效的標頭')
      if (name === 'If-Match' && !/^"[^"\s]+"$/.test(value)) throw new CliError('需要強 ETag')
      headers.set(name, value)
    }
  }
  url.pathname = path
  if (input.body) headers.set('Content-Type', 'application/json')
  const response = await fetch(url, {
    method: route.method, headers, body: JSON.stringify(input.body),
    redirect: 'error', cache: 'no-store', signal: AbortSignal.timeout(30000),
  })
  if (response.status !== route.status) throw new CliError('Collie HTTP ' + response.status)
  const data = await response.json()
  const etag = route.etag ? response.headers.get('etag') : undefined
  if (!ajv.validate(route.output, data) || (route.etag && !/^"[^"\s]+"$/.test(etag ?? ''))) {
    throw new CliError('回應不符合 API 契約')
  }
  const result = data as Record<string, unknown>
  if ((command === 'readResolution' && result.ticketId !== input.ticketId) ||
      (['changeCaseLink', 'verifyDeployment', 'inviteAcceptance'].includes(command) && result.resourceId !== input.ticketId)) {
    throw new CliError('回應與原單不符')
  }
  if (issue || exchange) {
    const pairing = data as Record<string, string>
    const secret = exchange ? pairing.credential : pairing.code
    if (secret !== undefined) {
      const bytes = Buffer.from(secret)
      if (writeSync(3, bytes) !== bytes.length) throw new CliError('無法傳遞配對資料')
    }
    console.log(JSON.stringify({ status: response.status, data: issue ? { resourceId: pairing.resourceId } : {} }))
    return
  }
  if (command === 'loginLocal') {
    const { accessToken, userId, expiresAt } = data as operations['loginLocal']['responses'][200]['content']['application/json']
    if (!/^[!-~]+$/.test(accessToken) || writeSync(3, accessToken) !== accessToken.length) {
      throw new CliError('無法傳遞登入憑證')
    }
    console.log(JSON.stringify({ status: response.status, data: { userId, expiresAt } }))
    return
  }
  console.log(JSON.stringify({ status: response.status, etag, data },
    (key, value) => key === 'webhookUrl' ? undefined : value))
}

main().catch(error => {
  console.error(error instanceof CliError ? error.message : 'Collie 設定、連線或回應錯誤')
  process.exitCode = 1
})
