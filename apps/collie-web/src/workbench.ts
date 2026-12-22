import { useResolution } from './resolution.ts'
import { SourceSettings } from './sources.ts'
import { computed, defineComponent, h, onMounted, ref, shallowRef, watch } from 'vue'
import { actions, acceptance, canAccept, useControl } from './control.ts'
import { useTracking } from './tracking.ts'
import type { Client, Detail, Report, Schema, Input } from './api.ts'
import { field, form, select, submissionKey, useTask, value } from './forms.ts'
import { analysisView } from './analysis.ts'
import { AgentSettings } from './agent-settings.ts'
import type { Analysis } from './agent-api.ts'
import { icon } from './icons.ts'

const statuses: Record<string, string> = {
  new: '新進', open: '待處理', in_progress: '處理中', waiting: '等待回覆',
  resolved: '已解決', closed: '已結案', cancelled: '已取消',
}
const missing: Record<string, string> = {
  credentials: '憑證', grants: '連線授權', members: '成員', sources: '來源', repositories: '程式庫',
  agents: '代理程式', verification: '身分驗證', ai: 'AI', repository_read: '程式庫讀取權',
  repository_write: '程式庫寫入權', git_push: '推送權', merge_request: '合併請求權',
}
const health: Record<string, string> = {
  ready: '正常', degraded: '部分異常', unavailable: '無法使用', disabled: '已停用', unknown: '未知',
}
const kinds: Record<string, string> = {
  builtin: '內建', airedale: 'Airedale', jira: 'Jira', gitlab: 'GitLab',
}
const controlLabels: Record<string, { label: string, tone: string }> = {
  active: { label: 'AI 協作中', tone: 'accent' },
  manual_takeover: { label: '人工接手', tone: 'warn' },
  paused: { label: '已暫停', tone: 'neutral' },
  blocked: { label: '已封鎖', tone: 'danger' },
  cancelled: { label: '已取消', tone: 'neutral' },
  reconciling: { label: '對帳中', tone: 'neutral' },
}
const statusTone = (status?: string) => {
  if (status === 'resolved' || status === 'closed') return 'ok'
  if (status === 'in_progress') return 'accent'
  if (status === 'waiting') return 'warn'
  if (status === 'cancelled') return 'neutral'
  return 'neutral'
}
const date = (iso: string) => new Date(iso).toLocaleString('zh-TW', { dateStyle: 'short', timeStyle: 'short' })

type Ticket = Schema['TicketSummary'] & { control?: string, progress?: string }
type Board = Schema['Workbench']
type Filters = Parameters<Client['tickets']>[1]
type QueueTab = 'all' | 'hitl' | 'ai' | 'manual' | 'resolved'
type ViewMode = 'list' | 'board'
type BoardColumnId = 'triage' | 'ai' | 'human' | 'done'

interface BoardColumn {
  id: BoardColumnId
  title: string
  hint: string
}

const boardColumns: BoardColumn[] = [
  { id: 'triage', title: '新進／待分診', hint: '尚未啟動分析或剛重開的工單' },
  { id: 'ai', title: 'AI 協作／分析中', hint: 'AI 代理分析、提案或等待審查' },
  { id: 'human', title: '人工接手／暫停', hint: '已封鎖 AI 舊寫入或暫停自動化' },
  { id: 'done', title: '已解決／已結案', hint: '已完成修復驗證、待驗收或已結案' },
]

export function columnOf(ticket: Ticket | Detail): BoardColumnId {
  if (ticket.status === 'resolved' || ticket.status === 'closed' || ticket.status === 'cancelled') return 'done'
  if (ticket.control === 'manual_takeover' || ticket.control === 'paused' || ticket.control === 'blocked') return 'human'
  if (ticket.control === 'active' && (ticket.status === 'in_progress' || ticket.status === 'waiting')) return 'ai'
  return 'triage'
}

type MoveIntent = {
  ticket: Ticket
  from: BoardColumnId
  to: BoardColumnId
}

export type WorkbenchSection = 'tickets' | 'sources' | 'agents'

interface Props {
  client: Client
  space: Schema['Workspace']
  denied: (status: number) => void
  section?: WorkbenchSection
  onSelectSection?: (section: WorkbenchSection) => void
}

type SupplementTicket = Pick<Detail, 'status' | 'sourceKind' | 'sourceState' | 'control'>

export function supplementBlock(board: Board, space: Props['space'], item: SupplementTicket) {
  if (!board.capabilities.includes('comment') &&
      !(space.roles.includes('reporter') && board.capabilities.includes('report'))) {
    return '目前沒有公開補件權限。'
  }
  const external = item.sourceKind !== 'builtin'
  if (!item.status || ['closed', 'cancelled'].includes(item.status) ||
      (external && ['closed', 'cancelled'].includes(item.sourceState))) {
    return '目前工單狀態不允許公開補件。'
  }
  if (external && item.control === 'manual_takeover') {
    return '此件外部工單已由人工接手，暫時無法公開補件。'
  }
  if (item.control !== 'active' &&
      (external || !['paused', 'blocked', 'manual_takeover'].includes(item.control))) {
    return '目前控制狀態不允許公開補件。'
  }
}

export function readiness(space: Props['space'], info?: Board) {
  const gaps = [...new Set([...space.missing, ...(info?.missing ?? [])])]
  if (!info && !gaps.length) return null
  return h('aside', { class: 'readiness-bar' }, [
    h('span', { class: 'readiness-dot ' + (info?.aiConfigured ? 'dot-ok' : 'dot-warn'), 'aria-hidden': 'true' }),
    info && h('strong', info.aiConfigured ? 'AI 調度已就緒' : '未設定 AI，維持人工處理'),
    h('span', { class: 'readiness-meta' }, gaps.length ? '尚缺 ' + gaps.map(k => missing[k] ?? k).join('、') : '目前無設定缺項'),
  ])
}

export const Workbench = defineComponent((props: Props) => {
  const { client, space } = props
  const id = space.workspaceId
  const taskState = useTask(props.denied)
  const { busy, notice, run, message, active } = taskState
  const resolution = useResolution(client, id, taskState)
  const engineer = space.roles.some(role => role === 'developer' || role === 'workspace_admin')
  const board = shallowRef<Board>()
  const sources = shallowRef<Schema['SourceSummary'][]>([])
  const page = shallowRef<Schema['TicketSummaryPage']>()
  const detail = shallowRef<Awaited<ReturnType<Client['detail']>>>()
  const messages = shallowRef<Schema['TicketMessage'][]>([])
  const managing = ref(false)
  const reporting = ref(false)
  const viewMode = ref<ViewMode>('list')
  const queueTab = ref<QueueTab>('all')
  const filters = shallowRef<Filters>({})
  const draggingId = ref<string>()
  const dragOverCol = ref<BoardColumnId>()
  const pendingMove = shallowRef<MoveIntent>()
  const tracking = useTracking(client, id, space, run)
  const analysis = shallowRef<Analysis>()
  const internal = space.roles.some(r => ['developer', 'reviewer', 'workspace_admin'].includes(r))
  const control = useControl()
  let key = submissionKey()

  const activeSection = computed<WorkbenchSection>(() => {
    if (props.section) return props.section
    return managing.value ? 'sources' : 'tickets'
  })

  watch(() => props.section, next => {
    if (next === 'tickets') {
      managing.value = false
      reporting.value = false
    }
  })

  async function load(query: Filters = {}) {
    filters.value = query
    page.value = undefined
    analysis.value = undefined
    resolution.reset()
    tracking.reset()
    detail.value = undefined
    messages.value = []
    page.value = await client.tickets(id, query)
  }

  async function start() {
    board.value = await client.workbench(id)
    if (!active()) return
    sources.value = await client.sources(id)
    if (active()) await load()
  }
  onMounted(() => run(start))

  async function read(tid: string) {
    analysis.value = undefined
    resolution.reset()
    tracking.reset()
    detail.value = undefined
    messages.value = []
    page.value = undefined
    const current = await client.detail(id, tid)
    if (!active()) return
    messages.value = await client.messages(id, tid)
    detail.value = current
    if (internal && board.value?.aiConfigured) {
      try {
        const fetched = await client.agents(id).analysis(current.item)
        if (active() && detail.value?.item.ticketId === tid) analysis.value = fetched
      } catch {
        // 尚無分析紀錄或版本不同步時由使用者主動重新讀取，不阻斷工單檢視。
      }
    }
  }

  function report(data: FormData) {
    const input: Report = { summary: value(data, 'summary'), description: value(data, 'description') }
    if (!input.summary || !input.description) return message.value = '請填寫標題與說明。'
    run(async () => {
      const receipt = await client.report(id, input, key('report', input))
      key = submissionKey()
      reporting.value = false
      message.value = '報案已受理 · ' + receipt.operationId + ' '
      filters.value = {}
      if (active()) await read(receipt.resourceId)
    })
  }

  function supplement(current: NonNullable<typeof detail.value>, data: FormData) {
    if (current !== detail.value || !board.value) return
    const blocked = supplementBlock(board.value, space, current.item)
    if (blocked) return message.value = blocked
    const body = value(data, 'body')
    if (!body) return message.value = '請填寫補件內容。'
    const { item, tag } = current
    run(async () => {
      resolution.reset()
      const receipt = await client.supplement(id, item.ticketId, tag, body, key(item.ticketId, tag, body))
      key = submissionKey()
      message.value = '補件已受理 · ' + receipt.operationId + ' '
      if (active()) await read(item.ticketId)
    })
  }

  function action(label: string, onClick: () => void, variant: '' | 'primary' | 'danger' | 'ghost' = '') {
    return h('button', { type: 'button', disabled: busy.value, class: variant, onClick }, label)
  }

  function source(ticket: Partial<Pick<Ticket, 'connectionId' | 'sourceKind'>>) {
    return sources.value.find(s => s.connectionId === ticket.connectionId)?.name || (ticket.sourceKind && kinds[ticket.sourceKind]) || '未知來源'
  }

  function matchesQueue(ticket: Ticket, tab: QueueTab) {
    if (tab === 'all') return true
    if (tab === 'hitl') return (ticket.progress === 'approval' || ticket.progress?.includes('審查') || ticket.progress?.includes('核准') || ticket.status === 'waiting')
    if (tab === 'ai') return ticket.control === 'active' && !['resolved', 'closed', 'cancelled'].includes(ticket.status)
    if (tab === 'manual') return ticket.control === 'manual_takeover' || ticket.control === 'paused'
    if (tab === 'resolved') return ticket.status === 'resolved' || ticket.status === 'closed'
    return true
  }

  function requestMove(ticket: Ticket, to: BoardColumnId) {
    const from = columnOf(ticket)
    if (!engineer || busy.value || from === to) return
    pendingMove.value = { ticket, from, to }
  }

  function moveActionChoices(intent: MoveIntent): { options: [string, string][], needsReason: boolean, note: string } {
    const { ticket, from, to } = intent
    const isBuiltin = ticket.sourceKind === 'builtin'
    if (to === 'human') {
      return {
        options: [
          ['takeover', '人工接手（封鎖舊 AI 寫入）'],
          ['pause', '暫停自動化流程'],
        ],
        needsReason: true,
        note: '移入人工接手／暫停後，將封鎖舊有 AI 工作寫入，請說明接手或暫停原因。',
      }
    }
    if (to === 'ai') {
      return {
        options: from === 'human'
          ? [['return_ai', '交回 AI 繼續協作'], ['analyze', '交回並立即啟動分析']]
          : [['analyze', '啟動 AI 分析與評估'], ['return_ai', '交回 AI 協作']],
        needsReason: false,
        note: '交由 AI 處理前將重新檢查來源修訂、輸入與分析政策。',
      }
    }
    if (to === 'done') {
      if (isBuiltin) {
        return {
          options: [
            ['close', '直接結案（內建工單）'],
            ...(space.roles.includes('reporter') && ticket.progress === 'acceptance' ? [['accept_resolved', '以報案人身分驗收通過並結案'] as [string, string]] : []),
          ],
          needsReason: true,
          note: '結案將停止後續自動化作業，請填寫結案原因或驗收說明。',
        }
      }
      return {
        options: [['reconcile', '立即與外部來源對帳（外部單須由原單關單）']],
        needsReason: true,
        note: '外部來源工單無法由 Collie 直接結案，可先送出對帳以同步原單最新狀態。',
      }
    }
    // to === 'triage'
    if (from === 'done' && isBuiltin) {
      return {
        options: [['reopen', '重開工單並排回待分診']],
        needsReason: true,
        note: '重開已結案工單須留存原因，供稽核與後續追蹤。',
      }
    }
    return {
      options: [
        ['reconcile', '對帳並重整狀態'],
        ['return_ai', '交回待分診佇列'],
      ],
      needsReason: true,
      note: '請填寫調整狀態的原因，系統將取得最新強版本後執行。',
    }
  }

  function submitMove(intent: MoveIntent, data: FormData) {
    const chosen = value(data, 'moveAction')
    const reason = value(data, 'reason')
    const meta = moveActionChoices(intent)
    if (!engineer || !meta.options.some(([action]) => action === chosen)) return
    if (meta.needsReason && !reason) {
      const input = document.querySelector<HTMLTextAreaElement>('dialog:modal textarea[name=reason]')
      if (input) {
        input.value = ''
        input.reportValidity()
      }
      return
    }
    pendingMove.value = undefined
    const tid = intent.ticket.ticketId
    run(async () => {
      const latest = await client.detail(id, tid)
      if (!active()) return
      const { tag, item } = latest
      if (!board.value || item.sourceKind !== intent.ticket.sourceKind || columnOf(item) !== intent.from ||
          (chosen === 'accept_resolved'
            ? !canAccept(item, space, client.userId)
            : !actions(item, space, board.value).some(action => action === chosen))) {
        message.value = '工單狀態或可用操作已變更，請重新載入後再試。'
        return
      }
      let receipt: { operationId: string, state: string }
      if (chosen === 'accept_resolved') {
        const body: Input<'acceptTicket'> = reason ? { outcome: 'resolved', comment: reason } : { outcome: 'resolved' }
        receipt = await client.accept(id, tid, tag, body, key('board-accept', tid, tag, body))
      } else {
        const act = chosen as Exclude<Input<'controlTicket'>['action'], 'approve' | 'reject' | 'assign'>
        const body: Input<'controlTicket'> = ['close', 'reopen', 'cancel', 'reconcile'].includes(act)
          ? { action: act as 'close' | 'reopen' | 'cancel' | 'reconcile', reason: reason || '看板移動調整' }
          : { action: act as 'takeover' | 'return_ai' | 'analyze' | 'pause' }
        receipt = await client.control(id, tid, tag, body, key('board-control', tid, tag, body))
      }
      key = submissionKey()
      message.value = '看板移動已受理 · ' + receipt.operationId + ' · ' + receipt.state
      if (active()) await load(filters.value)
    })
  }

  function moveDialog() {
    const intent = pendingMove.value
    if (!intent) return null
    const fromCol = boardColumns.find(c => c.id === intent.from)!
    const toCol = boardColumns.find(c => c.id === intent.to)!
    const meta = moveActionChoices(intent)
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

  function list(result: Schema['TicketSummaryPage']) {
    const query = filters.value
    const allItems = result.items as Ticket[]
    const filtered = viewMode.value === 'board' ? allItems : allItems.filter(t => matchesQueue(t, queueTab.value))
    const counts: Record<QueueTab, number> = {
      all: allItems.length,
      hitl: allItems.filter(t => matchesQueue(t, 'hitl')).length,
      ai: allItems.filter(t => matchesQueue(t, 'ai')).length,
      manual: allItems.filter(t => matchesQueue(t, 'manual')).length,
      resolved: allItems.filter(t => matchesQueue(t, 'resolved')).length,
    }
    const tabs: [QueueTab, string][] = [
      ['all', '全部工單'],
      ['hitl', '待人工介入'],
      ['ai', 'AI 協作中'],
      ['manual', '人工接手／暫停'],
      ['resolved', '已解決／結案'],
    ]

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
        viewMode.value === 'list' && h('div', { class: 'segmented-tabs', role: 'tablist', 'aria-label': '工單佇列分類' }, tabs.map(([keyTab, label]) =>
          h('button', {
            type: 'button',
            role: 'tab',
            'aria-selected': queueTab.value === keyTab,
            class: 'tab-btn' + (queueTab.value === keyTab ? ' is-active' : ''),
            onClick: () => { queueTab.value = keyTab },
          }, [
            label,
            h('span', { class: 'tab-count' }, String(counts[keyTab])),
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
          ? renderKanban(filtered)
          : filtered.length ? h('div', {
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
              h('small', '調整來源或狀態篩選條件，或點擊上方「直接報案」建立內建工單。'),
            ]),

        (query.cursor || result.nextCursor) && h('div', { class: 'row pager-row' }, [
          query.cursor && action('回第一頁', () => run(() => load({ ...query, cursor: undefined }))),
          result.nextCursor && action('下一頁', () => run(() => load({ ...query, cursor: result.nextCursor! }))),
        ]),
      ]),
      moveDialog(),
    ])
  }

  function apply(input: Input<'controlTicket' | 'acceptTicket' | 'cancelTask'>) {
    const current = detail.value
    if (!current) return
    const { item, tag } = current
    const task = tracking.task.value
    run(async () => {
      resolution.reset()
      if ('action' in input && (input.action === 'approve' || input.action === 'reject')) analysis.value = undefined
      const tid = item.ticketId
      const receipt = 'action' in input
        ? await client.control(id, tid, tag, input, key('control', tid, tag, input))
        : 'outcome' in input
          ? await client.accept(id, tid, tag, input, key('accept', tid, tag, input))
          : task && await client.cancel(id, task.item.taskId, task.tag, input, key('stop', task.item.taskId, task.tag, input))
      if (!receipt) return
      key = submissionKey()
      message.value = '已受理 · ' + receipt.operationId + ' · ' + receipt.state + '，請查收據確認結果。'
      if (active()) await read(tid)
    })
  }

  function conversation(info: Board, current: NonNullable<typeof detail.value>) {
    const { item } = current
    const blocked = supplementBlock(info, space, item)
    const result = analysis.value
    const review = result?.plan && result.policyRevision ? {
      planId: result.plan.planId, planRevision: result.plan.planRevision, policyRevision: result.policyRevision,
    } : undefined
    const ctrl = controlLabels[item.control] ?? { label: item.control, tone: 'neutral' }
    const allowed = actions(item, space, info).filter(name => review || (name !== 'approve' && name !== 'reject'))
    const reviewActions = allowed.filter(n => n === 'approve' || n === 'reject')
    const flowActions = allowed.filter(n => n !== 'approve' && n !== 'reject')

    return h('div', { class: 'detail-layout' }, [
      h('div', { class: 'detail-main' }, [
        h('section', { class: 'panel ticket-hero' }, [
          h('div', { class: 'row between' }, [
            h('div', { class: 'row compact' }, [
              action('← 返回清單', () => run(() => load(filters.value)), 'ghost'),
              h('code', { class: 'hero-key' }, item.displayKey),
              item.externalId && h('code', { class: 'external-id' }, item.externalId),
            ]),
            action('重新讀取', () => run(() => read(item.ticketId))),
          ]),
          h('div', { class: 'badge-strip' }, [
            h('span', { class: 'source-tag source-' + (item.sourceKind ?? 'builtin') }, source(item)),
            item.status && h('span', { class: 'badge badge-' + statusTone(item.status) }, statuses[item.status] ?? item.status),
            h('span', { class: 'badge badge-' + ctrl.tone }, ctrl.label),
            item.sourceState && h('span', { class: 'badge badge-neutral' }, '原單 ' + item.sourceState),
          ]),
          h('h2', { class: 'ticket-heading' }, item.summary),
          item.progress && h('p', { class: 'progress-banner' }, item.progress),
          h('article', { class: 'ticket-body' }, item.description),
          h('div', { class: 'rev-strip' }, [
            h('span', '報案人 ' + item.reporterRef),
            h('code', '版本 v' + item.version),
            item.sourceRevision && h('code', '來源修訂 ' + item.sourceRevision),
            item.inputRevision && h('code', '輸入修訂 ' + item.inputRevision),
          ]),
        ]),

        internal && h('div', { class: 'analysis-trigger-bar' }, [
          action(result ? '更新內部分析' : '查看內部分析', () => run(async () => {
            analysis.value = undefined
            analysis.value = await client.agents(id).analysis(item)
          })),
        ]),
        result && analysisView(result),

        engineer && h('section', { class: 'panel' }, [
          h('div', { class: 'panel-head' }, [
            h('div', { class: 'panel-title-group' }, [
              icon('layers', 17),
              h('h3', '共用案例與部署驗證'),
            ]),
          ]),
          resolution.render(item, info.capabilities.includes('comment')),
        ]),

        h('section', { class: 'panel thread-panel' }, [
          h('div', { class: 'panel-head' }, [
            h('h3', '對話紀錄（' + messages.value.length + '）'),
          ]),
          messages.value.length
            ? h('div', { class: 'message-list' }, messages.value.map(m => h('article', {
                key: m.commentId,
                class: 'msg-card msg-' + m.visibility,
              }, [
                h('div', { class: 'row between msg-meta' }, [
                  h('strong', m.authorRef),
                  h('div', { class: 'row compact' }, [
                    h('span', { class: 'badge ' + (m.visibility === 'internal' ? 'badge-accent' : 'badge-neutral') },
                      m.visibility === 'internal' ? '內部團隊' : '公開給報案人'),
                    h('time', { datetime: m.occurredAt }, date(m.occurredAt)),
                  ]),
                ]),
                h('p', { class: 'prose' }, m.body),
              ])))
            : h('p', { class: 'muted' }, '尚無留言。'),
          h('div', { class: 'supplement-box' }, [
            blocked
              ? h('p', { class: 'blocked-note' }, blocked)
              : form(busy.value, data => supplement(current, data), [
                  field('公開補件', 'body', { placeholder: '補充重現步驟或其他資訊，內容將公開給原單參與者。' }, true),
                  h('button', { class: 'primary' }, '送出公開補件'),
                ]),
          ]),
        ]),
      ]),

      h('aside', { class: 'detail-inspector', 'aria-label': 'Human-in-the-Loop 控制與稽核' }, [
        h('section', { class: 'panel inspector-card' }, [
          h('div', { class: 'panel-head' }, [
            h('div', { class: 'panel-title-group' }, [
              icon('human', 17),
              h('h3', '人工介入與控制權'),
            ]),
            h('span', { class: 'badge badge-' + ctrl.tone }, ctrl.label),
          ]),
          h('dl', { class: 'kv-list' }, [
            h('dt', '控制狀態'), h('dd', item.control),
            h('dt', '受派人員'), h('dd', item.assigneeId ?? '尚未指派'),
            h('dt', '版本標記'), h('dd', h('code', 'v' + item.version)),
          ]),

          reviewActions.length > 0 && h('div', { class: 'hitl-review-box' }, [
            h('p', { class: 'hitl-review-title' }, '待審查修復方案（v' + review?.planRevision + '）'),
            h('div', { class: 'row' }, reviewActions.map(name =>
              action(control.labels[name], () => { control.selected.value = name }, name === 'approve' ? 'primary' : 'danger'),
            )),
          ]),

          flowActions.length > 0 && h('div', { class: 'action-cluster' }, [
            h('span', { class: 'cluster-label' }, '工單控制動作'),
            h('div', { class: 'row' }, flowActions.map(name =>
              action(control.labels[name], () => { control.selected.value = name }),
            )),
          ]),

          control.dialog(item, apply, reason => apply({ reason }), tracking.task.value?.item.taskId, review),
          canAccept(item, space, client.userId) && h('div', { class: 'accept-box' }, [
            h('h4', '報案人最終驗收'),
            acceptance(busy.value, apply),
          ]),
        ]),

        h('section', { class: 'panel inspector-card tracking-card' }, [
          tracking.render(item.ticketId, busy.value, () => { control.selected.value = 'stop' }),
        ]),
      ]),
    ])
  }

  return () => {
    const info = board.value
    const currentSection = activeSection.value

    return h('div', { class: 'workbench-root' }, [
      readiness(space, info),
      notice(),

      currentSection === 'sources' && space.roles.includes('workspace_admin')
        ? h(SourceSettings, {
            client,
            id,
            denied: props.denied,
            close: () => {
              managing.value = false
              props.onSelectSection?.('tickets')
              run(start)
            },
          })
        : currentSection === 'agents'
          ? (info && space.roles.includes('workspace_admin')
              ? h(AgentSettings, { client, id, denied: props.denied })
              : h('section', { class: 'panel' }, [h('p', '僅工作區管理員可檢視與調整 AI 代理與政策設定。')]))
          : reporting.value
            ? h('section', { class: 'panel report-panel' }, [
                form(busy.value, report, [
                  h('h2', '直接報案（內建來源）'),
                  field('標題', 'summary', { placeholder: '簡述遇到的問題與影響範圍' }),
                  field('問題說明', 'description', { rows: 6, placeholder: '發生情境、重現步驟、預期結果與實際情形' }, true),
                  h('div', { class: 'row' }, [
                    h('button', { class: 'primary' }, '送出報案'),
                    action('取消', () => { reporting.value = false; message.value = '' }),
                  ]),
                ]),
              ])
            : info && detail.value
              ? conversation(info, detail.value)
              : [
                  h('div', { class: 'view-toolbar' }, [
                    h('div', [
                      h('h2', '多來源工單佇列'),
                      h('p', { class: 'toolbar-sub' }, '集中處理 Airedale、Jira、GitLab 與內建報案，支援列表檢視與看板拖曳狀態轉換。'),
                    ]),
                    h('div', { class: 'row compact' }, [
                      h('div', { class: 'view-switch', role: 'group', 'aria-label': '檢視模式切換' }, [
                        h('button', {
                          type: 'button',
                          class: 'switch-btn' + (viewMode.value === 'list' ? ' is-active' : ''),
                          'aria-pressed': viewMode.value === 'list',
                          onClick: () => { viewMode.value = 'list' },
                        }, [icon('list', 15), h('span', '列表')]),
                        h('button', {
                          type: 'button',
                          class: 'switch-btn' + (viewMode.value === 'board' ? ' is-active' : ''),
                          'aria-pressed': viewMode.value === 'board',
                          onClick: () => { viewMode.value = 'board' },
                        }, [icon('board', 15), h('span', '看板')]),
                      ]),
                      !props.section && info?.capabilities.includes('manage_sources') &&
                        action('來源設定', () => { managing.value = true }),
                      space.roles.some(role => role !== 'viewer') && info?.capabilities.includes('report') &&
                        action('＋ 直接報案', () => { reporting.value = true; message.value = '' }, 'primary'),
                    ]),
                  ]),
                  !props.section && info && space.roles.includes('workspace_admin') &&
                    h(AgentSettings, { client, id, denied: props.denied }),
                  page.value ? list(page.value) : !busy.value && action('重新載入', () => run(start)),
                ],
    ])
  }
}, { props: ['client', 'space', 'denied', 'section', 'onSelectSection'] })
