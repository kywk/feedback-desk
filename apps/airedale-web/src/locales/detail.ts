import { messages } from '../locale.ts'

const zh = {
  case: '案件與對話',
  analysis: 'AI 分析與修復',
  links: '關聯與知識',
  reloaded: '已重新讀取案件，請確認最新狀態。',
  abilities: (names: string) => '可用能力 · ' + names,
  noAbilities: '目前無可用操作',
  original: (source: string) => source + ' 原單',
  sourceVersion: (version: string) => '來源版本 ' + version + ' · 結案與重開請至來源系統操作。',
  ticketView: (mode: string) => '工單' + mode,
  denied: '無法存取此工單或權限已變更，已清除內容。',
  changed: '案件已更新，請重新讀取。',
  failed: '無法讀取工單與對話，請重新讀取。',
  highRisk: '高風險',
  content: '案件內容',
  originalReport: '報案原文',
  steps: (value?: string | number) => '重現步驟 · ' + value,
  expected: (value?: string | number) => '預期結果 · ' + value,
  impact: (value?: string | number) => '影響範圍 · ' + value,
  current: '最新報案內容',
  progress: '處理進度與責任',
  assignee: '負責人',
  unassigned: '尚未指派',
  backToList: '返回清單',
  view: '檢視方式',
  loading: '讀取工單中…',
}

const en: typeof zh = {
  case: 'Case and conversation',
  analysis: 'AI analysis and repair',
  links: 'Links and knowledge',
  reloaded: 'The case was reloaded. Check its latest status.',
  abilities: (names: string) => 'Available actions · ' + names,
  noAbilities: 'No actions available',
  original: (source: string) => source + ' ticket',
  sourceVersion: (version: string) => 'Source version ' + version + ' · Close or reopen it in the source system.',
  ticketView: (mode: string) => 'Ticket · ' + mode,
  denied: 'This ticket is not accessible or your access changed. The content was cleared.',
  changed: 'The case was updated. Reload it.',
  failed: 'The ticket and conversation could not be loaded. Reload them.',
  highRisk: 'High risk',
  content: 'Case content',
  originalReport: 'Original report',
  steps: (value?: string | number) => 'Steps to reproduce · ' + value,
  expected: (value?: string | number) => 'Expected result · ' + value,
  impact: (value?: string | number) => 'Impact · ' + value,
  current: 'Latest report',
  progress: 'Progress and ownership',
  assignee: 'Assignee',
  unassigned: 'Unassigned',
  backToList: 'Back to list',
  view: 'View',
  loading: 'Loading ticket…',
}

export const copy = messages(zh, en)

export const capabilities = messages({
  report: '報案', sync: '同步', comment: '留言', assign: '指派', takeover: '接手', analyze: '分析',
  investigate: '調查', repair: '修復', test: '測試', push: '推送', merge_request: '提出合併請求', manage_sources: '管理來源',
}, {
  report: 'Report', sync: 'Sync', comment: 'Comment', assign: 'Assign', takeover: 'Take over', analyze: 'Analyze',
  investigate: 'Investigate', repair: 'Fix', test: 'Test', push: 'Push', merge_request: 'Open merge requests', manage_sources: 'Manage sources',
})
