import { node } from '../locales/node-health.ts'
import { healthClock, healthSummary } from './node-health.ts'
import { note, numbers } from '../locale.ts'
import { runText as t } from '../locales/sdlc-ops.ts'
import { defineComponent, h, nextTick, onBeforeUnmount, ref, shallowRef, type PropType } from 'vue'
import { ApiError, type Schema } from './api.ts'
import { button, field, select } from './controls.ts'
import { decisionPanel } from './decision-panel.ts'
import { health, originOf, pending, states, validate, verify, type Run } from './run-data.ts'
import { useRunDialog } from './run-dialog.ts'
import { summary } from './run-view.ts'
import type { PageContext } from './views.ts'
import { failure, readBoard } from './work-data.ts'

const number = numbers()

export const RunCenter = defineComponent({
  props: { ctx: { type: Object as PropType<PageContext>, required: true } },
  setup({ ctx }) {
    const scope = new AbortController(), signal = AbortSignal.any([ctx.signal, scope.signal])
    const data = shallowRef<Schema['RunList']>(), loading = ref(false), error = note()
    const filter = ref(''), query = ref(''), selected = ref(''), heading = ref<HTMLElement>()
    const target = ctx.nodeTarget
    const service = shallowRef<Schema['NodeHealth']>()
    const now = healthClock(() => service.value ? [service.value] : [], () => refresh('', true))
    let scroll = 0, generation = 0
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
      generation++
      monitor.clear()
      panel.clear()
      service.value = undefined
      data.value = undefined
      selected.value = query.value = filter.value = ''
    }
    signal.addEventListener('abort', clear, { once: true })
    onBeforeUnmount(() => scope.abort())
    function fail(e: unknown) {
      clear()
      error.value = () => failure(e)
      nextTick(() => heading.value?.focus?.())
    }
    function matches(r: Run) {
      const { current, ticket } = r.context
      return (!filter.value || (filter.value === 'check' ? pending(r) : filter.value === r.state)) &&
        [current.workItemId, current.visit.nodeId, ticket.ticketId, r.reservation.runId, r.reservation.instanceId]
          .some(s => s.toLowerCase().includes(query.value.trim().toLowerCase()))
    }
    async function readService() {
      if (!target || target.workspaceId !== ctx.workspace.workspaceId ||
        !ctx.workspace.roles.includes('developer')) throw new ApiError(403)
      const board = await readBoard(ctx, 'all', '', signal)
      const row = board.columns.find(c => c.nodeId === target.nodeId &&
        c.versionIds.includes(target.workflowVersionId))?.health?.find(h => h.workflowVersionId === target.workflowVersionId)
      if (!row) throw new ApiError(403)
      return row
    }
    async function refresh(returnTo = '', background = false) {
      if (loading.value || signal.aborted) return
      const cycle = generation
      const original = data.value?.runs.find(r => r.reservation.runId === returnTo)
      loading.value = true
      if (!returnTo && !background) selected.value = ''
      error.value = ''
      try {
        verify(ctx, signal)
        const projection = target && await readService()
        if (cycle !== generation) return
        verify(ctx, signal)
        const { data: list } = await ctx.request<Schema['RunList']>('/runs', { signal })
        if (cycle !== generation) return
        verify(ctx, signal)
        let result = list
        if (target) {
          const matchesNode = (c: Schema['DispatchContext']) => c.ticket.workflowVersionId === target.workflowVersionId &&
            c.current.visit.nodeId === target.nodeId
          result = { instances: [], runs: list.runs.filter(r => matchesNode(r.context)),
            queued: list.queued.filter(matchesNode) }
        }
        const ids = new Set<string>()
        for (const r of result.runs) {
          validate(r)
          if (ids.has(r.reservation.runId)) throw new ApiError(403)
          ids.add(r.reservation.runId)
        }
        if (original) {
          const row = result.runs.find(r => r.reservation.runId === returnTo)
          if (!row) throw new ApiError(403)
          validate(row, originOf(original))
        }
        service.value = projection
        data.value = result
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
        h('small', t.duration(r.usage.elapsedSeconds, r.usage.humanWaitSeconds) +
          (r.decision ? ' · ' + t.hasDecision : '')),
      ])
    }
    void refresh()
    return () => {
      const list = data.value
      const visible = list?.runs.filter(r => matches(r) || r.reservation.runId === selected.value) ?? []
      return h('section', { class: 'stack run-center' }, [
        h('h2', { ref: heading, tabindex: -1 }, t.center),
        h('div', { class: 'ds-toolbar' }, [
          select(t.state, filter.value, [{ value: '', label: t.all }, { value: 'check', label: t.check },
            ...Object.entries(states).map(([value, label]) => ({ value, label }))], v => { filter.value = v; selected.value = '' }),
          h('div', { class: 'ds-toolbar-end' }, [
            field(t.search, query.value, v => { query.value = v; selected.value = '' }),
            button(t.refresh, () => refresh(), false, loading.value),
          ]),
        ]),
        error.value && h('p', { role: 'alert' }, error.value),
        loading.value && h('p', { role: 'status' }, t.refreshing),
        target && service.value && [h('h3', target.nodeId), healthSummary(service.value, now.value)],
        list && [
          !target && h('details', [h('summary', t.health + ' · ' + number(list.instances.length)),
            ...list.instances.map(i => h('p', i.instanceId + ' · ' + health[i.health] + ' · ' + t.reserved + ' ' + number(i.reserved) + ' / ' + number(i.capacity)))]),
          h('details', { open: !!target }, [h('summary', t.queue + ' · ' + number(list.queued.length)),
            ...list.queued.map(q => h('p', [q.current.visit.nodeId, q.current.workItemId, q.current.visit.visitId].join(' · ')))]),
          h('small', t.syntheticRuns),
          visible.some(r => !matches(r)) && h('p', t.retained),
          !loading.value && (visible.length ? h('ul', { class: 'monitor-list run-list' }, visible.map(row)) :
            h('p', { class: 'ds-empty' }, target && !list.runs.length && !list.queued.length ? node.unmatched : t.noRuns)),
          monitor.render(t.back),
        ],
      ])
    }
  },
})
