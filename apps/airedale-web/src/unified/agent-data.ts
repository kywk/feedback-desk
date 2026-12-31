import { h } from 'vue'
import { ApiError, type Schema } from './api.ts'
import { field, select, type Option } from './controls.ts'

export type Resources = Schema['AgentResources']
export type Change = Schema['AgentChange']
export type Stage = Schema['StageDispatch']
export type Skill = Schema['SkillVersion']
export type Eligibility = Schema['StageEligibility']
export const nodeKey = /^[A-Za-z][A-Za-z0-9_-]{0,63}$/
export const scopes = { personal: '個人', organization: '組織共用', workspace: '工作區', external: '外部' }
export const reviews = { pending: '待審', approved: '已核准', rejected: '已拒絕', revoked: '已撤銷' }
export const blockers = {
  unauthorized: '未授權', unapproved: '未核准', offline: '離線', stale: '目錄過期', timeout: '連線逾時',
  role: '角色不符', missing_skill: '缺少技能版本', revoked_skill: '技能已撤銷', capability: '能力不足',
  tool: '工具不符', data_level: '資料層級不符', egress: '禁止外送', capacity: '容量已滿', budget: '額度不足',
  depth: '超過拆分深度', business: '需人工判斷', reconciliation: '待對帳',
} satisfies Record<Schema['DispatchBlocker'], string>
export function eligibility(e?: Eligibility) {
  if (!e) return '資格未確認'
  if (e.eligible) return '符合資格'
  return ['不合格', ...e.reasons.map(r => blockers[r]), ...e.missingSkillVersionIds].join(' · ')
}
export const list = (items: string[]) => items.join('、') || '無'
export const binding = (key: Schema['AgentCatalogKey']) => key.connectionId + ' · v' + key.bindingVersion
export function instanceName(r: Resources, id: string) {
  const instance = r.instances.find(i => i.instanceId === id)
  const def = r.definitions.find(d => d.definitionId === instance?.definitionId)
  return def ? def.name + ' · ' + id : id
}
export function checkResources(r: Resources) {
  if (r.synthetic !== true) throw new ApiError(403)
  return r
}
export function recorded(data: { receipt: Schema['SdlcReceipt'] }) {
  if (data.receipt?.state !== 'recorded' || !data.receipt.receiptId) throw new ApiError(502)
  return data.receipt.receiptId
}
export function picker(label: string, value: string, options: Option[], set: (value: string) => void) {
  return h('label', [label, select(label, value, options, set)])
}
export function choice<T extends string>(label: string, value: T, names: Record<T, string>, set: (v: T) => void) {
  return picker(label, value, Object.keys(names).map(k => ({ value: k, label: names[k as T] })), v => set(v as T))
}
export const numberField = (label: string, value: number, set: (v: number) => void, min = 0) =>
  h('label', [label, h('input', { type: 'number', min, required: true, value: Number.isFinite(value) ? value : '',
    onInput: (event: Event) => set((event.target as HTMLInputElement).valueAsNumber) })])
export const validNumber = (n: number, min = 0) => Number.isSafeInteger(n) && n >= min

// Preserve separators while typing. Only convert free-form lists at submission.
export const values = (s: string) => [...new Set(s.split(/[,，\n]/).map(v => v.trim()).filter(Boolean))]
export const entries = (label: string, text: string, set: (v: string) => void) => field(label + '（逗號分隔）', text, set)
export function checks(label: string, selected: string[], options: { value: string; label: string }[]) {
  return h('fieldset', { class: 'stack' }, [h('legend', label), !options.length && h('small', '沒有可選項目'),
    ...options.map(o => h('label', { class: 'row', key: o.value }, [
      h('input', { type: 'checkbox', checked: selected.includes(o.value), onChange() {
        const at = selected.indexOf(o.value)
        if (at < 0) selected.push(o.value)
        else selected.splice(at, 1)
      } }), o.label,
    ]))])
}
export const roleOptions = (r: Resources) => r.roles.map(x => ({ value: x.key, label: x.name + ' · ' + x.key }))
export type Preview = (change: Change) => void
