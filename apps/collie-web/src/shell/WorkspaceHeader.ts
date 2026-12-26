import { h } from 'vue'
import type { Schema } from '../api.ts'
import { icon } from '../icons.ts'
import { workspacePermissions } from '../workbench/permissions.ts'
import type { Navigation, NavTab } from './navigation.ts'

export function settingsItems(current: Schema['Workspace'] | undefined, isDemo: boolean) {
  const isWsAdmin = workspacePermissions(current).manager
  const wsSettingsItems: { id: NavTab, label: string, iconName: 'sources' | 'agents' | 'retention', show: boolean }[] = [
    { id: 'sources', label: '來源連線設定', iconName: 'sources', show: isWsAdmin },
    { id: 'agents', label: 'AI 代理與政策', iconName: 'agents', show: isWsAdmin },
    { id: 'monitoring', label: 'AI 執行監控', iconName: 'agents', show: isWsAdmin && !isDemo },
    { id: 'retention', label: '保存與合規', iconName: 'retention', show: isWsAdmin && !isDemo },
  ]
  return wsSettingsItems.filter(item => item.show)
}

export function workspaceHeader(navigation: Navigation, current: Schema['Workspace'] | undefined, busy: boolean, isDemo: boolean) {
  const { nav, mobileNavOpen, wsMenuOpen, selectNav, narrow, sidebarCollapsed } = navigation
  const visibleWsSettings = settingsItems(current, isDemo)
  const label = narrow.value ? '切換導覽選單' : sidebarCollapsed.value ? '展開左側欄' : '收合左側欄'
  const inWsSetting = visibleWsSettings.some(item => item.id === nav.value)
  return h('header', { class: 'topbar' }, [
    h('div', { class: 'row compact' }, [
      h('button', {
        type: 'button',
        class: narrow.value ? 'icon-btn mobile-menu-btn' : 'icon-btn sidebar-toggle-btn',
        title: label,
        'aria-label': label,
        'aria-expanded': narrow.value ? mobileNavOpen.value : !sidebarCollapsed.value,
        onClick: navigation.toggleSidebar,
      }, [icon(narrow.value ? 'menu' : 'sidebarToggle', 20)]),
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
          onClick: (e: MouseEvent) => navigation.toggleMenu('settings', e),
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
  ])
}
