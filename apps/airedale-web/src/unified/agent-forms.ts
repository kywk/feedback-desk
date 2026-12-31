import { numbers } from '../locale.ts'
import { agentText as t, modes, levels, strategies, connections as states, sync, workspaceLimits as fields } from '../locales/sdlc-ops.ts'
import { policyError, policyFields } from './run-policy.ts'
import { h, reactive, ref } from 'vue'
import type { Schema } from './api.ts'
import { button, field, time } from './controls.ts'
import { facts } from './layout.ts'
import { binding, checks, choice, eligibility, entries, instanceName, list, nodeKey, numberField, picker, reviews,
  roleOptions, scopes, validNumber, values, type Preview, type Resources, type Skill, type Stage } from './agent-data.ts'

export { sync }
const number = numbers()
const copy = <T>(v: T): T => JSON.parse(JSON.stringify(v))

export function useStage(r: Resources, initial: string, skills: Skill[], preview: Preview) {
  const stage = ref<Stage>()
  const approved = r.definitions.filter(d => d.approval === 'approved')
  const active = skills.filter(s => s.review === 'approved' && s.enabled)
  function open(node: string) {
    const found = r.stages.find(s => s.nodeId === node)
    stage.value = found && copy(found)
  }
  open(initial)
  function render() {
    const s = stage.value
    if (!s) return h('p', t.missingStage)
    const missing = s.skillVersionIds.filter(k => !active.some(a => a.skillVersionId === k))
    const removed = s.roles.filter(key => !r.roles.some(role => role.key === key))
    const invalid = !!policyError(s.runPolicy) || !s.roles.length || !!removed.length || !!missing.length ||
      (!!s.definitionId && !approved.some(d => d.definitionId === s.definitionId)) ||
      !validNumber(s.timeoutSeconds, 1) || !validNumber(s.maxRetries) || !validNumber(s.maxDepth)
    return h('div', { class: 'stack' }, [
      h('h3', t.stageSetup + ' · ' + s.nodeId),
      h('p', t.draftOnly),
      checks(t.requiredRoles, s.roles, [...roleOptions(r), ...removed.map(value => ({ value, label: t.invalid + ' · ' + value }))]),
      checks(t.requiredVersions, s.skillVersionIds, [
        ...active.map(a => ({ value: a.skillVersionId, label: a.draft.name + ' · ' + a.draft.version + ' · ' + a.skillVersionId })),
        ...missing.map(value => ({ value, label: t.unavailable + ' · ' + value })),
      ]),
      picker(t.agent, s.definitionId ?? '', [{ value: '', label: t.match },
        ...approved.map(d => ({ value: d.definitionId, label: d.name + ' · ' + d.definitionId }))],
      v => { if (v) s.definitionId = v; else delete s.definitionId }),
      choice(t.mode, s.mode, modes, v => { s.mode = v }),
      h('label', { class: 'row' }, [h('input', { type: 'checkbox', checked: s.autoReassign,
        onChange: () => { s.autoReassign = !s.autoReassign } }), t.auto]),
      numberField(t.timeout, s.timeoutSeconds, v => { s.timeoutSeconds = v }, 1),
      numberField(t.retries, s.maxRetries, v => { s.maxRetries = v }),
      choice(t.delegation, s.delegation, levels, v => { s.delegation = v; if (v === 'L0') s.maxDepth = 0 }),
      s.delegation !== 'L0' && numberField(t.depth, s.maxDepth, v => { s.maxDepth = v }),
      policyFields(s, r.policy, true),
      invalid && h('p', t.invalidStage),
      button(t.previewStage, () => preview({ action: 'bind_stage', stage: copy(s), draftRevision: r.draftRevision }), true, invalid),
    ])
  }
  return { open, render }
}

export function usePolicy(r: Resources, preview: Preview) {
  const { organizationConcurrency, organizationCostMicros, ...initial } = r.policy
  const p = reactive(copy(initial))
  const keys = Object.keys(fields) as (keyof typeof fields)[]
  const min = (k: string) => k === 'workspaceConcurrency' || k === 'itemSeconds' ? 1 : 0
  return () => [
    facts([[t.orgConcurrency, number(organizationConcurrency)], [t.orgCost, number(organizationCostMicros)]]),
    choice(t.strategy, p.strategy, strategies, v => { p.strategy = v }),
    ...keys.map(k => numberField(fields[k], p[k], v => { p[k] = v }, min(k))),
    policyFields(p, p),
    button(t.previewPolicy, () => preview({ action: 'set_policy', policy: copy(p) }), true, !!policyError(p.runPolicy) || keys.some(k => !validNumber(p[k], min(k)))),
  ]
}

export function useRegistration(r: Resources, preview: Preview) {
  const name = ref(''), roles = ref<string[]>([]), catalog = ref('')
  return () => [
    h('p', t.personalOnly),
    field(t.personalName, name.value, v => { name.value = v }),
    checks(t.requestedRoles, roles.value, roleOptions(r)),
    connection(r, catalog.value, v => { catalog.value = v }),
    button(t.previewRegistration, () => preview({ action: 'register_personal', name: name.value.trim(),
      roles: [...roles.value], key: r.catalogs[Number(catalog.value)].key }), true,
    !name.value.trim() || !roles.value.length || !catalog.value),
  ]
}
function connection(r: Resources, value: string, set: (v: string) => void) {
  return picker(t.connectionVersion, value, [{ value: '', label: t.chooseConnection },
    ...r.catalogs.map((c, i) => ({ value: String(i), label: [c.adapter.channel, binding(c.key), sync[c.state]].join(' · ') }))], set)
}
export function useDefinitions(r: Resources, preview: Preview) {
  const role = reactive({ key: '', name: '', tools: '', capabilities: '' })
  const editing = ref('')
  const reason = ref(''), catalog = ref(''), capacity = ref(1), priority = ref(0)
  const definition = ref('')
  return () => {
    const d = r.definitions.find(x => x.definitionId === definition.value)
    const reasonText = reason.value.trim()
    return [
      h('h3', t.workspaceRoles),
      picker(t.editRole, editing.value, [{ value: '', label: t.newRole }, ...roleOptions(r)], key => {
        editing.value = key
        const item = r.roles.find(x => x.key === key)
        Object.assign(role, { key, name: item?.name ?? '', tools: item?.tools.join(', ') ?? '', capabilities: item?.capabilities.join(', ') ?? '' })
      }),
      editing.value ? h('p', t.roleKey + ' · ' + editing.value) : field(t.roleKey, role.key, v => { role.key = v }),
      !editing.value && r.roles.some(x => x.key === role.key) && h('p', t.duplicate),
      field(t.roleName, role.name, v => { role.name = v }),
      entries(t.requiredCapabilities, role.capabilities, v => { role.capabilities = v }), entries(t.requiredTools, role.tools, v => { role.tools = v }),
      button(t.previewRole, () => preview({ action: 'save_role', role: { key: role.key, name: role.name.trim(),
        tools: values(role.tools), capabilities: values(role.capabilities) } }), false,
      !nodeKey.test(role.key) || !role.name.trim() || !editing.value && r.roles.some(x => x.key === role.key)),
      h('h3', t.definitions),
      picker(t.definition, definition.value, [{ value: '', label: t.chooseAgent }, ...r.definitions.map(x => ({
        value: x.definitionId, label: [x.name, scopes[x.scope], reviews[x.approval], x.definitionId].join(' · '),
      }))], v => { definition.value = v; reason.value = catalog.value = ''; capacity.value = 1; priority.value = 0 }),
      d && facts([[t.roles, list(d.roles)], [t.owner, d.ownerId ?? scopes[d.scope]]]),
      d && (d.approval === 'pending' || d.approval === 'approved') && [
        field(t.reason, reason.value, v => { reason.value = v }),
        ...(['approve_agent', 'reject_agent', 'revoke_agent'] as const).map((action, i) =>
          (i === 2) === (d.approval === 'approved') && button([t.approveAgent, t.rejectAgent, t.revokeAgent][i],
            () => preview({ action, definitionId: d.definitionId, reason: reasonText }), false, !reasonText)),
      ],
      d && d.scope !== 'personal' && d.approval === 'approved' && [
        connection(r, catalog.value, v => { catalog.value = v }),
        numberField(t.capacity, capacity.value, v => { capacity.value = v }, 1),
        numberField(t.priority, priority.value, v => { priority.value = v }),
        button(t.previewBinding, () => preview({ action: 'bind_agent', definitionId: d.definitionId,
          key: r.catalogs[Number(catalog.value)].key, capacity: capacity.value, priority: priority.value }), false,
        !catalog.value || !validNumber(capacity.value, 1) || !validNumber(priority.value)),
      ],
    ]
  }
}

export function useDirectory(r: Resources, trial?: (input: Schema['BindingTrial']) => void) {
  const current = ref(r.instances[0]?.instanceId), sample = ref<Schema['BindingTrial']['sampleId']>('synthetic_basic')
  return (nodeId: string, reset: () => void) => {
    const i = r.instances.find(x => x.instanceId === current.value)
    const d = r.definitions.find(x => x.definitionId === i?.definitionId)
    const c = r.catalogs.find(x => i && binding(x.key) === binding(i.key))
    const result = (id: string) => eligibility(r.eligibility.find(e => e.nodeId === nodeId && e.instanceId === id))
    if (!i) return h('p', { class: 'ds-empty' }, t.noInstances)
    return h('div', { class: 'agent-directory' }, [
      h('div', { class: 'stack' }, r.instances.map(x => h('button', { type: 'button', 'aria-pressed': i === x,
        onClick: () => { current.value = x.instanceId; reset() } },
      [instanceName(r, x.instanceId), h('small', states[x.status] + ' · ' + result(x.instanceId))]))),
      h('div', { class: 'stack' }, [
        h('h3', d?.name ?? i.instanceId),
        facts([[t.roles, list(d?.roles ?? [])], [t.owner, d ? scopes[d.scope] + ' ' + (d.ownerId ?? '') : t.unknown],
          [t.connection, states[i.status]], [t.eligibility, result(i.instanceId)], [t.reserved, number(i.reserved) + ' / ' + number(i.capacity)],
          [t.priority, number(i.priority)], [t.capabilities, list(i.capabilities)], [t.tools, list(i.tools)], [t.installed, list(i.installedSkillVersionIds)],
          [t.binding, binding(i.key)], [t.channel, c && c.adapter.channel + ' · ' + c.adapter.handshake],
          [t.syncStatus, c ? sync[c.state] : t.unknown], [t.lastSync, c?.lastSuccessAt && time(c.lastSuccessAt)],
          [t.validUntil, c?.validUntil && time(c.validUntil)], [t.adapter, c && list([
            c.adapter.dynamicSkills && t.dynamic, c.adapter.query && t.query, c.adapter.cancel && t.cancel,
            c.adapter.subscribe && t.subscribe, c.adapter.heartbeat && t.heartbeat].filter((v): v is string => !!v))]]),
        trial && nodeId && [
          choice(t.sample, sample.value, { synthetic_basic: t.basic, synthetic_deep: t.deep }, v => { sample.value = v; reset() }),
          button(t.trial, () => trial({ synthetic: true, sampleId: sample.value, nodeId, instanceId: i.instanceId })),
        ],
      ]),
    ])
  }
}
