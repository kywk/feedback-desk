import { defineComponent, h, reactive, ref, type PropType } from 'vue'
import { icon, type Icon } from './icons.ts'
import { facts } from './layout.ts'
import type { components } from '@airedale/airedale-client/unified'
import { copy, origins, waiting } from '../locales/controls.ts'
import { common } from '../locales/common.ts'
import { dates } from '../locale.ts'

const minutes = dates({ year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
// Intl throws on an invalid date. One bad timestamp must not blank the page.
export const time = (at: string) => Number.isNaN(Date.parse(at)) ? copy.unknownTime : minutes(new Date(at))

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
          field(copy.title, form.summary, (v) => (form.summary = v)),
          field(copy.description, form.description, (v) => (form.description = v), true),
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
            h('div', { class: 'row' }, [file, button(copy.remove(file), () => files.value.splice(i, 1))]),
          ),
          h('details', [
            h('summary', copy.optional),
            h('label', [
              copy.occurredAt,
              h('input', {
                type: 'datetime-local',
                value: occurred.value,
                onInput: (e: Event) => {
                  occurred.value = (e.target as HTMLInputElement).value
                  form.occurredAt = occurred.value ? new Date(occurred.value).toISOString() : undefined
                },
              }),
            ]),
            field(copy.steps, form.steps ?? '', (v) => (form.steps = v.trim() ? v : undefined)),
            field(
              copy.expected,
              form.expectedResult ?? '',
              (v) => (form.expectedResult = v.trim() ? v : undefined),
            ),
            field(copy.impact, form.impact ?? '', (v) => (form.impact = v.trim() ? v : undefined)),
          ]),
          h(
            'button',
            { class: 'primary', disabled: props.busy || !form.summary.trim() || !form.description.trim() },
            copy.submit,
          ),
        ],
      )
  },
})

export { origins }

export type State = { icon: Icon; text: string; tone?: 'info' | 'success' | 'warning' | 'danger' | 'accent' }
// Give a function when the state outlives a render, so that it follows the language.
export const mark = (icon: Icon, text: string | (() => string), tone?: State['tone']): State =>
  ({ icon, get text() { return typeof text === 'string' ? text : text() }, tone })
// Every status is an icon with its words. The colour only repeats them.
export const badge = (s: State) => h('span', { class: 'ds-status', 'data-tone': s.tone }, [icon(s.icon), s.text])

const taskStates = {
  queued: mark('clock', () => copy.queued),
  running: mark('play', () => copy.running, 'info'),
  stopping: mark('pause', () => copy.stopping, 'warning'),
  reconciling: mark('question', () => copy.reconciling, 'warning'),
  failed: mark('alert', () => copy.failed, 'danger'),
  completed: mark('check', () => copy.completed, 'success'),
  stopped: mark('stop', () => copy.stopped),
}
const manual = mark('person', () => copy.manual, 'info')
const phases = {
  received: mark('clock', () => copy.received),
  analysis: mark('play', () => copy.analysis, 'info'),
  waiting_input: mark('edit', () => copy.needsInput, 'warning'),
  waiting_review: mark('review', () => copy.inReview, 'accent'),
  manual,
  repair: mark('tool', () => copy.repair, 'info'),
  verification: mark('review', () => copy.verification, 'info'),
  waiting_confirmation: mark('question', () => copy.needsConfirmation, 'warning'),
  completed: mark('check', () => copy.closed, 'success'),
}
type Ticket = components['schemas']['TicketDetail']
export function ticketState(t: Pick<Ticket, 'control' | 'progress'>): State {
  if (t.progress === 'completed') return phases.completed
  if (t.control === 'blocked') return mark('lock', copy.blocked, 'danger')
  if (t.control === 'awaiting_human') return mark('person', copy.awaitingHandover, 'warning')
  if (t.control === 'manual_takeover') return manual
  if (t.control === 'paused') return mark('pause', copy.awaitingClaim, 'warning')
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
      if (!Number.isFinite(Date.parse(task.dispatchedAt))) return mark('question', copy.dispatchUnknown, 'warning')
      break
    case 'running':
      if (!running(task)) return mark('question', copy.runUnknown, 'warning')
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
    current.text !== phase.text && h('span', copy.phase(phase.text)),
    ...t.tasks.map(task => h('span', { key: task.taskId, class: 'task-state' }, [badge(taskState(task))])),
  ])
}
export const ticketProgress = (t: Ticket) => [states(t), h('small', copy.updatedAt(time(t.updatedAt)))]

export function nextStep(t: Ticket, warning?: State) {
  return h('div', { class: 'next-step' }, [
    h('strong', copy.waitingFor + ' · ' + waiting[t.waitingFor]),
    h('span', copy.next + ' · ' + t.nextStep),
    warning && badge(warning),
  ])
}

export function publishedSummary(t: Ticket) {
  const summary = t.publishedSummary
  return summary && h('section', { class: 'ds-panel stack' }, [
    h('h2', copy.published), h('small', origins[summary.origin]), h('p', summary.text),
  ])
}

export function timeline(t: Ticket) {
  return t.timeline.map(event => h('article', [
    h('strong', event.progress === 'manual' ? copy.manualPhase : status({ progress: event.progress, control: 'active' })),
    h('small', ' · ' + time(event.at) + ' · ' + origins[event.origin]),
    h('p', event.text),
  ]))
}

export function progress(t: Ticket) {
  return [
    states(t),
    facts([
      [copy.waitingFor, waiting[t.waitingFor]], [copy.next, t.nextStep], [copy.assignee, t.assigneeId || copy.unassigned],
      [common.source, t.sourceKind === 'builtin' ? common.builtin : t.sourceKind], [copy.updated, time(t.updatedAt)],
    ]),
  ]
}
