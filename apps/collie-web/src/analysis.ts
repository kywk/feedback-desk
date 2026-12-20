import { h } from 'vue'
import type { Analysis } from './agent-api.ts'

export const modes: Record<string, string> = {
  observe: '觀察', collaborative: '協作', controlled_repair: '受控修復', autonomous_repair: '自主修復',
}
const factors = {
  cause_or_requirement: '原因或需求', implementation: '實作', impact: '影響',
  scope_and_checks: '範圍與檢查', verification: '驗證',
}
const line = (label: string, items: string[]) => items.length ? h('p', label + ' · ' + items.join('、')) : null

export function analysisView(a: Analysis) {
  const { pm, rd, plan } = a
  return h('section', [
    h('h2', '內部分析 · ' + modes[a.mode]),
    h('small', [a.inputRevision, a.sourceRevision, '政策 ' + (a.policyRevision ?? '未設定'), '已送達追問 ' + a.deliveredRounds + ' 輪'].join(' · ')),
    line('能力', a.capabilities), line('缺項', a.gaps),
    pm ? h('article', [
      h('h3', 'PM · ' + pm.classification + ' → ' + pm.nextAction), h('p', pm.summary),
      line('追問', pm.questions), line('證據', pm.evidenceRefs),
      pm.delivery && h('small', [pm.delivery.state, pm.delivery.operationId, pm.delivery.receiptRef].filter(Boolean).join(' · ')),
    ]) : h('p', '尚無分析結果。'),
    rd && h('article', [
      h('h3', 'RD · ' + rd.total + '/10 · ' + rd.risk + ' · ' + rd.decision),
      rd.independentReview && h('strong', '需獨立審查'), h('p', rd.summary),
      ...Object.entries(factors).map(([key, label]) => {
        const factor = rd.assessment[key]
        return h('p', [label, factor.score + '/2', factor.reason, '證據 ' + (factor.evidence_refs.join('、') || '不足')].join(' · '))
      }),
      line('程式庫', rd.repositories), line('缺項', rd.gaps), line('建議變更', rd.proposedChanges),
      line('驗證', rd.verificationPlan), line('驗收', rd.acceptanceCriteria),
    ]),
    plan && [
      h('h3', '方案 v' + plan.planRevision), h('small', plan.planId + ' · ' + plan.digest),
      h('p', '範圍 · ' + plan.scope), h('p', '策略 · ' + plan.strategy),
      h('p', '驗證 · ' + plan.verification), h('p', '驗收 · ' + plan.acceptance),
      ...plan.targets.map(t => h('article', [
        h('strong', '順序 ' + t.deployOrder + ' · ' + t.repositoryId),
        h('p', '基底 ' + t.baseCommit + ' · 規則 v' + t.ruleVersion), line('允許路徑', t.allowedPaths),
      ])),
    ],
    ...a.history.map(x => h('article', [
      h('strong', [x.review.action === 'approve' ? '核准' : '退回', x.effective ? '有效' : '已失效',
        x.inputRevision, '方案 v' + x.review.planRevision, '政策 v' + x.review.policyRevision].join(' · ')),
      h('small', x.decidedAt + ' · ' + x.reviewerId), x.review.reason,
    ])),
  ])
}
