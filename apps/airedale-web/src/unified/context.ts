import { copy, tabs as tabLabels } from '../locales/sdlc-ctx.ts'
import { defineComponent, h, ref, type PropType } from 'vue'
import { exportsView, memory } from './context-memory.ts'
import { rules } from './context-rules.ts'
import { projection } from './context-shared.ts'
import { tabList, tabPanel } from './layout.ts'
import { RunCenter } from './run-center.ts'
import type { AdminContext } from './views.ts'

export const ContextCenter = defineComponent({
  props: { ctx: { type: Object as PropType<AdminContext>, required: true } },
  setup({ ctx }) {
    type Tab = keyof typeof tabLabels
    const tabs: Tab[] = ['rules', 'memory']
    if (ctx.workspaceAdmin && ctx.workspace.roles.includes('workspace_admin')) tabs.push('review')
    tabs.push('markdown')
    if (ctx.workspaceAdmin || ctx.workspace.roles.some(r => r === 'developer' || r === 'reviewer')) tabs.push('runs')
    const current = ref(tabs[0])
    let query = ''
    const panel = projection(ctx, async s => {
      switch (current.value) {
        case 'rules': return rules(s)
        case 'markdown': return exportsView(s)
        default: return memory(s, current.value === 'memory' ? 'search' : 'review', query, q => {
          query = q
          panel.refresh()
        })
      }
    }, () => { query = '' })
    function change(tab: Tab) {
      panel.clear()
      current.value = tab
      query = ''
      if (tab !== 'runs') panel.refresh()
    }
    panel.refresh()
    return () => h('section', { class: 'context-panel ds-panel stack' }, [
      tabList('context', copy.center, tabs.map(key => ({ key, label: tabLabels[key] })), current.value, change),
      tabPanel('context', current.value, current.value === 'runs' ? [h(RunCenter, { ctx })] : panel.view()),
    ])
  },
})
