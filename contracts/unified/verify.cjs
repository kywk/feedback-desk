const assert = require('node:assert/strict')
const fs = require('node:fs')
const yaml = require('yaml')
const Ajv = require('ajv/dist/2020')
const ajv = new Ajv({ strict: true, strictTypes: false, strictRequired: false })
require('ajv-formats')(ajv)
const read = file => fs.readFileSync(__dirname + '/' + file, 'utf8')
const doc = yaml.parse(read('openapi.yaml'))
assert.equal(doc.openapi, '3.1.0')
assert.deepEqual(doc.security, [{ bearer: [] }])

// Compile in document scope, including inline schemas with local references.
const base = 'urn:airedale:unified'
ajv.addKeyword('components')
ajv.addSchema({ $id: base, components: doc.components })
const resolve = item => {
  if (!item.$ref) return item
  assert.match(item.$ref, /^#\/components\/\w+\/[\w.-]+$/)
  const value = item.$ref.slice(2).split('/').reduce((parent, key) => parent[key], doc)
  assert(value, item.$ref)
  return value
}
function compile(schema) {
  if (schema.$ref) {
    resolve(schema)
    return ajv.getSchema(base + schema.$ref)
  }
  return ajv.compile(JSON.parse(JSON.stringify(schema, (key, value) =>
    key === '$ref' ? base + value : value)))
}
for (const name of Object.keys(doc.components.schemas)) {
  assert(compile({ $ref: '#/components/schemas/' + name }), name)
}
function media(item) {
  for (const body of Object.values(resolve(item).content || {})) {
    const validate = compile(body.schema)
    for (const example of Object.values(body.examples || {})) {
      assert(validate(example.value), ajv.errorsText(validate.errors))
    }
    if (body.example !== undefined) assert(validate(body.example), ajv.errorsText(validate.errors))
  }
}
const ops = new Map()
const routes = new Set()
const byTarget = new Map()
// Follow only registrars wired into the unified handler. Historical handlers
// still compile, so scanning every add() in the package would overstate coverage.
function mountedOperations() {
  const api = '../../services/airedale/internal/api/'
  const entry = read(api + 'http.go')
  const handler = entry.match(/^func handlerWithClock\(.*?\{\n([\s\S]*?)^\}/m)?.[1]
  assert(handler && /^func handlerWithVault\(.*?\{\n\s*return handlerWithClock\(p, vault, nil\)\n\}/m.test(entry) &&
    entry.includes('return NewWithVault(ctx, p, nil)') &&
    entry.includes('return handlerWithVault(p, v), nil'), 'Check unified API entry point')
  const sources = fs.readdirSync(__dirname + '/' + api)
    .filter(file => file.endsWith('.go') && !file.endsWith('_test.go'))
    .map(file => read(api + file)).join('\n')
  const mounted = new Map()
  for (const line of handler.split('\n').map(line => line.trim())) {
    if (!line || line.startsWith('//')) continue
    if (line.startsWith('mux.Handle("GET /readyz",') || line.startsWith('mux.HandleFunc(pattern,')) continue
    if (!/\b(?:route|mux)\b/.test(line) || /^(mux|route) := /.test(line) || line === 'return mux') continue
    const name = line.match(/^(register\w+)\(route\)$/)?.[1]
    assert(name, 'Unsupported API registration: ' + line)
    const body = sources.match(new RegExp('^func ' + name + '\\(add routes\\) \\{\\n([\\s\\S]*?)^\\}', 'm'))?.[1]
    assert(body, 'Missing registrar: ' + name)
    for (const raw of body.trim().split('\n')) {
      const call = raw.trim()
      if (!call || call.startsWith('//')) continue
      const match = call.match(/^add\("([A-Z]+) (\/[^"]+)", "(\w+)", \w+\)$/)
      assert(match, 'Unsupported route in ' + name + ': ' + call)
      const [, method, path, id] = match
      assert(!mounted.has(id), 'Duplicate mounted operation: ' + id)
      mounted.set(id, { method, path })
    }
  }
  assert.equal([...mounted.keys()].filter(id => !added.has(id) && !duke.has(id)).length, 158, 'U9 Airedale API operations')

  const relay = read('../../services/webhook-receiver/internal/relay/http.go')
  assert(!relay.includes('retention.Register('), 'Maintenance cannot use the public relay')
  const receiver = relay.match(/^func New\(.*?\{\n([\s\S]*?)^\}/m)?.[1]
  assert(receiver?.includes('mux.Handle(pattern, &handler)') && receiver.includes('return mux, nil'),
    'Check Receiver entry point')
  const registrations = receiver.split('\n').map(line => line.trim()).filter(line => line.startsWith('add('))
  assert.equal(registrations.length, 7, 'Receiver operations')
  for (const call of registrations) {
    const match = call.match(/^add\("([A-Z]+) (\/[^"]+)", "(\w+)", s\)$/)
    assert(match, 'Unsupported Receiver route: ' + call)
    const [, method, path, id] = match
    assert(!mounted.has(id), 'Duplicate mounted operation: ' + id)
    mounted.set(id, { method, path })
  }

  // Maintenance has its own optional loopback listener, separate from relay.New.
  const entrypoint = read('../../services/webhook-receiver/cmd/receiver/main.go').replace(/^\s*\/\/.*$/gm, '')
  const main = entrypoint.match(/^func main\(\) \{\n([\s\S]*?)^\}/m)?.[1]
  const listener = entrypoint.match(/^func startRetention\(.*?\{\n([\s\S]*?)^\}/m)?.[1]
  const config = entrypoint.match(/^func retentionConfig\(\).*?\{\n([\s\S]*?)^\}/m)?.[1]
  assert(main && main.includes('handler, e := relay.New(pool, routes)') && main.includes('mux.Handle("/", handler)') &&
    /^\tstartRetention\(pool\)$/m.test(main) && !main.includes('retention.Register('),
    'Check Receiver maintenance entry point')
  // Follow the validated address, client CA and grants into the private server.
  assert(config?.includes('addr := os.Getenv("RECEIVER_RETENTION_ADDR")') &&
    config.includes('host, port, err := net.SplitHostPort(addr)') &&
    config.includes('!net.ParseIP(host).IsLoopback()') &&
    config.includes('!roots.AppendCertsFromPEM(pem)') && config.includes('grants.Validate() != nil') &&
    /^\treturn addr, roots, grants, /m.test(config), 'Check Receiver maintenance configuration')
  assert(listener && /^\taddr, roots, grants, \w+, err := retentionConfig\(\)\s+if err != nil \{\s+log.Fatal\(err\)/m.test(listener) &&
    /^\tmux := http.NewServeMux\(\)\n\tretention.Register\(mux, pool, grants\)$/m.test(listener) &&
    listener.includes('srv := http.Server{Addr: addr, Handler: mux,') &&
    listener.includes('TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: roots}') &&
    listener.includes('srv.ListenAndServeTLS(os.Getenv("TLS_CERT"), os.Getenv("TLS_KEY"))'),
    'Check Receiver maintenance listener')
  const source = read('../../services/webhook-receiver/internal/retention/http.go')
  const register = source.match(/^func Register\(m \*http.ServeMux, .*?\{\n([\s\S]*?)^\}/m)?.[1]
  const prefix = register?.match(/^\tconst path = "([^"]+)"$/m)?.[1]
  const entries = register?.match(/for pattern, action := range map\[string\]string\{\n([\s\S]*?)\n\t\} \{\n\t\tm.HandleFunc\(pattern,/)
  assert(prefix && entries, 'Check Receiver retention.Register')
  const actions = new Map([
    ['read', 'readRetentionForReceiver'], ['policy', 'setRetentionForReceiver'],
    ['hold', 'holdResourceForReceiver'], ['preview', 'previewCleanupForReceiver'],
    ['execute', 'executeCleanupForReceiver'],
  ])
  for (const line of entries[1].trim().split('\n')) {
    const match = line.trim().match(/^"([A-Z]+) " \+ path(?: \+ "(\/\w+)")?:\s+"(\w+)",$/)
    assert(match, 'Unsupported maintenance route: ' + line)
    const [, method, suffix = '', action] = match
    const id = actions.get(action)
    assert(id && !mounted.has(id), 'Unknown or duplicate maintenance action: ' + action)
    mounted.set(id, { method, path: prefix + suffix })
    actions.delete(action)
  }
  assert.equal(actions.size, 0, 'Missing Receiver maintenance routes')
  return mounted
}
// S1-01 defines the contract. x-wave tracks the first serving wave.
const sdlc = new Map([
  ['readWorkflowDraft', ['/workflow/draft', 'S3', 'human-workspace-admin']],
  ['saveWorkflowDraft', ['/workflow/draft', 'S3', 'human-workspace-admin',
    'readWorkflowDraft', 'workflow.draft_saved']],
  ['validateWorkflowDraft', ['/workflow/validation', 'S3', 'human-workspace-admin',
    'readWorkflowDraft', 'workflow.validated']],
  ['publishWorkflowVersion', ['/workflow/versions', 'S3', 'human-workspace-admin',
    'readWorkflowDraft', 'workflow.published']],
  ['previewWorkflowTransfer', ['/tickets/{ticketId}/workflow-preview', 'S3', 'human-workspace-admin-and-ticket-operator',
    'readTicket', 'workflow.transfer_previewed']],
  ['transferTicketWorkflow', ['/tickets/{ticketId}/workflow-transfer', 'S3', 'human-workspace-admin-and-ticket-operator',
    'readTicket', 'workflow.transferred']],
  ['readBoard', ['/board', 'S2', 'workspace-member-filtered']],
  ['readWorkItem', ['/work-items/{id}', 'S1', 'workspace-member-filtered']],
  ['createWorkItem', ['/tickets/{ticketId}/work-items', 'S1', 'human-developer',
    'readTicket', 'work_item.created']],
  ['transitionWorkItem', ['/work-items/{id}/transitions', 'S1', 'human-developer',
    'readWorkItem', 'work_item.transitioned']],
  // S2 adds one single-card write. S3+ can append rows without changing earlier cases.
  ['actOnWorkItem', ['/work-items/{id}/actions', 'S2', 'human-developer',
    'readWorkItem', 'work_item.acted']],
  ['readDecision', ['/decisions/{id}', 'S4', 'engineer-or-human-reviewer']],
  ['voteDecision', ['/decisions/{id}/votes', 'S4', 'human-decision-voter',
    'readDecision', 'decision.voted']],
  ['readAgentResources', ['/agent-resources', 'S5', 'workspace-agent-manager']],
  ['previewAgentChange', ['/agent-resources/preview', 'S5', 'workspace-agent-manager',
    'readAgentResources', 'agent.previewed']],
  ['applyAgentChange', ['/agent-resources/apply', 'S5', 'workspace-agent-manager',
    'readAgentResources', 'agent.changed']],
  ['listSkills', ['/skills', 'S5', 'human-workspace-admin']],
  ['createSkillVersion', ['/skills', 'S5', 'human-workspace-admin',
    'listSkills', 'skill.submitted']],
  ['trialAgentBinding', ['/agent-resources/trials', 'S5', 'human-workspace-admin',
    'readAgentResources', 'agent.trialed']],
  ['readAgentClaim', ['/work-items/{id}/claim', 'S5', 'authorized-dispatch-participant']],
  ['claimWorkItem', ['/work-items/{id}/claim', 'S5', 'authorized-dispatch-participant',
    'readAgentClaim', 'agent.claim_decided']],
  ['confirmAgentAcceptance', ['/work-items/{id}/claim/acceptance', 'S5', 'trusted-synthetic-adapter',
    'readAgentClaim', 'agent.acceptance_recorded']],
  ['listRuns', ['/runs', 'S6', 'authorized-run-observer']],
  ['readRun', ['/runs/{id}', 'S6', 'authorized-run-participant']],
  ['reportRunEvent', ['/runs/{id}/events', 'S6', 'trusted-synthetic-adapter', 'readRun', 'run.event_recorded']],
  ['controlRun', ['/runs/{id}/actions', 'S6', 'authorized-human-run-controller', 'readRun', 'run.control_recorded']],
  ['readRules', ['/rules', 'S7', 'authorized-rule-reader']],
  ['previewRuleChange', ['/rules/preview', 'S7', 'authorized-rule-editor',
    'readRules', 'rule.previewed']],
  ['applyRuleChange', ['/rules/apply', 'S7', 'authorized-human-rule-editor',
    'readRules', 'rule.changed']],
  ['readMemory', ['/memory', 'S7', 'authorized-memory-reader']],
  ['proposeMemory', ['/memory/proposals', 'S7', 'authorized-memory-participant',
    'readMemory', 'memory.proposed']],
  ['reviewMemory', ['/memory/reviews', 'S7', 'human-workspace-admin',
    'readMemory', 'memory.reviewed']],
  ['listMarkdownSources', ['/markdown', 'S7', 'authorized-human-exporter']],
  ['exportMarkdown', ['/markdown/export', 'S7', 'authorized-human-exporter',
    'listMarkdownSources', 'markdown.exported']],
  ['readRunContext', ['/runs/{id}/context', 'S7', 'authorized-run-participant']],
  ['supplementRunContext', ['/runs/{id}/context', 'S7', 'authorized-human-run-controller',
    'readRunContext', 'context.evaluated']],
  ['readRunHandoff', ['/runs/{id}/handoff', 'S7', 'authorized-run-participant']],
  ['recordRunHandoff', ['/runs/{id}/handoff', 'S7', 'authorized-run-participant',
    'readRunHandoff', 'handoff.recorded']],
  ['readNotificationPreferences', ['/notification-preferences', 'S9', 'workspace-member']],
  ['setNotificationPreferences', ['/notification-preferences', 'S9', 'notification-preference-editor',
    'readNotificationPreferences', 'notifications.preferences_changed']],
  ['listInbox', ['/inbox', 'S9', 'workspace-member']],
  ['readDeliveries', ['/tickets/{ticketId}/deliveries', 'S8', 'authorized-delivery-reader']],
  ['planDelivery', ['/tickets/{ticketId}/deliveries/plans', 'S8', 'authorized-delivery-planner',
    'readDeliveries', 'delivery.planned']],
  ['actOnDelivery', ['/tickets/{ticketId}/deliveries/actions', 'S8', 'authorized-delivery-operator',
    'readDeliveries', 'delivery.requested']],
  ['decideDelivery', ['/tickets/{ticketId}/deliveries/decisions', 'S8', 'authorized-human-delivery-reviewer',
    'readDeliveries', 'delivery.decided']],
  ['reportDeliveryEvidence', ['/tickets/{ticketId}/deliveries/evidence', 'S8', 'trusted-synthetic-adapter',
    'readDeliveries', 'delivery.observed']],
])
const sdlcEvents = resolve(doc['x-events'].sdlc).oneOf.flatMap(branch => branch.properties.kind.enum)
assert.equal(new Set(sdlcEvents).size, sdlcEvents.length)
function checkSdlc(path, op, header) {
  const id = op.operationId
  const [suffix, wave, access, source, event] = sdlc.get(id)
  assert.equal(path, '/api/v1/workspaces/{workspaceId}' + suffix, id)
  assert.equal(op['x-wave'], wave, id)
  if (['S1', 'S2', 'S3', 'S4', 'S5', 'S6', 'S7', 'S8', 'S9'].includes(wave)) assert(mounted.has(id), id)
  assert.equal(op['x-access'], access, id)
  const callers = access === 'trusted-synthetic-adapter' ? ['api']
    : access === 'authorized-dispatch-participant' ? ['web', 'api', 'agent-mcp', 'bridge'] : ['web', 'api']
  assert.deepEqual(op['x-callers'], callers, id)
  assert.deepEqual(op.security ?? doc.security, [{ bearer: [] }], id)
  assert.equal(header('If-Match'), Boolean(source), id)
  assert.equal(op['x-if-match-source'], source, id)
  assert.equal(op['x-event'], event, id)
  const success = op.responses[['publishWorkflowVersion', 'createWorkItem'].includes(id) ? 201 : 200]
  const cache = success.headers['Cache-Control']
  assert(cache.required && cache.schema.const === 'no-store', id)
  if (!source) return assert.equal(op.requestBody, undefined, id)
  assert.equal(op.requestBody.required, true, id)
  for (const name of ['If-Match', 'Idempotency-Key']) {
    assert(op.parameters.some(p => p.$ref === '#/components/parameters/' + name), id)
  }
  const body = resolve(success.content['application/json'].schema)
  assert(body.required.includes('receipt'), id)
  assert.equal(body.properties.receipt.$ref, '#/components/schemas/SdlcReceipt', id)
}
const hub = new Map([
  ['readOverview', ['get', 'overview']],
  ['readFavorites', ['get', 'favorites']],
  ['replaceFavorites', ['put', 'favorites']],
  ['lookupFavoritesReceipt', ['post', 'favorites/receipt-lookup']],
])
function checkHub(path, method, op, params, header) {
  const id = op.operationId
  assert.equal(method, hub.get(id)[0], id)
  assert.equal(path, '/api/v1/organizations/{organizationId}/me/' + hub.get(id)[1], id)
  assert.equal(op['x-wave'], 'W3', id)
  assert(mounted.has(id), id)
  assert.deepEqual(op.parameters[0], { $ref: '#/components/parameters/organizationId' }, id)
  if (method === 'put') {
    for (const name of ['If-Match', 'Idempotency-Key']) {
      assert(op.parameters.some(p => p.$ref === '#/components/parameters/' + name), id)
    }
  }
  assert.equal(op['x-access'], 'active-organization-human-self', id)
  assert.deepEqual(op['x-callers'], ['web'], id)
  assert.deepEqual(op.security ?? doc.security, [{ bearer: [] }], id)
  const names = ['organizationId']
  if (id === 'readOverview') names.push('kind', 'limit', 'cursor', 'include')
  if (method === 'put') names.push('If-Match', 'Idempotency-Key')
  assert.deepEqual(params.map(p => p.name).sort(), names.sort(), id)
  assert.equal(header('If-Match'), method === 'put', id)
  assert.equal(op['x-if-match-source'], method === 'put' ? 'readFavorites' : undefined, id)
  if (method === 'get') assert.equal(op.requestBody, undefined, id)
  else assert.equal(op.requestBody.required, true, id)
  const headers = op.responses[200].headers
  assert.deepEqual(headers['Cache-Control'], { required: true, schema: { const: 'no-store' } }, id)
  if (method === 'get') assert.deepEqual(headers.ETag.schema, doc.components.parameters['If-Match'].schema, id)
}
const membershipLookups = new Set()
for (const scope of ['workspace', 'organization']) {
  const name = scope === 'workspace' ? 'Workspace' : 'Organization'
  const id = 'lookup' + name + 'MembershipReceipt'
  membershipLookups.add(id)
  const basePath = '/api/v1/' + scope + 's/{' + scope + 'Id}/'
  const op = doc.paths[basePath + 'membership-receipt-lookup'].post
  assert.equal(op.operationId, id)
  assert.equal(op['x-wave'], 'W5', id)
  assert.equal(op['x-status'], 'local', id)
  assert.deepEqual(op['x-callers'], ['web'], id)
  assert.deepEqual(op.parameters, [{ $ref: '#/components/parameters/' + scope + 'Id' }], id)
  assert.equal(op.requestBody.required, true, id)
  const members = doc.paths[basePath + 'members']
  const member = doc.paths[basePath + 'members/{userId}']
  for (const action of [op, members.get, member.get, member.put, member.delete]) {
    assert.equal(action['x-access'], scope + '-admin', action.operationId)
    assert.deepEqual(action.security ?? doc.security, [{ bearer: [] }], action.operationId)
    assert.deepEqual(action.responses[200].headers['Cache-Control'],
      { required: true, schema: { const: 'no-store' } }, action.operationId)
  }
  assert.deepEqual(member.get.responses[200].headers.ETag.schema, doc.components.parameters['If-Match'].schema)
}
const groupLookup = 'lookupOrganizationGroupReceipt'
const directory = new Map([
  ['readAccessMatrix', ['get', 'access-matrix', ['cursor', 'limit', 'search', 'groupId', 'workspaceIds']]],
  ['listOrganizationGroups', ['get', 'groups', ['cursor', 'limit', 'search']]],
  ['createOrganizationGroup', ['post', 'groups']],
  ['readOrganizationGroup', ['get', 'groups/{groupId}']],
  ['replaceOrganizationGroup', ['put', 'groups/{groupId}']],
  ['deleteOrganizationGroup', ['delete', 'groups/{groupId}']],
  [groupLookup, ['post', 'group-receipt-lookup']],
])
for (const [id, [method, suffix, query = []]] of directory) {
  const op = doc.paths['/api/v1/organizations/{organizationId}/' + suffix][method]
  const conditional = method === 'put' || method === 'delete'
  const headers = conditional ? ['Idempotency-Key', 'If-Match'] : id === 'createOrganizationGroup' ? ['Idempotency-Key'] : []
  assert.equal(op.operationId, id)
  assert.equal(op['x-wave'], 'W6', id)
  assert.equal(op['x-access'], 'organization-admin', id)
  assert.deepEqual(op['x-callers'], ['web'], id)
  assert.deepEqual(op.security ?? doc.security, [{ bearer: [] }], id)
  const params = op.parameters.map(resolve)
  assert.deepEqual(params.filter(p => p.in === 'query').map(p => p.name), query, id)
  assert.deepEqual(params.filter(p => p.in === 'header').map(p => p.name), headers, id)
  assert(params.every(p => Boolean(p.required) === (p.in !== 'query')), id)
  assert.equal(op['x-if-match-source'], conditional ? 'readOrganizationGroup' : undefined, id)
  if (method === 'post' || method === 'put') assert.equal(op.requestBody.required, true, id)
  else assert.equal(op.requestBody, undefined, id)
  const result = op.responses[200].headers
  assert.deepEqual(result['Cache-Control'], { required: true, schema: { const: 'no-store' } }, id)
  if (method === 'get') assert.deepEqual(result.ETag.schema, doc.components.parameters['If-Match'].schema, id)
}
function checkDuke(method, op, params, header) {
  const id = op.operationId
  const policy = op['x-idempotency']
  const source = op['x-if-match-source']
  assert.deepEqual(op['x-acceptance'], ['D' + op['x-wave'][1]], id)
  const required = params.filter(p => p.required && ['cookie', 'query'].includes(p.in))
  const expected = {
    authorizeDesktop: ['response_type', 'client_id', 'redirect_uri', 'state', 'code_challenge',
      'code_challenge_method', 'scope'].map(name => 'query:' + name),
    readDesktopGrant: ['cookie:desktop_transaction'],
    decideDesktopGrant: ['cookie:desktop_transaction'],
    finishOidcV2: ['cookie:oidc_transaction'],
    listArtifacts: ['query:visitId'],
  }[id] ?? []
  assert.deepEqual(required.map(p => p.in + ':' + p.name).sort(), expected.sort(), id)
  const read = method === 'get' || id === 'lookupOperationReceipt'
  assert.equal(policy, read ? 'read' : 'operation-key', id)
  const create = ['exchangeDesktopCode', 'loginLocalV2', 'startOidcV2', 'finishOidcV2'].includes(id)
  assert.equal(Boolean(source), !read && !create, id)
  if (method === 'get' || method === 'delete') assert.equal(op.requestBody, undefined, id)
  else {
    assert.equal(op.requestBody.required, true, id)
    const type = id === 'exchangeDesktopCode' ? 'application/x-www-form-urlencoded' : 'application/json'
    assert.deepEqual(Object.keys(op.requestBody.content), [type], id)
    media(op.requestBody)
  }
  assert.equal(header('Idempotency-Key'), policy === 'operation-key', id)
  assert.equal(header('If-Match'), Boolean(source), id)
  for (const name of ['If-Match', 'Idempotency-Key']) {
    const matches = params.filter(p => p.in === 'header' && p.name.toLowerCase() === name.toLowerCase())
    assert.deepEqual(matches, header(name) ? [doc.components.parameters[name]] : [], id)
  }
  if (source) {
    const readOp = duke.get(source)
    assert(readOp && Object.values(doc.paths).some(item => item.get === readOp), id)
    assert.equal(resolve(readOp.responses[200]).headers.ETag.required, true, id)
  }
  const redirect = { authorizeDesktop: 302, decideDesktopGrant: 303 }[id]
  if (redirect) {
    const result = op.responses[redirect]
    assert.equal(result.headers.Location.required, true, id)
    assert.deepEqual(result.headers['Referrer-Policy'], { required: true, schema: { const: 'no-referrer' } }, id)
    assert.equal(result.content, undefined, id)
  } else {
    const success = op.responses[200] ?? op.responses[201] ?? op.responses[202]
    assert(success, id)
    const type = { streamMyEvents: 'text/event-stream', readArtifactContent: 'application/octet-stream' }[id]
    assert.deepEqual(Object.keys(success.content), [type || 'application/json'], id)
    if (method === 'get' && !['streamMyEvents', 'readClientCapabilities'].includes(id)) {
      assert.deepEqual(success.headers.ETag, { required: true, schema: doc.components.parameters['If-Match'].schema }, id)
    }
  }
  for (const [code, response] of Object.entries(op.responses)) {
    const result = resolve(response)
    assert.deepEqual(result.headers['Cache-Control'], { required: true, schema: { const: 'no-store' } }, id)
    if (id === 'readArtifactContent' && ['200', '206'].includes(code)) {
      assert.deepEqual(result.content['application/octet-stream'].schema, { type: 'string', format: 'binary' }, id)
      assert.equal(result.headers['X-Content-Type-Options'].schema.const, 'nosniff', id)
      if (code === '206') assert.equal(result.headers['Content-Range'].required, true, id)
    }
    if (Number(code) >= 400) {
      if (['authorizeDesktop', 'exchangeDesktopCode'].includes(id)) {
        assert.equal(result.content['application/json'].schema.$ref, '#/components/schemas/OAuthError', id)
      } else if (id === 'importAnnotations' && code === '400') {
        assert(result.content['application/json'].schema.required.includes('index'), id)
      } else assert.equal(response.$ref, '#/components/responses/Error' + code + 'V2', id)
    }
    media(response)
  }
}

const { legacy, duke } = require('./duke.cjs')(doc)
const added = require('./sdlc-map.cjs')({ ...doc, paths: legacy })
const mounted = mountedOperations()
for (const id of directory.keys()) assert(mounted.has(id), id)
const localTable = read('README.md').split('| 範圍 | 已掛載的 operationId |')[1]?.split('\n\n')[0]
assert(localTable, 'Missing local operation inventory')
const documented = Array.from(localTable.matchAll(/`(\w+)`/g), match => match[1])
assert.deepEqual(documented.sort(), [...mounted.keys()].sort(), 'Local operation inventory')
const unauthenticated = ['loginLocal', 'startOidc', 'finishOidc', 'startPublicReport', 'exchangeAgentPairing']
for (const [path, methods] of Object.entries(doc.paths)) {
  for (const [method, op] of Object.entries(methods)) {
    const id = op.operationId
    assert(id && !ops.has(id), id)
    ops.set(id, op)
    byTarget.set(id, { path, method: method.toUpperCase() })
    const route = method + ' ' + path.replace(/\{\w+\}/g, '{}')
    assert(!routes.has(route), route)
    routes.add(route)
    assert.equal(op['x-status'], mounted.has(id) ? 'local' : 'planned', id + ' x-status')
    const isDuke = duke.has(id)
    if (!isDuke) assert(mounted.has(id), id + ' v1 must stay local')
    if (path.includes('/retention')) {
      const receiver = path.startsWith('/ops/')
      assert.equal(op['x-wave'], 'U9', id)
      assert.deepEqual(op['x-acceptance'], ['E12'], id)
      assert(mounted.has(id), id)
      assert.deepEqual(op['x-callers'], [receiver ? 'receiver-admin' : 'admin'], id)
      assert.equal(op['x-access'], receiver ? 'receiver-operator'
        : id === 'setOrganizationRetention' ? 'organization-admin' : 'retention-admin', id)
      assert.deepEqual(op.security ?? doc.security, receiver ? [{ receiverMaintenance: [] }] : [{ bearer: [] }], id)
    }
    if (!isDuke && !added.has(id)) {
      assert.match(op['x-wave'], /^U[1-9]$/)
      for (const test of op['x-acceptance']) assert.match(test, /^E(0[1-9]|1[0-2])$/)
    }
    assert(op['x-access'] && op['x-callers'].length && op['x-acceptance'].length, id)
    const security = op.security || doc.security
    if (!isDuke) assert.equal(security.length === 0, unauthenticated.includes(id), id)
    for (const rule of security) {
      assert(Object.keys(rule).length)
      for (const key of Object.keys(rule)) assert(doc.components.securitySchemes[key], id)
    }
    const params = (isDuke ? op.parameters ?? [] : op.parameters).map(resolve)
    assert.deepEqual(params.filter(p => p.in === 'path' && p.required).map(p => p.name).sort(),
      Array.from(path.matchAll(/{(\w+)}/g), m => m[1]).sort(), id)
    assert.equal(new Set(params.map(p => p.in + ':' + p.name)).size, params.length, id)
    for (const p of params) compile(p.schema)
    const header = name => params.some(p => p.name === name && p.in === 'header' && p.required)
    if (isDuke) {
      checkDuke(method, op, params, header)
      continue
    }
    if (sdlc.has(id)) checkSdlc(path, op, header)
    if (hub.has(id)) checkHub(path, method, op, params, header)
    if (sdlc.has(id) && method !== 'get') {
      assert(header('If-Match'), id)
      assert(op['x-if-match-source'] && op['x-event'], id)
    }
    const policy = method === 'get' || id === 'lookupFavoritesReceipt' || id === groupLookup || membershipLookups.has(id) ? 'read' : ['reportMcp', 'claimMcp'].includes(id) ? 'tool-arguments'
      : ['receivejira', 'receivegitlab'].includes(id) ? 'binding-event' : 'operation-key'
    assert.equal(op['x-idempotency'], policy, id)
    assert.equal(header('Idempotency-Key'), policy === 'operation-key', id)
    if ((path.includes('/retention') && method === 'post') || ['put', 'patch', 'delete'].includes(method) ||
        ['switchWorkspace', 'acceptTicket', 'postMessage', 'supplementTicket', 'controlTicket', 'assistTicket', 'inspectTicketAction', 'cancelTask',
          'reconcileOperation', 'completeUpload', 'reviewKnowledge', 'changeCaseLink', 'importSource',
          'quarantineDelivery', 'replayDelivery', 'replayNotification'].includes(id)) {
      assert(header('If-Match'), id)
    }
    const errors = [400, 401, 403, 404, 409, 422, 429, 503]
    if (header('If-Match')) errors.push(412, 428)
    for (const code of errors) assert.equal(op.responses[code]?.$ref, '#/components/responses/Error' + code, id)
    if (op.requestBody) media(op.requestBody)
    assert(Object.keys(op.responses).some(code => code.startsWith('2')), id)
    for (const response of Object.values(op.responses)) media(response)
    if (method === 'get') assert(resolve(op.responses[200]).headers.ETag.required, id)
  }
}
for (const [id, route] of mounted) assert.deepEqual(byTarget.get(id), route, 'Mounted route: ' + id)
assert.equal(ops.size - duke.size, 229, 'v1 operations')
assert.equal(ops.size - duke.size, 170 + added.size, 'U9, SDLC and workspace routes')
assert.equal(duke.size, 59, 'ADR 0030 A1–A5 operations')
assert.deepEqual(new Set([...sdlc.keys(), ...hub.keys(), ...membershipLookups, ...directory.keys()]), new Set(added.keys()))
const declaredEvents = []
for (const [id, row] of added) {
  if (row.method === 'GET' || hub.has(id) || membershipLookups.has(id) || directory.has(id)) continue
  const op = ops.get(id)
  const source = op['x-if-match-source']
  assert.equal(byTarget.get(source)?.method, 'GET', id)
  assert(ops.get(source).responses[200].headers.ETag.required, source)
  declaredEvents.push(op['x-event'])
}
assert.deepEqual(sdlcEvents.sort(), declaredEvents.sort())
assert.deepEqual(byTarget.get('switchWorkspace'), { path: '/api/v1/auth/session/workspace', method: 'POST' })
const switchOp = ops.get('switchWorkspace')
assert.deepEqual(switchOp.security ?? doc.security, [{ bearer: [] }])
assert.equal(switchOp.requestBody.required, true)
const cache = switchOp.responses[200].headers['Cache-Control']
assert(cache.required && cache.schema.const === 'no-store')
const maintenance = Object.entries(doc.paths)
  .filter(([path]) => path.startsWith('/ops/v1/routes/{routeId}/retention'))
  .flatMap(([, methods]) => Object.values(methods))
assert.equal(maintenance.length, 5)
for (const op of maintenance) {
  const security = op.security ?? doc.security
  assert(security.length && security.every(option =>
    Object.keys(option).some(name => doc.components.securitySchemes[name].type === 'mutualTLS')),
  op.operationId + ' requires mutual TLS on every authorization path')
}
const webhook = doc.webhooks.ticketStatus.post
assert.equal(webhook['x-status'], 'local', webhook.operationId)
assert.deepEqual(webhook.security, [{ signature: [] }])
assert(webhook.parameters.some(p => p.required && p.name === 'X-Timestamp'))
media(webhook.requestBody)

// Legacy manifests are regression inputs only. No runtime routing uses this table.
const expected = new Set()
const sources = {
  airedale: 'airedale/openapi', collie: 'collie/openapi', integrations: 'integrations/openapi',
  r6: 'agents/r6-admin.openapi', r7: 'agents/r7.openapi', r9: 'agents/r9.openapi',
}
for (const [source, file] of Object.entries(sources)) {
  for (const [path, methods] of Object.entries(yaml.parse(read('../' + file + '.yaml')).paths)) {
    for (const [method, op] of Object.entries(methods)) {
      if (op.operationId) expected.add([source, method.toUpperCase(), path, op.operationId].join('\t'))
    }
  }
  if (source === 'integrations') assert.equal(expected.size, 143)
}
const manifestCount = expected.size
const extra = new Set()
for (const line of read('migration.tsv').trim().split('\n').slice(1)) {
  const fields = line.split('\t')
  const [source, method, path, id, target, caller] = fields
  assert(fields.length === 6 && caller && ops.has(target) && !duke.has(target), line)
  const key = [source, method, path, id].join('\t')
  const destination = byTarget.get(target)
  assert.equal(destination.method, method, key)
  if (id !== 'route' && ops.has(id)) assert.equal(target, id, key)
  if (id === 'route') {
    if (path.includes('/retention')) assert.equal(destination.path, path, key)
    assert(!extra.has(key), key)
    extra.add(key)
  } else assert(expected.delete(key), key)
}
assert.deepEqual([...expected], [])
assert.equal(extra.size, 21)
for (const id of ['createTicket', 'readTicket', 'supplementTicket', 'acceptTicket', 'controlTicket',
  'cancelTask', 'readOperation', 'reconcileOperation', 'readTask', 'claimMcp', 'reportCleanup']) {
  assert(ops.has(id), id)
}
const claimTools = Object.keys(require('../agents/operations.json').operations)
  .filter(name => name.startsWith('task_') && name !== 'task_pair')
assert.deepEqual(ops.get('claimMcp')['x-tools'], claimTools)
const actions = doc.components.schemas.Control.oneOf.flatMap(branch => {
  const action = branch.properties.action
  return action.enum || [action.const]
})
assert.deepEqual(Object.values(ops.get('controlTicket')['x-action-waves']).flat().sort(), actions.sort())
const waves = ops.get('controlTicket')['x-action-waves']
assert.deepEqual(ops.get('controlTicket')['x-local-actions'], [...waves.U3, ...waves.U4, ...waves.U5])
const tools = ops.get('reportMcp')['x-tools']
const names = doc.components.schemas.ReportingMcpRequest.oneOf.at(-1).properties.params.oneOf
assert.deepEqual(names.map(x => x.properties.name.enum[0]).sort(), Object.keys(tools).sort())
for (const target of Object.values(tools)) assert(ops.get(target)['x-callers'].includes('mcp'))
require('./examples.cjs')({ doc, ops, compile, resolve })
console.log('Unified contract:', ops.size, 'operations,', mounted.size, 'local,', ops.size - mounted.size,
  'planned, 1 local webhook,', manifestCount, 'mapped operations +', extra.size, 'historical routes')
