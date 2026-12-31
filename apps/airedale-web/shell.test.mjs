import { locale } from './src/locale.ts'
import { sections } from './src/locales/navigation.ts'
import test from 'node:test'
import assert from 'node:assert/strict'
import { acceptanceSender, ApiError, directory, organizationAdmin, scopedRequest, publicDetail, readAll, reportSender, request, ticketRequest, verify } from './src/unified/api.ts'
import { homeSections, landing, permitted, preferredPage, publicRoute, resolve, taskMenu, pages } from './src/unified/routes.ts'

const space = crypto.randomUUID()
const org = crypto.randomUUID()
const userId = crypto.randomUUID()
const session = { userId, expiresAt: new Date(Date.now() + 120000).toISOString(), accessToken: crypto.randomUUID() }
const signal = new AbortController().signal

test('E01/E05 直接網址、上一頁及預設頁共用角色與選區限制', () => {
  const reporter = permitted(['reporter'], false)
  const engineer = permitted(['developer'], false)
  const reviewer = permitted(['reviewer'], false)
  const admin = permitted(['workspace_admin'], false)
  const url = '#/' + space + '/handoffs/' + crypto.randomUUID()
  assert.equal(resolve(url, space, reporter), undefined)
  assert.equal(resolve(url, org, engineer), undefined)
  assert.equal(resolve(url, space, engineer).page, 'handoffs')
  assert.equal(resolve(url + '/extra', space, engineer), undefined)
  assert.equal(resolve('#/' + space + '/reports?filter=waiting_input', space, reporter).filter, 'waiting_input')
  assert.equal(resolve('#/' + space + '/reports?filter=urgent', space, reporter), undefined)
  assert.equal(landing(engineer, null), 'overview')
  assert.equal(landing(engineer, 'home'), 'home')
  assert.equal(landing(engineer, 'tickets'), 'tickets')
  assert.equal(landing(reporter, null), 'home')
  assert.ok(engineer.has('new') && !engineer.has('reviews'))
  assert.ok(reviewer.has('reviews') && !reviewer.has('settings'))
  assert.ok(admin.has('settings') && !admin.has('system') && !admin.has('reviews'))
  assert.ok(!permitted(['viewer'], false).has('new'))
})

test('組織分頁只列啟用項目，游標編碼且拒絕循環', async t => {
  const urls = []
  t.mock.method(globalThis, 'fetch', async url => {
    urls.push(url)
    return Response.json({ items: [{ state: 'disabled' }, { state: 'active' }], nextCursor: urls.length === 2 ? null : 'a+b' })
  })
  const rows = await directory(signal, '/organizations', session.accessToken)
  assert.equal(rows.length, 2)
  assert.equal(urls[1], '/api/v1/organizations?cursor=a%2Bb')
  await assert.rejects(directory(signal, '/organizations', session.accessToken), { status: 503 })
})

test('切區後核對工作階段及工作區，不採用異區或已撤銷的授權', async t => {
  const principal = { userId, kind: 'human', organizationId: org, workspaceId: space }
  const workspace = { organizationId: org, workspaceId: space, state: 'active', roles: ['reporter'] }
  t.mock.method(globalThis, 'fetch', async (url, opts) => {
    assert.equal(opts.headers.get('Authorization'), 'Bearer ' + session.accessToken)
    assert.equal(opts.cache, 'no-store')
    assert.equal(opts.credentials, 'omit')
    return Response.json(url.endsWith('/auth/session') ? principal : workspace, { headers: { ETag: '"v1"' } })
  })
  assert.equal((await verify(signal, session, org, space)).match, '"v1"')
  workspace.roles = []
  await assert.rejects(verify(signal, session, org, space), { status: 403 })
  workspace.roles = ['developer']
  principal.organizationId = space
  await assert.rejects(verify(signal, session, org, space), { status: 403 })
})

test('舊工作區晚到的成功回應及後續寫入一律丟棄', async t => {
  const scope = new AbortController()
  const fetchMock = t.mock.method(globalThis, 'fetch', async () => {
    scope.abort()
    return Response.json({ items: ['expired'] })
  })
  await assert.rejects(request(scope.signal, '/auth/session'), { name: 'AbortError' })
  await assert.rejects(request(scope.signal, '/auth/session', { method: 'DELETE' }), { name: 'AbortError' })
  assert.equal(fetchMock.mock.callCount(), 1)
})

test('公開連結限定工作區與產品，限單憑證不能放進網址', () => {
  const product = crypto.randomUUID()
  assert.deepEqual(publicRoute('#/public/' + space + '/' + product), { space, product, lookup: false })
  assert.equal(publicRoute('#/lookup/' + space + '/token'), undefined)
  assert.equal(publicRoute('#/public/' + space + '/other'), undefined)
  assert.equal(publicRoute('#/lookup/' + space + '?token=secret'), undefined)
})

test('工作台依授權入口帶入查詢，逾期與優先度分開，游標只編碼一次', async () => {
  const { tickets, initialFilters } = await import('./src/unified/desk-data.ts')
  const urls = []
  const ctx = { signal, principal: { userId }, request: async url => {
    urls.push(url)
    return { data: { items: [] } }
  } }
  const shortcut = resolve('#/' + space + '/tickets?filter=urgent', space, permitted(['developer'], false))
  const filters = initialFilters(shortcut.filter)
  await tickets({ ...ctx, ...shortcut }, { ...filters, unread: true }, 'next')
  await tickets({ ...ctx, page: 'todo' }, initialFilters(), null)
  await tickets({ ...ctx, page: 'tickets' }, { keyword: '', urgency: 'overdue' }, 'a+b')
  await tickets({ ...ctx, page: 'tickets' }, { keyword: '', urgency: 'P0' }, null)
  assert.deepEqual(urls, [
    '/tickets?limit=50&cursor=next&unread=true&criticalOrOverdue=true',
    '/tickets?limit=50&assigneeId=' + userId,
    '/tickets?limit=50&cursor=a%2Bb&overdue=true',
    '/tickets?limit=50&priority=P0',
  ])
})

test('跨單回應拒讀，對話分頁未完成就離開時中止，不推進已讀', async () => {
  const { readDetail } = await import('./src/unified/desk-data.ts')
  const ticketId = crypto.randomUUID()
  const controller = new AbortController()
  const calls = []
  const ctx = { page: 'reports', request: async path => {
    calls.push(path)
    if (calls.length === 1) return { data: { ticketId: crypto.randomUUID() } }
    if (calls.length === 2) return { data: { ticketId, unread: true } }
    if (calls.length === 4) controller.abort()
    return { data: { items: [], nextCursor: 'x+' } }
  } }
  await assert.rejects(readDetail(ctx, ticketId, signal), { status: 404 })
  await assert.rejects(readDetail(ctx, ticketId, controller.signal), { name: 'AbortError' })
  assert.equal(calls.length, 4)
  assert.equal(calls.at(-1), '/tickets/' + ticketId + '/messages?cursor=x%2B')
})

for (const mode of ['公開', '登入']) {
  test('E01 ' + mode + '重試沿用附件、授權與金鑰，連續送相同內容另開新單', async t => {
    const calls = []
    let sessions = 0
    let uploads = 0
    const root = '/workspaces/' + space
    const attachmentId = crypto.randomUUID()
    const file = new File(['test'], 'test.txt')
    const report = { summary: '合成報案', description: '保留原文\n第二行', productId: crypto.randomUUID() }
    t.mock.method(globalThis, 'fetch', async (url, opts) => {
      if (url.endsWith('/public/sessions')) {
        assert.equal(opts.headers.has('Authorization'), false)
        return Response.json({ accessToken: 'grant' + ++sessions })
      }
      const token = opts.headers.get('Authorization')
      if (url.endsWith('/attachments')) {
        uploads++
        assert.equal(token, mode === '公開' ? 'Bearer grant1' : 'Bearer user')
        return Response.json({ attachmentId })
      }
      calls.push({ url, token, key: opts.headers.get('Idempotency-Key'), body: JSON.parse(opts.body) })
      if (calls.length === 1) throw new TypeError('離線')
      return Response.json({ ticketId: crypto.randomUUID(), state: 'accepted', displayKey: 'T-' + calls.length }, { status: 202 })
    })
    const upload = async (send, files) => {
      assert.equal(files[0], file)
      return [(await send('/attachments', { method: 'POST' })).data.attachmentId]
    }
    const authorized = (path, opts) => request(signal, root + path, { ...opts, token: 'user' })
    const create = reportSender(signal, space, upload, mode === '登入' ? authorized : undefined)
    await assert.rejects(create(report, [file]), TypeError)
    const first = await create(report, [file])
    const second = await create(report, [])
    const third = await create(report, [])
    assert.notEqual(first.ticketId, second.ticketId)
    assert.notEqual(second.ticketId, third.ticketId)
    assert.notEqual(calls[2].key, calls[3].key)
    assert.deepEqual(calls[2].body, calls[3].body)
    assert.equal(calls[3].token, mode === '公開' ? 'Bearer grant3' : 'Bearer user')
    assert.deepEqual(calls[0], calls[1])
    assert.ok(calls[0].key)
    assert.deepEqual(calls[0].body, { ...report, attachmentIds: [attachmentId] })
    assert.deepEqual(calls[2].body, report)
    assert.notEqual(calls[1].key, calls[2].key)
    assert.equal(calls[2].token, mode === '公開' ? 'Bearer grant2' : 'Bearer user')
    assert.equal(calls[2].url, '/api/v1' + root + (mode === '公開' ? '/public/tickets' : '/tickets'))
    assert.equal(uploads, 1)
    assert.equal(sessions, mode === '公開' ? 3 : 0)
  })
}

test('E04 限單查詢拒絕跨單、外部來源及內部對話，離開後拒絕寫入', async t => {
  const ticketId = crypto.randomUUID()
  const controller = new AbortController()
  const read = ticketRequest(controller.signal, space, ticketId, 'single')
  const path = '/tickets/' + ticketId
  const ticket = { ticketId, publicProgress: { stage: 'processing', questions: [], results: [], allowedActions: [] } }
  const fetch = t.mock.method(globalThis, 'fetch', async (url, opts) => {
    assert.equal(opts.headers.get('Authorization'), 'Bearer single')
    if (url.endsWith(path)) return Response.json(ticket, { headers: { ETag: '"a"' } })
    if (url.endsWith('/messages')) return Response.json({ items: [{ visibility: 'internal' }], nextCursor: 'x+' })
    assert.ok(url.endsWith('/messages?cursor=x%2B'))
    return Response.json({ items: [{ visibility: 'public' }] })
  })
  await assert.rejects(publicDetail(read, crypto.randomUUID()), { status: 403 })
  await assert.rejects(async () => read(path + '/../' + crypto.randomUUID()), { status: 403 })
  assert.equal(fetch.mock.callCount(), 0)
  assert.deepEqual((await publicDetail(read, ticketId)).messages, [{ visibility: 'public' }])
  ticket.sourceKind = 'jira'
  await assert.rejects(publicDetail(read, ticketId), { status: 403 })
  controller.abort()
  await assert.rejects(read(path + '/messages', { method: 'POST' }), { name: 'AbortError' })
})

test('E04 限單驗收依 allowedActions、ETag 與原鍵重試，412 後舊操作失效', async () => {
  const ticket = { ticketId: crypto.randomUUID(), sourceKind: 'builtin', allowedActions: ['unresolved'] }
  const calls = []
  const send = async (path, options) => {
    calls.push({ path, options })
    throw new ApiError(calls.length === 1 ? 503 : 412)
  }
  const accept = acceptanceSender(send, ticket, '"v4"', signal)
  await assert.rejects(accept({ outcome: 'resolved' }), { status: 403 })
  const body = { outcome: 'unresolved', comment: '仍可重現' }
  for (const status of [503, 412, 412]) await assert.rejects(accept(body), { status })
  assert.equal(calls.length, 2)
  assert.deepEqual(calls[0], calls[1])
  assert.equal(calls[0].path, '/tickets/' + ticket.ticketId + '/acceptance')
  assert.equal(calls[0].options.match, '"v4"')
  assert.equal(calls[0].options.expected, 202)
  assert.deepEqual(calls[0].options.body, body)
})

test('E04 上傳傳送原始位元組與短效授權，子元件離開即取消', async t => {
  const controller = new AbortController()
  const body = new Blob(['測試'])
  const options = { body, method: 'PUT', uploadToken: 'synthetic', signal: controller.signal }
  t.mock.method(globalThis, 'fetch', async (_, opts) => {
    assert.equal(opts.body, body)
    assert.equal(opts.headers.get('Content-Type'), 'application/octet-stream')
    assert.equal(opts.headers.get('Upload-Token'), 'synthetic')
    controller.abort()
    return Response.json({})
  })
  await assert.rejects(request(signal, '/attachments', options), { name: 'AbortError' })
})

test('E04 驗收受理後須重讀，跨單收據不視為成功', async () => {
  const ticket = { ticketId: crypto.randomUUID(), sourceKind: 'builtin', allowedActions: ['resolved', 'help'] }
  const send = async () => ({ data: { ticketId: ticket.ticketId, state: 'accepted' } })
  const accept = acceptanceSender(send, ticket, '"v1"', signal)
  await accept({ outcome: 'help' })
  await assert.rejects(accept({ outcome: 'resolved' }), { status: 412 })
  const other = acceptanceSender(send, { ...ticket, ticketId: crypto.randomUUID() }, '"v2"', signal)
  await assert.rejects(other({ outcome: 'resolved' }), { status: 403 })
})

test('決策佇列與單頁共用角色限制，追蹤責任保留實際決策類型', async () => {
  const { decisions } = await import('./src/unified/desk-data.ts')
  const ticketId = crypto.randomUUID()
  for (const [page, kind, role] of [['todo', 'todo', 'developer'], ['handoffs', 'handover', 'developer'], ['reviews', 'review', 'reviewer']]) {
    const hash = '#/' + space + '/' + page + '/' + ticketId
    let calls = 0
    const ctx = { page, signal, allowed: permitted([role], false), request: async path => {
      calls++
      assert.equal(path, '/decisions?kind=' + kind + '&limit=50&cursor=a%2Bb')
      return { data: { items: [{ ticketId, kind: kind === 'todo' ? 'handover' : kind }], nextCursor: 'next' } }
    } }
    assert.equal(resolve(hash, space, ctx.allowed).ticketId, ticketId)
    const data = await decisions(ctx, 'a+b')
    assert.equal(data.items[0].kind, kind === 'todo' ? 'handover' : kind)
    assert.equal(data.nextCursor, 'next')
    for (const denied of ['reporter', 'viewer', 'workspace_admin', role === 'developer' ? 'reviewer' : 'developer']) {
      const allowed = permitted([denied], false)
      assert.equal(resolve(hash, space, allowed), undefined)
      await assert.rejects(decisions({ ...ctx, allowed }, null), { status: 403 })
    }
    assert.equal(calls, 1)
  }
})

test('拒收錯誤佇列、異區能力與重讀後晚到的結果', async () => {
  const { decisions, readWorkbench } = await import('./src/unified/desk-data.ts')
  const scope = new AbortController()
  const ctx = { page: 'reviews', allowed: permitted(['reviewer'], false), signal: scope.signal,
    workspace: { workspaceId: space }, request: async path => path === '/workbench'
      ? { data: { workspaceId: org } } : { data: { items: [{ ticketId: crypto.randomUUID(), kind: 'handover' }] } } }
  await assert.rejects(decisions(ctx, null), { status: 503 })
  await assert.rejects(readWorkbench(ctx, signal), { status: 403 })
  const pending = readWorkbench(ctx, scope.signal)
  const queue = decisions(ctx, null)
  scope.abort()
  await assert.rejects(pending, { name: 'AbortError' })
  await assert.rejects(queue, { name: 'AbortError' })
})

test('工作區能力只能縮減單筆授權，停用分析仍可人工接手與停止', async () => {
  const { restrictActions } = await import('./src/unified/desk-data.ts')
  const ticket = { allowedActions: ['assign', 'reply', 'takeover', 'analyze', 'retry', 'cancel'] }
  const limited = restrictActions(ticket, { capabilities: ['takeover', 'repair'] })
  assert.deepEqual(limited.allowedActions, ['takeover', 'cancel'])
  assert.equal(ticket.allowedActions.length, 6)
})

test('U7 來源、案例與知識的直接網址依角色限制', () => {
  for (const role of ['developer', 'viewer', 'reviewer', 'reporter', 'workspace_admin']) {
    const allowed = permitted([role], false)
    const opens = key => !!resolve('#/' + space + '/' + key, space, allowed)
    assert.equal(opens('cases'), role === 'developer')
    assert.equal(opens('sources'), role === 'workspace_admin')
    assert.equal(opens('profile'), true)
    for (const key of ['knowledge', 'documents'])
      assert.equal(opens(key), ['developer', 'reviewer', 'viewer'].includes(role))
  }
})

test('引用原單只列可見外部來源，依工作區綁定去重，撤權丟棄前頁', async () => {
  const { externalSources } = await import('./src/unified/api.ts')
  const row = { kind: 'jira', connectionId: crypto.randomUUID() }
  const send = async path => {
    if (path === '/workbench/sources') return { data: { items: [row, { kind: 'builtin' }], nextCursor: 'a+' } }
    assert.equal(path, '/workbench/sources?cursor=a%2B')
    return { data: { items: [row] } }
  }
  assert.deepEqual(await externalSources(send, signal), [row])
  await assert.rejects(externalSources(path => {
    if (path.includes('?')) throw new ApiError(403)
    return send(path)
  }, signal), { status: 403 })
})

test('U8 報表、執行紀錄、AI 任務及預設頁逐一核對所有工作區角色組合', () => {
  const roles = ['developer', 'reviewer', 'viewer', 'reporter', 'workspace_admin']
  for (let mask = 1; mask < 32; mask++) {
    const selected = roles.filter((_, i) => mask & (1 << i))
    const allowed = permitted(selected, false)
    for (const [page, grant] of [['board', 7], ['metrics', 7], ['runs', 16], ['tasks', 1], ['settings', 16], ['system', 0]]) {
      const visible = Boolean(mask & grant)
      assert.equal(allowed.has(page), visible)
      assert.equal(preferredPage(allowed, page), visible ? page : 'home')
      assert.equal(!!resolve('#/' + space + '/' + page, space, allowed), visible)
    }
    for (const { actions } of homeSections(allowed)) {
      for (const [, page, filter] of actions) {
        const hash = '#/' + space + '/' + page + (filter ? '?filter=' + filter : '')
        assert.equal(resolve(hash, space, allowed)?.page, page)
      }
    }
  }
})

test('U8 管理分區禁止跨權限直連，平台權限不授予組織或工作區管理', () => {
  const platform = permitted(['viewer'], true)
  const manager = permitted(['reporter'], false, true)
  const admin = permitted(['workspace_admin'], false)
  const route = (key, allowed, orgAdmin = false) => resolve('#/' + space + '/' + key, space, allowed, orgAdmin)
  for (const name of ['members', 'integration']) {
    assert.equal(route('system?filter=' + name, platform), undefined)
    assert.equal(route('system?filter=' + name, manager, true).filter, name)
  }
  assert.equal(route('system?filter=vault', platform).filter, 'vault')
  assert.equal(route('settings?filter=policy', manager, true), undefined)
  assert.equal(route('settings?filter=vault', admin), undefined)
  assert.equal(route('settings', admin).filter, 'agents')
  assert.equal(route('metrics?filter=usage', platform).filter, 'usage')
})

test('U8 組管以目前組織本人的有效人員紀錄為準', async t => {
  const row = { userId, kind: 'human', state: 'active', role: 'organization_admin' }
  let result = row
  t.mock.method(globalThis, 'fetch', async url => {
    assert.equal(url, '/api/v1/organizations/' + org + '/members/' + userId)
    return typeof result === 'number' ? new Response(null, { status: result }) : Response.json(result)
  })
  assert.equal(await organizationAdmin(signal, session, org), true)
  for (result of [403, 404, { ...row, userId: org }, { ...row, role: 'member' },
    { ...row, kind: 'service' }, { ...row, state: 'disabled' }])
    assert.equal(await organizationAdmin(signal, session, org), false)
  result = 401
  await assert.rejects(organizationAdmin(signal, session, org), { status: 401 })
})

test('U8 管理請求鎖定範圍、支援 204，拒絕後只通知一次且不自動重送', async t => {
  const calls = [], denied = []
  let status = 204
  t.mock.method(globalThis, 'fetch', async (url, options) => {
    assert.equal(options.headers.get('Authorization'), 'Bearer ' + session.accessToken)
    calls.push(url)
    return new Response(null, { status })
  })
  const root = '/organizations/' + org
  const send = scopedRequest(signal, session, root, e => denied.push(e.status))
  const platform = scopedRequest(signal, session, '', e => denied.push(e.status))
  for (const path of ['x', '/../other', '/%2e%2e/other', '/..\\other', '/.\n./other'])
    await assert.rejects(send(path), { status: 400 })
  await assert.rejects(platform(root), { status: 400 })
  await send('', { method: 'PUT', expected: 204 })
  await platform('/master-key/rotate', { method: 'POST', expected: 204 })
  assert.deepEqual(calls, ['/api/v1' + root, '/api/v1/master-key/rotate'])
  for (status of [404, 403, 401, 412])
    await assert.rejects(send('/members?cursor=a%2Bb'), { status })
  assert.deepEqual(denied, [404, 403, 401])
  assert.equal(calls.length, 6)
})

test('進入工作區的三項驗權並行送出，任一失敗即拒絕', async t => {
  const principal = { userId, kind: 'human', organizationId: org, workspaceId: space }
  const workspace = { organizationId: org, workspaceId: space, state: 'active', roles: ['developer'] }
  const member = { userId, kind: 'human', state: 'active', role: 'organization_admin' }
  let waiting = [], denied = ''
  t.mock.method(globalThis, 'fetch', async url => {
    await new Promise(resolve => {
      waiting.push(resolve)
      if (waiting.length === 3) waiting.splice(0).forEach(run => run())
    })
    if (denied && url.endsWith(denied)) return Response.json({}, { status: 403 })
    return Response.json(url.endsWith('/auth/session') ? principal : url.includes('/members/') ? member : workspace,
      { headers: { ETag: '"v1"' } })
  })
  assert.equal((await verify(signal, session, org, space)).orgAdmin, true)
  denied = '/workspaces/' + space
  await assert.rejects(verify(signal, session, org, space), { status: 403 })
})

test('完整清單依序讀完，循環游標或中途離開不交付部分內容', async () => {
  const paths = []
  const replies = [{ items: [1], nextCursor: 'a+b' }, { items: [2], nextCursor: null }]
  const send = async path => { paths.push(path); return { data: replies[paths.length - 1] } }
  assert.deepEqual(await readAll(send, '/items', signal), [1, 2])
  assert.deepEqual(paths, ['/items', '/items?cursor=a%2Bb'])
  await assert.rejects(readAll(async () => ({ data: { items: [1], nextCursor: 'x' } }), '/items', signal), { status: 503 })
  const leaving = new AbortController()
  await assert.rejects(readAll(async () => {
    leaving.abort()
    return { data: { items: [1] } }
  }, '/items', leaving.signal), { name: 'AbortError' })
})

test('V25 任務導覽、預設頁與直連共用角色限制，卡片識別與工單分開', () => {
  const card = crypto.randomUUID()
  const root = '#/' + space + '/'
  for (const role of ['reporter', 'developer', 'viewer', 'reviewer', 'workspace_admin']) {
    const allowed = permitted([role], true, true)
    const menu = taskMenu(allowed)
    assert.deepEqual(Object.keys(menu).map(key => sections[key]), ['', '報案中心', '日常工作', '開發與驗證', '工作區管理', '設定'])
    assert.deepEqual(Object.values(menu).flat().sort(), [...allowed].sort())
    const team = ['developer', 'reviewer', 'viewer'].includes(role)
    assert.equal(menu.daily.includes('board'), team)
    assert.equal(menu.administration.includes('workflow'), role === 'workspace_admin')
    assert.equal(!!resolve(root + 'workflow', space, allowed), role === 'workspace_admin')
    assert.equal(preferredPage(allowed, 'workflow'), role === 'workspace_admin' ? 'workflow' : 'home')
    assert.deepEqual(resolve(root + 'board/' + card + '?filter=mine', space, allowed),
      team ? { page: 'board', workItemId: card, filter: 'mine' } : undefined)
    assert.equal(resolve(root + 'board/' + card, org, allowed), undefined)
    for (const path of ['board/bad', 'board/' + card + '/extra', 'board?filter=urgent',
      'board?filter=mine&filter=all', 'workflow/' + card, 'workflow?filter=members'])
      assert.equal(resolve(root + path, space, allowed), undefined)
  }
  assert.equal(resolve(root + 'board', space, permitted([], true, true)), undefined)
})

test('D01 工作階段在解析回應期間到期，拒收晚到內容與後續寫入', async t => {
  const scope = new AbortController()
  const current = { ...session }
  const denied = []
  const send = scopedRequest(scope.signal, current, '/workspaces/' + space, e => denied.push(e.status))
  const fetch = t.mock.method(globalThis, 'fetch', async () => ({
    status: 200, headers: new Headers(), json: async () => {
      current.expiresAt = new Date(0).toISOString()
      return { items: ['expired'] }
    },
  }))
  await assert.rejects(send('/tickets'), { status: 401 })
  await assert.rejects(send('/tickets', { method: 'POST' }), { status: 401 })
  assert.deepEqual(denied, [401, 401])
  assert.equal(fetch.mock.callCount(), 1)
})

test('V25 切換語言只改分組與頁名，權限、網址和捷徑保持不變', t => {
  const allowed = permitted(['developer', 'workspace_admin'], false)
  const menu = taskMenu(allowed)
  const targets = () => homeSections(allowed).flatMap(s => s.actions.map(([, ...target]) => target))
  const before = targets()
  t.after(() => { locale.value = 'zh-TW' })
  locale.value = 'en'
  assert.deepEqual(taskMenu(allowed), menu)
  assert.deepEqual(targets(), before)
  assert.deepEqual(Object.keys(menu).map(key => sections[key]),
    ['', 'Reporting', 'Daily work', 'Development and verification', 'Workspace administration', 'Settings'])
  assert.deepEqual([pages.board, pages.workflow, pages.context], ['Work board', 'Workflow', 'Rules and memory'])
  for (const key of allowed) assert.equal(resolve('#/' + space + '/' + key, space, allowed)?.page, key)
  assert.equal(resolve('#/' + space + '/reviews', space, allowed), undefined)
})
