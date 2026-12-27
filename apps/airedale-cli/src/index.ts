#!/usr/bin/env node
import { createHash, randomUUID } from 'node:crypto'
import { fstatSync, writeFileSync, writeSync } from 'node:fs'
import { open, readFile } from 'node:fs/promises'
import { basename } from 'node:path'
import { createInterface } from 'node:readline/promises'
import { Writable } from 'node:stream'
import { pipeline } from 'node:stream/promises'
import { stdin, stderr } from 'node:process'
import { availability, mcpTokens, origin, request, routes, Usage, type Input } from './api'

const privateOps = ['startUpload', 'uploadContent', 'completeUpload']
const issues = ['loginLocal', 'switchWorkspace', 'issueToken', 'startPublicReport', 'createPublicTicket',
  'issueAgentPairing', 'exchangeAgentPairing']
const batchOnly = ['issueToken', 'issueAgentPairing', 'exchangeAgentPairing', 'createLocalUser']
const commands = Object.entries(routes).filter(([op]) => !privateOps.includes(op))
const uploadHelp = 'upload  ' + availability(routes.startUpload) + ' 上傳附件，輸入 workspaceId、file、mediaType'
const usage = [
  'airedale <命令> [--credential-fd3]   從標準輸入讀取 JSON，help <命令> 查看欄位',
  'AIREDALE_URL 指定站點，AIREDALE_TOKEN 提供 Bearer。寫入依契約帶 Idempotency-Key、If-Match。',
  '簽發憑證須以 --credential-fd3 交給管線，登入與切換也可用 interactive。',
  'interactive  互動操作',
  'mcp-config report|claim  分別產生報案或領件設定範本',
  'reportMcp 使用 AIREDALE_REPORT_TOKEN，claimMcp 使用獨立的 AIREDALE_CLAIM_TOKEN。心跳每 20 秒續租，拒絕或逾期即停止。',
  uploadHelp,
  '下載附件另需 file 指定新檔路徑。',
  ...commands.map(([op, route]) => [op, availability(route), route.access, route.summary].join('  ')),
].join('\n')

async function upload(input: Input, key: string, token?: string) {
  const { workspaceId, file, mediaType, ...extra } = input
  if (typeof file !== 'string' || typeof mediaType !== 'string' || Object.keys(extra).length)
    throw new Usage('需要 workspaceId、file、mediaType')
  const bytes = new Uint8Array(await readFile(file))
  const digest = createHash('sha256').update(bytes).digest('hex')
  const start = await request('startUpload', { workspaceId, 'Idempotency-Key': key + '-start',
    body: { name: basename(file), size: bytes.length, mediaType, digest } }, token)
  const { attachmentId, uploadToken } = start.data
  const target = { workspaceId, attachmentId }
  const sent = await request('uploadContent', { ...target, 'If-Match': start.etag,
    'Idempotency-Key': key + '-content', 'Upload-Token': uploadToken }, token, bytes)
  if (sent.data.attachmentId !== attachmentId) throw new Usage('附件識別碼不符')
  const result = await request('completeUpload', { ...target, 'If-Match': sent.etag,
    'Idempotency-Key': key + '-complete', body: { digest } }, token)
  if (result.data.attachmentId !== attachmentId || result.data.state !== 'available')
    throw new Usage('附件尚不可用，請以 readUpload 查詢')
  return result
}

function show(value: unknown, secrets: unknown[]) {
  console.log(JSON.stringify(value, (name, v) => {
    if (/^(accessToken|ticketToken|uploadToken|password|credential|code|webhookUrl)$/i.test(name)) return undefined
    if (typeof v !== 'string') return v
    for (const secret of secrets) {
      if (typeof secret === 'string' && secret) v = v.replaceAll(secret, '[已遮蔽]')
    }
    return v
  }))
}

async function execute(name: string, input: Input, token: string | undefined, interactive: boolean, fd: boolean) {
  if (!input || typeof input !== 'object' || Array.isArray(input)) throw new Usage('需要 JSON 物件')
  if (issues.includes(name) && !interactive) {
    if (!fd) throw new Usage('簽發憑證需要 --credential-fd3')
    let writable = false
    try {
      const stat = fstatSync(3)
      writable = (stat.isFIFO() || stat.isSocket()) && writeSync(3, Buffer.alloc(0)) === 0
    } catch {}
    if (!writable) throw new Usage('憑證只能傳給可寫入的私有管線')
  } else if (fd) throw new Usage('此命令不接受 --credential-fd3')

  if (name === 'upload') {
    const { 'Idempotency-Key': key = randomUUID(), ...args } = input
    if (typeof key !== 'string' || !/^[!-~]{1,119}$/.test(key)) throw new Usage('操作鍵無效')
    const { data, status } = await upload(args, key, token)
    show({ data, status }, [token])
    return token
  }
  if (!commands.some(([op]) => op === name)) throw new Usage('未知命令，請查看 help')
  const op = name as keyof typeof routes
  if (op === 'downloadAttachment') {
    const { file, ...params } = input
    if (typeof file !== 'string') throw new Usage('請指定 file')
    const { binary } = await request(op, params, token)
    if (!binary?.body || binary.headers.get('content-type')?.split(';')[0] !== 'application/octet-stream')
      throw new Usage('非預期的附件格式')
    const handle = await open(file, 'wx', 0o600)
    await pipeline(binary.body, handle.createWriteStream())
    console.log('{"downloaded":true}')
    return token
  }
  const { status, data, etag } = await request(op, input, token)
  const issued = data.accessToken ?? data.ticketToken ?? data.code ?? data.credential
  if (issues.includes(name)) {
    if (issued === undefined && ['issueAgentPairing', 'createPublicTicket'].includes(name)) {
      stderr.write('原操作收據，未重發憑證。\n')
    } else {
      if (typeof issued !== 'string' || !/^[!-~]+$/.test(issued)) throw new Usage('簽發失敗')
      if (fd) writeFileSync(3, issued)
      else stderr.write('已在記憶體切換至新憑證。\n')
    }
  }
  const body = input.body as Input
  show({ status, data, etag }, [token, issued, body?.password, body?.code,
    process.env.AIREDALE_REPORT_TOKEN, process.env.AIREDALE_CLAIM_TOKEN])
  if (op === 'logout') return undefined
  return issues.includes(name) && typeof issued === 'string' ? issued : token
}

function report(error: unknown) {
  stderr.write((error instanceof Usage ? error.message : '操作失敗，請確認站點、JSON、管線或檔案') + '\n')
}

function parseInput(raw: string): Input {
  const value = JSON.parse(raw || '{}')
  // JSON.parse validates syntax but silently discards earlier duplicate fields.
  const objects: Set<string>[] = []
  for (const [token, key] of raw.matchAll(/("(?:[^"\\]|\\.)*")\s*:?|[{}]/g)) {
    if (token === '{') objects.push(new Set())
    else if (token === '}') objects.pop()
    else if (token.endsWith(':')) {
      const keys = objects[objects.length - 1]
      const name = JSON.parse(key)
      if (keys.has(name)) throw new Usage('JSON 不接受重複欄位')
      keys.add(name)
    }
  }
  return value
}

async function prompt() {
  if (!stdin.isTTY) throw new Usage('互動模式需要終端機')
  let muted = false
  const output = new Writable({ write(chunk, _, done) { if (!muted) stderr.write(chunk); done() } })
  const rl = createInterface({ input: stdin, output, terminal: true, historySize: 0 })
  let token = process.env.AIREDALE_TOKEN
  stderr.write(usage + '\n')
  try {
    while (true) {
      const op = (await rl.question('命令（exit 離開）> ')).trim()
      if (op === 'exit') break
      if (op === 'help') { stderr.write(usage + '\n'); continue }
      try {
        if (op !== 'upload' && !commands.some(([id]) => id === op)) throw new Usage('未知命令')
        if (batchOnly.includes(op)) throw new Usage('此命令限批次管線')
        const schema = routes[op as keyof typeof routes]?.input
        if (schema) stderr.write(JSON.stringify(schema) + '\n')
        let input
        if (op === 'loginLocal') {
          const login = await rl.question('帳號> ')
          stderr.write('密碼> ')
          muted = true
          const password = await rl.question('')
          muted = false
          stderr.write('\n')
          input = { body: { login, password } }
        } else input = parseInput(await rl.question('JSON> '))
        token = await execute(op, input, token, true, false)
      } catch (error) {
        if (op === 'switchWorkspace' || op === 'logout') token = undefined
        report(error)
      }
    }
  } finally { rl.close() }
}

async function main() {
  const [name, option, ...rest] = process.argv.slice(2)
  if (!name || name === 'help' || name === '--help') {
    if (rest.length) throw new Usage('不接受此參數')
    if (!option) return console.log(usage)
    if (option === 'upload') return console.log(uploadHelp)
    const route = commands.find(([op]) => op === option)?.[1]
    if (!route) throw new Usage('未知命令')
    console.log(JSON.stringify({ method: route.method, path: route.path, access: route.access,
      availability: availability(route), input: route.input }, null, 2))
    return
  }
  if (name === 'mcp-config' && !rest.length && (option === 'report' || option === 'claim')) {
    const op = option === 'report' ? 'reportMcp' : 'claimMcp'
    stderr.write(availability(routes[op]) + '\n')
    console.log(JSON.stringify({ mcpServers: { ['airedale-' + option]: {
      type: 'http', url: origin() + routes[op].path,
      headers: { Authorization: 'Bearer ${env:' + mcpTokens[op] + '}' },
    } } }))
    return
  }
  if (rest.length || (option && option !== '--credential-fd3')) throw new Usage('不接受此參數')
  if (name === 'interactive' && !option) return prompt()
  if (stdin.isTTY && (issues.includes(name) || batchOnly.includes(name)))
    throw new Usage('請使用 interactive 或從管線提供資料')
  let raw = ''
  if (!stdin.isTTY) {
    stdin.setEncoding('utf8')
    for await (const chunk of stdin) {
      raw += chunk
      if (raw.length > 1024 * 1024) throw new Usage('輸入過大')
    }
  }
  await execute(name, parseInput(raw), process.env.AIREDALE_TOKEN, false, !!option)
}

main().catch(error => { report(error); process.exitCode = 1 })
