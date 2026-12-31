import { h, nextTick, ref, shallowRef } from 'vue'
import { ApiError, id, type Schema } from './api.ts'
import { button } from './controls.ts'
import { column, readTicket, type Row } from './desk-data.ts'
import { columns } from './ticket-view.ts'
import type { PageContext } from './views.ts'

const labels = {
  takeover: '由我接手整單並停止 AI 處理',
  request_confirmation: '公開回覆並請報案人驗收',
  reconcile: '只重讀來源狀態。結案和重開須在來源系統操作。',
  close: '結案並停止後續處理',
  reopen: '重開新一輪，不自動恢復 AI',
}
type Action = keyof typeof labels
type Move = { action: Action; to: number }
type Proposal = Move & { row: Row }

function canTakeover(ctx: PageContext, row: Row) {
  return ctx.page !== 'reports' && ctx.workspace.roles.includes('developer')
    && (row.sourceKind === 'jira' || row.sourceKind === 'gitlab')
    && ['open', 'reopened'].includes(row.sourceState) && row.progress !== 'completed'
    && row.control === 'active' && row.allowedActions.includes('takeover')
    && !!row.sourceRevision && row.source?.sourceRevision === row.sourceRevision
}

export function canReconcile(ctx: PageContext, row: Row) {
  return ctx.page !== 'reports' && ctx.workspace.roles.includes('developer')
    && (row.sourceKind === 'jira' || row.sourceKind === 'gitlab') && row.sourceState !== 'deleted'
    && row.allowedActions.includes('reconcile')
}

function moves(ctx: PageContext, row: Row): Move[] {
  if (ctx.page === 'reports' || !ctx.workspace.roles.includes('developer') || row.sourceKind !== 'builtin'
    || row.sourceState === 'deleted' || row.control === 'blocked') return []
  // Reopening preserves control. Only active tickets return to received.
  const options: Move[] = row.sourceState === 'closed'
    ? [{ action: 'reopen', to: row.control === 'active' ? 0 : 1 }]
    : [{ action: 'takeover', to: 1 }, { action: 'request_confirmation', to: 2 }, { action: 'close', to: 3 }]
  return options.filter(m => !(m.action === 'request_confirmation' && row.delivery) && m.to !== column(row) && row.allowedActions.includes(m.action))
}

const revisionFields = ['sourceKind', 'version', 'sourceRevision', 'inputRevision', 'controlVersion', 'round',
  'progress', 'control', 'sourceState', 'updatedAt'] as const

export function useBoard(ctx: PageContext, refresh: (ticketId: string) => Promise<void>, denied: () => void, signal = ctx.signal) {
  const dialog = ref<HTMLDialogElement>()
  const pending = shallowRef<Proposal>()
  const sending = ref(false)
  const answer = ref('')
  const notice = ref('')
  const dragged = shallowRef<Row>()
  let trigger: HTMLElement | undefined

  async function propose(row: Row, move: Move, element: HTMLElement) {
    if (signal.aborted || pending.value || sending.value) return
    trigger = element
    notice.value = answer.value = ''
    pending.value = { row, ...move }
    await nextTick()
    dialog.value?.showModal()
  }

  function externalTakeover(row: Row) {
    if (!canTakeover(ctx, row)) return
    return h('button', {
      type: 'button', disabled: sending.value,
      onClick: (e: MouseEvent) => propose(row, { action: 'takeover', to: column(row) }, e.currentTarget as HTMLElement),
    }, '人工接手並停止本機 AI')
  }

  function cancel() {
    if (sending.value) return
    dialog.value?.close()
    pending.value = undefined
    answer.value = ''
    trigger?.focus()
  }

  async function confirm() {
    const proposal = pending.value
    if (signal.aborted || !proposal || sending.value) return
    const { row, action, to } = proposal
    const body = answer.value.trim()
    if (action === 'request_confirmation' && !body) return
    sending.value = true
    try {
      const { ticket, etag } = await readTicket(ctx, row.ticketId, signal)
      if (!/^"[\x21\x23-\x7e]+"$/.test(etag)) throw new ApiError(428)
      const local = action === 'takeover' && row.sourceKind !== 'builtin'
      const allowed = local ? canTakeover(ctx, ticket) && ticket.source?.connectionId === row.source?.connectionId
        && ticket.source?.externalId === row.source?.externalId
        : action === 'reconcile' ? canReconcile(ctx, ticket)
        : moves(ctx, ticket).some(m => m.action === action && m.to === to)
      if (!allowed || revisionFields.some(key => ticket[key] !== row[key])) throw new ApiError(412)
      const control: Schema['Control'] = action === 'request_confirmation' ? { action, body } : { action }
      const { data } = await ctx.request<Schema['ActionReceipt']>('/tickets/' + id(row.ticketId) + '/actions',
        { method: 'POST', match: etag, body: control, expected: 202, signal })
      signal.throwIfAborted()
      if (data.ticketId !== row.ticketId) throw new ApiError(403)
      if (local && !['accepted', 'stopping'].includes(data.state)) throw new ApiError(409)
      if (action === 'reconcile' && data.state !== 'accepted') throw new ApiError(409)
      notice.value = row.displayKey + ' 已受理' + (data.state === 'stopping' ? '，AI 停止中。' : '。')
    } catch (e) {
      if (signal.aborted) return
      if (e instanceof ApiError && [401, 403, 404].includes(e.status)) {
        denied()
        return
      }
      notice.value = e instanceof ApiError && e.status === 412 ? '案件或權限已變更，請重新確認。'
        : e instanceof ApiError && e.status === 428 ? '未取得有效版本，未送出操作。'
          : '無法確認操作結果，請核對最新狀態。'
    } finally {
      sending.value = false
      dialog.value?.close()
      pending.value = undefined
      answer.value = ''
    }
    if (!signal.aborted) await refresh(row.ticketId)
  }

  function card(row: Row, busy: boolean) {
    if (canReconcile(ctx, row)) return { control: h('button', {
      type: 'button', class: 'card-control', disabled: busy || sending.value,
      onClick: (e: MouseEvent) => propose(row, { action: 'reconcile', to: column(row) }, e.currentTarget as HTMLElement),
    }, '來源對帳') }
    const choices = moves(ctx, row)
    if (!choices.length) return { control: row.sourceKind !== 'builtin' && h('small', '外部來源 · 唯讀') }
    return {
      drag: {
        draggable: !busy,
        'data-dragging': dragged.value === row || undefined,
        onDragstart(e: DragEvent) {
          if (busy || !e.dataTransfer || e.target !== e.currentTarget) return
          e.dataTransfer.setData('application/x-airedale-ticket', 'move')
          e.dataTransfer.effectAllowed = 'move'
          dragged.value = row
          trigger = (e.currentTarget as HTMLElement).querySelector('select')!
        },
        onDragend() { dragged.value = undefined },
      },
      control: h('select', { class: 'card-control', disabled: busy, 'aria-label': '移動 ' + row.displayKey, onChange(e: Event) {
        const el = e.currentTarget as HTMLSelectElement
        const move = choices.find(m => m.action === el.value)
        el.value = ''
        if (move) propose(row, move, el)
      } }, [h('option', { value: '' }, '移動至…'),
        ...choices.map(m => h('option', { value: m.action }, columns[m.to]))]),
    }
  }

  function target(to: number, busy: boolean) {
    const row = dragged.value
    if (!row || busy) return
    const move = moves(ctx, row).find(m => m.to === to)
    if (!move) return
    return {
      'data-drop': '',
      onDragover: (e: DragEvent) => e.preventDefault(),
      onDrop(e: DragEvent) {
        e.preventDefault()
        dragged.value = undefined
        if (e.dataTransfer?.getData('application/x-airedale-ticket') === 'move' && trigger)
          propose(row, move, trigger)
      },
    }
  }

  function drawer() {
    if (!pending.value) return
    const { row, action, to } = pending.value
    const local = action === 'takeover' && row.sourceKind !== 'builtin'
    const confirmLabel = local ? '確認接手' : action === 'reconcile' ? '確認對帳' : '確認移動'
    const reply = action === 'request_confirmation'
    return h('dialog', { ref: dialog, class: 'board-move', 'aria-labelledby': 'move-title',
      onCancel(e: Event) { e.preventDefault(); cancel() } }, [
      h('div', { class: 'stack' }, [
        h('h2', { id: 'move-title' }, (action === 'reconcile' ? '確認來源對帳' : confirmLabel) + ' ' + row.displayKey),
        h('strong', row.summary),
        !local && action !== 'reconcile' && h('div', '從「' + columns[column(row)] + '」移至「' + columns[to] + '」'),
        h('p', local ? '接手整單後停止本機 AI，在途任務可能仍在停止中。原單狀態不變，請至來源系統處理與結案。' : labels[action]),
        reply && h('label', ['公開解答（必填）', h('textarea', { required: true, autofocus: true,
          disabled: sending.value, value: answer.value,
          onInput: (e: Event) => { answer.value = (e.target as HTMLTextAreaElement).value } })]),
        h('div', { class: 'row' }, [button('取消', cancel, false, sending.value),
          button(sending.value ? '送出中…' : confirmLabel, confirm, true, sending.value || (reply && !answer.value.trim()))]),
      ]),
    ])
  }

  return { card, externalTakeover, target, drawer, notice }
}
