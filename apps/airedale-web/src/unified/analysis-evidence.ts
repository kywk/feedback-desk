import { h } from 'vue'
import type { Schema } from './api.ts'
import { badge, mark, origins } from './controls.ts'

const kinds = {
  defect: '疑似缺陷', operation: '操作問題', misunderstanding: '理解差異', feature: '需求變更',
  environment: '環境問題', data: '資料問題', test: '測試問題', insufficient: '資訊不足',
}
const factors = {
  cause_or_requirement: '原因或需求', implementation: '實作', impact: '影響',
  scope_and_checks: '範圍與檢查', verification: '驗證',
}

// Shared by the evidence, the summary bar and the tab, so they never disagree.
export function riskWarning(analysis?: Schema['AnalysisAnalysis']) {
  const risks = [analysis?.pm?.risk, analysis?.rd?.risk]
  if (risks.includes('R4')) return mark('alert', '僅限分析與建議', 'danger')
  if (risks.includes('R3')) return mark('alert', '需人工核准及獨立 AI 審查', 'danger')
}

export function evidence(ticket: Schema['TicketDetail'], analysis?: Schema['AnalysisAnalysis']) {
  const applied = analysis?.appliedClassification ?? ticket.appliedClassification
  const c = analysis?.suggestedClassification ?? ticket.classification
  const pm = analysis?.pm
  const rd = analysis?.rd
  const gaps = new Set([...analysis?.gaps ?? [], ...c?.gaps ?? [], ...pm?.missing ?? [], ...rd?.gaps ?? []])
  const warning = riskWarning(analysis)
  return [
    applied && h('div', [
      h('strong', '目前分級 · ' + applied.severity + ' · ' + applied.priority),
      h('p', (applied.origin === 'human' ? '人工指定' : origins[applied.origin]) + ' · ' + applied.reason),
    ]),
    c ? h('div', [
      h('strong', (analysis?.suggestedClassification ? '建議分級' : '分級') + ' · ' + c.severity + ' · ' + c.priority),
      h('p', origins[c.origin] + ' · ' + kinds[c.kind] + ' · 信心 ' + new Intl.NumberFormat('zh-TW',
        { style: 'percent', maximumFractionDigits: 2 }).format(c.confidence)),
      h('p', c.rationale), h('p', '影響 · ' + c.impact),
      c.possibleMisunderstanding && h('p', '可能有理解差異，請向報案人確認。'),
      c.needsAnalysis && h('p', '建議深入分析。'),
    ]) : h('p', '尚無 AI 初判，信心未知。'),
    h('div', { class: 'row' }, [
      h('strong', '初判風險 ' + (pm?.risk ?? '資料未提供')),
      h('strong', '工程風險 ' + (rd?.risk ?? '資料未提供')),
    ]),
    h('details', { open: !!warning }, [
      h('summary', '證據與缺口'),
      h('div', { class: 'stack' }, [
        warning && badge(warning),
        pm && h('p', origins.ai_generated + ' · ' + pm.summary),
        pm?.evidenceRefs?.length ? pm.evidenceRefs.map(ref => h('p', '初判引用 · ' + ref)) : h('p', '尚無初判引用。'),
        rd && h('p', origins.ai_generated + ' · 技術評分 ' + rd.total + '/10 · ' + rd.summary),
        rd && (Object.keys(factors) as Array<keyof typeof factors>).map(key => {
          const factor = rd.assessment[key]
          return h('div', { key }, [
            h('strong', factors[key] + ' ' + factor.score + '/2'), h('p', factor.reason),
            ...factor.evidence_refs.map(ref => h('p', '引用 · ' + ref)),
          ])
        }),
        gaps.size ? Array.from(gaps, gap => h('p', '缺證 · ' + gap)) : h('p', '尚未列出缺證。'),
        pm?.questions?.map(question => h('p', '待釐清 · ' + question)),
      ]),
    ]),
  ]
}
