export const statuses: Record<string, string> = {
  new: '新進', open: '待處理', in_progress: '處理中', waiting: '等待回覆',
  resolved: '已解決', closed: '已結案', cancelled: '已取消',
}
export const health: Record<string, string> = {
  ready: '正常', degraded: '部分異常', unavailable: '無法使用', disabled: '已停用', unknown: '未知',
}
export const kinds: Record<string, string> = {
  builtin: '內建', airedale: 'Airedale', jira: 'Jira', gitlab: 'GitLab',
}
export const controlLabels: Record<string, { label: string, tone: string }> = {
  active: { label: '處理中', tone: 'neutral' },
  manual_takeover: { label: '人工接手', tone: 'warn' },
  paused: { label: '已暫停', tone: 'neutral' },
  blocked: { label: '已封鎖', tone: 'danger' },
  cancelled: { label: '已取消', tone: 'neutral' },
  reconciling: { label: '對帳中', tone: 'neutral' },
}
export const statusTone = (status?: string) => {
  if (status === 'resolved' || status === 'closed') return 'ok'
  if (status === 'in_progress') return 'accent'
  if (status === 'waiting') return 'warn'
  if (status === 'cancelled') return 'neutral'
  return 'neutral'
}
const timestamp = new Intl.DateTimeFormat('zh-TW', { dateStyle: 'short', timeStyle: 'short' })
export function date(iso: string) {
  const time = Date.parse(iso)
  return Number.isNaN(time) ? 'Invalid Date' : timestamp.format(time)
}
