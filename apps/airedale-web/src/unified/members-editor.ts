import { defineComponent, h, ref, type PropType } from 'vue'
import type { Schema } from './api.ts'
import { button, select } from './controls.ts'
import { copy, orgRoles, roles } from '../locales/members-editor.ts'
import { common } from '../locales/common.ts'
import { list } from '../locale.ts'

export type Scope = 'workspace' | 'organization' | 'service'
export type Account = Schema['OrganizationMemberView'] | Schema['MemberView'] | Schema['ServiceAccount']
export type Change = Schema['Membership'] | Schema['OrganizationMembership'] | Schema['AccountState']
type Role = Schema['Membership']['roles'][number]
export function summary(row: Account) {
  if ('roles' in row) return list(row.roles.map(role => roles[role]))
  if (row.state === 'eligible') return copy.eligible
  const role = 'kind' in row && row.kind === 'human' ? orgRoles[row.role] : copy.service
  return role + ' · ' + (row.state === 'active' ? copy.active : common.disabled)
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
    const confirm = ref<{ label: () => string; body?: Change }>()
    function review(label: () => string, body?: Change) {
      confirm.value = { label, body }
    }
    function organizationChange(state: Schema['AccountState']['state']): Change {
      return scope === 'service' ? { state } : { role: role.value, state }
    }
    function edit() {
      const unchanged = 'roles' in row && row.roles.length === selected.value.length &&
        row.roles.every(r => selected.value.includes(r))
      const action = () => eligible ? copy.add : copy.updateRole
      const label = action()
      return [
        workspace && h('fieldset', { class: 'members-roles' }, [
          h('legend', copy.roles),
          ...(Object.keys(roles) as Role[]).map(r => h('label', { class: 'row' }, [
            h('input', { type: 'checkbox', checked: selected.value.includes(r), onChange(e: Event) {
              selected.value = (e.target as HTMLInputElement).checked
                ? [...selected.value, r] : selected.value.filter(v => v !== r)
            } }), roles[r],
          ])),
          h('small', copy.serviceHint),
        ]),
        scope === 'organization' && h('label', [copy.orgRole, select(copy.orgRole, role.value,
          Object.entries(orgRoles).map(([value, label]) => ({ value, label })),
          v => { role.value = v as typeof role.value })]),
        h('div', { class: 'row' }, [
          workspace && button(label, () => review(action, { roles: selected.value }), true, !selected.value.length || unchanged),
          scope === 'organization' && !disabled && button(label, () => review(action, organizationChange('active')),
            true, 'role' in row && row.role === role.value),
          !workspace && !eligible && button(disabled ? copy.enable : common.disable,
            () => review(() => disabled ? copy.enable : common.disable, disabled ? organizationChange('active')
              : 'role' in row ? { role: row.role, state: 'disabled' } : { state: 'disabled' })),
          !eligible && scope !== 'service' && button(copy.revoke, () => review(() => copy.revoke)),
          button(common.cancel, p.close),
        ]),
      ]
    }
    function confirmation({ label: action, body }: { label: () => string; body?: Change }) {
      const label = action()
      const revoke = !body || ('state' in body && body.state === 'disabled')
      return [
        h('strong', label + (body && 'roles' in body ? ' · ' + list(body.roles.map(r => roles[r]))
          : body && 'role' in body ? ' · ' + orgRoles[body.role] : '')),
        workspace && !eligible && h('p', copy.tokensRevoked),
        !workspace && revoke && h('p', copy.orgDisabled),
        p.self && h('p', copy.selfChange),
        h('div', { class: 'row' }, [
          button(copy.confirm(label), () => p.save(body), true),
          button(copy.back, () => { confirm.value = undefined }),
        ]),
      ]
    }
    return () => h('section', { class: 'ds-panel stack narrow' }, [
      h('h2', row.displayName), h('small', row.userId), h('p', copy.current(summary(row))),
      ...(confirm.value ? confirmation(confirm.value) : edit()),
    ])
  },
})
