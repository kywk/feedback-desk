import { copy } from '../locales/sdlc-ctx.ts'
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
    'role' in target && field(label + copy.roleName, target.role, role => set({ ...target, role })),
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
    check(copy.humanApproval, p.approvalRequired, on => {
      p.approvalRequired = on
      if (!d) return
      if (on) d.approval = rule()
      else {
        delete d.approval
        if (d.kind === 'approval') d.kind = 'decision'
      }
    }),
    check(copy.setPolicy, !!d, on => {
      if (!on) delete p.decisionPolicy
      else p.decisionPolicy = { kind: p.approvalRequired ? 'approval' : 'decision', owner: { type: 'role', role: p.role },
        fallbackGroupId: '', calendarId: '', dueMinutes: 480, reminderMinutes: [], escalations: [],
        ...p.approvalRequired && { approval: rule() } }
    }),
    d && [
      select(copy.decisionType, d.kind, options(kinds), v => {
        d.kind = v as typeof d.kind
        if (v === 'approval') { p.approvalRequired = true; d.approval ??= rule() }
      }),
      targetField(copy.owner, d.owner, t => { d.owner = t }),
      field(copy.fallbackId, d.fallbackGroupId, v => { d.fallbackGroupId = v }),
      field(copy.calendarId, d.calendarId, v => { d.calendarId = v }),
      h('small', copy.timingHint),
      integerField(copy.due, d.dueMinutes, v => { d.dueMinutes = v }),
      ...d.reminderMinutes.map((m, i) => [
        integerField(copy.reminder(i + 1), m, v => { d.reminderMinutes[i] = v }),
        button(copy.removeReminder, () => d.reminderMinutes.splice(i, 1)),
      ]),
      button(copy.addReminder, () => d.reminderMinutes.push(0)),
      ...d.escalations.map((e, i) => [
        integerField(copy.escalation(i + 1), e.afterMinutes, v => { e.afterMinutes = v }),
        targetField(copy.notify, e.target, t => { e.target = t }),
        button(copy.removeNotification, () => d.escalations.splice(i, 1)),
      ]),
      button(copy.addEscalation, () => d.escalations.push({ afterMinutes: 0, target: { type: 'workspace_admin' } })),
    ],
    a && [
      select(copy.approvalMode, a.mode, options(modes), v => {
        a.mode = v as typeof a.mode
        if (v === 'quorum') a.minimum = 1
        else delete a.minimum
        if (v === 'single') a.targets = a.targets.slice(0, 1)
        if (v === 'single')
          a.targets = a.targets.map(t => t.type === 'person' ? t : { type: 'person', id: '' })
      }),
      a.mode === 'quorum' && integerField(copy.minimum, a.minimum!, v => { a.minimum = v }),
      ...a.targets.map((t, i) => [
        targetField(copy.approver(i + 1), t, v => { a.targets[i] = v }, a.mode === 'single'),
        a.targets.length > 1 && button(copy.removeApprover, () => a.targets.splice(i, 1)),
      ]),
      a.mode !== 'single' && button(copy.addApprover, () => a.targets.push({ type: 'person', id: '' })),
      check(copy.noSelf, a.prohibitSelfApproval, v => { a.prohibitSelfApproval = v }),
      check(copy.requireIndependent, a.independentReview, v => { a.independentReview = v }),
      field(copy.requiredLines, a.requiredEvidence.join('\n'), v => { a.requiredEvidence = v ? v.split('\n') : [] }, true),
    ],
  ]
}
