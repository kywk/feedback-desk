import { messages } from '../locale.ts'

export const desktop = messages({
  purpose: '登入後，請確認是否允許 Duke 桌面版使用你的帳號。',
  heading: '授權 Duke 桌面版',
  prompt: '同意後，Duke 可在這台裝置上以你的身分使用 Airedale。若你沒有發起這次連線，請拒絕。',
  issuer: '站台', account: '帳號', device: '裝置', client: '應用程式', scope: '授權範圍', expiry: '請於此時間前決定',
  approve: '同意', deny: '拒絕', sending: '正在送出決定…',
  failed: '無法確認授權請求。請回到 Duke 重新開始。',
  unknown: '無法確認授權結果。請回到 Duke 查看連線狀態。',
}, {
  purpose: 'Sign in to review a request from Duke desktop to use your account.',
  heading: 'Authorize Duke desktop',
  prompt: 'Approval lets Duke use Airedale on this device as you. Deny this request if you did not start it.',
  issuer: 'Site', account: 'Account', device: 'Device', client: 'Application', scope: 'Scope', expiry: 'Decide by',
  approve: 'Approve', deny: 'Deny', sending: 'Submitting your decision…',
  failed: 'Unable to verify this request. Start again in Duke.',
  unknown: 'Unable to confirm the result. Check the connection in Duke.',
})
