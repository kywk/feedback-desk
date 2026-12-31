import { defineComponent, h, onBeforeUnmount, onMounted, shallowRef, watch, type PropType } from 'vue'
import { ApiError, id, type Schema, type WorkspaceRequest } from './api.ts'
import { button, field, select } from './controls.ts'
import { permits, retryOperation, type Action } from './analysis-data.ts'
import { evidence } from './analysis-evidence.ts'
import { copy, labels } from '../locales/analysis.ts'
import { common } from '../locales/common.ts'
import { note } from '../locale.ts'

const severities = ['S1', 'S2', 'S3', 'S4'] as const
const priorities = ['P0', 'P1', 'P2', 'P3'] as const

export const Analysis = defineComponent({
  props: {
    request: { type: Function as PropType<WorkspaceRequest>, required: true },
    ticket: { type: Object as PropType<Schema['TicketDetail']>, required: true },
    etag: { type: String, required: true },
    signal: { type: Object as PropType<AbortSignal>, required: true },
    developer: Boolean,
  },
  emits: ['denied', 'reload', 'editing', 'loaded'],
  setup(p, { emit }) {
    // Detail keys each instance by the original ticket ETag.
    const ticket = p.ticket
    const match = p.etag
    const controller = new AbortController()
    const signal = AbortSignal.any([p.signal, controller.signal])
    const analysis = shallowRef<Schema['AnalysisAnalysis']>()
    const busy = shallowRef(false)
    const error = note()
    const hidden = shallowRef(signal.aborted)
    const editing = shallowRef(false)
    const severity = shallowRef('')
    const priority = shallowRef('')
    const reason = shallowRef('')

    function edit(open: boolean) {
      const preset = analysis.value?.appliedClassification ?? analysis.value?.suggestedClassification
      severity.value = open ? preset?.severity ?? '' : ''
      priority.value = open ? preset?.priority ?? '' : ''
      reason.value = ''
      editing.value = open
      emit('editing', open)
    }
    function clear() {
      hidden.value = true
      analysis.value = undefined
      if (editing.value) edit(false)
    }
    signal.addEventListener('abort', clear, { once: true })
    onBeforeUnmount(() => controller.abort())
    watch(() => [p.ticket, p.etag, p.developer, p.signal], () => controller.abort())

    function fail(e: unknown) {
      if (signal.aborted) return
      const status = e instanceof ApiError ? e.status : 0
      if ([401, 403, 404].includes(status)) {
        controller.abort()
        emit('denied')
        return
      }
      analysis.value = undefined
      emit('loaded', undefined)
      if (editing.value) edit(false)
      error.value = [409, 412, 428].includes(status)
        ? () => copy.changed
        : () => copy.uncertain
    }

    onMounted(async () => {
      if (!p.developer || signal.aborted) return
      try {
        if (!/^"[^"\s]+"$/.test(match)) throw new ApiError(428)
        const { data } = await p.request<Schema['AnalysisAnalysis']>('/tickets/' + id(ticket.ticketId) + '/analysis', { signal })
        signal.throwIfAborted()
        if (data.ticketId !== ticket.ticketId) throw new ApiError(403)
        if (!data.inputRevision || data.inputRevision !== ticket.inputRevision ||
            !data.sourceRevision || data.sourceRevision !== ticket.sourceRevision) throw new ApiError(412)
        analysis.value = data
        emit('loaded', data)
      } catch (e) { fail(e) }
    })

    function allowed(action: Action) {
      return !signal.aborted && p.developer && p.etag === match && p.ticket === ticket &&
        !!analysis.value && permits(ticket, action)
    }

    async function send(action: Action) {
      if (busy.value || !allowed(action) || editing.value !== (action === 'classify')) return
      busy.value = true
      try {
        let body: Schema['Control']
        if (action === 'classify') {
          const s = severities.find(v => v === severity.value)
          const pr = priorities.find(v => v === priority.value)
          if (!s || !pr || !reason.value.trim()) return
          body = { action, severity: s, priority: pr, reason: reason.value.trim() }
        } else if (action === 'retry') {
          body = { action, operationId: await retryOperation(p.request, ticket, signal) }
        } else body = { action }
        if (!allowed(action)) return
        const { data } = await p.request<Schema['ActionReceipt']>('/tickets/' + id(ticket.ticketId) + '/actions',
          { method: 'POST', match, expected: 202, signal, key: crypto.randomUUID(), body })
        signal.throwIfAborted()
        if (data.ticketId !== ticket.ticketId) throw new ApiError(403)
        controller.abort()
        emit('reload', action === 'cancel' ? () => copy.stopRequested
          : action === 'classify' ? () => copy.classified : () => copy.accepted)
      } catch (e) { fail(e) }
      finally { busy.value = false }
    }

    function editor() {
      return h('div', { class: 'stack', inert: busy.value }, [
        h('strong', copy.override),
        h('p', copy.overrideHint),
        h('label', [copy.severity, select(copy.severity, severity.value, [{ value: '', label: copy.choose }, ...severities], v => severity.value = v)]),
        h('label', [common.priority, select(common.priority, priority.value, [{ value: '', label: copy.choose }, ...priorities], v => priority.value = v)]),
        field(copy.reason, reason.value, v => reason.value = v, true),
        h('div', { class: 'row' }, [
          button(copy.save, () => send('classify'), true, busy.value || !severity.value || !priority.value || !reason.value.trim()),
          button(copy.discard, () => edit(false), false, busy.value),
        ]),
      ])
    }

    return () => {
      if (hidden.value) return null
      if (ticket.sourceKind !== 'builtin') {
        const current = analysis.value
        const c = p.developer ? current?.suggestedClassification : ticket.classification
        return h('section', { class: 'stack' }, [
          h('h2', copy.triage),
          error.value ? h('p', { role: 'alert' }, error.value)
            : p.developer && !current ? h('p', { role: 'status' }, copy.loadingTriage)
              : c ? [
                h('strong', copy.suggested + ' · ' + c.severity + ' · ' + c.priority),
                h('p', c.rationale), h('p', copy.impact(c.impact)),
                current?.pm && h('p', copy.summary(current.pm.summary)),
                current?.pm?.risk && h('p', copy.risk(current.pm.risk)),
                current?.pm?.evidenceRefs?.map(ref => h('p', copy.reference(ref))),
                current?.gaps.map(gap => h('p', copy.gap(gap))),
              ] : h('p', copy.noTriage),
        ])
      }
      if (!p.developer && !ticket.classification && !ticket.appliedClassification) return null
      return h('section', { class: 'stack', 'aria-label': copy.title }, [
        h('h2', copy.title),
        error.value ? h('p', { role: 'alert' }, error.value)
          : p.developer && !analysis.value ? h('p', { role: 'status' }, copy.loading) : evidence(ticket, analysis.value),
        busy.value && h('p', { role: 'status' }, copy.sending),
        analysis.value && (editing.value ? editor() : h('div', { class: 'row' }, [
          allowed('classify') && button(copy.override, () => edit(true), false, busy.value),
          ...(Object.keys(labels) as Array<keyof typeof labels>).filter(allowed)
            .map(action => button(labels[action], () => send(action), false, busy.value)),
        ])),
      ])
    }
  },
})
