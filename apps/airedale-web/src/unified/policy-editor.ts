import { h } from 'vue'
import type { Schema } from './api.ts'
import { button, field, select } from './controls.ts'
import { copy, modeHints, modes } from '../locales/policy-editor.ts'

export const roles = ['pm', 'rd', 'reviewer', 'qa'] as const
export type Role = typeof roles[number]
const roleNames = { pm: 'PM', rd: 'RD', reviewer: 'Reviewer', qa: 'QA' }
export function rolePicker(label: string, role: Role, change: (role: Role) => void) {
  return h('label', [label, select(label, role, roles.map(value => ({ value, label: roleNames[value] })),
    value => change(value as Role))])
}

function flag(label: string, checked: boolean, update: (v: boolean) => void) {
  return h('label', { class: 'policy-flag' }, [
    h('input', { type: 'checkbox', checked, onChange: (e: Event) => update((e.target as HTMLInputElement).checked) }),
    label,
  ])
}

function integer<K extends string>(obj: Record<K, number>, key: K, label: string, min = 0, max = Number.MAX_SAFE_INTEGER) {
  return h('label', [label, h('input', {
    type: 'number', required: true, min, max, step: 1, value: obj[key],
    onInput(e: Event) { obj[key] = (e.target as HTMLInputElement).valueAsNumber },
  })])
}


const definition = (obj: { definitionId: string }) =>
  field(copy.definitionId, obj.definitionId, v => { obj.definitionId = v.trim().toLowerCase() })

export function analysisEditor(p: Schema['AnalysisPolicy']) {
  return [
    flag(copy.enableTriage, p.enabled, v => { p.enabled = v }),
    h('label', [copy.mode, select(copy.mode, p.mode, Object.entries(modes).map(([value, label]) => ({ value, label })), v => { p.mode = v as typeof p.mode })]),
    h('p', modeHints[p.mode] + copy.modeHint),
    h('div', { class: 'policy-grid' }, [
      integer(p, 'maxRounds', copy.rounds, 0, 2),
      integer(p, 'questionsPerRound', copy.questions, 1, 3),
      integer(p, 'autoScore', copy.autoScore, 8, 10),
      h('label', [copy.maxRisk, select(copy.maxRisk, 'R' + p.maxRisk, ['R0', 'R1', 'R2', 'R3', 'R4'],
        v => { p.maxRisk = Number(v.slice(1)) })]),
      integer(p, 'maxAttempts', copy.attempts, 1),
      integer(p, 'minutes', copy.minutes, 1),
      integer(p, 'maxParallel', copy.parallel, 1),
      integer(p, 'tokenBudget', copy.tokenBudget),
      field(copy.costLimit, p.costLimit, v => { p.costLimit = v.trim() }),
    ]),
    h('p', copy.limitHint),
    h('h3', copy.routes),
    h('p', copy.routesHint),
    ...p.routes.map((r, i) => h('fieldset', [
      h('legend', copy.route(i + 1)),
      rolePicker(copy.role, r.role, role => { r.role = role }),
      definition(r), integer(r, 'priority', copy.priority),
      flag(copy.enableRoute, r.enabled, v => { r.enabled = v }),
      button(copy.removeRoute(i + 1), () => p.routes.splice(i, 1)),
    ])),
    button(copy.addRoute, () => p.routes.push({ role: 'pm', enabled: false, definitionId: '', priority: p.routes.length })),
  ]
}

export function currency(obj: { currency: string }) {
  return field(copy.currency, obj.currency, v => { obj.currency = v.trim().toUpperCase() })
}
export function budgetEditor(b: { maxCost: number; maxTokens: number; currency: string }) {
  return [currency(b), integer(b, 'maxTokens', copy.maxTokens), integer(b, 'maxCost', copy.maxCost)]
}

type Candidate = Schema['AgentCandidate']
function list(c: Candidate, key: 'ticketTypes' | 'repositoryIds' | 'capabilities' | 'tools', label: string) {
  return field(label, c[key].join(','), value => { c[key] = value ? value.split(/[,，]/) : [] })
}

export function rulesEditor(role: Role, rows: Candidate[], code: string) {
  return [
    h('p', role === 'pm' ? copy.pmHint :
      copy.rdHint),
    h('p', copy.listHint),
    ...rows.map((c, i) => h('fieldset', [
      h('legend', copy.candidate(i + 1)), definition(c),
      h('div', { class: 'policy-grid' }, [
        integer(c, 'priority', copy.priority), currency(c),
        integer(c, 'tokenLimit', copy.tokenLimit, 1),
        integer(c, 'costLimit', copy.candidateCost, 1),
        list(c, 'ticketTypes', copy.ticketTypes), list(c, 'capabilities', copy.abilities),
        list(c, 'repositoryIds', copy.repositoryIds), list(c, 'tools', copy.tools),
        h('label', [copy.dataLevel, select(copy.dataLevel, c.dataLevel, [
          { value: 'basic', label: copy.basic }, { value: 'deep', label: copy.deep },
          { value: 'development', label: copy.development },
        ], v => { c.dataLevel = v as Candidate['dataLevel'] })]),
      ]),
      flag(copy.fallback, c.fallback, v => { c.fallback = v }),
      button(copy.removeCandidate(i + 1), () => rows.splice(i, 1)),
    ])),
    button(copy.addCandidate, () => rows.push({
      definitionId: '', priority: rows.length, fallback: false, ticketTypes: [], repositoryIds: [],
      capabilities: ['text', 'structured'], tools: role === 'pm' ? [] : ['read'],
      dataLevel: role === 'pm' ? 'basic' : 'development', tokenLimit: 1, costLimit: 1, currency: code,
    })),
  ]
}
