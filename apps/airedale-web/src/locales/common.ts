import { messages } from '../locale.ts'

// Words that several pages share. Everything else belongs to the table of its page.
const zh = {
  cancel: '取消',
  confirm: '確認',
  complete: '完成',
  search: '搜尋',
  reload: '重新讀取',
  reading: '讀取中…',
  working: '處理中…',
  sending: '送出中…',
  disable: '停用',
  disabled: '已停用',
  enabled: '已啟用',
  revoked: '已撤銷',
  unavailable: '無法使用',
  nextPage: '下一頁',
  previousPage: '上一頁',
  none: '無',
  organization: '組織',
  workspace: '工作區',
  source: '來源',
  builtin: '內建',
  priority: '優先度',
  state: '狀態',
}

const en: typeof zh = {
  cancel: 'Cancel',
  confirm: 'Confirm',
  complete: 'Done',
  search: 'Search',
  reload: 'Reload',
  reading: 'Loading…',
  working: 'Working…',
  sending: 'Sending…',
  disable: 'Disable',
  disabled: 'Disabled',
  enabled: 'Enabled',
  revoked: 'Revoked',
  unavailable: 'Unavailable',
  nextPage: 'Next page',
  previousPage: 'Previous page',
  none: 'None',
  organization: 'Organization',
  workspace: 'Workspace',
  source: 'Source',
  builtin: 'Built-in',
  priority: 'Priority',
  state: 'Status',
}

export const common = messages(zh, en)
