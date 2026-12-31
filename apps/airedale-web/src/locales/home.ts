import { messages } from '../locale.ts'

const zh = {
  workbench: '處理工作台',
  handoffs: '待接手',
  reviews: '待核准',
  stuck: 'AI 失敗或停滯',
  urgent: '重大及逾期案件',
  reporting: '報案中心',
  needsInput: '待補件',
  needsConfirmation: '待驗收',
  recent: '最近報案',
  administration: '工作區管理',
  overview: '工作區概況',
  efficiency: '處理效率',
  usage: 'AI 用量與成本',
  sources: '來源健康',
}

const en: typeof zh = {
  workbench: 'Workbench',
  handoffs: 'Ready to take over',
  reviews: 'Awaiting approval',
  stuck: 'AI failed or stalled',
  urgent: 'Major and overdue cases',
  reporting: 'Reporting',
  needsInput: 'Needs information',
  needsConfirmation: 'Awaiting confirmation',
  recent: 'Recent reports',
  administration: 'Workspace administration',
  overview: 'Workspace overview',
  efficiency: 'Handling efficiency',
  usage: 'AI usage and cost',
  sources: 'Source health',
}

export const copy = messages(zh, en)
