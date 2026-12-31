import { count, messages } from '../locale.ts'

const zh = {
  attempts: (n: number, id: string) => ' · 已嘗試 ' + n + ' 次 · ' + id,
  endpoint: (id: string) => ' · 端點 ' + id,
  subscribed: '訂閱已受理，請保存訂閱 ID 以供日後查詢。',
  replayed: '重送已受理，請重新查詢確認送達狀態。',
  unsubscribed: '撤銷訂閱已受理。',
  title: '我的通知訂閱',
  endpointId: '已核准並驗證的端點 ID',
  create: '建立訂閱',
  id: '訂閱 ID',
  find: '查詢訂閱',
  list: '查詢通知',
  confirmRevoke: '確認撤銷訂閱',
  revoke: '撤銷訂閱',
  empty: '目前沒有通知。',
  reason: '重送原因',
  replay: '重送通知',
  next: '下一頁通知',
}

const en: typeof zh = {
  attempts: (n: number, id: string) => ' · ' + count(n, 'attempt') + ' · ' + id,
  endpoint: (id: string) => ' · Endpoint ' + id,
  subscribed: 'Subscription accepted. Save its ID so you can look it up later.',
  replayed: 'Resend accepted. Search again to check delivery.',
  unsubscribed: 'Unsubscribe request accepted.',
  title: 'My notification subscriptions',
  endpointId: 'Approved and verified endpoint ID',
  create: 'Create subscription',
  id: 'Subscription ID',
  find: 'Find subscription',
  list: 'Show notifications',
  confirmRevoke: 'Confirm subscription removal',
  revoke: 'Remove subscription',
  empty: 'No notifications.',
  reason: 'Reason for resending',
  replay: 'Resend notification',
  next: 'Next page of notifications',
}

export const copy = messages(zh, en)

export const states = messages({ pending: '等待傳送', delivered: '已送達', quarantined: '已隔離' }, { pending: 'Waiting to send', delivered: 'Delivered', quarantined: 'Quarantined' })
