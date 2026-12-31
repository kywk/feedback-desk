import { messages } from '../locale.ts'

export const hub = messages({
  mine: '我的工作', scope: '工作區 · 等我處理', back: '返回工作總覽',
  discard: '可能有尚未送出的輸入。要放棄並離開嗎？',
  search: '搜尋工作區或代號', role: '我的角色', verify: '進入後確認',
  saved: '已收藏', add: '收藏', remove: '取消收藏', up: '上移',
  pending: '收藏結果待查，請查核原收據。', check: '查核收藏結果', committed: '已確認收藏變更。',
  conflict: '收藏已變更，請核對最新順序。', denied: '無法存取，請重新確認權限。',
  failed: '無法取得資料，請重試。', changed: '資料已變更，請重新整理。',
  kind: '責任類別', ticket: '工單', node: '流程節點', next: '下一步', wait: '已等待',
  empty: '沒有符合條件的項目。', clear: '清除篩選', more: '載入更多', updated: '更新時間',
}, {
  mine: 'My work', scope: 'Workspaces · Requires me', back: 'Back to work overview',
  discard: 'You may have unsent changes. Discard them and leave?',
  search: 'Search by workspace or code', role: 'My roles', verify: 'Check on entry',
  saved: 'Favorites', add: 'Add favorite', remove: 'Remove favorite', up: 'Move up',
  pending: 'Favorite changes are unconfirmed. Check the original receipt.', check: 'Check receipt', committed: 'Favorite changes confirmed.',
  conflict: 'Favorites changed. Check the latest order.', denied: 'Access denied. Check your permissions.',
  failed: 'Could not load data. Try again.', changed: 'Data changed. Refresh the list.',
  kind: 'Responsibility', ticket: 'Ticket', node: 'Workflow node', next: 'Next step', wait: 'Waiting time',
  empty: 'No matching items.', clear: 'Clear filters', more: 'Load more', updated: 'Updated',
})
