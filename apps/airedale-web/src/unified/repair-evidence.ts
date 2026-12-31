import { h } from 'vue'
import type { Schema } from './api.ts'
import { badge, mark, origins } from './controls.ts'
import { copy, deliveryStates, outcomes, stages, verdicts } from '../locales/repair-evidence.ts'
import { list } from '../locale.ts'


type Delivery = Schema['ResolutionResolution']['deliveries'][number]

export function repairEvidence(analysis: Schema['AnalysisAnalysis'], deliveries: Delivery[]) {
  const plan = analysis.plan
  const steps = analysis.engineeringSteps ?? []
  const proofs = steps.find(s => s.stage === 'repair')?.proofs
  return [
    plan && h('div', { class: 'stack' }, [
      h('strong', origins.ai_generated + copy.plan),
      h('p', copy.planVersion(plan.planRevision)),
      plan.preauthorization && h('p', copy.authorizedUntil(plan.preauthorization.expiresAt)),
      h('p', copy.scope(plan.scope)), h('p', copy.strategy(plan.strategy)),
      h('p', copy.verification(plan.verification)), h('p', copy.acceptance(plan.acceptance)),
      ...[...plan.targets].sort((a, b) => a.deployOrder - b.deployOrder).map(t => {
        const proof = proofs?.find(v => v.repositoryId === t.repositoryId)
        const d = deliveries.find(v => v.repositoryId === t.repositoryId)
        return h('details', { key: t.repositoryId, open: d?.state === 'stopped' }, [
          h('summary', copy.order(t.deployOrder) + ' · ' + t.repositoryId.slice(0, 8) + ' · ' + (d ? deliveryStates[d.state] : copy.noDelivery)),
          h('p', copy.repository(t.repositoryId)), h('p', copy.base(t.baseCommit)),
          h('p', copy.paths(list(t.allowedPaths), t.ruleVersion)),
          proof && h('div', [
            h('p', copy.isolated(proof.status) + (proof.reclaimed ? copy.reclaimed : copy.reclaiming)),
            h('p', copy.changes((list(proof.changedPaths ?? []) || copy.notProvided))),
            h('p', copy.checks((list(proof.passedChecks ?? []) || copy.notProvided))),
            proof.diffId && h('p', copy.diff(proof.diffId)),
            proof.reportId && h('p', copy.report(proof.reportId)),
          ]),
          d && h('div', [
            h('p', copy.branch(d.branch)), h('p', copy.delivered(d.headCommit)),
            h('p', copy.mergeRequest((d.mrRef || copy.noReceipt))),
          ]),
        ])
      }),
    ]),
    !plan && deliveries.map(d => h('details', { key: d.planId + d.repositoryId }, [
      h('summary', copy.past(d.deployOrder) + ' · ' + deliveryStates[d.state]),
      h('p', copy.planId(d.planId)), h('p', copy.repository(d.repositoryId)),
      h('p', copy.base(d.baseCommit)), h('p', copy.delivered(d.headCommit)),
      h('p', copy.mergeRequest((d.mrRef || copy.noReceipt))),
    ])),
    ...steps.map(s => h('details', { key: s.stage, open: s.state === 'failed' }, [
      h('summary', [stages[s.stage] + ' ', badge(s.state === 'passed' ? mark('check', copy.passed, 'success') : mark('alert', copy.notPassed, 'danger'))]),
      h('p', origins.ai_generated + ' · ' + (s.summary || copy.noSummary)),
      s.rootCause && h('p', copy.rootCause(s.rootCause)),
      s.verdict && h('p', copy.review(verdicts[s.verdict])),
      s.outcome && h('p', copy.test(outcomes[s.outcome])),
      s.findings?.map(v => h('p', copy.finding(v))), s.coverage?.map(v => h('p', copy.coverage(v))),
      s.gaps?.map(v => h('p', copy.gap(v))), s.runRefs?.map(v => h('p', copy.run(v))),
      s.diffRefs?.map(v => h('p', copy.diffRef(v))), s.evidenceRefs?.map(v => h('p', copy.evidence(v))),
    ])),
  ]
}
