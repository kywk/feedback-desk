const assert = require('node:assert/strict')
const {createHash} = require('node:crypto')
const digest = output => createHash('sha256').update(output).digest('hex')

module.exports = (ajv, json) => {
  const inputOK = ajv.compile(json('agent-results/agent-input.schema.json'))
  const resultOK = ajv.getSchema('./agent-results/agent-result.schema.json')
  const roles = json('agent-results/roles.json')
  const matches = (input, output) => inputOK(input) && resultOK(output)
    && output.role === input.role && output.input_revision === input.input_revision

  for (const role of ['pm','rd','reviewer','qa']) {
    const {input, output} = roles[role]
    assert.equal(input.role, role)
    assert(matches(input, output), role)
    for (const [check, sample] of [[inputOK,input], [resultOK,output]]) {
      assert(!check({...sample, schema_version:'2.0'}))
      assert(!check({...sample, summary:'  '}))
      assert(!check({...sample, approve:true}))
      for (const field of Object.keys(sample)) {
        if (['rounds_used','deployment_ref'].includes(field) ||
            (sample === output && field === 'acceptance_criteria')) continue
        const partial = {...sample}
        delete partial[field]
        assert(!check(partial), role + ' missing ' + field)
      }
    }
    assert(!matches(input, {...output, input_revision:'41'}))
    assert(!matches(input, role === 'pm' ? roles.qa.output : roles.pm.output))
  }
  const pm = roles.pm.output
  assert(!resultOK({...pm, questions:[]}))
  assert(!resultOK({...pm, next_action:'reply', questions:[]}))
  const canAsk = (output, used, rounds = 2, limit = 3) =>
    resultOK(output) && output.next_action === 'ask' && used < rounds && output.questions.length <= limit
  const questions = ['一','二','三','四']
  assert(canAsk({...pm, questions:questions.slice(0,3)}, 1))
  assert(!canAsk({...pm, questions}, 1))
  assert(!canAsk(pm, 2))
  assert(canAsk({...pm, questions}, 2, 3, 4))
  assert(!resultOK({...roles.qa.output, run_refs:[]}))
  assert(!resultOK({...roles.qa.output, gaps:['未驗']}))
  assert(resultOK({...roles.qa.output, outcome:'plan', run_refs:[]}))

  // 僅驗證評分分流，實際授權由 C5 判定。
  const rd = roles.rd.output
  const factors = Object.keys(rd.assessment)
  assert.equal(factors.length, 5)
  for (const key of factors) {
    const partial = {...rd.assessment}
    delete partial[key]
    assert(!resultOK({...rd, assessment:partial}))
    for (const score of [-1, 1.5, 3]) {
      assert(!resultOK({...rd, assessment:{...partial, [key]:{...rd.assessment[key], score}}}))
    }
  }
  for (const [scores, expected] of [
    [[0,0,0,0,0],'collect'], [[1,1,1,1,0],'collect'], [[1,1,1,1,1],'review'],
    [[2,2,1,1,1],'review'], [[2,2,2,1,1],'candidate'], [[2,2,2,2,0],'collect'],
    [[2,2,2,2,2],'candidate']
  ]) {
    const assessment = Object.fromEntries(factors.map((key,i) => [key, {...rd.assessment[key], score:scores[i]}]))
    assert(resultOK({...rd, assessment}))
    const total = Object.values(assessment).reduce((sum,f) => sum + f.score, 0)
    const route = total < 5 || (total >= 8 && scores.includes(0)) ? 'collect' : total < 8 ? 'review' : 'candidate'
    assert.equal(route, expected)
  }

  const schema = 'agent-results/delivery.schema.json'
  ajv.addSchema(json(schema), schema)
  const {callback, receipt, verified} = json('agent-results/delivery.json')
  const callbackOK = ajv.getSchema(schema + '#/$defs/callback')
  const receiptOK = ajv.getSchema(schema + '#/$defs/receipt')
  const verifiedOK = ajv.getSchema(schema + '#/$defs/verified')
  assert(receiptOK(receipt) && !receiptOK(verified) && !verifiedOK(receipt))
  assert(!callbackOK({...callback, lease_version:1}))
  const task = {workspace_id:'ws1', project_id:'project1', user_id:'user1', task_id:'task1',
    attempt:{attempt_id:'attempt1', lease_version:1}, status:'succeeded', ...receipt}
  const storedDigest = digest(callback.output)
  const hostReleased = (body, current) => callbackOK(body) &&
    ['workspace_id','project_id','user_id','task_id'].every(k => body[k] === current[k]) &&
    body.attempt_id === current.attempt.attempt_id && current.attempt.lease_version === 1 &&
    current.status === 'succeeded' && current.result_ref === receipt.result_ref &&
    digest(body.output) === storedDigest && matches(roles.pm.input, JSON.parse(body.output))
  assert(hostReleased(callback, task))
  for (const field of Object.keys(callback)) {
    assert(!hostReleased({...callback, [field]:callback[field] + 'x'}, task))
    const partial = {...callback}
    delete partial[field]
    assert(!callbackOK(partial))
  }
  for (const status of ['running','waiting_input','cancelling','cancelled','failed']) {
    assert(!hostReleased(callback, {...task, status}))
  }
  assert(!hostReleased(callback, {...task, result_ref:'other'}))
  assert(!hostReleased(callback, {...task, attempt:{...task.attempt, lease_version:2}}))

  const intact = body => verifiedOK(body) && Buffer.byteLength(body.output) <= 32768 &&
    digest(body.output) === body.output_sha256
  const verifiedReleased = (body, current) => current.status === 'succeeded' &&
    intact(body) && body.result_ref === current.result_ref && matches(roles.pm.input, JSON.parse(body.output))
  const completed = {...task, task_id:'task2', result_ref:'gateway-result:result2'}
  assert(verifiedReleased(verified, completed))
  assert(!verifiedReleased(verified, task))
  assert(!verifiedReleased(verified, {...completed, status:'running'}))
  assert(!intact({...verified, output_sha256:'0'.repeat(64)}))
  assert(!intact({...verified, output:verified.output + ' '}))
  const signed = output => ({...verified, output, output_sha256:digest(output)})
  const limit = verified.output.padEnd(verified.output.length + 32768 - Buffer.byteLength(verified.output))
  assert(intact(signed(limit)))
  assert(!intact(signed(limit + ' ')))
  assert(!intact(signed('a\0b')))
  console.log('PASS: four roles, revisions, thresholds, callback scope, release and UTF-8 digest')
}
