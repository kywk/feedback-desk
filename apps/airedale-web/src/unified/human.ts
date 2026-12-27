import { defineComponent, h, nextTick, onBeforeUnmount, ref, shallowRef, watch, type PropType } from 'vue'
import type { operations } from '@airedale/airedale-client/unified'
import { ApiError, id, type Schema } from './api.ts'
import { button, field } from './controls.ts'
import { dispatchSettled, permitted, prepare, type HumanAction } from './thread-data.ts'
import type { PageContext } from './views.ts'

type Suggestion = operations['assistTicket']['responses'][200]['content']['application/json']
type Choice = HumanAction | Suggestion['kind']
const labels = { pause: '暫停自動作業', guide: '指導 AI', return_ai: '交回 AI', analysis: '分析案件', draft: '草擬回覆' }
const impact = {
  pause: '封鎖舊結果並要求停止在途任務。指派負責人不會解除暫停。',
  guide: '方向只記入內部交接紀錄。系統會更新輸入版本並重新派工分析。',
  return_ai: '解除暫停並依最新輸入重新分析。系統會重驗停止與對帳紀錄、權限、政策及預算。',
}
const actions = ['pause', 'guide', 'return_ai'] as const

export const Human = defineComponent({
  props: {
    ctx: { type: Object as PropType<PageContext>, required: true },
    ticket: { type: Object as PropType<Schema['TicketDetail']>, required: true },
    workbench: { type: Object as PropType<Schema['Workbench']>, required: true },
    etag: { type: String, required: true },
    signal: { type: Object as PropType<AbortSignal>, required: true },
  },
  emits: ['reload', 'denied', 'editing'],
  setup(p, { emit }) {
    const ticket = p.ticket
    const { inputRevision } = ticket
    const local = new AbortController()
    const signal = AbortSignal.any([local.signal, p.signal, p.ctx.signal])
    const hidden = ref(signal.aborted)
    const choice = ref<Choice>()
    const suggestion = shallowRef<Suggestion>()
    const body = ref('')
    const editing = ref(false)
    const busy = ref(false)

    let trigger: HTMLElement | null = null
    function close() {
      if (choice.value) emit('editing', false)
      choice.value = suggestion.value = undefined
      body.value = ''
      editing.value = false
      if (!signal.aborted) nextTick(() => trigger?.focus())
    }
    signal.addEventListener('abort', () => { hidden.value = true; close() }, { once: true })
    onBeforeUnmount(() => local.abort())
    // A suggestion and its editor belong to exactly one authorized detail snapshot.
    watch(() => [p.ticket, p.etag, p.signal, p.workbench, p.ctx.workspace, p.ctx.principal, p.ctx.page, p.ctx.signal],
      () => local.abort(), { flush: 'sync', deep: true })

    function visible() {
      const { principal, workspace, page } = p.ctx
      return !hidden.value && page !== 'reports' && principal.kind === 'human' && workspace.state === 'active'
        && workspace.roles.includes('developer') && workspace.workspaceId === p.workbench.workspaceId
        && principal.workspaceId === workspace.workspaceId && principal.organizationId === workspace.organizationId
        && p.workbench.capabilities.includes('takeover') && ticket.sourceKind === 'builtin'
        && ['open', 'reopened'].includes(ticket.sourceState) && ticket.progress !== 'completed'
        && !!inputRevision && /^"[^"\s]+"$/.test(p.etag)
    }
    function can(kind: Choice) {
      if (!visible()) return false
      if (kind === 'analysis' || kind === 'draft')
        return ticket.control === 'manual_takeover' && ticket.allowedActions.includes('takeover')
      return permitted(ticket, true, { kind }) && (kind === 'pause' || p.workbench.capabilities.includes('analyze'))
    }
    const canSave = () => p.workbench.capabilities.includes('comment') && permitted(ticket, true, { kind: 'draft' })
    function finish(message?: string) {
      local.abort()
      if (message) emit('reload', message)
      else emit('denied')
    }
    async function run(kind: Choice) {
      if (busy.value || choice.value !== kind || !can(kind)) return
      busy.value = true
      try {
        if (ticket.inputRevision !== inputRevision) throw new ApiError(409)
        if ((kind === 'analysis' || kind === 'draft') && !suggestion.value) {
          const { data } = await p.ctx.request<Suggestion>('/tickets/' + id(ticket.ticketId) + '/assist',
            { method: 'POST', match: p.etag, key: crypto.randomUUID(), signal, body: { kind } })
          signal.throwIfAborted()
          if (!can(kind) || data.kind !== kind || data.method !== 'local_rules' ||
              data.inputRevision !== inputRevision || ticket.inputRevision !== inputRevision || typeof data.body !== 'string' || !data.body.trim())
            throw new ApiError(409)
          suggestion.value = data
          return
        }
        if (kind === 'analysis' || (kind === 'draft' && (!editing.value || !canSave()))) return
        if ((kind === 'guide' || kind === 'draft') && !body.value.trim()) return
        const send = prepare(p.ctx.request, ticket, true, p.etag, { kind }, {
          body: body.value.trim(), checked: false, attachmentIds: [], assigneeId: '',
        }, signal)
        const state = await send()
        signal.throwIfAborted()
        finish(kind === 'draft' ? '已儲存團隊草稿，尚未公開。' : state === 'stopping' ? '已受理，AI 停止中。'
          : state === 'reconciling' ? '已受理，等待對帳。' : '已受理' + labels[kind] + '。')
      } catch (e) {
        if (signal.aborted) return
        const status = e instanceof ApiError ? e.status : 0
        if ([401, 403, 404].includes(status)) finish()
        else finish([409, 412, 428].includes(status) ? '案件或授權條件已更新，請重新核對。' : '結果未確認，請核對最新紀錄。')
      } finally { busy.value = false }
    }
    function open(kind: Choice) {
      if (choice.value || !can(kind)) return
      trigger = globalThis.document?.activeElement as HTMLElement | null
      choice.value = kind
      emit('editing', true)
      if (kind === 'analysis' || kind === 'draft') void run(kind)
    }
    function editor(kind: Choice) {
      const assist = kind === 'analysis' || kind === 'draft'
      const text = editing.value || kind === 'guide'
      return h('dialog', {
        class: 'thread-editor', 'aria-label': labels[kind],
        onVnodeMounted: node => (node.el as HTMLDialogElement).showModal(),
        onCancel(e: Event) { e.preventDefault(); if (!busy.value) close() },
      }, [h('div', { class: 'stack' }, [
        h('h2', labels[kind]), h('strong', ticket.displayKey + ' · ' + ticket.summary),
        h('small', '第 ' + ticket.round + ' 輪 · 輸入版本 ' + ticket.inputRevision),
        assist ? [
          h('strong', '內部助手 · 本機規則，僅團隊可見'),
          h('p', { role: 'status' }, suggestion.value?.body ?? '正在整理建議…'),
          kind === 'draft' && suggestion.value && canSave() && !editing.value &&
            button('採用並編修', () => { body.value = suggestion.value!.body; editing.value = true }),
          editing.value && h('small', '儲存為人工草稿，仍須另行確認發布。'),
        ] : [
          h('p', impact[kind]),
          kind === 'return_ai' && h('small', ticket.tasks.length
            ? '已核對畫面上的 ' + ticket.tasks.length + ' 筆任務收據，送出時由伺服器再次確認。'
            : '目前沒有待核對的可見任務。'),
        ],
        text && h('fieldset', { disabled: busy.value }, [
          field(kind === 'guide' ? '內部指導方向' : '團隊草稿', body.value, v => body.value = v, true),
        ]),
        h('div', { class: 'row' }, [
          button('關閉', close, false, busy.value),
          (!assist || editing.value) && button(editing.value ? '儲存團隊草稿' : '確認' + labels[kind],
            () => run(kind), true, busy.value || (text && !body.value.trim())),
        ]),
      ])])
    }
    return () => {
      if (!visible()) return null
      const controls = actions.filter(can)
      const manual = can('analysis')
      const paused = ticket.control === 'paused' || ticket.control === 'manual_takeover'
      if (!controls.length && !paused && ticket.control !== 'awaiting_human') return null
      return h('section', { class: 'stack thread-section' }, [
        h('h3', '自動作業與人工決策'),
        ticket.control !== 'active' && h('small', '指派只變更負責人，不會解除暫停。'),
        paused && !can('return_ai') && h('p', dispatchSettled(ticket)
          ? '尚未開放交回 AI，請核對授權、政策與分析能力。' : '任務尚未結束或待核對停止與釋放收據，暫時無法交回 AI。'),
        ticket.control === 'awaiting_human' && !can('guide') && h('p', '請先人工接手，確認停止與對帳後才能交回 AI。'),
        controls.length > 0 && h('div', { class: 'row' }, controls.map(k => button(labels[k], () => open(k)))),
        manual && [h('strong', '內部助手 · 本機規則'), h('small', '不外送、不公開，維持人工接手。'),
          h('div', { class: 'row' }, [button(labels.analysis, () => open('analysis')), button(labels.draft, () => open('draft'))])],
        choice.value && editor(choice.value),
      ])
    }
  },
})
