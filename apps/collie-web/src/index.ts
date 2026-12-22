/// <reference types="vite/client" />
import { createApp, h, reactive, ref, watch } from 'vue'
import { authenticate, beginOidc, consumeCallback, type Client, type Schema } from './api.ts'
import { createAccess } from './access.ts'
import RetentionPanel from './retention/RetentionPanel.ts'
import { workspacePermissions } from './workbench/permissions.ts'
import { Administration } from './admin.ts'
import { Workbench, readiness, type WorkbenchSection } from './workbench.ts'
import { createDemoClient, demoOrganizations, demoPrincipal, demoWorkspaces } from './demo-client.ts'
import { icon } from './icons.ts'
import '@airedale/ui/style.css'
import './style.css'

const access = createAccess()
const { view } = access
const provider = import.meta.env.VITE_COLLIE_OIDC_PROVIDER_ID

const roles: Record<Schema['Workspace']['roles'][number], string> = {
  workspace_admin: '工作區管理員',
  developer: '開發人員',
  reviewer: '審查人員',
  viewer: '檢視人員',
  reporter: '報案人',
}

type NavTab = WorkbenchSection | 'retention' | 'admin'

export function mountCollieApp(initialDemo = false) {
  const nav = ref<NavTab>('tickets')
  const sidebarCollapsed = ref(false)
  const mobileNavOpen = ref(false)
  const accountMenuOpen = ref(false)
  const wsMenuOpen = ref(false)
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
    const wsSettingsItems: { id: NavTab, label: string, iconName: 'sources' | 'agents' | 'retention', show: boolean }[] = [
      { id: 'sources', label: '來源連線設定', iconName: 'sources', show: isWsAdmin },
      { id: 'agents', label: 'AI 代理與政策', iconName: 'agents', show: isWsAdmin },
      { id: 'retention', label: '保存與合規', iconName: 'retention', show: isWsAdmin && !isDemo },
    ]
    const visibleWsSettings = wsSettingsItems.filter(item => item.show)
    const showOrgAdmin = !!org && (user.platformAdmin || organizationAdmin.value)
    const inWsSetting = nav.value === 'sources' || nav.value === 'agents' || nav.value === 'retention'

    const selectNav = (id: NavTab) => {
      nav.value = id
      mobileNavOpen.value = false
      wsMenuOpen.value = false
    }

    const currentOrg = orgs.find(o => o.organizationId === org)
    const userInitial = (user.displayName.trim()[0] || 'U').toUpperCase()

    return h('div', {
      class: 'app-shell' +
        (sidebarCollapsed.value ? ' is-collapsed' : '') +
        (mobileNavOpen.value ? ' nav-open' : ''),
    }, [
      h('aside', { class: 'sidebar', 'aria-label': '主導覽' }, [
        h('div', { class: 'sidebar-head' }, [
          h('div', { class: 'sidebar-brand' }, [
            h('span', { class: 'brand-mark', 'aria-hidden': 'true' }),
            !sidebarCollapsed.value && h('div', [
              h('strong', 'Collie'),
              h('small', 'Issue & AI Ops'),
            ]),
          ]),
          h('button', {
            type: 'button',
            class: 'icon-btn sidebar-toggle-btn',
            title: sidebarCollapsed.value ? '展開左側欄' : '收合左側欄',
            'aria-label': sidebarCollapsed.value ? '展開左側欄' : '收合左側欄',
            'aria-expanded': !sidebarCollapsed.value,
            onClick: () => { sidebarCollapsed.value = !sidebarCollapsed.value },
          }, [icon('sidebarToggle', 16)]),
        ]),

        /* 主區域：直接攤平組織與工作區，點選即直達該工作區工單佇列 */
        h('div', { class: 'sidebar-scroll' }, [
          h('nav', { class: 'sidebar-section', 'aria-label': '組織與工作區工單' }, [
            ...orgs.map(o => {
              const spaces = orgSpaces(o.organizationId)
              return h('div', { class: 'sidebar-org-group', key: o.organizationId }, [
                !sidebarCollapsed.value && h('div', { class: 'sidebar-org-label' }, [
                  icon('building', 13),
                  h('span', o.name),
                ]),
                !isDemo && !spaces.length && workspacesByOrg[o.organizationId] && h('button', {
                  class: 'nav-item', disabled: busy, title: o.name,
                  onClick: async () => {
                    await access.selectOrg(o.organizationId)
                    nav.value = 'tickets'
                  },
                }, '選取組織'),
                ...spaces.map(w => {
                  const isCurrent = current?.workspaceId === w.workspaceId
                  const isActiveTickets = isCurrent && nav.value === 'tickets'
                  return h('button', {
                    type: 'button',
                    key: w.workspaceId,
                    disabled: busy,
                    title: `${o.name} · ${w.name}（工單佇列）`,
                    class: 'nav-item workspace-nav-item' + (isActiveTickets ? ' is-active' : isCurrent ? ' is-selected' : ''),
                    'aria-current': isActiveTickets ? 'page' : undefined,
                    onClick: () => switchWorkspace(o.organizationId, w.workspaceId),
                  }, [
                    sidebarCollapsed.value
                      ? h('span', { class: 'ws-mini-badge', 'aria-hidden': 'true' }, w.name.slice(0, 1))
                      : [
                          icon('inbox', 16),
                          h('span', { class: 'workspace-nav-text' }, w.name),
                        ],
                  ])
                }),
              ])
            }),
          ]),

          showOrgAdmin && h('nav', { class: 'sidebar-section sidebar-admin-section', 'aria-label': '組織管理' }, [
            !sidebarCollapsed.value && h('div', { class: 'sidebar-section-label' }, '組織管理'),
            h('button', {
              type: 'button',
              title: '組織與授權',
              class: 'nav-item' + (nav.value === 'admin' ? ' is-active' : ''),
              'aria-current': nav.value === 'admin' ? 'page' : undefined,
              onClick: () => selectNav('admin'),
            }, [
              icon('admin', 16),
              !sidebarCollapsed.value && h('span', '組織與授權'),
            ]),
          ]),
        ]),

        /* 底部：帳號資訊與登出選單 */
        h('div', { class: 'sidebar-footer' }, [
          h('div', { class: 'account-menu-wrap' }, [
            accountMenuOpen.value && h('div', {
              class: 'account-popover',
              role: 'menu',
              'aria-label': '帳號與操作選單',
            }, [
              h('div', { class: 'popover-header' }, [
                h('strong', user.displayName),
                h('small', (user.platformAdmin ? '平台管理員' : '團隊成員') + (currentOrg ? ' · ' + currentOrg.name : '')),
                current && h('div', { class: 'role-tags' },
                  current.roles.length
                    ? current.roles.map(r => h('span', { class: 'role-tag', key: r }, roles[r]))
                    : [h('span', { class: 'role-tag' }, '未授予角色')],
                ),
              ]),
              h('div', { class: 'popover-actions' }, [
                h('button', {
                  type: 'button',
                  role: 'menuitem',
                  class: 'popover-item',
                  disabled: busy,
                  onClick: refresh,
                }, [icon('refresh', 15), h('span', '重新整理權限')]),
                h('button', {
                  type: 'button',
                  role: 'menuitem',
                  class: 'popover-item popover-danger',
                  disabled: busy,
                  onClick: () => {
                    accountMenuOpen.value = false
                    if (isDemo) exitDemo()
                    else access.logout()
                  },
                }, [icon('logout', 15), h('span', isDemo ? '離開預覽返回登入' : '登出')]),
              ]),
            ]),

            h('button', {
              type: 'button',
              class: 'account-trigger' + (accountMenuOpen.value ? ' is-open' : ''),
              'aria-haspopup': 'menu',
              'aria-expanded': accountMenuOpen.value,
              title: user.displayName,
              onClick: () => { accountMenuOpen.value = !accountMenuOpen.value },
            }, [
              h('span', { class: 'avatar-badge', 'aria-hidden': 'true' }, userInitial),
              !sidebarCollapsed.value && h('span', { class: 'account-trigger-meta' }, [
                h('strong', user.displayName),
                h('small', user.platformAdmin ? '平台管理員' : '團隊成員'),
              ]),
              !sidebarCollapsed.value && icon('chevrons', 15),
            ]),
          ]),
        ]),
      ]),

      (mobileNavOpen.value || accountMenuOpen.value || wsMenuOpen.value) && h('div', {
        class: mobileNavOpen.value ? 'sidebar-scrim' : 'menu-backdrop',
        onClick: () => {
          mobileNavOpen.value = false
          accountMenuOpen.value = false
          wsMenuOpen.value = false
        },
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

        h('header', { class: 'topbar' }, [
          h('div', { class: 'row compact' }, [
            h('button', {
              type: 'button',
              class: 'icon-btn mobile-menu-btn',
              'aria-label': '切換導覽選單',
              'aria-expanded': mobileNavOpen.value,
              onClick: () => { mobileNavOpen.value = !mobileNavOpen.value },
            }, [icon('menu', 18)]),
            h('div', { class: 'topbar-title' }, [
              h('h1', current ? current.name : '選擇工作區'),
              current && h('code', current.slug),
            ]),
          ]),
          h('div', { class: 'row compact' }, [
            current && visibleWsSettings.length > 0 && h('div', { class: 'ws-menu-wrap' }, [
              h('button', {
                type: 'button',
                class: inWsSetting || wsMenuOpen.value ? 'ws-settings-btn is-active' : 'ws-settings-btn',
                disabled: busy,
                'aria-haspopup': 'menu',
                'aria-expanded': wsMenuOpen.value,
                onClick: () => { wsMenuOpen.value = !wsMenuOpen.value },
              }, [
                icon('settings', 15),
                h('span', '工作區設定'),
              ]),
              wsMenuOpen.value && h('div', {
                class: 'ws-popover',
                role: 'menu',
                'aria-label': '工作區設定選單',
              }, [
                h('div', { class: 'popover-section-label ws-popover-title' }, current.name),
                ...visibleWsSettings.map(item => h('button', {
                  type: 'button',
                  role: 'menuitem',
                  key: item.id,
                  class: 'popover-item' + (nav.value === item.id ? ' is-active' : ''),
                  onClick: () => selectNav(item.id),
                }, [
                  h('span', { class: 'row compact' }, [icon(item.iconName, 15), h('span', item.label)]),
                  nav.value === item.id && icon('check', 14),
                ])),
              ]),
            ]),
          ]),
        ]),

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
