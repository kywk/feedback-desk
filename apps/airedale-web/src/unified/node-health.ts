import { h, onBeforeUnmount, ref, watch } from 'vue'
import { numbers } from '../locale.ts'
import { node as t } from '../locales/node-health.ts'
import { copy } from '../locales/sdlc-work.ts'
import type { Schema } from './api.ts'
import { button, time } from './controls.ts'
import { icon } from './icons.ts'

export type NodeTarget = Pick<Schema['NodeAlert'], 'workspaceId' | 'workflowVersionId' | 'nodeId'>
type Health = Schema['NodeHealth']
const number = numbers()
const count = (n: number | null) => n == null ? t.missing : number(n)
export const queueLabel = (n: number | null) => t.queued + ' ' + count(n)
const deadline = (row: Health) => Date.parse(row.expiresAt ?? '')

// One clock per view. Expire later rows even while a previous refresh is pending.
export function healthClock(rows: () => Health[], refresh: () => Promise<void>) {
  const now = ref(Date.now())
  let timer: ReturnType<typeof setTimeout>
  let pending = false
  function tick() {
    clearTimeout(timer)
    now.value = Date.now()
    let next = Infinity
    for (const row of rows()) {
      const end = deadline(row)
      if (end > now.value) next = Math.min(next, end)
    }
    if (Number.isFinite(next)) timer = setTimeout(expire, Math.min(next - now.value, 2147483647))
  }
  async function expire() {
    tick()
    if (pending) return
    pending = true
    try { await refresh() } finally { pending = false }
  }
  watch(rows, data => {
    tick()
    // A stale response must not trigger a tight retry loop.
    if (!pending && data.some(row => deadline(row) <= now.value)) void expire()
  })
  onBeforeUnmount(() => clearTimeout(timer))
  return now
}

export function healthSummary(row: Health, now: number, trace?: () => void) {
  const live = ['offline', 'partial_offline', 'busy', 'online'].includes(row.status)
  const expired = deadline(row) <= now || live && (!(deadline(row) > now) ||
    !Number.isFinite(Date.parse(row.observedAt ?? '')) ||
    [row.online, row.total, row.reserved, row.capacity, row.available].some(n => n == null))
  const status = expired ? 'unknown' : row.status
  const alert = status === 'offline' || status === 'partial_offline'
  const ratio = (n: number | null, total: number | null) =>
    expired || n == null && total == null ? t.missing : count(n) + '/' + count(total)
  return h('div', { class: 'node-health', key: row.workflowVersionId }, [
    h('strong', [icon(alert ? 'alert' : 'spark'), t.service + ' · ' + t[status], row.shared && ' · ' + t.shared]),
    h('small', { title: row.workflowVersionId }, copy.workflowVersion(row.workflowVersionId.slice(-8))),
    h('small', [t.online + ' ' + ratio(row.online, row.total),
      t.reserved + ' ' + ratio(row.reserved, row.capacity),
      t.available + ' ' + count(expired ? null : row.available), queueLabel(expired ? null : row.queued)].join(' · ')),
    h('small', [t.observed + ' ', row.observedAt
      ? h('time', { datetime: row.observedAt, title: row.observedAt }, time(row.observedAt)) : t.missing]),
    alert && trace && button(t.trace, trace),
  ])
}
