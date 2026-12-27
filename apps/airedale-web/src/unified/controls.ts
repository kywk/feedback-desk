import { defineComponent, h, reactive, ref, type PropType } from 'vue'
import type { components } from '@airedale/airedale-client/unified'

type Report = components['schemas']['DirectReport']
export function button(label: string, onClick: () => void, primary = false, disabled = false) {
  return h('button', { type: 'button', onClick, class: { primary }, disabled }, label)
}
export type Option = string | { value: string; label: string }
export function select(label: string, value: string, items: Option[], change: (v: string) => void) {
  return h(
    'select',
    {
      value,
      title: label,
      'aria-label': label,
      onChange: (e: Event) => change((e.target as HTMLSelectElement).value),
    },
    items.map((item) => {
      const { value, label } = typeof item === 'string' ? { value: item, label: item } : item
      return h('option', { value }, label)
    }),
  )
}
export function field(label: string, value: string, change: (v: string) => void, multiline = false) {
  return h('label', [
    label,
    h(multiline ? 'textarea' : 'input', {
      value,
      onInput: (e: Event) => change((e.target as HTMLInputElement).value),
    }),
  ])
}
export const ReportForm = defineComponent({
  props: { attachmentHint: String, busy: Boolean, send: { type: Function as PropType<(r: Report, files: string[]) => void>, required: true } },
  setup(props, { slots }) {
    const form = reactive<Report>({ summary: '', description: '' })
    const occurred = ref('')
    const files = ref<string[]>([])
    function add(input?: FileList | null) {
      for (const f of Array.from(input ?? [])) files.value.push(f.name)
    }
    return () =>
      h(
        'form',
        {
          tabindex: 0,
          inert: props.busy,
          class: 'panel stack narrow',
          onPaste(e: ClipboardEvent) {
            if (props.attachmentHint && e.clipboardData?.files.length) {
              e.preventDefault()
              add(e.clipboardData.files)
            }
          },
          onDragover: (e: DragEvent) => e.preventDefault(),
          onDrop(e: DragEvent) {
            e.preventDefault()
            if (props.attachmentHint) add(e.dataTransfer?.files)
          },
          onSubmit(e: Event) {
            e.preventDefault()
            if (!props.busy && form.summary.trim() && form.description.trim()) props.send({ ...form }, [...files.value])
          },
        },
        [
          field('標題', form.summary, (v) => (form.summary = v)),
          field('問題描述', form.description, (v) => (form.description = v), true),
          slots.default?.(),
          props.attachmentHint && h('label', { class: 'drop' }, [
            props.attachmentHint,
            h('input', {
              type: 'file',
              multiple: true,
              onChange(e: Event) {
                const el = e.target as HTMLInputElement
                add(el.files)
                el.value = ''
              },
            }),
          ]),
          ...files.value.map((file, i) =>
            h('div', { class: 'row' }, [file, button('移除 ' + file, () => files.value.splice(i, 1))]),
          ),
          h('details', [
            h('summary', '選填資訊'),
            h('label', [
              '發生時間',
              h('input', {
                type: 'datetime-local',
                value: occurred.value,
                onInput: (e: Event) => {
                  occurred.value = (e.target as HTMLInputElement).value
                  form.occurredAt = occurred.value ? new Date(occurred.value).toISOString() : undefined
                },
              }),
            ]),
            field('重現步驟', form.steps ?? '', (v) => (form.steps = v.trim() ? v : undefined)),
            field(
              '預期結果',
              form.expectedResult ?? '',
              (v) => (form.expectedResult = v.trim() ? v : undefined),
            ),
            field('影響範圍', form.impact ?? '', (v) => (form.impact = v.trim() ? v : undefined)),
          ]),
          h(
            'button',
            { class: 'primary', disabled: props.busy || !form.summary.trim() || !form.description.trim() },
            '送出報案',
          ),
        ],
      )
  },
})

export const taskLabels = {
  queued: '◷ 排隊中',
  running: '▷ 分析中',
  stopping: '◫ AI 停止中',
  reconciling: '◇ 待對帳',
  failed: '⚠ 執行失敗',
  completed: '✓ 分析完成',
  stopped: '■ 已停止',
}
type Ticket = components['schemas']['TicketDetail']
export function status(t: Pick<Ticket, 'control' | 'progress'>) {
  if (t.progress === 'completed') return '✓ 已結案'
  if (t.control === 'blocked') return '■ 已封鎖'
  if (t.control === 'awaiting_human') return '◎ 等待人工接手'
  if (t.control === 'manual_takeover') return '● 人工處理中'
  if (t.control === 'paused') return 'Ⅱ 等待人工接單'
  return {
    received: '◷ 已受理',
    analysis: '▷ 分析中',
    waiting_input: '✎ 待補件',
    waiting_review: '◇ 待審查',
    manual: '● 人工處理中',
    repair: '⚙ 修復中',
    verification: '◇ 驗證中',
    waiting_confirmation: '◎ 待驗收',
  }[t.progress]
}
export function progress(t: Ticket) {
  return h('section', { class: 'panel stack' }, [
    h('h2', '處理進度'),
    h('strong', status(t)),
    ...t.tasks.map((a) => h('span', { class: 'tag' }, taskLabels[a.state])),
    h(
      'div',
      '等待對象 · ' +
        { reporter: '報案人', team: '處理團隊', reviewer: '審查人', worker: 'AI Worker', none: '無' }[
          t.waitingFor
        ],
    ),
    h('strong', '下一步 · ' + t.nextStep),
    h('div', '負責人 · ' + (t.control === 'manual_takeover' ? '值班工程師' : '服務團隊')),
    h('div', '來源 · ' + (t.sourceKind === 'builtin' ? '內建' : t.sourceKind)),
    h('small', '最後更新 ' + new Date(t.updatedAt).toLocaleString('zh-TW')),
  ])
}
