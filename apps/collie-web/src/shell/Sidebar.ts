import { h } from 'vue'
import type { Schema } from '../api.ts'
import { icon } from '../icons.ts'
import { settingsItems } from './WorkspaceHeader.ts'
import type { Navigation } from './navigation.ts'

const roles: Record<Schema['Workspace']['roles'][number], string> = {
  workspace_admin: '工作區管理員',
  developer: '開發人員',
  reviewer: '審查人員',
  viewer: '檢視人員',
  reporter: '報案人',
}

export interface SidebarProps {
  navigation: Navigation
  user: Schema['Principal']
  current?: Schema['Workspace']
  currentOrg?: Schema['Organization']
  orgs: Schema['Organization'][]
  busy: boolean
  isDemo: boolean
  showOrgAdmin: boolean
  orgSpaces: (org: string) => Schema['WorkspaceSummary'][]
  loaded: (org: string) => boolean
  selectOrg: (org: string) => Promise<void>
  switchWorkspace: (org: string, workspace: string) => Promise<void>
  refresh: () => void
  logout: () => void
}

function accountMenu(props: SidebarProps) {
  const { user, current, currentOrg, busy, isDemo, refresh, logout } = props
  const { accountMenuOpen, sidebarCollapsed } = props.navigation
  const settings = settingsItems(current, isDemo)
  const { selectNav } = props.navigation
  return h('div', { class: 'sidebar-footer' }, [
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
          current && [
            h('div', { class: 'popover-section-label' }, '工作區'),
            h('button', { class: 'popover-item', role: 'menuitem', onClick: () => selectNav('tickets') },
              [icon('inbox', 20), '工單佇列']),
          ],
          (settings.length > 0 || props.showOrgAdmin) && h('div', { class: 'popover-section-label' }, '管理'),
          ...settings.map(item => h('button', {
            role: 'menuitem', class: 'popover-item', disabled: busy, onClick: () => selectNav(item.id),
          }, [icon(item.iconName, 20), item.label])),
          props.showOrgAdmin && h('button', {
            role: 'menuitem', class: 'popover-item', onClick: () => selectNav('admin'),
          }, [icon('admin', 20), '組織與授權']),
          h('div', { class: 'popover-section-label' }, '個人'),
          h('button', {
            type: 'button',
            role: 'menuitem',
            class: 'popover-item',
            disabled: busy,
            onClick: refresh,
          }, [icon('refresh', 20), h('span', '重新整理權限')]),
          h('button', {
            type: 'button',
            role: 'menuitem',
            class: 'popover-item popover-danger',
            disabled: busy,
            onClick: () => {
              props.navigation.dismissMenus()
              logout()
            },
          }, [icon('logout', 20), h('span', isDemo ? '離開預覽返回登入' : '登出')]),
        ]),
      ]),

      h('button', {
        type: 'button',
        class: 'account-trigger' + (accountMenuOpen.value ? ' is-open' : ''),
        'aria-haspopup': 'menu',
        'aria-expanded': accountMenuOpen.value,
        title: '更多功能', 'aria-label': '更多功能',
        onClick: (e: MouseEvent) => props.navigation.toggleMenu('account', e),
      }, [
        icon('more', 22),
        !sidebarCollapsed.value && h('strong', '更多功能'),
        !sidebarCollapsed.value && icon('chevrons', 15),
      ]),
    ]),
  ])
}

function workspaceLinks(props: SidebarProps) {
  const { current, orgs, orgSpaces, loaded, busy, isDemo, showOrgAdmin, selectOrg, switchWorkspace } = props
  const { sidebarCollapsed, nav, selectNav } = props.navigation
  return h('div', { class: 'sidebar-scroll' }, [
    sidebarCollapsed.value ? h('button', {
      class: 'nav-item', title: '組織與工作區', 'aria-label': '組織與工作區',
      onClick: props.navigation.toggleSidebar,
    }, [icon('layers', 22)]) :
    h('nav', { class: 'sidebar-section', 'aria-label': '組織與工作區工單' }, [
      ...orgs.map(o => {
        const spaces = orgSpaces(o.organizationId)
        return h('div', { class: 'sidebar-org-group', key: o.organizationId }, [
          h('div', { class: 'sidebar-org-label' }, [
            icon('building', 13),
            h('span', o.name),
          ]),
          !isDemo && !spaces.length && loaded(o.organizationId) && h('button', {
            class: 'nav-item', disabled: busy, title: o.name,
            onClick: async () => {
              props.navigation.dismissMenus()
              await selectOrg(o.organizationId)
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
              icon('inbox', 20),
              h('span', { class: 'workspace-nav-text' }, w.name),
            ])
          }),
        ])
      }),
    ]),

    showOrgAdmin && h('nav', { class: 'sidebar-section sidebar-admin-section', 'aria-label': '組織管理' }, [
      !sidebarCollapsed.value && h('div', { class: 'sidebar-section-label' }, '組織管理'),
      h('button', {
        type: 'button',
        title: '組織與授權', 'aria-label': '組織與授權',
        class: 'nav-item' + (nav.value === 'admin' ? ' is-active' : ''),
        'aria-current': nav.value === 'admin' ? 'page' : undefined,
        onClick: () => selectNav('admin'),
      }, [
        icon('admin', 20),
        !sidebarCollapsed.value && h('span', '組織與授權'),
      ]),
    ]),
  ])
}

export function sidebar(props: SidebarProps) {
  const { sidebarCollapsed, mobileNavOpen, narrow, selectNav, dismissMenus } = props.navigation
  return h('aside', { class: 'sidebar', 'aria-label': '主導覽', inert: narrow.value && !mobileNavOpen.value }, [
    h('div', { class: 'sidebar-head' }, [
      h('button', {
        class: 'sidebar-brand', 'aria-label': 'Collie 工作區首頁', title: 'Collie 工作區首頁',
        onClick: () => selectNav('tickets'),
      }, [
        h('img', { src: new URL('../brand/mark.svg', import.meta.url).href, alt: '' }),
        !sidebarCollapsed.value && h('strong', 'Collie'),
      ]),
      narrow.value && h('button', {
        class: 'icon-btn', 'aria-label': '關閉導覽選單', onClick: dismissMenus,
      }, [icon('close', 20)]),
    ]),
    workspaceLinks(props),
    accountMenu(props),
  ])
}
