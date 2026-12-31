import { decisionPanel, summaryLine } from './decision-panel.ts'
import { kinds } from './decision-data.ts'
import { options } from './decision-fields.ts'
import { failure } from './work-data.ts'
import { computed, defineComponent, h, nextTick, onMounted, onUnmounted, reactive, ref, type PropType } from 'vue'
import { useTicketPages } from '../ticket-pages.ts'
import { useBoard } from './board.ts'
import { ApiError } from './api.ts'
import { Album } from './album.ts'
import { badge, button, mark, select, status } from './controls.ts'
import { decisions, type Decision, initialFilters, tickets, type Filters, type DeskRow, type Row } from './desk-data.ts'
import { queues } from './routes.ts'
import { Detail } from './detail.ts'
import { iconButton, viewSwitch } from './layout.ts'
import { layoutSwitch, publicRow, sources, ticketBoard, ticketCard, ticketList, ticketRow } from './ticket-view.ts'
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
    const list = useTicketPages<DeskRow>(cursor => tickets(ctx, applied, cursor))
    const all = ref(false), sort = ref('urgency'), category = ref(''), layout = ref('split')
    const pending = useTicketPages(cursor => decisions(ctx, cursor, sort.value, category.value, all.value))
    const panel = decisionPanel(ctx, ctx.signal, e => {
      clearPages()
      error.value = failure(e)
      nextTick(() => alert.value?.focus())
    }, message => {
      movement.notice.value = message
      pending.clear()
      load(pending.first, false, undefined, true)
    })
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

    async function load(action: () => Promise<void>, initial = false, focusId?: string, recorded = false) {
      if (busy.value || panel.saving.value && !recorded) return
      panel.clear()
      if (!focusId && !recorded) movement.notice.value = ''
      busy.value = true
      error.value = ''
      try {
        await action()
        if (queue.value && !ctx.signal.aborted) {
          const first = pending.rows.value.find(row => row.decision)
          if (first?.decision && layout.value === 'split') panel.open(first.ticketId, first.decision, false)
        }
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
      panel.clear()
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
    function open(ticketId: string, from: HTMLElement) {
      panel.clear()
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
    onUnmounted(() => { panel.clear(); window.removeEventListener('keydown', escape) })

    function toolbar() {
      return h('form', { class: 'ds-toolbar', onSubmit(e: Event) { e.preventDefault(); search() } }, [
        layoutSwitch(board.value, value => { board.value = value }),
        h('div', { class: 'ds-toolbar-end' }, [
          h('input', { type: 'search', 'aria-label': '搜尋', placeholder: '搜尋單號或標題', value: filters.keyword,
            onInput: (e: Event) => { filters.keyword = (e.target as HTMLInputElement).value } }),
          select('來源', filters.source, [{ value: '', label: '所有來源' },
            ...Object.entries(sources).map(([value, label]) => ({ value, label }))],
            v => { filters.source = v as Filters['source']; search() }),
          select('進度', filters.progress, [{ value: '', label: '全部進度' },
            ...progress.map(value => ({ value, label: status({ progress: value, control: 'active' }) }))],
            v => { filters.progress = v as Filters['progress']; search() }),
          ctx.page === 'tickets' && select('重大、期限或優先度', filters.urgency, [
            { value: '', label: '不限急迫度' }, { value: 'criticalOrOverdue', label: '重大（S1）或逾期' },
            { value: 'overdue', label: '已逾期' }, 'P0', 'P1'],
            v => { filters.urgency = v as Filters['urgency']; search() }),
          h('label', { class: 'ds-check' }, [h('input', { type: 'checkbox', checked: filters.unread, onChange(e: Event) {
            filters.unread = (e.target as HTMLInputElement).checked
            search()
          } }), '只看未讀']),
          iconButton('refresh', '重新整理', search),
          h('button', { class: 'primary' }, '查詢'),
        ]),
      ])
    }
    const album = (t: Row) => !!t.attachmentCount && h(Album, { ctx, ticketId: t.ticketId, compact: true, onDenied: revoked })
    const projected = (t: Exclude<DeskRow, Row>) => publicRow(t, board.value, {
      open: from => open(t.ticketId, from), disabled: busy.value,
    })
    const row = (t: DeskRow) => 'publicProgress' in t ? projected(t) : ticketRow(t, { open: from => open(t.ticketId, from), disabled: busy.value, extra: album(t) })
    function card(t: DeskRow) {
      if ('publicProgress' in t) return projected(t)
      const { drag, control } = movement.card(t, busy.value)
      return ticketCard(t, { open: from => open(t.ticketId, from), disabled: busy.value, extra: album(t), attrs: drag, control })
    }
    function decision(d: Decision) {
      const s = d.decision
      if (s) {
        const active = panel.selected.value === s.ref.decisionId
        return h('article', { class: 'ds-panel stack decision', key: s.ref.decisionId }, [
          h('button', { type: 'button', class: 'ticket-link', 'data-ticket': d.ticketId, 'aria-pressed': active, disabled: busy.value || panel.saving.value,
            onClick: () => panel.open(d.ticketId, s) }, d.reason),
          h('p', d.background), h('p', '建議 · ' + d.suggestion), h('p', '影響 · ' + d.impact),
          h('p', '風險 · ' + d.risk), ...summaryLine(s),
          active && panel.canOpenTicket() && h('button', { type: 'button', disabled: panel.saving.value,
            onClick: (e: MouseEvent) => open(d.ticketId, e.currentTarget as HTMLElement) }, '查看原單'),
          active && layout.value === 'list' && panel.render(),
        ])
      }
      return h('article', { class: 'ds-panel stack decision', key: d.ticketId }, [
        h('div', { class: 'row' }, [
          badge({ todo: mark('clock', '追蹤'), handover: mark('person', '人工介入', 'warning'), review: mark('review', '審查', 'accent') }[d.kind]),
          h('strong', d.reason),
        ]),
        h('button', { class: 'ticket-link', 'data-ticket': d.ticketId, disabled: busy.value || panel.saving.value,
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
        hasQueue && h('div', { class: 'ds-toolbar' }, [
          ctx.page !== 'reviews' && button(queue.value
            ? ctx.page === 'todo' ? '篩選指派給我的工單' : '篩選等待接手的工單'
            : '返回決策佇列', toggleQueue, false, busy.value || panel.saving.value),
          queue.value && h('fieldset', { class: 'ds-toolbar-end', disabled: busy.value || panel.saving.value }, [
            h('strong', '人工決策中心 · ' + ctx.workspace.name),
            viewSwitch('決策檢視', [{ key: 'split', label: '並排', icon: 'review' }, { key: 'list', label: '清單', icon: 'list' }],
              layout.value, v => { layout.value = v }),
            select('決策範圍', all.value ? 'all' : 'queue', options({ queue: '目前佇列', all: '本區全部授權決策' }),
              v => { all.value = v === 'all'; pending.clear(); load(pending.first) }),
            select('決策類別', category.value, [{ value: '', label: '全部決策' }, ...options(kinds)],
              v => { category.value = v; pending.clear(); load(pending.first) }),
            select('決策排序', sort.value, options({ workspace: '工作區', urgency: '急迫度', waiting: '等待時間', blocked: '受阻項目數' }),
              v => { sort.value = v; pending.clear(); load(pending.first) }),
            iconButton('refresh', '重新整理', () => load(pending.first), busy.value),
          ]),
        ]),
        !queue.value && h('fieldset', { disabled: busy.value }, [toolbar()]),
        movement.notice.value && h('div', { role: 'status', class: 'notice' }, movement.notice.value),
        movement.drawer(),
        error.value && h('div', { class: 'notice', role: 'alert', ref: alert, tabindex: -1 }, error.value),
        h('section', { ref: result, class: 'stack results', tabindex: -1, 'aria-label': '查詢結果', 'aria-busy': busy.value }, [
          pagination(true),
          busy.value && h('span', { role: 'status' }, '載入中…'),
          !pages.value.rows.value.length ? !busy.value && !error.value && h('p', { class: 'ds-empty' }, '本頁沒有符合條件的案件。')
            : queue.value ? h('div', { class: layout.value === 'split' && panel.selected.value ? 'ds-grid decision-split' : '' }, [
              h('div', { class: 'stack' }, pending.rows.value.map(decision)),
              layout.value === 'split' && panel.selected.value && h('aside', { class: 'ds-panel' }, [panel.render()]),
            ])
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
