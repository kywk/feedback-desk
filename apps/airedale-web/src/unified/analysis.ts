import { defineComponent, h, onBeforeUnmount, onMounted, shallowRef, watch, type PropType } from 'vue'
import { ApiError, id, type Schema, type WorkspaceRequest } from './api.ts'
import { button, field, select } from './controls.ts'
import { permits, retryOperation, type Action } from './analysis-data.ts'
import { evidence } from './analysis-evidence.ts'

const labels = { analyze: '啟動分析', retry: '重試分析', reconcile: '核對執行收據', cancel: '要求停止 AI' }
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
    const error = shallowRef('')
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
        ? '版本已變更或執行證據不足，請重新讀取工單並核對狀態。'
        : '無法確認分析狀態，請重新讀取工單後再操作。'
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
        emit('reload', action === 'cancel' ? '已要求停止 AI，請核對停止與回收收據。'
          : action === 'classify' ? '已儲存人工分級。' : '已受理操作，請確認最新任務狀態。')
      } catch (e) { fail(e) }
      finally { busy.value = false }
    }

    function editor() {
      return h('div', { class: 'stack', inert: busy.value }, [
        h('strong', '人工覆寫分級'),
        h('p', '儲存後會停止目前任務，保留原始報案與 AI 建議。'),
        h('label', ['嚴重程度', select('嚴重程度', severity.value, [{ value: '', label: '請選擇' }, ...severities], v => severity.value = v)]),
        h('label', ['優先度', select('優先度', priority.value, [{ value: '', label: '請選擇' }, ...priorities], v => priority.value = v)]),
        field('覆寫理由（必填）', reason.value, v => reason.value = v, true),
        h('div', { class: 'row' }, [
          button('儲存人工分級', () => send('classify'), true, busy.value || !severity.value || !priority.value || !reason.value.trim()),
          button('放棄修改', () => edit(false), false, busy.value),
        ]),
      ])
    }

    return () => {
      if (hidden.value) return null
      if (ticket.sourceKind !== 'builtin') {
        const current = analysis.value
        const c = p.developer ? current?.suggestedClassification : ticket.classification
        return h('section', { class: 'stack' }, [
          h('h2', 'AI 初判建議'),
          error.value ? h('p', { role: 'alert' }, error.value)
            : p.developer && !current ? h('p', { role: 'status' }, '讀取初判中…')
              : c ? [
                h('strong', '建議分級 · ' + c.severity + ' · ' + c.priority),
                h('p', c.rationale), h('p', '影響 · ' + c.impact),
                current?.pm && h('p', 'AI 摘要 · ' + current.pm.summary),
                current?.pm?.risk && h('p', '初判風險 · ' + current.pm.risk),
                current?.pm?.evidenceRefs?.map(ref => h('p', '初判引用 · ' + ref)),
                current?.gaps.map(gap => h('p', '缺證 · ' + gap)),
              ] : h('p', '尚無當期初判，請至來源系統人工處理。'),
        ])
      }
      if (!p.developer && !ticket.classification && !ticket.appliedClassification) return null
      return h('section', { class: 'stack', 'aria-label': 'AI 分析' }, [
        h('h2', 'AI 分析'),
        error.value ? h('p', { role: 'alert' }, error.value)
          : p.developer && !analysis.value ? h('p', { role: 'status' }, '讀取分析中…') : evidence(ticket, analysis.value),
        busy.value && h('p', { role: 'status' }, '正在核對與送出…'),
        analysis.value && (editing.value ? editor() : h('div', { class: 'row' }, [
          allowed('classify') && button('人工覆寫分級', () => edit(true), false, busy.value),
          ...(Object.keys(labels) as Array<keyof typeof labels>).filter(allowed)
            .map(action => button(labels[action], () => send(action), false, busy.value)),
        ])),
      ])
    }
  },
})
