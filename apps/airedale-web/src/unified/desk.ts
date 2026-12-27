import { defineComponent, h, nextTick, onMounted, onUnmounted, reactive, ref, type PropType } from 'vue'
import { useTicketPages } from '../ticket-pages.ts'
import { columns, useBoard } from './board.ts'
import { Album } from './album.ts'
import { button, select, status } from './controls.ts'
import { column, initialFilters, tickets, type Filters, type Row } from './desk-data.ts'
import { Detail, sources, time, unread } from './detail.ts'
import type { PageContext } from './views.ts'
import './desk.css'

type Mode = '詳情' | '面板' | '單頁'
type Position = { key: string; path: string[]; filters: Filters; board: boolean; y: number; ticketId: string }
export type DeskMemory = { position?: Position }
const progress: Row['progress'][] = ['received', 'analysis', 'waiting_input', 'waiting_review', 'manual',
  'repair', 'verification', 'waiting_confirmation', 'completed']

export const Desk = defineComponent({
  props: { ctx: { type: Object as PropType<PageContext>, required: true } },
  setup({ ctx }) {
    const saved = ctx.desk.position
    const restore = saved && history.state?.desk === saved.key ? saved : undefined
    const board = ref(restore?.board ?? false)
    const mode = ref<Mode>('單頁')
    const selected = ref(ctx.ticketId)
    const busy = ref(false)
    const error = ref('')
    const result = ref<HTMLElement>()
    const summary = ref<HTMLElement>()
    const alert = ref<HTMLElement>()
    const filters = reactive(restore?.filters ?? initialFilters(ctx.filter))
    let applied = { ...filters }
    let trigger: HTMLElement | undefined
    let y = 0
    const pages = useTicketPages(cursor => tickets(ctx, applied, cursor))
    const { rows, number, hasNext } = pages

    let changed = false
    const movement = useBoard(ctx, refresh)
    async function refresh(ticketId: string) {
      const path = pages.path()
      pages.clear()
      await load(() => pages.load(path), true, ticketId)
    }

    async function load(action: () => Promise<void>, initial = false, focusId?: string) {
      if (busy.value) return
      if (!focusId) movement.notice.value = ''
      busy.value = true
      error.value = ''
      try {
        await action()
      } catch { error.value = '無法載入案件，請重試。' }
      busy.value = false
      await nextTick()
      if (ctx.signal.aborted) return
      if (error.value) alert.value?.focus()
      else if (focusId || (initial && restore)) {
        const ticketId = focusId ?? restore?.ticketId
        const target = result.value?.querySelector<HTMLElement>('[data-ticket="' + ticketId + '"]')
        const focusTarget = target ?? result.value
        focusTarget?.focus({ preventScroll: !focusId })
        if (!focusId && restore) window.scrollTo(0, restore.y)
      } else if (!initial) (summary.value ?? result.value)?.focus()
    }
    function search() {
      if (busy.value) return
      applied = { ...filters }
      pages.clear()
      load(pages.first)
    }
    function open(ticketId: string, event: MouseEvent) {
      movement.notice.value = ''
      trigger = event.currentTarget as HTMLElement
      y = window.scrollY
      mode.value = '詳情'
      selected.value = ticketId
    }
    function back() {
      if (ctx.ticketId) {
        if (saved && history.state?.fromDesk === saved.key) history.back()
        else ctx.go(ctx.page, ctx.filter)
        return
      }
      const ticketId = selected.value
      selected.value = undefined
      if (changed && ticketId) {
        changed = false
        refresh(ticketId)
        return
      }
      nextTick(() => {
        trigger?.focus({ preventScroll: true })
        window.scrollTo(0, y)
      })
    }
    function switchMode(next: Mode) {
      if (next === '單頁' && !ctx.ticketId) {
        const key = crypto.randomUUID()
        ctx.desk.position = { key, path: pages.path(), filters: applied, board: board.value, y, ticketId: selected.value! }
        history.replaceState({ desk: key }, '')
        ctx.go(ctx.page, ctx.filter, selected.value)
        history.replaceState({ fromDesk: key }, '')
      } else mode.value = next
    }
    function onRead(ticket: Row) {
      rows.value = rows.value.map(row => row.ticketId === ticket.ticketId && row.updatedAt === ticket.updatedAt
        ? { ...row, unread: false } : row)
    }
    function escape(e: KeyboardEvent) {
      if (e.key === 'Escape' && ctx.ticketId && mode.value === '單頁' && !document.querySelector('dialog[open]')) back()
    }
    onMounted(() => {
      if (!ctx.ticketId) load(() => pages.load(restore?.path ?? []), true)
      window.addEventListener('keydown', escape)
    })
    onUnmounted(() => window.removeEventListener('keydown', escape))

    function toolbar() {
      return h('form', { class: 'row filters', onSubmit(e: Event) { e.preventDefault(); search() } }, [
        h('label', { class: 'grow' }, ['搜尋', h('input', { type: 'search', value: filters.keyword,
          onInput: (e: Event) => { filters.keyword = (e.target as HTMLInputElement).value } })]),
        h('label', ['來源', select('來源', filters.source, [{ value: '', label: '所有來源' },
          ...Object.entries(sources).map(([value, label]) => ({ value, label }))],
          v => { filters.source = v as Filters['source']; search() })]),
        h('label', ['進度', select('進度', filters.progress, [{ value: '', label: '全部進度' },
          ...progress.map(value => ({ value, label: status({ progress: value, control: 'active' }) }))],
          v => { filters.progress = v as Filters['progress']; search() })]),
        ctx.page === 'tickets' && h('label', ['重大、期限或優先度', select('重大、期限或優先度', filters.urgency, [
          { value: '', label: '不限' }, { value: 'criticalOrOverdue', label: '重大（S1）或逾期' },
          { value: 'overdue', label: '已逾期' }, 'P0', 'P1'],
          v => { filters.urgency = v as Filters['urgency']; search() })]),
        h('button', { type: 'button', 'aria-pressed': filters.unread, onClick() {
          filters.unread = !filters.unread
          search()
        } }, '只看未讀'),
        h('button', { class: 'primary' }, '查詢'), button('重新整理', search),
        ...['清單', '看板'].map((label, i) => h('button', {
          type: 'button', 'aria-pressed': board.value === !!i, onClick: () => { board.value = !!i },
        }, label)),
      ])
    }
    function row(t: Row) {
      const card = board.value ? movement.card(t, busy.value) : undefined
      return h('article', { key: t.ticketId, class: 'ticket panel', ...card?.drag }, [
        h('div', [
          h('button', { class: 'ticket-link', 'data-ticket': t.ticketId, disabled: busy.value,
            onClick: (e: MouseEvent) => open(t.ticketId, e) },
          [t.unread && unread(), t.displayKey, h('strong', t.summary)]),
          !!t.attachmentCount && h(Album, { ctx, ticketId: t.ticketId, compact: true }),
        ]),
        h('span', { class: 'tag' }, status(t)),
        h('span', sources[t.sourceKind]), h('small', time(t.updatedAt)), card?.control,
      ])
    }
    function pagination(top: boolean) {
      if (number.value === 1 && !hasNext.value) return
      return h('div', { class: 'row pager' }, [
        top && h('strong', { ref: summary, tabindex: -1, class: 'grow page-summary', 'aria-live': 'polite' },
          '第 ' + number.value + ' 頁 · 本頁 ' + rows.value.length + ' 筆' + (board.value ? ' · 各欄僅計本頁' : '')),
        number.value > 1 && button('上一頁', () => load(pages.previous), false, busy.value),
        hasNext.value && button('下一頁', () => load(pages.next), false, busy.value),
      ])
    }
    return () => h('div', { class: 'stack desk' }, [
      !ctx.ticketId && [
        h('fieldset', { disabled: busy.value }, [toolbar()]),
        ctx.page === 'todo' && h('small', '顯示指派給我的工單'),
        movement.notice.value && h('div', { role: 'status', class: 'notice' }, movement.notice.value),
        movement.drawer(),
        error.value && h('div', { class: 'notice', role: 'alert', ref: alert, tabindex: -1 }, error.value),
        h('section', { ref: result, class: 'stack results', tabindex: -1, 'aria-label': '查詢結果', 'aria-busy': busy.value }, [
          pagination(true),
          busy.value && h('span', { role: 'status' }, '載入中…'),
          !rows.value.length ? !busy.value && !error.value && h('p', { class: 'panel' }, '本頁沒有符合條件的案件。')
            : board.value ? h('div', { class: 'board' }, columns.map((label, i) => {
              const items = rows.value.filter(t => column(t) === i)
              const target = movement.target(i, busy.value)
              return h('section', { ...target, class: ['stack', target?.class] }, [
                h('h2', [label, h('small', String(items.length))]), ...items.map(row),
              ])
            })) : h('div', { class: 'stack list' }, [
              h('div', { class: 'ticket headings' }, ['案件', '狀態', '來源', '最後更新'].map(text => h('strong', text))),
              ...rows.value.map(row),
            ]),
          !!rows.value.length && pagination(false),
        ]),
      ],
      selected.value && h(Detail, { ctx, ticketId: selected.value, mode: mode.value, onBack: back, onSwitch: switchMode, onRead,
        onChanged: () => { changed = true } }),
    ])
  },
})
