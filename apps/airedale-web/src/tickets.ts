import { h, type VNodeChild } from 'vue'
import type { Row, Ticket } from './api'

export function button(label: string, onClick: (event: MouseEvent) => void, active = false) {
  return h('button', { type: 'button', onClick, class: active ? 'primary' : '' }, label)
}

const states = {
  open: '待處理', reopened: '已重開', in_progress: '處理中',
  waiting: '等待回覆', resolved: '已解決', closed: '已結案',
} satisfies Record<Row['status'], string>

const timestamp = new Intl.DateTimeFormat('zh-TW', {
  month: 'numeric', day: 'numeric', year: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false,
})

export function date(value?: string) {
  if (!value) return '—'
  const time = Date.parse(value)
  return Number.isNaN(time) ? 'Invalid Date' : timestamp.format(time)
}

function heading(ticket: Ticket) {
  return [
    h('span', { class: 'key' }, [
      ticket.unread && h('span', { class: 'dot', role: 'img', 'aria-label': '未讀', title: '未讀' }),
      ticket.displayKey,
    ]),
    h('strong', ticket.summary),
  ]
}

function status(ticket: Ticket) {
  return h('span', { class: 'status' }, [
    h('span', { class: ticket.status }, ticket.status ? states[ticket.status] : ticket.sourceState),
    ticket.control === 'manual_takeover' && h('b', '人工接手中'),
    ticket.replyNeeded && h('b', '待回覆'),
  ])
}

export function collection(rows: Row[], board: boolean, open: (id: string, trigger: HTMLElement) => void, thumbnails?: (row: Row) => VNodeChild) {
  function item(row: Row) {
    return h('div', { key: row.ticketId }, [
      h('button', { class: 'case', type: 'button', 'data-ticket': row.ticketId,
        onClick: (event: MouseEvent) => open(row.ticketId, event.currentTarget as HTMLElement) }, [
        h('span', { class: 'subject' }, heading(row)), status(row), h('span', row.category || '未分類'),
        h('time', date(row.createdAt)),
      ]), thumbnails?.(row),
    ])
  }
  if (!rows.length) return h('p', { class: 'empty' }, '目前沒有可顯示的案件。')
  if (!board) return h('div', { class: 'list' }, [
    h('div', { class: 'columns' }, ['案件', '狀態', '分類', '建立時間'].map(label => h('span', label))),
    ...rows.map(item),
  ])
  const lanes: Row['status'][][] = [['open', 'reopened'], ['in_progress'], ['waiting'], ['resolved', 'closed']]
  return h('div', { class: 'board' }, lanes.map((lane, i) => {
    const cards = rows.filter(row => lane.includes(row.status))
    return h('section', [
      h('h2', [['待處理', '處理中', '等待回覆', '已完成'][i], h('small', String(cards.length))]),
      ...cards.map(item),
    ])
  }))
}

export type View = '詳情' | '單頁' | '面板'
export function detail(ticket: Ticket, view: View, switchTo: (view: View) => void,
  close: () => void, mark: (() => void) | undefined, alert: VNodeChild,
  conversation?: Awaited<ReturnType<typeof import('./thread').thread>>, actions?: VNodeChild) {
  const album = view === '面板' && conversation?.albumPage.value
  const content = [
    h('div', { class: 'tools' }, [
      button('返回', close),
      view === '面板' && conversation?.albumButton(),
      ...(['詳情', '單頁', '面板'] as const).filter(v => v !== view).map(v => button(v, () => switchTo(v))),
    ]),
    alert, h('h1', heading(ticket)), status(ticket),
    !album && [h('dl', [
      ['分類', ticket.category], ['報案人', ticket.reporterName], ['負責人', ticket.assigneeName || ticket.assigneeId],
      ['建立時間', date(ticket.createdAt)], ['最後更新', date(ticket.latestActivityAt)],
    ].flatMap(([label, value]) => value ? [h('dt', label), h('dd', value)] : [])),
    actions, h('h2', '報案原文'), h('p', { class: 'original' }, ticket.description),
    mark && button('標示為已讀', mark)],
    conversation?.render(view),
  ]
  if (view === '單頁') return h('article', { class: 'sheet', key: view, tabindex: -1,
    onVnodeMounted: node => (node.el as HTMLElement).focus() }, content)
  return h('dialog', {
    class: view === '面板' ? 'panel' : '', 'aria-label': '案件' + view,
    onVnodeMounted: node => (node.el as HTMLDialogElement).showModal(),
    onCancel: (event: Event) => { event.preventDefault(); if (album) conversation.toggle(); else close() },
  }, content)
}
