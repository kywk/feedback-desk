import { messages } from '../locale.ts'

const zh = {
  matrix: '權限矩陣', groups: '群組', person: '人員', search: '姓名或完整使用者 ID',
  allGroups: '所有群組', allSpaces: '所有工作區', previous: '上一組工作區', next: '下一組工作區',
  unloaded: '未載入', outside: '其餘工作區未載入，請切換欄位查看。', noGrant: '無授權', readonly: '唯讀',
  edit: (person: string, space: string) => '切換至 ' + space + ' 管理 ' + person,
  failed: '無法取得完整資料，請重新讀取。', noGroups: '沒有符合條件的群組。',
  name: '群組名稱', create: '新增群組', remove: '刪除群組', preview: '預覽變更',
  hint: '群組僅供分類，變更或刪除群組不影響工作區角色。',
  roster: '群組成員（最多 1,000 人）', added: '加入名冊', removed: '移出名冊',
  conflict: '群組名稱或操作鍵衝突，請重新讀取。', changed: '群組已變更，請重讀並重新確認。',
  updated: '群組已更新。', invalid: '請確認群組名稱及成員資格。',
}
export const labels = messages(zh, {
  matrix: 'Access matrix', groups: 'Groups', person: 'Person', search: 'Name or full user ID',
  allGroups: 'All groups', allSpaces: 'All workspaces', previous: 'Previous workspaces', next: 'Next workspaces',
  unloaded: 'Not loaded', outside: 'Other workspaces are not loaded. Switch columns to view them.', noGrant: 'No access', readonly: 'Read-only',
  edit: (person, space) => 'Switch to ' + space + ' to manage ' + person,
  failed: 'Could not load complete data. Reload to try again.', noGroups: 'No matching groups.',
  name: 'Group name', create: 'Add group', remove: 'Delete group', preview: 'Preview changes',
  hint: 'Groups are for classification only. Editing or deleting a group leaves workspace roles unchanged.',
  roster: 'Group members (up to 1,000)', added: 'Members added', removed: 'Members removed',
  conflict: 'The group name or operation key conflicts. Reload to continue.', changed: 'The group changed. Reload and review again.',
  updated: 'Group updated.', invalid: 'Check the group name and member eligibility.',
})
