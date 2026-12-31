import { messages } from '../locale.ts'

const zh = {
  confidence: (value: string) => '信心 ' + value,
  score: '技術評分',
  applied: '目前分級',
  triageRisk: '初判風險',
  engineeringRisk: '工程風險',
  analysisOnly: '僅限分析與建議',
  needsApproval: '需人工核准及獨立 AI 審查',
  manual: '人工指定',
  suggested: '建議分級',
  classification: '分級',
  impact: (value?: string | number) => '影響 · ' + value,
  misunderstanding: '可能有理解差異，請向報案人確認。',
  needsAnalysis: '建議深入分析。',
  noTriage: '尚無 AI 初判，信心未知。',
  missing: '資料未提供',
  evidence: '證據與缺口',
  triageReference: (value?: string | number) => '初判引用 · ' + value,
  noReference: '尚無初判引用。',
  reference: (value?: string | number) => '引用 · ' + value,
  gap: (value?: string | number) => '缺證 · ' + value,
  noGap: '尚未列出缺證。',
  question: (value?: string | number) => '待釐清 · ' + value,
}

const en: typeof zh = {
  confidence: (value: string) => 'Confidence ' + value,
  score: 'Technical score',
  applied: 'Current classification',
  triageRisk: 'Triage risk',
  engineeringRisk: 'Engineering risk',
  analysisOnly: 'Analysis and suggestions only',
  needsApproval: 'Needs approval by a person and independent AI review',
  manual: 'Set by a person',
  suggested: 'Suggested classification',
  classification: 'Classification',
  impact: (value?: string | number) => 'Impact · ' + value,
  misunderstanding: 'There may be a misunderstanding. Confirm with the reporter.',
  needsAnalysis: 'Deeper analysis is suggested.',
  noTriage: 'No AI triage yet. Confidence is unknown.',
  missing: 'Not provided',
  evidence: 'Evidence and gaps',
  triageReference: (value?: string | number) => 'Triage reference · ' + value,
  noReference: 'No triage references yet.',
  reference: (value?: string | number) => 'Reference · ' + value,
  gap: (value?: string | number) => 'Missing evidence · ' + value,
  noGap: 'No missing evidence listed yet.',
  question: (value?: string | number) => 'To clarify · ' + value,
}

export const copy = messages(zh, en)

export const kinds = messages({
  defect: '疑似缺陷', operation: '操作問題', misunderstanding: '理解差異', feature: '需求變更',
  environment: '環境問題', data: '資料問題', test: '測試問題', insufficient: '資訊不足',
}, {
  defect: 'Suspected defect', operation: 'How-to question', misunderstanding: 'Misunderstanding', feature: 'Requirement change',
  environment: 'Environment issue', data: 'Data issue', test: 'Test issue', insufficient: 'Not enough information',
})

export const factors = messages({
  cause_or_requirement: '原因或需求', implementation: '實作', impact: '影響',
  scope_and_checks: '範圍與檢查', verification: '驗證',
}, {
  cause_or_requirement: 'Cause or requirement', implementation: 'Implementation', impact: 'Impact',
  scope_and_checks: 'Scope and checks', verification: 'Verification',
})
