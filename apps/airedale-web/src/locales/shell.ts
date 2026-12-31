import { messages } from '../locale.ts'

const zh = {
  tab: (page: string) => page + '｜Airedale',
  loading: '載入中…',
  reload: '重新整理頁面',
  loadFailed: '無法載入頁面元件，請檢查連線後重新整理。',
  broken: '此頁面發生錯誤，內容已清除。請重新整理，或先前往其他頁面。',
  unconfirmed: '身分或工作區權限無法確認，請重新登入。',
  unreachable: '無法連線或驗證回應，請重新登入。',
  expired: '工作階段已到期，請重新登入。',
  wrongPassword: '帳號或密碼不正確，請再試一次。',
  accessChanged: '工作區權限已變更或無法進入，請重新選擇。',
  oidcFailed: '組織登入未完成，請重試。',
  checking: '正在確認身分與權限…',
  people: '組織成員與群組',
  choose: '選擇工作區',
  otherOrganization: '請選擇其他組織',
  noOrganization: '沒有可用的組織。',
  createBelow: '尚無工作區，可在下方建立。',
  noWorkspace: '沒有可用的工作區，請聯絡管理者。',
  signOut: '登出',
}

const en: typeof zh = {
  tab: (page: string) => page + ' | Airedale',
  loading: 'Loading…',
  reload: 'Refresh page',
  loadFailed: 'This page could not be loaded. Check your connection, then refresh.',
  broken: 'Something went wrong on this page, so its content was cleared. Refresh, or go to another page.',
  unconfirmed: 'Your identity or workspace access could not be confirmed. Sign in again.',
  unreachable: 'The connection or response could not be verified. Sign in again.',
  expired: 'Your session has expired. Sign in again.',
  wrongPassword: 'The account or password is incorrect. Try again.',
  accessChanged: 'Your workspace access changed or the workspace is unavailable. Choose again.',
  oidcFailed: 'Organization sign-in did not finish. Try again.',
  checking: 'Confirming your identity and access…',
  people: 'Organization members and groups',
  choose: 'Choose a workspace',
  otherOrganization: 'Choose another organization',
  noOrganization: 'No organizations available.',
  createBelow: 'No workspaces yet. Create one below.',
  noWorkspace: 'No workspaces available. Contact an administrator.',
  signOut: 'Sign out',
}

export const copy = messages(zh, en)
