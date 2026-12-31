import { defineComponent, h, ref, type PropType } from 'vue'
import type { Schema } from './api.ts'
import { button, field, select } from './controls.ts'
import { capabilities, protocols, registration, roles, services,
  type Capability, type Registration, type Role, type Service, type Target } from './providers-data.ts'
import { copy } from '../locales/providers-forms.ts'
import { common } from '../locales/common.ts'
import { list } from '../locale.ts'

export const positive = (s: string) => /^[1-9]\d*$/.test(s) && Number(s) <= 2147483647
export function check(label: string, checked: boolean, change: (v: boolean) => void, disabled = false) {
  return h('label', { class: 'providers-check' }, [h('input', { type: 'checkbox', checked, disabled,
    onChange: (e: Event) => change((e.target as HTMLInputElement).checked) }), label])
}

export const Register = defineComponent({
  props: {
    grants: { type: Array as PropType<Schema['Grant'][]>, required: true },
    known: { type: Array as PropType<string[]>, required: true },
    used: { type: Array as PropType<string[]>, required: true },
    save: { type: Function as PropType<(input: Registration) => void>, required: true },
  },
  setup(p) {
    const first = p.grants.find(g => !p.used.includes(g.grantId))
    const selected = ref(first?.grantId ?? ''), manual = ref('')
    const service = ref<Service>(first?.serviceKind ?? 'llm'), protocol = ref<string>(services[service.value][0])
    function choose(value: Service) {
      service.value = value
      protocol.value = services[value][0]
    }
    return () => {
      const grants = p.grants.filter(g => !p.used.includes(g.grantId))
      const grant = grants.find(g => g.grantId === selected.value)
      const grantId = grant?.grantId ?? manual.value.trim()
      const valid = /^[\da-f]{8}-[\da-f]{4}-7[\da-f]{3}-[89ab][\da-f]{3}-[\da-f]{12}$/.test(grantId) &&
        !p.used.includes(grantId) && (grant || !p.known.includes(grantId))
      return h('section', { class: 'ds-panel stack narrow' }, [
        h('h2', copy.title),
        h('p', copy.hint),
        grants.length > 0 && h('label', [copy.grant, select(copy.grant, selected.value, [
          { value: '', label: copy.enterId },
          ...grants.map(g => ({ value: g.grantId, label: (g.serviceName || g.serviceKind) + ' · ' + g.grantId.slice(-8) })),
        ], v => {
          selected.value = v
          manual.value = ''
          choose(grants.find(g => g.grantId === v)?.serviceKind ?? 'llm')
        })]),
        grant ? h('p', copy.granted(list(grant.actions.map(a => ({
          discover: copy.discover, invoke: copy.invoke, cancel: common.cancel, create_subproject: copy.subproject,
        } as Record<string, string>)[a] ?? a)))) : [
          field(copy.grantId, manual.value, v => manual.value = v),
          h('label', [copy.kind, select(copy.kind, service.value, [
            { value: 'llm', label: copy.managed }, { value: 'corgi', label: 'Corgi' },
            { value: 'a2a', label: copy.externalA2a }, { value: 'mcp', label: copy.externalMcp },
            { value: 'bridge', label: copy.externalBridge },
          ], v => choose(v as Service))]),
        ],
        h('label', [copy.protocol, select(copy.protocol, protocol.value,
          services[service.value].map(value => ({ value, label: protocols[value] })), v => protocol.value = v)]),
        button(copy.register, () => {
          if (valid) p.save(registration(grantId, service.value, protocol.value))
        }, true, !valid),
      ])
    }
  },
})

export const Define = defineComponent({
  props: {
    target: Object as PropType<Target>,
    providerId: { type: String, required: true },
    save: { type: Function as PropType<(input: Schema['RegistryDefinitionInput']) => void>, required: true },
  },
  setup(p) {
    const choices = (p.target?.roles ?? Object.keys(roles) as Role[]).filter(r =>
      !p.target || (p.target.capabilities.includes('text') && (r === 'pm' || p.target.capabilities.includes('read'))))
    const role = ref(choices[0]), revision = ref('1'), extra = ref<Capability[]>([])
    return () => {
      if (!choices.length) return h('p', copy.noRole)
      const required: Capability[] = role.value === 'pm' ? ['text'] : ['text', 'read']
      const allowed = (Object.keys(capabilities) as Capability[]).filter(c =>
        (!p.target || p.target.capabilities.includes(c)) && (role.value === 'rd' || !['modify', 'commit', 'mr'].includes(c)))
      return h('div', { class: 'stack narrow' }, [
        h('div', { class: 'row' }, [
          h('label', [copy.role, select(copy.role, role.value, choices.map(value => ({ value, label: roles[value] })),
            v => { role.value = v as Role; extra.value = [] })]),
          field(copy.revision, revision.value, v => revision.value = v),
        ]),
        h('fieldset', { class: 'row' }, [h('legend', copy.abilities), ...allowed.map(c =>
          check(capabilities[c], required.includes(c) || extra.value.includes(c),
            v => extra.value = v ? [...extra.value, c] : extra.value.filter(x => x !== c), required.includes(c)))]),
        button(copy.define, () => {
          if (positive(revision.value)) p.save({ providerId: p.providerId, role: role.value,
            instructionRevision: Number(revision.value), capabilities: [...required, ...extra.value],
            ...(p.target ? { targetAlias: p.target.alias } : {}) })
        }, true, !positive(revision.value)),
      ])
    }
  },
})
