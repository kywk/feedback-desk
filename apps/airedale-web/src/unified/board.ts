import { h, nextTick, ref, shallowRef } from 'vue'
import { ApiError, id, type Schema } from './api.ts'
import { button } from './controls.ts'
import { column, readTicket, type Row } from './desk-data.ts'
import { columns } from '../locales/ticket-view.ts'
import type { PageContext } from './views.ts'
import { copy, labels } from '../locales/board.ts'
import { common } from '../locales/common.ts'
import { note } from '../locale.ts'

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
  const current = column(row)
  return options.filter(m => !(m.action === 'request_confirmation' && row.delivery) && m.to !== current && row.allowedActions.includes(m.action))
}

const lane = (index: number) => Object.values(columns)[index]

const revisionFields = ['sourceKind', 'version', 'sourceRevision', 'inputRevision', 'controlVersion', 'round',
  'progress', 'control', 'sourceState', 'updatedAt'] as const

export function useBoard(ctx: PageContext, refresh: (ticketId: string) => Promise<void>, denied: () => void, signal = ctx.signal) {
  const dialog = ref<HTMLDialogElement>()
  const pending = shallowRef<Proposal>()
  const sending = ref(false)
  const answer = ref('')
  const notice = note()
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
    }, copy.takeover)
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
      notice.value = data.state === 'stopping' ? () => copy.acceptedStopping(row.displayKey) : () => copy.accepted(row.displayKey)
    } catch (e) {
      if (signal.aborted) return
      if (e instanceof ApiError && [401, 403, 404].includes(e.status)) {
        denied()
        return
      }
      notice.value = e instanceof ApiError && e.status === 412 ? () => copy.changed
        : e instanceof ApiError && e.status === 428 ? () => copy.noVersion
          : () => copy.uncertain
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
    }, copy.reconcile) }
    const choices = moves(ctx, row)
    if (!choices.length) return { control: row.sourceKind !== 'builtin' && h('small', copy.external) }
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
      control: h('select', { class: 'card-control', disabled: busy, 'aria-label': copy.move(row.displayKey), onChange(e: Event) {
        const el = e.currentTarget as HTMLSelectElement
        const move = choices.find(m => m.action === el.value)
        el.value = ''
        if (move) propose(row, move, el)
      } }, [h('option', { value: '' }, copy.moveTo),
        ...choices.map(m => h('option', { value: m.action }, lane(m.to)))]),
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
    const confirmLabel = local ? copy.confirmTakeover : action === 'reconcile' ? copy.confirmReconcile : copy.confirmMove
    const reply = action === 'request_confirmation'
    return h('dialog', { ref: dialog, class: 'board-move', 'aria-labelledby': 'move-title',
      onCancel(e: Event) { e.preventDefault(); cancel() } }, [
      h('div', { class: 'stack' }, [
        h('h2', { id: 'move-title' }, (action === 'reconcile' ? copy.reconcileTitle : confirmLabel) + ' ' + row.displayKey),
        h('strong', row.summary),
        !local && action !== 'reconcile' && h('div', copy.fromTo(lane(column(row)), lane(to))),
        h('p', local ? copy.takeoverHint : labels[action]),
        reply && h('label', [copy.answer, h('textarea', { required: true, autofocus: true,
          disabled: sending.value, value: answer.value,
          onInput: (e: Event) => { answer.value = (e.target as HTMLTextAreaElement).value } })]),
        h('div', { class: 'row' }, [button(common.cancel, cancel, false, sending.value),
          button(sending.value ? common.sending : confirmLabel, confirm, true, sending.value || (reply && !answer.value.trim()))]),
      ]),
    ])
  }

  return { card, externalTakeover, target, drawer, notice }
}
