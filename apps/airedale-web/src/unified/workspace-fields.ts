import { h } from 'vue'
import type { Schema } from './api.ts'

export class FieldError extends Error {}
export function value(data: FormData, key: string) {
  return String(data.get(key) ?? '').trim()
}

export function name(data: FormData) {
  const name = value(data, 'name')
  if (!name) throw new FieldError('請填寫名稱。')
  return name
}

export function creation(data: FormData): Schema['OrganizationInput'] {
  const slug = value(data, 'slug')
  if (!/^[a-z0-9]+(-[a-z0-9]+)*$/.test(slug)) throw new FieldError('代號請用小寫英數，字組間可加連字號。')
  return { name: name(data), slug }
}

export function input(label: string, name: string, attrs: Record<string, unknown> = {}) {
  return h('label', [label, h('input', { name, ...attrs })])
}

export function names(kind: string, current?: Schema['Workspace'] | Schema['Organization']) {
  return [
    input(kind + '名稱', 'name', { required: true, defaultValue: current?.name ?? '' }),
    current ? h('p', '代號　' + current.slug) :
      input(kind + '代號（小寫英數，可用連字號分隔）', 'slug', { required: true, pattern: '[a-z0-9]+(-[a-z0-9]+)*' }),
  ]
}

export function stateFields(kind: string, current: Schema['Workspace'] | Schema['Organization']) {
  return h('details', [
    h('summary', '變更' + kind + '狀態'),
    input(current.state === 'active' ? '停用' + kind + '，成員將無法存取，且無法從選區頁重新啟用' : '重新啟用' + kind, 'changeState', { type: 'checkbox' }),
    input('變更狀態時請輸入代號「' + current.slug + '」確認', 'confirm', { autocomplete: 'off' }),
  ])
}

export function update(data: FormData, current: Schema['Workspace'] | Schema['Organization']): Schema['UpdateOrganization'] {
  let state = current.state
  if (data.has('changeState')) {
    if (value(data, 'confirm') !== current.slug) throw new FieldError('請展開狀態設定，輸入正確代號確認。')
    state = state === 'active' ? 'disabled' : 'active'
  }
  return { name: name(data), state }
}

export function reportingFields(space?: Schema['Workspace']) {
  const policy = space?.confirmationPolicy ?? { reminderDays: [3, 7], expireAfterDays: 14 }
  return [
    input('預設產品 ID（UUIDv7）', 'defaultProductId', {
      defaultValue: space?.defaultProductId ?? '', required: !!space?.defaultProductId,
    }),
    h('p', '公開報案需指定產品。已設定的產品可替換，目前無法清除。'),
    input('開放免登入報案', 'publicReporting', { type: 'checkbox', defaultChecked: !!space?.publicReporting }),
    input('新單自動初判', 'autoTriage', { type: 'checkbox', defaultChecked: space?.autoTriage ?? true }),
    input('待確認後第幾天提醒（逗號分隔，留空停用）', 'reminderDays', { defaultValue: policy.reminderDays.join(', ') }),
    input('逾期結案天數（留空停用，高嚴重度不自動結案）', 'expireAfterDays', {
      type: 'number', min: 1, defaultValue: policy.expireAfterDays ?? '',
    }),
  ]
}

function day(text: string) {
  if (!/^[1-9]\d*$/.test(text) || !Number.isSafeInteger(Number(text))) throw new FieldError('天數請填正整數。')
  return Number(text)
}

export function reporting(data: FormData, space?: Schema['Workspace']) {
  const defaultProductId = value(data, 'defaultProductId')
  const publicReporting = data.has('publicReporting')
  if ((publicReporting || defaultProductId || space?.defaultProductId) &&
      !/^[\da-f]{8}-[\da-f]{4}-7[\da-f]{3}-[89ab][\da-f]{3}-[\da-f]{12}$/i.test(defaultProductId))
    throw new FieldError('請填寫有效的預設產品 ID（UUIDv7）。')
  const reminders = value(data, 'reminderDays')
  const reminderDays = reminders ? reminders.split(/[,，]/).map(v => day(v.trim())) : []
  if (new Set(reminderDays).size !== reminderDays.length) throw new FieldError('提醒天數不可重複。')
  const expiry = value(data, 'expireAfterDays')
  return {
    ...(defaultProductId && { defaultProductId }), publicReporting, autoTriage: data.has('autoTriage'),
    confirmationPolicy: { reminderDays, expireAfterDays: expiry ? day(expiry) : null },
  }
}
