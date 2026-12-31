import { h } from 'vue'
import { button, field, select } from './controls.ts'
import { kinds, modes, targets, type Target } from './decision-data.ts'
import type { Schema } from './api.ts'

export function options(values: Record<string, string>) {
  return Object.entries(values).map(([value, label]) => ({ value, label }))
}
export function targetField(label: string, target: Target, set: (t: Target) => void, person = false) {
  return [
    !person && h('label', [label, select(label, target.type, options(targets), v => {
      const type = v as Target['type']
      if (type === 'role') set({ type, role: '' })
      else if (type === 'person' || type === 'group' || type === 'repository_maintainer') set({ type, id: '' })
      else set({ type })
    })]),
    'id' in target && field(label + ' · ' + targets[target.type] + ' ID', target.id, id => set({ ...target, id })),
    'role' in target && field(label + ' · 角色名稱', target.role, role => set({ ...target, role })),
  ]
}
type Human = Extract<Schema['WorkflowProcessor'], { type: 'human' }>
const rule = (): Schema['ApprovalRule'] => ({ mode: 'single', targets: [{ type: 'person', id: '' }],
  prohibitSelfApproval: true, independentReview: true, requiredEvidence: [] })
function check(label: string, checked: boolean, change: (v: boolean) => void) {
  return h('label', { class: 'ds-check' }, [h('input', { type: 'checkbox', checked,
    onChange: (e: Event) => change((e.target as HTMLInputElement).checked) }), label])
}
function integerField(label: string, value: number, change: (v: number) => void) {
  return field(label, String(value || ''), v => change(Number(v)))
}
export function policyFields(p: Human) {
  const d = p.decisionPolicy, a = d?.approval
  return [
    check('需人工核准', p.approvalRequired, on => {
      p.approvalRequired = on
      if (!d) return
      if (on) d.approval = rule()
      else {
        delete d.approval
        if (d.kind === 'approval') d.kind = 'decision'
      }
    }),
    check('設定人工決策政策', !!d, on => {
      if (!on) delete p.decisionPolicy
      else p.decisionPolicy = { kind: p.approvalRequired ? 'approval' : 'decision', owner: { type: 'role', role: p.role },
        fallbackGroupId: '', calendarId: '', dueMinutes: 480, reminderMinutes: [], escalations: [],
        ...p.approvalRequired && { approval: rule() } }
    }),
    d && [
      select('決策類別', d.kind, options(kinds), v => {
        d.kind = v as typeof d.kind
        if (v === 'approval') { p.approvalRequired = true; d.approval ??= rule() }
      }),
      targetField('責任人', d.owner, t => { d.owner = t }),
      field('備援群組 ID', d.fallbackGroupId, v => { d.fallbackGroupId = v }),
      field('工作日曆 ID', d.calendarId, v => { d.calendarId = v }),
      h('small', '從開立時計算工作分鐘。逐級通知時間須遞增，逾時不會自動核准。'),
      integerField('期限（工作分鐘）', d.dueMinutes, v => { d.dueMinutes = v }),
      ...d.reminderMinutes.map((m, i) => [
        integerField('提醒時間 ' + (i + 1), m, v => { d.reminderMinutes[i] = v }),
        button('移除提醒', () => d.reminderMinutes.splice(i, 1)),
      ]),
      button('新增提醒', () => d.reminderMinutes.push(0)),
      ...d.escalations.map((e, i) => [
        integerField('第 ' + (i + 1) + ' 級通知時間', e.afterMinutes, v => { e.afterMinutes = v }),
        targetField('通知對象', e.target, t => { e.target = t }),
        button('移除通知', () => d.escalations.splice(i, 1)),
      ]),
      button('新增逐級通知', () => d.escalations.push({ afterMinutes: 0, target: { type: 'workspace_admin' } })),
    ],
    a && [
      select('核准方式', a.mode, options(modes), v => {
        a.mode = v as typeof a.mode
        if (v === 'quorum') a.minimum = 1
        else delete a.minimum
        if (v === 'single') a.targets = a.targets.slice(0, 1)
        if (v === 'single')
          a.targets = a.targets.map(t => t.type === 'person' ? t : { type: 'person', id: '' })
      }),
      a.mode === 'quorum' && integerField('最低核准人數', a.minimum!, v => { a.minimum = v }),
      ...a.targets.map((t, i) => [
        targetField('核准人 ' + (i + 1), t, v => { a.targets[i] = v }, a.mode === 'single'),
        a.targets.length > 1 && button('移除核准人', () => a.targets.splice(i, 1)),
      ]),
      a.mode !== 'single' && button('新增核准人', () => a.targets.push({ type: 'person', id: '' })),
      check('禁止自批', a.prohibitSelfApproval, v => { a.prohibitSelfApproval = v }),
      check('需要獨立審查', a.independentReview, v => { a.independentReview = v }),
      field('必要證據（每行一項）', a.requiredEvidence.join('\n'), v => { a.requiredEvidence = v ? v.split('\n') : [] }, true),
    ],
  ]
}
