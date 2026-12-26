import { h, ref } from 'vue'
import type { Schema } from '../api.ts'
import { field, form, select, value } from '../forms.ts'
import { icon } from '../icons.ts'
import { matchesQueue, type QueueTab, type Ticket } from './board-rules.ts'
import { controlLabels, date, health, kinds, statuses, statusTone } from './presentation.ts'
import type { TicketSession } from './session.ts'
import { useTicketBoard } from './TicketBoard.ts'

const categories: [QueueTab, string][] = [
  ['all', '全部工單'],
  ['hitl', '待人工介入'],
  ['ai', 'AI 協作中'],
  ['manual', '人工接手／暫停'],
  ['resolved', '已解決／結案'],
]

function navigateTabs(event: KeyboardEvent) {
  const tab = event.currentTarget as HTMLButtonElement
  const group = tab.parentElement!
  const target = event.key === 'ArrowRight' ? tab.nextElementSibling ?? group.firstElementChild
    : event.key === 'ArrowLeft' ? tab.previousElementSibling ?? group.lastElementChild
    : event.key === 'Home' ? group.firstElementChild
    : event.key === 'End' ? group.lastElementChild : null
  if (!(target instanceof HTMLButtonElement)) return
  event.preventDefault()
  target.focus()
  target.click()
}

export function useTicketList(queue: TicketSession['queue']) {
  const { filters, viewMode, sources, busy, run, load, read, source, action } = queue
  const { renderKanban, moveDialog } = useTicketBoard(queue)
  const queueTab = ref<QueueTab>('all')

  function table(filtered: Ticket[]) {
    return filtered.length ? h('div', {
        class: 'table-wrapper',
        tabindex: 0,
        role: 'region',
        'aria-label': '多來源工單清單',
      }, [
        h('table', { class: 'ticket-table' }, [
          h('thead', [
            h('tr', [
              h('th', { scope: 'col' }, '編號'),
              h('th', { scope: 'col' }, '工單主旨與處理進度'),
              h('th', { scope: 'col' }, '來源'),
              h('th', { scope: 'col' }, '狀態 / 控制'),
              h('th', { scope: 'col' }, '最後更新'),
            ]),
          ]),
          h('tbody', filtered.map(ticket => {
            const ctrl = ticket.control ? controlLabels[ticket.control] : undefined
            return h('tr', {
              key: ticket.ticketId,
              class: 'ticket-row',
              onClick: () => { if (!busy.value) run(() => read(ticket.ticketId)) },
            }, [
              h('th', { scope: 'row', class: 'col-key' }, [
                h('button', {
                  type: 'button',
                  class: 'ticket-link',
                  disabled: busy.value,
                  onClick: (e: MouseEvent) => { e.stopPropagation(); run(() => read(ticket.ticketId)) },
                }, h('code', ticket.displayKey)),
              ]),
              h('td', { class: 'col-summary', 'data-label': '主旨' }, [
                h('strong', { class: 'ticket-summary-title' }, ticket.summary),
                ticket.progress && h('span', { class: 'ticket-progress' }, ticket.progress),
              ]),
              h('td', { class: 'col-source', 'data-label': '來源' }, [
                h('span', { class: 'source-tag source-' + (ticket.sourceKind ?? 'builtin') }, source(ticket)),
              ]),
              h('td', { class: 'col-state', 'data-label': '狀態' }, [
                h('div', { class: 'state-stack' }, [
                  h('span', { class: 'badge badge-' + statusTone(ticket.status) }, statuses[ticket.status] ?? ticket.status),
                  ctrl && h('span', { class: 'badge badge-' + ctrl.tone }, ctrl.label),
                ]),
              ]),
              h('td', { class: 'col-time', 'data-label': '更新' }, [
                h('time', { datetime: ticket.updatedAt }, date(ticket.updatedAt)),
              ]),
            ])
          })),
        ]),
      ]) : h('div', { class: 'empty-state' }, [
        icon('inbox', 24),
        h('p', '目前沒有符合條件的工單。'),
        h('small', queue.mayReport && queue.board.value?.capabilities.includes('report')
          ? '調整篩選條件，或選擇「直接報案」建立內建工單。'
          : '試著切換分類，或調整來源、狀態與關鍵字。'),
      ])
  }

  return function list(result: Schema['TicketSummaryPage']) {
    const query = filters.value
    const allItems = result.items as Ticket[]
    const manualOnly = queue.board?.value?.aiConfigured === false
    const selected = manualOnly && queueTab.value === 'ai' ? 'all' : queueTab.value
    const tabs = viewMode.value === 'list'
      ? categories.filter(([key]) => !manualOnly || key !== 'ai').map(([key, label]) => ({
          key, label, items: key === 'all' ? allItems : allItems.filter(ticket => matchesQueue(ticket, key)),
        }))
      : []

    return h('div', { class: 'queue-shell' }, [
      sources.value.length > 0 && h('div', { class: 'source-health-strip', 'aria-label': '來源連線狀態' },
        sources.value.map(s => h('div', { class: 'source-pill', key: s.connectionId }, [
          h('span', { class: 'status-dot dot-' + (s.health === 'ready' ? 'ok' : s.health === 'degraded' ? 'warn' : 'danger'), 'aria-hidden': 'true' }),
          h('span', { class: 'source-pill-kind' }, kinds[s.kind] ?? s.kind),
          h('span', { class: 'source-pill-name' }, s.name),
          h('small', health[s.health] ?? s.health),
        ])),
      ),

      h('section', { class: 'panel queue-panel' }, [
        viewMode.value === 'list' && h('div', { class: 'segmented-tabs', role: 'tablist', 'aria-label': '工單佇列分類' }, tabs.map(({ key: keyTab, label, items }) =>
          h('button', {
            type: 'button',
            role: 'tab', key: keyTab, id: 'queue-' + keyTab,
            tabindex: selected === keyTab ? 0 : -1,
            'aria-controls': 'queue-results',
            onKeydown: navigateTabs,
            'aria-selected': selected === keyTab,
            class: 'tab-btn' + (selected === keyTab ? ' is-active' : ''),
            onClick: () => { queueTab.value = keyTab },
          }, [
            label,
            h('span', { class: 'tab-count' }, String(items.length)),
          ]),
        )),

        form(busy.value, data => run(() => load({
          connectionId: value(data, 'source'),
          status: value(data, 'status') as Ticket['status'] || undefined,
          keyword: value(data, 'keyword'),
        })), [
          select('來源', 'source', [['', '全部來源'], ...sources.value.map(s =>
            [s.connectionId, s.name + ' · ' + (health[s.health] ?? s.health)])], { value: query.connectionId ?? '' }),
          select('狀態', 'status', [['', '全部狀態'], ...Object.entries(statuses)], { value: query.status ?? '' }),
          field('關鍵字', 'keyword', { type: 'search', required: false, value: query.keyword, placeholder: '搜尋編號、標題或摘要' }),
          h('button', { class: 'primary' }, '篩選'),
        ]),

        viewMode.value === 'board'
          ? renderKanban(allItems)
          : h('div', { role: 'tabpanel', id: 'queue-results', 'aria-labelledby': 'queue-' + selected }, [
              table(tabs.find(tab => tab.key === selected)!.items),
            ]),

        (query.cursor || result.nextCursor) && h('div', { class: 'row pager-row' }, [
          query.cursor && action('回第一頁', () => run(() => load({ ...query, cursor: undefined }))),
          result.nextCursor && action('下一頁', () => run(() => load({ ...query, cursor: result.nextCursor! }))),
        ]),
      ]),
      moveDialog(),
    ])
  }
}
