import { defineComponent, h, nextTick, onUnmounted, ref, shallowRef, type PropType } from 'vue'
import { acceptanceSender, ApiError, id, publicDetail, reportSender, ticketRequest, uuid, type Schema, type WorkspaceRequest } from './api.ts'
import { ReportForm, button, field, nextStep, publishedSummary, ticketProgress, time, timeline } from './controls.ts'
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
    ticket: { type: Object as PropType<Schema['TicketDetail']>, required: true },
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
    const stale = ref(false)
    const comment = ref('')
    const busy = ref(false)
    const error = note()
    let trigger: HTMLElement | null = null
    function cancel() {
      if (busy.value) return
      if (stale.value) {
        emit('reload', () => copy.changed)
        return
      }
      selected.value = undefined
      comment.value = error.value = ''
      nextTick(() => trigger?.focus())
    }
    async function accept() {
      if (!selected.value || busy.value || stale.value || signal.aborted) return
      busy.value = true
      error.value = ''
      try {
        const state = await submit({ outcome: selected.value, comment: comment.value.trim() || undefined })
        if (signal.aborted) return
        const help = selected.value === 'help'
        emit('reload', () => [help ? copy.helpAccepted : copy.replyAccepted,
          state === 'stopping' ? copy.stopping : state === 'reconciling' ? copy.reconciling : ''].filter(Boolean).join(locale.value === 'en' ? ' ' : ''))
      } catch (e) {
        if (signal.aborted) return
        if (denied(e)) emit('denied')
        else if (e instanceof ApiError && [409, 412, 428].includes(e.status)) {
          stale.value = true
          busy.value = false
          error.value = () => copy.stale
        } else {
          error.value = () => copy.retry
          busy.value = false
        }
      }
    }
    return () => {
      const t = p.ticket
      if (t.sourceKind !== 'builtin') return null
      const actions = choices().filter(([value]) => t.allowedActions.includes(value) &&
        !(value === 'help' && (t.control === 'awaiting_human' || t.control === 'manual_takeover')))
      const choice = actions.find(([value]) => value === selected.value)
      if (!actions.length && !t.closureReason) return null
      return h('section', { class: 'ds-panel stack' }, [
        h('h2', copy.acceptance),
        t.closureReason && h('strong', { expired: copy.expired, confirmed: copy.confirmed,
          manual: copy.manual, source: copy.closedAtSource }[t.closureReason]),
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
            stale.value ? h('p', comment.value) : h('fieldset', { disabled: busy.value }, [
              field(selected.value === 'help' ? copy.helpNote : copy.acceptanceNote, comment.value,
                v => { comment.value = v }, true),
            ]),
            error.value && h('p', { role: 'alert' }, error.value),
            h('div', { class: 'row' }, [
              button(stale.value ? copy.closeAndReload : common.cancel, cancel, false, busy.value),
              !stale.value && button(selected.value === 'help' ? copy.sendHelp : copy.sendAcceptance, accept, true, busy.value),
            ]),
            busy.value && h('p', { role: 'status' }, common.sending),
          ]),
        ]),
      ])
    }
  },
})

const result = { class: 'ds-panel stack', tabindex: -1, 'data-result': '' }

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
        detail.value = await publicDetail(read!, number.value)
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
      const { ticket: t, etag, messages } = data
      const shared = { request: read!, signal: scope!.signal, onDenied: revoke }
      const actions = { ...shared, ticket: t, etag, onReload: reload }
      return [
        h('section', result, [
          h('h2', t.displayKey + ' · ' + t.summary),
          ...ticketProgress(t),
        ]),
        nextStep(t),
        h('details', { class: 'ds-panel' }, [h('summary', copy.timeline), ...timeline(t)]),
        h('section', { class: 'ds-panel stack' }, [
          h('h2', copy.originalReport), h('strong', t.original.summary), h('p', t.original.description),
          t.original.steps && h('p', copy.steps(t.original.steps)),
          t.original.expectedResult && h('p', copy.expected(t.original.expectedResult)),
          t.original.impact && h('p', copy.impact(t.original.impact)),
          t.attachmentCount !== 0 && h(Album, { ...shared, ticketId: t.ticketId }),
        ]),
        publishedSummary(t),
        h(Thread, { ...actions, messages, team: false }),
        h(Acceptance, actions),
      ]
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
