import { defineComponent, h, ref, shallowRef, watch } from 'vue'
import { AccessError, type Client } from '../api.ts'
import { auditRows, usageRows } from './records.ts'
import './monitoring.css'

type Props = { client: Client, id: string, denied: (status: number) => void }
const pageSize = 20

export const AgentMonitoring = defineComponent((props: Props) => {
  const audit = ref(false)
  const refresh = ref(0)
  const page = ref(0)
  const rows = shallowRef<string[][]>([])
  const status = ref('')
  const busy = ref(false)
  watch([() => props.client, () => props.id, audit, refresh], async (_, __, cleanup) => {
    let current = true
    cleanup(() => { current = false })
    page.value = 0
    rows.value = []
    busy.value = true
    status.value = '載入中…'
    try {
      const api = props.client.agents(props.id)
      const data = audit.value ? auditRows(await api.audit()) : usageRows(await api.usage())
      if (!current) return
      rows.value = data
      status.value = data.length ? '' : audit.value ? '尚無稽核紀錄。' : '尚無用量紀錄。'
    } catch (error) {
      if (!current) return
      status.value = '無法載入紀錄，請重新整理。'
      if (error instanceof AccessError && [401, 403, 404].includes(error.status)) props.denied(error.status)
    } finally {
      if (current) busy.value = false
    }
  }, { immediate: true })

  return () => {
    const start = page.value * pageSize
    const total = rows.value.length
    const fields = audit.value ? ['時間', '操作', '結果', '操作人代碼', '請求代碼']
      : ['用途', '來源', '項目', '累計用量', '嘗試代碼']
    return h('section', { class: 'agent-monitor', 'aria-label': 'AI 服務監控' }, [
      h('div', { class: 'controls' }, [
        ...['用量', '稽核紀錄'].map((label, i) => h('button', {
          type: 'button', 'aria-pressed': audit.value === Boolean(i), onClick: () => { audit.value = Boolean(i) },
        }, label)),
        h('button', { type: 'button', disabled: busy.value, onClick: () => refresh.value++ }, '重新整理'),
      ]),
      h('p', { role: 'status' }, status.value || `第 ${start + 1}–${Math.min(start + pageSize, total)} 筆，共 ${total} 筆`),
      ...rows.value.slice(start, start + pageSize).map(row => h('dl', row.map((cell, i) =>
        h('div', [h('dt', fields[i]), h('dd', cell)])))),
      total > pageSize && h('div', { class: 'controls' }, [
        h('button', { type: 'button', disabled: !start, onClick: () => page.value-- }, '上一頁'),
        h('button', { type: 'button', disabled: start + pageSize >= total, onClick: () => page.value++ }, '下一頁'),
      ]),
    ])
  }
}, { props: ['client', 'id', 'denied'] })
