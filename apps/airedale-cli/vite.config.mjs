import { readFileSync } from 'node:fs'
import { parse } from 'yaml'

// Only embed the public operations used by the CLI. Resolve local references at build time.
const spec = parse(readFileSync('../../contracts/airedale/openapi.yaml', 'utf8'))
function expand(value) {
  if (Array.isArray(value)) return value.map(expand)
  if (!value || typeof value !== 'object') return value
  if (value.$ref) return expand(value.$ref.split('/').slice(1).reduce((v, k) => v[k], spec))
  return Object.fromEntries(Object.entries(value).map(([k, v]) => [k, expand(v)]))
}

const allowed = new Set([
  'login', 'readSession', 'logout', 'listTokens', 'issueToken', 'readToken', 'revokeToken',
  'listProjects', 'createProject', 'readProject', 'updateProject', 'listMembers', 'readMember', 'setMember',
  'startPublicReport', 'createPublicTicket', 'listTickets', 'createTicket', 'readTicket', 'updateTicket',
  'deleteTicket', 'markRead', 'actOnTicket', 'listHandoffs', 'listMessages', 'postMessage', 'editMessage',
  'withdrawMessage', 'listAcceptances', 'acceptTicket', 'listDrafts', 'createDraft', 'updateDraft',
  'actOnDraft', 'startUpload', 'readUpload', 'uploadContent', 'completeUpload', 'listAttachments',
  'downloadAttachment', 'inspectTickets', 'inspectTicketAction',
])
const routes = {}
for (const [path, methods] of Object.entries(spec.paths)) {
  for (const [verb, op] of Object.entries(methods)) {
    if (!allowed.delete(op.operationId)) continue
    const properties = {}
    const required = []
    for (const param of expand(op.parameters)) {
      if (['Idempotency-Key', 'Upload-Token'].includes(param.name)) continue
      const name = param.name === 'If-Match' ? 'etag' : param.name
      properties[name] = param.schema
      if (param.required) required.push(name)
    }
    const body = op.requestBody?.content['application/json']
    if (body) {
      properties.body = expand(body.schema)
      required.push('body')
    }
    const [status, response] = Object.entries(op.responses).find(([code]) => code.startsWith('2'))
    routes[op.operationId] = {
      path, method: verb.toUpperCase(), summary: op.summary,
      auth: op.security?.length !== 0, status: Number(status),
      input: { type: 'object', properties, required, additionalProperties: false },
      output: expand(response.content['application/json']?.schema),
    }
  }
}
if (allowed.size) throw new Error('契約缺少命令 ' + [...allowed].join(', '))

export default {
  define: { __ROUTES__: JSON.stringify(routes) },
  ssr: { noExternal: true },
}
