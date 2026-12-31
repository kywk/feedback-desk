import { messages } from '../locale.ts'

const zh = {
  gap: '　',
  recorded: (label: string) => '已記錄「' + label + '」。此決策不會啟動修復。',
  versions: (plan: string, input: string, policy: string) => '方案 ' + plan + ' · 輸入 ' + input + ' · 政策 ' + policy,
  basis: (id: string, revision: string) => '儲存庫 ' + id + ' · 基準 ' + revision,
  changed: '方案或權限已變更，請重新檢視。',
  uncertain: '無法確認審查結果，請核對最新狀態。',
  title: '待審查方案',
  collapse: '收合並清除審查理由',
  expand: '展開風險依據與決策影響',
  basisTitle: '審查依據',
  impact: '決策影響　',
  internalOnly: '僅記錄內部決策，不會啟動修復。',
  reason: '審查理由（必填）',
  checking: '正在核對權限與方案版本…',
}

const en: typeof zh = {
  gap: ' ',
  recorded: (label: string) => 'Recorded “' + label + '”. This decision does not start a fix.',
  versions: (plan: string, input: string, policy: string) => 'Plan ' + plan + ' · Input ' + input + ' · Policy ' + policy,
  basis: (id: string, revision: string) => 'Repository ' + id + ' · Base ' + revision,
  changed: 'The plan or your access changed. Review it again.',
  uncertain: 'The review result could not be confirmed. Check the latest status.',
  title: 'Plans awaiting review',
  collapse: 'Collapse and clear review reason',
  expand: 'Show risk basis and decision impact',
  basisTitle: 'Review basis',
  impact: 'Decision impact ',
  internalOnly: 'This records an internal decision only. It does not start a fix.',
  reason: 'Review reason (required)',
  checking: 'Checking permissions and plan version…',
}

export const copy = messages(zh, en)

export const labels = messages({ request_changes: '要求修改', reject: '拒絕', approve: '核准' }, { request_changes: 'Request changes', reject: 'Reject', approve: 'Approve' })

export const riskText = messages({
  R0: '僅限唯讀', R1: '低風險', R2: '需獨立審查', R3: '高風險，需人工核准及獨立審查',
  R4: '僅限分析及建議，禁止核准',
}, {
  R0: 'Read-only', R1: 'Low risk', R2: 'Needs independent review', R3: 'High risk, needs approval by a person and independent review',
  R4: 'Analysis and suggestions only, approval not allowed',
})
