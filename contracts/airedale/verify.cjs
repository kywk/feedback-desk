const assert = require('node:assert/strict')
const fs = require('node:fs')
const yaml = require('yaml')
const Ajv = require('ajv/dist/2020')
const load = name => yaml.parse(fs.readFileSync(__dirname + '/' + name + '.yaml', 'utf8'))
const doc = load('openapi')
const examples = load('examples')
const ajv = new Ajv({strict: true, strictRequired: false, strictTypes: false})
require('ajv-formats')(ajv)
const {schemas} = doc.components
const base = 'urn:airedale:schemas'
ajv.addKeyword('components')
ajv.addSchema({$id: base, components: {schemas}})
const check = (name, value, expected = true) => {
  const validate = ajv.getSchema(base + '#/components/schemas/' + name)
  assert.equal(validate(value), expected, name + ' ' + ajv.errorsText(validate.errors))
}
for (const name of Object.keys(schemas)) {
  check(name, examples[name])
  check(name, {...examples[name], passwordHash: 'forbidden'}, false)
}

const resolve = (item, group) => {
  if (!item.$ref) return item
  const name = item.$ref.split('/').pop()
  assert.equal(item.$ref, '#/components/' + group + '/' + name)
  assert(doc.components[group][name], item.$ref)
  return doc.components[group][name]
}
const json = 'application/json'
const fresh = new Set(['login', 'startPublicReport', 'createPublicTicket', 'createTicket',
  'startUpload', 'createProject', 'issueToken'])
const ops = new Map()
assert.equal(doc.openapi, '3.1.0')
assert.deepEqual(doc.security, [{bearer: []}])
for (const [path, methods] of Object.entries(doc.paths)) {
  for (const [method, op] of Object.entries(methods)) {
    const name = op.operationId
    assert(name && !ops.has(name), name)
    ops.set(name, op)
    assert.deepEqual(op.security, ['login', 'startPublicReport'].includes(name) ? [] : undefined, name)
    const params = op.parameters.map(p => resolve(p, 'parameters'))
    const required = (location, key) => params.some(p => p.in === location && p.name === key && p.required)
    for (const [, key] of path.matchAll(/{(\w+)}/g)) assert(required('path', key), name)
    for (const param of params) ajv.compile(param.schema)
    const write = method !== 'get' && name !== 'reportMcp'
    assert.equal(required('header', 'Idempotency-Key'), write, name)
    assert.equal(required('header', 'If-Match'), write && !fresh.has(name), name)
    if (op.requestBody) assert(op.requestBody.required)
    const success = op.responses[200] ?? op.responses[202]
    assert(success?.content, name)
    if (method === 'get') assert(success.headers.ETag.required, name)
    if (op.tags?.includes('AiredaleR3')) {
      assert.deepEqual(success.headers['Cache-Control'].schema.enum, ['no-store'])
      if (write && !fresh.has(name)) assert(op.responses[412] && op.responses[428], name)
    }
    for (const part of [op.requestBody, ...Object.values(op.responses)].filter(Boolean)) {
      const {content} = resolve(part, 'responses')
      if (!content) {
        assert(name === 'reportMcp' && part === op.responses[202])
        continue
      }
      if (!content[json]) {
        assert(['uploadContent', 'downloadAttachment'].includes(name))
        assert.equal(content['application/octet-stream'].schema.format, 'binary')
        continue
      }
      const {schema, example} = content[json]
      resolve(schema, 'schemas')
      if (!schema.$ref) {
        const valid = ajv.compile(schema)
        if (example) assert(valid(example), name)
      }
    }
  }
}

const uuid = examples.Project.workspaceId
const negative = (name, patch) => check(name, {...examples[name], ...patch}, false)
negative('Report', {externalId: '17'})
negative('Report', {summary: ' '})
negative('TicketRow', {drafts: []})
negative('Message', {visibility: 'draft'})
negative('Message', {authorRef: undefined})
negative('EditMessage', {authorRef: 'other'})
negative('DraftAction', {action: 'send'})
negative('DraftInput', {visibility: 'public'})
negative('Attachment', {draftId: uuid})
negative('Attachment', {draftId: uuid, visibility: 'internal', commentId: uuid})
negative('Attachment', {url: 'forbidden'})
negative('UploadInput', {size: 0})
negative('CompleteUpload', {digest: 'invalid'})
negative('PublicReceipt', {accessToken: 'forbidden'})
negative('Token', {accessToken: 'forbidden'})
negative('TokenInput', {kind: 'inspection'})
negative('TokenInput', {kind: 'service', scopes: ['changes:read']})
negative('Membership', {roles: ['platform_admin']})
negative('Inspection', {description: 'forbidden'})
negative('InspectionAction', {action: 'close'})
negative('Acceptance', {outcome: 'approved'})
negative('TicketAction', {action: 'handoff'})
check('TicketAction', {action: 'handoff', assigneeId: uuid, body: '合成交接'})
check('TokenInput', {...examples.TokenInput, kind: 'inspection', scopes: ['inspection:read']})
check('Attachment', {...examples.Attachment, draftId: uuid, visibility: 'internal'})
const args = {workspaceId: uuid, ticketId: uuid, body: '合成補件', idempotencyKey: 'k', ifMatch: '"v1"'}
const call = (name, input) => ({jsonrpc: '2.0', id: 1, method: 'tools/call', params: {name, arguments: input}})
check('McpRequest', call('post_message', args))
check('McpRequest', call('post_message', {...args, visibility: 'internal'}), false)
check('McpRequest', call('post_message', {...args, ifMatch: '*'}), false)
check('McpRequest', call('dispatch', args), false)

const body = name => ajv.compile(ops.get(name).requestBody.content[json].schema)
const read = name => ajv.compile(ops.get(name).responses[200].content[json].schema)
assert(body('createTicket')(examples.Report))
assert(!body('createTicket')({...examples.Report, connectionId: uuid}))
assert(body('postMessage')({body: '補件', visibility: 'public'}))
assert(!body('postMessage')({body: '補件', visibility: 'draft'}))
assert(body('acceptTicket')({outcome: 'help'}))
assert(!body('acceptTicket')({outcome: 'close'}))
const ticket = examples.TicketRow
assert(read('readTicket')(ticket))
assert(!read('readTicket')({...ticket, ticketToken: 'forbidden'}))
const change = {eventId: 'event', ticketId: uuid, sourceRevision: 'v1', kind: 'comment.deleted',
  occurredAt: examples.Message.occurredAt, commentId: uuid}
const changes = read('readChanges')
assert(changes({changes: [change], nextCursor: 'next'}))
assert(!changes({changes: [{...change, commentId: undefined}], nextCursor: 'next'}))
const workspace = '/api/v1/workspaces/{workspaceId}'
const contract = `
get W/tickets listTickets - TicketRowPage
post W/tickets createTicket inline inline
patch T updateTicket Report Receipt
delete T deleteTicket - Receipt
get T readTicket - inline
get T/messages listMessages - MessagePage
post T/messages postMessage inline inline
get T/acceptance listAcceptances - AcceptancePage
post T/acceptance acceptTicket inline inline
get W/changes readChanges - inline
post /api/v1/auth/local login Login Credential
get /api/v1/auth/session readSession - Session
delete /api/v1/auth/session logout - Receipt
get /api/v1/workspaces listProjects - ProjectPage
post /api/v1/organizations/{organizationId}/workspaces createProject ProjectInput Project
get W readProject - Project
put W updateProject ProjectInput Project
get W/members listMembers - MemberPage
get W/members/{memberId} readMember - Member
put W/members/{memberId} setMember Membership Member
get W/tokens listTokens - TokenPage
post W/tokens issueToken TokenInput IssuedToken
get W/tokens/{tokenId} readToken - Token
delete W/tokens/{tokenId} revokeToken - Receipt
post W/public/sessions startPublicReport - Credential
post W/public/tickets createPublicTicket Report PublicReceipt
put T/read-position markRead ReadPosition Receipt
post T/actions actOnTicket TicketAction Receipt
get T/handoffs listHandoffs - HandoffPage
patch T/messages/{commentId} editMessage EditMessage Receipt
delete T/messages/{commentId} withdrawMessage - Receipt
post W/attachments startUpload UploadInput Upload
get W/attachments/{attachmentId} readUpload - UploadState
put W/attachments/{attachmentId}/content uploadContent binary UploadState
post W/attachments/{attachmentId}/complete completeUpload CompleteUpload UploadState
get T/attachments listAttachments - AttachmentPage
get T/attachments/{attachmentId} downloadAttachment - binary
get T/drafts listDrafts - DraftPage
post T/drafts createDraft DraftInput Receipt
put T/drafts/{draftId} updateDraft DraftInput Receipt
post T/drafts/{draftId}/actions actOnDraft DraftAction Receipt
get W/inspection/tickets inspectTickets - InspectionPage
post W/inspection/tickets/{ticketId}/actions inspectTicketAction InspectionAction Receipt
post /mcp reportMcp McpRequest McpResponse
`
const shape = part => {
  if (!part) return '-'
  const schema = part.content[json]?.schema
  return schema ? schema.$ref?.split('/').pop() ?? 'inline' : 'binary'
}
for (const row of contract.trim().split('\n')) {
  const [method, route, name, input, output] = row.split(' ')
  const path = route.replace(/^T/, workspace + '/tickets/{ticketId}').replace(/^W/, workspace)
  const op = doc.paths[path]?.[method]
  assert.equal(op?.operationId, name, row)
  assert.equal(shape(op.requestBody), input, row)
  assert.equal(shape(op.responses[200] ?? op.responses[202]), output, row)
}
assert.equal(ops.size, contract.trim().split('\n').length)
console.log('Airedale contract passed:', ops.size, 'operations')
