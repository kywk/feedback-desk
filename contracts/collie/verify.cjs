const assert = require('node:assert/strict')
const Ajv = require('ajv/dist/2020')
const ajv = new Ajv({strict: true})
require('ajv-formats')(ajv)

module.exports = function verify(doc, examples) {
  const {schemas, parameters, responses} = doc.components
  // Resolve local JSON Schema references without treating OpenAPI as a schema.
  ajv.addKeyword('components')
  ajv.addSchema({$id: 'urn:collie:schemas', components: {schemas}})
  const validate = name => ajv.getSchema('urn:collie:schemas#/components/schemas/' + name)
  for (const [name, schema] of Object.entries(schemas)) {
    if (name.endsWith('Page') && name !== 'AgentChoicePage') {
      const item = schema.properties.items.items.$ref.split('/').pop()
      examples[name] = {items: [examples[item]], nextCursor: null}
    }
    const check = validate(name)
    assert(check(examples[name]), name + JSON.stringify(check.errors))
    assert(!check({...examples[name], passwordHash: 'forbidden'}), name)
  }
  const test = (name, patch, expected = false) =>
    assert.equal(validate(name)({...examples[name], ...patch}), expected, name)
  test('Principal', {subject: undefined})
  test('OidcCallback', {state: ''})
  test('ExternalVerification', {proof: undefined, email: 'demo@example.invalid'})
  test('ExternalVerification', {instanceKey: 'other'})
  test('WorkspaceInput', {templateId: undefined}, true)
  test('WorkspaceInput', {organizationId: examples.Organization.organizationId})
  test('Workspace', {defaults: undefined})
  for (const roles of [[], ['developer','developer'], ['platform_admin']]) test('Membership', {roles})
  for (const key of ['secretRef','members','grants','credentials','connectionId']) {
    test('TemplateDefaults', {[key]: 'forbidden'})
  }
  test('TemplateRoute', {providerId: examples.OidcStart.providerId})
  test('TemplateDefaults', {minimumConfidence: 2})
  const sources = require('../agents/operations.json').sources
  for (const [kind, allowed] of Object.entries(sources)) {
    for (const protocol of new Set(Object.values(sources).flat())) {
      test('AgentProviderInput', {kind, protocol}, allowed.includes(protocol))
    }
  }
  test('AgentProviderInput', {kind: undefined})
  test('ConnectionInput', {kind: 'a2a'})
  test('ConnectionInput', {kind: 'corgi', authScheme: 'bearer'})
  for (const authScheme of ['bearer', 'api_key']) test('ConnectionInput', {kind: 'a2a', authScheme}, true)
  const checks = {transport: 'allowed', identity: 'allowed', discover: 'allowed',
    invoke: 'unknown', read: 'unknown', cancel: 'unknown', createSubproject: 'unknown'}
  for (const kind of ['llm', 'mcp', 'bridge', 'corgi', 'a2a']) {
    const ai = {kind, ...(kind === 'a2a' ? {authScheme: 'bearer'} : {})}
    test('Connection', ai)
    test('Connection', {...ai, checks})
    test('Connection', {...ai, version: 1})
    test('Connection', {...ai, version: 1, checks}, true)
  }
  test('AgentSync', {state: 'ready', lastSuccessAt: null})
  test('AgentSync', {state: 'ready', lastSuccessAt: '2030-01-01T00:00:00Z'}, true)
  test('AgentChoicePage', {items: []}, true)
  test('AgentChoicePage', {nextCursor: null})
  test('AgentChoiceItem', {role: 'admin'})
  test('AgentChoiceItem', {mode: 'consultation'})
  test('AgentChoiceItem', {providerId: examples.AgentChoice.definitionId})
  test('AgentTrial', {confirmed: false})
  test('AgentTrial', {ticketId: examples.AgentChoice.definitionId})
  test('AgentRules', {candidates: []}, true)
  test('AgentRuleView', {version: undefined})
  test('AgentRuleView', {version: 0}, true)
  test('AgentActivation', {version: 0})
  test('AgentTarget', {definitions: []}, true)
  test('AgentTarget', {definitions: [{role: 'pm'}]})
  test('AgentCandidate', {priority: -1})
  test('AgentCandidate', {dataLevel: 'all'})
  test('AgentMeter', {amount: 0})
  test('AgentMeter', {quality: 'estimated', amount: 0})
  test('AgentMeter', {quality: 'measured', amount: 0, currency: 'TWD'}, true)
  test('AgentEvent', {reasoning: 'private'})
  test('GrantInput', {actions: []})
  test('GrantInput', {workspaceId: examples.Workspace.workspaceId})
  test('ConnectionInput', {privateWorkspaceId: examples.Workspace.workspaceId}, true)
  test('ConnectionInput', {endpoint: 'https://demo@jira.invalid'})
  assert(validate('SecretInput')({provider: 'external', secretRef: 'demo/key'}))
  test('SecretInput', {secretRef: 'demo/key'})
  test('SecretInput', {provider: 'external'})
  for (const key of ['value','secretRef','ciphertext','masterKey']) test('Secret', {[key]: 'forbidden'})
  test('Token', {accessToken: 'forbidden'})
  test('IssueToken', {kind: 'inspection'})
  test('IssueToken', {kind: 'service', scopes: ['inspection:write']})
  test('IssueToken', {kind: 'inspection', scopes: ['inspection:write']}, true)
  const strong = ajv.compile(parameters['If-Match'].schema)
  assert(strong('"v1"') && !strong('W/"v1"') && !strong('*'))
  for (const [key, response] of Object.entries(responses)) {
    const {schema, example} = response.content['application/json']
    const check = ajv.compile(schema)
    assert(check(example), key)
    assert(!check({...example, code: key === 'Error404' ? 'forbidden' : 'not_found'}))
    assert(!check({...example, secret: 'forbidden'}))
  }

  assert.deepEqual(doc.security, [{bearer: []}])
  let count = 0
  for (const [path, methods] of Object.entries(doc.paths)) {
    for (const [method, op] of Object.entries(methods)) {
      if (!op.tags?.includes('WorkspaceAdministration')) continue
      count++
      const params = op.parameters.map(p => parameters[p.$ref.split('/').pop()])
      const names = params.map(p => p.name)
      const match = ['put','delete'].includes(method) || /\/(rotate|probe)$/.test(path)
      assert.deepEqual(op.security, path.startsWith('/api/v1/auth/') && method === 'post' ? [] : undefined)
      assert.equal(names.includes('Idempotency-Key'), method === 'post')
      assert.equal(names.includes('If-Match'), match)
      for (const p of params) {
        ajv.compile(p.schema)
        if (p.in !== 'query') assert(p.required)
      }
      for (const status of [400,401,403,404,422,429,503,...(match ? [412,428] : []),...(method === 'get' ? [] : [409])]) {
        assert.equal(op.responses[status].$ref, '#/components/responses/Error' + status)
        assert(responses['Error' + status])
      }
      const success = op.responses[200]
      assert.equal(Boolean(op.requestBody), ['post','put'].includes(method) && op.operationId !== 'probeConnection')
      if (op.requestBody) assert(op.requestBody.required)
      for (const media of [success, op.requestBody].filter(Boolean)) {
        assert(schemas[media.content['application/json'].schema.$ref.split('/').pop()])
      }
      if (op.operationId.startsWith('list')) {
        assert(names.includes('cursor') && names.includes('limit'))
      } else if (method === 'get') assert.deepEqual(success.headers.ETag.schema, parameters['If-Match'].schema)
      if (op.security || op.operationId === 'issueToken') assert.equal(success.headers['Cache-Control'].schema.const, 'no-store')
    }
  }
  assert.equal(count, 53)
}
