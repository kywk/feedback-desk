import { h, type VNodeChild } from 'vue'
import { list } from '../locale.ts'
import { text as t } from '../locales/delivery.ts'
import { common } from '../locales/common.ts'
import type { Schema } from './api.ts'
import { badge, button, mark, time } from './controls.ts'
import { facts } from './layout.ts'
import { itemId, keyOf, type Row, type View, type Step } from './delivery-data.ts'
import type { Origin } from './run-data.ts'

export function status(k: Row['state'] | Schema['DeliveryCheck'] | View['development'] | View['delivery'] |
  View['acceptance'] | View['source']) {
  if (['passed', 'verified', 'accepted', 'complete', 'closed'].includes(k)) return badge(mark('check', t[k], 'success'))
  if (['failed', 'rejected', 'blocked'].includes(k)) return badge(mark('alert', t[k], 'danger'))
  if (['sent_unknown', 'unknown'].includes(k)) return badge(mark('question', t[k], 'warning'))
  return badge(mark('clock', t[k]))
}

export const stepName = (s: Step) => [t[s.action], ...('operationId' in s ? [s.operationId] :
  'environmentId' in s ? [t[s.tier], s.environmentId] : [])].join(' · ')
const request = (g?: Row['git']) => g?.requestId ? [g.requestKind?.toUpperCase(), g.requestId].join(' · ') : t.noEvidence
const actor = (a: Schema['DeliveryActor']) => a.kind === 'human' ? a.principalId : t.run + ' · ' + a.reservation.runId
const record = (rows: [string, VNodeChild][]) => facts(rows.filter(([, v]) => !!v))

export function overview(view: View, cards: Schema['WorkItem'][], select: (r: Row) => void, selected: Row) {
  const columns = [t.workItemId, t.repositoryId, t.request, t.ci, t.environments, t.actor]
  return h('div', { class: 'delivery-overview' }, [
    h('table', { 'aria-label': t.title }, [
      h('thead', [h('tr', columns.map(name => h('th', { scope: 'col' }, name)))]),
      h('tbody', view.rows.map(r => {
        const card = cards.find(c => c.current.workItemId === itemId(r))!
        const latest = r.history.at(-1)
        const cells = [
          h('button', { type: 'button', 'aria-pressed': r === selected, onClick: () => select(r) }, card.displayKey + ' · ' + card.title),
          [r.target.repositoryId, h('p', [status(r.state)])], request(r.git),
          r.ci ? [status(r.ci.build), ' / ', status(r.ci.tests)] : t.noEvidence,
          r.environments.map(e => h('p', [t[e.tier] + ' · ', status(e.verification)])),
          latest ? actor(latest.actor) : t.noEvidence,
        ]
        return h('tr', { key: keyOf(r) }, cells.map((cell, i) =>
          h('td', [h('strong', { class: 'delivery-label' }, columns[i]), h('div', [cell])])))
      })),
    ]),
  ])
}

export function targetInfo(r: Row) {
  const a = r.target
  return record([[t.workItemId, itemId(r)], [t.repositoryId, a.repositoryId], [t.ruleVersion, a.ruleVersion],
    [t.baseCommit, a.baseCommit], [t.isolation, t[a.isolation]], [t.executor, t[a.executor]], [t.locationId, a.locationId],
    [t.scopeIds, list(a.scopeIds)], [t.overlap, t[a.overlap]], [t.environmentIds, list(a.environmentIds)],
    [t.dependsOn, list(a.dependsOn) || common.none], [t.operationId, r.unknownOperationId]])
}

export function gitInfo({ copy: c, git: g }: Pick<Row, 'copy' | 'git'>) {
  return [
    c && h('section', [h('h4', t.copy), record([[t.copyId, c.copyId], [t.branch, c.branch],
      [t.ownership, t[c.ownership]], [t.changes, t[c.changes]], [t.phase, t[c.phase]], [t.capacity, t[c.capacity]],
      [t.retainUntil, c.retainUntil && time(c.retainUntil)], [t.diagnosticId, c.diagnosticId]]),
      !c.cleanupAllowed && h('p', t.keep)]),
    g && record([[t.diffDigest, g.diffDigest], [t.actualScopeIds, list(g.actualScopeIds)], [t.conflict, t[g.conflict]],
      [t.commit, g.commit], [t.review, status(g.review)], [t.tests, status(g.tests)], [t.dependencyTests, status(g.dependencyTests)],
      [t.request, request(g)], [t.mergeCommit, g.mergeCommit], [t.mergedBy, g.mergedBy]]),
  ]
}
export function buildInfo(c: Row['ci']) {
  return c && record([[t.buildId, c.buildId], [t.commit, c.commit], [t.build, status(c.build)],
    [t.tests, status(c.tests)], [t.artifactDigest, c.artifactDigest]])
}
export function environmentInfo(e: Schema['DeploymentEvidence']) {
  return record([[t.tier, t[e.tier]], [t.environmentId, e.environmentId], [t.gate, t[e.gate]],
    [t.approvalReceiptId, e.approvalReceiptId], [t.actor, e.executedBy && actor(e.executedBy)], [t.buildId, e.buildId],
    [t.deploymentId, e.deploymentId], [t.deployment, status(e.deployment)], [t.deployedDigest, e.deployedDigest],
    [t.version, status(e.versionCheck)], [t.schemaFingerprint, e.schemaFingerprint || (e.fingerprintRequired && t.fingerprint)],
    [t.verification, status(e.verification)], [t.proofId, e.proofId]])
}

export function trail(v: View, r: Row, open: (origin: Origin) => void) {
  const requests = v.requests.filter(({ request: q }) => q.repositoryId === r.target.repositoryId &&
    q.expected.current.workItemId === itemId(r))
  return [
    h('h4', t.requests),
    ...requests.map(q => record([[common.state, stepName(q.request.step) + ' · ' + t[q.state] + ' · ' + time(q.requestedAt)],
      [t.actor, actor(q.actor)], [t.operationId, q.receipt.operationId], [t.receipt, q.receipt.receiptId]])),
    !requests.length && h('p', common.none),
    h('h4', t.history),
    ...r.history.map(his => {
      const a = his.actor
      return h('details', { key: his.adapterReceiptId }, [
        h('summary', [time(his.observedAt), t[his.result], actor(a)].join(' · ')),
        record([[t.operationId, his.operationId], [t.receipt, his.adapterReceiptId], [t.diagnosticId, his.diagnosticId]]),
        a.kind === 'agent' && [
          button(actor(a), () => open({ runId: a.reservation.runId, reservation: a.reservation, context: his.expected })),
          record([[t.context, a.reservation.contextVersionId], [t.rules, list(a.reservation.ruleVersionIds)],
            [t.skills, list(a.reservation.skillVersionIds)], [t.memory, list(a.memoryVersionIds)], [t.receipt, a.acceptanceReceiptId]]),
        ],
        ...gitInfo(his), buildInfo(his.ci), his.environment && environmentInfo(his.environment),
      ])
    }),
    !r.history.length && h('p', t.noEvidence),
  ]
}
export function decisions(v: View) {
  return [h('h4', t.decisions), !v.decisions.length && h('p', common.none),
    ...v.decisions.map(({ request: q, reviewerId, decidedAt, receipt }) => {
      const g = q.gate
      return record([[t.gate, t[g.kind] + ' · ' + t[q.decision] + ' · ' + time(decidedAt)],
        [t.workItemId, g.kind !== 'plan' && g.workItemId], [t.repositoryId, g.kind !== 'plan' && g.repositoryId],
        [t.environmentId, g.kind === 'environment' && g.environmentId], [t.actor, reviewerId],
        [t.evidenceDigest, q.evidenceDigest], [t.receipt, receipt.receiptId], [t.operationId, receipt.operationId]])
    })]
}
