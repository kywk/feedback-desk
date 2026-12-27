import { h } from 'vue'
import type { Schema } from './api.ts'
import { FieldError, input, name, value } from './workspace-fields.ts'

const roles = { pm: '產品管理', rd: '開發', reviewer: '審查', qa: '測試' }
const modes = { hosted_llm: '託管模型', mcp_bridge: 'MCP 橋接', external_a2a: '外部 A2A', corgi_a2a: 'Corgi A2A' }
const triggers = { type: '類型', label: '標籤', command: '指令', manual: '手動' }
const selection = { module: '模組', keyword: '關鍵字', dependency: '相依關係', manual: '手動' }
const risks = { low: '低', medium: '中', high: '高' }
const repairs = { disabled: '停用', proposal: '提案', isolated: '隔離修復' }
const merges = { disabled: '停用', draft: '草稿', review: '送審' }
const notifications = { question: '追問', review: '審查', failure: '失敗', completion: '完成' }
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
    h('p', '同名範本會建立新版本，僅在建立工作區時套用。不複製憑證、授權或成員，也不授予執行權。'),
    input('範本名稱', 'name', { required: true }),
    ...Array.from({ length: 4 }, (_, i) => h('div', { class: 'ws-pair' }, [
      pick('角色 ' + (i + 1), 'role' + i, i ? { '': '不使用', ...roles } : roles),
      pick('執行方式 ' + (i + 1), 'mode' + i, modes),
    ])),
    checks('分析觸發方式（至少一項）', 'analysisTriggers', triggers),
    checks('程式庫選擇（至少一項）', 'repositorySelection', selection),
    input('最低信心值（0～1）', 'minimumConfidence', { type: 'number', min: 0, max: 1, step: 'any', defaultValue: 0.85, required: true }),
    pick('風險上限', 'riskCeiling', risks),
    pick('建置指令（可多選）', 'buildCommands', commandChoices, true),
    pick('測試指令（可多選）', 'testCommands', commandChoices, true),
    pick('修復方式', 'repair', repairs),
    pick('合併請求', 'mergeRequest', merges),
    checks('通知時機', 'notifications', notifications),
  ]
}

function allowed<T extends Choices>(options: T, key: string): keyof T & string {
  if (!Object.hasOwn(options, key)) throw new FieldError('請使用清單中的選項。')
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
    if (routes.some(r => r.role === role && r.mode === mode)) throw new FieldError('角色與執行方式的組合不可重複。')
    routes.push({ role, mode })
  }
  const analysisTriggers = many('analysisTriggers', triggers)
  const repositorySelection = many('repositorySelection', selection)
  if (!routes.length || !analysisTriggers.length || !repositorySelection.length)
    throw new FieldError('請至少各選一項角色、分析觸發方式與程式庫選擇方式。')
  const raw = value(data, 'minimumConfidence')
  const minimumConfidence = Number(raw)
  if (!raw || !(minimumConfidence >= 0 && minimumConfidence <= 1)) throw new FieldError('信心值須介於 0 與 1。')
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
    h('li', d.routes.map(r => roles[r.role] + '／' + modes[r.mode]).join('、')),
    h('li', '分析觸發　' + d.analysisTriggers.map(k => triggers[k]).join('、')),
    h('li', '程式庫　' + d.repositorySelection.map(k => selection[k]).join('、')),
    h('li', '最低信心值 ' + d.minimumConfidence + '，風險上限 ' + risks[d.riskCeiling]),
    h('li', '修復　' + repairs[d.repair] + '，合併請求　' + merges[d.mergeRequest]),
    h('li', '通知　' + (d.notifications.map(k => notifications[k]).join('、') || '無')),
    h('li', '建置指令 ' + d.buildCommands.length + ' 項，測試指令 ' + d.testCommands.length + ' 項'),
  ])
}
