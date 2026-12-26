import { statusNotice } from '../notice.ts'
import { h } from 'vue'
import type { Client } from '../api.ts'
import { sidebar, type SidebarProps } from './Sidebar.ts'
import { workspaceHeader } from './WorkspaceHeader.ts'
import { AgentMonitoring } from '../monitoring/index.ts'
import RetentionPanel from '../retention/RetentionPanel.ts'
import { workspacePermissions } from '../workbench/permissions.ts'
import { Administration } from '../admin.ts'
import { Workbench, readiness } from '../workbench.ts'
import { icon } from '../icons.ts'

interface ShellProps extends SidebarProps {
  org: string
  client: Client
  statusMsg: string
  denied: (status: number) => void
  granted: () => void
  created: (id: string) => void
  exitDemo: () => void
}

function content(props: ShellProps) {
  const { navigation: { nav }, org, current, client, busy, statusMsg, showOrgAdmin, denied, granted, created } = props
  const isWsAdmin = workspacePermissions(current).manager
  return h('main', { class: 'desk-content' }, [
    statusMsg && statusNotice(statusMsg, 'status-banner'),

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

    nav.value === 'monitoring' && current && isWsAdmin && !props.isDemo && !busy && h(AgentMonitoring, {
      key: current.workspaceId, client, id: current.workspaceId, denied,
    }),

    nav.value === 'retention' && current && isWsAdmin && !busy && h(RetentionPanel, {
      key: 'retention:' + current.workspaceId,
      workspaceId: current.workspaceId,
      token: client.retentionToken(),
      onDenied: denied,
    }),

    (nav.value === 'tickets' || (isWsAdmin && (nav.value === 'sources' || nav.value === 'agents'))) &&
      current && current.roles.length > 0 && !busy && h(Workbench, {
        key: current.workspaceId + '/' + props.navigation.homeRevision.value,
        client,
        space: current,
        denied,
        section: nav.value,
        onSelectSection: s => { nav.value = s },
      }),
  ])
}

export function appShell(props: ShellProps) {
  const { navigation, current, busy, isDemo, exitDemo } = props
  const { sidebarCollapsed, mobileNavOpen, accountMenuOpen, wsMenuOpen, dismissMenus } = navigation
  return h('div', {
    class: 'app-shell' +
      (sidebarCollapsed.value ? ' is-collapsed' : '') +
      (mobileNavOpen.value ? ' nav-open' : ''),
  }, [
    sidebar(props),
    (mobileNavOpen.value || accountMenuOpen.value || wsMenuOpen.value) && h('div', {
      class: mobileNavOpen.value ? 'sidebar-scrim' : 'menu-backdrop',
      onClick: dismissMenus,
    }),

    h('div', { class: 'workspace-frame', inert: mobileNavOpen.value }, [
      isDemo && h('div', { class: 'demo-banner', role: 'note' }, [
        h('div', { class: 'row compact' }, [
          icon('spark', 15),
          h('strong', '合成範例預覽模式'),
          h('span', '目前使用記憶體合成資料展示介面（Super Admin 權限檢視），未連線真實後端。'),
        ]),
        h('button', { type: 'button', class: 'ghost-sm', onClick: exitDemo }, '切換至登入頁'),
      ]),

      workspaceHeader(navigation, current, busy, isDemo),

      content(props),
    ]),
  ])
}
