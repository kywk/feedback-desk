import { computed, defineComponent, h, nextTick, onMounted, onUnmounted, reactive, ref, type PropType } from 'vue'
import { useTicketPages } from '../ticket-pages.ts'
import { columns, useBoard } from './board.ts'
import { ApiError } from './api.ts'
import { Album } from './album.ts'
import { button, select, status, time } from './controls.ts'
import { column, decisions, type Decision, initialFilters, tickets, type Filters, type Row } from './desk-data.ts'
import { queues } from './routes.ts'
import { Detail, sources, unread } from './detail.ts'
import type { PageContext } from './views.ts'
import './desk.css'

type Mode = '詳情' | '面板' | '單頁'
type Position = { key: string; queue: boolean; path: string[]; filters: Filters; board: boolean; y: number; ticketId: string }
export type DeskMemory = { position?: Position; comments?: Map<string, string> }
const progress: Row['progress'][] = ['received', 'analysis', 'waiting_input', 'waiting_review', 'manual',
  'repair', 'verification', 'waiting_confirmation', 'completed']

export const Desk = defineComponent({
  props: { ctx: { type: Object as PropType<PageContext>, required: true } },
  setup({ ctx }) {
    ctx.desk.comments ??= new Map()
    const saved = ctx.desk.position
    const restore = saved && history.state?.desk === saved.key ? saved : undefined
    const hasQueue = ctx.page in queues
    const queue = ref(hasQueue && (ctx.page === 'reviews' || (restore?.queue ?? true)))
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
    const list = useTicketPages(cursor => tickets(ctx, applied, cursor))
    const pending = useTicketPages(cursor => decisions(ctx, cursor))
    const pages = computed(() => queue.value ? pending : list)
    const { rows } = list
    const locked = ref(false)

    let changed = false
    const movement = useBoard(ctx, refresh, revoked)
    async function refresh(ticketId?: string) {
      const path = pages.value.path()
      pages.value.clear()
      await load(() => pages.value.load(path), !!ticketId, ticketId)
    }

    async function load(action: () => Promise<void>, initial = false, focusId?: string) {
      if (busy.value) return
      if (!focusId) movement.notice.value = ''
      busy.value = true
      error.value = ''
      try {
        await action()
      } catch (e) {
        if (e instanceof ApiError && [401, 403, 404].includes(e.status)) revoked()
        else error.value = '無法載入案件，請重試。'
      }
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
    function clearPages() {
      ctx.desk.position = undefined
      ctx.desk.comments?.clear()
      movement.notice.value = ''
      list.clear()
      pending.clear()
    }
    // Remove every case from the page, close an open detail and say why.
    function revoked() {
      clearPages()
      selected.value = ctx.ticketId
      changed = false
      if (ctx.ticketId) return
      error.value = '無法存取案件或權限已變更，已清除內容。'
      nextTick(() => alert.value?.focus())
    }
    function toggleQueue() {
      queue.value = !queue.value
      refresh()
    }
    function search() {
      if (busy.value) return
      applied = { ...filters }
      pages.value.clear()
      load(pages.value.first)
    }
    // Pointer shortcut for the whole row. The case button stays the only
    // control for keyboards and assistive technology.
    function openRow(ticketId: string, event: MouseEvent) {
      const at = event.target as HTMLElement
      if (busy.value || at.closest('button, select, a, input, dialog') || getSelection()?.toString()) return
      open(ticketId, (event.currentTarget as HTMLElement).querySelector<HTMLElement>('[data-ticket]')!)
    }
    function open(ticketId: string, from: HTMLElement) {
      movement.notice.value = ''
      trigger = from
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
        ctx.desk.position = { key, queue: queue.value, path: pages.value.path(), filters: applied, board: board.value, y, ticketId: selected.value! }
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
      if (!locked.value && e.key === 'Escape' && ctx.ticketId && mode.value === '單頁' && !document.querySelector('dialog[open]')) back()
    }
    onMounted(() => {
      if (!ctx.ticketId) load(() => pages.value.load(restore?.path ?? []), true)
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
        h('div', { class: 'segments', role: 'group', 'aria-label': '檢視方式' }, ['清單', '看板'].map((label, i) => h('button', {
          type: 'button', 'aria-pressed': board.value === !!i, onClick: () => { board.value = !!i },
        }, label))),
      ])
    }
    function row(t: Row) {
      const card = board.value ? movement.card(t, busy.value) : undefined
      return h('article', { key: t.ticketId, class: 'ticket panel', ...card?.drag,
        onClick: board.value ? undefined : (e: MouseEvent) => openRow(t.ticketId, e) }, [
        h('div', [
          h('button', { class: 'ticket-link', 'data-ticket': t.ticketId, disabled: busy.value,
            onClick: (e: MouseEvent) => open(t.ticketId, e.currentTarget as HTMLElement) },
          [t.unread && unread(), t.displayKey, h('strong', t.summary)]),
          !!t.attachmentCount && h(Album, { ctx, ticketId: t.ticketId, compact: true, onDenied: revoked }),
        ]),
        h('span', { class: 'tag' }, status(t)),
        h('span', sources[t.sourceKind]), h('small', time(t.updatedAt)), card?.control,
      ])
    }
    function decision(d: Decision) {
      return h('article', { class: 'panel stack decision', key: d.ticketId }, [
        h('div', { class: 'row' }, [
          h('span', { class: 'tag' }, { todo: '追蹤', handover: '人工介入', review: '審查' }[d.kind]),
          h('strong', d.reason),
        ]),
        h('button', { class: 'ticket-link', 'data-ticket': d.ticketId, disabled: busy.value,
          onClick: (e: MouseEvent) => open(d.ticketId, e.currentTarget as HTMLElement) }, [h('strong', d.background)]),
        h('p', 'AI 建議 · ' + d.suggestion),
        h('p', '風險 · ' + d.risk),
        h('p', '決策影響 · ' + d.impact),
      ])
    }
    function pagination(top: boolean) {
      const { number, hasNext, rows } = pages.value
      if (number.value === 1 && !hasNext.value) return
      return h('div', { class: 'row pager' }, [
        top && h('strong', { ref: summary, tabindex: -1, class: 'grow page-summary', 'aria-live': 'polite' },
          '第 ' + number.value + ' 頁 · 本頁 ' + rows.value.length + ' 筆' + (!queue.value && board.value ? ' · 各欄僅計本頁' : '')),
        number.value > 1 && button('上一頁', () => load(pages.value.previous), false, busy.value),
        hasNext.value && button('下一頁', () => load(pages.value.next), false, busy.value),
      ])
    }
    return () => h('div', { class: 'stack desk' }, [
      !ctx.ticketId && [
        hasQueue && h('div', { class: 'row' }, [
          ctx.page !== 'reviews' && button(queue.value
            ? ctx.page === 'todo' ? '篩選指派給我的工單' : '篩選等待接手的工單'
            : '返回決策佇列', toggleQueue, false, busy.value),
          queue.value && button('重新整理', () => load(pending.first), false, busy.value),
        ]),
        !queue.value && h('fieldset', { disabled: busy.value }, [toolbar()]),
        movement.notice.value && h('div', { role: 'status', class: 'notice' }, movement.notice.value),
        movement.drawer(),
        error.value && h('div', { class: 'notice', role: 'alert', ref: alert, tabindex: -1 }, error.value),
        h('section', { ref: result, class: 'stack results', tabindex: -1, 'aria-label': '查詢結果', 'aria-busy': busy.value }, [
          pagination(true),
          busy.value && h('span', { role: 'status' }, '載入中…'),
          !pages.value.rows.value.length ? !busy.value && !error.value && h('p', { class: 'panel' }, '本頁沒有符合條件的案件。')
            : queue.value ? pending.rows.value.map(decision)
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
          !!pages.value.rows.value.length && pagination(false),
        ]),
      ],
      selected.value && h(Detail, { ctx, ticketId: selected.value, mode: mode.value, onBack: back, onSwitch: switchMode, onRead,
        onLocked: (value: boolean) => { locked.value = value },
        onDenied: revoked,
        onChanged: () => { changed = true } }),
    ])
  },
})
