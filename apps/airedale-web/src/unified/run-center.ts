import { defineComponent, h, nextTick, onBeforeUnmount, ref, shallowRef, type PropType } from 'vue'
import { ApiError, type Schema } from './api.ts'
import { button, field, select } from './controls.ts'
import { decisionPanel } from './decision-panel.ts'
import { health, originOf, pending, states, validate, verify, type Run } from './run-data.ts'
import { useRunDialog } from './run-dialog.ts'
import { summary } from './run-view.ts'
import type { PageContext } from './views.ts'
import { failure } from './work-data.ts'

export const RunCenter = defineComponent({
  props: { ctx: { type: Object as PropType<PageContext>, required: true } },
  setup({ ctx }) {
    const scope = new AbortController(), signal = AbortSignal.any([ctx.signal, scope.signal])
    const data = shallowRef<Schema['RunList']>(), loading = ref(false), error = ref('')
    const filter = ref(''), query = ref(''), selected = ref(''), heading = ref<HTMLElement>()
    let scroll = 0
    const panel = decisionPanel(ctx, signal, fail, message => { void monitor.resume(message) }, true)
    const monitor = useRunDialog(ctx, signal, fail, () => refresh(selected.value), {
      async enter(run) {
        if (run.decision) await panel.open(run.context.ticket.ticketId, {
          workspaceId: ctx.workspace.workspaceId, current: run.context.current, ref: run.decision,
        }, true, undefined, run)
      },
      leave: panel.leave, saving: () => panel.saving.value, render: panel.render,
    })
    function clear() {
      monitor.clear()
      panel.clear()
      data.value = undefined
      selected.value = query.value = filter.value = ''
    }
    signal.addEventListener('abort', clear, { once: true })
    onBeforeUnmount(() => scope.abort())
    function fail(e: unknown) {
      clear()
      error.value = failure(e)
      nextTick(() => heading.value?.focus?.())
    }
    function matches(r: Run) {
      const { current, ticket } = r.context
      return (!filter.value || (filter.value === 'check' ? pending(r) : filter.value === r.state)) &&
        [current.workItemId, current.visit.nodeId, ticket.ticketId, r.reservation.runId, r.reservation.instanceId]
          .some(s => s.toLowerCase().includes(query.value.trim().toLowerCase()))
    }
    async function refresh(returnTo = '') {
      if (loading.value || signal.aborted) return
      const original = data.value?.runs.find(r => r.reservation.runId === returnTo)
      loading.value = true
      if (!returnTo) selected.value = ''
      error.value = ''
      try {
        verify(ctx, signal)
        const result = await ctx.request<Schema['RunList']>('/runs', { signal })
        verify(ctx, signal)
        const ids = new Set<string>()
        for (const r of result.data.runs) {
          validate(r)
          if (ids.has(r.reservation.runId)) throw new ApiError(403)
          ids.add(r.reservation.runId)
        }
        if (original) {
          const row = result.data.runs.find(r => r.reservation.runId === returnTo)
          if (!row) throw new ApiError(403)
          validate(row, originOf(original))
        }
        data.value = result.data
        loading.value = false
        if (original) {
          await nextTick()
          if (signal.aborted) return
          const target = heading.value?.parentElement?.querySelector<HTMLElement>('[data-run-row="' + returnTo + '"]')
          target?.focus({ preventScroll: true })
          window.scrollTo(0, scroll)
        }
      } catch (e) { if (!signal.aborted) fail(e) }
      finally { loading.value = false }
    }
    function row(r: Run) {
      const { runId } = r.reservation, { current } = r.context
      return h('li', { key: runId }, [
        h('button', { type: 'button', 'data-run-row': runId, disabled: loading.value, 'aria-pressed': selected.value === runId,
          onClick() {
            scroll = window.scrollY
            selected.value = runId
            monitor.open(originOf(r))
          } }, current.visit.nodeId + ' · ' + runId),
        ...summary(r),
        h('small', '耗時 ' + r.usage.elapsedSeconds + ' 秒 · 人工等待 ' + r.usage.humanWaitSeconds + ' 秒' +
          (r.decision ? ' · 有對應決策' : '')),
      ])
    }
    void refresh()
    return () => {
      const list = data.value
      const visible = list?.runs.filter(r => matches(r) || r.reservation.runId === selected.value) ?? []
      return h('section', { class: 'stack run-center' }, [
        h('h2', { ref: heading, tabindex: -1 }, '執行監控中心'),
        h('div', { class: 'ds-toolbar' }, [
          select('執行狀態', filter.value, [{ value: '', label: '全部執行' }, { value: 'check', label: '需查核' },
            ...Object.entries(states).map(([value, label]) => ({ value, label }))], v => { filter.value = v; selected.value = '' }),
          h('div', { class: 'ds-toolbar-end' }, [
            field('搜尋執行、階段、工單、項目或實例', query.value, v => { query.value = v; selected.value = '' }),
            button('重新整理執行', () => refresh(), false, loading.value),
          ]),
        ]),
        error.value && h('p', { role: 'alert' }, error.value),
        loading.value && h('p', { role: 'status' }, '重驗執行清單中…'),
        list && [
          h('details', [h('summary', '實例健康與容量 · ' + list.instances.length),
            ...list.instances.map(i => h('p', i.instanceId + ' · ' + health[i.health] + ' · 已預留 ' + i.reserved + ' / ' + i.capacity))]),
          h('details', [h('summary', '排隊中，尚未預留 · ' + list.queued.length),
            ...list.queued.map(q => h('p', [q.current.visit.nodeId, q.current.workItemId, q.current.visit.visitId].join(' · ')))]),
          h('small', '合成執行 · 服務健康、心跳與有效進展分開計算。'),
          visible.some(r => !matches(r)) && h('p', '原列狀態已變更，暫時保留選取。'),
          !loading.value && (visible.length ? h('ul', { class: 'monitor-list run-list' }, visible.map(row)) :
            h('p', { class: 'ds-empty' }, '目前沒有符合條件的執行。')),
          monitor.render('返回執行清單'),
        ],
      ])
    }
  },
})
