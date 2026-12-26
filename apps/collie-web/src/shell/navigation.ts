import { nextTick, ref } from 'vue'
import type { WorkbenchSection } from '../workbench.ts'

export type NavTab = WorkbenchSection | 'monitoring' | 'retention' | 'admin'

export function useNavigation() {
  const nav = ref<NavTab>('tickets')
  const homeRevision = ref(0)
  const sidebarCollapsed = ref(false)
  const mobileNavOpen = ref(false)
  const accountMenuOpen = ref(false)
  const wsMenuOpen = ref(false)
  const narrow = ref(false)
  const preference = 'collie.sidebar.collapsed'
  let saved: boolean | undefined
  let opener: HTMLElement | undefined

  function dismissMenus() {
    const drawer = mobileNavOpen.value
    mobileNavOpen.value = false
    accountMenuOpen.value = false
    wsMenuOpen.value = false
    const target = drawer && typeof document !== 'undefined' ? document.querySelector<HTMLElement>('.mobile-menu-btn') : opener
    opener = undefined
    if (target) nextTick(() => target.focus())
  }

  function selectNav(id: NavTab) {
    if (id === 'tickets') homeRevision.value++
    nav.value = id
    dismissMenus()
  }

  function toggleSidebar() {
    if (narrow.value) {
      mobileNavOpen.value = true
      nextTick(() => document.querySelector<HTMLElement>('.sidebar-brand')?.focus())
    } else {
      saved = sidebarCollapsed.value = !sidebarCollapsed.value
      try { localStorage.setItem(preference, String(saved)) } catch { /* 本頁仍可切換 */ }
    }
  }

  function toggleMenu(kind: 'account' | 'settings', event: MouseEvent) {
    const open = kind === 'account' ? accountMenuOpen : wsMenuOpen
    if (open.value) {
      closePopup()
      return
    }
    accountMenuOpen.value = wsMenuOpen.value = false
    opener = event.currentTarget as HTMLElement
    open.value = true
    nextTick(() => document.querySelector<HTMLElement>('[role=menu] button:enabled')?.focus())
  }

  function closePopup(restoreFocus = true) {
    accountMenuOpen.value = wsMenuOpen.value = false
    if (restoreFocus) opener?.focus()
    opener = undefined
  }

  function connect() {
    const mobile = matchMedia('(max-width: 960px)')
    const wide = matchMedia('(min-width: 1280px)')
    try {
      const value = localStorage.getItem(preference)
      if (value !== null) saved = value === 'true'
    } catch { /* 採用螢幕預設值 */ }
    function resize() {
      dismissMenus()
      narrow.value = mobile.matches
      sidebarCollapsed.value = !mobile.matches && (saved ?? !wide.matches)
    }
    resize()
    mobile.addEventListener('change', resize)
    wide.addEventListener('change', resize)
    document.addEventListener('click', event => {
      if (opener && event.target instanceof Element && !opener.parentElement?.contains(event.target)) {
        closePopup(document.activeElement === document.body || !!document.activeElement?.closest('[role=menu]'))
      }
    }, true)
    document.addEventListener('keydown', event => {
      if (event.key === 'Escape') {
        if (accountMenuOpen.value || wsMenuOpen.value) closePopup()
        else if (mobileNavOpen.value) dismissMenus()
      }
      if (!opener) return
      if (event.key === 'Tab') return closePopup()
      if (!['ArrowUp', 'ArrowDown'].includes(event.key)) return
      const buttons = Array.from(document.querySelectorAll<HTMLElement>('[role=menu] button:enabled'))
      if (!buttons.length) return
      event.preventDefault()
      const delta = event.key === 'ArrowUp' ? -1 : 1
      buttons[(buttons.indexOf(document.activeElement as HTMLElement) + delta + buttons.length) % buttons.length].focus()
    })
  }
  return { nav, homeRevision, sidebarCollapsed, mobileNavOpen, accountMenuOpen, wsMenuOpen, narrow,
    selectNav, dismissMenus, toggleSidebar, toggleMenu, connect }
}

export type Navigation = ReturnType<typeof useNavigation>
