const fs = require('node:fs')
const assert = require('node:assert/strict')
const yaml = require('yaml')
const Ajv = require('ajv/dist/2020')
const ajv = new Ajv({strict: true, strictTypes: false, strictRequired: false})
require('ajv-formats')(ajv)
const load = file => fs.readFileSync(__dirname + '/' + file, 'utf8')
const json = file => JSON.parse(load(file + '.json'))
const input = ajv.compile(json('agents/input.schema'))
const result = ajv.compile(json('agents/result.schema'))
const event = ajv.compile(json('events/ticket.schema'))
const cases = json('agents/examples')
for(const role of ['pm','rd','reviewer','qa']){
  const p = cases[role]
  assert(input(p.input), JSON.stringify(input.errors))
  assert(result(p.output), JSON.stringify(result.errors))
  assert(!input({...p.input,token:'forbidden'}))
  assert(!result({...p.output,attempt_ref:''}))
}
assert(!result({...cases.qa.output,gaps:['missing']}))
assert(!result({...cases.pm.output,questions:[]}))
assert(!result({...cases.reviewer.output,diff_refs:[]}))
assert(!result({...cases.rd.output,stage:'repair'}))
assert(!input({...cases.rd.input,stage:'repair'}))
assert(input({...cases.rd.input,stage:'repair',approval_ref:'grant1'}))
assert(result({...cases.rd.output,stage:'repair',diff_refs:['d1']}))
const sample = json('events/example')
assert(event(sample))
assert(!event({...sample,comment_id:undefined}))
assert(!event({...sample,type:'ticket.created'}))
// R4 includes the workspace checks. Other waves arrive with their own fixtures.
require('./collie/verify-r4.cjs')
const exists = file => fs.existsSync(__dirname + '/' + file)
function verifyWave(file, fixtures) {
  if (!exists(file) && !fixtures.some(exists)) return false
  require('./' + file)
  return true
}
const r3 = verifyWave('airedale/verify.cjs', ['airedale/examples.yaml'])
const r5 = verifyWave('integrations/verify-r5.cjs', ['integrations/examples.yaml'])
verifyWave('agents/verify-r6.cjs', ['agents/operations.json','agents/r6.examples.json','agents/receipt.schema.json'])
require('./agents/r6-admin.verify.cjs')
require('./agents/verify-r7.cjs')
require('./agents/r8.verify.cjs')
require('./agents/r9.verify.cjs')

ajv.addKeyword('components')
let n = 0
for(const app of ['airedale','collie','integrations']){
  const doc = yaml.parse(load(app+'/openapi.yaml'))
  assert.equal(doc.openapi,'3.1.0')
  if(app==='integrations' && doc.components?.schemas?.NativeHint) assert(r5, 'Missing R5 verifier')
  const base = 'urn:contracts:' + app
  ajv.addSchema({$id:base, components:doc.components})
  const resolve = (item, group) => {
    if (!item.$ref) return item
    const name = item.$ref.split('/').pop()
    assert.equal(item.$ref, '#/components/' + group + '/' + name)
    const value = doc.components[group][name]
    assert(value, item.$ref)
    return value
  }
  const compile = schema => {
    if (!schema.$ref) return ajv.compile(schema)
    resolve(schema, 'schemas')
    return ajv.compile({...schema, $ref:base + schema.$ref})
  }
  const ids = new Set()
  for(const [path,ops] of Object.entries(doc.paths)){
    for(const op of Object.values(ops)){
      assert(op.operationId && !ids.has(op.operationId))
      ids.add(op.operationId)
      const parameters = op.parameters.map(p => resolve(p, 'parameters'))
      for(const [,key] of path.matchAll(/{(\w+)}/g)) assert(parameters.some(p=>p.name===key && p.in==='path' && p.required))
      // Dedicated checks cover workspace operations and R3 non-JSON media.
      if((app==='collie' && op.tags?.includes('WorkspaceAdministration')) ||
         (app==='airedale' && op.tags?.includes('AiredaleR3'))){
        if(app==='airedale') assert(r3, 'Missing R3 verifier')
        n++
        continue
      }
      const responses = {}
      for(const [status, response] of Object.entries(op.responses)){
        responses[status] = resolve(response, 'responses')
        compile(responses[status].content['application/json'].schema)
      }
      const ok = responses[200]?.content['application/json'].schema
      if(op.operationId==='readTicket'){
        const valid=compile(ok)
        const ticket={ticketId:sample.connection_id,displayKey:'BUG-1',summary:'問題',description:'說明',sourceState:'open',progress:'received',version:'v1',control:'active',reporterRef:'ref1'}
        assert(valid(ticket))
        for(const k of ['control','reporterRef']) assert(!valid({...ticket,[k]:undefined}))
      }
      if(op.operationId==='readChanges'){
        const valid=ajv.compile(ok.properties.changes.items)
        const change={eventId:'ev1',ticketId:sample.connection_id,kind:'comment.created',commentId:'c1',sourceRevision:'v1',occurredAt:sample.occurred_at}
        assert(valid(change))
        for(const k of ['commentId','occurredAt']) assert(!valid({...change,[k]:undefined}))
        assert(!valid({...change,kind:'ticket.created'}))
        assert(valid({...change,kind:'ticket.created',commentId:undefined}))
      }
      if(op.operationId==='pullDeliveries'){
        const valid=ajv.compile(ok.properties.items.items)
        const payload=r5 ? {kind:'issue',externalId:'17',occurredAt:sample.occurred_at,changeRef:'ev1'} : {}
        const row={deliveryId:sample.connection_id,eventId:'ev1',provider:'jira',payload,leaseToken:'1',leaseUntil:sample.occurred_at}
        assert(valid(row))
        for(const k of ['eventId','leaseToken','leaseUntil']) assert(!valid({...row,[k]:undefined}))
      }
      if(op.operationId==='ackDelivery'){
        const valid=ajv.compile(op.requestBody.content['application/json'].schema)
        const ack={receiptId:sample.connection_id,leaseToken:'1'}
        assert(valid(ack))
        assert(!valid({...ack,leaseToken:undefined}))
        assert(responses[409].description.includes('lease_lost'))
        // Contract oracle only. R5 repeats the boundary with a real transactional clock.
        const until=Date.parse(sample.occurred_at)
        const status=(token,now)=>token===ack.leaseToken && now<until ? 202 : 409
        assert.equal(status('1',until-1),202)
        assert.equal(status('1',until),409)
        assert.equal(status('2',until-1),409)
      }
      if(op.requestBody){
        const body = op.requestBody.content['application/json']
        const validate = compile(body.schema)
        if(body.example) assert(validate(body.example))
        if(op.operationId==='createTicket'){
          const ext = {connectionId:sample.connection_id,externalId:'17',sourceRevision:'r3'}
          assert.equal(validate(ext),app==='collie')
          assert(!validate({...body.example,...ext}))
          assert(!validate({...body.example,organizationId:sample.connection_id}))
        }
      }
      n++
    }
  }
}
console.log('Contract checks passed:',n,'operations, 4 roles, ticket events')
require('./unified/verify.cjs')
