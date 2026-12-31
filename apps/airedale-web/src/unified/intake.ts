import { defineComponent, h, nextTick, onUnmounted, ref, shallowRef, type PropType } from 'vue'
import { acceptanceSender, ApiError, id, publicDetail, reportSender, ticketRequest, uuid, type Schema, type WorkspaceRequest } from './api.ts'
import { ReportForm, button, field, origins, time } from './controls.ts'
import { publicStages } from './ticket-view.ts'
import { Thread } from './thread.ts'
import { Album } from './album.ts'
import { uploadFiles } from './upload.ts'
import { DisplayButton } from './preferences.ts'
import { UploadPicker } from './upload-picker.ts'
import mark from '../brand/mark.svg'
import { copy } from '../locales/intake.ts'
import { common } from '../locales/common.ts'
import { locale, note, type Text } from '../locale.ts'

export type { WorkspaceRequest } from './api.ts'

type Outcome = Schema['AcceptanceInput']['outcome']
const choices = (): [Outcome, string, string][] => [
  ['resolved', copy.resolved, copy.resolvedHint],
  ['unresolved', copy.unresolved, copy.unresolvedHint],
  ['help', copy.help, copy.helpHint],
]
const denied = (e: unknown) => e instanceof ApiError && [401, 403, 404].includes(e.status)

export const Acceptance = defineComponent({
  props: {
    ticket: { type: Object as PropType<Schema['TicketDetail'] | Schema['PublicTicket']>, required: true },
    request: { type: Function as PropType<WorkspaceRequest>, required: true },
    etag: { type: String, required: true },
    signal: { type: Object as PropType<AbortSignal>, required: true },
  },
  emits: ['reload', 'denied'],
  setup(p, { emit }) {
    const controller = new AbortController()
    const signal = AbortSignal.any([controller.signal, p.signal])
    onUnmounted(() => controller.abort())
    const submit = acceptanceSender(p.request, p.ticket, p.etag, signal)
    const selected = ref<Outcome>()
    const returned = ref<string[]>([])
    const comment = ref('')
    const busy = ref(false)
    let trigger: HTMLElement | null = null
    function cancel() {
      if (busy.value) return
      selected.value = undefined
      returned.value = []
      comment.value = ''
      nextTick(() => trigger?.focus())
    }
    async function accept() {
      if (!selected.value || busy.value || signal.aborted) return
      busy.value = true
      try {
        const state = await submit({ outcome: selected.value,
          publicResultIds: selected.value === 'unresolved' && returned.value.length ? returned.value : undefined, comment: comment.value.trim() || undefined })
        if (signal.aborted) return
        const help = selected.value === 'help'
        emit('reload', () => [help ? copy.helpAccepted : copy.replyAccepted,
          state === 'stopping' ? copy.stopping : state === 'reconciling' ? copy.reconciling : ''].filter(Boolean).join(locale.value === 'en' ? ' ' : ''))
      } catch (e) {
        if (signal.aborted) return
        if (denied(e)) emit('denied')
        else emit('reload', e instanceof ApiError && [409, 412, 428].includes(e.status)
          ? () => copy.changed : () => copy.unconfirmed)
      }
    }
    return () => {
      const t = p.ticket
      const projected = 'publicProgress' in t
      const allowed = projected ? t.publicProgress.allowedActions : t.allowedActions
      const closure = projected ? undefined : t.closureReason
      const actions = choices().filter(([value]) => allowed.includes(value) &&
        !(value === 'help' && !projected && (t.control === 'awaiting_human' || t.control === 'manual_takeover')))
      const choice = actions.find(([value]) => value === selected.value)
      if (!actions.length && !closure) return null
      return h('section', { class: 'ds-panel stack' }, [
        h('h2', copy.acceptance),
        closure && h('strong', { expired: copy.expired, confirmed: copy.confirmed,
          manual: copy.manual, source: copy.closedAtSource }[closure]),
        actions.length > 0 && h('div', { class: 'row' }, actions.map(([value, label]) =>
          h('button', { type: 'button', disabled: busy.value, 'aria-pressed': selected.value === value,
            onClick: (e: Event) => { trigger = e?.currentTarget as HTMLElement | null; selected.value = value } }, label))),
        choice && h('dialog', {
          class: 'thread-editor', 'aria-label': copy.confirmAction,
          onVnodeMounted: node => (node.el as HTMLDialogElement).showModal(),
          onCancel(e: Event) { e.preventDefault(); cancel() },
        }, [
          h('div', { class: 'stack' }, [
            h('h2', t.displayKey + ' · ' + choice[1]),
            h('strong', choice[2]),
            h('fieldset', { disabled: busy.value }, [
              projected && selected.value === 'unresolved' && t.publicProgress.results.length > 0 && [
                h('p', copy.returnHint),
                ...t.publicProgress.results.map(r => h('label', { class: 'ds-check' }, [
                  h('input', { type: 'checkbox', checked: returned.value.includes(r.publicId), onChange(e: Event) {
                    returned.value = (e.target as HTMLInputElement).checked ? [...returned.value, r.publicId]
                      : returned.value.filter(k => k !== r.publicId)
                  } }), r.summary.text,
                ])),
              ],
              field(returned.value.length ? copy.reason : selected.value === 'help' ? copy.helpNote : copy.acceptanceNote, comment.value,
                v => { comment.value = v }, true),
            ]),
            h('div', { class: 'row' }, [
              button(common.cancel, cancel, false, busy.value),
              button(selected.value === 'help' ? copy.sendHelp : copy.sendAcceptance, accept, true, busy.value || (!!returned.value.length && !comment.value.trim())),
            ]),
            busy.value && h('p', { role: 'status' }, common.sending),
          ]),
        ]),
      ])
    }
  },
})

const result = { class: 'ds-panel stack', tabindex: -1, 'data-result': '' }

export const PublicProgress = defineComponent({
  props: {
    ticket: { type: Object as PropType<Schema['PublicTicket']>, required: true },
    messages: { type: Array as PropType<Schema['ReportingMessage'][]>, required: true },
    request: { type: Function as PropType<WorkspaceRequest>, required: true },
    etag: { type: String, required: true },
    signal: { type: Object as PropType<AbortSignal>, required: true },
  },
  emits: ['reload', 'denied'],
  setup(p, { emit }) {
    const text = (entry: Schema['PublicText']) => h('div', [h('small', origins[entry.origin]), h('p', entry.text)])
    return () => {
      const t = p.ticket, progress = t.publicProgress
      const shared = { request: p.request, signal: p.signal, onDenied: () => emit('denied') }
      const actions = { ...shared, ticket: t, etag: p.etag, onReload: (message?: Text) => emit('reload', message) }
      return [
        h('section', result, [
          h('h2', t.displayKey + ' · ' + publicStages[progress.stage]), h('small', time(t.updatedAt)),
          progress.approvedSummary && [h('h3', copy.summary), text(progress.approvedSummary)],
          !!progress.questions.length && [h('h3', copy.questions), ...progress.questions.map(text)],
          !!progress.results.length && [h('h3', copy.results), ...progress.results.map(r => text(r.summary))],
          h(Album, { ...shared, ticketId: t.ticketId }),
        ]),
        h(Thread, { ...actions, messages: p.messages.filter(m => m.visibility === 'public'), team: false }),
        h(Acceptance, actions),
      ]
    }
  },
})

export const Intake = defineComponent({
  props: {
    space: { type: String, required: true },
    product: String,
    lookup: Boolean,
    authorized: Function as PropType<WorkspaceRequest>,
    track: Function as PropType<(ticketId: string) => void>,
  },
  setup(p) {
    const controller = new AbortController()
    const { signal } = controller
    let scope: AbortController | undefined
    onUnmounted(() => { controller.abort(); scope?.abort() })
    const busy = ref(false)
    const error = note()
    const notice = note()
    const number = ref('')
    const files = shallowRef<File[]>([])
    const receipt = shallowRef<Schema['PublicTicketReceipt']>()
    const detail = shallowRef<Awaited<ReturnType<typeof publicDetail>>>()
    let create = reportSender(signal, p.space, uploadFiles, p.authorized)
    let read: WorkspaceRequest | undefined

    function reset() {
      scope?.abort()
      read = undefined
      detail.value = undefined
      receipt.value = undefined
      number.value = notice.value = error.value = ''
      nextTick(() => document.querySelector<HTMLInputElement>('.intake form input')?.focus())
    }
    function revoke() {
      reset()
      error.value = () => copy.noAccess
    }
    async function run(action: () => Promise<void>) {
      if (busy.value) return
      busy.value = true
      error.value = ''
      try {
        await action()
      } catch (e) {
        if (signal.aborted) return
        if (denied(e)) {
          create = reportSender(signal, p.space, uploadFiles, p.authorized)
          revoke()
        } else if (e instanceof ApiError && [400, 413, 415, 422].includes(e.status)) {
          error.value = () => copy.invalid
        } else error.value = () => copy.retry
      } finally {
        busy.value = false
        await nextTick()
        if (!signal.aborted) document.querySelector<HTMLElement>('.intake [data-result]')?.focus()
      }
    }
    function send(report: Schema['DirectReport']) {
      return run(async () => {
        receipt.value = await create(p.product ? { ...report, productId: id(p.product) } : report, files.value)
        files.value = []
      })
    }
    function reload(message: Text = '') {
      notice.value = message
      return run(async () => {
        detail.value = undefined
        await nextTick()
        const active = scope!
        const current = await publicDetail(read!, number.value)
        if (!active.signal.aborted && !signal.aborted) detail.value = current
      })
    }
    function track(ticketId: string, token: string) {
      scope = new AbortController()
      number.value = ticketId
      read = ticketRequest(scope.signal, p.space, ticketId, token)
      receipt.value = undefined
      reload()
    }
    function lookup(e: Event) {
      e.preventDefault()
      const input = (e.currentTarget as HTMLFormElement).elements.namedItem('credential') as HTMLInputElement
      const token = input.value.trim()
      input.value = ''
      if (!busy.value && token && uuid.test(number.value.trim())) track(number.value.trim(), token)
    }
    function tracking() {
      const data = detail.value
      if (!data) return null
      return h(PublicProgress, { ...data, request: read!, signal: scope!.signal, onDenied: revoke, onReload: reload })
    }
    return () => {
      const r = receipt.value
      return h('div', { class: 'intake stack narrow' }, [
        error.value && h('p', { ...result, role: 'alert' }, error.value),
        notice.value && h('p', { role: 'status' }, notice.value),
        busy.value && h('p', { role: 'status' }, copy.confirming),
        r ? h('section', result, [
          h('h2', copy.accepted(r.displayKey)), h('p', copy.ticketId(r.ticketId)),
          'ticketToken' in r ? [
            h('p', copy.keepReceipt),
            h('code', r.ticketToken),
            h('small', copy.validUntil(time(r.expiresAt))),
            button(copy.track, () => track(r.ticketId, r.ticketToken), true),
          ] : p.track ? button(copy.track, () => p.track!(r.ticketId), true)
            : h('p', copy.resent),
          button(copy.another, reset),
        ]) : read ? [
          h('div', { class: 'row' }, [button(common.reload, () => reload(), false, busy.value), button(copy.endLookup, reset, false, busy.value)]),
          tracking(),
        ] : p.lookup ? h('form', { class: 'ds-panel stack', onSubmit: lookup }, [
          field(copy.caseId, number.value, v => { number.value = v }),
          h('label', [copy.credential, h('input', { type: 'password', name: 'credential', autocomplete: 'off', required: true })]),
          h('button', { class: 'primary', disabled: busy.value || !uuid.test(number.value.trim()) }, copy.checkProgress),
        ]) : h(ReportForm, { send, busy: busy.value }, {
          default: () => h(UploadPicker, { files: files.value, disabled: busy.value, onChange: (v: File[]) => { files.value = v } }),
        }),
      ])
    }
  },
})

export const PublicEntry = defineComponent({
  props: { space: { type: String, required: true }, product: String, lookup: Boolean },
  setup(p) {
    const value = ref('')
    return () => h('main', { class: 'public stack' }, [
      h(DisplayButton),
      h('div', { class: 'row' }, [
        h('img', { src: mark, width: 32, alt: '' }), h('strong', 'Airedale'), h('div', { class: 'grow' }),
        h('a', { href: '#/login' }, copy.signIn),
      ]),
      h('h1', { tabindex: -1 }, p.lookup ? copy.lookup : copy.publicReport),
      p.space ? [
        h('p', copy.workspaceName(p.space)),
        p.product && h('p', copy.product(p.product)),
        h(Intake, { space: p.space, product: p.product, lookup: p.lookup }),
      ] : h('form', { class: 'ds-panel stack', onSubmit(e: Event) {
        e.preventDefault()
        if (uuid.test(value.value.trim())) location.hash += '/' + value.value.trim()
      } }, [
        field(copy.workspaceId, value.value, v => { value.value = v }),
        h('button', { class: 'primary', disabled: !uuid.test(value.value.trim()) }, copy.continue),
      ]),
      h('a', { href: '#/' + (p.lookup ? 'public' : 'lookup') + (p.space ? '/' + p.space : '') },
        p.lookup ? copy.publicReport : copy.lookup),
    ])
  },
})
