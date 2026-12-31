import { RunCenter } from './run-center.ts'
import { defineComponent, h, ref, shallowRef, watch, type PropType } from 'vue'
import { ApiError, type Schema } from './api.ts'
import { badge, button } from './controls.ts'
import { iconButton, tabList, tabPanel } from './layout.ts'
import { list } from './sources-data.ts'
import type { AdminContext } from './views.ts'
import {
  agentAuditItem, auditItem, eventItem, jobItem, meterItem, receiptItem, sourceItem, taskItem, type Item,
} from './monitor-data.ts'
import './monitor.css'

const runs = ['來源健康', '執行監控中心', '工作區稽核', 'AI 稽核', 'AI 用量'] as const
const tasks = ['執行監控中心', '全部任務', '排隊中', '失敗或停滯'] as const
const history = ['執行事件', '工單佇列', '工單收據'] as const
type Tab = (typeof runs | typeof tasks | typeof history)[number]
type Selection = NonNullable<Item['task']>

function authorized({ principal, workspace, workspaceAdmin, page, allowed, signal }: AdminContext) {
  return !signal.aborted && principal.kind === 'human' && workspace.state === 'active' &&
    principal.workspaceId === workspace.workspaceId && principal.organizationId === workspace.organizationId &&
    allowed.has(page) && (page === 'tasks' ? workspace.roles.includes('developer') :
      page === 'runs' && workspaceAdmin && workspace.roles.includes('workspace_admin'))
}

async function read(ctx: AdminContext, signal: AbortSignal, tab: Tab, selected: Selection | undefined, cursor: string) {
  async function page<T>(path: string, project: (value: T) => Item) {
    const query = cursor ? '?' + new URLSearchParams({ cursor }) : ''
    const { data } = await ctx.request<{ items: T[]; nextCursor?: string | null }>(path + query, { signal })
    return { rows: data.items.map(project), next: data.nextCursor ?? '' }
  }
  if (selected) {
    const ticket = '/tickets/' + selected.ticketId
    if (tab === '工單收據') return page(ticket + '/receipts', (r: Schema['OperationReceipt']) => receiptItem(r, selected.ticketId))
    if (tab === '工單佇列') return page(ticket + '/jobs', jobItem)
    return page('/tasks/' + selected.taskId + '/events', eventItem)
  }
  switch (tab) {
    case '來源健康': return page('/sources', sourceItem)
    case '工作區稽核': return page('/audit', auditItem)
    case 'AI 稽核': return page('/agent-audit', agentAuditItem)
    case 'AI 用量': return page('/agent-usage', meterItem)
    default:
      // The API has no state filter. Include later pages in the attention queue.
      return { rows: await list(ctx.request, '/tasks', signal, taskItem), next: '' }
  }
}

export const Monitor = defineComponent({
  props: { ctx: { type: Object as PropType<AdminContext>, required: true } },
  setup(p) {
    const scope = ref(0)
    const tab = ref<Tab>('全部任務'), rows = shallowRef<Item[]>([])
    const selected = shallowRef<Selection>(), busy = ref(false), error = ref('')
    const cursors = ref<string[]>([]), next = ref('')
    let active: AbortController | undefined
    let previous: Tab = '全部任務'

    function clear() {
      active?.abort()
      rows.value = []
      next.value = ''
      busy.value = false
      error.value = ''
    }
    function reset() {
      clear()
      selected.value = undefined
      cursors.value = []
    }
    async function load(target: Tab, trail = ['']) {
      const ctx = p.ctx
      clear()
      if (!authorized(ctx)) return reset()
      tab.value = target
      cursors.value = trail
      if (target === '執行監控中心') return
      active = new AbortController()
      const signal = AbortSignal.any([ctx.signal, active.signal])
      busy.value = true
      try {
        const result = await read(ctx, signal, target, selected.value, trail.at(-1)!)
        if (signal.aborted || !authorized(p.ctx)) return
        if (result.next && trail.includes(result.next)) throw new ApiError(502)
        rows.value = result.rows
        next.value = result.next
      } catch (err) {
        if (signal.aborted) return
        selected.value = undefined
        cursors.value = []
        if (history.some(key => key === target)) tab.value = previous
        error.value = err instanceof ApiError && [401, 403, 404].includes(err.status)
          ? '資料不存在或已無查看權限。' : '無法讀取紀錄，請重新整理。'
      } finally {
        if (!signal.aborted) busy.value = false
      }
    }

    watch([() => p.ctx.signal, () => p.ctx.page, () => p.ctx.filter, () => p.ctx.workspace.workspaceId,
      () => p.ctx.principal.userId, () => authorized(p.ctx)], (_, __, cleanup) => {
      reset()
      scope.value++
      const { signal, page, filter } = p.ctx
      signal.addEventListener('abort', reset, { once: true })
      cleanup(() => { signal.removeEventListener('abort', reset); reset() })
      void load(page === 'runs' ? '來源健康' : filter === 'attention' ? '失敗或停滯' : '執行監控中心')
    }, { immediate: true })

    function row({ title, state, detail, task }: Item) {
      return h('li', [
        h('div', { class: 'row' }, [state && badge(state), h('strong', title)]),
        h('div', detail.map(text => h('div', text))),
        task && h('div', { class: 'row' }, [
          button('執行與收據', () => {
            previous = tab.value
            selected.value = task
            void load('執行事件')
          }),
          p.ctx.allowed.has('tickets') && button('查看工單', () => p.ctx.go('tickets', undefined, task.ticketId)),
        ]),
      ])
    }
    return () => {
      if (!authorized(p.ctx)) return h('p', { role: 'alert' }, '無查看權限。')
      const selection = selected.value
      const options = selection ? history : p.ctx.page === 'runs' ? runs : tasks
      const current = tab.value
      const visible = rows.value.filter(({ task }) => {
        if (current === '排隊中') return task?.state === 'queued'
        if (current === '失敗或停滯') return task && ['failed', 'stopping', 'reconciling'].includes(task.state)
        return true
      })
      const trail = cursors.value
      return h('section', { class: 'ds-panel stack monitor' }, [
        current !== '執行監控中心' && h('div', { class: 'row' }, [
          selection && button('返回任務', () => { selected.value = undefined; void load(previous) }),
          h('h2', current),
          iconButton('refresh', '重新整理', () => load(current), busy.value),
        ]),
        selection && h('p', current === '執行事件' ? '任務 ' + selection.taskId : '工單 ' + selection.ticketId + ' · 包含同單其他任務'),
        tabList<Tab>('monitor', '監控項目', options.map(key => ({ key, label: key })), current, key => {
          if (!selection && p.ctx.page === 'tasks' && current !== '執行監控中心' && key !== '執行監控中心' && !error.value && !busy.value) tab.value = key
          else void load(key)
        }),
        tabPanel('monitor', current, current === '執行監控中心' ? [h(RunCenter, { key: scope.value, ctx: p.ctx })] : [
          current === '失敗或停滯' && h('p', '列出失敗、停止中與待對帳任務。待對帳時請先核對原收據，禁止重試。'),
          current === 'AI 用量' && p.ctx.allowed.has('metrics') && h('div', [
            button('查看成本覆蓋率', () => p.ctx.go('metrics', 'usage')),
          ]),
          error.value ? h('p', { role: 'alert' }, error.value) : h('div', { role: 'status' },
            busy.value ? '讀取中…' : visible.length ? `本頁 ${visible.length} 筆` : '目前沒有可見紀錄。'),
          visible.length > 0 && h('ul', { class: 'monitor-list' }, visible.map(row)),
          !busy.value && (trail.length > 1 || next.value) && h('div', { class: 'row' }, [
            button('上一頁', () => load(current, trail.slice(0, -1)), false, trail.length <= 1),
            button('下一頁', () => load(current, [...trail, next.value]), false, !next.value),
          ]),
        ]),
      ])
    }
  },
})
