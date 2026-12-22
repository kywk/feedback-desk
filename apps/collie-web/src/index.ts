/// <reference types="vite/client" />
import { createApp, h, reactive, ref, watch } from 'vue'
import { authenticate, beginOidc, consumeCallback, type Client, type Schema } from './api.ts'
import { createAccess } from './access.ts'
import RetentionPanel from './retention/RetentionPanel.ts'
import { workspacePermissions } from './workbench/permissions.ts'
import { Administration } from './admin.ts'
import { Workbench, readiness } from './workbench.ts'
import { createDemoClient, demoOrganizations, demoPrincipal, demoWorkspaces } from './demo-client.ts'
import { icon } from './icons.ts'
import { useNavigation } from './shell/navigation.ts'
import { sidebar } from './shell/Sidebar.ts'
import { workspaceHeader } from './shell/WorkspaceHeader.ts'
import '@airedale/ui/style.css'
import './style.css'

const access = createAccess()
const { view } = access
const provider = import.meta.env.VITE_COLLIE_OIDC_PROVIDER_ID

export function mountCollieApp(initialDemo = false) {
  const navigation = useNavigation()
  const { nav, sidebarCollapsed, mobileNavOpen, accountMenuOpen, wsMenuOpen, dismissMenus } = navigation
  const workspacesByOrg = reactive<Record<string, Schema['WorkspaceSummary'][]>>({})

  const demo = reactive({
    active: initialDemo,
    client: initialDemo ? createDemoClient() : undefined as Client | undefined,
    org: demoOrganizations[0].organizationId,
    workspace: demoWorkspaces[0] as Schema['Workspace'] | undefined,
    message: '',
  })

  function enterDemo() {
    demo.client = createDemoClient()
    demo.org = demoOrganizations[0].organizationId
    demo.workspace = demoWorkspaces[0]
    demo.message = ''
    demo.active = true
    nav.value = 'tickets'
    accountMenuOpen.value = false
  }

  function exitDemo() {
    demo.active = false
    demo.client = undefined
    nav.value = 'tickets'
    accountMenuOpen.value = false
  }

  async function preloadOrgWorkspaces() {
    if (demo.active) return
    const client = access.client()
    if (!client) return
    await Promise.all(view.organizations.map(async org => {
      if (org.organizationId === view.org && view.workspaces.length) {
        workspacesByOrg[org.organizationId] = view.workspaces
        return
      }
      if (workspacesByOrg[org.organizationId]) return
      try {
        const spaces = await client.workspaces(org.organizationId)
        if (client === access.client() && view.organizations.includes(org)) workspacesByOrg[org.organizationId] = spaces
      } catch {
        return
      }
    }))
  }

  const organizationAdmin = ref(false)
  watch(() => view.org, async (org, _, cleanup) => {
    organizationAdmin.value = false
    const client = access.client()
    if (!org || !client || view.user?.platformAdmin) return
    let current = true
    cleanup(() => { current = false })
    const allowed = await client.isAdmin(org).catch(() => false)
    if (current && client === access.client()) organizationAdmin.value = allowed
  }, { flush: 'sync' })

  watch(() => view.organizations, organizations => {
    for (const id of Object.keys(workspacesByOrg)) delete workspacesByOrg[id]
    if (organizations.length) preloadOrgWorkspaces()
  })

  window.addEventListener('keydown', event => {
    if (event.key === 'Escape') {
      accountMenuOpen.value = false
      wsMenuOpen.value = false
    }
  })

  function checkCallback() {
    if (demo.active) return
    const query = new URLSearchParams(location.search)
    if (['code', 'state', 'error'].some(key => query.has(key))) {
      history.replaceState(null, '', location.pathname)
      access.login(() => authenticate('finishOidc', consumeCallback(query)))
    }
  }
  checkCallback()

  function submit(event: SubmitEvent) {
    event.preventDefault()
    const form = event.currentTarget as HTMLFormElement
    const data = new FormData(form)
    const login = String(data.get('login')).trim()
    const password = String(data.get('password'))
    form.querySelector<HTMLInputElement>('input[type=password]')!.value = ''
    access.login(() => authenticate('loginLocal', { login, password }))
  }

  function loginPanel() {
    return h('div', { class: 'login-shell' }, [
      h('section', { class: 'login-card' }, [
        h('div', { class: 'login-brand' }, [
          h('span', { class: 'brand-mark', 'aria-hidden': 'true' }),
          h('div', [
            h('h1', 'Collie 工作區'),
            h('p', '多來源工單收件、AI 協作分析與 Human-in-the-Loop 修復審查後台'),
          ]),
        ]),
        h('div', { role: 'status', class: 'status-banner' }, view.busy ? '處理中…' : view.message),
        h('form', { class: 'auth-form', onSubmit: submit }, [
          h('label', ['帳號', h('input', { name: 'login', autocomplete: 'username', required: true, placeholder: '輸入本機管理員或團隊帳號' })]),
          h('label', ['密碼', h('input', { type: 'password', name: 'password', autocomplete: 'current-password', required: true })]),
          h('button', { class: 'primary full', disabled: view.busy }, '本機登入'),
        ]),
        h('div', { class: 'divider' }, h('span', '或使用企業單一登入')),
        h('form', {
          class: 'auth-form compact-form',
          onSubmit(event: SubmitEvent) {
            event.preventDefault()
            const providerId = provider || String(new FormData(event.currentTarget as HTMLFormElement).get('provider'))
            access.run(async () => beginOidc(await authenticate('startOidc', { providerId })))
          },
        }, [
          !provider && h('label', ['OIDC 供應者 ID', h('input', {
            name: 'provider', required: true, placeholder: '請輸入管理員提供的 UUID',
            pattern: '[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}',
          })]),
          h('button', { class: 'full', disabled: view.busy }, '使用 OIDC 單一登入'),
        ]),
        h('div', { class: 'demo-callout' }, [
          h('div', [
            h('strong', '本地尚未連線後端服務？'),
            h('small', '可先開啟互動預覽檢視完整工作區介面（使用合成範例資料，不連線真實服務）。'),
          ]),
          h('button', { type: 'button', onClick: enterDemo }, '進入互動預覽'),
        ]),
      ]),
    ])
  }

  function appShell() {
    const isDemo = demo.active
    const user = isDemo ? demoPrincipal : view.user!
    const client = isDemo ? demo.client! : access.client()!
    const orgs = isDemo ? demoOrganizations : view.organizations
    const org = isDemo ? demo.org : view.org
    const current = isDemo ? demo.workspace : view.workspace
    const busy = isDemo ? false : view.busy
    const statusMsg = isDemo ? demo.message : (view.busy ? '處理中…' : view.message)

    function orgSpaces(orgId: string): Schema['WorkspaceSummary'][] {
      if (isDemo) return demoWorkspaces.filter(w => w.organizationId === orgId)
      if (orgId === view.org && view.workspaces.length) return view.workspaces
      return workspacesByOrg[orgId] ?? []
    }

    async function switchWorkspace(orgId: string, workspaceId: string) {
      mobileNavOpen.value = false
      accountMenuOpen.value = false
      if (isDemo) {
        demo.org = orgId
        demo.workspace = demoWorkspaces.find(w => w.workspaceId === workspaceId)
        nav.value = 'tickets'
        return
      }
      if (view.org !== orgId) {
        await access.selectOrg(orgId)
      }
      await access.selectWorkspace(workspaceId)
      nav.value = 'tickets'
    }

    const refresh = () => {
      accountMenuOpen.value = false
      if (isDemo) demo.message = '已重新整理預覽權限（合成範例）。'
      else { nav.value = 'tickets'; access.refresh() }
    }
    const denied = (status: number) => {
      if (isDemo) demo.message = '預覽模式：權限檢查狀態 ' + status
      else { nav.value = 'tickets'; access.denied(client, org, current, status) }
    }
    async function created(id: string) {
      if (isDemo) {
        demo.workspace = demoWorkspaces.find(w => w.workspaceId === id) ?? demo.workspace
        demo.message = '工作區已建立（預覽）。'
        return
      }
      await access.selectOrg(org)
      if (view.org === org && view.workspaces.some(w => w.workspaceId === id)) await access.selectWorkspace(id)
      if (view.org === org) view.message = '工作區已建立。'
    }
    async function granted() {
      if (isDemo) {
        demo.message = '已更新連線設定（預覽）。'
        return
      }
      await access.refresh()
      if (view.org === org) view.message = '已更新連線設定。'
    }

    const isWsAdmin = workspacePermissions(current).manager
    const showOrgAdmin = !!org && (user.platformAdmin || organizationAdmin.value)
    const currentOrg = orgs.find(o => o.organizationId === org)

    return h('div', {
      class: 'app-shell' +
        (sidebarCollapsed.value ? ' is-collapsed' : '') +
        (mobileNavOpen.value ? ' nav-open' : ''),
    }, [
      sidebar({
        navigation, user, current, currentOrg, orgs, busy, isDemo, showOrgAdmin, orgSpaces,
        loaded: id => !!workspacesByOrg[id], selectOrg: access.selectOrg, switchWorkspace, refresh,
        logout: isDemo ? exitDemo : access.logout,
      }),
      (mobileNavOpen.value || accountMenuOpen.value || wsMenuOpen.value) && h('div', {
        class: mobileNavOpen.value ? 'sidebar-scrim' : 'menu-backdrop',
        onClick: dismissMenus,
      }),

      h('div', { class: 'workspace-frame' }, [
        isDemo && h('div', { class: 'demo-banner', role: 'note' }, [
          h('div', { class: 'row compact' }, [
            icon('spark', 15),
            h('strong', '合成範例預覽模式'),
            h('span', '目前使用記憶體合成資料展示介面（Super Admin 權限檢視），未連線真實後端。'),
          ]),
          h('button', { type: 'button', class: 'ghost-sm', onClick: exitDemo }, '切換至登入頁'),
        ]),

        workspaceHeader(navigation, current, busy, isDemo),

        h('main', { class: 'desk-content' }, [
          statusMsg && h('div', { role: 'status', class: 'status-banner' }, statusMsg),

          !current && h('section', { class: 'panel empty-state' }, [
            icon('layers', 24),
            h('p', '請從左側欄選擇工作區開始檢視工單。'),
          ]),

          current && !current.roles.length && readiness(current),

          nav.value === 'admin' && showOrgAdmin && org && !busy && h('section', { class: 'panel' }, [
            h('h2', '組織工作區與連線授權管理'),
            h(Administration, {
              key: org + ':' + current?.workspaceId,
              client, org, space: current, denied, created, granted,
            }),
          ]),

          nav.value === 'retention' && current && isWsAdmin && !busy && h(RetentionPanel, {
            key: 'retention:' + current.workspaceId,
            workspaceId: current.workspaceId,
            token: client.retentionToken(),
            onDenied: denied,
          }),

          (nav.value === 'tickets' || (isWsAdmin && (nav.value === 'sources' || nav.value === 'agents'))) &&
            current && current.roles.length > 0 && !busy && h(Workbench, {
              key: current.workspaceId,
              client,
              space: current,
              denied,
              section: nav.value,
              onSelectSection: s => { nav.value = s },
            }),
        ]),
      ]),
    ])
  }

  window.addEventListener('pageshow', event => {
    if (!demo.active && event.persisted && view.user) access.refresh()
  })
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden && view.user && !view.busy) {
      access.refresh()
    }
  })

  createApp({
    render: () => (demo.active || view.user) ? appShell() : loginPanel(),
  }).mount('#app')
}

if (!document.documentElement.dataset.colliePreview) {
  mountCollieApp(false)
}
