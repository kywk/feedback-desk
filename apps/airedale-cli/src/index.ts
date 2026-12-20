#!/usr/bin/env node
import { createHash, randomUUID } from 'node:crypto'
import { fstatSync, writeFileSync } from 'node:fs'
import { open, readFile } from 'node:fs/promises'
import { basename } from 'node:path'
import { createInterface } from 'node:readline/promises'
import { Writable } from 'node:stream'
import { pipeline } from 'node:stream/promises'
import { stdin, stderr } from 'node:process'
import { origin, request, routes, Usage, type Input } from './api'

const privateOps = ['startUpload', 'uploadContent', 'completeUpload']
const issues = ['login', 'issueToken', 'startPublicReport', 'createPublicTicket']
const commands = Object.entries(routes).filter(([op]) => !privateOps.includes(op))
const usage = [
  'airedale <命令> [--credential-fd3]   從標準輸入讀取 JSON，help <命令> 查看欄位',
  'AIREDALE_URL 指定站點，AIREDALE_TOKEN 提供 Bearer。寫入可在 JSON 加入 key。',
  '簽發憑證須以 --credential-fd3 交給管線，或在 interactive 中使用。',
  'interactive  互動操作', 'mcp-config  產生 MCP 設定範本',
  'upload  上傳附件，輸入 workspaceId、file、mediaType',
  'downloadAttachment  另需 file 指定新檔路徑',
  ...commands.map(([op, route]) => op + '  ' + route.summary),
].join('\n')

async function upload(input: Input, key: string, token?: string) {
  const { workspaceId, file, mediaType, ...extra } = input
  if (typeof file !== 'string' || typeof mediaType !== 'string' || Object.keys(extra).length)
    throw new Usage('需要 workspaceId、file、mediaType')
  const bytes = new Uint8Array(await readFile(file))
  const digest = createHash('sha256').update(bytes).digest('hex')
  const start = await request('startUpload', { workspaceId,
    body: { name: basename(file), size: bytes.length, mediaType, digest } }, key + '-start', token)
  const { attachmentId, uploadToken } = start.data
  const target = { workspaceId, attachmentId }
  const sent = await request('uploadContent', { ...target, etag: start.etag }, key + '-content',
    token, { bytes, grant: String(uploadToken) })
  if (sent.data.attachmentId !== attachmentId) throw new Usage('附件識別碼不符')
  const result = await request('completeUpload', { ...target, etag: sent.etag, body: { digest } },
    key + '-complete', token)
  if (result.data.attachmentId !== attachmentId || result.data.state !== 'available')
    throw new Usage('附件尚不可用，請以 readUpload 查詢')
  return result
}

function show(value: unknown, secrets: unknown[]) {
  console.log(JSON.stringify(value, (name, v) => {
    if (/^(accessToken|ticketToken|uploadToken|password)$/i.test(name)) return undefined
    if (typeof v !== 'string') return v
    for (const secret of secrets) {
      if (typeof secret === 'string' && secret) v = v.replaceAll(secret, '[已遮蔽]')
    }
    return v
  }))
}

async function execute(name: string, input: Input, token: string | undefined, interactive: boolean, fd: boolean) {
  if (!input || typeof input !== 'object' || Array.isArray(input)) throw new Usage('需要 JSON 物件')
  const { key = randomUUID(), ...args } = input
  if (typeof key !== 'string' || !/^[!-~]+$/.test(key)) throw new Usage('操作鍵無效')
  if (issues.includes(name) && !interactive) {
    if (!fd) throw new Usage('簽發憑證需要 --credential-fd3')
    const stat = fstatSync(3)
    if (!stat.isFIFO() && !stat.isSocket()) throw new Usage('憑證只能傳給管線')
  } else if (fd) throw new Usage('此命令不接受 --credential-fd3')

  if (name === 'upload') {
    const { data } = await upload(args, key, token)
    show({ data }, [token])
    return token
  }
  if (!commands.some(([op]) => op === name)) throw new Usage('未知命令，請查看 help')
  const op = name as keyof typeof routes
  if (op === 'downloadAttachment') {
    const { file, ...params } = args
    if (typeof file !== 'string') throw new Usage('請指定 file')
    const { binary } = await request(op, params, key, token)
    if (!binary?.body || binary.headers.get('content-type')?.split(';')[0] !== 'application/octet-stream')
      throw new Usage('非預期的附件格式')
    const handle = await open(file, 'wx', 0o600)
    await pipeline(binary.body, handle.createWriteStream())
    console.log('{"downloaded":true}')
    return token
  }
  const { data, etag } = await request(op, args, key, token)
  const issued = data.accessToken ?? data.ticketToken
  if (issues.includes(name)) {
    if (typeof issued !== 'string' || /\s/.test(issued)) throw new Usage('簽發失敗')
    if (fd) writeFileSync(3, issued)
    else stderr.write('已在記憶體切換至新憑證。\n')
  }
  show({ data, etag }, [token, issued, (args.body as Input)?.password])
  return op === 'logout' ? undefined : typeof issued === 'string' ? issued : token
}

function report(error: unknown) {
  stderr.write((error instanceof Usage ? error.message : '操作失敗，請確認站點、JSON、管線或檔案') + '\n')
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
        const schema = routes[op as keyof typeof routes]?.input
        if (schema) stderr.write(JSON.stringify(schema) + '\n')
        let input
        if (op === 'login') {
          const login = await rl.question('帳號> ')
          stderr.write('密碼> ')
          muted = true
          const password = await rl.question('')
          muted = false
          stderr.write('\n')
          input = { body: { login, password } }
        } else input = JSON.parse(await rl.question('JSON> ') || '{}')
        token = await execute(op, input, token, true, false)
      } catch (error) { report(error) }
    }
  } finally { rl.close() }
}

async function main() {
  const [name, option, ...rest] = process.argv.slice(2)
  if (!name || name === 'help' || name === '--help') {
    if (option && commands.some(([op]) => op === option))
      console.log(JSON.stringify(routes[option as keyof typeof routes].input, null, 2))
    else console.log(usage)
    return
  }
  if (rest.length || (option && option !== '--credential-fd3')) throw new Usage('不接受此參數')
  if (name === 'interactive') return prompt()
  if (name === 'mcp-config') {
    console.log(JSON.stringify({ mcpServers: { airedale: { type: 'http', url: origin() + '/mcp',
      headers: { Authorization: 'Bearer ${env:AIREDALE_MCP_TOKEN}' } } } }))
    return
  }
  if (stdin.isTTY && name === 'login') throw new Usage('請使用 interactive 或從管線提供登入資料')
  let raw = ''
  if (!stdin.isTTY) {
    stdin.setEncoding('utf8')
    for await (const chunk of stdin) raw += chunk
  }
  await execute(name, JSON.parse(raw || '{}'), process.env.AIREDALE_TOKEN, false, !!option)
}

main().catch(error => { report(error); process.exitCode = 1 })
