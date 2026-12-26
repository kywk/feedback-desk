import { computed, h, onMounted, ref, shallowRef, watch } from 'vue'
import { useResolution } from '../resolution.ts'
import { useControl } from '../control.ts'
import { useTracking } from '../tracking.ts'
import type { Client, Report, Schema, Input } from '../api.ts'
import type { Analysis } from '../agent-api.ts'
import { submissionKey, useTask, value } from '../forms.ts'
import { workspacePermissions, supplementBlock } from './permissions.ts'
import { columnOf, moveActionChoices, moveAllowed, type BoardColumnId, type MoveIntent, type Ticket } from './board-rules.ts'
import { kinds } from './presentation.ts'

type Board = Schema['Workbench']
type Filters = Parameters<Client['tickets']>[1]
type ViewMode = 'list' | 'board'

export type WorkbenchSection = 'tickets' | 'sources' | 'agents'

export interface Props {
  client: Client
  space: Schema['Workspace']
  denied: (status: number) => void
  section?: WorkbenchSection
  onSelectSection?: (section: WorkbenchSection) => void
}

export function useTicketSession(props: Props) {
  const { client, space } = props
  const id = space.workspaceId
  const taskState = useTask(props.denied)
  const { busy, notice, run, message, active } = taskState
  const resolution = useResolution(client, id, taskState)
  const { engineer, internal, manager, report: mayReport } = workspacePermissions(space)
  const board = shallowRef<Board>()
  const sources = shallowRef<Schema['SourceSummary'][]>([])
  const page = shallowRef<Schema['TicketSummaryPage']>()
  const detail = shallowRef<Awaited<ReturnType<Client['detail']>>>()
  const messages = shallowRef<Schema['TicketMessage'][]>([])
  const supplementDraft = ref('')
  const managing = ref(false)
  const reporting = ref(false)
  const viewMode = ref<ViewMode>('list')
  const filters = shallowRef<Filters>({})
  const pendingMove = shallowRef<MoveIntent>()
  const tracking = useTracking(client, id, space, run)
  const analysis = shallowRef<Analysis>()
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
    supplementDraft.value = ''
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
    const sameTicket = detail.value?.item.ticketId === tid
    if (!sameTicket) supplementDraft.value = ''
    tracking.reset(sameTicket)
    detail.value = undefined
    messages.value = []
    page.value = undefined
    const current = await client.detail(id, tid)
    if (!active()) return
    messages.value = await client.messages(id, tid)
    detail.value = current
    if (active() && internal && board.value?.aiConfigured) {
      if (current.item.control === 'manual_takeover') {
        await tracking.jobs(tid, true)
        if (!active()) return
      }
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
      supplementDraft.value = ''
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

  function requestMove(ticket: Ticket, to: BoardColumnId) {
    const from = columnOf(ticket, board.value?.aiConfigured)
    if (!engineer || busy.value || from === to || (to === 'ai' && !board.value?.aiConfigured)) return
    if (ticket.control === 'manual_takeover' && to === 'ai') {
      run(() => read(ticket.ticketId))
      return
    }
    pendingMove.value = { ticket, from, to }
  }

  function submitMove(intent: MoveIntent, data: FormData) {
    const chosen = value(data, 'moveAction')
    const reason = value(data, 'reason')
    const meta = moveActionChoices(intent, space, board.value?.aiConfigured)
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
      if (!board.value || !moveAllowed(intent, chosen, item, space, board.value, client.userId)) {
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

  function apply(input: Input<'controlTicket' | 'acceptTicket' | 'cancelTask'>) {
    const current = detail.value
    if (!current) return
    const { item, tag } = current
    if ('action' in input && ['return_ai', 'analyze'].includes(input.action) && tracking.pendingStop.value) return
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
      const stopping = !('outcome' in input) && !('action' in input)
      if (stopping && task) tracking.markStopping(task.item.taskId)
      const takeover = 'action' in input && input.action === 'takeover'
      const notice = stopping ? '已送出停止要求' :
        takeover ? '已受理人工接手，請從工單歷程查核在途任務。' : '已受理'
      message.value = notice + ' · ' + receipt.operationId + ' · ' + receipt.state + '，請查收據確認結果。'
      if (active()) {
        await read(tid)
        if (active() && stopping && task) await tracking.inspect(task.item.taskId)
      }
    })
  }

  const common = { busy, run, read, space, engineer, action, source, filters, load }
  return {
    queue: { ...common, board, mayReport, sources, viewMode, pendingMove, requestMove, submitMove },
    inspector: { ...common, denied: props.denied, client, id, internal, analysis, control, resolution, messages, tracking, supplementDraft, supplement, apply },
    board, detail, page, busy, notice, run, message, activeSection, manager, mayReport, reporting, managing,
    start, report, action, viewMode, client, id, space,
  }
}

export type TicketSession = ReturnType<typeof useTicketSession>
