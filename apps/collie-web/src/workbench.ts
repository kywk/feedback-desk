import { useResolution } from './resolution.ts'
import { SourceSettings } from './sources.ts'
import { defineComponent, h, onMounted, ref, shallowRef } from 'vue'
import { actions, acceptance, canAccept, useControl } from './control.ts'
import { useTracking } from './tracking.ts'
import type { Client, Detail, Report, Schema, Input } from './api.ts'
import { field, form, select, submissionKey, useTask, value } from './forms.ts'

import { analysisView } from './analysis.ts'
import { AgentSettings } from './agent-settings.ts'
import type { Analysis } from './agent-api.ts'

const statuses = {
  new: '新進', open: '待處理', in_progress: '處理中', waiting: '等待回覆',
  resolved: '已解決', closed: '已結案', cancelled: '已取消',
}
const missing = {
  credentials: '憑證', grants: '連線授權', members: '成員', sources: '來源', repositories: '程式庫',
  agents: '代理程式', verification: '身分驗證', ai: 'AI', repository_read: '程式庫讀取權',
  repository_write: '程式庫寫入權', git_push: '推送權', merge_request: '合併請求權',
}
const health = { ready: '正常', degraded: '部分異常', unavailable: '無法使用', disabled: '已停用', unknown: '未知' }
const kinds = { builtin: '內建', airedale: 'Airedale', jira: 'Jira', gitlab: 'GitLab' }
const date = (iso: string) => new Date(iso).toLocaleString('zh-TW', { dateStyle: 'short', timeStyle: 'short' })

type Ticket = Schema['TicketSummary']
type Board = Schema['Workbench']
type Filters = Parameters<Client['tickets']>[1]
interface Props {
  client: Client
  space: Schema['Workspace']
  denied: (status: number) => void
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
  return h('aside', [
    info && h('strong', info.aiConfigured ? '已設定 AI' : '未設定 AI，可人工處理'),
    h('span', gaps.length ? '尚缺 ' + gaps.map(k => missing[k]).join('、') : '目前無設定缺項'),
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
  const filters = shallowRef<Filters>({})
  const tracking = useTracking(client, id, space, run)
  const analysis = shallowRef<Analysis>()
  const internal = space.roles.some(r => ['developer', 'reviewer', 'workspace_admin'].includes(r))
  const control = useControl()
  let key = submissionKey()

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

  function action(label: string, onClick: () => void, primary = false) {
    return h('button', { type: 'button', disabled: busy.value, class: primary ? 'primary' : '', onClick }, label)
  }

  function source(ticket: Partial<Pick<Ticket, 'connectionId' | 'sourceKind'>>) {
    return sources.value.find(s => s.connectionId === ticket.connectionId)?.name || (ticket.sourceKind && kinds[ticket.sourceKind])
  }

  function list(result: Schema['TicketSummaryPage']) {
    const query = filters.value
    return h('section', [
      form(busy.value, data => run(() => load({
        connectionId: value(data, 'source'), status: value(data, 'status') as Ticket['status'] || undefined,
        keyword: value(data, 'keyword'),
      })), [
        select('來源', 'source', [['', '全部來源'], ...sources.value.map(s =>
          [s.connectionId, s.name + ' · ' + health[s.health]])], { value: query.connectionId ?? '' }),
        select('狀態', 'status', [['', '全部狀態'], ...Object.entries(statuses)], { value: query.status ?? '' }),
        field('關鍵字', 'keyword', { type: 'search', required: false, value: query.keyword, placeholder: '搜尋工單' }),
        h('button', '篩選'),
      ]),
      result.items.length ? h('div', result.items.map(ticket =>
        h('button', { key: ticket.ticketId, class: 'ticket', disabled: busy.value,
          onClick: () => run(() => read(ticket.ticketId)) }, [
          h('code', ticket.displayKey), h('strong', ticket.summary),
          h('span', source(ticket)), h('b', statuses[ticket.status]), h('time', date(ticket.updatedAt)),
        ]))) : h('p', { class: 'empty' }, '目前沒有符合條件的工單。'),
      h('div', { class: 'row' }, [
        query.cursor && action('回第一頁', () => run(() => load({ ...query, cursor: undefined }))),
        result.nextCursor && action('下一頁', () => run(() => load({ ...query, cursor: result.nextCursor! }))),
      ]),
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
    return h('section', [
      h('div', { class: 'row' }, [
        action('← 返回清單', () => run(() => load(filters.value))),
        action('重新讀取', () => run(() => read(item.ticketId))),
      ]),
      h('p', [item.displayKey, source(item), item.status && statuses[item.status], item.externalId, item.sourceState, item.progress].filter(Boolean).join(' · ')),
      h('h2', item.summary), h('article', item.description),
      h('small', '報案人 ' + item.reporterRef + ' · 版本 ' + item.version +
        (item.sourceRevision ? ' · 來源修訂 ' + item.sourceRevision : '') +
        (item.inputRevision ? ' · 輸入修訂 ' + item.inputRevision : '')),
      h('p', '控制 ' + item.control + ' · 受派人 ' + (item.assigneeId ?? '尚未指派')),
      internal && action(result ? '更新內部分析' : '查看內部分析', () => run(async () => {
        analysis.value = undefined
        analysis.value = await client.agents(id).analysis(item)
      })),
      result && analysisView(result),
      engineer && resolution.render(item, info.capabilities.includes('comment')),
      h('div', { class: 'row' }, actions(item, space, info)
        .filter(name => review || (name !== 'approve' && name !== 'reject')).map(name =>
        action(control.labels[name], () => { control.selected.value = name }))),
      control.dialog(item, apply, reason => apply({ reason }), tracking.task.value?.item.taskId, review),
      canAccept(item, space, client.userId) && acceptance(busy.value, apply),
      h('h3', '對話紀錄'),
      ...messages.value.map(m => h('article', { key: m.commentId }, [
        h('small', [m.visibility === 'internal' ? '內部' : '公開', m.authorRef, date(m.occurredAt)].join(' · ')), m.body,
      ])),
      !messages.value.length && h('p', '尚無留言。'),
      blocked ? h('p', blocked) : form(busy.value, data => supplement(current, data), [
        field('公開補件', 'body', { placeholder: '補充重現步驟或其他資訊，內容將公開給原單參與者。' }, true),
        h('button', { class: 'primary' }, '送出公開補件'),
      ]),
      tracking.render(item.ticketId, busy.value, () => { control.selected.value = 'stop' }),
    ])
  }

  return () => {
    const info = board.value
    return h('div', [
      readiness(space, info),
      notice(),
      managing.value ? h(SourceSettings, { client, id, denied: props.denied,
        close: () => { managing.value = false; run(start) } }) : reporting.value ? form(busy.value, report, [
        h('h2', '直接報案'), field('標題', 'summary', { placeholder: '簡述遇到的問題' }),
        field('問題說明', 'description', { rows: 6, placeholder: '發生情境、預期結果與實際情形' }, true),
        h('div', { class: 'row' }, [h('button', { class: 'primary' }, '送出報案'),
          action('取消', () => { reporting.value = false; message.value = '' })]),
      ]) : info && detail.value ? conversation(info, detail.value) : [
        h('div', { class: 'row heading' }, [h('h2', '工單清單'),
          info?.capabilities.includes('manage_sources') && action('來源設定', () => { managing.value = true }),
          info?.capabilities.includes('report') && action('＋ 直接報案', () => { reporting.value = true; message.value = '' }, true)]),
        info && space.roles.includes('workspace_admin') && h(AgentSettings, { client, id, denied: props.denied }),
        page.value ? list(page.value) : !busy.value && action('重新載入', () => run(start)),
      ],
    ])
  }
}, { props: ['client', 'space', 'denied'] })
