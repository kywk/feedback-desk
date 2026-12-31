import { h } from 'vue'
import type { Schema } from './api.ts'
import { copy, type Kind } from '../locales/workspace-fields.ts'

// Holds the wording as a function, so that a message on screen follows the language.
export class FieldError extends Error {
  readonly text: () => string
  constructor(text: () => string) {
    super(text())
    this.text = text
  }
}
export function value(data: FormData, key: string) {
  return String(data.get(key) ?? '').trim()
}

export function name(data: FormData) {
  const name = value(data, 'name')
  if (!name) throw new FieldError(() => copy.needName)
  return name
}

export function creation(data: FormData): Schema['OrganizationInput'] {
  const slug = value(data, 'slug')
  if (!/^[a-z0-9]+(-[a-z0-9]+)*$/.test(slug)) throw new FieldError(() => copy.slugInvalid)
  return { name: name(data), slug }
}

export function input(label: string, name: string, attrs: Record<string, unknown> = {}) {
  return h('label', [label, h('input', { name, ...attrs })])
}

export function names(kind: Kind, current?: Schema['Workspace'] | Schema['Organization']) {
  return [
    input(copy.name(kind), 'name', { required: true, defaultValue: current?.name ?? '' }),
    current ? h('p', copy.slug(current.slug)) :
      input(copy.slugLabel(kind), 'slug', { required: true, pattern: '[a-z0-9]+(-[a-z0-9]+)*' }),
  ]
}

export function stateFields(kind: Kind, current: Schema['Workspace'] | Schema['Organization']) {
  return h('details', [
    h('summary', copy.changeState(kind)),
    input(current.state === 'active' ? copy.disable(kind) : copy.enable(kind), 'changeState', { type: 'checkbox' }),
    input(copy.confirmSlug(current.slug), 'confirm', { autocomplete: 'off' }),
  ])
}

export function update(data: FormData, current: Schema['Workspace'] | Schema['Organization']): Schema['UpdateOrganization'] {
  let state = current.state
  if (data.has('changeState')) {
    if (value(data, 'confirm') !== current.slug) throw new FieldError(() => copy.needSlug)
    state = state === 'active' ? 'disabled' : 'active'
  }
  return { name: name(data), state }
}

export function reportingFields(space?: Schema['Workspace']) {
  const policy = space?.confirmationPolicy ?? { reminderDays: [3, 7], expireAfterDays: 14 }
  return [
    input(copy.product, 'defaultProductId', {
      defaultValue: space?.defaultProductId ?? '', required: !!space?.defaultProductId,
    }),
    h('p', copy.productHint),
    input(copy.publicReporting, 'publicReporting', { type: 'checkbox', defaultChecked: !!space?.publicReporting }),
    input(copy.autoTriage, 'autoTriage', { type: 'checkbox', defaultChecked: space?.autoTriage ?? true }),
    input(copy.reminders, 'reminderDays', { defaultValue: policy.reminderDays.join(', ') }),
    input(copy.expiry, 'expireAfterDays', {
      type: 'number', min: 1, defaultValue: policy.expireAfterDays ?? '',
    }),
  ]
}

function day(text: string) {
  if (!/^[1-9]\d*$/.test(text) || !Number.isSafeInteger(Number(text))) throw new FieldError(() => copy.dayInvalid)
  return Number(text)
}

export function reporting(data: FormData, space?: Schema['Workspace']) {
  const defaultProductId = value(data, 'defaultProductId')
  const publicReporting = data.has('publicReporting')
  if ((publicReporting || defaultProductId || space?.defaultProductId) &&
      !/^[\da-f]{8}-[\da-f]{4}-7[\da-f]{3}-[89ab][\da-f]{3}-[\da-f]{12}$/i.test(defaultProductId))
    throw new FieldError(() => copy.productInvalid)
  const reminders = value(data, 'reminderDays')
  const reminderDays = reminders ? reminders.split(/[,，]/).map(v => day(v.trim())) : []
  if (new Set(reminderDays).size !== reminderDays.length) throw new FieldError(() => copy.reminderRepeated)
  const expiry = value(data, 'expireAfterDays')
  return {
    ...(defaultProductId && { defaultProductId }), publicReporting, autoTriage: data.has('autoTriage'),
    confirmationPolicy: { reminderDays, expireAfterDays: expiry ? day(expiry) : null },
  }
}
