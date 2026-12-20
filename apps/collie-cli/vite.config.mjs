import { readFileSync } from 'node:fs'
import { resolutionPaths } from '../../packages/collie-client/r9.mjs'
import { parse } from 'yaml'

// Only bundle the selected public operations. Never resolve remote references.
const routes = {}
register('collie/openapi.yaml', [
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
register('agents/r6-admin.openapi.yaml', [
  'registerAgentProvider', 'listAgentRegistry', 'defineAgent', 'readAgentDefinition',
  'issueAgentPairing', 'exchangeAgentPairing', 'readAgentInstance', 'revokeAgentInstance',
])
// R7 controlTicket describes only the review subset. Keep the core operation.
register('agents/r7.openapi.yaml', [
  'readAnalysis', 'readAnalysisPolicy', 'replaceAnalysisPolicy', 'listRepositories',
  'createRepository', 'readRepository', 'replaceRepository',
])

registerSpec({ paths: resolutionPaths() }, [
  'readResolution', 'changeCaseLink', 'verifyDeployment', 'inviteAcceptance',
])

function register(file, names) {
  const spec = parse(readFileSync('../../contracts/' + file, 'utf8'))
  registerSpec(spec, names)
}

function registerSpec(spec, names) {
  const allowed = new Set(names)

  function expand(value) {
    if (!value || typeof value !== 'object') return value
    if (Array.isArray(value)) return value.map(expand)
    if (value.$ref) {
      if (!value.$ref.startsWith('#/components/')) throw Error(value.$ref)
      const { $ref, ...siblings } = value
      const target = expand($ref.slice(2).split('/').reduce((obj, key) => obj[key], spec))
      // OpenAPI 3.1 schema siblings also apply (notably unevaluatedProperties).
      if (!Object.keys(siblings).length) return target
      const { allOf = [], ...rest } = expand(siblings)
      return { ...rest, allOf: [target, ...allOf] }
    }
    return Object.fromEntries(Object.entries(value).map(([key, item]) => [key, expand(item)]))
  }

  for (const [path, methods] of Object.entries(spec.paths)) {
    for (const [method, op] of Object.entries(methods)) {
      if (!allowed.delete(op.operationId)) continue
      const properties = {}
      const required = []
      const parameters = expand([...(methods.parameters ?? []), ...(op.parameters ?? [])])
      for (const param of parameters) {
        properties[param.name] = param.schema
        if (param.required) required.push(param.name)
      }
      if (op.requestBody) {
        properties.body = expand(op.requestBody).content['application/json'].schema
        required.push('body')
      }
      const status = Number(Object.keys(op.responses).find(key => key.startsWith('2')))
      const response = expand(op.responses[status])
      routes[op.operationId] = {
        method: method.toUpperCase(), path, status, summary: op.summary ?? response.description,
        parameters: parameters.map(({ name, in: location }) => ({ name, location })),
        input: { type: 'object', properties, required, additionalProperties: false },
        output: response.content['application/json'].schema,
        etag: response.headers?.ETag?.required === true,
      }
    }
  }
  if (allowed.size) throw Error('Missing operations: ' + [...allowed].join(', '))
}

export default {
  define: { COLLIE_ROUTES: JSON.stringify(routes) },
  ssr: { noExternal: true },
}
