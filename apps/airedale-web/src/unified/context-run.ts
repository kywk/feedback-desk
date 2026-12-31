import { copy, excluded, handoffFields as labels, triggers } from '../locales/sdlc-ctx.ts'
import { defineComponent, h, reactive, ref, type PropType } from 'vue'
import { ApiError, id, type Schema } from './api.ts'
import { button, field, time } from './controls.ts'
import { blocked, categories, checked, choice, keys, lines, list, projection, source, sources, type Session, type Source } from './context-shared.ts'
import { facts } from './layout.ts'
import { originOf, readRun, type Run } from './run-data.ts'
import { incomplete, sameTicket, sameVersion } from './work-data.ts'
import type { PageContext } from './views.ts'

type Snapshot = Schema['ContextSnapshot']
type Detail = Schema['RunDetail']
type Handoff = Schema['RunHandoffView']
const fields = Object.keys(labels) as (keyof typeof labels)[]
function same(a: Run['context'], b: Run['context']) {
  return sameTicket(a.ticket, b.ticket) && sameVersion(a.current, b.current)
}
export function checkHistory(r: Run, history: Schema['RunContextHistory'], view: Handoff) {
  const { runId, attemptId, reservationId } = r.reservation
  if (history.runId !== runId || view.runId !== runId || view.attemptId !== attemptId ||
    !same(view.expected, r.context) || view.stop && (view.stop.runId !== runId || view.stop.attemptId !== attemptId) ||
    history.versions.some(v => v.attemptId !== attemptId || v.reservationId !== reservationId ||
      v.expected.ticket.ticketId !== r.context.ticket.ticketId || v.expected.current.workItemId !== r.context.current.workItemId ||
      v.expected.current.visit.visitId !== r.context.current.visit.visitId)) throw new ApiError(403)
}
async function verifyRun(s: Session, d: Detail) {
  const { data } = await readRun(s.ctx, originOf(d.run), s.signal)
  if (data.run.revision !== d.run.revision || !same(data.run.context, d.run.context) ||
    data.run.reservation.contextVersionId !== d.run.reservation.contextVersionId ||
    data.latestEvidenceId !== d.latestEvidenceId || data.run.state !== d.run.state) throw new ApiError(412)
  return data
}
function usage(name: string, used: number, limit: number) {
  return h('label', [copy.usage(name, used, limit),
    h('meter', { min: 0, max: Math.max(limit, 1), value: used }), used > limit && h('strong', copy.overBudget)])
}
export function snapshot(v: Snapshot, original: boolean) {
  return h('details', { key: v.versionId, open: original }, [
    h('summary', [original ? copy.runInputs : copy.assessment, copy.revisionNumber(v.revision), time(v.capturedAt), v.versionId,
      v.state === 'ready' ? copy.ready : copy.blocked].join(' · ')),
    facts([[copy.node, v.budget.nodeId], [copy.visit, v.expected.current.visit.visitId], [copy.inputRevision, v.expected.current.inputRevision],
      [copy.controlVersion, v.expected.current.controlVersion], [copy.sourceVersionLabel, v.expected.ticket.sourceRevision]]),
    v.blockers.length > 0 && h('strong', { role: 'alert' }, list(v.blockers.map(x => blocked[x]))),
    usage(copy.totalUsage, v.totalTokens, v.budget.limit),
    ...keys.map(k => usage(categories[k], v.used[k], v.budget.allocation[k])),
    ...v.entries.map(e => e.status === 'loaded' ? h('details', [
      h('summary', copy.loaded(categories[e.category], e.required, e.tokens, source(e.source))),
      h('p', e.summary || copy.noSummary),
    ]) : h('p', copy.notLoaded(excluded[e.reason]))),
  ])
}
function handoff(view: Handoff, run: Run) {
  const v = view.status === 'available' ? view.handoff : undefined, stop = view.stop ?? run.stop
  return [h('h3', copy.handoff), stop && facts([[copy.stopReceipt, stop.stopReceiptId || copy.unverified], [copy.capacity, stop.releaseReceiptId || copy.unverified],
    [copy.reconciliation, stop.reconciliationId || copy.unverified]]),
  stop && incomplete(stop) && h('strong', copy.pendingStop),
  v ? [facts([[copy.handoffVersion, v.versionId], [copy.revision, v.revision], [copy.createdAt, time(v.createdAt)],
    [copy.trigger, v.trigger === 'interruption' ? copy.rebuilt : triggers[v.trigger]], [copy.inputVersion, v.contextVersionId],
    [copy.runRevision, v.runRevision], [copy.checkpoint, v.checkpointId || copy.none], [copy.latestEvidence, v.latestEvidenceId || copy.none],
    [copy.goal, v.content.goal], [copy.environment, v.content.environment], ...fields.map(k => [labels[k], list(v.content[k])] as [string, string]),
    [copy.artifacts, list(v.content.artifacts.map(source))], [copy.references, list(v.content.sources.map(source))]]),
    h('details', [h('summary', copy.machine), h('pre', JSON.stringify(v, null, 2))])] : h('p', copy.noHandoff)]
}
function saveForm(s: Session, d: Detail, path: string, match: string, contextVersionId: string) {
  const trigger = ref<keyof typeof triggers>('finish')
  const draft = reactive({ goal: '', environment: '', artifacts: [] as Source[], sources: [] as Source[],
    values: Object.fromEntries(fields.map(k => [k, ''])) })
  async function save() {
    if (!draft.goal.trim() || !draft.environment.trim()) throw new ApiError(400)
    const content: Schema['HandoffContent'] = { goal: draft.goal, environment: draft.environment,
      artifacts: draft.artifacts.length ? checked(draft.artifacts) : [], sources: checked(draft.sources),
      done: [], remaining: [], decisions: [], files: [], branches: [], commits: [], verification: [], blockers: [], openQuestions: [], nextSteps: [] }
    for (const k of fields) content[k] = lines(draft.values[k])
    const { run } = await verifyRun(s, d)
    if (run.stop || !['running', 'warning'].includes(run.state)) throw new ApiError(412)
    await s.write(path, match, { action: 'save', trigger: trigger.value, content, expected: run.context,
      attemptId: run.reservation.attemptId, contextVersionId } satisfies Schema['RecordRunHandoff'])
  }
  return () => h('details', [h('summary', copy.writeHandoff), h('div', { class: 'stack' }, [
    choice(copy.timing, triggers, trigger.value, x => { trigger.value = x }),
    field(copy.goal, draft.goal, x => { draft.goal = x }), field(copy.environment, draft.environment, x => { draft.environment = x }),
    h('small', copy.handoffHint),
    ...fields.map(k => field(labels[k], draft.values[k], x => { draft.values[k] = x }, true)),
    sources(draft.artifacts, copy.artifact), sources(draft.sources, copy.handoffSource), button(copy.saveHandoff, () => s.run(save)),
  ])])
}

async function history(s: Session, d: Detail) {
  const r = d.run, { runId, attemptId, contextVersionId } = r.reservation
  const path = '/runs/' + id(runId)
  const [inputs, record] = await Promise.all([
    s.read<Schema['RunContextHistory']>(path + '/context'),
    s.read<Handoff>(path + '/handoff'),
  ])
  s.signal.throwIfAborted()
  const view = record.data
  checkHistory(r, inputs.data, view)
  if (view.status === 'restricted') throw new ApiError(403)
  const versions = [...inputs.data.versions].sort((a, b) => b.revision - a.revision)
  const current = versions.find(v => v.versionId === contextVersionId)
  const latest = versions[0]
  const extra = reactive<Source[]>([]), reason = ref('')
  const developer = s.ctx.workspace.roles.includes('developer')
  const writable = developer && r.allowedActions.some(a => a === 'pause' || a === 'stop') && !r.stop && !view.stop && ['running', 'warning'].includes(r.state) &&
    latest && same(latest.expected, r.context)
  const form = writable && current && same(current.expected, r.context) && current.state === 'ready' && latest.state === 'ready'
    ? saveForm(s, d, path + '/handoff', record.etag, current.versionId) : undefined
  async function supplement() {
    if (!reason.value.trim()) throw new ApiError(400)
    await verifyRun(s, d)
    await s.write(path + '/context', inputs.etag, { attemptId, expected: r.context, baseVersionId: latest.versionId,
      reason: reason.value, sources: checked(extra) } satisfies Schema['SupplementRunContext'])
  }
  async function rebuild() {
    const fresh = await verifyRun(s, d)
    if (!fresh.latestEvidenceId || !fresh.run.allowedActions.includes('reconcile') || !contextVersionId) throw new ApiError(412)
    await s.write(path + '/handoff', record.etag, { action: 'rebuild', attemptId, contextVersionId,
      expected: fresh.run.context, runRevision: fresh.run.revision } satisfies Schema['RecordRunHandoff'])
  }
  return () => [
    h('h3', copy.history), h('p', copy.historyHint),
    versions.length ? versions.map(v => snapshot(v, v === current)) : h('p', copy.noInputs),
    writable && h('details', [h('summary', copy.supplement), sources(extra), field(copy.supplementReason, reason.value, x => { reason.value = x }),
      button(copy.reevaluate, () => s.run(supplement))]),
    ...handoff(view, r), form?.(),
    !d.latestEvidenceId ? h('p', copy.missingEvidenceHint) :
      current && r.allowedActions.includes('reconcile') && button(copy.rebuild, () => s.run(rebuild)),
  ]
}

export const RunContext = defineComponent({
  props: { ctx: { type: Object as PropType<PageContext>, required: true }, detail: { type: Object as PropType<Detail>, required: true },
    fail: { type: Function as PropType<(e: unknown) => void>, required: true } },
  setup({ ctx, detail, fail }) {
    const open = ref(false), panel = projection(ctx, s => history(s, detail), fail)
    return () => h('section', { class: 'context-panel stack' }, [
      h('div', { class: 'row' }, [
        button(open.value ? copy.hideHistory : copy.showHistory, () => {
          open.value = !open.value
          if (open.value) panel.refresh()
          else panel.clear()
        }),
        ctx.allowed.has('context') && button(copy.goRules, () => ctx.go('context')),
      ]),
      open.value && panel.view(),
    ])
  },
})
