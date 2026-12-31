import { messages } from '../locale.ts'

const zh = {
  partitions: (page: string) => page + '分區',
  defaultHome: '預設首頁',
  noSources: '沒有可用來源，請先在個人設定綁定外部帳號。',
  sourcesFailed: '無法讀取來源，請重新查詢。',
  denied: '無法存取原單，請重新查詢來源。',
  changed: '原單已變更，請核對最新版本。',
  uncertain: '無法確認受理結果，請先查詢工單清單。',
  heading: '引用既有 Jira 或 GitLab 原單',
  hint: '請從來源取得原單識別碼與版本。結案和重開由來源系統處理。',
  findSources: '查詢可用來源',
  source: '外部來源',
  chooseSource: '請選擇來源',
  externalId: '原單識別碼',
  revision: '來源版本',
  submit: '引用原單',
}

const en: typeof zh = {
  partitions: (page: string) => page + ' sections',
  defaultHome: 'Default home page',
  noSources: 'No sources available. Link an external account in Personal settings first.',
  sourcesFailed: 'Sources could not be loaded. Search again.',
  denied: 'The original ticket is not accessible. Search for sources again.',
  changed: 'The original ticket changed. Check the latest version.',
  uncertain: 'It is unclear whether the report was accepted. Check the ticket list first.',
  heading: 'Reference an existing Jira or GitLab ticket',
  hint: 'Copy the ticket identifier and version from the source. The source system handles closing and reopening.',
  findSources: 'Find available sources',
  source: 'External source',
  chooseSource: 'Choose a source',
  externalId: 'Original ticket ID',
  revision: 'Source version',
  submit: 'Reference ticket',
}

export const copy = messages(zh, en)
