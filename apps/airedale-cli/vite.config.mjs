import { readFileSync } from 'node:fs'
import { parse } from 'yaml'

// Only embed the public operations used by the CLI. Resolve local references at build time.
const spec = parse(readFileSync('../../contracts/unified/openapi.yaml', 'utf8'))
const allowed = new Set([
  'readClientCapabilities',
  'createTicket', 'listTickets', 'readTicket', 'updateTicket',
  'deleteTicket', 'postMessage', 'listMessages', 'acceptTicket',
  'listAcceptances', 'controlTicket', 'readTask', 'cancelTask',
  'listSources', 'createSource', 'readSource', 'updateSource',
  'deleteSource', 'importSource', 'readWorkbench', 'listDecisions', 'assistTicket', 'listVisibleSources',
  'listTicketEvents', 'listTicketJobs', 'listTicketReceipts', 'readOperation',
  'loginLocal', 'readPrincipal', 'readSession', 'logout',
  'switchWorkspace', 'listOrganizations', 'createOrganization', 'readOrganization',
  'updateOrganization', 'createLocalUser', 'listOrganizationMembers', 'readOrganizationMember',
  'putOrganizationMember', 'removeOrganizationMember', 'listWorkspaceMembers', 'readWorkspaceMember',
  'putWorkspaceMember', 'removeWorkspaceMember', 'listServiceAccounts', 'createServiceAccount',
  'readServiceAccount', 'updateServiceAccount', 'listWorkspaces', 'createWorkspace',
  'readWorkspace', 'updateWorkspace', 'issueToken', 'listTokens',
  'readToken', 'revokeToken', 'listConnections', 'createConnection',
  'readConnection', 'updateConnection', 'probeConnection', 'listConnectionGrants',
  'grantConnection', 'readConnectionGrant', 'revokeConnectionGrant', 'registerAgentProvider',
  'startPublicReport', 'createPublicTicket', 'markRead', 'listHandoffs',
  'editMessage', 'withdrawMessage', 'startUpload', 'readUpload',
  'uploadContent', 'completeUpload', 'listAttachments', 'downloadAttachment',
  'listDrafts', 'createDraft', 'updateDraft', 'actOnDraft',
  'inspectTickets', 'inspectTicketAction', 'reportMcp', 'listAgentRegistry',
  'defineAgent', 'readAgentDefinition', 'issueAgentPairing', 'exchangeAgentPairing',
  'readAgentInstance', 'revokeAgentInstance', 'readAnalysis', 'readAnalysisPolicy',
  'replaceAnalysisPolicy', 'listRepositories', 'createRepository', 'readRepository',
  'replaceRepository', 'readResolution', 'changeCaseLink', 'verifyDeployment',
  'inviteAcceptance', 'supplementTicket', 'reconcileOperation', 'listTasks',
  'claimMcp',
  'setAgentBinding', 'syncAgentCatalog', 'readAgentProvider',
  'listAgentCatalog', 'saveAgentRules', 'readAgentRules',
  'activateAgentRules', 'listTicketAgents', 'selectTicketAgent',
  'startAgentTrial', 'listAgentEvents', 'listAgentUsage',
  'listAgentAudit', 'readBudget', 'replaceBudget',
])
const routes = {}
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
    if (op.operationId === 'readClientCapabilities' && op['x-status'] !== 'local') continue
    const properties = {}
    const required = []
    const parameters = expand([...(methods.parameters ?? []), ...(op.parameters ?? [])])
    for (const param of parameters) {
      properties[param.name] = param.schema
      if (param.required) required.push(param.name)
    }
    const body = expand(op.requestBody)
    if (body?.content['application/json']) {
      properties.body = body.content['application/json'].schema
      required.push('body')
    }
    const status = Number(Object.keys(op.responses).find(key => key.startsWith('2')))
    const response = expand(op.responses[status])
    if (!response.content) throw Error(op.operationId)
    routes[op.operationId] = {
      access: op['x-access'], availability: op['x-status'], wave: op['x-wave'],
      auth: op.security?.length !== 0,
      method: method.toUpperCase(), path, status, summary: op.summary ?? response.description,
      parameters: parameters.map(({ name, in: location }) => ({ name, location })),
      input: { type: 'object', properties, required, additionalProperties: false },
      output: response.content['application/json']?.schema,
      etag: response.headers?.ETag?.required === true,
    }
  }
}
if (allowed.size) throw Error('Missing operations: ' + [...allowed].join(', '))

export default {
  define: { __ROUTES__: JSON.stringify(routes) },
  ssr: { noExternal: true },
}
