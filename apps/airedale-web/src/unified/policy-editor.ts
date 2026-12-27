import { h } from 'vue'
import type { Schema } from './api.ts'
import { button, field, select } from './controls.ts'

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

const modes = {
  observe: ['觀察', '提供初判、分級、技術分析、回覆草稿及修復提案。'],
  collaborative: ['協作', '可自動追問與回覆，不能修改程式。'],
  controlled_repair: ['受控修復', '人工核准指定方案後，可修改程式、測試及建立合併請求。'],
  autonomous_repair: ['自主修復', '通過預授權、信心、風險與證據門檻後，可自動執行修復。'],
}

const definition = (obj: { definitionId: string }) =>
  field('Agent 定義 ID', obj.definitionId, v => { obj.definitionId = v.trim().toLowerCase() })

export function analysisEditor(p: Schema['AnalysisPolicy']) {
  return [
    flag('啟用新單 AI 初判', p.enabled, v => { p.enabled = v }),
    h('label', ['分析模式', select('分析模式', p.mode, Object.entries(modes).map(([value, [label]]) =>
      ({ value, label })), v => { p.mode = v as typeof p.mode })]),
    h('p', modes[p.mode][1] + ' 所有模式都須重驗權限，合併與正式部署由人工執行。'),
    h('div', { class: 'policy-grid' }, [
      integer(p, 'maxRounds', '追問輪數（0～2）', 0, 2),
      integer(p, 'questionsPerRound', '每輪問題數（1～3）', 1, 3),
      integer(p, 'autoScore', '自動處理信心門檻（8～10）', 8, 10),
      h('label', ['風險上限', select('風險上限', 'R' + p.maxRisk, ['R0', 'R1', 'R2', 'R3', 'R4'],
        v => { p.maxRisk = Number(v.slice(1)) })]),
      integer(p, 'maxAttempts', '修復次數（含首次）', 1),
      integer(p, 'minutes', '修復時限（分鐘）', 1),
      integer(p, 'maxParallel', '同時執行上限', 1),
      integer(p, 'tokenBudget', '每單 Token 上限'),
      field('每單費用上限（工作區幣別，最多 8 位小數）', p.costLimit, v => { p.costLimit = v.trim() }),
    ]),
    h('p', '高風險初判仍轉人工。每單與工作區的 Token 或費用上限為零時無法派工。'),
    h('h3', '角色路由'),
    h('p', '從 AI 提供者複製定義 ID。只有已啟用且符合生效規則的定義可派工。'),
    ...p.routes.map((r, i) => h('fieldset', [
      h('legend', '路由 ' + (i + 1)),
      rolePicker('角色', r.role, role => { r.role = role }),
      definition(r), integer(r, 'priority', '優先順序'),
      flag('啟用路由', r.enabled, v => { r.enabled = v }),
      button('移除路由 ' + (i + 1), () => p.routes.splice(i, 1)),
    ])),
    button('新增路由', () => p.routes.push({ role: 'pm', enabled: false, definitionId: '', priority: p.routes.length })),
  ]
}

export function currency(obj: { currency: string }) {
  return field('幣別（三碼大寫）', obj.currency, v => { obj.currency = v.trim().toUpperCase() })
}
export function budgetEditor(b: { maxCost: number; maxTokens: number; currency: string }) {
  return [currency(b), integer(b, 'maxTokens', '工作區 Token 上限'), integer(b, 'maxCost', '工作區費用上限（億分之一幣別單位）')]
}

type Candidate = Schema['AgentCandidate']
function list(c: Candidate, key: 'ticketTypes' | 'repositoryIds' | 'capabilities' | 'tools', label: string) {
  return field(label, c[key].join(','), value => { c[key] = value ? value.split(/[,，]/) : [] })
}

export function rulesEditor(role: Role, rows: Candidate[], code: string) {
  return [
    h('p', role === 'pm' ? 'PM 限基本分析，不可使用工具或程式庫。' :
      '開發作業需指定程式庫與 read 工具。只有 RD 可另授權 modify、test。'),
    h('p', '多筆值用逗號分隔。啟用空草稿會移除該角色的全部生效候選。'),
    ...rows.map((c, i) => h('fieldset', [
      h('legend', '候選 ' + (i + 1)), definition(c),
      h('div', { class: 'policy-grid' }, [
        integer(c, 'priority', '優先順序'), currency(c),
        integer(c, 'tokenLimit', 'Token 上限', 1),
        integer(c, 'costLimit', '費用上限（億分之一幣別單位）', 1),
        list(c, 'ticketTypes', '工單類型（空白不限）'), list(c, 'capabilities', '必要能力'),
        list(c, 'repositoryIds', '程式庫 ID'), list(c, 'tools', '工具'),
        h('label', ['資料層級', select('資料層級', c.dataLevel, [
          { value: 'basic', label: '基本分析' }, { value: 'deep', label: '深入分析' },
          { value: 'development', label: '開發作業' },
        ], v => { c.dataLevel = v as Candidate['dataLevel'] })]),
      ]),
      flag('允許備援', c.fallback, v => { c.fallback = v }),
      button('移除候選 ' + (i + 1), () => rows.splice(i, 1)),
    ])),
    button('新增候選', () => rows.push({
      definitionId: '', priority: rows.length, fallback: false, ticketTypes: [], repositoryIds: [],
      capabilities: ['text', 'structured'], tools: role === 'pm' ? [] : ['read'],
      dataLevel: role === 'pm' ? 'basic' : 'development', tokenLimit: 1, costLimit: 1, currency: code,
    })),
  ]
}
