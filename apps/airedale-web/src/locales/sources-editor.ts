import { messages } from '../locale.ts'

const zh = {
  needTrigger: '請填寫觸發條件。',
  needFields: '請指定可更新欄位。',
  needVerifier: '請填寫通知驗證密鑰 ID，請勿輸入密鑰原文。',
  deployment: '部署平台',
  syncMode: '同步模式',
  interval: '輪詢間隔（秒，選填）',
  ingress: '通知入口',
  direct: '直接接收',
  verifierKeep: '通知驗證密鑰 ID（留空沿用）',
  verifier: '通知驗證密鑰 ID（非密鑰原文）',
  permission: '來源權限',
  fields: '可更新欄位（每行一項）',
  triggerKind: '觸發方式',
  triggerValue: '觸發條件',
  autoTriage: '正式新單自動初判',
  keep: '沿用原設定',
  on: '開啟',
  off: '關閉',
  filters: '篩選條件（每行一項，留空不限制）',
  query: '原生查詢',
  state: '來源狀態',
  disable: '停用',
  enable: '啟用',
  save: '儲存設定',
  create: '建立來源',
}

const en: typeof zh = {
  needTrigger: 'Enter a trigger value.',
  needFields: 'Enter the fields that can be updated.',
  needVerifier: 'Enter the secret ID for webhook verification, not the secret itself.',
  deployment: 'Deployment platform',
  syncMode: 'Sync mode',
  interval: 'Polling interval (seconds, optional)',
  ingress: 'Webhook receiver',
  direct: 'Receive directly',
  verifierKeep: 'Webhook verification secret ID (blank to keep)',
  verifier: 'Webhook verification secret ID (not the secret itself)',
  permission: 'Source permission',
  fields: 'Fields that can be updated (one per line)',
  triggerKind: 'Trigger',
  triggerValue: 'Trigger value',
  autoTriage: 'Triage new tickets automatically',
  keep: 'Keep current setting',
  on: 'On',
  off: 'Off',
  filters: 'Filters (one per line, blank for no limit)',
  query: 'Native query',
  state: 'Source status',
  disable: 'Disabled',
  enable: 'Enabled',
  save: 'Save settings',
  create: 'Create source',
}

export const copy = messages(zh, en)

export const deployments = messages({
  jira_cloud: 'Jira Cloud', jira_data_center: 'Jira Data Center',
  gitlab_com: 'GitLab.com', gitlab_self_managed: 'GitLab 自管',
}, {
  jira_cloud: 'Jira Cloud', jira_data_center: 'Jira Data Center',
  gitlab_com: 'GitLab.com', gitlab_self_managed: 'GitLab Self-Managed',
})

export const modeNames = messages({ api: 'API 輪詢', webhook: 'Webhook 通知', hybrid: '混合同步' }, { api: 'API polling', webhook: 'Webhook notifications', hybrid: 'Hybrid sync' })

export const levels = messages({ read: '唯讀', comment: '允許留言', update: '允許留言與更新指定欄位' }, { read: 'Read only', comment: 'Allow comments', update: 'Allow comments and updates to chosen fields' })

export const triggers = messages({ manual: '手動', automatic: '自動', label: '指定標籤', command: '指定指令' }, { manual: 'Manual', automatic: 'Automatic', label: 'Specific label', command: 'Specific command' })

export const filters = messages({ issueTypes: '工單類型', statuses: '狀態', labels: '標籤', priorities: '優先度', components: '元件' }, { issueTypes: 'Ticket types', statuses: 'Statuses', labels: 'Labels', priorities: 'Priorities', components: 'Components' })
