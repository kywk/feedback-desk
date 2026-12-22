import { workspacePermissions } from './workbench/permissions.ts'
import { h, shallowRef, type VNodeChild } from 'vue'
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

export function useTracking(client: Client, id: string, space: Schema['Workspace'],
  run: (job: () => Promise<void>) => void) {
  const task = shallowRef<Awaited<ReturnType<Client['task']>>>()
  const heading = shallowRef('')
  const rows = shallowRef<Row[]>()
  const { trackTeam, cancelTask } = workspacePermissions(space)
  function reset() {
    rows.value = undefined
    task.value = undefined
  }

  function render(tid: string, busy: boolean, stop: () => void) {
    const button = (label: string, onClick: () => void) => h('button', { type: 'button', disabled: busy, onClick }, label)
    const query = (title: string, load: () => Promise<Row[]>) => run(async () => {
      reset()
      heading.value = title
      rows.value = await load()
    })
    const lookup = (op: string) => query('操作收據', async () => [await client.operation(id, op)])
    const current = task.value?.item
    const result: VNodeChild[] = [
      h('h3', '操作追蹤'),
      form(busy, data => lookup(value(data, 'operationId')), [
        field('操作 ID', 'operationId', uuid), h('button', '查詢收據'),
      ]),
      trackTeam && h('div', { class: 'row' }, [
        button('事件紀錄', () => query('事件紀錄', () => client.events(id, tid))),
        button('排程工作', () => query('排程工作', () => client.jobs(id, tid))),
        button('工單收據', () => query('工單收據', () => client.receipts(id, tid))),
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
        h('dl', { class: 'source-specs' }, fields),
        h('div', { class: 'row' }, [
          row.operationId && button('查看最新收據', () => lookup(row.operationId!)),
          'taskId' in row && row.taskId && button('查看任務', () => run(async () => {
            task.value = undefined
            task.value = await client.task(id, row.taskId!)
          })),
          'taskId' in row && current && current.taskId === row.taskId && [
            h('strong', current.role + ' · ' + current.state),
            cancelTask && !['completed', 'failed', 'cancelled', 'cancelling'].includes(current.state)
              && button('取消任務', stop),
          ],
        ]),
      ]))
    }
    return result
  }
  return { reset, render, task }
}
