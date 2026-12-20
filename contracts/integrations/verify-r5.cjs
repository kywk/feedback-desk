const assert = require('node:assert/strict')
const fs = require('node:fs')
const yaml = require('yaml')
const Ajv = require('ajv/dist/2020')
const ajv = new Ajv({strict: true, strictRequired: false})
require('ajv-formats')(ajv)
const load = name => yaml.parse(fs.readFileSync(__dirname + '/' + name + '.yaml', 'utf8'), {merge:true})
const doc = load('openapi')
const sample = load('examples')
const media = value => value.content['application/json']
const check = (schema, good, bad = []) => {
  const validate = ajv.compile(schema)
  assert(validate(good), JSON.stringify(validate.errors))
  for (const value of bad) assert(!validate(value), JSON.stringify(value))
}
const ops = {}
assert.deepEqual(doc.security, [{bearer:[]}])
for (const [path, methods] of Object.entries(doc.paths)) {
  for (const [method, op] of Object.entries(methods)) {
    const id = op.operationId
    assert(!ops[id])
    ops[id] = op
    const required = (name, location) => op.parameters.some(p => p.name === name && p.in === location && p.required)
    for (const [, key] of path.matchAll(/{(\w+)}/g)) assert(required(key, 'path'))
    if (path.startsWith('/api/')) {
      assert.equal(op.security, undefined)
      if (method === 'post') {
        assert(required('Idempotency-Key','header'))
        check(media(op.requestBody).schema, sample[id], [{}, {...sample[id], connectionId:'other'}])
        if (id !== 'ackDelivery') {
          assert(required('If-Match','header') && op.responses[412] && op.responses[428])
          check(media(op.requestBody).schema, sample[id], [{reason:'force'}])
        }
      }
    }
    for (const code of [400,401,403,404,429,503]) assert(op.responses[code])
    for (const [code, res] of Object.entries(op.responses)) {
      const {schema, example} = media(res)
      if (code === 'default') ajv.compile(schema)
      else check(schema, code === '202' ? sample.accepted : code === '200' ? sample[id] : example)
    }
  }
}
for (const [provider, header] of [['jira','X-Hub-Signature'],['gitlab','X-Gitlab-Token']]) {
  const op = ops['receive'+provider]
  assert.deepEqual(op.security, [{[provider]:[]}])
  assert.equal(doc.components.securitySchemes[provider].name, header)
  assert(op.responses[413] && op.responses[409])
}
const {jira, jiraComment, gitlab, gitlabNote, ackDelivery, pullDeliveries} = sample
const js = media(ops.receivejira.requestBody).schema
const gs = media(ops.receivegitlab.requestBody).schema
check(js, jira, [gitlab, {...jira, issue:{key:'DEMO-1'}}, {...jira, webhookEvent:'other'}])
check(js, jiraComment, [{...jiraComment, comment:undefined}])
check(gs, gitlab, [jira, {...gitlab, project:{}}, {...gitlab, object_kind:'merge_request'}])
check(gs, gitlabNote, [{...gitlabNote, object_attributes:{id:103,noteable_type:'MergeRequest'}}])
const row = pullDeliveries.items[0]
const hint = row.payload
check(media(ops.pullDeliveries.responses[200]).schema, pullDeliveries,
  [{}, {...hint, authorized:true}, {...hint, body:'forbidden'}].map(payload => ({items:[row,{...row,payload}]})))
check(doc.components.schemas.NativeHint, hint, [{}, {...hint, commentId:undefined}, {...hint, kind:'issue'},
  ...['authorized','body','token','connectionId'].map(key => ({...hint,[key]:'forbidden'}))])
check(doc.components.schemas.NativeHint, {...hint, kind:'issue', commentId:undefined})
check(media(ops.pullDeliveries.responses[200]).schema, pullDeliveries,
  ['eventId','leaseToken','leaseUntil','provider','payload'].map(k => ({items:[{...row,[k]:undefined}]})))
check(media(ops.ackDelivery.requestBody).schema, ackDelivery, [{...ackDelivery, leaseToken:' '}, {leaseToken:'1'}])
assert.equal(media(ops.ackDelivery.responses[409]).example.code,'lease_lost')
assert(ops.readDelivery.responses[200].headers.ETag.required)
assert(ops.quarantineDelivery && ops.replayDelivery)

const collie = load('../collie/openapi')
const examples = load('../collie/examples')
ajv.addKeyword('components')
ajv.addSchema({$id:'urn:collie:r5', components:collie.components})
const component = name => ({$ref:'urn:collie:r5#/components/schemas/'+name})
for (const deployment of ['jira_cloud','jira_data_center','gitlab_com','gitlab_self_managed']) {
  const kind = deployment.split('_')[0]
  const native = {...examples.NativeSource, deployment, ingress:kind === 'jira' ? 'direct' : 'receiver'}
  const source = {...examples.Source, kind, native, webhookUrl:examples.Source.webhookUrl.replace('jira',kind)}
  check(component('Source'), source, [{...source, kind:'airedale'}, {...source,kind:kind==='jira'?'gitlab':'jira'},
    {...source,native:undefined}, {...source,capabilities:{level:'update',fields:[]}}])
  for (const name of ['SourceInput','SourceUpdate']) {
    const input = {...examples[name], native}
    check(component(name), input, [{...input, mode:'api'}, {...input, native:{deployment}},
      {...input, native:{...native,token:'forbidden'}}, {...input, native:{...native,verifySecretRef:undefined}},
      {...input, capabilities:{level:'comment'}}])
    check(component(name), {...input, mode:'api', native:{deployment}})
  }
}
console.log('R5 OK — four deployments, native hooks, delivery, ACK, quarantine and replay')
