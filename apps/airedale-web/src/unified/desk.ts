import { computed, defineComponent, h, nextTick, onMounted, onUnmounted, reactive, ref, type PropType } from 'vue'
import { useTicketPages } from '../ticket-pages.ts'
import { useBoard } from './board.ts'
import { ApiError } from './api.ts'
import { Album } from './album.ts'
import { badge, button, mark, select, status } from './controls.ts'
import { decisions, type Decision, initialFilters, tickets, type Filters, type Row } from './desk-data.ts'
import { queues } from './routes.ts'
import { Detail } from './detail.ts'
import { iconButton } from './layout.ts'
import { layoutSwitch, sources, ticketBoard, ticketCard, ticketList, ticketRow } from './ticket-view.ts'
import type { PageContext } from './views.ts'
import './desk.css'
import { copy, modes } from '../locales/desk.ts'
import { common } from '../locales/common.ts'
import { note } from '../locale.ts'

type Mode = keyof typeof modes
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
    const mode = ref<Mode>('page')
    const selected = ref(ctx.ticketId)
    const busy = ref(false)
    const error = note()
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
        else error.value = () => copy.loadFailed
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
      error.value = () => copy.denied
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
    function open(ticketId: string, from: HTMLElement) {
      movement.notice.value = ''
      trigger = from
      y = window.scrollY
      mode.value = 'split'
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
      if (next === 'page' && !ctx.ticketId) {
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
      if (!locked.value && e.key === 'Escape' && ctx.ticketId && mode.value === 'page' && !document.querySelector('dialog[open]')) back()
    }
    onMounted(() => {
      if (!ctx.ticketId) load(() => pages.value.load(restore?.path ?? []), true)
      window.addEventListener('keydown', escape)
    })
    onUnmounted(() => window.removeEventListener('keydown', escape))

    function toolbar() {
      return h('form', { class: 'ds-toolbar', onSubmit(e: Event) { e.preventDefault(); search() } }, [
        layoutSwitch(board.value, value => { board.value = value }),
        h('div', { class: 'ds-toolbar-end' }, [
          h('input', { type: 'search', 'aria-label': common.search, placeholder: copy.searchHint, value: filters.keyword,
            onInput: (e: Event) => { filters.keyword = (e.target as HTMLInputElement).value } }),
          select(common.source, filters.source, [{ value: '', label: copy.allSources },
            ...Object.entries(sources).map(([value, label]) => ({ value, label }))],
            v => { filters.source = v as Filters['source']; search() }),
          select(copy.progress, filters.progress, [{ value: '', label: copy.allProgress },
            ...progress.map(value => ({ value, label: status({ progress: value, control: 'active' }) }))],
            v => { filters.progress = v as Filters['progress']; search() }),
          ctx.page === 'tickets' && select(copy.urgency, filters.urgency, [
            { value: '', label: copy.anyUrgency }, { value: 'criticalOrOverdue', label: copy.criticalOrOverdue },
            { value: 'overdue', label: copy.overdue }, 'P0', 'P1'],
            v => { filters.urgency = v as Filters['urgency']; search() }),
          h('label', { class: 'ds-check' }, [h('input', { type: 'checkbox', checked: filters.unread, onChange(e: Event) {
            filters.unread = (e.target as HTMLInputElement).checked
            search()
          } }), copy.unreadOnly]),
          iconButton('refresh', copy.refresh, search),
          h('button', { class: 'primary' }, copy.query),
        ]),
      ])
    }
    const album = (t: Row) => !!t.attachmentCount && h(Album, { ctx, ticketId: t.ticketId, compact: true, onDenied: revoked })
    const row = (t: Row) => ticketRow(t, { open: from => open(t.ticketId, from), disabled: busy.value, extra: album(t) })
    function card(t: Row) {
      const { drag, control } = movement.card(t, busy.value)
      return ticketCard(t, { open: from => open(t.ticketId, from), disabled: busy.value, extra: album(t), attrs: drag, control })
    }
    function decision(d: Decision) {
      return h('article', { class: 'ds-panel stack decision', key: d.ticketId }, [
        h('div', { class: 'row' }, [
          badge({ todo: mark('clock', copy.follow), handover: mark('person', copy.handover, 'warning'), review: mark('review', copy.review, 'accent') }[d.kind]),
          h('strong', d.reason),
        ]),
        h('button', { class: 'ticket-link', 'data-ticket': d.ticketId, disabled: busy.value,
          onClick: (e: MouseEvent) => open(d.ticketId, e.currentTarget as HTMLElement) }, [h('strong', d.background)]),
        h('p', copy.suggestion(d.suggestion)),
        h('p', copy.risk(d.risk)),
        h('p', copy.impact(d.impact)),
      ])
    }
    function pagination(top: boolean) {
      const { number, hasNext, rows } = pages.value
      if (number.value === 1 && !hasNext.value) return
      return h('div', { class: 'row pager' }, [
        top && h('strong', { ref: summary, tabindex: -1, class: 'grow page-summary', 'aria-live': 'polite' },
          copy.pageInfo(number.value, rows.value.length) + (!queue.value && board.value ? ' · ' + copy.lanesInfo : '')),
        number.value > 1 && button(common.previousPage, () => load(pages.value.previous), false, busy.value),
        hasNext.value && button(common.nextPage, () => load(pages.value.next), false, busy.value),
      ])
    }
    return () => h('div', { class: 'stack desk' }, [
      !ctx.ticketId && [
        hasQueue && h('div', { class: 'ds-toolbar' }, [
          ctx.page !== 'reviews' && button(queue.value
            ? ctx.page === 'todo' ? copy.filterMine : copy.filterWaiting
            : copy.backToQueue, toggleQueue, false, busy.value),
          queue.value && h('div', { class: 'ds-toolbar-end' }, [
            iconButton('refresh', copy.refresh, () => load(pending.first), busy.value),
          ]),
        ]),
        !queue.value && h('fieldset', { disabled: busy.value }, [toolbar()]),
        movement.notice.value && h('div', { role: 'status', class: 'notice' }, movement.notice.value),
        movement.drawer(),
        error.value && h('div', { class: 'notice', role: 'alert', ref: alert, tabindex: -1 }, error.value),
        h('section', { ref: result, class: 'stack results', tabindex: -1, 'aria-label': copy.results, 'aria-busy': busy.value }, [
          pagination(true),
          busy.value && h('span', { role: 'status' }, copy.loading),
          !pages.value.rows.value.length ? !busy.value && !error.value && h('p', { class: 'ds-empty' }, copy.empty)
            : queue.value ? pending.rows.value.map(decision)
            : board.value ? ticketBoard(rows.value, card, i => movement.target(i, busy.value))
            : ticketList(rows.value.map(row)),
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
