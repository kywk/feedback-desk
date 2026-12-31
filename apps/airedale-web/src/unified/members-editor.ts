import { defineComponent, h, ref, type PropType } from 'vue'
import type { Schema } from './api.ts'
import { button, select } from './controls.ts'

export type Scope = 'workspace' | 'organization' | 'service'
export type Account = Schema['OrganizationMemberView'] | Schema['MemberView'] | Schema['ServiceAccount']
export type Change = Schema['Membership'] | Schema['OrganizationMembership'] | Schema['AccountState']
type Role = Schema['Membership']['roles'][number]
const roles: Record<Role, string> = {
  workspace_admin: '工作區管理員', developer: '開發者', reviewer: '審查者', viewer: '檢視者', reporter: '報案人',
}
const orgRoles = { member: '一般成員', organization_admin: '組織管理員' }
export function summary(row: Account) {
  if ('roles' in row) return row.roles.map(role => roles[role]).join('、')
  if (row.state === 'eligible') return '可加入'
  const role = 'kind' in row && row.kind === 'human' ? orgRoles[row.role] : '服務帳號'
  return role + ' · ' + (row.state === 'active' ? '啟用中' : '已停用')
}

export const MemberEditor = defineComponent({
  props: {
    row: { type: Object as PropType<Account>, required: true },
    scope: { type: String as PropType<Scope>, required: true },
    self: Boolean,
    save: { type: Function as PropType<(change?: Change) => void>, required: true },
    close: { type: Function as PropType<() => void>, required: true },
  },
  setup(p) {
    const { row, scope } = p
    const workspace = scope === 'workspace'
    const eligible = 'state' in row && row.state === 'eligible'
    const disabled = 'state' in row && row.state === 'disabled'
    const selected = ref<Role[]>('roles' in row ? [...row.roles] : [])
    const role = ref('role' in row ? row.role : 'member')
    const confirm = ref<{ label: string; body?: Change }>()
    function review(label: string, body?: Change) {
      confirm.value = { label, body }
    }
    function organizationChange(state: Schema['AccountState']['state']): Change {
      return scope === 'service' ? { state } : { role: role.value, state }
    }
    function edit() {
      const unchanged = 'roles' in row && row.roles.length === selected.value.length &&
        row.roles.every(r => selected.value.includes(r))
      const label = eligible ? '加入成員' : '更新角色'
      return [
        workspace && h('fieldset', { class: 'members-roles' }, [
          h('legend', '工作區角色（至少一項）'),
          ...(Object.keys(roles) as Role[]).map(r => h('label', { class: 'row' }, [
            h('input', { type: 'checkbox', checked: selected.value.includes(r), onChange(e: Event) {
              selected.value = (e.target as HTMLInputElement).checked
                ? [...selected.value, r] : selected.value.filter(v => v !== r)
            } }), roles[r],
          ])),
          h('small', '服務帳號無法擔任工作區管理員。'),
        ]),
        scope === 'organization' && h('label', ['組織角色', select('組織角色', role.value,
          Object.entries(orgRoles).map(([value, label]) => ({ value, label })),
          v => { role.value = v as typeof role.value })]),
        h('div', { class: 'row' }, [
          workspace && button(label, () => review(label, { roles: selected.value }), true, !selected.value.length || unchanged),
          scope === 'organization' && !disabled && button(label, () => review(label, organizationChange('active')),
            true, 'role' in row && row.role === role.value),
          !workspace && !eligible && button(disabled ? '重新啟用' : '停用',
            () => review(disabled ? '重新啟用' : '停用', disabled ? organizationChange('active')
              : 'role' in row ? { role: row.role, state: 'disabled' } : { state: 'disabled' })),
          !eligible && scope !== 'service' && button('撤銷成員資格', () => review('撤銷成員資格')),
          button('取消', p.close),
        ]),
      ]
    }
    function confirmation({ label, body }: { label: string; body?: Change }) {
      const revoke = !body || ('state' in body && body.state === 'disabled')
      return [
        h('strong', label + (body && 'roles' in body ? ' · ' + body.roles.map(r => roles[r]).join('、')
          : body && 'role' in body ? ' · ' + orgRoles[body.role] : '')),
        workspace && !eligible && h('p', '此操作會撤銷該成員在本工作區的既有 API 權杖。'),
        !workspace && revoke && h('p', '此操作會停用該帳號在此組織的所有工作區資格，並撤銷相關 API 權杖。重新啟用後須另行加入工作區。'),
        p.self && h('p', '你正在變更自己的權限。完成後將重新驗證存取權。'),
        h('div', { class: 'row' }, [
          button('確認' + label, () => p.save(body), true),
          button('返回編輯', () => { confirm.value = undefined }),
        ]),
      ]
    }
    return () => h('section', { class: 'ds-panel stack narrow' }, [
      h('h2', row.displayName), h('small', row.userId), h('p', '目前狀態 · ' + summary(row)),
      ...(confirm.value ? confirmation(confirm.value) : edit()),
    ])
  },
})
