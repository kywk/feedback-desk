import test from 'node:test'
import assert from 'node:assert/strict'
import { h } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { Workbench, readiness } from '../src/workbench.ts'
import { AgentSettings } from '../src/agent-settings.ts'
import { actions } from '../src/control.ts'

test('工作區缺項去重、保留未知項目，無 AI 時仍說明人工處理', async () => {
  assert.equal(readiness({ missing: [] }), null)
  const html = await renderToString(readiness({ missing: ['grants'] }, { missing: ['grants', 'other'], aiConfigured: false }))
  assert.match(html, /尚缺 連線授權、other/)
  assert.match(html, /未設定 AI，維持人工處理/)
})

test('尚未選擇 Agent 分頁時不載入設定，也不顯示表單或配對碼', async () => {
  const client = { agents: id => { assert.equal(id, 'w'); return {} } }
  const html = await renderToString(h(AgentSettings, { client, id: 'w', denied: assert.fail }))
  assert.match(html, /Agent 管理.*分析政策.*程式庫/)
  assert.doesNotMatch(html, /<form|配對碼/)
})

test('一般角色直接進入代理頁也不能初始化管理 API', async () => {
  for (const role of ['developer', 'reporter', 'viewer', 'reviewer']) {
    const space = { workspaceId: 'w', roles: [role], missing: [] }
    const html = await renderToString(h(Workbench, { space, client: {}, section: 'agents', denied: assert.fail }))
    assert.match(html, /僅工作區管理員/)
  }
})

test('兼任審查不會略過來源、AI 設定或工作區能力限制', () => {
  const ticket = { sourceKind: 'gitlab', allowedActions: ['close', 'approve', 'analyze', 'assign', 'takeover', 'return_ai', 'reconcile'] }
  const space = { roles: ['reviewer', 'developer'] }
  const board = { capabilities: ['takeover', 'analyze'], aiConfigured: false }
  assert.deepEqual(actions(ticket, space, board), ['approve', 'takeover', 'reconcile'])
  assert.deepEqual(actions(ticket, { roles: ['reviewer'] }, board), ['approve'])
  assert.deepEqual(actions(ticket, space, { ...board, aiConfigured: true }), ['approve', 'analyze', 'takeover', 'return_ai', 'reconcile'])
})

test('執行中不重複送出，失權交回上層，衝突與限流保留各自提示', async () => {
  const { useTask } = await import('../src/forms.ts')
  const { AccessError } = await import('../src/api.ts')
  const denied = []
  let task
  await renderToString(h({ setup() {
    task = useTask(status => denied.push(status))
    return () => task.notice()
  } }))
  const waiting = Promise.withResolvers()
  const pending = task.run(() => waiting.promise)
  let duplicates = 0
  await task.run(async () => { duplicates++ })
  assert.equal(duplicates, 0)
  waiting.resolve()
  await pending
  for (const [status, hint] of [[409, '資料衝突'], [412, '版本已變更'], [428, '無法確認版本'], [429, '請稍後']]) {
    await task.run(async () => { throw new AccessError(status) })
    assert.ok(task.message.value.includes(hint))
    assert.equal(task.busy.value, false)
  }
  for (const status of [401, 403, 404]) await task.run(async () => { throw new AccessError(status) })
  assert.deepEqual(denied, [401, 403, 404])
})
