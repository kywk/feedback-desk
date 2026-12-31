import { messages } from '../locale.ts'

const zh = {
  confirm: (label: string) => '確認' + label,
  current: (state: string) => '目前狀態 · ' + state,
  eligible: '可加入',
  service: '服務帳號',
  active: '啟用中',
  add: '加入成員',
  updateRole: '更新角色',
  roles: '工作區直接角色',
  added: '新增角色',
  removed: '撤銷角色',
  handoff: '請先安排未完成工作的交接。失去權限後，原負責人將無法繼續處理。',
  serviceHint: '服務帳號無法擔任工作區管理員。',
  orgRole: '組織角色',
  enable: '重新啟用',
  revoke: '撤銷成員資格',
  tokensRevoked: '此操作會撤銷該成員在本工作區的既有 API 權杖。',
  orgDisabled: '此操作會停用該帳號在此組織的所有工作區資格，並撤銷相關 API 權杖。群組名冊與收藏也會清除。重新啟用不會還原原有授權。',
  selfChange: '你正在變更自己的權限。完成後將重新驗證存取權。',
  back: '返回編輯',
}

const en: typeof zh = {
  confirm: (label: string) => 'Confirm: ' + label,
  current: (state: string) => 'Current status · ' + state,
  eligible: 'Can be added',
  service: 'Service account',
  active: 'Active',
  add: 'Add member',
  updateRole: 'Update role',
  roles: 'Direct workspace roles',
  added: 'Roles added',
  removed: 'Roles revoked',
  handoff: 'Arrange a handoff for unfinished work. Anyone who loses access can no longer act on it.',
  serviceHint: 'Service accounts cannot be workspace administrators.',
  orgRole: 'Organization role',
  enable: 'Reactivate',
  revoke: 'Remove membership',
  tokensRevoked: 'This revokes the member’s existing API tokens for this workspace.',
  orgDisabled: 'This disables the account in every workspace of this organization and revokes the related API tokens. It also clears group memberships and favorites. Reactivation does not restore access.',
  selfChange: 'You are changing your own permissions. Your access is verified again afterwards.',
  back: 'Back to editing',
}

export const copy = messages(zh, en)

export const roles = messages({
  workspace_admin: '工作區管理員', developer: '開發者', reviewer: '審查者', viewer: '檢視者', reporter: '報案人',
}, {
  workspace_admin: 'Workspace administrator', developer: 'Developer', reviewer: 'Reviewer', viewer: 'Viewer', reporter: 'Reporter',
})

export const orgRoles = messages({ member: '一般成員', organization_admin: '組織管理員' }, { member: 'Member', organization_admin: 'Organization administrator' })
