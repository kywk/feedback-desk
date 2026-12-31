import { messages } from '../locale.ts'

const zh = {
  tagline: '報案、追蹤與團隊協作',
  heading: '登入 Airedale',
  account: '帳號',
  password: '密碼',
  signingIn: '登入中…',
  signIn: '登入',
  useOidc: '使用組織帳號登入（OIDC）',
  provider: '身分提供者 ID',
  continueOidc: '前往組織登入',
  publicReport: '公開報案',
  lookup: '限單查詢',
}

const en: typeof zh = {
  tagline: 'Report, track and resolve together',
  heading: 'Sign in to Airedale',
  account: 'Account',
  password: 'Password',
  signingIn: 'Signing in…',
  signIn: 'Sign in',
  useOidc: 'Use an organization account (OIDC)',
  provider: 'Identity provider ID',
  continueOidc: 'Go to organization sign-in',
  publicReport: 'Public report',
  lookup: 'Look up a report',
}

export const copy = messages(zh, en)
