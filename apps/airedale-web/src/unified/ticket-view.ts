import { h, type VNodeChild } from 'vue'
import { badge, ticketState, time } from './controls.ts'
import { column, type Row, type DeskRow } from './desk-data.ts'
import { iconButton, viewSwitch } from './layout.ts'
import { columns, copy, publicStages } from '../locales/ticket-view.ts'
import { common } from '../locales/common.ts'

export const sources = { get builtin() { return common.builtin }, jira: 'Jira', gitlab: 'GitLab' }
const inks = [undefined, 'blue', 'amber', 'green']
export const unread = () => h('span', { role: 'img', 'aria-label': copy.unread, class: 'unread' })

export const layoutSwitch = (board: boolean, change: (board: boolean) => void) => viewSwitch(copy.view, [
  { key: 'list', label: copy.list, icon: 'list' }, { key: 'board', label: copy.board, icon: 'board' },
], board ? 'board' : 'list', key => change(key === 'board'))

type Options = {
  open: (from: HTMLElement) => void
  disabled?: boolean
  // Shown after the source, such as an attachment count.
  note?: string
  extra?: VNodeChild
}
export type CardOptions = Options & { attrs?: Record<string, unknown>; control?: VNodeChild }
const from = (e: MouseEvent) => e.currentTarget as HTMLElement
const source = (t: Row, note?: string) => sources[t.sourceKind] + (note ? ' · ' + note : '')
const stamp = (t: Row) => h('time', { datetime: t.updatedAt }, time(t.updatedAt))

// List and board share data, not markup. A row is scanned across, a card read down.
export function ticketRow(t: Row, { open, disabled, note, extra }: Options) {
  return h('article', { key: t.ticketId, class: 'ticket', onClick(e: MouseEvent) {
    // Pointer shortcut for the whole row. The case button stays the only
    // control for keyboards and assistive technology.
    const at = e.target as HTMLElement
    if (disabled || at.closest('button, select, a, input, dialog') || getSelection()?.toString()) return
    open(from(e).querySelector<HTMLElement>('[data-ticket]')!)
  } }, [
    h('div', [
      h('button', { type: 'button', class: 'ticket-link', 'data-ticket': t.ticketId, disabled, onClick: (e: MouseEvent) => open(from(e)) },
        [h('span', { class: 'ticket-key' }, [t.unread && unread(), t.displayKey]), h('strong', t.summary)]),
      extra,
    ]),
    h('div', [badge(ticketState(t))]), h('span', source(t, note)), stamp(t),
  ])
}
export const ticketList = (rows: VNodeChild[]) => h('div', { class: 'ds-panel list' }, [
  h('div', { class: 'ticket headings' }, [copy.case, common.state, common.source, copy.updated].map(text => h('strong', text))), ...rows,
])

export function ticketCard(t: Row, { open, disabled, note, extra, attrs, control }: CardOptions) {
  return h('li', { key: t.ticketId, class: 'ds-card', ...attrs }, [
    h('div', { class: 'ds-card-top' }, [
      h('span', { class: 'ds-card-key' }, [t.unread && unread(), t.displayKey]),
      h('div', { class: 'ds-card-actions' }, [
        iconButton('more', copy.open(t.displayKey), e => open(from(e)), disabled, 'ds-icon-button'),
      ]),
    ]),
    h('button', { type: 'button', class: 'ds-card-title', 'data-ticket': t.ticketId, disabled, onClick: (e: MouseEvent) => open(from(e)) }, t.summary),
    h('p', { class: 'ds-card-note' }, [h('span', source(t, note))]),
    extra,
    h('footer', { class: 'ds-card-meta' }, [
      h('div', { class: 'ds-card-status' }, [badge(ticketState(t))]), control, stamp(t),
    ]),
  ])
}
export function ticketBoard<T extends DeskRow>(rows: T[], card: (row: T) => VNodeChild, lane?: (index: number) => Record<string, unknown> | undefined) {
  const labels = Object.values(columns)
  const groups = labels.map(() => [] as T[])
  for (const row of rows) groups[column(row)]?.push(row)
  return h('div', { class: 'ds-board' }, labels.map((label, i) => {
    const items = groups[i]
    return h('section', { class: 'ds-lane', 'data-ink': inks[i], 'aria-label': label, ...lane?.(i) }, [
      h('header', { class: 'ds-lane-head' }, [h('div', { class: 'ds-lane-title' }, [
        h('h2', label), h('span', { class: 'ds-lane-count' }, String(items.length)),
      ])]),
      items.length ? h('ul', { class: 'ds-cards' }, items.map(card)) : h('p', { class: 'ds-empty' }, copy.empty),
    ])
  }))
}

export { publicStages }

export function publicRow(t: Exclude<DeskRow, Row>, card: boolean, options: Options) {
  const stage = publicStages[t.publicProgress.stage]
  const label = t.publicProgress.approvedSummary?.text || stage
  return h(card ? 'li' : 'article', { class: card ? 'ds-card' : 'ticket', key: t.ticketId }, [
    h('button', { type: 'button', class: card ? 'ds-card-title' : 'ticket-link', 'data-ticket': t.ticketId,
      disabled: options.disabled, onClick: (e: MouseEvent) => options.open(from(e)) }, t.displayKey + ' · ' + label),
    h('span', stage), h('span', copy.publicProgress), h('time', { datetime: t.updatedAt }, time(t.updatedAt)),
  ])
}
