import { count, messages } from '../locale.ts'

const zh = {
  pageInfo: (page: number, n: number) => '第 ' + page + ' 頁 · 本頁 ' + n + ' 筆',
  lanesInfo: '各欄僅計本頁',
  loadFailed: '無法載入案件，請重試。',
  denied: '無法存取案件或權限已變更，已清除內容。',
  searchHint: '搜尋單號或標題',
  allSources: '所有來源',
  progress: '進度',
  allProgress: '全部進度',
  urgency: '重大、期限或優先度',
  anyUrgency: '不限急迫度',
  criticalOrOverdue: '重大（S1）或逾期',
  overdue: '已逾期',
  unreadOnly: '只看未讀',
  refresh: '重新整理',
  query: '查詢',
  follow: '追蹤',
  handover: '人工介入',
  review: '審查',
  suggestion: (value?: string | number) => 'AI 建議 · ' + value,
  risk: (value?: string | number) => '風險 · ' + value,
  impact: (value?: string | number) => '決策影響 · ' + value,
  filterMine: '篩選指派給我的工單',
  filterWaiting: '篩選等待接手的工單',
  backToQueue: '返回決策佇列',
  results: '查詢結果',
  loading: '載入中…',
  empty: '本頁沒有符合條件的案件。',
}

const en: typeof zh = {
  pageInfo: (page: number, n: number) => 'Page ' + page + ' · ' + count(n, 'case') + ' on this page',
  lanesInfo: 'Column counts cover this page only',
  loadFailed: 'Cases could not be loaded. Try again.',
  denied: 'This case is not accessible or your access changed. The content was cleared.',
  searchHint: 'Search by number or title',
  allSources: 'All sources',
  progress: 'Progress',
  allProgress: 'All progress',
  urgency: 'Severity, due date or priority',
  anyUrgency: 'Any urgency',
  criticalOrOverdue: 'Critical (S1) or overdue',
  overdue: 'Overdue',
  unreadOnly: 'Unread',
  refresh: 'Refresh',
  query: 'Search',
  follow: 'Follow up',
  handover: 'Needs a person',
  review: 'Review',
  suggestion: (value?: string | number) => 'AI suggestion · ' + value,
  risk: (value?: string | number) => 'Risk · ' + value,
  impact: (value?: string | number) => 'Decision impact · ' + value,
  filterMine: 'Filter tickets assigned to me',
  filterWaiting: 'Filter tickets waiting for takeover',
  backToQueue: 'Back to decision queue',
  results: 'Search results',
  loading: 'Loading…',
  empty: 'No matching cases on this page.',
}

export const copy = messages(zh, en)

export const modes = messages({
  split: '詳情', panel: '面板', page: '單頁',
}, {
  split: 'Details', panel: 'Panel', page: 'Full page',
})
