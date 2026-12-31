import { messages } from '../locale.ts'

const zh = {
  others: (n: number) => '另有 ' + n + ' 件',
  loading: '載入附件中…',
  denied: '附件已撤回或無權讀取，請重新整理。',
  empty: '沒有可檢視的附件',
  failed: '無法讀取附件，請重新整理。',
  title: '附件',
  internal: '內部附件 ',
  attachment: '附件 ',
  preview: '附件預覽',
  close: '關閉預覽',
  previous: '上一件',
  next: '下一件',
  internalName: '內部附件 · ',
  fileFailed: '無法取得附件，請重新開啟。',
  downloading: '下載中…',
  download: '下載附件',
}

const en: typeof zh = {
  others: (n: number) => n + ' more',
  loading: 'Loading attachments…',
  denied: 'The attachment was withdrawn or you cannot read it. Refresh.',
  empty: 'No attachments to view',
  failed: 'Attachments could not be read. Refresh.',
  title: 'Attachments',
  internal: 'Internal attachment ',
  attachment: 'Attachment ',
  preview: 'Attachment preview',
  close: 'Close preview',
  previous: 'Previous',
  next: 'Next',
  internalName: 'Internal attachment · ',
  fileFailed: 'The attachment could not be loaded. Open it again.',
  downloading: 'Downloading…',
  download: 'Download attachment',
}

export const copy = messages(zh, en)
