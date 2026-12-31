import { dates, numbers, list } from '../locale.ts'
import { runText as t, reasons as incidentReasons, events, requests, progressSources as sources } from '../locales/sdlc-ops.ts'
import { h } from 'vue'
import type { Schema } from './api.ts'
import { facts } from './layout.ts'
import { badge } from './controls.ts'
import { health, pending, states, type Run } from './run-data.ts'
import { policyFacts } from './run-policy.ts'
import { incomplete } from './work-data.ts'

const number = numbers()
const amount = (value?: number | null) => value == null ? t.unknown : number(value)
const date = dates({ dateStyle: 'short', timeStyle: 'medium', hourCycle: 'h23' })
export const stamp = (value?: string) => value && Number.isFinite(Date.parse(value)) ? date(new Date(value)) : t.noRecord
const reasons: Record<string, string> = incidentReasons
const incident = (i: Schema['RunIncident']) => i.code + ' · ' + (reasons[i.reason] ?? i.reason)
function report(s: Schema['RunSignal'], effective: boolean) {
  switch (s.kind) {
    case 'heartbeat': return t.heartbeat
    case 'progress': return [effective ? t.progress : t.ignored, sources[s.source], s.evidenceId].join(' · ')
    case 'error': return t.error(s.errorId, s.evidenceId)
    case 'result': return t.result(s.result, s.reasonId, s.evidenceId, s.receiptId)
    case 'probe': return t.probe(s.queryId, s.status, s.evidenceId)
    case 'cleanup': return t.cleanup(s.queryId, s.stopReceiptId, s.releaseReceiptId, s.reconciliationId)
  }
}
export function describe(e: Schema['RunTimelineEvent']) {
  switch (e.kind) {
    case 'report': return t.report + number(e.sequence) + ' · ' + report(e.signal, e.effectiveProgress)
    case 'control': return requests[e.action]
    case 'incident': return incident(e.incident)
    case 'notified': return t.notification(reasons[e.reason] ?? e.reason) + ' · ' + e.notificationId
    default: return events[e.kind] + ' · ' + ('queryId' in e ? e.queryId : e.evidenceId)
  }
}
export function summary(r: Run) {
  return [
    badge({ text: states[r.state], icon: pending(r) || r.incident ? 'alert' : 'clock', tone: pending(r) || r.incident ? 'warning' : 'info' }), r.incident && h('strong', incident(r.incident)),
    h('span', t.service(health[r.health], r.reservation.instanceId)),
    h('span', t.lastHeartbeat(stamp(r.clock?.lastHeartbeatAt))),
    h('span', t.latestProgress(stamp(r.clock?.lastProgressAt))),
  ]
}
export function runView({ run: r, policy, latestEvidenceId, lastSequence, events }: Schema['RunDetail']) {
  const { reservation: a, context: { ticket, current }, usage: u, stop, clock: c } = r
  return [
    h('div', { class: 'row' }, summary(r)),
    a.contextVersionId && facts([[t.inputVersion, a.contextVersionId], [t.rules, list(a.ruleVersionIds ?? []) || t.none]]),
    (pending(r) || stop && incomplete(stop)) && h('strong', { role: 'alert' }, t.locked),
    facts([[t.run, a.runId], [t.attempt, a.attemptId], [t.reservation, a.reservationId], [t.binding, a.key.bindingVersion],
      [t.versions, list(a.skillVersionIds) || t.none], [t.ticket, ticket.ticketId], [t.item, current.workItemId],
      [t.visit, current.visit.nodeId + ' · ' + current.visit.visitId], [t.latestEvidence, latestEvidenceId || t.noRecord]]),
    stop && facts([[t.stopReceipt, stop.stopReceiptId || t.pending], [t.releaseReceipt, stop.releaseReceiptId || t.pending],
      [t.reconciliation, stop.reconciliationId || t.pending]]),
    h('h3', t.deadlines),
    c ? facts([[t.start, stamp(c.startedAt)], [t.verify, stamp(c.probeAt)], [t.expiry, stamp(c.leaseExpiresAt)],
      [t.warnAt, stamp(c.warnAt)], [t.stall, stamp(c.stallAt)], [t.deadline, stamp(c.deadlineAt)]]) : h('p', t.notStarted),
    h('details', [h('summary', t.activePolicy), policyFacts(policy)]),
    h('h3', t.usage),
    facts([[t.elapsed, number(u.elapsedSeconds)], [t.wait, number(u.humanWaitSeconds)], [t.retries, number(u.retries)], [t.reassignments, number(u.reassignments)],
      [t.sameErrors, number(u.sameErrors)], [t.failures, number(u.unchangedFailures)], [t.trips, number(u.roundTrips)], [t.calls, number(u.toolCalls)],
      [t.depth, number(u.depth)], [t.controlCalls, number(u.controlModelCalls)],
      [t.tokens, amount(u.tokens)], [t.remaining, amount(u.remainingTokens)],
      [t.cost, amount(u.costMicros)], [t.remainingCost, amount(u.remainingCostMicros)]]),
    h('h3', t.timeline), h('small', t.sequence(number(lastSequence))),
    events.length ? h('ol', [...events].sort((a, b) => a.revision - b.revision).map(e =>
      h('li', { key: e.revision }, [h('small', 'v' + e.revision + ' · ' + stamp(e.recordedAt)), h('p', describe(e))]))) :
      h('p', t.empty),
  ]
}
