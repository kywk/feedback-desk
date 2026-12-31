import { randomUUIDv7 as uuid } from 'node:crypto'
import { example } from './decision-fixture.mjs'

export function sample(workspaceId, userId) {
  const x = example(workspaceId, userId)
  const { ticket, current } = x.binding
  const { runId } = x.summary
  const reservation = { runId, attemptId: uuid(), instanceId: uuid(), reservationId: uuid(),
    key: { connectionId: uuid(), bindingVersion: 1 }, skillVersionIds: [] }
  const usage = { elapsedSeconds: 720, humanWaitSeconds: 50, retries: 1, reassignments: 0, sameErrors: 0,
    unchangedFailures: 0, roundTrips: 0, toolCalls: 2, depth: 0, tokens: 10, remainingTokens: 390, controlModelCalls: 0 }
  const at = seconds => new Date(Date.parse(current.visit.enteredAt) + seconds * 1000).toISOString()
  const clock = { startedAt: at(0), lastHeartbeatAt: at(720), lastProgressAt: at(620), probeAt: at(810),
    leaseExpiresAt: at(840), warnAt: at(1220), stallAt: at(1820), deadlineAt: at(3600) }
  const run = { synthetic: true, context: { ticket, current }, reservation, usage, clock, revision: 4,
    state: 'running', health: 'busy', decision: x.summary.ref, allowedActions: ['pause', 'stop'] }
  const policy = { heartbeatSeconds: 30, missedHeartbeats: 3, leaseSeconds: 120, warnSeconds: 600, stallSeconds: 1200,
    timeoutSeconds: 3600, maxRetries: 2, sameErrorLimit: 3, unchangedFailureLimit: 2, roundTripLimit: 4,
    toolLimit: 50, maxDepth: 2, tokenLimit: 400, costLimitMicros: 70 }
  const latestEvidenceId = uuid()
  const events = [
    { revision: 2, recordedAt: at(620), kind: 'report', sequence: 1, effectiveProgress: true,
      signal: { kind: 'progress', source: 'test', evidenceId: latestEvidenceId } },
    { revision: 3, recordedAt: at(720), kind: 'report', sequence: 2, effectiveProgress: false, signal: { kind: 'heartbeat' } },
    { revision: 4, recordedAt: at(721), kind: 'restart_reconcile', evidenceId: uuid() },
  ]
  const data = { run, policy, lastSequence: 2, latestEvidenceId, events }
  const list = { instances: [{ instanceId: reservation.instanceId, health: 'busy', capacity: 1, reserved: 1 }], queued: [], runs: [run] }
  return { ...x, run, data, list, runId, reservation }
}
