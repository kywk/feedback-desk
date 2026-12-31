import { defineComponent, h, onBeforeUnmount, ref, shallowRef, type PropType } from 'vue'
import { report as t, notices } from '../locales/operations.ts'
import { common } from '../locales/common.ts'
import { ApiError, id, uuid, type Schema } from './api.ts'
import { badge, button, mark, time } from './controls.ts'
import { facts } from './layout.ts'
import { ticketPage } from './operations.ts'
import { validate, verify } from './run-data.ts'
import { readCard } from './work-data.ts'
import { runView } from './run-view.ts'
import type { AdminContext } from './views.ts'

type Anomaly = Schema['SdlcAnomaly']

export const Anomalies = defineComponent({
  props: {
    ctx: { type: Object as PropType<AdminContext>, required: true },
    report: { type: Object as PropType<Schema['SdlcReport']>, required: true },
  },
  emits: ['denied'],
  setup({ ctx, report }, { emit }) {
    const controller = new AbortController()
    const signal = AbortSignal.any([controller.signal, ctx.signal])
    const selected = ref(-1), detail = shallowRef<Schema['RunDetail']>()
    const canRun = ctx.workspace.roles.some(role => role === 'developer' || role === 'reviewer')
    onBeforeUnmount(() => controller.abort())
    async function openItem(a: Anomaly) {
      if (!a.workItemId || !ctx.allowed.has('board') || !ctx.allowed.has('tickets')) return
      try {
        const { item } = await readCard(ctx, a.workItemId, signal)
        signal.throwIfAborted()
        if (item.ticket.ticketId !== a.ticketId) throw new ApiError(403)
        ctx.go('board', undefined, a.workItemId)
      } catch (e) { if (!signal.aborted) emit('denied', e) }
    }
    async function show(a: Anomaly, index: number) {
      if (!a.runId || !canRun || signal.aborted) return
      selected.value = index
      try {
        verify(ctx, signal)
        const { data } = await ctx.request<Schema['RunDetail']>('/runs/' + id(a.runId), { signal })
        verify(ctx, signal)
        validate(data.run)
        const { context, reservation } = data.run
        if (reservation.runId !== a.runId || context.ticket.ticketId !== a.ticketId ||
          a.workItemId && context.current.workItemId !== a.workItemId) throw new ApiError(403)
        detail.value = data
      } catch (e) { if (!signal.aborted) emit('denied', e) }
    }
    function row(a: Anomaly, index: number) {
      const page = ticketPage(ctx, a.ticketId)
      return h('article', { class: 'stack' }, [
        h('div', { class: 'row' }, [badge(mark('alert', t.reasons[a.reason], 'warning'))]),
        facts([[t.since, time(a.since)], [notices.ticket, a.ticketId], [t.item, a.workItemId || common.none], [t.run, a.runId || common.none]]),
        h('div', { class: 'row' }, [
          page && button(notices.open, () => ctx.go(page, undefined, a.ticketId)),
          page && ctx.allowed.has('board') && a.workItemId && uuid.test(a.workItemId) &&
            button(t.openItem, () => openItem(a)),
          page && a.runId && canRun && (selected.value === index
            ? button(t.close, () => { selected.value = -1; detail.value = undefined }, false, !detail.value)
            : button(t.openRun, () => show(a, index), false, selected.value !== -1)),
        ]),
        selected.value === index && (detail.value ? runView(detail.value) : h('p', { role: 'status' }, common.reading)),
      ])
    }
    return () => h('section', { class: 'ds-panel stack', 'aria-label': t.current }, [
      h('h2', t.current), h('p', t.asOf(time(report.asOf))),
      report.current.length ? report.current.map(row) : h('p', { class: 'ds-empty' }, t.clear),
    ])
  },
})
