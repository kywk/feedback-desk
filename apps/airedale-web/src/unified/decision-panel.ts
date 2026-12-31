import { list, note, numbers } from '../locale.ts'
import { copy, steps, urgency, state } from '../locales/sdlc-ctx.ts'
import { useRunDialog } from './run-dialog.ts'
import { pending, type Run } from './run-data.ts'
import { h, nextTick, reactive, ref, shallowRef } from 'vue'
import { ApiError, uuid, type Schema } from './api.ts'
import { button, field, select, time } from './controls.ts'
import { available, checking, draft, inspect, kinds, labels, modes, submit, targets,
  type Action, type DecisionOrigin, type Review, type Summary, type Target } from './decision-data.ts'
import { targetField } from './decision-fields.ts'
import { facts } from './layout.ts'
import { failure, incomplete, sameTicket, sameVersion, type Snapshot } from './work-data.ts'
import type { PageContext } from './views.ts'

const number = numbers()
const who = (t: Target) => targets[t.type] + ('id' in t ? ' · ' + t.id : 'role' in t ? ' · ' + t.role : '')
export function summaryLine(s: Summary) {
  return [
    h('strong', [kinds[s.kind], urgency[s.urgency], state[s.state], s.overdue && copy.overdue].filter(Boolean).join(' · ')),
    h('small', copy.period(time(s.openedAt), time(s.dueAt))),
    h('p', copy.blockedItems(s.scope, s.blockedItemIds.length)),
  ]
}
export function stopEvidence(stops: Schema['StopCheck'][]) {
  return stops.map(s => h('section', { class: 'ds-group' }, [
    h('h3', incomplete(s) ? copy.pendingRelease : copy.stopped),
    facts([[copy.run, s.runId], [copy.attempt, s.attemptId], [copy.stopReceipt, s.stopReceiptId || copy.unverified],
      [copy.releaseReceipt, s.releaseReceiptId || copy.unverified], [copy.reconciliation, s.reconciliationId || copy.unverified]]),
  ]))
}

function mergedStops({ detail, card }: Review) {
  const stops = new Map<string, Schema['StopCheck']>()
  for (const stop of [...detail.stops, ...card?.item.detail?.stops ?? []]) {
    const key = stop.runId + '/' + stop.attemptId
    if (!stops.has(key) || incomplete(stop)) stops.set(key, stop)
  }
  return [...stops.values()]
}

export function decisionPanel(ctx: PageContext, signal: AbortSignal, failed: (e: unknown) => void,
  done: (message: string) => void, embedded = false, snapshot?: Snapshot) {
  const current = shallowRef<Review>(), selected = ref(''), saving = ref(false), error = note()
  const policyOpen = ref(false), expanded = ref(false), heading = ref<HTMLElement>(), runId = ref('')
  const drafts = new Map<string, { version: string; form: ReturnType<typeof draft> }>()
  let controller: AbortController | undefined
  let origin = '', scroll = 0
  const monitor = useRunDialog(ctx, signal, e => { clear(); failed(e) }, () => {
    const d = current.value?.detail
    runId.value = ''
    if (d) open(d.binding.ticket.ticketId, d.summary, false, 'back')
  })
  function leave() {
    monitor.clear()
    controller?.abort()
    current.value = undefined
    selected.value = runId.value = ''
  }
  function clear() {
    leave()
    origin = error.value = ''
    expanded.value = false
    drafts.clear()
  }
  signal.addEventListener('abort', clear, { once: true })
  async function open(ticketId: string, summary: DecisionOrigin, focus = true, navigation?: 'enter' | 'back', source?: Run) {
    if (saving.value || signal.aborted) return
    controller?.abort()
    controller = new AbortController()
    const active = AbortSignal.any([signal, controller.signal])
    const key = summary.ref.decisionId
    selected.value = key
    current.value = undefined
    expanded.value = !!navigation && expanded.value
    if (!navigation) policyOpen.value = false
    error.value = ''
    try {
      const review = await inspect(ctx, ticketId, summary, active)
      active.throwIfAborted()
      if (snapshot) {
        const { decision, ticket, current } = review.detail.binding
        const pending = snapshot.item.detail?.pendingDecisions?.find(d => d.ref.decisionId === key)
        if (!pending || pending.state !== review.detail.summary.state || snapshot.etag !== review.card?.etag ||
          !sameTicket(ticket, snapshot.item.ticket) || !sameVersion(current, snapshot.item.current) ||
          !sameVersion(current, pending.current) || decision.round !== pending.ref.round ||
          decision.revision !== pending.ref.revision) throw new ApiError(412)
      }
      if (source) {
        review.runPending = pending(source) || !!source.stop && incomplete(source.stop)
        const b = review.detail.binding
        if (!sameTicket(b.ticket, source.context.ticket) || !sameVersion(b.current, source.context.current) ||
          summary.ref.round !== b.decision.round || summary.ref.revision !== b.decision.revision ||
          review.detail.summary.runId && review.detail.summary.runId !== source.reservation.runId) throw new ApiError(412)
      }
      const version = JSON.stringify([ctx.principal.userId, ctx.workspace.workspaceId, review.detail.binding, review.etag, review.card?.etag, checking(review)])
      if (drafts.get(key)?.version !== version || !['pending', 'checking'].includes(review.detail.summary.state)) {
        drafts.set(key, { version, form: reactive(draft()) })
        expanded.value = false
      }
      current.value = review
      await nextTick()
      if (active.aborted) return
      if (navigation === 'enter' && (review.detail.summary.runId === origin ||
        mergedStops(review).some(x => x.runId === origin))) {
        runId.value = origin
        const { ticket, current } = review.detail.binding
        monitor.open({ runId: origin, context: { ticket, current },
          attemptId: mergedStops(review).find(s => s.runId === origin)?.attemptId })
      } else if (navigation) {
        const target = heading.value?.parentElement?.querySelector<HTMLElement>('[data-run="' + origin + '"]') ?? heading.value
        target?.focus({ preventScroll: true })
        window.scrollTo(0, scroll)
      } else if (focus) heading.value?.focus()
    } catch (e) { if (!active.aborted) { clear(); failed(e) } }
  }
  async function send(action: Action) {
    const review = current.value, active = controller?.signal
    if (!review || !active || active.aborted || saving.value) return
    saving.value = true
    error.value = ''
    try {
      const result = await submit(ctx, review, action, drafts.get(selected.value)!.form, active)
      active.throwIfAborted()
      const d = 'decision' in result ? result.decision : undefined
      const message = copy.receipt(d ? copy.votes(steps[d.nextStep], d.approval?.remaining) : copy.checkStatus, result.receipt.receiptId)
      clear()
      done(message)
    } catch (e) {
      if (active.aborted) return
      if (e instanceof ApiError && [400, 422].includes(e.status)) error.value = () => failure(e)
      else { clear(); failed(e) }
    } finally { saving.value = false }
  }
  function run(review: Review) {
    const { card } = review
    const record = card?.item.detail?.runs.find(r => r.runId === runId.value)
    return monitor.render(copy.back, record && facts([
      [copy.actor, record.actor || record.processor], [copy.start, time(record.startedAt)],
      [copy.end, record.endedAt ? time(record.endedAt) : copy.noEnd], [copy.runEvidence, record.evidenceIds && list(record.evidenceIds) || copy.noEvidence],
      ['Context', record.contextSummary || copy.absent]]))
  }
  function render() {
    if (!selected.value) return
    const review = current.value
    if (!review) return h('p', { role: 'status' }, copy.rechecking)
    const { detail: d, card } = review
    const { help, binding: b, policy, summary: s, approval: a } = d
    const form = drafts.get(selected.value)!.form
    const actions = available(ctx, review)
    const blocked = checking(review)
    const stops = mergedStops(review)
    const runs = [...new Set([s.runId, ...stops.map(x => x.runId)].filter((x): x is string => !!x))]
    return h('section', { class: 'stack decision', 'aria-label': copy.decision }, [
      h('h2', { ref: heading, tabindex: -1 }, help.question),
      h('p', copy.suggestion + help.suggestion), h('p', copy.impact + help.impact), h('p', help.background),
      ...summaryLine(s),
      s.overdue && h('p', copy.overdueHint),
      blocked && h('strong', { role: 'alert' }, copy.stopHint),
      !!d.missingEvidence.length && h('strong', { role: 'alert' }, copy.missing + list(d.missingEvidence)),
      facts([[copy.blockedLabel, list(s.blockedItemIds) || copy.none], [copy.waiting, list(help.waitingItemIds) || copy.none],
        [copy.assignee, who(d.assignee)], [copy.workItem, b.current.workItemId], [copy.nextStep, steps[d.nextStep]], [copy.sourceNode, d.sourceNodeId],
        [copy.suggestedReturn, d.suggestedReturnNodeId || copy.byWorkflow], [copy.release, b.scope],
        [copy.level, d.escalationLevel], [copy.last, d.lastNotificationAt ? time(d.lastNotificationAt) : copy.notSent],
        [copy.nextNotification, d.nextNotificationAt ? time(d.nextNotificationAt) : copy.notScheduled]]),
      h('details', { open: policyOpen.value, onToggle: (e: Event) => { policyOpen.value = (e.target as HTMLDetailsElement).open } }, [h('summary', copy.notificationPolicy), facts([
        [copy.owner, who(policy.owner)], [copy.fallback, policy.fallbackGroupId], [copy.calendar, policy.calendarId],
        [copy.due, number(policy.dueMinutes)], [copy.reminders, list(policy.reminderMinutes.map(number)) || copy.none],
        [copy.escalations, list(policy.escalations.map(e => copy.after(e.afterMinutes, who(e.target)))) || copy.none],
      ])]),
      a && policy.approval && [
        h('h3', copy.votes(modes[policy.approval.mode], a.remaining)),
        facts([[copy.approvalTargets, list(policy.approval.targets.map(who))], [copy.eligible, list(a.eligibleIds) || copy.none],
          [copy.proposer, a.proposerId], [copy.approved, list(a.approvedBy) || copy.none],
          [copy.nextVoter, a.nextVoterId || copy.unspecified], [copy.self, policy.approval.prohibitSelfApproval ? copy.prohibited : copy.byEligibility],
          [copy.independent, a.independentReviewPending ? copy.pendingIndependent : policy.approval.independentReview ? copy.confirmed : copy.notRequired]]),
      ],
      ...stopEvidence(stops),
      !embedded && runs.map(key => h('button', { type: 'button', 'data-run': key, disabled: saving.value,
        onClick: () => {
          origin = key
          scroll = window.scrollY
          open(b.ticket.ticketId, s, false, 'enter')
        } }, runs.length === 1 ? copy.linkedRun : copy.viewRun(key))),
      runId.value && run(review),
      !blocked && button(expanded.value ? copy.collapse : d.missingEvidence.length ? copy.viewMissing : copy.viewEvidence, () => { expanded.value = !expanded.value }, false, saving.value),
      (expanded.value || blocked) && [
        facts([[copy.options, list(help.options) || copy.none], [copy.required, policy.approval && list(policy.approval.requiredEvidence) || copy.unspecified],
          [copy.evidence, list(help.evidenceIds) || copy.notYet], [copy.decisionRound, s.ref.round + ' · v' + s.ref.revision],
          [copy.visit, b.current.visit.visitId], [copy.inputVersion, b.ticket.inputRevision + ' · ' + b.current.inputRevision],
          [copy.controlVersion, b.ticket.controlVersion + ' · ' + b.current.controlVersion], [copy.policy, b.policyVersionId],
          [copy.bases, list(b.repositoryBases.map(r => r.repositoryId + ' · ' + r.baseRevision)) || copy.none]]),
        ...b.results.map(v => {
          const result = card?.item.detail?.results.find(r => r.version.resultId === v.resultId && r.version.revision === v.revision)
          return h('div', { class: 'ds-group' }, [h('strong', v.resultId + ' · v' + v.revision),
            result && [h('p', result.result.summary), h('p', result.result.tests), h('p', result.result.evidenceIds && list(result.result.evidenceIds))]])
        }),
        ...d.history?.map(r => h('p', copy.round(r.decision.round) + ' · ' + time(r.at) + ' · ' + r.actorId +
          ' · ' + labels[r.action] + ' · ' + r.reason)) ?? [],
        error.value && h('p', { role: 'alert' }, error.value),
        actions.length > 0 && h('fieldset', { class: 'stack', disabled: saving.value }, [
          actions.includes('choose') && select(copy.option, form.option, [{ label: copy.choose, value: '' }, ...help.options], v => { form.option = v }),
          actions.includes('assign') && [targetField(copy.assignTo, form.assignee, t => { form.assignee = t }), h('small', copy.assignHint)],
          actions.some(x => !['choose', 'assign'].includes(x)) && field(blocked ? copy.checkReason : copy.reply, form.reason, v => { form.reason = v }, true),
          (actions.includes('supplement') || !a && actions.includes('request_evidence')) &&
            field(copy.ids, form.evidence, v => { form.evidence = v }),
          actions.includes('takeover') && h('p', copy.takeoverHint),
          actions.includes('return_ai') && h('p', copy.returnHint),
          h('div', { class: 'row' }, actions.map(x => button(labels[x], () => send(x), false,
            x === 'choose' ? !form.option : x === 'assign' ? 'id' in form.assignee ? !uuid.test(form.assignee.id) :
              'role' in form.assignee && !form.assignee.role.trim() : !form.reason.trim()))),
        ]),
      ],
    ])
  }
  return { open, leave, clear, render, selected, saving, canOpenTicket: () => !!current.value && !checking(current.value) }
}
