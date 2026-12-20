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
declare const COLLIE_ROUTES: Partial<Record<keyof operations, Route>>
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
    console.log('collie <operationId> < JSON，* 為必填。登入需以管線接收 fd 3，詳見 README。')
    for (const [name, route] of Object.entries(routes)) {
      const fields = Object.keys(route.input.properties).map(k => k + (route.input.required.includes(k) ? '*' : ''))
      console.log(name, route.summary, fields.join(' '))
    }
    return
  }
  if (extra.length || !Object.hasOwn(routes, command)) throw new CliError('不支援的命令或參數')
  const route = routes[command as keyof operations]!
  const url = new URL(route.path, origin())
  const headers = new Headers({ Accept: 'application/json' })
  if (command === 'loginLocal') {
    let pipe = false
    try { pipe = fstatSync(3).isFIFO() || fstatSync(3).isSocket() } catch {}
    if (!pipe) throw new CliError('登入需要 fd 3 私有管線')
  } else {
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
