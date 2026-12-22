const assert = require('node:assert/strict')
const Ajv = require('ajv/dist/2020')
const ajv = new Ajv({strict:true,strictTypes:false,strictRequired:false})
require('ajv-formats')(ajv)
const spec = require('./operations.json')
const examples = require('./examples.json')
const receipts = require('./r6.examples.json')
const types = {
  budget:{type:'integer',minimum:0}, text:{type:'string',pattern:'\\S'}, string:{type:'string'}, positive:{type:'integer',minimum:1},
  date:{type:'string',format:'date-time'}, object:{type:'object'},
  refs:{type:'array',items:{type:'string',pattern:'\\S'},uniqueItems:true},
  source:{enum:Object.keys(spec.sources)}, protocol:{enum:[...new Set(Object.values(spec.sources).flat())]}
}
for(const name of ['input','result','receipt']){
  const key=name+'.schema.json'
  ajv.addSchema(require('./'+key),key)
  types[name]={$ref:key}
}
assert.deepEqual(spec.roles,['pm','rd','reviewer','qa'])
assert.deepEqual(spec.sources,{managed:['chat_completions','responses'],external:['mcp','bridge','a2a_1.0'],corgi:['a2a_1.0']})
assert.deepEqual(Object.keys(spec.operations),'task_pair task_list task_claim task_heartbeat task_tool_call task_submit dispatch waiting_input resume cancel reconcile'.split(' '))
const compiled = {}
for(const [op,pair] of Object.entries(spec.operations)){
  assert.equal(pair.length,2)
  compiled[op] = pair.map(fields=>{
    const properties = Object.fromEntries(Object.entries(fields).map(([k,t])=>{
      assert(Array.isArray(t)||Object.hasOwn(types,t),t)
      return [k,Array.isArray(t)?{enum:t}:types[t]]
    }))
    const schema={type:'object',additionalProperties:false,required:Object.keys(fields),properties}
    if(fields.source) schema.oneOf=Object.entries(spec.sources).map(([s,p])=>({properties:{source:{const:s},protocol:{enum:p}}}))
    if(fields.receipt) schema.oneOf=fields.state.map(status=>({properties:{state:{const:status},receipt:{properties:{status:{const:status}}}}}))
    return ajv.compile(schema)
  })
}
const sample={budget:10,text:'ref',string:'',positive:1,date:'2030-01-01T00:00:00Z',object:{},refs:[],receipt:receipts.positive}
for(const role of spec.roles){
  const {input,output:result}=examples[role]
  assert.equal(input.role,role)
  for(const k of ['task_ref','attempt_ref','input_revision','role','instruction_revision','policy_revision']) assert.equal(input[k],result[k])
  for(const [source,protocols] of Object.entries(spec.sources)) for(const protocol of protocols){
    const values={...sample,input,result,source,protocol}
    for(const [op,pair] of Object.entries(spec.operations)){
      for(const [index,fields] of pair.entries()){
        const check=compiled[op][index]
        const data=Object.fromEntries(Object.entries(fields).map(([k,t])=>[k,Array.isArray(t)?t[0]:values[t]]))
        if(op==='reconcile' && fields.receipt) data.state=data.receipt.status
        assert(check(data),op+JSON.stringify(check.errors))
        assert(!check({...data,token:'unexpected'}))
        for(const k of Object.keys(data)) assert(!check({...data,[k]:undefined}))
        if(fields.source) for(const candidate of types.protocol.enum) {
          assert.equal(check({...data,protocol:candidate}),protocols.includes(candidate))
        }
      }
    }
  }
}
assert(!compiled.reconcile[1]({state:'completed',receipt:receipts.positive}))
assert(!compiled.task_heartbeat[0]({attemptId:'a',leaseToken:0}))
assert(!compiled.task_pair[0]({code:''}))
for(const bad of receipts.negative) assert(!ajv.validate('receipt.schema.json',bad))
assert(!ajv.validate('input.schema.json',{...examples.rd.input,stage:'repair'}))
assert(!ajv.validate('result.schema.json',{...examples.qa.output,gaps:['missing']}))
console.log('R6 contracts OK')
