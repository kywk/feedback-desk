import { defineComponent, h, reactive, ref, type PropType } from 'vue'
import { icon, type Icon } from './icons.ts'
import { facts } from './layout.ts'
import type { components } from '@airedale/airedale-client/unified'

const minutes = new Intl.DateTimeFormat('zh-TW', { year: 'numeric', month: '2-digit', day: '2-digit',
  hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
// Intl throws on an invalid date. One bad timestamp must not blank the page.
export const time = (at: string) => Number.isNaN(Date.parse(at)) ? '時間不明' : minutes.format(new Date(at))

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
          class: 'ds-panel stack narrow',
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

export const origins = {
  ai_generated: 'AI 產生', ai_confirmed: 'AI 草擬・人工確認', ai_assisted: 'AI 輔助編輯', human: '人工回覆',
} satisfies Record<components['schemas']['ReportingMessage']['origin'], string>

export type State = { icon: Icon; text: string; tone?: 'info' | 'success' | 'warning' | 'danger' | 'accent' }
export const mark = (icon: Icon, text: string, tone?: State['tone']): State => ({ icon, text, tone })
// Every status is an icon with its words. The colour only repeats them.
export const badge = (s: State) => h('span', { class: 'ds-status', 'data-tone': s.tone }, [icon(s.icon), s.text])

const taskStates = {
  queued: mark('clock', 'AI 排隊中'),
  running: mark('play', 'AI 分析中', 'info'),
  stopping: mark('pause', 'AI 停止中', 'warning'),
  reconciling: mark('question', '待對帳', 'warning'),
  failed: mark('alert', 'AI 分析未完成', 'danger'),
  completed: mark('check', 'AI 分析完成', 'success'),
  stopped: mark('stop', '已停止'),
}
const manual = mark('person', '人工處理中', 'info')
const phases = {
  received: mark('clock', '已受理'),
  analysis: mark('play', '分析中', 'info'),
  waiting_input: mark('edit', '待補件', 'warning'),
  waiting_review: mark('review', '待審查', 'accent'),
  manual,
  repair: mark('tool', '修復中', 'info'),
  verification: mark('review', '驗證中', 'info'),
  waiting_confirmation: mark('question', '待驗收', 'warning'),
  completed: mark('check', '已結案', 'success'),
}
type Ticket = components['schemas']['TicketDetail']
export function ticketState(t: Pick<Ticket, 'control' | 'progress'>): State {
  if (t.progress === 'completed') return phases.completed
  if (t.control === 'blocked') return mark('lock', '已封鎖', 'danger')
  if (t.control === 'awaiting_human') return mark('person', '等待人工接手', 'warning')
  if (t.control === 'manual_takeover') return manual
  if (t.control === 'paused') return mark('pause', '等待人工接單', 'warning')
  return phases[t.progress]
}
// Words only, for options and accessible names.
export const status = (t: Pick<Ticket, 'control' | 'progress'>) => ticketState(t).text
type VisibleTask = Ticket['tasks'][number]
function running(task: VisibleTask) {
  return task.state === 'running' && task.executionConfirmed === true && Number.isFinite(Date.parse(task.startedAt))
}

export function taskState(task: VisibleTask): State {
  switch (task.state) {
    case 'queued':
      if (!Number.isFinite(Date.parse(task.dispatchedAt))) return mark('question', '待確認派工', 'warning')
      break
    case 'running':
      if (!running(task)) return mark('question', '待確認執行', 'warning')
      break
    case 'stopped':
      if (!task.blocked || !task.stopReceiptId || !task.releaseReceiptId) return taskStates.reconciling
      break
    case 'completed':
    case 'failed':
      if (!task.receiptId) return taskStates.reconciling
  }
  return taskStates[task.state]
}

function states(t: Ticket) {
  // The control can override a generic manual phase before anyone has taken over.
  const progress = t.progress === 'analysis' && !t.tasks.some(running)
    ? 'received' : t.progress
  const current = ticketState({ progress, control: t.control })
  const phase = progress === 'manual' ? current : ticketState({ progress, control: 'active' })
  return h('div', { class: 'row' }, [
    badge(current),
    current.text !== phase.text && h('span', '階段 · ' + phase.text),
    ...t.tasks.map(task => h('span', { key: task.taskId, class: 'task-state' }, [badge(taskState(task))])),
  ])
}
export const ticketProgress = (t: Ticket) => [states(t), h('small', '最後更新 ' + time(t.updatedAt))]

const waiting = { reporter: '報案人', team: '處理團隊', reviewer: '審查人', worker: 'AI Worker', none: '無' }
export function nextStep(t: Ticket, warning?: State) {
  return h('div', { class: 'next-step' }, [
    h('strong', '等待對象 · ' + waiting[t.waitingFor]),
    h('span', '下一步 · ' + t.nextStep),
    warning && badge(warning),
  ])
}

export function publishedSummary(t: Ticket) {
  const summary = t.publishedSummary
  return summary && h('section', { class: 'ds-panel stack' }, [
    h('h2', '已發布摘要'), h('small', origins[summary.origin]), h('p', summary.text),
  ])
}

export function timeline(t: Ticket) {
  return t.timeline.map(event => h('article', [
    h('strong', event.progress === 'manual' ? '人工處理階段' : status({ progress: event.progress, control: 'active' })),
    h('small', ' · ' + time(event.at) + ' · ' + origins[event.origin]),
    h('p', event.text),
  ]))
}

export function progress(t: Ticket) {
  return [
    states(t),
    facts([
      ['等待對象', waiting[t.waitingFor]], ['下一步', t.nextStep], ['負責人', t.assigneeId || '尚未指派'],
      ['來源', t.sourceKind === 'builtin' ? '內建' : t.sourceKind], ['最後更新', time(t.updatedAt)],
    ]),
  ]
}
