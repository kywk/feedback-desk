import { list, numbers } from '../locale.ts'
import { copy, workEvents as events, warnings, actions as labels } from '../locales/sdlc-work.ts'
import { useClaim } from './agent-claim.ts'
import { decisionPanel, stopEvidence } from './decision-panel.ts'
import { kinds } from './decision-data.ts'
import { computed, h, reactive, ref } from 'vue'
import { badge, button, field, mark, select, time } from './controls.ts'
import { tabList, tabPanel, type Tab } from './layout.ts'
import { actions, writeCard, type Item, type Snapshot } from './work-data.ts'
import { ApiError, id, type Schema } from './api.ts'
import type { PageContext } from './views.ts'

const number = numbers()
const states = {
  waiting_agent: mark('clock', () => copy.waitingAgent), agent_running: mark('spark', () => copy.agentRunning, 'info'),
  waiting_human: mark('person', () => copy.waitingHuman), human_running: mark('person', () => copy.humanRunning, 'info'),
  waiting_approval: mark('review', () => copy.waitingApproval, 'warning'), waiting_dependency: mark('link', () => copy.waitingDependency),
  paused: mark('clock', () => copy.paused), failed: mark('alert', () => copy.failed, 'danger'), completed: mark('check', () => copy.completed, 'success'),
  stopping: mark('clock', () => copy.stopping, 'warning'), reconciliation_required: mark('alert', () => copy.reconciling, 'warning'),
  needs_help: mark('alert', () => copy.question, 'warning'),
}
export const state = (item: Pick<Item, 'state'>) => badge(states[item.state])
export const alerts = (item: Item) => item.warnings.map(w => badge(mark('alert', warnings[w], 'warning')))
const decisions = () => ({ ...labels, ...events, approve: copy.approve, reject: copy.reject })
const tabs = (): Tab<string>[] => [
  { key: 'work', label: copy.work, icon: 'list' }, { key: 'results', label: copy.results, icon: 'review' },
  { key: 'runs', label: copy.runs, icon: 'clock' }, { key: 'delivery', label: copy.delivery, icon: 'check' },
  { key: 'context', label: 'Context', icon: 'link' },
]
function version(v: Schema['ResultVersion']) { return v.resultId + ' · v' + number(v.revision) }

export function evidence(item: Item, section: string) {
  const d = item.detail
  if (!d) return [h('p', copy.noEvidence)]
  const entries = () => {
    switch (section) {
      case 'work': return [h('h3', copy.requirements), h('p', d.requirements), h('h3', copy.criteria), h('p', d.acceptanceCriteria)]
      case 'results': return [
        ...d.results.map(r => h('div', { class: 'ds-group' }, [
          h('strong', (r.valid ? copy.validResult : copy.invalidResult)(version(r.version))),
          h('p', r.result.summary), h('small', copy.author(r.authorId) + ' · ' + time(r.submittedAt)),
          h('p', copy.run(r.runId, r.current.visit.visitId)),
          !!r.result.evidenceIds?.length && h('p', copy.evidence(list(r.result.evidenceIds))),
        ])),
        ...d.decisions.map(x => h('div', { class: 'ds-group' }, [
          h('strong', decisions()[x.action] + ' · ' + time(x.at)), h('p', x.reason),
          h('small', copy.visit(x.visitId) + (x.version ? ' · ' + version(x.version) : '')),
        ])),
      ]
      case 'delivery': return d.results.map(r => h('div', { class: 'ds-group' }, [
        h('strong', version(r.version)), h('p', copy.modifications(r.result.changes || copy.missing)),
        h('p', copy.testing(r.result.tests || copy.missing)),
      ]))
      case 'context': return d.runs.flatMap(r => r.contextSummary ? [h('strong', r.runId), h('p', r.contextSummary)] : [])
      default: return d.runs.map(r => h('div', { class: 'ds-group' }, [
        h('strong', (r.processor === 'ai' ? 'AI' : copy.human) + ' · ' + (r.actor || r.processor)),
        h('p', copy.run(r.runId, r.visitId)),
        h('small', r.endedAt ? copy.range(time(r.startedAt), time(r.endedAt)) : copy.noEnd(time(r.startedAt))),
        !!r.evidenceIds?.length && h('p', copy.evidence(list(r.evidenceIds))),
      ]))
    }
  }
  const rows = entries()
  return rows.length ? rows : [h('p', { class: 'ds-empty' }, copy.noRecords)]
}

export function dependencies(ctx: PageContext, item: Item) {
  const { mode, itemIds } = item.dependencies
  return h('div', { class: 'row' }, [
    h('strong', !itemIds.length ? copy.noDependencies : mode === 'all' ? copy.requireAll : copy.requireAny),
    ...item.detail?.joins?.map(j => h('span', [
      (j.mode === 'all' ? copy.joinAll : copy.joinAny) + ' · ' + j.joinNodeId + ' · ' + copy.round(j.round) + ' · ' +
        number(j.completedIds.length) + '/' + number(j.memberIds.length) + ' ' + (j.joined ? copy.joined : copy.joining) + ' · ' + j.groupId,
    ])) ?? [],
    ...itemIds.map(key => button(key, () => ctx.go('board', ctx.filter, key))),
  ])
}

export function identifiers(text: string) {
  return [...new Set(text.trim().split(/[,，\s]+/).filter(Boolean).map(id))]
}

export function editor(ctx: PageContext, snapshot: Snapshot, signal: AbortSignal,
  done: () => void, failed: (e: unknown) => void, target?: string) {
  const { item } = snapshot
  const claim = useClaim(ctx, snapshot, signal, failed)
  const tab = ref('work')
  const allowed = actions(item, ctx.workspace.roles)
  const choice = ref<typeof allowed[number]>()
  const panel = decisionPanel(ctx, signal, failed, done, false, snapshot)
  const help = reactive({ background: '', suggestion: '', impact: '', options: '', waiting: '' })
  const busy = ref(false)
  const form = reactive({ text: '', changes: '', tests: '', evidence: '', step: '' })
  const steps = () => item.nextSteps.map((s, i) => ({ value: String(i), label: events[s.event] + ' → ' + s.targetNodeId }))
  if (target && allowed.includes('transition')) {
    const matches = steps().filter(s => item.nextSteps[Number(s.value)].targetNodeId === target)
    if (matches.length) choice.value = 'transition'
    if (matches.length === 1) form.step = matches[0].value
  }
  async function confirm() {
    const action = choice.value, text = form.text.trim()
    if ((action === 'transition' && !form.step) || !text || !action || busy.value || signal.aborted || action === 'review') return
    busy.value = true
    const base = { ticket: item.ticket, expected: item.current }
    try {
      const body = action === 'transition' ? { ...base, transition: item.nextSteps[Number(form.step)], reason: text }
        : action === 'help' ? { ...base, action: 'help' as const, help: { question: text, background: help.background.trim(),
          suggestion: help.suggestion.trim(), impact: help.impact.trim(), waitingItemIds: identifiers(help.waiting),
          options: [...new Set(help.options.split('\n').map(x => x.trim()).filter(Boolean))], evidenceIds: identifiers(form.evidence) } }
        : action === 'submit' ? { ...base, action, result: { summary: text, changes: form.changes.trim() || undefined,
          tests: form.tests.trim() || undefined, evidenceIds: identifiers(form.evidence) } } as const
        : action === 'answer' ? { ...base, action, answer: text } as const : { ...base, action, reason: text } as const
      await writeCard(ctx, snapshot, body, signal)
      if (!signal.aborted) done()
    } catch (e) { if (!signal.aborted) failed(e) }
  }
  async function openDecision(decisionId: string) {
    const summary = item.detail?.pendingDecisions?.find(d => d.ref.decisionId === decisionId)
    if (!summary || summary.state !== 'pending') throw new ApiError(412)
    await panel.open(item.ticket.ticketId, summary)
  }
  function controls() {
    if (claim.active.value) return claim.render()
    const a = choice.value
    if (!a) return h('div', { class: 'stack' }, [
      !panel.selected.value && claim.render(),
      !panel.selected.value && stopEvidence(item.detail?.stops ?? []),
      ctx.workspace.roles.some(r => r === 'developer' || r === 'reviewer') && item.detail?.pendingDecisions?.map(d =>
        button(kinds[d.kind] + ' · ' + d.ref.decisionId, () => panel.open(item.ticket.ticketId, d), false, panel.saving.value)),
      panel.render(),
      !panel.selected.value && h('div', { class: 'row' }, allowed.map(action => button(labels[action], () => {
        if (action === 'review') ctx.go('reviews', undefined, item.ticket.ticketId)
        else choice.value = action
      }))),
    ])
    return h('fieldset', { class: 'stack', disabled: busy.value }, [
      h('strong', labels[a]),
      a === 'transition' && select(copy.target, form.step, [{ value: '', label: copy.chooseStep }, ...steps()], v => { form.step = v }),
      a === 'takeover' && h('p', copy.takeoverHint),
      a === 'transition' && item.nextSteps[Number(form.step)]?.event === 'skip' && form.step !== '' &&
        h('p', copy.skipHint),
      a === 'help' && [
        field(copy.background, help.background, v => { help.background = v }, true),
        field(copy.options, help.options, v => { help.options = v }, true),
        field(copy.suggestion, help.suggestion, v => { help.suggestion = v }),
        field(copy.impact, help.impact, v => { help.impact = v }),
        field(copy.evidenceIds, form.evidence, v => { form.evidence = v }),
        field(copy.waitingIds, help.waiting, v => { help.waiting = v }),
      ],
      a === 'return_ai' && h('p', copy.returnHint),
      field(a === 'help' ? copy.helpQuestion : a === 'submit' ? copy.internalSummary : a === 'answer' ? copy.response : copy.reason, form.text, v => { form.text = v }, true),
      a === 'submit' && [
        field(copy.changes, form.changes, v => { form.changes = v }, true),
        field(copy.tests, form.tests, v => { form.tests = v }, true),
        field(copy.evidenceIds, form.evidence, v => { form.evidence = v }),
        h('small', copy.submitHint),
      ],
      h('div', { class: 'row' }, [button(copy.cancel, () => {
        choice.value = undefined
        help.background = help.suggestion = help.impact = help.options = help.waiting = ''
        form.text = form.changes = form.tests = form.evidence = form.step = ''
      }), button(copy.confirm[a], confirm, true, !form.text.trim() ||
        a === 'help' && (!help.background.trim() || !help.suggestion.trim() || !help.impact.trim()) || (a === 'transition' && !form.step))]),
    ])
  }
  function content() {
    const key = 'item-' + item.current.workItemId
    return [
      tabList(key, copy.itemDetails, tabs(), tab.value, v => { tab.value = v }),
      tabPanel(key, tab.value, [
        tab.value === 'work' && [h('p', item.summary), dependencies(ctx, item)],
        ...evidence(item, tab.value),
        tab.value === 'delivery' && button(copy.ticketProgress, () => ctx.go('tickets', undefined, item.ticket.ticketId)),
      ]), controls(),
    ]
  }
  return { busy: computed(() => busy.value || claim.busy.value || panel.saving.value), controls, content, openDecision }
}
