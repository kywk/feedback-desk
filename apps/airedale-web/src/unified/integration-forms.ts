import { engineeringForm, validPolicy } from './delivery-forms.ts'
import { h, reactive, ref } from 'vue'
import { button, field, select } from './controls.ts'
import { uuid, type Schema } from './api.ts'
import { actions, copy, locator, modes, repoModes, ruleActions } from '../locales/integration-forms.ts'
import { common } from '../locales/common.ts'

type Connection = Schema['Connection']
type Grant = Schema['Grant']
type Config = Schema['AnalysisRepositoryInput']
type Rule = Schema['AnalysisRule']
export const kinds = { jira: 'Jira', gitlab: 'GitLab', git: 'Git', llm: 'LLM', mcp: 'MCP',
  bridge: 'Bridge', corgi: 'Corgi', a2a: 'A2A', whippet: 'Whippet' }
export { actions }
export { modes }
const keys = <T extends object>(o: T) => Object.keys(o) as (keyof T & string)[]
function choice<T extends string>(label: string, value: T, names: Record<T, string>, change: (v: T) => void) {
  return h('label', [label, select(label, value, keys(names).map(value => ({ value, label: names[value] })),
    v => change(v as T))])
}
function check(label: string, checked: boolean, change: (v: boolean) => void) {
  return h('label', { class: 'integration-check' }, [
    h('input', { type: 'checkbox', checked, onChange: (e: Event) => change((e.target as HTMLInputElement).checked) }), label,
  ])
}
function safeUrl(value: string, ssh = false) {
  if (!/^https:\/\//.test(value) && !(ssh && value.startsWith('ssh://'))) return false
  if (/[?#%\\\s]/.test(value) || !URL.canParse(value)) return false
  const url = new URL(value)
  return !!url.hostname && !url.username && !url.password
}
export function connectionForm(space: string, secrets: Schema['Secret'][], old?: Connection) {
  const d = reactive<Schema['ConnectionInput']>({ kind: old?.kind ?? 'git', name: old?.name ?? '',
    endpoint: old?.endpoint ?? '', secretRef: old?.secretRef ?? '', authScheme: old?.authScheme ?? 'bearer' })
  const enabled = ref(old?.enabled ?? true), personal = ref(true)
  return {
    body() {
      if (!d.name.trim() || !safeUrl(d.endpoint) || !secrets.some(s => s.secretId === d.secretRef)) return
      const base = { name: d.name.trim(), endpoint: d.endpoint, secretRef: d.secretRef,
        ...(d.kind === 'a2a' && { authScheme: d.authScheme }) }
      return old ? { ...base, enabled: enabled.value } satisfies Schema['UpdateConnection']
        : { ...base, kind: d.kind, ...(personal.value && { privateWorkspaceId: space }) } satisfies Schema['ConnectionInput']
    },
    render: () => [
      field(copy.name, d.name, v => d.name = v),
      old ? h('strong', kinds[d.kind]) : choice(copy.kind, d.kind, kinds, v => d.kind = v),
      field(copy.endpoint, d.endpoint, v => d.endpoint = v.trim()),
      d.kind === 'a2a' && choice(copy.auth, d.authScheme!, { bearer: 'Bearer', api_key: 'API Key' }, v => d.authScheme = v),
      h('label', [copy.secret, select(copy.secret, String(secrets.findIndex(s => s.secretId === d.secretRef)),
        [{ value: '-1', label: copy.chooseSecret }, ...secrets.map((s, i) => ({ value: String(i),
          label: (s.provider === 'builtin' ? common.builtin : copy.external) + ' · ' + copy.tail(s.secretId.slice(-8)) }))],
        v => d.secretRef = secrets[Number(v)]?.secretId ?? '')]),
      !secrets.length && h('p', copy.noSecret),
      old ? check(copy.enable, enabled.value, v => enabled.value = v)
        : check(copy.onlyHere, personal.value, v => personal.value = v),
      old && (old.endpoint !== d.endpoint || !enabled.value) && h('p', { role: 'alert' }, copy.endpointHint),
    ],
  }
}

export function grantForm(c: Connection) {
  const d = reactive<Schema['GrantInput']>({ connectionId: c.connectionId, resourceRef: '', mode: 'api', actions: [] })
  return {
    body: () => d.resourceRef.trim() && d.actions.length ? { ...d, resourceRef: d.resourceRef.trim() } : undefined,
    render: () => [
      field(copy.resource, d.resourceRef, v => d.resourceRef = v),
      choice(copy.mode, d.mode!, modes, v => d.mode = v),
      h('fieldset', [h('legend', copy.allowed), h('div', { class: 'row' },
        keys(actions).map(a => check(actions[a], d.actions.includes(a),
          yes => d.actions = yes ? [...d.actions, a] : d.actions.filter(x => x !== a))))]),
    ],
  }
}

const defaultRule = (): Rule => ({ action: 'read', effect: 'deny', pathPattern: '', riskFloor: 0,
  sources: [], modules: [], keywords: [] })
function lines(label: string, items: string[], update: (items: string[]) => void) {
  return field(label, items.join('\n'), v => update(v ? v.split('\n') : []), true)
}
function rule(r: Rule, i: number, rules: Rule[]) {
  return h('fieldset', { class: 'stack' }, [
    h('legend', copy.rule(i + 1)),
    choice(copy.action, r.action, ruleActions, v => r.action = v),
    choice(copy.effect, r.effect, { deny: copy.deny, allow: copy.allow }, v => r.effect = v),
    field(copy.path, r.pathPattern, v => r.pathPattern = v),
    h('label', [copy.riskFloor, select(copy.riskFloor, String(r.riskFloor), ['0', '1', '2', '3', '4'], v => r.riskFloor = Number(v))]),
    lines(copy.sourceIds, r.sources, v => r.sources = v),
    lines(copy.modules, r.modules, v => r.modules = v),
    lines(copy.keywords, r.keywords, v => r.keywords = v),
    rules.length > 1 && button(copy.removeRule(i + 1), () => rules.splice(i, 1)),
  ])
}
export { repoModes }
export function repositoryForm(grants: Grant[], repos: Schema['AnalysisRepository'][], old?: Schema['AnalysisRepository']) {
  const d = reactive<Config>(old ? structuredClone(old.config) : { name: '', purpose: '', mode: 'remote', locator: '',
    baseBranch: '', stack: [], dependencies: [], rules: [defaultRule()] })
  const available = grants.filter(g => !g.revokedAt && g.actions.includes('read') && g.mode !== 'webhook')
  return {
    body() {
      if (d.engineering && !validPolicy(d.engineering)) return
      if (![d.name, d.purpose, d.locator, d.baseBranch].every(v => v.trim()) || !d.rules.length ||
          d.rules.some(r => !r.pathPattern.trim() || r.sources.some(s => !uuid.test(s)))) return
      if (d.mode === 'remote') {
        if (!safeUrl(d.locator, true)) return
        const grant = available.find(g => g.grantId === d.grantId)
        const disabling = old && old.config.grantId === d.grantId && old.config.locator === d.locator &&
          d.rules.every(r => r.effect === 'deny')
        if (!disabling && (!grant || d.rules.some(r => r.effect === 'allow' &&
          ((r.action === 'commit' && !grant.actions.includes('push')) ||
           (r.action === 'mr' && !grant.actions.includes('merge_request')))))) return
      }
      if (d.mode === 'external' && !uuid.test(d.instanceId ?? '')) return
      return d
    },
    render: () => [
      field(copy.repository, d.name, v => d.name = v),
      choice(copy.method, d.mode, repoModes, v => {
        d.mode = v
        d.locator = ''
        delete d.grantId
        delete d.instanceId
      }),
      d.mode === 'remote' && h('label', [copy.gitGrant, select(copy.gitGrant, d.grantId ?? '',
        [{ value: '', label: copy.chooseGrant }, ...available.map(g => ({
          value: g.grantId, label: g.resourceRef + ' · ' + g.grantId.slice(-8),
        }))], v => d.grantId = v)]),
      d.mode === 'remote' && d.grantId && !available.some(g => g.grantId === d.grantId) &&
        h('p', copy.grantLost),
      d.mode === 'external' && field(copy.instance, d.instanceId ?? '', v => d.instanceId = v.trim()),
      field(locator[d.mode], d.locator, v => d.locator = v),
      field(copy.baseBranch, d.baseBranch, v => d.baseBranch = v),
      field(copy.purpose, d.purpose, v => d.purpose = v),
      h('p', copy.optionalHint),
      lines(copy.stack, d.stack, v => d.stack = v),
      h('fieldset', [h('legend', copy.dependencies), ...repos.filter(r => r.repositoryId !== old?.repositoryId)
        .map(({ repositoryId: rid, config }) => check(config.name, d.dependencies.includes(rid),
          yes => d.dependencies = yes ? [...d.dependencies, rid] : d.dependencies.filter(x => x !== rid)))]),
      ...d.rules.map((r, i) => rule(r, i, d.rules)),
      button(copy.addRule, () => d.rules.push(defaultRule())),
      engineeringForm(d),
    ],
  }
}
