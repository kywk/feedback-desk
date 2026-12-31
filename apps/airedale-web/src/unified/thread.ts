import { defineComponent, h, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch, type PropType } from 'vue'
import { ApiError, id, uuid, type Schema } from './api.ts'
import type { WorkspaceRequest } from './intake.ts'
import { button, field, origins, time } from './controls.ts'
import { icon } from './icons.ts'
import { commentStatus, postExternal, draftBlocked, privateRows, permitted, prepare, type Command } from './thread-data.ts'
import { uploadFiles } from './upload.ts'
import { UploadPicker } from './upload-picker.ts'
import './detail-thread.css'
import { copy, impacts, labels } from '../locales/thread.ts'
import { common } from '../locales/common.ts'
import { note } from '../locale.ts'

const controls = ['claim', 'assign', 'takeover', 'handoff', 'request_confirmation', 'close', 'reopen', 'share'] as const

export const Thread = defineComponent({
  props: {
    ticket: { type: Object as PropType<Schema['TicketDetail'] | Schema['PublicTicket']>, required: true },
    messages: { type: Array as PropType<Schema['ReportingMessage'][]>, required: true },
    request: { type: Function as PropType<WorkspaceRequest>, required: true },
    signal: { type: Object as PropType<AbortSignal>, required: true },
    etag: { type: String, required: true },
    team: Boolean,
    pending: Boolean,
    developer: Boolean,
    comments: Object as PropType<Map<string, string>>,
  },
  emits: ['reload', 'denied'],
  setup(p, { emit }) {
    const local = new AbortController()
    const signal = AbortSignal.any([local.signal, p.signal])
    const ticket = p.ticket
    const projected = 'publicProgress' in ticket
    const team = !projected && p.team
    const match = p.etag
    const external = !projected && ticket.sourceKind !== 'builtin'
    const operation = ref(external ? p.comments?.get(ticket.ticketId) : undefined)
    const reconciling = ref(false)
    const status = note()
    const command = shallowRef<Command>()
    const saved = shallowRef<Schema['ReportingDraft'][]>([])
    const attachments = shallowRef(new Map<string, Schema['ReportingAttachment']>())
    const notes = shallowRef<Schema['ReportingHandoff'][]>([])
    const files = shallowRef<File[]>([])
    const retained = ref<string[]>([])
    const body = ref('')
    const assignee = ref('')
    const checked = ref(false)
    const busy = ref(false)
    const error = note()
    const draftError = note()
    const hidden = ref(signal.aborted)
    const retry = shallowRef<ReturnType<typeof prepare>>()
    let trigger: HTMLElement | null = null

    function clear() {
      command.value = undefined
      retry.value = undefined
      body.value = assignee.value = error.value = ''
      files.value = []
      retained.value = []
    }
    function hide() {
      hidden.value = true
      saved.value = []
      attachments.value = new Map()
      notes.value = []
      clear()
    }
    signal.addEventListener('abort', hide, { once: true })
    // The editor and private requests belong to a single detail snapshot.
    watch([() => p.ticket, () => p.etag, () => p.team, () => p.signal], () => local.abort(), { flush: 'sync' })
    onBeforeUnmount(() => local.abort())

    function failed(e: unknown, reading = false) {
      if (signal.aborted || hidden.value) return
      if (e instanceof ApiError && [401, 403, 404].includes(e.status)) {
        local.abort()
        p.comments?.delete(ticket.ticketId)
        emit('denied')
      } else if (!reading && e instanceof ApiError && [409, 412, 428].includes(e.status)) {
        local.abort()
        emit('reload', () => copy.changed)
      } else if (!reading && command.value) {
        if (e instanceof ApiError && e.status < 500) retry.value = undefined
        error.value = retry.value ? () => copy.uncertain : () => copy.notSent
      } else draftError.value = () => copy.teamFailed
    }
    async function observe(reconcile = false) {
      if (busy.value || !operation.value || signal.aborted || (reconcile && !p.developer)) return
      busy.value = true
      status.value = () => copy.checking
      reconciling.value = false
      try {
        const state = await commentStatus(p.request, ticket.ticketId, operation.value, signal, reconcile)
        if (signal.aborted) return
        if (state === 'recorded' || state === 'failed') {
          p.comments?.delete(ticket.ticketId)
          local.abort()
          emit('reload', state === 'recorded' ? () => copy.recorded : () => copy.commentFailed)
          return
        }
        reconciling.value = state === 'reconciling'
        status.value = () => copy.pending
      } catch (e) {
        status.value = () => copy.statusUnknown
        if (e instanceof ApiError && ([401, 403, 404].includes(e.status)
          || (reconcile && [409, 412, 428].includes(e.status)))) failed(e)
      } finally { busy.value = false }
    }

    onMounted(async () => {
      if (!p.pending && operation.value) return observe()
      if (p.pending || !team || ticket.sourceKind !== 'builtin' || hidden.value) return
      try {
        const read = <K extends 'drafts' | 'attachments' | 'handoffs'>(key: K) =>
          privateRows(p.request, ticket.ticketId, signal, key)
        const items = (await read('drafts')).filter(d => d.state === 'draft')
        if (hidden.value) return
        if (items.some(d => d.attachmentIds.length)) {
          const rows = await read('attachments')
          if (hidden.value) return
          attachments.value = new Map(rows.filter(a => a.visibility === 'internal' && a.draftId).map(a => [a.attachmentId, a]))
          if (items.some(d => d.attachmentIds.some(a => attachments.value.get(a)?.draftId !== d.draftId)))
            throw new ApiError(409)
        }
        saved.value = [...new Map(items.map(d => [d.draftId, d])).values()]
        if (p.developer) {
          const history = await read('handoffs')
          if (!hidden.value) notes.value = history
        }
      } catch (e) { failed(e, true) }
    })

    async function download(aid: string) {
      const file = attachments.value.get(aid)
      if (!file || busy.value) return
      busy.value = true
      try {
        const path = '/tickets/' + id(ticket.ticketId) + '/attachments/' + id(aid)
        const { data } = await p.request<Blob>(path, { download: true, signal })
        if (signal.aborted || hidden.value) return
        const link = document.createElement('a')
        link.href = URL.createObjectURL(data.slice(0, data.size, 'application/octet-stream'))
        link.download = file.name
        link.click()
        setTimeout(() => URL.revokeObjectURL(link.href), 1000)
      } catch (e) { failed(e, true) } finally { busy.value = false }
    }

    function open(cmd: Command) {
      if (busy.value || hidden.value || !can(cmd)) return
      trigger = document.activeElement as HTMLElement | null
      clear()
      command.value = cmd
      if (cmd.kind === 'edit') body.value = cmd.message.body
      if (cmd.kind === 'draft' && cmd.draft) {
        body.value = cmd.draft.body
        retained.value = [...cmd.draft.attachmentIds]
      }
      checked.value = cmd.kind === 'request_confirmation' && !projected && !!ticket.preventAutoClose
    }
    function cancel() {
      if (busy.value) return
      clear()
      nextTick(() => trigger?.focus())
    }
    const can = (cmd: Command) => !p.pending && !operation.value && permitted(ticket, team, cmd)
    function action(cmd: Command, label = labels[cmd.kind], primary = false) {
      return can(cmd) && button(label, () => open(cmd), primary, busy.value || !/^"[^"\s]+"$/.test(match))
    }
    async function submit(cmd: Command) {
      if (busy.value || signal.aborted || hidden.value || command.value !== cmd) return
      busy.value = true
      error.value = ''
      try {
        if (external) {
          const op = await postExternal(p.request, ticket, match, body.value, signal)
          if (signal.aborted) return
          operation.value = op
          p.comments?.set(ticket.ticketId, op)
          clear()
          busy.value = false
          await observe()
          return
        }
        if (!retry.value) {
          const added = files.value.length ? await uploadFiles(p.request, files.value, signal) : []
          signal.throwIfAborted()
          if (hidden.value) return
          retry.value = prepare(p.request, ticket, team, match, cmd, {
            body: body.value, attachmentIds: [...retained.value, ...added], assigneeId: assignee.value.trim(), checked: checked.value,
          }, signal)
        }
        const state = await retry.value()
        if (signal.aborted || hidden.value) return
        local.abort()
        emit('reload', state === 'stopping' ? () => copy.acceptedStopping : state === 'reconciling' ? () => copy.acceptedReconciling : () => copy.sent)
      } catch (e) {
        if ((external || projected || ticket.workflowVersionId) && !signal.aborted && (!(e instanceof ApiError) || e.status >= 500)) {
          local.abort()
          emit('reload', () => copy.checkOriginal)
        } else failed(e)
      } finally { busy.value = false }
    }

    function editor(cmd: Command) {
      const kind = cmd.kind
      const attach = ['reply', 'supplement', 'internal', 'draft'].includes(kind)
      const text = attach || ['edit', 'request_confirmation', 'handoff'].includes(kind)
      const assign = kind === 'assign' || kind === 'handoff'
      const internal = kind === 'draft' || kind === 'internal' || ('message' in cmd && cmd.message.visibility === 'internal')
      const audience = external ? copy.publicAtSource : internal ? copy.teamOnly : copy.publicHere
      const hint = kind in impacts ? impacts[kind as keyof typeof impacts] : audience
      const draft = 'draft' in cmd && cmd.draft
      const submitLabel = kind === 'draft' ? labels.draft : text ? copy.send(labels[kind]) : copy.confirm(labels[kind])
      const invalid = (text && !body.value.trim()) || (assign && !uuid.test(assignee.value.trim()))
      return h('dialog', {
        class: 'thread-editor', 'aria-label': labels[kind],
        onVnodeMounted: node => (node.el as HTMLDialogElement).showModal(),
        onCancel(e: Event) { e.preventDefault(); cancel() },
      }, [
        h('form', { class: 'stack', onSubmit(e: Event) {
          e.preventDefault()
          if (!invalid) submit(cmd)
        } }, [
          h('h2', labels[kind]), h('strong', ticket.displayKey + ' · ' + hint),
          draft && h('p', [
            copy.draftOrigin(origins[draft.origin]),
            kind === 'publish' && h('strong', copy.afterPublish(origins[draft.origin === 'ai_generated' ? 'ai_confirmed' : draft.origin])),
            kind === 'draft' && draft.origin === 'ai_generated' && copy.editedNotice,
          ]),
          !projected && ['close', 'takeover', 'reopen'].includes(kind) && h('p',
            [ticket.summary, copy.round(ticket.round), ticket.nextStep].join(' · ')),
          h('fieldset', { class: 'stack', disabled: busy.value || !!retry.value }, [
            cmd.kind === 'withdraw' && [h('small', audience), h('p', cmd.message.body)],
            (cmd.kind === 'publish' || cmd.kind === 'discard') && [h('p', cmd.draft.body), ...cmd.draft.attachmentIds.map(aid => h('small', copy.attachment(attachments.value.get(aid)?.name)))],
            assign && field(copy.assigneeId, assignee.value, v => assignee.value = v),
            text && field(kind === 'handoff' ? copy.handoverNote : copy.body(labels[kind]), body.value, v => body.value = v, true),
            ...retained.value.map(aid => button(copy.removeOriginal(attachments.value.get(aid)?.name), () => {
              retained.value = retained.value.filter(v => v !== aid)
            })),
            !external && attach && h(UploadPicker, { files: files.value, disabled: busy.value || !!retry.value, onChange: (v: File[]) => files.value = v }),
            (kind === 'request_confirmation' || kind === 'share') && h('label', { class: 'row' }, [
              h('input', { type: 'checkbox', checked: checked.value, onChange: (e: Event) => checked.value = (e.target as HTMLInputElement).checked }),
              kind === 'share' ? copy.allowSharing : copy.keepOpen,
            ]),
          ]),
          error.value && h('p', { role: 'alert', class: 'notice' }, error.value),
          h('div', { class: 'row' }, [
            button(common.cancel, cancel, false, busy.value),
            h('button', { class: 'primary', disabled: busy.value || invalid },
              busy.value ? common.sending : retry.value ? copy.retry : submitLabel),
          ]),
        ]),
      ])
    }

    function conversation(visibility: 'public' | 'internal') {
      const visible = p.messages.filter(m => m.visibility === visibility)
      const items = [...new Map(visible.map(m => [m.commentId, m])).values()]
      const internal = visibility === 'internal'
      const waiting = !internal && (projected ? ticket.publicProgress.stage : ticket.progress) === 'waiting_input' && can({ kind: 'supplement' })
      return h('section', { class: ['ds-panel stack thread-section', { private: internal }] }, [
        h('h2', internal ? [icon('lock'), copy.internal] : copy.public),
        ...items.map(m => h('article', { class: 'stack', key: m.commentId }, [
          h('div', [h('strong', m.authorName), h('small', ' · ' + origins[m.origin] + ' · ' + time(m.occurredAt))]),
          h('p', m.body),
          !!m.attachmentIds?.length && h('small', copy.attachments(m.attachmentIds.length)),
          can({ kind: 'edit', message: m }) && h('div', { class: 'row' }, [
            action({ kind: 'edit', message: m }), action({ kind: 'withdraw', message: m }),
          ]),
        ])),
        !items.length && h('p', copy.empty),
        waiting && h('strong', copy.answerQuestion),
        h('div', { class: 'row' }, internal ? [action({ kind: 'internal' })] : [
          action({ kind: 'reply' }, labels.reply, !waiting), action({ kind: 'supplement' }, labels.supplement, waiting),
        ]),
      ])
    }

    return () => hidden.value ? null : [
      conversation('public'),
      external && operation.value && h('section', { class: 'ds-panel stack' }, [
        h('p', { role: 'status' }, status.value),
        h('small', copy.operation(operation.value)),
        button(copy.checkResult, () => observe(), false, busy.value),
        p.developer && reconciling.value && button(copy.reconcile, () => observe(true), false, busy.value),
      ]),
      !external && team && conversation('internal'),
      !p.pending && team && ticket.sourceKind === 'builtin' && h('section', { class: 'ds-panel stack thread-section private' }, [
        h('h2', [icon('lock'), copy.drafts]), h('small', copy.draftsHint),
        draftError.value && h('p', { role: 'alert' }, draftError.value),
        ...saved.value.map(draft => h('article', { key: draft.draftId, class: 'stack' }, [
          h('div', [h('strong', draft.authorName), h('small', ' · ' + origins[draft.origin] + ' · ' + time(draft.occurredAt))]),
          h('p', draft.body),
          draftBlocked(ticket, draft) && h('small', copy.draftBlocked),
          ...draft.attachmentIds.map(aid => button(copy.download(attachments.value.get(aid)?.name), () => download(aid), false, busy.value)),
          h('div', { class: 'row' }, [action({ kind: 'draft', draft }, copy.editDraft),
            action({ kind: 'publish', draft }), action({ kind: 'discard', draft })]),
        ])),
        action({ kind: 'draft' }, copy.newDraft),
      ]),
      team && notes.value.length > 0 && h('section', { class: 'ds-panel stack thread-section private' }, [
        h('h2', [icon('lock'), copy.handovers]),
        ...notes.value.map(note => h('article', { key: note.handoffId }, [
          h('strong', note.authorName + ' · ' + time(note.occurredAt)), h('p', note.body),
          note.scope && h('p', note.scope === 'item' ? copy.item : copy.whole),
          note.current && h('p', copy.visit(note.current.workItemId, note.current.visit.visitId)),
          note.decision && h('p', copy.decision(note.decision.decisionId, note.decision.round, note.decision.revision)),
          note.runId && h('p', copy.run(note.runId)),
          note.assigneeId && h('small', copy.handedTo(note.assigneeId)),
        ])),
      ]),
      team && controls.some(kind => can({ kind })) && h('section', { class: 'ds-panel stack thread-section' }, [
        h('h2', copy.manual), h('div', { class: 'row' }, controls.map(kind =>
          action({ kind }, kind === 'takeover' && ticket.workflowVersionId ? copy.takeoverAll : labels[kind]))),
      ]),
      command.value && editor(command.value),
    ]
  },
})
