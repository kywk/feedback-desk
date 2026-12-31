import { messages } from '../locale.ts'

const zh = {
  seconds: (value: string) => value + ' 秒',
  withUnit: (label: string, unit: string) => label + '（' + unit + '）',
  distribution: (title: string) => title + '分布',
  tokens: 'Token',
  period: (zone: string) => '統計期間（' + zone + '）',
  noData: '無資料',
  metric: '指標',
  value: '數值',
  fraction: '分子／分母',
  coverage: '覆蓋率',
  type: '類型',
  severity: '嚴重程度',
  product: '產品',
  distributionHint: '期內處理或期末仍在處理的工單，每案計一次。',
  unclassified: '未分類',
  denied: '沒有此工作區的報表閱讀權限。',
  invalid: '請輸入有效的工作區時間，起點須早於終點。',
  noAccess: '目前無法存取此工作區報表。',
  failed: '無法讀取報表，請檢查期間後重新查詢。',
  from: '起點（含）',
  until: '終點（不含）',
  load: '查詢報表',
  loading: '正在讀取報表…',
  hint: '僅統計目前可讀的工單。無資料表示缺少依據或分母為零，— 表示未提供。',
  empty: '此期間無資料。',
  defaultHint: '預設為最近 30 天。變更期間後請按「查詢報表」。',
  shared: '各表共用期間（含起點，不含終點） ',
  to: ' 至 ',
}

const en: typeof zh = {
  seconds: (value: string) => value + ' s',
  withUnit: (label: string, unit: string) => label + ' (' + unit + ')',
  distribution: (title: string) => title + ' distribution',
  tokens: 'tokens',
  period: (zone: string) => 'Period (' + zone + ')',
  noData: 'No data',
  metric: 'Metric',
  value: 'Value',
  fraction: 'Numerator / denominator',
  coverage: 'Coverage',
  type: 'Type',
  severity: 'Severity',
  product: 'Product',
  distributionHint: 'Tickets handled in the period or still open at its end. Each case counts once.',
  unclassified: 'Unclassified',
  denied: 'You do not have permission to read reports for this workspace.',
  invalid: 'Enter valid workspace times. The start must be before the end.',
  noAccess: 'Reports for this workspace are not accessible right now.',
  failed: 'The report could not be loaded. Check the period, then search again.',
  from: 'Start (inclusive)',
  until: 'End (exclusive)',
  load: 'Show report',
  loading: 'Loading report…',
  hint: 'Covers only tickets you can read now. No data means that there is no basis or the denominator is zero, and — means not provided.',
  empty: 'No data for this period.',
  defaultHint: 'The default is the last 30 days. After changing the period, select “Show report”.',
  shared: 'All tables cover this period (start included, end excluded) ',
  to: ' to ',
}

export const copy = messages(zh, en)

export const operationsGroup = messages({
  title: '工單營運',
  note: '新增只計首次受理。結案與重開按事件計，處理時間取已結束輪次。逾期結案不算確認解決。',
  labels: { new: '新增', active: '期末處理中', closed: '結案', reopened: '重開', confirmed: '報案人確認解決',
    expired: '逾期結案', handling_seconds: '平均處理時間' },
}, {
  title: 'Ticket operations',
  note: 'New tickets count only when first received. Closing and reopening count as events, and handling time covers finished rounds. Closed as overdue does not count as confirmed resolution.',
  labels: { new: 'New', active: 'In progress at period end', closed: 'Closed', reopened: 'Reopened', confirmed: 'Resolution confirmed by reporter',
    expired: 'Closed as overdue', handling_seconds: 'Average handling time' },
})

export const quality = messages({
  title: 'AI 成效與品質',
  note: '追蹤本期受理輪次至期末。修正與推翻以有初判的輪次為準，推翻須有明確否決。確認解決率只計明確答覆。人工接手不代表 AI 失敗。',
  labels: { triage_rate: 'AI 初判率', auto_answer_rate: 'AI 自動發布解答率', resolution_rate: '報案人確認解決率',
    takeover_rate: '人工接手率', correction_rate: '人工修正率', overturn_rate: '判斷遭推翻比例', retriage_rate: '重判率' },
}, {
  title: 'AI results and quality',
  note: 'Follows rounds received in this period to its end. Corrections and overturns are based on rounds with a triage, and an overturn needs an explicit rejection. The confirmation rate covers explicit answers only. A takeover does not mean that AI failed.',
  labels: { triage_rate: 'AI triage rate', auto_answer_rate: 'Answers published by AI', resolution_rate: 'Resolution confirmed by reporter',
    takeover_rate: 'Takeover rate', correction_rate: 'Correction rate', overturn_rate: 'Overturned decisions', retriage_rate: 'Repeated triage rate' },
})

export const usage = messages({
  title: 'AI 執行與成本',
  note: '時間按嘗試計，失敗率以終止嘗試為分母。費用按收據分幣別，每案成本只計有該幣別費用的案件。成本覆蓋率為有費用紀錄的計費嘗試占比，缺額不補零。',
  labels: { queue_seconds: '平均排隊時間', execution_seconds: '平均執行時間', failure_rate: '失敗率',
    canceled: '取消次數', retries: '重試次數', tokens: 'Token 用量', cost_coverage: '成本覆蓋率',
    cost: '已知模型費用', cost_per_case: '每案已知成本' },
}, {
  title: 'AI runs and cost',
  note: 'Time counts per attempt, and the failure rate is based on ended attempts. Cost is split by receipt currency, and cost per case covers only cases with cost in that currency. Cost coverage is the share of billable attempts with a cost record. Missing values are not filled with zero.',
  labels: { queue_seconds: 'Average queue time', execution_seconds: 'Average run time', failure_rate: 'Failure rate',
    canceled: 'Cancellations', retries: 'Retries', tokens: 'Token usage', cost_coverage: 'Cost coverage',
    cost: 'Known model cost', cost_per_case: 'Known cost per case' },
})

export const repair = messages({
  title: '修復成效',
  note: '依序以完成修復輪次、已決審查及有明確回應的驗收為分母。',
  labels: { repair_success_rate: '修復成功率', review_return_rate: '審查退回率', acceptance_rate: '驗收通過率' },
}, {
  title: 'Repair results',
  note: 'Based in turn on finished repair rounds, decided reviews and confirmations with an explicit answer.',
  labels: { repair_success_rate: 'Repair success rate', review_return_rate: 'Review return rate', acceptance_rate: 'Confirmation rate' },
})
