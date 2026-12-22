import { workspacePermissions } from './workbench/permissions.ts'
import { date, controlLabels } from './workbench/presentation.ts'
import { computed, h, shallowRef, type VNodeChild } from 'vue'
import type { Client, Schema } from './api.ts'
import { field, form, value } from './forms.ts'
import { uuid } from './control.ts'

type Row = Schema['TicketEvent' | 'TicketJob' | 'OperationReceipt']
const names = {
  eventId: '事件', connectionId: '來源', kind: '類型', sourceRevision: '來源修訂', inputRevision: '輸入修訂',
  version: '版本', occurredAt: '發生時間', actorRef: '操作人', operationId: '操作', commentId: '留言',
  control: '控制', progress: '進度', jobId: '工作', stage: '階段', state: '狀態', priority: '優先序',
  attempts: '嘗試次數', availableAt: '可執行時間', leaseUntil: '租約到期', taskId: '任務', errorCode: '錯誤碼',
  resourceId: '目標', ticketId: '工單', action: '操作類型', updatedAt: '更新時間', externalRef: '外部參照',
  checkedAt: '對帳時間', outboxId: 'Outbox', deliveryAttempts: '傳送次數', deliveredAt: '送達時間',
}

type Task = Awaited<ReturnType<Client['task']>>['item']
type Events = Schema['AgentEventPage']['items']

function verifiedStop(state: Task['state'], events: Events) {
  // API 依時間遞增。不可拼接不同嘗試的證據，或拿舊事件代替最新狀態。
  const last = events.at(-1)
  return state === 'cancelled' && last?.stopVerified === true && last.releaseVerified === true
}

export function stopStatus(state: Task['state'], events: Events) {
  if (state !== 'cancelling' && state !== 'cancelled') return
  return verifiedStop(state, events) ? '已確認停止' : '已送出停止要求，等待確認'
}

const states: Record<Task['state'], string> = {
  pending: '等待派工', dispatched: '已派工', running: '執行中', waiting_input: '等待補件',
  validating: '驗證中', completed: '已完成', failed: '執行失敗', reconciling: '等待對帳',
  cancelling: '等待確認', cancelled: '等待確認',
}

export function useTracking(client: Client, id: string, space: Schema['Workspace'],
  run: (job: () => Promise<void>) => void) {
  const task = shallowRef<Awaited<ReturnType<Client['task']>>>()
  const heading = shallowRef('')
  const rows = shallowRef<Row[]>()
  const events = shallowRef<Events>([])
  const waiting = shallowRef<string[]>([])
  const jobsUnknown = shallowRef(false)
  let handoff = false
  const pendingStop = computed(() => jobsUnknown.value || waiting.value.length > 0)
  const { trackTeam, cancelTask, internal, manager } = workspacePermissions(space)
  function reset(sameTicket = false) {
    handoff = false
    jobsUnknown.value = false
    if (!sameTicket) waiting.value = []
    events.value = []
    rows.value = undefined
    task.value = undefined
  }

  function markStopping(taskId: string) {
    if (!waiting.value.includes(taskId)) waiting.value = [...waiting.value, taskId]
  }

  function resolveStop(taskId: string) {
    waiting.value = waiting.value.filter(key => key !== taskId)
  }

  function terminal(state: Task['state']) {
    return state === 'completed' || state === 'failed'
  }

  async function inspect(taskId: string) {
    if (!trackTeam) return
    task.value = undefined
    events.value = []
    if (handoff) markStopping(taskId)
    const latest = await client.task(id, taskId)
    const stopping = ['cancelling', 'cancelled'].includes(latest.item.state)
    if (stopping && internal) markStopping(taskId)
    task.value = latest
    if (!internal) return
    if (terminal(latest.item.state)) resolveStop(taskId)
    events.value = await client.agents(id).events(taskId)
    if (verifiedStop(latest.item.state, events.value)) resolveStop(taskId)
  }

  async function jobs(tid: string, checkHandoff = handoff) {
    if (!trackTeam) return
    handoff = checkHandoff && internal
    jobsUnknown.value = handoff
    if (handoff) {
      task.value = undefined
      events.value = []
    }
    heading.value = '排程工作'
    rows.value = undefined
    const list = await client.jobs(id, tid)
    rows.value = list
    if (!handoff) return
    // 排程 cancelled 只表示工作已撤下。先封鎖全部任務，避免部分查詢失敗時提前解鎖。
    const ids = new Set(list.flatMap(job => job.taskId ? [job.taskId] : []))
    waiting.value = [...new Set([...waiting.value, ...ids])]
    jobsUnknown.value = false
    for (const taskId of ids) {
      const { item } = await client.task(id, taskId)
      if (terminal(item.state)) resolveStop(taskId)
      else if (item.state === 'cancelled') {
        const history = await client.agents(id).events(taskId)
        if (verifiedStop(item.state, history)) resolveStop(taskId)
      }
    }
  }

  function render(tid: string, busy: boolean, stop: () => void) {
    const button = (label: string, onClick: () => void) => h('button', { type: 'button', disabled: busy, onClick }, label)
    const query = (title: string, load: () => Promise<Row[]>) => run(async () => {
      rows.value = undefined
      heading.value = title
      rows.value = await load()
    })
    const lookup = (op: string) => query('操作收據', async () => [await client.operation(id, op)])
    const current = task.value?.item
    const result: VNodeChild[] = [
      h('h3', '工單歷程'),
      h('details', [
        h('summary', '依操作 ID 查收據'),
        form(busy, data => lookup(value(data, 'operationId')), [
          field('操作 ID', 'operationId', uuid), h('button', '查詢收據'),
        ]),
      ]),
      trackTeam && h('div', { class: 'row' }, [
        button('事件紀錄', () => query('事件紀錄', () => client.events(id, tid))),
        button('排程工作', () => run(() => jobs(tid))),
        button('工單收據', () => query('工單收據', () => client.receipts(id, tid))),
      ]),
      pendingStop.value && h('p', { role: 'status', class: 'blocked-note' },
        '停止與回收尚待查核，請勿重派。可重新查詢排程工作。' + (manager
          ? '請從工作區設定的「AI 執行監控」查核停止與回收。' : '請聯絡工作區管理員查核停止與回收。')),
      trackTeam && current && h('section', { 'aria-label': '任務歷程' }, [
        h('strong', current.role.toUpperCase() + ' · ' + (stopStatus(current.state, events.value) ?? states[current.state])),
        h('div', { class: 'row' }, [
          button('更新任務', () => run(() => inspect(current.taskId))),
          cancelTask && !waiting.value.includes(current.taskId) && !['completed', 'failed', 'cancelled', 'cancelling'].includes(current.state)
            && button('取消任務', stop),
        ]),
        internal && !events.value.length && h('p', '尚無可顯示的執行事件。'),
        ...events.value.slice().reverse().map(event => h('article', { key: event.attemptId + ':' + event.eventKey }, [
          h('time', { datetime: event.occurredAt }, date(event.occurredAt)),
          h('strong', event.summary),
          event.waitReason && h('span', '等待原因 · ' + event.waitReason),
          h('span', '下一步 · ' + event.nextAction),
          (event.stopVerified || event.releaseVerified) && h('span',
            '停止證據 ' + (event.stopVerified ? '已核實' : '待確認') + ' · 回收證據 ' + (event.releaseVerified ? '已核實' : '待確認')),
        ])),
      ]),
      rows.value && h('h4', { role: 'status' }, heading.value + '（' + rows.value.length + ' 筆）'),
      rows.value?.length === 0 && h('p', '尚無紀錄。'),
    ]
    for (const row of rows.value ?? []) {
      const fields = Object.entries(names).flatMap(([key, name]) =>
        Object.hasOwn(row, key) ? [h('dt', name), h('dd', key === 'state'
          ? h('span', { class: 'badge badge-neutral' }, String(Reflect.get(row, key)))
          : String(Reflect.get(row, key)))] : [])
      result.push(h('article', [
        'occurredAt' in row && [
          h('time', { datetime: row.occurredAt }, date(row.occurredAt)),
          h('strong', row.kind + ' · ' + (controlLabels[row.control]?.label ?? row.control)),
          row.progress && h('span', row.progress),
        ],
        'stage' in row && h('strong', row.stage + ' · ' + row.state),
        'action' in row && h('strong', row.action + ' · ' + row.state),
        h('details', [h('summary', '查看明細'), h('dl', { class: 'source-specs' }, fields)]),
        h('div', { class: 'row' }, [
          row.operationId && button('查看最新收據', () => lookup(row.operationId!)),
          trackTeam && 'taskId' in row && row.taskId && button('查看任務', () => run(() => inspect(row.taskId!))),
        ]),
      ]))
    }
    return result
  }
  return { reset, render, task, inspect, jobs, pendingStop, markStopping }
}
