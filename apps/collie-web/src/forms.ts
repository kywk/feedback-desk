import { statusNotice } from './notice.ts'
import { h, onBeforeUnmount, ref, type VNodeChild } from 'vue'
import { AccessError } from './api.ts'

// Keep the same key across uncertain retries of one unchanged submission.
export function submissionKey() {
  let previous = ''
  let key = ''
  return (...parts: unknown[]) => {
    const next = JSON.stringify(parts)
    if (previous !== next) key = crypto.randomUUID()
    previous = next
    return key
  }
}

export function useTask(deny: (status: number) => void) {
  const busy = ref(false)
  const message = ref('')
  let active = true
  onBeforeUnmount(() => { active = false })
  async function run(job: () => Promise<void>) {
    if (busy.value || !active) return
    busy.value = true
    message.value = ''
    try {
      await job()
    } catch (error) {
      if (!active) return
      const status = error instanceof AccessError ? error.status : 0
      if ([401, 403, 404].includes(status)) deny(status)
      else message.value += ({
        400: '請檢查輸入格式。', 422: '請檢查欄位與選項。',
        409: '資料衝突，請重新整理後確認。', 412: '版本已變更，請重新載入後再試。',
        428: '無法確認版本，請重新整理。', 429: '請稍後再試。',
      }[status] ?? '無法確認結果，請稍後再試。')
    } finally {
      busy.value = false
    }
  }
  const notice = () => statusNotice(busy.value ? '載入中…' : message.value)
  return { busy, message, run, notice, active: () => active }
}

export function field(label: string, name: string, attrs = {}, multiline = false) {
  return h('label', [label, h(multiline ? 'textarea' : 'input', { name, required: true, ...attrs })])
}

export function select(label: string, name: string, options: string[][], attrs = {}) {
  return h('label', [label, h('select', { name, ...attrs },
    options.map(([value, text]) => h('option', { key: value, value }, text)))])
}

export function form(busy: boolean, submit: (data: FormData) => void, children: VNodeChild[]) {
  return h('form', { onSubmit(event: SubmitEvent) {
    event.preventDefault()
    if (!busy) submit(new FormData(event.currentTarget as HTMLFormElement))
  } }, [h('fieldset', { disabled: busy }, children)])
}

export function value(data: FormData, name: string) {
  return String(data.get(name) ?? '').trim()
}
