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
let n = 0
require('./airedale/verify.cjs')
for (const file of ['collie/verify-r4.cjs', 'agents/verify-r6.cjs']) {
  if (fs.existsSync(__dirname + '/' + file)) require('node:child_process').execFileSync(
    process.execPath, [__dirname + '/' + file], {stdio: 'inherit'})
}
for(const app of ['airedale','collie','integrations']){
  const doc = yaml.parse(load(app+'/openapi.yaml'))
  assert.equal(doc.openapi,'3.1.0')
  if(app==='collie') require('./collie/verify.cjs')(doc, yaml.parse(load('collie/examples.yaml'), {merge:true}))
  const ids = new Set()
  for(const [path,ops] of Object.entries(doc.paths)){
    for(const op of Object.values(ops)){
      assert(op.operationId && !ids.has(op.operationId))
      ids.add(op.operationId)
      const parameters = op.parameters.map(p => p.$ref ? doc.components.parameters[p.$ref.split('/').pop()] : p)
      for(const [,key] of path.matchAll(/{(\w+)}/g)) assert(parameters.some(p=>p.name===key && p.in==='path' && p.required))
      // Collie component schemas and responses are checked together with their examples.
      if((app==='collie' && op.tags?.includes('WorkspaceAdministration')) ||
         (app==='airedale' && op.tags?.includes('AiredaleR3'))){
        n++
        continue
      }
      for(const response of Object.values(op.responses)) ajv.compile(response.content['application/json'].schema)
      const ok = op.responses[200]?.content['application/json'].schema
      if(op.operationId==='readTicket'){
        const valid=ajv.compile(ok)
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
        const row={deliveryId:sample.connection_id,eventId:'ev1',provider:'jira',payload:{},leaseToken:'1',leaseUntil:sample.occurred_at}
        assert(valid(row))
        for(const k of ['eventId','leaseToken','leaseUntil']) assert(!valid({...row,[k]:undefined}))
      }
      if(op.operationId==='ackDelivery'){
        const valid=ajv.compile(op.requestBody.content['application/json'].schema)
        const ack={receiptId:sample.connection_id,leaseToken:'1'}
        assert(valid(ack))
        assert(!valid({...ack,leaseToken:undefined}))
        assert(op.responses[409].description.includes('lease_lost'))
        // Contract oracle only. R5 repeats the boundary with a real transactional clock.
        const until=Date.parse(sample.occurred_at)
        const status=(token,now)=>token===ack.leaseToken && now<until ? 202 : 409
        assert.equal(status('1',until-1),202)
        assert.equal(status('1',until),409)
        assert.equal(status('2',until-1),409)
      }
      if(op.requestBody){
        const body = op.requestBody.content['application/json']
        const validate = ajv.compile(body.schema)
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
