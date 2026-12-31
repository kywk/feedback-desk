import { messages } from '../locale.ts'

const zh = {
  suggested: '建議分級',
  changed: '版本已變更或執行證據不足，請重新讀取工單並核對狀態。',
  uncertain: '無法確認分析狀態，請重新讀取工單後再操作。',
  stopRequested: '已要求停止 AI，請核對停止與回收收據。',
  classified: '已儲存人工分級。',
  accepted: '已受理操作，請確認最新任務狀態。',
  override: '人工覆寫分級',
  overrideHint: '儲存後會停止目前任務，保留原始報案與 AI 建議。',
  severity: '嚴重程度',
  choose: '請選擇',
  reason: '覆寫理由（必填）',
  save: '儲存人工分級',
  discard: '放棄修改',
  triage: 'AI 初判建議',
  loadingTriage: '讀取初判中…',
  impact: (value?: string | number) => '影響 · ' + value,
  summary: (value?: string | number) => 'AI 摘要 · ' + value,
  risk: (value?: string | number) => '初判風險 · ' + value,
  reference: (value?: string | number) => '初判引用 · ' + value,
  gap: (value?: string | number) => '缺證 · ' + value,
  noTriage: '尚無當期初判，請至來源系統人工處理。',
  title: 'AI 分析',
  loading: '讀取分析中…',
  sending: '正在核對與送出…',
}

const en: typeof zh = {
  suggested: 'Suggested classification',
  changed: 'The version changed or run evidence is insufficient. Reload the ticket and check its status.',
  uncertain: 'The analysis status could not be confirmed. Reload the ticket before you continue.',
  stopRequested: 'AI was asked to stop. Check the stop and release receipts.',
  classified: 'Manual classification saved.',
  accepted: 'Accepted. Check the latest task status.',
  override: 'Override classification',
  overrideHint: 'Saving stops the current task. The original report and the AI suggestion are kept.',
  severity: 'Severity',
  choose: 'Choose',
  reason: 'Reason for override (required)',
  save: 'Save classification',
  discard: 'Discard changes',
  triage: 'AI triage suggestion',
  loadingTriage: 'Loading triage…',
  impact: (value?: string | number) => 'Impact · ' + value,
  summary: (value?: string | number) => 'AI summary · ' + value,
  risk: (value?: string | number) => 'Triage risk · ' + value,
  reference: (value?: string | number) => 'Triage reference · ' + value,
  gap: (value?: string | number) => 'Missing evidence · ' + value,
  noTriage: 'No triage for this round yet. Handle it in the source system.',
  title: 'AI analysis',
  loading: 'Loading analysis…',
  sending: 'Checking and sending…',
}

export const copy = messages(zh, en)

export const labels = messages({ analyze: '啟動分析', retry: '重試分析', reconcile: '核對執行收據', cancel: '要求停止 AI' }, { analyze: 'Start analysis', retry: 'Retry analysis', reconcile: 'Check run receipt', cancel: 'Ask AI to stop' })
