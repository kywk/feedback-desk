import { messages } from '../locale.ts'

const zh = {
  accepted: (key: string) => key + ' 已受理。',
  acceptedStopping: (key: string) => key + ' 已受理，AI 停止中。',
  fromTo: (from: string, to: string) => '從「' + from + '」移至「' + to + '」',
  takeover: '人工接手並停止本機 AI',
  changed: '案件或權限已變更，請重新確認。',
  noVersion: '未取得有效版本，未送出操作。',
  uncertain: '無法確認操作結果，請核對最新狀態。',
  reconcile: '來源對帳',
  external: '外部來源 · 唯讀',
  move: (value?: string | number) => '移動 ' + value,
  moveTo: '移動至…',
  confirmTakeover: '確認接手',
  confirmReconcile: '確認對帳',
  confirmMove: '確認移動',
  reconcileTitle: '確認來源對帳',
  takeoverHint: '接手整單後停止本機 AI，在途任務可能仍在停止中。原單狀態不變，請至來源系統處理與結案。',
  answer: '公開解答（必填）',
}

const en: typeof zh = {
  accepted: (key: string) => key + ' accepted.',
  acceptedStopping: (key: string) => key + ' accepted. AI is stopping.',
  fromTo: (from: string, to: string) => 'From ' + from + ' to ' + to,
  takeover: 'Take over and stop local AI',
  changed: 'The case or your access changed. Confirm again.',
  noVersion: 'No valid version was received, so nothing was sent.',
  uncertain: 'The result could not be confirmed. Check the latest status.',
  reconcile: 'Reconcile with source',
  external: 'External source · Read-only',
  move: (value?: string | number) => 'Move ' + value,
  moveTo: 'Move to…',
  confirmTakeover: 'Confirm takeover',
  confirmReconcile: 'Confirm reconciliation',
  confirmMove: 'Confirm move',
  reconcileTitle: 'Confirm source reconciliation',
  takeoverHint: 'Taking over the entire ticket stops local AI. Tasks already running may still be stopping. The original ticket keeps its status, so handle and close it in the source system.',
  answer: 'Public answer (required)',
}

export const copy = messages(zh, en)

export const labels = messages({
  takeover: '由我接手整單並停止 AI 處理',
  request_confirmation: '公開回覆並請報案人驗收',
  reconcile: '只重讀來源狀態。結案和重開須在來源系統操作。',
  close: '結案並停止後續處理',
  reopen: '重開新一輪，不自動恢復 AI',
}, {
  takeover: 'Take over the entire ticket and stop AI',
  request_confirmation: 'Reply publicly and ask the reporter to confirm',
  reconcile: 'Only re-reads the source status. Close or reopen the ticket in the source system.',
  close: 'Close and stop further work',
  reopen: 'Reopen as a new round. AI does not resume by itself.',
})
