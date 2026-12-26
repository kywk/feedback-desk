import test from 'node:test'
import assert from 'node:assert/strict'
import { ref } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { useNavigation } from '../src/shell/navigation.ts'
import { workspaceHeader } from '../src/shell/WorkspaceHeader.ts'
import { sidebar } from '../src/shell/Sidebar.ts'
import { useTicketList } from '../src/workbench/TicketList.ts'

test('切換工作區設定會收合抽屜和選單，關閉遮罩不會改變所在頁', () => {
  const state = useNavigation()
  state.mobileNavOpen.value = state.wsMenuOpen.value = true
  state.selectNav('sources')
  assert.equal(state.mobileNavOpen.value, false)
  assert.equal(state.wsMenuOpen.value, false)
  state.accountMenuOpen.value = true
  state.dismissMenus()
  assert.equal(state.accountMenuOpen.value, false)
  assert.equal(state.nav.value, 'sources')
})

test('工作區管理入口隨角色切換清除，預覽不發出保存請求', async () => {
  const nav = useNavigation()
  nav.wsMenuOpen.value = true
  const header = (roles, demo = false) => renderToString(workspaceHeader(nav, { name: 'A', roles }, false, demo))
  assert.match(await header(['workspace_admin']), /來源連線設定.*AI 代理與政策.*AI 執行監控.*保存與合規/)
  assert.doesNotMatch(await header(['workspace_admin'], true), /AI 執行監控|保存與合規/)
  for (const role of ['developer', 'reviewer', 'viewer', 'reporter'])
    assert.doesNotMatch(await header([role]), /工作區設定|來源連線|AI 代理|AI 執行監控|保存與合規/)
})

test('空組織載入後提供選取入口，組織管理只隨組織授權顯示', async () => {
  const props = { navigation: useNavigation(), user: { displayName: 'Demo' },
    orgs: [{ organizationId: 'o', name: 'Org' }], orgSpaces: () => [], loaded: () => false }
  assert.doesNotMatch(await renderToString(sidebar(props)), /選取組織|組織與授權/)
  assert.match(await renderToString(sidebar({ ...props, loaded: () => true, showOrgAdmin: true })), /選取組織.*組織與授權/)
})

test('清單與看板共用工單資料，唯讀角色不會顯示移動控制項', async () => {
  const viewMode = ref('list')
  const list = useTicketList({ filters: ref({}), sources: ref([]), viewMode, busy: ref(false),
    pendingMove: ref(), engineer: false, source: () => '來源' })
  const page = { items: [{ ticketId: 't', displayKey: 'T1', summary: '測試', status: 'open',
    control: 'active', sourceKind: 'builtin', updatedAt: '2026-01-02T00:00:00Z' }] }
  const empty = await renderToString(list({ items: [] }))
  assert.match(empty, /目前沒有符合條件/)
  assert.doesNotMatch(empty, /直接報案/)
  assert.match(await renderToString(list(page)), /<table.*T1.*測試.*來源/)
  viewMode.value = 'board'
  const html = await renderToString(list(page))
  assert.match(html, /工單看板.*T1/)
  assert.doesNotMatch(html, /kanban-move-select|<table|拖曳工單/)
})

test('人工工作區保留進行中工單，清單與看板不提供 AI 移動', async () => {
  const viewMode = ref('list')
  const list = useTicketList({ board: ref({ aiConfigured: false }), filters: ref({}), sources: ref([]),
    viewMode, busy: ref(false), pendingMove: ref(), engineer: true, source: () => '來源' })
  for (const mode of ['list', 'board']) {
    viewMode.value = mode
    const html = await renderToString(list({ items: [{ ticketId: 't', displayKey: 'M1', summary: '尚在處理',
      status: 'in_progress', control: 'active', sourceKind: 'builtin', updatedAt: '2026-01-02T00:00:00Z' }] }))
    assert.match(html, /尚在處理/)
    assert.doesNotMatch(html, /AI 協作|value="ai"/)
  }
})

test('更多功能沿用工作區和組織各自的管理權限，預覽排除正式服務', async () => {
  const navigation = useNavigation()
  navigation.accountMenuOpen.value = true
  const render = (role, showOrgAdmin, isDemo = false) => renderToString(sidebar({
    navigation, user: { displayName: '測試' }, current: { roles: [role] },
    orgs: [], showOrgAdmin, isDemo,
  }))
  for (const role of ['developer', 'viewer', 'reviewer', 'reporter']) {
    const html = await render(role, false)
    assert.match(html, /工單佇列.*重新整理權限.*登出/)
    assert.doesNotMatch(html, /來源連線設定|AI 代理與政策|AI 執行監控|保存與合規|組織與授權/)
  }
  const org = await render('viewer', true)
  assert.match(org, /組織與授權/)
  assert.doesNotMatch(org, /來源連線設定|AI 代理與政策|AI 執行監控|保存與合規/)
  const manager = await render('workspace_admin', false)
  assert.match(manager, /來源連線設定.*AI 代理與政策.*AI 執行監控.*保存與合規/)
  assert.doesNotMatch(manager, /組織與授權/)
  assert.doesNotMatch(await render('workspace_admin', true, true), /AI 執行監控|保存與合規/)
})

test('清單與看板使用本機短日期，無效時間不阻斷其餘工單', async () => {
  const { date } = await import('../src/workbench/presentation.ts')
  for (const iso of ['invalid', '2026-12-26T16:01:00Z']) {
    assert.equal(date(iso), new Date(iso).toLocaleString('zh-TW', { dateStyle: 'short', timeStyle: 'short' }))
  }
})
