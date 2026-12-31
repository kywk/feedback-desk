import { h } from 'vue'
import type { Schema } from './api.ts'
import { FieldError, input, name, value } from './workspace-fields.ts'
import { copy, merges, modes, notifications, repairs, risks, roles, selection, triggers } from '../locales/workspace-template.ts'
import { common } from '../locales/common.ts'
import { list } from '../locale.ts'

type Choices = Record<string, string>

function pick(label: string, name: string, options: Choices, multiple = false, initial = '') {
  return h('label', [label, h('select', { name, multiple },
    Object.entries(options).map(([value, title]) => h('option', { value, selected: value === initial }, title)))])
}

function checks(label: string, name: string, options: Choices) {
  return h('fieldset', [h('legend', label), ...Object.entries(options).map(([value, title]) =>
    input(title, name, { value, type: 'checkbox', defaultChecked: value === 'manual' }))])
}

const commands = ['make build', 'make test', 'make lint', 'make check', 'pytest', 'mvn test', 'mvn package',
  'gradle build', 'gradle test', 'cargo build', 'cargo test', 'cargo check',
  ...['go build', 'go test', 'go vet'].flatMap(c => [c, c + ' ./...']),
  ...['npm', 'pnpm', 'yarn'].flatMap(c => ['build', 'test', 'lint', 'check'].flatMap(t => [c + ' ' + t, c + ' run ' + t]))]
const commandChoices = Object.fromEntries(commands.map(c => [c, c]))

export function templateFields() {
  return [
    h('p', copy.hint),
    input(copy.name, 'name', { required: true }),
    ...Array.from({ length: 4 }, (_, i) => h('div', { class: 'ws-pair' }, [
      pick(copy.role(i + 1), 'role' + i, i ? { '': copy.unused, ...roles } : roles),
      pick(copy.mode(i + 1), 'mode' + i, modes),
    ])),
    checks(copy.triggersLabel, 'analysisTriggers', triggers),
    checks(copy.repositoriesLabel, 'repositorySelection', selection),
    input(copy.confidence, 'minimumConfidence', { type: 'number', min: 0, max: 1, step: 'any', defaultValue: 0.85, required: true }),
    pick(copy.risk, 'riskCeiling', risks),
    pick(copy.build, 'buildCommands', commandChoices, true),
    pick(copy.test, 'testCommands', commandChoices, true),
    pick(copy.repair, 'repair', repairs),
    pick(copy.mergeRequest, 'mergeRequest', merges),
    checks(copy.noticesLabel, 'notifications', notifications),
  ]
}

function allowed<T extends Choices>(options: T, key: string): keyof T & string {
  if (!Object.hasOwn(options, key)) throw new FieldError(() => copy.useList)
  return key
}

export function templateInput(data: FormData): Schema['TemplateInput'] {
  const many = <T extends Choices>(key: string, options: T) =>
    [...new Set(data.getAll(key).map(item => allowed(options, String(item))))]
  const routes: Schema['TemplateRoute'][] = []
  for (let i = 0; i < 4; i++) {
    const key = value(data, 'role' + i)
    if (!key) continue
    const role = allowed(roles, key)
    const mode = allowed(modes, value(data, 'mode' + i))
    if (routes.some(r => r.role === role && r.mode === mode)) throw new FieldError(() => copy.repeated)
    routes.push({ role, mode })
  }
  const analysisTriggers = many('analysisTriggers', triggers)
  const repositorySelection = many('repositorySelection', selection)
  if (!routes.length || !analysisTriggers.length || !repositorySelection.length)
    throw new FieldError(() => copy.needChoice)
  const raw = value(data, 'minimumConfidence')
  const minimumConfidence = Number(raw)
  if (!raw || !(minimumConfidence >= 0 && minimumConfidence <= 1)) throw new FieldError(() => copy.confidenceRange)
  return { name: name(data), defaults: {
    routes, analysisTriggers, repositorySelection, minimumConfidence,
    riskCeiling: allowed(risks, value(data, 'riskCeiling')),
    repair: allowed(repairs, value(data, 'repair')),
    mergeRequest: allowed(merges, value(data, 'mergeRequest')),
    notifications: many('notifications', notifications),
    buildCommands: many('buildCommands', commandChoices), testCommands: many('testCommands', commandChoices),
  } }
}

export function preview(d: Schema['TemplateDefaults']) {
  return h('ul', [
    h('li', list(d.routes.map(r => copy.route(roles[r.role], modes[r.mode])))),
    h('li', copy.triggers(list(d.analysisTriggers.map(k => triggers[k])))),
    h('li', copy.repositories(list(d.repositorySelection.map(k => selection[k])))),
    h('li', copy.limits(d.minimumConfidence, risks[d.riskCeiling])),
    h('li', copy.delivery(repairs[d.repair], merges[d.mergeRequest])),
    h('li', copy.notices(list(d.notifications.map(k => notifications[k])) || common.none)),
    h('li', copy.commands(d.buildCommands.length, d.testCommands.length)),
  ])
}
