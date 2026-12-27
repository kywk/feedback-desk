import { defineComponent, h, onBeforeUnmount, ref, watch, type PropType } from 'vue'
import { ApiError, id, uuid, type Schema } from './api.ts'
import { button, field } from './controls.ts'
import type { PageContext } from './views.ts'

type Ticket = Schema['TicketDetail']
type Action = Schema['PendingReview']['actions'][number]
const actions = ['request_changes', 'reject', 'approve'] as const
const labels = { request_changes: '要求修改', reject: '拒絕', approve: '核准' }
const riskText = {
  R0: '僅限唯讀', R1: '低風險', R2: '需獨立審查', R3: '高風險，需人工核准及獨立審查',
  R4: '僅限分析及建議，禁止核准',
}

function available(ticket: Ticket, action: Action) {
  const r = ticket.review
  return r && ticket.control === 'active' && ['open', 'reopened'].includes(ticket.sourceState) &&
    r.inputRevision === ticket.inputRevision && r.actions.includes(action) && ticket.allowedActions.includes(action) &&
    (action !== 'approve' || ['R1', 'R2', 'R3'].includes(r.risk))
}

// Bind the decision to what was displayed, even if a preview reuses an ETag.
function snapshot(t: Ticket) {
  const r = t.review
  return JSON.stringify([t.sourceRevision, t.inputRevision, t.controlVersion, t.round, r?.planId,
    r?.planRevision, r?.policyRevision, r?.bases.map(b => [b.repositoryId, b.revision]),
    r?.risk, r?.summary, r?.evidence, r?.impact])
}

export const Review = defineComponent({
  props: {
    ctx: { type: Object as PropType<PageContext>, required: true },
    ticket: { type: Object as PropType<Ticket>, required: true },
    etag: { type: String, required: true },
    signal: { type: Object as PropType<AbortSignal>, required: true },
    workbench: { type: Object as PropType<Schema['Workbench']>, required: true },
  },
  emits: ['reload', 'denied', 'editing'],
  setup(p, { emit }) {
    const { ticket, etag, ctx } = p
    const r = ticket.review
    if (!r || !etag || !uuid.test(r.planId) || !r.summary.trim() || !r.impact.trim() ||
        !r.evidence.length || !r.evidence.every(e => e.trim()) || !r.bases.length ||
        !r.bases.every(b => uuid.test(b.repositoryId) && b.revision.trim()) ||
        !r.planRevision.trim() || !r.policyRevision.trim()) return () => null

    const { planId, planRevision, inputRevision, policyRevision, bases } = r
    const original = snapshot(ticket)
    const controller = new AbortController()
    const signal = AbortSignal.any([p.signal, ctx.signal, controller.signal])
    const hidden = ref(signal.aborted)
    const expanded = ref(false)
    const busy = ref(false)
    const reason = ref('')
    function authorized() {
      return ctx.principal.kind === 'human' && ctx.workspace.roles.includes('reviewer') &&
        ctx.workspace.state === 'active' && ctx.workspace.workspaceId === p.workbench.workspaceId
    }
    function toggle() {
      if (busy.value || signal.aborted) return
      expanded.value = !expanded.value
      reason.value = ''
      emit('editing', expanded.value)
    }
    signal.addEventListener('abort', () => {
      hidden.value = true
      reason.value = ''
      if (expanded.value) emit('editing', false)
    }, { once: true })
    onBeforeUnmount(() => controller.abort())
    watch(() => [p.ticket, p.etag, p.signal, p.ctx, authorized()], () => controller.abort())

    async function decide(action: Action) {
      const note = reason.value.trim()
      if (signal.aborted || busy.value || !expanded.value || !note || !authorized() || !available(ticket, action)) return
      busy.value = true
      try {
        const path = '/tickets/' + id(ticket.ticketId)
        const fresh = await ctx.request<Ticket>(path, { signal })
        signal.throwIfAborted()
        if (!authorized() || fresh.data.ticketId !== ticket.ticketId) throw new ApiError(403)
        if (fresh.etag !== etag || snapshot(fresh.data) !== original || snapshot(ticket) !== original ||
            !available(fresh.data, action) || !available(ticket, action)) throw new ApiError(412)
        const body: Schema['Control'] = { action, planId, planRevision, inputRevision, policyRevision, bases, reason: note }
        const { data } = await ctx.request<Schema['ActionReceipt']>(path + '/actions',
          { method: 'POST', match: etag, expected: 202, key: crypto.randomUUID(), signal, body })
        signal.throwIfAborted()
        if (data.ticketId !== ticket.ticketId || data.resourceId !== planId) throw new ApiError(403)
        controller.abort()
        emit('reload', '已記錄「' + labels[action] + '」。此決策不會啟動修復。')
      } catch (error) {
        if (signal.aborted) return
        controller.abort()
        const status = error instanceof ApiError ? error.status : 0
        if ([401, 403, 404].includes(status)) emit('denied')
        else emit('reload', [409, 412, 428].includes(status)
          ? '方案或權限已變更，請重新檢視。' : '無法確認審查結果，請核對最新狀態。')
      }
    }

    return () => {
      if (hidden.value || !authorized()) return null
      const allowed = actions.filter(action => available(ticket, action))
      if (!allowed.length) return null
      return h('section', { class: 'stack narrow' }, [
        h('h2', '待審查方案'),
        h('p', [h('strong', r.risk + ' · ' + riskText[r.risk]), '　', r.summary]),
        h('button', { type: 'button', 'aria-expanded': expanded.value, disabled: busy.value, onClick: toggle },
          expanded.value ? '收合並清除審查理由' : '展開風險依據與決策影響'),
        expanded.value && h('fieldset', { class: 'stack', disabled: busy.value }, [
          h('legend', '審查依據'),
          h('ul', r.evidence.map(e => h('li', e))),
          h('p', [h('strong', '決策影響　'), r.impact]),
          h('p', '方案 ' + r.planRevision + ' · 輸入 ' + r.inputRevision + ' · 政策 ' + r.policyRevision),
          ...r.bases.map(b => h('p', '儲存庫 ' + b.repositoryId + ' · 基準 ' + b.revision)),
          h('p', '僅記錄內部決策，不會啟動修復。'),
          field('審查理由（必填）', reason.value, value => { reason.value = value }, true),
          h('div', { class: 'row' }, allowed.map(a =>
            button(labels[a], () => decide(a), false, busy.value || !reason.value.trim()))),
          busy.value && h('p', { role: 'status' }, '正在核對權限與方案版本…'),
        ]),
      ])
    }
  },
})
