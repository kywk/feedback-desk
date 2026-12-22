import { ref } from 'vue'
import type { WorkbenchSection } from '../workbench.ts'

export type NavTab = WorkbenchSection | 'monitoring' | 'retention' | 'admin'

export function useNavigation() {
  const nav = ref<NavTab>('tickets')
  const sidebarCollapsed = ref(false)
  const mobileNavOpen = ref(false)
  const accountMenuOpen = ref(false)
  const wsMenuOpen = ref(false)
  const selectNav = (id: NavTab) => {
    nav.value = id
    mobileNavOpen.value = false
    wsMenuOpen.value = false
  }

  function dismissMenus() {
    mobileNavOpen.value = false
    accountMenuOpen.value = false
    wsMenuOpen.value = false
  }
  return { nav, sidebarCollapsed, mobileNavOpen, accountMenuOpen, wsMenuOpen, selectNav, dismissMenus }
}

export type Navigation = ReturnType<typeof useNavigation>
