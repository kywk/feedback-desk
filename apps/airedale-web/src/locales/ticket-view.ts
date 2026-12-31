import { messages } from '../locale.ts'

const zh = {
  publicProgress: '公開進度',
  open: (key: string) => '開啟 ' + key + ' 詳情',
  unread: '未讀',
  view: '檢視方式',
  list: '清單',
  board: '看板',
  case: '案件',
  updated: '最後更新',
  empty: '沒有案件',
}

const en: typeof zh = {
  publicProgress: 'Public progress',
  open: (key: string) => 'Open ' + key,
  unread: 'Unread',
  view: 'View',
  list: 'List',
  board: 'Board',
  case: 'Case',
  updated: 'Last updated',
  empty: 'No cases',
}

export const copy = messages(zh, en)

// The same words as the Husky board.
export const columns = messages({
  todo: '待處理', active: '處理中', waiting: '等待回覆', done: '已完成',
}, {
  todo: 'To do', active: 'In progress', waiting: 'Waiting', done: 'Done',
})

export const publicStages = messages({ received: '已受理', processing: '處理中', waiting_input: '待補件',
  waiting_confirmation: '待驗收', accepted: '驗收通過', closed: '來源已結案' }, {
  received: 'Received', processing: 'In progress', waiting_input: 'Awaiting input',
  waiting_confirmation: 'Awaiting confirmation', accepted: 'Accepted', closed: 'Closed at the source',
})
