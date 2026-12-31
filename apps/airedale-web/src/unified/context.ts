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
    const tabs = ['分層規範', '正式記憶']
    if (ctx.workspaceAdmin && ctx.workspace.roles.includes('workspace_admin')) tabs.push('記憶審查')
    tabs.push('Markdown 匯出')
    if (ctx.workspaceAdmin || ctx.workspace.roles.some(r => r === 'developer' || r === 'reviewer')) tabs.push('執行紀錄')
    const current = ref(tabs[0])
    let query = ''
    const panel = projection(ctx, async s => {
      switch (current.value) {
        case '分層規範': return rules(s)
        case 'Markdown 匯出': return exportsView(s)
        default: return memory(s, current.value === '正式記憶' ? 'search' : 'review', query, q => {
          query = q
          panel.refresh()
        })
      }
    }, () => { query = '' })
    function change(tab: string) {
      panel.clear()
      current.value = tab
      query = ''
      if (tab !== '執行紀錄') panel.refresh()
    }
    panel.refresh()
    return () => h('section', { class: 'context-panel ds-panel stack' }, [
      tabList('context', '規範與記憶', tabs.map(key => ({ key, label: key })), current.value, change),
      tabPanel('context', current.value, current.value === '執行紀錄' ? [h(RunCenter, { ctx })] : panel.view()),
    ])
  },
})
