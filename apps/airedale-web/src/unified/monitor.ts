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
import { copy, tabs } from '../locales/monitor.ts'
import { common } from '../locales/common.ts'
import { note } from '../locale.ts'

const runs = ['sources', 'center', 'audit', 'agentAudit', 'usage'] as const
const tasks = ['center', 'all', 'queued', 'attention'] as const
const history = ['events', 'jobs', 'receipts'] as const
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
    if (tab === 'receipts') return page(ticket + '/receipts', (r: Schema['OperationReceipt']) => receiptItem(r, selected.ticketId))
    if (tab === 'jobs') return page(ticket + '/jobs', jobItem)
    return page('/tasks/' + selected.taskId + '/events', eventItem)
  }
  switch (tab) {
    case 'sources': return page('/sources', sourceItem)
    case 'audit': return page('/audit', auditItem)
    case 'agentAudit': return page('/agent-audit', agentAuditItem)
    case 'usage': return page('/agent-usage', meterItem)
    default:
      // The API has no state filter. Include later pages in the attention queue.
      return { rows: await list(ctx.request, '/tasks', signal, taskItem), next: '' }
  }
}

export const Monitor = defineComponent({
  props: { ctx: { type: Object as PropType<AdminContext>, required: true } },
  setup(p) {
    const scope = ref(0)
    const tab = ref<Tab>('all'), rows = shallowRef<Item[]>([])
    const selected = shallowRef<Selection>(), busy = ref(false), error = note()
    const cursors = ref<string[]>([]), next = ref('')
    let active: AbortController | undefined
    let previous: Tab = 'all'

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
      if (target === 'center') return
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
          ? () => copy.denied : () => copy.failed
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
      void load(page === 'runs' ? 'sources' : filter === 'attention' ? 'attention' : 'center')
    }, { immediate: true })

    function row({ title, state, detail, task }: Item) {
      return h('li', [
        h('div', { class: 'row' }, [state && badge(state), h('strong', title())]),
        h('div', detail.map(text => h('div', text()))),
        task && h('div', { class: 'row' }, [
          button(copy.runs, () => {
            previous = tab.value
            selected.value = task
            void load('events')
          }),
          p.ctx.allowed.has('tickets') && button(copy.openTicket, () => p.ctx.go('tickets', undefined, task.ticketId)),
        ]),
      ])
    }
    return () => {
      if (!authorized(p.ctx)) return h('p', { role: 'alert' }, copy.noPermission)
      const selection = selected.value
      const options = selection ? history : p.ctx.page === 'runs' ? runs : tasks
      const current = tab.value
      const visible = rows.value.filter(({ task }) => {
        if (current === 'queued') return task?.state === 'queued'
        if (current === 'attention') return task && ['failed', 'stopping', 'reconciling'].includes(task.state)
        return true
      })
      const trail = cursors.value
      return h('section', { class: 'ds-panel stack monitor' }, [
        current !== 'center' && h('div', { class: 'row' }, [
          selection && button(copy.back, () => { selected.value = undefined; void load(previous) }),
          h('h2', tabs[current]),
          iconButton('refresh', copy.refresh, () => load(current), busy.value),
        ]),
        selection && h('p', current === 'events' ? copy.task(selection.taskId) : copy.ticket(selection.ticketId)),
        tabList<Tab>('monitor', copy.label, options.map(key => ({ key, label: tabs[key] })), current, key => {
          if (!selection && p.ctx.page === 'tasks' && current !== 'center' && key !== 'center' && !error.value && !busy.value) tab.value = key
          else void load(key)
        }),
        tabPanel('monitor', current, current === 'center' ? [h(RunCenter, { key: scope.value, ctx: p.ctx })] : [
          current === 'attention' && h('p', copy.attentionHint),
          current === 'usage' && p.ctx.allowed.has('metrics') && h('div', [
            button(copy.costCoverage, () => p.ctx.go('metrics', 'usage')),
          ]),
          error.value ? h('p', { role: 'alert' }, error.value) : h('div', { role: 'status' },
            busy.value ? common.reading : visible.length ? copy.rows(visible.length) : copy.empty),
          visible.length > 0 && h('ul', { class: 'monitor-list' }, visible.map(row)),
          !busy.value && (trail.length > 1 || next.value) && h('div', { class: 'row' }, [
            button(common.previousPage, () => load(current, trail.slice(0, -1)), false, trail.length <= 1),
            button(common.nextPage, () => load(current, [...trail, next.value]), false, !next.value),
          ]),
        ]),
      ])
    }
  },
})
