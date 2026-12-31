import { count, messages } from '../locale.ts'

const zh = {
  role: (n: number) => '角色 ' + n,
  mode: (n: number) => '執行方式 ' + n,
  route: (role: string, mode: string) => role + '／' + mode,
  triggers: (names: string) => '分析觸發　' + names,
  repositories: (names: string) => '程式庫　' + names,
  limits: (confidence: number, risk: string) => '最低信心值 ' + confidence + '，風險上限 ' + risk,
  delivery: (repair: string, merge: string) => '修復　' + repair + '，合併請求　' + merge,
  notices: (names: string) => '通知　' + names,
  commands: (build: number, test: number) => '建置指令 ' + build + ' 項，測試指令 ' + test + ' 項',
  hint: '同名範本會建立新版本，僅在建立工作區時套用。不複製憑證、授權或成員，也不授予執行權。',
  name: '範本名稱',
  unused: '不使用',
  triggersLabel: '分析觸發方式（至少一項）',
  repositoriesLabel: '程式庫選擇（至少一項）',
  confidence: '最低信心值（0～1）',
  risk: '風險上限',
  build: '建置指令（可多選）',
  test: '測試指令（可多選）',
  repair: '修復方式',
  mergeRequest: '合併請求',
  noticesLabel: '通知時機',
  useList: '請使用清單中的選項。',
  repeated: '角色與執行方式的組合不可重複。',
  needChoice: '請至少各選一項角色、分析觸發方式與程式庫選擇方式。',
  confidenceRange: '信心值須介於 0 與 1。',
}

const en: typeof zh = {
  role: (n: number) => 'Role ' + n,
  mode: (n: number) => 'Run mode ' + n,
  route: (role: string, mode: string) => role + ' / ' + mode,
  triggers: (names: string) => 'Analysis triggers: ' + names,
  repositories: (names: string) => 'Repositories: ' + names,
  limits: (confidence: number, risk: string) => 'Minimum confidence: ' + confidence + ', maximum risk: ' + risk,
  delivery: (repair: string, merge: string) => 'Repair: ' + repair + ', merge request: ' + merge,
  notices: (names: string) => 'Notifications: ' + names,
  commands: (build: number, test: number) => count(build, 'build command') + ', ' + count(test, 'test command'),
  hint: 'A template with the same name creates a new version and applies only when a workspace is created. Credentials, grants and members are not copied, and no permission to run is given.',
  name: 'Template name',
  unused: 'Not used',
  triggersLabel: 'Analysis triggers (at least one)',
  repositoriesLabel: 'Repository selection (at least one)',
  confidence: 'Minimum confidence (0–1)',
  risk: 'Maximum risk',
  build: 'Build commands (choose any)',
  test: 'Test commands (choose any)',
  repair: 'Repair mode',
  mergeRequest: 'Merge request',
  noticesLabel: 'When to notify',
  useList: 'Use an option from the list.',
  repeated: 'A role and run mode pair cannot repeat.',
  needChoice: 'Choose at least one role, one analysis trigger and one repository selection.',
  confidenceRange: 'Confidence must be between 0 and 1.',
}

export const copy = messages(zh, en)

export const roles = messages({ pm: '產品管理', rd: '開發', reviewer: '審查', qa: '測試' }, { pm: 'Product management', rd: 'Development', reviewer: 'Review', qa: 'Testing' })

export const modes = messages({ hosted_llm: '託管模型', mcp_bridge: 'MCP 橋接', external_a2a: '外部 A2A', corgi_a2a: 'Corgi A2A' }, { hosted_llm: 'Hosted model', mcp_bridge: 'MCP bridge', external_a2a: 'External A2A', corgi_a2a: 'Corgi A2A' })

export const triggers = messages({ type: '類型', label: '標籤', command: '指令', manual: '手動' }, { type: 'Type', label: 'Label', command: 'Command', manual: 'Manual' })

export const selection = messages({ module: '模組', keyword: '關鍵字', dependency: '相依關係', manual: '手動' }, { module: 'Module', keyword: 'Keyword', dependency: 'Dependency', manual: 'Manual' })

export const risks = messages({ low: '低', medium: '中', high: '高' }, { low: 'Low', medium: 'Medium', high: 'High' })

export const repairs = messages({ disabled: '停用', proposal: '提案', isolated: '隔離修復' }, { disabled: 'Disabled', proposal: 'Proposal', isolated: 'Isolated repair' })

export const merges = messages({ disabled: '停用', draft: '草稿', review: '送審' }, { disabled: 'Disabled', draft: 'Draft', review: 'Submit for review' })

export const notifications = messages({ question: '追問', review: '審查', failure: '失敗', completion: '完成' }, { question: 'Question', review: 'Review', failure: 'Failure', completion: 'Completion' })
