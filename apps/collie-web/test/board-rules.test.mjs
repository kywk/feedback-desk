import test from 'node:test'
import assert from 'node:assert/strict'
import { matchesQueue, moveActionChoices, moveAllowed } from '../src/workbench/board-rules.ts'
import { workspacePermissions } from '../src/workbench/permissions.ts'

const engineer = { roles: ['developer'] }
const ticket = { sourceKind: 'builtin', status: 'open', control: 'active' }
const move = { ticket, from: 'triage', to: 'done' }

test('工作區角色可組合，管理、內部分析、追蹤與取消權限各自獨立', () => {
  for (const [roles, expected] of [
    [[], []],
    [['viewer'], ['trackTeam']],
    [['reporter'], ['reporter', 'report']],
    [['reviewer'], ['reviewer', 'internal', 'trackTeam', 'report']],
    [['workspace_admin'], ['manager', 'engineer', 'internal', 'trackTeam', 'report']],
    [['developer', 'reviewer'], ['engineer', 'reviewer', 'internal', 'trackTeam', 'cancelTask', 'report']],
  ]) {
    const actual = workspacePermissions({ roles })
    assert.deepEqual(Object.keys(actual).filter(k => actual[k]).sort(), expected.sort())
  }
  assert.equal(workspacePermissions().manager, false)
})

test('分類保留待審階段、中文提示、控制狀態與終態語意', () => {
  for (const progress of ['approval', '待審查', '尚待核准']) assert.ok(matchesQueue({ ...ticket, progress }, 'hitl'))
  assert.ok(matchesQueue({ status: 'waiting' }, 'hitl'))
  assert.ok(matchesQueue(ticket, 'all'))
  assert.ok(matchesQueue(ticket, 'ai'))
  assert.equal(matchesQueue({ ...ticket, status: 'cancelled' }, 'ai'), false)
  assert.ok(matchesQueue({ control: 'paused' }, 'manual'))
  assert.ok(matchesQueue({ control: 'manual_takeover' }, 'manual'))
  assert.ok(matchesQueue({ status: 'closed' }, 'resolved'))
  assert.equal(matchesQueue(ticket, 'resolved'), false)
})

test('每個移動目標限定選項、順序與必填說明，外部來源不可直接關單', () => {
  for (const [from, to, options] of [
    ['triage', 'human', ['takeover', 'pause']], ['human', 'ai', ['return_ai', 'analyze']],
    ['triage', 'ai', ['analyze', 'return_ai']], ['done', 'triage', ['reopen']],
    ['human', 'triage', ['reconcile', 'return_ai']], ['ai', 'done', ['close']],
  ]) {
    const meta = moveActionChoices({ ticket, from, to }, engineer)
    assert.equal(meta.needsReason, to !== 'ai')
    assert.deepEqual(meta.options.map(([action]) => action), options)
  }
  for (const sourceKind of ['jira', 'gitlab', 'airedale']) {
    const meta = moveActionChoices({ ...move, ticket: { ...ticket, sourceKind } }, engineer)
    assert.deepEqual(meta.options.map(([action]) => action), ['reconcile'])
    assert.ok(meta.needsReason)
  }
})

test('重讀後來源、欄位或逐單授權改變會擋下寫入', () => {
  const latest = { ...ticket, allowedActions: ['close'] }
  const allowed = changes => moveAllowed(move, 'close', { ...latest, ...changes }, engineer, {}, 'u')
  assert.equal(allowed({}), true)
  for (const changes of [{ sourceKind: 'jira' }, { control: 'paused' }, { status: 'closed' }, { allowedActions: [] }])
    assert.equal(allowed(changes), false)
})

test('兼任報案人僅能驗收自己待驗的內建工單', () => {
  const space = { roles: ['developer', 'reporter'] }
  const own = { ...ticket, progress: 'acceptance', reporterRef: 'u' }
  const intent = { ...move, ticket: own }
  assert.deepEqual(moveActionChoices(intent, space).options.map(([action]) => action), ['close', 'accept_resolved'])
  for (const user of ['u', 'other']) assert.equal(moveAllowed(intent, 'accept_resolved', own, space, {}, user), user === 'u')
})
