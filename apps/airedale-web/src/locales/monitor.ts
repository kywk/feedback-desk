import { count, messages } from '../locale.ts'

const zh = {
  task: (id: string) => '任務 ' + id,
  ticket: (id: string) => '工單 ' + id + ' · 包含同單其他任務',
  rows: (n: number) => `本頁 ${n} 筆`,
  denied: '資料不存在或已無查看權限。',
  failed: '無法讀取紀錄，請重新整理。',
  runs: '執行與收據',
  openTicket: '查看工單',
  noPermission: '無查看權限。',
  back: '返回任務',
  refresh: '重新整理',
  label: '監控項目',
  attentionHint: '列出失敗、停止中與待對帳任務。待對帳時請先核對原收據，禁止重試。',
  costCoverage: '查看成本覆蓋率',
  empty: '目前沒有可見紀錄。',
}

const en: typeof zh = {
  task: (id: string) => 'Task ' + id,
  ticket: (id: string) => 'Ticket ' + id + ' · Includes other tasks of the ticket',
  rows: (n: number) => count(n, 'record') + ' on this page',
  denied: 'The data does not exist, or you can no longer view it.',
  failed: 'Records could not be loaded. Refresh.',
  runs: 'Runs and receipts',
  openTicket: 'View ticket',
  noPermission: 'You do not have permission to view this.',
  back: 'Back to tasks',
  refresh: 'Refresh',
  label: 'Monitoring views',
  attentionHint: 'Lists tasks that failed, are stopping or need reconciliation. For reconciliation, check the original receipt first and do not retry.',
  costCoverage: 'View cost coverage',
  empty: 'No records to show.',
}

export const copy = messages(zh, en)

export const tabs = messages({
  center: '執行監控中心', sources: '來源健康', audit: '工作區稽核', agentAudit: 'AI 稽核', usage: 'AI 用量',
  all: '全部任務', queued: '排隊中', attention: '失敗或停滯',
  events: '執行事件', jobs: '工單佇列', receipts: '工單收據',
}, {
  center: 'Run center', sources: 'Source health', audit: 'Audit log', agentAudit: 'AI audit log', usage: 'AI usage',
  all: 'All tasks', queued: 'Queued', attention: 'Failed or stalled',
  events: 'Run events', jobs: 'Ticket queue', receipts: 'Ticket receipts',
})
