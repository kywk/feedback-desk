import { h } from 'vue'
import type { Schema } from './api.ts'
import { badge, mark, origins } from './controls.ts'
import { copy, factors, kinds } from '../locales/analysis-evidence.ts'
import { numbers } from '../locale.ts'

const percent = numbers({ style: 'percent', maximumFractionDigits: 2 })


// Shared by the evidence, the summary bar and the tab, so they never disagree.
export function riskWarning(analysis?: Schema['AnalysisAnalysis']) {
  const risks = [analysis?.pm?.risk, analysis?.rd?.risk]
  if (risks.includes('R4')) return mark('alert', copy.analysisOnly, 'danger')
  if (risks.includes('R3')) return mark('alert', copy.needsApproval, 'danger')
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
      h('strong', copy.applied + ' · ' + applied.severity + ' · ' + applied.priority),
      h('p', (applied.origin === 'human' ? copy.manual : origins[applied.origin]) + ' · ' + applied.reason),
    ]),
    c ? h('div', [
      h('strong', (analysis?.suggestedClassification ? copy.suggested : copy.classification) + ' · ' + c.severity + ' · ' + c.priority),
      h('p', origins[c.origin] + ' · ' + kinds[c.kind] + ' · ' + copy.confidence(percent(c.confidence))),
      h('p', c.rationale), h('p', copy.impact(c.impact)),
      c.possibleMisunderstanding && h('p', copy.misunderstanding),
      c.needsAnalysis && h('p', copy.needsAnalysis),
    ]) : h('p', copy.noTriage),
    h('div', { class: 'row' }, [
      h('strong', copy.triageRisk + ' ' + (pm?.risk ?? copy.missing)),
      h('strong', copy.engineeringRisk + ' ' + (rd?.risk ?? copy.missing)),
    ]),
    h('details', { open: !!warning }, [
      h('summary', copy.evidence),
      h('div', { class: 'stack' }, [
        warning && badge(warning),
        pm && h('p', origins.ai_generated + ' · ' + pm.summary),
        pm?.evidenceRefs?.length ? pm.evidenceRefs.map(ref => h('p', copy.triageReference(ref))) : h('p', copy.noReference),
        rd && h('p', origins.ai_generated + ' · ' + copy.score + ' ' + rd.total + '/10 · ' + rd.summary),
        rd && (Object.keys(factors) as Array<keyof typeof factors>).map(key => {
          const factor = rd.assessment[key]
          return h('div', { key }, [
            h('strong', factors[key] + ' ' + factor.score + '/2'), h('p', factor.reason),
            ...factor.evidence_refs.map(ref => h('p', copy.reference(ref))),
          ])
        }),
        gaps.size ? Array.from(gaps, gap => h('p', copy.gap(gap))) : h('p', copy.noGap),
        pm?.questions?.map(question => h('p', copy.question(question))),
      ]),
    ]),
  ]
}
