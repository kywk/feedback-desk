import test from 'node:test'
import assert from 'node:assert/strict'
import { definitionInput, policyInput, repositoryInput } from '../src/agents/inputs.ts'

function fields(values) {
  const data = new FormData()
  for (const [name, value] of Object.entries(values)) data.set(name, value)
  return data
}

test('角色定義保留必備能力與選取順序，不替 PM 自動增加讀取權', () => {
  const form = fields({ providerId: ' p ', revision: '2', ability: 'structured' })
  form.append('ability', 'search')
  for (const role of ['pm', 'rd', 'qa', 'reviewer']) {
    const required = role === 'pm' ? ['text'] : ['text', 'read']
    assert.deepEqual(definitionInput(form, role), {
      role, providerId: 'p', instructionRevision: 2, capabilities: [...required, 'structured', 'search'],
    })
  }
})

const definitions = [{ id: 'a', role: 'pm' }, { id: 'b', role: 'rd' }, { id: 'c', role: 'pm' }]
const routes = [{}, {}]
const policy = { enabled: '1', costLimit: '0.0100', mode: 'manual', minutes: '42',
  definition0: 'a', enabled0: '1', priority0: '0', definition1: 'b', priority1: '0' }

test('不同角色可共用優先序，保留費用精度與路由停用狀態', () => {
  const input = policyInput(fields(policy), routes, definitions)
  assert.equal(input.minutes, 42)
  assert.equal(input.costLimit, '0.0100')
  assert.deepEqual(input.routes, [
    { definitionId: 'a', role: 'pm', priority: 0, enabled: true },
    { definitionId: 'b', role: 'rd', priority: 0, enabled: false },
  ])
})

test('未知定義、同角色同優先序、重複定義皆維持 422', () => {
  for (const changes of [{ definition1: 'missing' }, { definition1: 'c' }, { definition1: 'a', priority1: '2' }]) {
    assert.throws(() => policyInput(fields({ ...policy, ...changes }), routes, definitions), { status: 422 })
  }
})

test('程式庫只送出目前模式適用的參照，忽略已移除規則與空行', () => {
  const f = fields({ grantId: 'g', instanceId: 'i', stack: ' Go \n\n Vue ', path0: ' src/** ', path1: 'removed',
    action0: 'read', effect0: 'deny', risk0: '3', sources0: 's1\ns2' })
  for (const mode of ['remote', 'local', 'external']) {
    const config = repositoryInput(f, mode, [{}])
    assert.equal('grantId' in config, mode === 'remote')
    assert.equal('instanceId' in config, mode === 'external')
    assert.deepEqual(config.stack, ['Go', 'Vue'])
    assert.deepEqual(config.rules, [{ action: 'read', effect: 'deny', pathPattern: 'src/**',
      riskFloor: 3, sources: ['s1', 's2'], modules: [], keywords: [] }])
  }
})
