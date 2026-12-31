import { messages } from '../locale.ts'

const zh = {
  name: (kind: Kind) => zhKind[kind] + '名稱',
  slugLabel: (kind: Kind) => zhKind[kind] + '代號（小寫英數，可用連字號分隔）',
  changeState: (kind: Kind) => '變更' + zhKind[kind] + '狀態',
  disable: (kind: Kind) => '停用' + zhKind[kind] + '，成員將無法存取，且無法從選區頁重新啟用',
  enable: (kind: Kind) => '重新啟用' + zhKind[kind],
  confirmSlug: (slug: string) => '變更狀態時請輸入代號「' + slug + '」確認',
  needName: '請填寫名稱。',
  slugInvalid: '代號請用小寫英數，字組間可加連字號。',
  slug: (value?: string | number) => '代號　' + value,
  needSlug: '請展開狀態設定，輸入正確代號確認。',
  product: '預設產品 ID（UUIDv7）',
  productHint: '公開報案需指定產品。已設定的產品可替換，目前無法清除。',
  publicReporting: '開放免登入報案',
  autoTriage: '新單自動初判',
  reminders: '待確認後第幾天提醒（逗號分隔，留空停用）',
  expiry: '逾期結案天數（留空停用，高嚴重度不自動結案）',
  dayInvalid: '天數請填正整數。',
  productInvalid: '請填寫有效的預設產品 ID（UUIDv7）。',
  reminderRepeated: '提醒天數不可重複。',
}

const en: typeof zh = {
  name: (kind: Kind) => enKind[kind] + ' name',
  slugLabel: (kind: Kind) => enKind[kind] + ' slug (lowercase letters and digits, separated by hyphens)',
  changeState: (kind: Kind) => 'Change ' + enKind[kind].toLowerCase() + ' status',
  disable: (kind: Kind) => 'Disable the ' + enKind[kind].toLowerCase() + '. Members lose access, and it cannot be enabled again from the workspace chooser.',
  enable: (kind: Kind) => 'Enable the ' + enKind[kind].toLowerCase() + ' again',
  confirmSlug: (slug: string) => 'To change the status, enter the slug “' + slug + '” to confirm',
  needName: 'Enter a name.',
  slugInvalid: 'Use lowercase letters and digits for the slug. Hyphens can separate words.',
  slug: (value?: string | number) => 'Slug: ' + value,
  needSlug: 'Expand the status settings and enter the correct slug to confirm.',
  product: 'Default product ID (UUIDv7)',
  productHint: 'Public reporting needs a product. A product that is set can be replaced but not cleared.',
  publicReporting: 'Allow reports without signing in',
  autoTriage: 'Triage new tickets automatically',
  reminders: 'Reminder days after confirmation is requested (separated by commas, blank to turn off)',
  expiry: 'Days until overdue tickets close (blank to turn off; high-severity tickets never close automatically)',
  dayInvalid: 'Enter days as positive whole numbers.',
  productInvalid: 'Enter a valid default product ID (UUIDv7).',
  reminderRepeated: 'Reminder days cannot repeat.',
}

export const copy = messages(zh, en)

export type Kind = 'workspace' | 'organization'
const zhKind = { workspace: '工作區', organization: '組織' }
const enKind = { workspace: 'Workspace', organization: 'Organization' }
