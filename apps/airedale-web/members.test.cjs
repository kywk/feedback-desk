const assert = require('node:assert/strict')
const { suite } = require('./desk-browser.cjs')

suite('成員角色預覽、取消與斷線後原鍵對帳', async ({ open, workspace, responses, page, button }) => {
  workspace.roles = ['workspace_admin']
  const root = '/workspaces/' + workspace.workspaceId
  const userId = crypto.randomUUID()
  const member = { userId, displayName: '合成成員', roles: ['viewer'] }
  const calls = []
  let key, checks = 0
  responses[root + '/members'] = () => ({ json: { items: [member] } })
  responses[root + '/members/' + userId] = req => {
    calls.push(req.method())
    if (req.method() === 'GET') return { json: member, headers: { ETag: '"detail"' } }
    key = req.headers()['idempotency-key']
    assert.ok(key)
    assert.equal(req.headers()['if-match'], '"detail"')
    assert.deepEqual(req.postDataJSON(), { roles: ['reviewer'] })
    member.roles = ['reviewer']
    return { status: 502, json: {} }
  }
  responses[root + '/membership-receipt-lookup'] = req => {
    calls.push(req.method())
    const operation = 'putWorkspaceMember'
    assert.deepEqual(req.postDataJSON(), { operation, target: userId, idempotencyKey: key })
    assert.equal(req.headers()['idempotency-key'], undefined)
    assert.equal(req.headers()['if-match'], undefined)
    assert.equal(new URL(req.url()).search, '')
    if (++checks === 1) return { status: 404, json: {} }
    return { json: { operation, target: checks === 2 ? crypto.randomUUID() : userId,
      receiptId: crypto.randomUUID(), status: 'committed' } }
  }
  await open(workspace.workspaceId + '/settings?filter=members')
  await page.locator('[name=login]').fill('qa')
  await page.locator('[name=password]').fill('synthetic')
  await button('登入').click()
  await button('測試 · qa').click()
  const manage = button('管理 合成成員')
  await manage.click()
  await page.getByLabel('檢視者').uncheck()
  await button('撤銷成員資格').click()
  await button('確認撤銷成員資格').waitFor()
  await page.keyboard.press('Escape')
  assert.ok(await manage.evaluate(el => el === document.activeElement))
  await manage.click()
  assert.ok(await page.getByLabel('檢視者').isChecked())
  await page.getByLabel('審查者').check()
  await page.getByLabel('檢視者').uncheck()
  await button('更新角色').click()
  assert.deepEqual(await page.locator('.members-editor dd').allTextContents(), ['審查者', '檢視者'])
  assert.deepEqual(calls, ['GET', 'GET'])
  await button('確認更新角色').click()
  for (let i = 0; i < 2; i++) {
    await button('查核收據').waitFor()
    assert.equal(await manage.count(), 0)
    await button('查核收據').click()
  }
  await page.getByText(/收據已確認本次提交/).waitFor()
  await manage.waitFor()
  assert.deepEqual(calls, ['GET', 'GET', 'PUT', 'GET', 'POST', 'GET', 'POST', 'GET', 'POST'])
})

suite('組織停用受阻時只提示阻擋區與接任方式', async ({ open, workspace, responses, session, page, button }) => {
  const root = '/organizations/' + workspace.organizationId + '/members'
  const admin = { userId: session.userId, displayName: '甲', kind: 'human', role: 'organization_admin', state: 'active' }
  const target = { ...admin, userId: crypto.randomUUID(), displayName: '乙區管理員', role: 'member' }
  const blocker = crypto.randomUUID()
  responses[root + '/' + admin.userId] = admin
  responses[root] = { items: [admin, target] }
  let writes = 0
  responses[root + '/' + target.userId] = req => {
    if (req.method() === 'GET') return { json: target, headers: { ETag: '"member"' } }
    assert.equal(req.method(), 'PUT')
    assert.deepEqual(req.postDataJSON(), { role: 'member', state: 'disabled' })
    writes++
    return { status: 409, json: { code: 'conflict', message: 'Last human workspace administrator: ' + blocker } }
  }
  await open(workspace.workspaceId + '/system?filter=members')
  await page.locator('[name=login]').fill('qa')
  await page.locator('[name=password]').fill('synthetic')
  await button('登入').click()
  await button('測試 · qa').click()
  await button('管理 乙區管理員').click()
  await button('停用').click()
  await button('確認停用').click()
  await page.getByText(new RegExp(blocker + '.*指定接任者')).waitFor()
  assert.doesNotMatch(await page.locator('body').innerText(), /Last human|冪等鍵|乙區管理員/)
  assert.equal(writes, 1)
})
