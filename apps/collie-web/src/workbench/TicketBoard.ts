import { h, ref } from 'vue'
import { field, form, select } from '../forms.ts'
import { boardColumns, columnOf, moveActionChoices, type BoardColumnId, type Ticket } from './board-rules.ts'
import { controlLabels, date, kinds, statuses, statusTone } from './presentation.ts'
import type { TicketSession } from './session.ts'

export function useTicketBoard(queue: TicketSession['queue']) {
  const { busy, engineer, space, pendingMove, submitMove, requestMove, run, read } = queue
  const draggingId = ref<string>()
  const dragOverCol = ref<BoardColumnId>()

  function moveDialog() {
    const intent = pendingMove.value
    if (!intent) return null
    const fromCol = boardColumns.find(c => c.id === intent.from)!
    const toCol = boardColumns.find(c => c.id === intent.to)!
    const meta = moveActionChoices(intent, space)
    const dismiss = () => { pendingMove.value = undefined }

    return h('dialog', {
      'aria-label': '確認看板移動',
      onCancel: dismiss,
      onVnodeMounted: node => (node.el as HTMLDialogElement).showModal(),
      onVnodeBeforeUnmount: node => (node.el as HTMLDialogElement).close(),
    }, [
      form(busy.value, data => submitMove(intent, data), [
        h('div', { class: 'panel-head' }, [
          h('h2', '移動工單 · ' + intent.ticket.displayKey),
          h('span', { class: 'badge badge-accent' }, fromCol.title + ' → ' + toCol.title),
        ]),
        h('p', { class: 'prose' }, intent.ticket.summary),
        h('p', { class: 'move-note' }, meta.note),
        meta.options.some(([action]) => ['takeover', 'pause', 'return_ai', 'analyze'].includes(action)) &&
          h('small', '接手、暫停、交回 AI 或啟動分析時，填寫的內容僅供本次確認，不會傳送或記入收據。'),
        select('執行動作', 'moveAction', meta.options, { required: true }),
        field(
          meta.needsReason ? '原因說明（必填）' : '交辦備註（選填）',
          'reason',
          {
            required: meta.needsReason,
            placeholder: meta.needsReason ? '請輸入操作原因' : '可補充重點提示或背景說明',
            rows: 3,
          },
          true,
        ),
        h('div', { class: 'row between' }, [
          h('button', { type: 'button', onClick: dismiss, autofocus: true }, '取消'),
          h('button', { class: 'primary' }, '確認移動'),
        ]),
      ]),
    ])
  }

  function renderKanban(items: Ticket[]) {
    return h('div', { class: 'kanban-board', role: 'region', 'aria-label': '工單看板' }, boardColumns.map(col => {
      const colTickets = items.filter(t => columnOf(t) === col.id)
      const isTarget = dragOverCol.value === col.id

      return h('section', {
        key: col.id,
        class: 'kanban-col' + (isTarget ? ' is-drop-target' : ''),
        'aria-label': col.title,
        onDragover: (e: DragEvent) => {
          e.preventDefault()
          if (e.dataTransfer) e.dataTransfer.dropEffect = 'move'
          dragOverCol.value = col.id
        },
        onDragleave: (e: DragEvent) => {
          if (e.currentTarget === e.target) dragOverCol.value = undefined
        },
        onDrop: (e: DragEvent) => {
          e.preventDefault()
          dragOverCol.value = undefined
          const tid = e.dataTransfer?.getData('text/plain') || draggingId.value
          draggingId.value = undefined
          const ticket = items.find(t => t.ticketId === tid)
          if (ticket) requestMove(ticket, col.id)
        },
      }, [
        h('header', { class: 'kanban-col-head' }, [
          h('div', [
            h('h3', col.title),
            h('small', col.hint),
          ]),
          h('span', { class: 'tab-count' }, String(colTickets.length)),
        ]),
        h('div', { class: 'kanban-cards' }, colTickets.length
          ? colTickets.map(ticket => {
              const ctrl = ticket.control ? controlLabels[ticket.control] : undefined
              return h('article', {
                key: ticket.ticketId,
                class: 'kanban-card' + (draggingId.value === ticket.ticketId ? ' is-dragging' : ''),
                draggable: engineer && !busy.value,
                onDragstart: (e: DragEvent) => {
                  draggingId.value = ticket.ticketId
                  e.dataTransfer?.setData('text/plain', ticket.ticketId)
                  if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move'
                },
                onDragend: () => {
                  draggingId.value = undefined
                  dragOverCol.value = undefined
                },
              }, [
                h('div', { class: 'row between' }, [
                  h('button', {
                    type: 'button',
                    class: 'ticket-link',
                    disabled: busy.value,
                    onClick: () => run(() => read(ticket.ticketId)),
                  }, h('code', ticket.displayKey)),
                  h('span', { class: 'source-tag source-' + (ticket.sourceKind ?? 'builtin') }, kinds[ticket.sourceKind] ?? ticket.sourceKind),
                ]),
                h('button', {
                  type: 'button',
                  class: 'kanban-title-btn',
                  disabled: busy.value,
                  onClick: () => run(() => read(ticket.ticketId)),
                }, ticket.summary),
                ticket.progress && h('p', { class: 'kanban-progress' }, ticket.progress),
                h('div', { class: 'state-stack' }, [
                  h('span', { class: 'badge badge-' + statusTone(ticket.status) }, statuses[ticket.status] ?? ticket.status),
                  ctrl && h('span', { class: 'badge badge-' + ctrl.tone }, ctrl.label),
                ]),
                h('div', { class: 'kanban-card-foot' }, [
                  h('time', { datetime: ticket.updatedAt }, date(ticket.updatedAt)),
                  engineer && h('select', {
                    class: 'kanban-move-select',
                    'aria-label': '移動 ' + ticket.displayKey + ' 至其他列表',
                    value: col.id,
                    disabled: busy.value,
                    onChange: (e: Event) => {
                      const selectEl = e.target as HTMLSelectElement
                      const target = selectEl.value as BoardColumnId
                      selectEl.value = col.id
                      requestMove(ticket, target)
                    },
                  }, boardColumns.map(c => h('option', { key: c.id, value: c.id }, c.id === col.id ? '移動至…' : '移至 ' + c.title))),
                ]),
              ])
            })
          : [h('p', { class: 'kanban-empty' }, '拖曳工單卡片至此列表')]),
      ])
    }))
  }

  return { renderKanban, moveDialog }
}
