import { h, reactive } from 'vue'
import { text as t } from '../locales/delivery.ts'
import { common } from '../locales/common.ts'
import { button, field, select } from './controls.ts'
import type { Schema } from './api.ts'

type Policy = Schema['EngineeringPolicy']
type Env = Schema['DeliveryEnvironment']
type Target = Schema['DeliveryTarget']
type Key = keyof typeof t
export const validId = (s: string) => /^[\da-f]{8}-[\da-f]{4}-7[\da-f]{3}-[89ab][\da-f]{3}-[\da-f]{12}$/i.test(s)
const unique = (a: string[]) => new Set(a.map(v => v.toLowerCase())).size === a.length
const validIds = (a: string[]) => unique(a) && a.every(validId)
const ids = (label: string, a: string[], update: (v: string[]) => void) =>
  field(label, a.join(','), v => update(v ? v.split(',').map(s => s.trim()) : []))
function choice<K extends Key>(label: string, value: K, values: K[], update: (k: K) => void) {
  return h('label', [label, select(label, value, values.map(value => ({ value, label: t[value] })), v => update(v as K))])
}
export function check(label: string, checked: boolean, change: (v: boolean) => void) {
  return h('label', { class: 'ds-check' }, [
    h('input', { type: 'checkbox', checked, onChange: (e: Event) => change((e.target as HTMLInputElement).checked) }), label,
  ])
}

const permissions: Policy['grants'][number]['permissions'] = ['read', 'provision', 'modify', 'test', 'commit',
  'push_branch', 'open_request', 'build', 'deploy', 'verify', 'release_capacity', 'reconcile', 'cleanup']
const environment = (): Env => ({ environmentId: '', tier: 'sandbox', gate: 'automatic', provider: 'runner',
  credentialRefId: '', verifierId: '', agents: [], operators: [], fingerprintRequired: false })

export function validPolicy(p: Policy) {
  return p.forcePush === false && validId(p.buildProfileId) && validId(p.testProfileId) && validIds(p.agents)
    && validIds(p.grants.map(g => g.principalId)) && p.grants.every(g => unique(g.permissions)
      && g.permissions.every(k => permissions.includes(k)))
    && p.environments.length > 0 && validIds(p.environments.map(e => e.environmentId))
    && p.environments.every(e => validId(e.credentialRefId) && validId(e.verifierId) && validIds(e.agents)
      && validIds(e.operators) && (e.tier !== 'uat' || e.gate === 'human_approval')
      && (e.tier !== 'production' || e.gate === 'human_execution' && !e.agents.length))
}

export function engineeringForm(d: Schema['AnalysisRepositoryInput']) {
  const p = d.engineering
  return h('fieldset', { class: 'stack' }, [h('legend', t.policy),
    check(t.enable, !!p, yes => {
      if (yes) d.engineering = { buildProfileId: '', testProfileId: '', agents: [], grants: [], forcePush: false,
        environments: [environment()] }
      else delete d.engineering
    }),
    p && [
      h('p', t.hint),
      field(t.buildProfileId, p.buildProfileId, v => p.buildProfileId = v.trim()),
      field(t.testProfileId, p.testProfileId, v => p.testProfileId = v.trim()),
      ids(t.agents, p.agents, v => p.agents = v),
      ...p.grants.map((g, i) => h('fieldset', { class: 'stack' }, [
        h('legend', t.principalId + ' ' + (i + 1)),
        field(t.principalId, g.principalId, v => g.principalId = v.trim()),
        h('div', { class: 'row' }, permissions.map(k => check(t[k], g.permissions.includes(k),
          yes => g.permissions = yes ? [...g.permissions, k] : g.permissions.filter(a => a !== k)))),
        button(t.remove, () => p.grants.splice(i, 1)),
      ])),
      button(t.grant, () => p.grants.push({ principalId: '', permissions: [] })),
      ...p.environments.map((e, i) => h('fieldset', { class: 'stack' }, [
        h('legend', t.environment + ' ' + (i + 1)),
        field(t.environmentId, e.environmentId, v => e.environmentId = v.trim()),
        choice(t.tier, e.tier, ['sandbox', 'development', 'test', 'sit', 'uat', 'production'], v => {
          e.tier = v
          e.gate = v === 'production' ? 'human_execution' : v === 'uat' ? 'human_approval' : 'automatic'
          if (v === 'production') e.agents = []
        }),
        ['uat', 'production'].includes(e.tier) ? h('strong', t[e.gate]) :
          choice(t.gate, e.gate, ['automatic', 'human_approval', 'human_execution'], v => e.gate = v),
        choice(t.provider, e.provider, ['github_actions', 'gitlab_ci', 'jenkins', 'webhook', 'api', 'runner'], v => e.provider = v),
        field(t.credentialRefId, e.credentialRefId, v => e.credentialRefId = v.trim()),
        field(t.verifierId, e.verifierId, v => e.verifierId = v.trim()),
        e.tier !== 'production' && ids(t.agents, e.agents, v => e.agents = v),
        ids(t.operators, e.operators, v => e.operators = v),
        check(t.fingerprintRequired, e.fingerprintRequired, v => e.fingerprintRequired = v),
        button(t.remove, () => p.environments.splice(i, 1)),
      ])),
      button(t.addEnv, () => p.environments.push(environment())),
      !validPolicy(p) && h('p', t.invalid),
    ],
  ])
}

export function planForm(view: Schema['DeliveryView'], cards: Schema['WorkItem'][]) {
  const { ticket } = view
  const add = (): Target => ({ expected: { ticket, current: cards[0].current }, repositoryId: '', ruleVersion: 1,
    baseCommit: '', isolation: 'worktree', executor: 'local', locationId: '', scopeIds: [], overlap: 'queue',
    environmentIds: [], dependsOn: [] })
  const plan = reactive<Schema['PlanDelivery']>({ ticket, synthetic: true, requirementVersionId: view.requirementVersionId ?? '',
    targets: view.rows.length ? view.rows.map(r => structuredClone(r.target)) : [add()] })
  const rows = plan.targets
  function valid() {
    return validId(plan.requirementVersionId) && rows.length > 0 &&
      unique(rows.map(r => r.expected.current.workItemId + '/' + r.repositoryId)) &&
      rows.every(r => validId(r.repositoryId) && validId(r.locationId) && Number.isSafeInteger(r.ruleVersion)
        && r.ruleVersion > 0 && /^([a-f0-9]{40}|[a-f0-9]{64})$/.test(r.baseCommit)
        && r.scopeIds.length && r.environmentIds.length && validIds(r.scopeIds) && validIds(r.environmentIds)
        && validIds(r.dependsOn) && !r.dependsOn.includes(r.repositoryId))
  }
  return (save: (p: Schema['PlanDelivery']) => void, cancel: () => void) => [
    h('p', t.planHint), h('p', t.hint),
    field(t.requirementVersionId, plan.requirementVersionId, v => plan.requirementVersionId = v.trim()),
    ...rows.map((r, i) => h('fieldset', { class: 'stack' }, [
      h('legend', t.repositoryId + ' ' + (i + 1)),
      h('label', [t.workItemId, select(t.workItemId, r.expected.current.workItemId,
        cards.map(c => ({ value: c.current.workItemId, label: c.displayKey + ' · ' + c.title })),
        v => r.expected = { ticket, current: cards.find(c => c.current.workItemId === v)!.current })]),
      field(t.repositoryId, r.repositoryId, v => r.repositoryId = v.trim()),
      field(t.ruleVersion, String(r.ruleVersion || ''), v => r.ruleVersion = Number(v)),
      field(t.baseCommit, r.baseCommit, v => r.baseCommit = v.trim()),
      choice(t.isolation, r.isolation, ['worktree', 'clone', 'remote_copy'], v => r.isolation = v),
      choice(t.executor, r.executor, ['local', 'remote', 'container', 'corgi', 'external_agent'], v => r.executor = v),
      field(t.locationId, r.locationId, v => r.locationId = v.trim()),
      ids(t.scopeIds, r.scopeIds, v => r.scopeIds = v),
      choice(t.overlap, r.overlap, ['warn', 'queue', 'exclusive'], v => r.overlap = v),
      ids(t.environmentIds, r.environmentIds, v => r.environmentIds = v),
      ids(t.dependsOn, r.dependsOn, v => r.dependsOn = v),
      button(t.remove, () => rows.splice(i, 1)),
    ])),
    button(t.addTarget, () => rows.push(add())),
    !valid() && h('p', t.invalid),
    h('div', { class: 'row' }, [button(common.confirm, () => { if (valid()) save(plan) }, true, !valid()), button(common.cancel, cancel)]),
  ]
}
