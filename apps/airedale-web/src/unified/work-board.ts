import { defineComponent, h, nextTick, onBeforeUnmount, onMounted, ref, shallowReactive, shallowRef, type PropType } from 'vue'
import { ApiError } from './api.ts'
import { button, select, time } from './controls.ts'
import { icon } from './icons.ts'
import { iconButton, viewSwitch } from './layout.ts'
import { actions, failure, readBoard, readCard, type Board, type Item } from './work-data.ts'
import { alerts, dependencies, editor, evidence, state } from './work-content.ts'
import type { PageContext } from './views.ts'
import './work.css'

const densities = ['按需展開', '精簡', '摘要']
const filters = [{ key: 'all', label: '全部' }, { key: 'mine', label: '待我處理' }, { key: 'exception', label: '異常' }]
const modes = ['詳情', '面板', '單頁']
type Entry = { controller: AbortController; item?: Item; edit?: ReturnType<typeof editor> }
type Lane = Board['columns'][number]

export const WorkBoard = defineComponent({
  props: { ctx: { type: Object as PropType<PageContext>, required: true } },
  setup({ ctx }) {
    const pref = 'airedale.density.' + ctx.principal.userId + '.' + ctx.workspace.workspaceId
    const density = ref(densities[0])
    try {
      const saved = window.localStorage.getItem(pref)
      if (saved && densities.includes(saved)) density.value = saved
    } catch { /* Storage is optional. */ }
    const filter = ref(ctx.filter || 'all'), search = ref(''), applied = ref('')
    const board = shallowRef<Board>()
    const expanded = shallowReactive(new Map<string, Entry>())
    const detail = shallowRef<Entry>()
    const mode = ref(ctx.workItemId ? '單頁' : '詳情')
    const drag = shallowRef<Item>()
    const notice = ref(''), error = ref('')
    const heading = ref<HTMLElement>()
    const receiptTicket = ref('')
    const loading = ref(false)
    let cycle = new AbortController()
    let trigger: HTMLElement | null = null
    function clear() {
      cycle.abort()
      board.value = detail.value = drag.value = undefined
      expanded.clear()
      loading.value = false
      receiptTicket.value = ''
      notice.value = ''
    }
    function failed(e: unknown) {
      clear()
      error.value = failure(e)
      nextTick(() => heading.value?.focus())
    }
    function close() {
      if (detail.value?.edit?.busy.value) return
      if (ctx.workItemId) return ctx.go('board', filter.value)
      detail.value?.controller.abort()
      detail.value = undefined
      nextTick(() => trigger?.focus())
    }
    async function open(key: string, inline = false, card?: Item, target?: string) {
      if (ctx.signal.aborted || cycle.signal.aborted) return
      if (expanded.get(key)?.edit?.busy.value) return
      const controller = new AbortController()
      const signal = AbortSignal.any([ctx.signal, cycle.signal, controller.signal])
      const set = (entry: Entry) => { if (inline) expanded.set(key, entry); else detail.value = entry }
      if (!inline) {
        detail.value?.controller.abort()
        trigger = globalThis.document?.activeElement as HTMLElement
        if (!ctx.workItemId) mode.value = '詳情'
      }
      const previous = expanded.get(key)
      previous?.controller.abort()
      expanded.delete(key)
      if (inline && previous) return
      set({ controller })
      try {
        const snapshot = await readCard(ctx, key, signal, card)
        signal.throwIfAborted()
        const edit = editor(ctx, snapshot, signal, () => load('操作已記錄，已重新查詢。'), e => {
          failed(e)
          if (!(e instanceof ApiError) || e.status >= 500) receiptTicket.value = snapshot.item.ticket.ticketId
        }, target)
        set({ controller, edit, item: snapshot.item })
      } catch (e) { if (!signal.aborted) failed(e) }
    }
    async function load(message = '') {
      clear()
      if (ctx.signal.aborted) return
      cycle = new AbortController()
      const signal = AbortSignal.any([ctx.signal, cycle.signal])
      error.value = ''
      loading.value = true
      applied.value = search.value.trim()
      try {
        if (ctx.workItemId) await open(ctx.workItemId)
        else {
          const data = await readBoard(ctx, filter.value, applied.value, signal)
          signal.throwIfAborted()
          board.value = data
        }
        if (!signal.aborted) notice.value = message
      } catch (e) { if (!signal.aborted) failed(e) }
      finally { if (!signal.aborted) loading.value = false }
    }
    ctx.signal.addEventListener('abort', clear, { once: true })
    onMounted(() => load())
    onBeforeUnmount(() => { ctx.signal.removeEventListener('abort', clear); clear() })

    function toolbar() {
      return h('form', { class: 'ds-toolbar', onSubmit(e: Event) { e.preventDefault(); load() } }, [
        viewSwitch('快速篩選', filters, filter.value, value => { filter.value = value; load() }),
        h('div', { class: 'ds-toolbar-end' }, [
          select('卡片顯示', density.value, densities, value => {
            density.value = value
            try { window.localStorage.setItem(pref, value) } catch { /* Only keep this session. */ }
            expanded.forEach(entry => entry.controller.abort())
            expanded.clear()
          }),
          h('input', { type: 'search', placeholder: '搜尋代號、標題或處理者', 'aria-label': '搜尋代號、標題或處理者',
            value: search.value, onInput: (e: Event) => { search.value = (e.target as HTMLInputElement).value } }),
          h('button', { type: 'submit' }, '查詢'), iconButton('refresh', '重新整理', () => load()),
        ]),
      ])
    }
    function next(item: Item) {
      return [h('p', '目前等候 · ' + (item.waitingFor || item.waitingReason || item.assignee || '未指定')),
        item.waitingFor && item.waitingReason && h('p', item.waitingReason), h('p', '下一步 · ' + item.nextStep)]
    }
    function card(item: Item) {
      const key = item.current.workItemId
      const entry = expanded.get(key)
      item = entry?.item ?? item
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
          h('div', { class: 'ds-card-actions' }, [iconButton('more', '開啟 ' + item.displayKey + ' 詳情', show, false, 'ds-icon-button')]),
        ]),
        h('small', { title: item.ticket.workflowVersionId }, '流程版本 ' + item.ticket.workflowVersionId.slice(-8)),
        h('button', { class: 'ds-card-title', onClick: show }, item.title),
        density.value === '摘要' || entry ? [h('p', item.summary), ...next(item)]
          : h('p', { class: 'ds-card-note' }, [h('span', item.waitingReason || item.summary)]),
        h('footer', { class: 'ds-card-meta' }, [
          h('div', { class: 'ds-card-status' }, [state(item), ...alerts(item)]),
          h('span', item.assignee || '未指派'), h('time', { datetime: item.updatedAt }, time(item.updatedAt)),
        ]),
        h('div', { class: 'row work-actions' }, [
          density.value === '按需展開' && h('button', { 'aria-expanded': !!entry,
            onClick: () => open(key, true, item) }, entry ? '收合' : '展開'),
          movable && button('移轉', () => open(key, false, item, item.nextSteps[0].targetNodeId)),
        ]),
        entry && (entry.item ? h('div', { class: 'stack' }, [
          dependencies(ctx, entry.item), ...evidence(entry.item, 'runs'), ...evidence(entry.item, 'results'),
          entry.edit?.controls(), button('查看原單', () => ctx.go('tickets', undefined, item.ticket.ticketId)),
        ]) : h('p', { role: 'status' }, '讀取中…')),
      ])
    }
    function lane(column: Lane) {
      const item = drag.value
      const drop = item && column.versionIds.includes(item.ticket.workflowVersionId)
        && item.nextSteps.some(s => s.targetNodeId === column.nodeId)
      return h('section', { class: ['ds-lane', { 'work-empty': !column.legacy && !column.count && (filter.value !== 'all' || applied.value) }],
        'aria-label': column.name, 'data-ink': column.processor === 'ai' ? 'blue' : 'amber',
        ...drop && { 'data-drop': '', onDragover: (e: DragEvent) => e.preventDefault(), onDrop(e: DragEvent) {
          e.preventDefault()
          drag.value = undefined
          if (e.dataTransfer?.getData('application/x-work-item') === 'move')
            open(item.current.workItemId, false, item, column.nodeId)
        } } }, [
        h('header', { class: 'ds-lane-head' }, [
          h('div', { class: 'ds-lane-title' }, [h('h2', column.name), h('span', { class: 'ds-lane-count' }, String(column.count))]),
          h('small', { class: 'row' }, [icon(column.processor === 'ai' ? 'spark' : 'person'),
            (column.processor === 'ai' ? 'AI 群組 · ' : '人工 · ') + column.processorName]),
          column.legacy && h('small', '舊版 ' + column.versionIds.join('、')),
        ]),
        column.count ? h('ul', { class: 'ds-cards' }, column.cards.map(card)) : h('p', { class: 'ds-empty' }, '沒有工作項目'),
      ])
    }
    function dialog(entry: Entry) {
      const single = mode.value === '單頁', item = entry.item
      return h(single ? 'section' : 'dialog', {
        class: ['ticket-detail', { floating: mode.value === '面板' }], 'aria-label': '工作項目' + mode.value,
        onVnodeMounted(node) {
          if (!single) (node.el as HTMLDialogElement).showModal()
          else (node.el as HTMLElement).querySelector?.('button')?.focus()
        },
        onCancel(e: Event) { e.preventDefault(); close() },
        onKeydown(e: KeyboardEvent) { if (single && e.key === 'Escape') close() },
      }, [h('div', { class: 'stack' }, [
        h('div', { class: 'ds-toolbar' }, [
          button('返回看板', close, false, entry.edit?.busy.value),
          viewSwitch('檢視方式', modes.map(key => ({ key, label: key })), mode.value, v => { mode.value = v }),
        ]),
        item ? [
          h('h2', item.displayKey + ' · ' + item.title),
          h('div', { class: 'row' }, [state(item), ...alerts(item), item.assignee || '未指派',
            button('查看原單', () => ctx.go('tickets', undefined, item.ticket.ticketId))]),
          h('small', '流程版本 ' + item.ticket.workflowVersionId + ' · ' + item.current.visit.nodeId + ' · 第 ' + item.current.visit.sequence + ' 次造訪'),
          ...next(item), entry.edit?.content(),
        ] : h('p', { role: 'status' }, '讀取中…'),
      ])])
    }
    return () => h('div', { class: 'stack desk work' }, [
      error.value && h('div', { role: 'alert', ref: heading, tabindex: -1, class: 'notice' }, [
        error.value,
        receiptTicket.value && button('前往原單查核操作收據', () => ctx.go('tickets', undefined, receiptTicket.value)),
        button('重新讀取', () => load()), ctx.workItemId && button('返回看板', close),
      ]),
      notice.value && h('p', { role: 'status' }, notice.value),
      !ctx.workItemId && h('div', { class: 'stack', hidden: !!detail.value && mode.value === '單頁' }, [
        toolbar(), loading.value && h('p', { role: 'status' }, '載入中…'),
        board.value && [
          !board.value.columns.some(c => c.count) && h('p', { class: 'ds-empty' }, '目前沒有符合條件的工作項目。'),
          h('div', { class: 'ds-board' }, board.value.columns.map(lane)),
        ],
      ]),
      detail.value && dialog(detail.value),
    ])
  },
})
