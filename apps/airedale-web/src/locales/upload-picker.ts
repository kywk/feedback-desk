import { count, messages } from '../locale.ts'

const zh = {
  invalid: '這批檔案尚未加入。請確認檔名、內容不為空且每件不超過 32 MiB。',
  hint: (n: number) => '可貼上截圖或拖放檔案，每件最多 32 MiB。已選 ' + n + ' 件',
  removeFile: (name: string) => '移除 ' + name,
  unreadable: '無法讀取檔案',
  detecting: '辨識中…',
  remove: '移除',
  label: '附件（選填）',
}

const en: typeof zh = {
  invalid: 'These files were not added. Each needs a name and content, and can be at most 32 MiB.',
  hint: (n: number) => 'Paste a screenshot or drop files, up to 32 MiB each. ' + count(n, 'file') + ' selected',
  removeFile: (name: string) => 'Remove ' + name,
  unreadable: 'File could not be read',
  detecting: 'Detecting type…',
  remove: 'Remove',
  label: 'Attachments (optional)',
}

export const copy = messages(zh, en)
