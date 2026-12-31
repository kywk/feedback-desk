import { h } from 'vue'
import type { Schema } from './api.ts'
import { badge, mark, origins } from './controls.ts'

const stages = { analysis: '技術分析', plan: '方案獨立審查', repair: '隔離實作與測試', diff: '實作差異審查', qa: '品質驗證' }
const verdicts = { pass: '同意', changes_requested: '要求修改', blocked: '阻擋' }
const outcomes = { passed: '通過', failed: '失敗', inconclusive: '無法判定', plan: '僅有測試計畫' }
const deliveryStates = { pushing: '推送待對帳', pushed: '已推送', creating: 'MR 待對帳', open: '已建立 MR', stopped: '已停止交付' }

type Delivery = Schema['ResolutionResolution']['deliveries'][number]

export function repairEvidence(analysis: Schema['AnalysisAnalysis'], deliveries: Delivery[]) {
  const plan = analysis.plan
  const steps = analysis.engineeringSteps ?? []
  const proofs = steps.find(s => s.stage === 'repair')?.proofs
  return [
    plan && h('div', { class: 'stack' }, [
      h('strong', origins.ai_generated + ' · 修復方案'),
      h('p', '方案版本 · ' + plan.planRevision),
      plan.preauthorization && h('p', '預先授權期限 · ' + plan.preauthorization.expiresAt),
      h('p', '範圍 · ' + plan.scope), h('p', '策略 · ' + plan.strategy),
      h('p', '驗證方式 · ' + plan.verification), h('p', '驗收條件 · ' + plan.acceptance),
      ...[...plan.targets].sort((a, b) => a.deployOrder - b.deployOrder).map(t => {
        const proof = proofs?.find(v => v.repositoryId === t.repositoryId)
        const d = deliveries.find(v => v.repositoryId === t.repositoryId)
        return h('details', { key: t.repositoryId, open: d?.state === 'stopped' }, [
          h('summary', '部署順序 ' + t.deployOrder + ' · ' + t.repositoryId.slice(0, 8) + ' · ' + (d ? deliveryStates[d.state] : '尚無交付紀錄')),
          h('p', '程式庫 · ' + t.repositoryId), h('p', '基準 · ' + t.baseCommit),
          h('p', '允許路徑 · ' + t.allowedPaths.join('、') + '（規則第 ' + t.ruleVersion + ' 版）'),
          proof && h('div', [
            h('p', '隔離執行 · ' + proof.status + (proof.reclaimed ? ' · 已回收' : ' · 待確認回收')),
            h('p', '變更 · ' + (proof.changedPaths?.join('、') || '未提供')),
            h('p', '通過檢查 · ' + (proof.passedChecks?.join('、') || '未提供')),
            proof.diffId && h('p', '差異 · ' + proof.diffId),
            proof.reportId && h('p', '測試報告 · ' + proof.reportId),
          ]),
          d && h('div', [
            h('p', '分支 · ' + d.branch), h('p', '交付版本 · ' + d.headCommit),
            h('p', '合併請求（MR） · ' + (d.mrRef || '尚無收據')),
          ]),
        ])
      }),
    ]),
    !plan && deliveries.map(d => h('details', { key: d.planId + d.repositoryId }, [
      h('summary', '歷史交付 ' + d.deployOrder + ' · ' + deliveryStates[d.state]),
      h('p', '方案 · ' + d.planId), h('p', '程式庫 · ' + d.repositoryId),
      h('p', '基準 · ' + d.baseCommit), h('p', '交付版本 · ' + d.headCommit),
      h('p', '合併請求（MR） · ' + (d.mrRef || '尚無收據')),
    ])),
    ...steps.map(s => h('details', { key: s.stage, open: s.state === 'failed' }, [
      h('summary', [stages[s.stage] + ' ', badge(s.state === 'passed' ? mark('check', '通過', 'success') : mark('alert', '未通過', 'danger'))]),
      h('p', origins.ai_generated + ' · ' + (s.summary || '未提供摘要')),
      s.rootCause && h('p', '根因 · ' + s.rootCause),
      s.verdict && h('p', '審查 · ' + verdicts[s.verdict]),
      s.outcome && h('p', '測試 · ' + outcomes[s.outcome]),
      s.findings?.map(v => h('p', '發現 · ' + v)), s.coverage?.map(v => h('p', '涵蓋 · ' + v)),
      s.gaps?.map(v => h('p', '缺口 · ' + v)), s.runRefs?.map(v => h('p', '執行紀錄 · ' + v)),
      s.diffRefs?.map(v => h('p', '差異引用 · ' + v)), s.evidenceRefs?.map(v => h('p', '證據 · ' + v)),
    ])),
  ]
}
