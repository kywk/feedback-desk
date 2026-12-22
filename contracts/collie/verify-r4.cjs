const assert = require('node:assert/strict')
const fs = require('node:fs')
const yaml = require('yaml')
const Ajv = require('ajv/dist/2020')
const ajv = new Ajv({strict: true})
require('ajv-formats')(ajv)
const load = name => yaml.parse(fs.readFileSync(__dirname + '/' + name + '.yaml', 'utf8'), {merge: true})
const doc = load('openapi')
const examples = load('examples')

// Also validate all component examples, pages, error responses and R2 operations.
require('./verify.cjs')(doc, examples)
ajv.addKeyword('components')
ajv.addSchema({$id: 'urn:collie:r4', components: doc.components})
const component = name => ajv.getSchema('urn:collie:r4#/components/schemas/' + name)
const media = value => value.content['application/json'].schema
const key = value => value.$ref.split('/').pop()
const {parameters, responses} = doc.components
const operations = new Map()
const ids = new Set()
for (const [path, methods] of Object.entries(doc.paths)) {
  for (const [method, op] of Object.entries(methods)) {
    const name = op.operationId
    assert(name && !ids.has(name), name)
    ids.add(name)
    if (op.tags?.includes('WorkspaceAdministration')) continue
    assert.equal(op.security, undefined, name)
    const params = op.parameters.map(p => p.$ref ? parameters[key(p)] : p)
    const names = params.map(p => p.name)
    assert.equal(names.length, new Set(names).size, name)
    assert.deepEqual(params.filter(p => p.in === 'path').map(p => p.name),
      Array.from(path.matchAll(/{(\w+)}/g), m => m[1]))
    const match = ['put','delete'].includes(method) ||
      (method === 'post' && !['createTicket','createSource','createAttachment','registerAgentProvider'].includes(name))
    assert.equal(names.includes('Idempotency-Key'), method === 'post', name)
    assert.equal(names.includes('If-Match'), match, name)
    for (const p of params) {
      const valid = ajv.compile(p.schema)
      if (p.in !== 'query') assert(p.required)
      if (p.in === 'header') assert(!valid('  '))
      if (p.name === 'If-Match') assert(valid('"v1"') && !valid('W/"v1"') && !valid('*'))
    }
    const paged = name.startsWith('list') && name !== 'listTicketAgents'
    if (paged) assert(names.includes('cursor') && names.includes('limit'))
    for (const n of [400,401,403,404,422,429,503,...(method === 'get' ? [] : [409]),...(match ? [412,428] : [])]) {
      assert.equal(op.responses[n].$ref, '#/components/responses/Error' + n, name)
      assert(responses['Error' + n])
    }
    const success = op.responses[200] || op.responses[202]
    if ((method === 'get' && !paged) || name === 'createAttachment') {
      assert(success.headers.ETag.required)
      assert.deepEqual(success.headers.ETag.schema, parameters['If-Match'].schema)
    }
    assert.equal(Boolean(op.requestBody), ['post','put'].includes(method))
    if (op.requestBody) assert(op.requestBody.required)
    for (const body of [op.requestBody, success].filter(Boolean)) {
      const schema = media(body)
      if (schema.$ref) assert(component(key(schema))(examples[key(schema)]), name)
      else ajv.compile(schema)
    }
    operations.set(name, {op, params, route: method + ' ' + path.split('{workspaceId}')[1]})
  }
}
const ticket = '/tickets/{ticketId}'
const provider = '/agent-providers/{providerId}'
const routes = {
  registerAgentProvider: 'post /agent-providers', readAgentProvider: 'get ' + provider,
  setAgentBinding: 'post ' + provider + '/binding', syncAgentCatalog: 'post ' + provider + '/sync',
  listAgentCatalog: 'get ' + provider + '/catalog',
  saveAgentRules: 'post /agent-rules', readAgentRules: 'get /agent-rules',
  listTicketAgents: 'get ' + ticket + '/agent-selection',
  activateAgentRules: 'post /agent-rules/activate', selectTicketAgent: 'post ' + ticket + '/agent-selection',
  startAgentTrial: 'post /agent-trials', listAgentEvents: 'get /tasks/{taskId}/events',
  listAgentUsage: 'get /agent-usage', listAgentAudit: 'get /agent-audit',
  createTicket: 'post /tickets', listTickets: 'get /tickets', readTicket: 'get ' + ticket,
  postMessage: 'post ' + ticket + '/messages', listMessages: 'get ' + ticket + '/messages',
  acceptTicket: 'post ' + ticket + '/acceptance', controlTicket: 'post ' + ticket + '/actions',
  readTask: 'get /tasks/{taskId}', cancelTask: 'post /tasks/{taskId}/cancel',
  listSources: 'get /sources', createSource: 'post /sources',
  readSource: 'get /sources/{connectionId}', updateSource: 'put /sources/{connectionId}',
  deleteSource: 'delete /sources/{connectionId}', importSource: 'post /sources/{connectionId}/imports',
  readWorkbench: 'get /workbench', listVisibleSources: 'get /workbench/sources',
  listAttachments: 'get ' + ticket + '/attachments', createAttachment: 'post /attachments',
  completeAttachment: 'post /attachments/{attachmentId}/complete',
  downloadAttachment: 'get ' + ticket + '/attachments/{attachmentId}',
  listTicketEvents: 'get ' + ticket + '/events', listTicketJobs: 'get ' + ticket + '/jobs',
  listTicketReceipts: 'get ' + ticket + '/receipts', readOperation: 'get /operations/{operationId}'
}
for (const [name, route] of Object.entries(routes)) assert.equal(operations.get(name)?.route, route)
assert.equal(operations.size, Object.keys(routes).length)
assert.equal(key(operations.get('createAttachment').op.responses[413]), 'Error413')
const query = name => ajv.compile(operations.get('listTickets').params.find(p => p.name === name).schema)
for (const name of ['sourceKind','connectionId','status','keyword','assigneeId','label','priority','component','issueType','progress','control','projectRef']) {
  assert(!query(name)(' '))
}
assert(query('limit')(100) && !query('limit')(101) && !query('limit')(0))
assert(query('sourceKind')('builtin') && !query('sourceKind')('llm'))

const request = name => ajv.compile(media(operations.get(name).op.requestBody))
const response = (name, status = 200) => ajv.compile(media(operations.get(name).op.responses[status]))
const {connectionId, externalId, sourceRevision, ticketId} = examples.TicketSummary
const external = {connectionId, externalId, sourceRevision}
const direct = operations.get('createTicket').op.requestBody.content['application/json'].example
const create = request('createTicket')
assert(create(direct) && create(external))
for (const bad of [{...external,...direct}, {...external,sourceRevision:''}, {...external,body:'x'},
  {...direct,workspaceId:ticketId}, {...direct,summary:' '}, {...external,connectionId:undefined}]) assert(!create(bad))
const detail = {...examples.TicketSummary,description:'測試',reporterRef:'reporter-1'}
assert(response('readTicket')(detail))
assert(!response('readTicket')({...detail,control:undefined}))
const message = request('postMessage')
assert(message({body:'補件',visibility:'public'}) && !message({body:'補件',visibility:'private'}))
assert(request('acceptTicket')({outcome:'help'}) && !request('acceptTicket')({outcome:'close'}))
const control = request('controlTicket')
for (const action of ['takeover','return_ai','pause','analyze']) assert(control({action}))
for (const action of ['close','reopen','cancel','reconcile']) assert(control({action,reason:'測試'}) && !control({action}))
assert(control({action:'assign',userId:ticketId}) && !control({action:'takeover',userId:ticketId}))
const plan = {action:'approve',planId:ticketId,planRevision:'1',policyRevision:'2',reason:'已核對'}
assert(control(plan) && !control({...plan,policyRevision:undefined}))
assert(request('cancelTask')({reason:'接手'}) && !request('cancelTask')({reason:''}))
assert(response('readTask')({taskId:ticketId,role:'pm',state:'cancelling'}))
for (const name of ['createTicket','postMessage','acceptTicket','controlTicket','cancelTask']) {
  assert(response(name,202)({...examples.Receipt,state:'accepted'}))
  assert(!response(name,202)({...examples.Receipt,state:'completed'}))
}

const reject = (name, patch) => assert(!component(name)({...examples[name],...patch}), name)
assert(component('Source')({kind:'builtin',mode:'builtin',connectionId,health:'ready',enabled:true}))
reject('Source',{kind:'builtin'})
reject('Source',{mode:'api'})
reject('SourceInput',{grantId:ticketId})
reject('SourceInput',{permissions:{level:'read',fields:['status']}})
reject('SourceInput',{trigger:{kind:'command'}})
reject('SourceUpdate',{connectionRef:connectionId})
reject('SourceFilters',{labels:['a','a']})
reject('TicketSummary',{sourceKind:'builtin'})
reject('TicketSummary',{externalId:undefined})
reject('TicketSummaryPage',{total:2})
reject('TicketEvent',{commentId:undefined})
reject('TicketJob',{leaseUntil:undefined})
reject('TicketJob',{state:'quarantined'})
reject('TicketJob',{leaseToken:'forbidden'})
reject('OperationReceipt',{operationKey:'forbidden'})
reject('TicketAttachment',{downloadUrl:'forbidden'})
reject('UploadComplete',{digest:'invalid'})
reject('Workbench',{capabilities:['admin']})
console.log('Collie R4 OK — 7 core, 18 workbench and intake, 53 administration, 14 AI operations')
