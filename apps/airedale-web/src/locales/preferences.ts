import { messages } from '../locale.ts'

const zh = {
  display: '顯示設定',
  theme: '主題',
  system: '系統',
  light: '淺色',
  dark: '深色',
  language: '語言',
}

const en: typeof zh = {
  display: 'Display',
  theme: 'Theme',
  system: 'System',
  light: 'Light',
  dark: 'Dark',
  language: 'Language',
}

export const copy = messages(zh, en)
