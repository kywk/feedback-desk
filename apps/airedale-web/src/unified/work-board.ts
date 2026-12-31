import { list, note, numbers, type Text } from '../locale.ts'
import { hub } from '../locales/hub.ts'
import { copy } from '../locales/sdlc-work.ts'
import { type VNodeChild, computed, defineComponent, h, nextTick, onBeforeUnmount, onMounted, ref, shallowReactive, shallowRef, type PropType } from 'vue'
import { ApiError } from './api.ts'
import { button, select, time } from './controls.ts'
import { icon } from './icons.ts'
import { iconButton, searchDraft, viewSwitch } from './layout.ts'
import { actions, failure, readBoard, readCard, sameTicket, sameVersion, type Board, type BoardCard, type Item } from './work-data.ts'
import { healthClock, healthSummary } from './node-health.ts'
import { groupBoard, type GroupMode } from './work-groups.ts'
import { alerts, dependencies, editor, evidence, state } from './work-content.ts'
import type { PageContext } from './views.ts'
import './work.css'

const densities = ['onDemand', 'compact', 'summary'] as const
const filters = () => (['all', 'requires_me', 'mine', 'exception'] as const).map(key => ({ key, label: copy[key] }))
const modes = () => (['details', 'panel', 'page'] as const).map(key => ({ key, label: copy[key] }))
const number = numbers()
type Entry = { source?: Item; dirty?: boolean; controller: AbortController; item?: Item; edit?: ReturnType<typeof editor> }
type Lane = Board['columns'][number]

export const WorkBoard = defineComponent({
  props: { ctx: { type: Object as PropType<PageContext>, required: true } },
  setup({ ctx }) {
    const pref = 'airedale.density.' + ctx.principal.userId + '.' + ctx.workspace.workspaceId
    const density = ref<string>(densities[0])
    try {
      const saved = window.localStorage.getItem(pref)
      density.value = densities.find(key => key === saved || copy.matchesDensity(key, saved)) ?? densities[0]
    } catch { /* Storage is optional. */ }
    const filter = ref(ctx.filter || 'all'), search = searchDraft(), applied = ref('')
    const board = shallowRef<Board>()
    const view = ref<'board' | 'list'>('board')
    const strict = computed(() => filter.value === 'requires_me')
    const generalGroup = ref<GroupMode>('node'), personalGroup = ref<GroupMode>('flat')
    const grouping = computed(() => strict.value ? personalGroup.value : generalGroup.value)
    const collapsed = shallowReactive(new Set<string>())
    const groups = computed(() => board.value ? groupBoard(board.value, grouping.value, strict.value) : [])
    const lanes = computed(() => {
      const index = new Map<string, Lane>()
      for (const lane of board.value?.columns ?? [])
        for (const item of lane.cards) index.set(item.current.workItemId, lane)
      return index
    })
    const now = ref(Date.now())
    const observed = healthClock(() => board.value?.columns.flatMap(c => c.health ?? []) ?? [], async () => {
      const signal = AbortSignal.any([ctx.signal, cycle.signal])
      try {
        const data = await readBoard(ctx, filter.value, applied.value, signal)
        signal.throwIfAborted()
        if (expanded.size || detail.value) {
          const cards = new Map(data.columns.flatMap(c => c.cards.map(item => [item.current.workItemId, item] as const)))
          for (const entry of [...expanded.values(), detail.value]) {
            const item = entry?.item ?? entry?.source
            if (!item) continue
            const fresh = cards.get(item.current.workItemId)
            if (!fresh || !sameTicket(fresh.ticket, item.ticket) || !sameVersion(fresh.current, item.current))
              throw new ApiError(412)
          }
        }
        board.value = data
        error.value = ''
      } catch (e) {
        if (signal.aborted) return
        if (e instanceof ApiError && e.status < 500) failed(e)
        else error.value = () => hub.failed
      }
    })
    const expanded = shallowReactive(new Map<string, Entry>())
    const detail = shallowRef<Entry>()
    const mode = ref(ctx.workItemId ? 'page' : 'details')
    const drag = shallowRef<Item>()
    const notice = note(), error = note()
    const heading = ref<HTMLElement>()
    const receiptTicket = ref('')
    const loading = ref(false)
    let cycle = new AbortController()
    let trigger: HTMLElement | null = null
    function clear() {
      cycle.abort()
      board.value = detail.value = drag.value = undefined
      expanded.clear()
      collapsed.clear()
      trigger = null
      loading.value = false
      receiptTicket.value = ''
      notice.value = ''
    }
    function revoke() {
      search.clear()
      applied.value = ''
      clear()
    }
    function failed(e: unknown) {
      if (ctx.origin && e instanceof ApiError && [403, 404, 412].includes(e.status)) {
        revoke()
        return ctx.origin.back()
      }
      if (e instanceof ApiError && [401, 403, 404].includes(e.status)) revoke()
      else clear()
      error.value = () => failure(e)
      nextTick(() => heading.value?.focus())
    }
    function canDiscard(entries: Entry[]) {
      return !entries.some(entry => entry.edit?.busy.value) &&
        (!entries.some(entry => entry.dirty) || window.confirm(copy.discard))
    }
    const editorContext: PageContext = {
      ...ctx,
      go(...args) {
        const entries = [...expanded.values()]
        if (detail.value) entries.push(detail.value)
        if (canDiscard(entries)) ctx.go(...args)
      },
    }
    function close() {
      if (detail.value && !canDiscard([detail.value])) return
      if (ctx.origin) return ctx.origin.back()
      if (ctx.workItemId) return ctx.go('board', filter.value)
      detail.value?.controller.abort()
      detail.value = undefined
      nextTick(() => trigger?.focus())
    }
    async function open(key: string, inline = false, card?: Item, target?: { nodeId: string } | { decisionId: string }) {
      if (ctx.signal.aborted || cycle.signal.aborted) return
      const previous = expanded.get(key)
      if (previous && !canDiscard([previous])) return
      const controller = new AbortController()
      const signal = AbortSignal.any([ctx.signal, cycle.signal, controller.signal])
      const set = (entry: Entry) => { if (inline) expanded.set(key, entry); else detail.value = entry }
      if (!inline) {
        detail.value?.controller.abort()
        trigger = globalThis.document?.activeElement as HTMLElement
        if (!ctx.workItemId) mode.value = 'details'
      }
      previous?.controller.abort()
      expanded.delete(key)
      if (inline && previous) return
      set({ controller, source: card })
      try {
        const snapshot = await readCard(ctx, key, signal, card)
        signal.throwIfAborted()
        if (ctx.origin && (snapshot.item.current.visit.visitId !== ctx.origin.visitId ||
          snapshot.item.ticket.ticketId !== ctx.origin.ticketId)) throw new ApiError(412)
        const edit = editor(editorContext, snapshot, signal, () => load(() => copy.recorded), e => {
          failed(e)
          if (!(e instanceof ApiError) || e.status >= 500) receiptTicket.value = snapshot.item.ticket.ticketId
        }, target && 'nodeId' in target ? target.nodeId : undefined)
        set({ controller, edit, item: snapshot.item })
        if (target && 'decisionId' in target) await edit.openDecision(target.decisionId)
      } catch (e) { if (!signal.aborted) failed(e) }
    }
    function query(scope = filter.value, reset = false) {
      if (!canDiscard([...expanded.values()])) return
      filter.value = scope
      if (reset) search.clear()
      applied.value = search.value.trim()
      return load()
    }
    async function load(message: Text = '') {
      clear()
      if (ctx.signal.aborted) return
      cycle = new AbortController()
      const signal = AbortSignal.any([ctx.signal, cycle.signal])
      error.value = ''
      loading.value = true
      try {
        if (ctx.workItemId) await open(ctx.workItemId, false, undefined,
          ctx.origin?.decisionId ? { decisionId: ctx.origin.decisionId } : undefined)
        else {
          const data = await readBoard(ctx, filter.value, applied.value, signal)
          signal.throwIfAborted()
          now.value = Date.now()
          board.value = data
        }
        if (!signal.aborted) notice.value = message
      } catch (e) { if (!signal.aborted) failed(e) }
      finally { if (!signal.aborted) loading.value = false }
    }
    ctx.signal.addEventListener('abort', revoke, { once: true })
    let clock: ReturnType<typeof setInterval>
    onMounted(() => {
      if (!ctx.workItemId) clock = setInterval(() => { now.value = Date.now() }, 60_000)
      return load()
    })
    onBeforeUnmount(() => { clearInterval(clock); ctx.signal.removeEventListener('abort', revoke); clear() })

    function toolbar() {
      return h('form', { class: 'ds-toolbar', onSubmit(e: Event) { e.preventDefault(); query() } }, [
        viewSwitch<'board' | 'list'>(copy.view, [
          { key: 'board', label: copy.board, icon: 'board' }, { key: 'list', label: copy.list, icon: 'list' },
        ], view.value, value => { view.value = value; drag.value = undefined }),
        viewSwitch(copy.filters, filters(), filter.value, value => query(value)),
        h('div', { class: 'ds-toolbar-end' }, [
          view.value === 'list' && select(copy.group, grouping.value,
            Object.entries(copy.grouping).map(([value, label]) => ({ value, label })),
            value => { (strict.value ? personalGroup : generalGroup).value = value as GroupMode }),
          select(copy.density, density.value, densities.map(value => ({ value, label: copy[value] })), value => {
            density.value = value
            try { window.localStorage.setItem(pref, value) } catch { /* Only keep this session. */ }
          }),
          search.input(copy.searchHint),
          h('button', { type: 'submit' }, copy.search), iconButton('refresh', copy.refresh, () => query()),
        ]),
      ])
    }
    function next(item: Item) {
      return [h('p', copy.waiting(item.waitingFor || item.waitingReason || item.assignee || copy.unspecified)),
        item.waitingFor && item.waitingReason && h('p', item.waitingReason), h('p', copy.next(item.nextStep))]
    }
    function dwell(item: Item) {
      const at = item.current.visit.enteredAt
      const minutes = Math.floor((now.value - Date.parse(at)) / 60_000)
      return h('time', { datetime: at, title: time(at) }, minutes >= 0 ? copy.dwell(minutes) : copy.unknownDwell)
    }
    function identity(item: Item) {
      return h('small', { class: 'work-id', title: item.current.workItemId }, item.current.workItemId)
    }
    function responsibility(card: BoardCard) {
      const r = card.responsibility
      if (!r) return
      const since = r.waitingSince
      return h('div', { class: 'row work-duty' }, [
        button(copy.duty[r.kind], () => open(card.current.workItemId, false, card,
          r.target === 'decision' ? r : undefined)),
        r.target === 'decision' && h('small', copy.decisionCount(r.decisionCount)),
        since
          ? h('time', { datetime: since, title: time(since) }, copy.waitDuration(Math.max(0, Math.floor((now.value - Date.parse(since)) / 60_000))))
          : h('small', copy.unknownWait),
      ])
    }
    function card(source: BoardCard) {
      const key = source.current.workItemId
      const entry = expanded.get(key)
      const item = entry?.item ?? source
      const movable = actions(item, ctx.workspace.roles).includes('transition') && !entry
      const show = () => open(key, false, item)
      return h('li', { key, class: 'ds-card', draggable: movable, 'data-dragging': drag.value === item || undefined,
        onDragstart(e: DragEvent) {
          if (!movable || e.currentTarget !== e.target || !e.dataTransfer) return
          drag.value = item
          e.dataTransfer.setData('application/x-work-item', 'move')
          e.dataTransfer.effectAllowed = 'move'
        }, onDragend() { drag.value = undefined } }, [
        h('div', { class: 'ds-card-top' }, [
          h('span', { class: 'ds-card-key' }, item.displayKey + ' · ' + item.priority),
          h('div', { class: 'ds-card-actions' }, [iconButton('more', copy.openDetails(item.displayKey), show, false, 'ds-icon-button')]),
        ]),
        identity(item),
        h('small', { title: item.ticket.workflowVersionId }, copy.workflowVersion(item.ticket.workflowVersionId.slice(-8))),
        h('button', { class: 'ds-card-title', onClick: show }, item.title),
        density.value === 'summary' || entry ? [h('p', item.summary), ...next(item)]
          : h('p', { class: 'ds-card-note', title: copy.next(item.nextStep) }, [h('span', copy.next(item.nextStep))]),
        density.value !== 'summary' && !entry && (item.waitingReason || item.waitingFor) &&
          h('small', copy.waiting(item.waitingFor || item.waitingReason || copy.unspecified)),
        h('footer', { class: 'ds-card-meta' }, [
          h('div', { class: 'ds-card-status' }, [state(item), ...alerts(item)]),
          h('span', item.assignee || copy.unassigned), dwell(item),
        ]),
        responsibility(source), itemActions(item, entry, movable), inlineContent(entry),
      ])
    }
    function itemActions(item: Item, entry: Entry | undefined, movable: boolean) {
      const key = item.current.workItemId
      return h('div', { class: 'row work-actions' }, [
        (density.value === 'onDemand' || !!entry) && h('button', { 'aria-expanded': !!entry,
          onClick: () => open(key, true, item) }, entry ? copy.collapse : copy.expand),
        movable && button(copy.transition, () => open(key, false, item, { nodeId: item.nextSteps[0].targetNodeId })),
      ])
    }
    function inlineContent(entry?: Entry) {
      if (!entry) return
      if (!entry.item) return h('p', { role: 'status' }, copy.reading)
      const item = entry.item
      return h('div', { class: 'stack', onInput: () => { entry.dirty = true } }, [
        dependencies(editorContext, item), ...evidence(item, 'runs'), ...evidence(item, 'results'),
        entry.edit?.controls(), button(copy.ticket, () => editorContext.go('tickets', undefined, item.ticket.ticketId)),
      ])
    }
    function health(lane: Lane, version?: string) {
      return lane.health?.filter(row => !version || row.workflowVersionId === version).map(row =>
        healthSummary(row, observed.value, () => {
          if (canDiscard([...expanded.values()])) ctx.traceNode?.({
            workspaceId: ctx.workspace.workspaceId, nodeId: lane.nodeId, workflowVersionId: row.workflowVersionId,
          })
        }))
    }
    function listRow(card: BoardCard) {
      const key = card.current.workItemId
      const column = lanes.value.get(key)!
      const entry = expanded.get(key)
      const item = entry?.item ?? card
      const waiting = item.waitingFor || item.waitingReason
      const cells: VNodeChild[] = [
        [
          h('small', item.displayKey + ' · ' + item.priority),
          h('button', { type: 'button', class: 'work-title', onClick: () => open(key, false, item) }, item.title),
          identity(item),
          (density.value === 'summary' || entry) && h('p', item.summary),
        ],
        [
          column.name,
          h('small', { class: 'work-id' }, column.nodeId),
          h('small', { title: item.ticket.workflowVersionId }, column.legacy
            ? copy.legacy(item.ticket.workflowVersionId) : copy.workflowVersion(item.ticket.workflowVersionId.slice(-8))),
          grouping.value !== 'node' && health(column, item.ticket.workflowVersionId),
        ],
        h('div', { class: 'row' }, [state(item), ...alerts(item)]),
        item.assignee || copy.unassigned,
        [item.nextStep, responsibility(card), waiting && h('small', { class: 'work-wait' }, copy.waiting(waiting))],
        dwell(item),
        itemActions(item, entry, !entry && actions(item, ctx.workspace.roles).includes('transition')),
      ]
      return h('tbody', { key }, [
        h('tr', cells.map((cell, i) => h('td', [
          h('small', { class: 'work-label', 'aria-hidden': true }, copy.columns[i]), cell,
        ]))),
        entry && h('tr', [h('td', { colspan: cells.length }, [inlineContent(entry)])]),
      ])
    }
    function groupSection(group: ReturnType<typeof groupBoard>[number]) {
      const { items, value, lane } = group
      const key = grouping.value + ':' + group.key
      const folded = collapsed.has(key)
      const label = grouping.value === 'state' && items.length ? state(items[0]) : value || copy.unassigned
      return h('section', { key, class: 'work-group' }, [
        grouping.value !== 'flat' && h('h2', [
          h('button', { type: 'button', 'aria-expanded': !folded,
            onClick: () => { if (folded) collapsed.delete(key); else collapsed.add(key) } }, [
            h('span', { 'aria-hidden': true }, folded ? '▸' : '▾'), label, h('small', copy.groupSize(items.length)),
            lane && h('small', lane.processorName + ' · ' + lane.nodeId),
            lane?.legacy && h('small', copy.legacy(list(lane.versionIds))),
          ]),
        ]),
        lane && health(lane),
        !folded && (items.length ? h('table', [
          h('thead', [h('tr', copy.columns.map(name => h('th', { scope: 'col' }, name)))]),
          ...items.map(listRow),
        ]) : h('p', { class: 'ds-empty' }, copy.empty)),
      ])
    }
    function lane(column: Lane) {
      const item = drag.value
      const drop = item && column.versionIds.includes(item.ticket.workflowVersionId)
        && item.nextSteps.some(s => s.targetNodeId === column.nodeId)
      return h('section', {
        key: JSON.stringify([column.nodeId, column.versionIds]),
        class: ['ds-lane', { 'work-empty': !column.health && !column.legacy && !column.count && (filter.value !== 'all' || applied.value) }],
        'aria-label': column.name, 'data-ink': column.processor === 'ai' ? 'blue' : 'amber',
        ...drop && { 'data-drop': '', onDragover: (e: DragEvent) => e.preventDefault(), onDrop(e: DragEvent) {
          e.preventDefault()
          drag.value = undefined
          if (e.dataTransfer?.getData('application/x-work-item') === 'move')
            open(item.current.workItemId, false, item, { nodeId: column.nodeId })
        } } }, [
        h('header', { class: 'ds-lane-head' }, [
          h('div', { class: 'ds-lane-title' }, [h('h2', column.name), h('span', { class: 'ds-lane-count' }, number(column.count))]),
          h('small', { class: 'row' }, [icon(column.processor === 'ai' ? 'spark' : 'person'),
            (column.processor === 'ai' ? copy.ai : copy.human) + ' · ' + column.processorName]),
          column.legacy && h('small', copy.legacy(list(column.versionIds))),
          health(column),
        ]),
        column.count ? h('ul', { class: 'ds-cards' }, column.cards.map(card)) : h('p', { class: 'ds-empty' }, copy.empty),
      ])
    }
    function dialog(entry: Entry) {
      const single = mode.value === 'page', item = entry.item
      return h(single ? 'section' : 'dialog', {
        class: ['ticket-detail', { floating: mode.value === 'panel' }], 'aria-label': single ? copy.itemPage : mode.value === 'panel' ? copy.itemPanel : copy.itemDetails,
        onVnodeMounted(node) {
          if (!single) (node.el as HTMLDialogElement).showModal()
          else (node.el as HTMLElement).querySelector?.('button')?.focus()
        },
        onCancel(e: Event) { e.preventDefault(); close() },
        onKeydown(e: KeyboardEvent) { if (single && e.key === 'Escape') close() },
      }, [h('div', { class: 'stack', onInput: () => { entry.dirty = true } }, [
        h('div', { class: 'ds-toolbar' }, [
          button(ctx.origin ? hub.back : view.value === 'list' ? copy.backList : copy.back, close, false, entry.edit?.busy.value),
          viewSwitch(copy.view, modes(), mode.value, v => { mode.value = v }),
        ]),
        item ? [
          h('h2', item.displayKey + ' · ' + item.title),
          h('div', { class: 'row' }, [state(item), ...alerts(item), item.assignee || copy.unassigned,
            button(copy.ticket, () => editorContext.go('tickets', undefined, item.ticket.ticketId))]),
          h('small', copy.visitInfo(item.ticket.workflowVersionId, item.current.visit.nodeId, item.current.visit.sequence)),
          ...next(item), entry.edit?.content(),
        ] : h('p', { role: 'status' }, copy.reading),
      ])])
    }
    return () => h('div', { class: 'stack desk work' }, [
      error.value && h('div', { role: 'alert', ref: heading, tabindex: -1, class: 'notice' }, [
        error.value,
        receiptTicket.value && button(copy.checkTicket, () => ctx.go('tickets', undefined, receiptTicket.value)),
        button(copy.reload, () => load()), ctx.workItemId && button(ctx.origin ? hub.back : copy.back, close),
      ]),
      notice.value && h('p', { role: 'status' }, notice.value),
      !ctx.workItemId && h('div', { class: 'stack', hidden: !!detail.value && mode.value === 'page' }, [
        toolbar(), loading.value && h('p', { role: 'status' }, copy.loading),
        board.value && [
          !board.value.columns.some(c => c.count) && h('div', { class: 'ds-empty', role: 'status' }, [
            h('p', copy.noMatches), (filter.value !== 'all' || applied.value) && button(copy.clearFilters, () => query('all', true)),
          ]),
          view.value === 'board' ? h('div', { class: 'ds-board' }, board.value.columns.map(lane))
            : h('div', { class: 'stack work-list' }, groups.value.map(groupSection)),
        ],
      ]),
      detail.value && dialog(detail.value),
    ])
  },
})
