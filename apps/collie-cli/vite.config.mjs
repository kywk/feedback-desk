import { readFileSync } from 'node:fs'
import { parse } from 'yaml'

// Only bundle the selected public operations. Never resolve remote references.
const spec = parse(readFileSync('../../contracts/collie/openapi.yaml', 'utf8'))
const allowed = new Set([
  'loginLocal', 'readPrincipal', 'readSession', 'logout', 'listOrganizations',
  'listWorkspaces', 'createWorkspace', 'readWorkspace', 'updateWorkspace',
  'listConnections', 'readConnection', 'createConnection', 'updateConnection', 'probeConnection',
  'listConnectionGrants', 'readConnectionGrant', 'grantConnection', 'revokeConnectionGrant',
  'readWorkbench', 'listVisibleSources', 'listSources', 'createSource',
  'readSource', 'updateSource', 'deleteSource', 'importSource',
  'createTicket', 'listTickets', 'readTicket', 'postMessage', 'listMessages',
  'listTicketEvents', 'listTicketJobs', 'listTicketReceipts', 'readOperation',
  'controlTicket', 'acceptTicket', 'readTask', 'cancelTask',
])

function expand(value) {
  if (!value || typeof value !== 'object') return value
  if (Array.isArray(value)) return value.map(expand)
  if (value.$ref) {
    if (!value.$ref.startsWith('#/components/')) throw Error(value.$ref)
    return expand(value.$ref.slice(2).split('/').reduce((obj, key) => obj[key], spec))
  }
  return Object.fromEntries(Object.entries(value).map(([key, item]) => [key, expand(item)]))
}

const routes = {}
for (const [path, methods] of Object.entries(spec.paths)) {
  for (const [method, op] of Object.entries(methods)) {
    if (!allowed.delete(op.operationId)) continue
    const properties = {}
    const required = []
    const parameters = expand(op.parameters ?? [])
    for (const param of parameters) {
      properties[param.name] = param.schema
      if (param.required) required.push(param.name)
    }
    if (op.requestBody) {
      properties.body = expand(op.requestBody.content['application/json'].schema)
      required.push('body')
    }
    const status = Number(Object.keys(op.responses).find(key => key.startsWith('2')))
    const response = op.responses[status]
    routes[op.operationId] = {
      method: method.toUpperCase(), path, status, summary: op.summary,
      parameters: parameters.map(({ name, in: location }) => ({ name, location })),
      input: { type: 'object', properties, required, additionalProperties: false },
      output: expand(response.content['application/json'].schema),
      etag: response.headers?.ETag?.required === true,
    }
  }
}
if (allowed.size) throw Error('Missing operations: ' + [...allowed].join(', '))

export default {
  define: { COLLIE_ROUTES: JSON.stringify(routes) },
  ssr: { noExternal: true },
}
