import { defineComponent, h, nextTick, onUnmounted, ref, shallowRef, type PropType } from 'vue'
import { acceptanceSender, ApiError, id, publicDetail, reportSender, ticketRequest, uuid, type Schema, type WorkspaceRequest } from './api.ts'
import { ReportForm, button, field, origins, time } from './controls.ts'
import { publicStages } from './ticket-view.ts'
import { Thread } from './thread.ts'
import { Album } from './album.ts'
import { uploadFiles } from './upload.ts'
import { UploadPicker } from './upload-picker.ts'
import mark from '../brand/mark.svg'

export type { WorkspaceRequest } from './api.ts'

type Outcome = Schema['AcceptanceInput']['outcome']
const choices: [Outcome, string, string][] = [
  ['resolved', '確認解決', '送出後記錄驗收，正式結案依原單來源。'],
  ['unresolved', '尚未解決', '團隊會沿用原單繼續處理。'],
  ['help', '需要真人協助', '將停止整單自動處理並通知團隊接手。執行中的 AI 任務仍須等待停止確認。'],
]
const denied = (e: unknown) => e instanceof ApiError && [401, 403, 404].includes(e.status)
const retry = '未能確認結果，請稍後以相同內容重試。'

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
        const message = selected.value === 'help' ? '人工協助請求已受理。' : '驗收回覆已受理。'
        emit('reload', message + (state === 'stopping' ? 'AI 停止中。' : state === 'reconciling' ? '等待對帳。' : ''))
      } catch (e) {
        if (signal.aborted) return
        if (denied(e)) emit('denied')
        else emit('reload', e instanceof ApiError && [409, 412, 428].includes(e.status)
          ? '案件已更新，請核對最新內容。' : '驗收結果未確認，請先查核原單及收據，勿重送。')
      }
    }
    return () => {
      const t = p.ticket
      const projected = 'publicProgress' in t
      const allowed = projected ? t.publicProgress.allowedActions : t.allowedActions
      const closure = projected ? undefined : t.closureReason
      const actions = choices.filter(([value]) => allowed.includes(value) &&
        !(value === 'help' && !projected && (t.control === 'awaiting_human' || t.control === 'manual_takeover')))
      const choice = actions.find(([value]) => value === selected.value)
      if (!actions.length && !closure) return null
      return h('section', { class: 'ds-panel stack' }, [
        h('h2', '報案驗收與人工協助'),
        closure && h('strong', { expired: '逾期結案，尚未確認解決', confirmed: '已確認解決',
          manual: '人工結案', source: '來源已結案' }[closure]),
        actions.length > 0 && h('div', { class: 'row' }, actions.map(([value, label]) =>
          h('button', { type: 'button', disabled: busy.value, 'aria-pressed': selected.value === value,
            onClick: (e: Event) => { trigger = e?.currentTarget as HTMLElement | null; selected.value = value } }, label))),
        choice && h('dialog', {
          class: 'thread-editor', 'aria-label': '確認報案操作',
          onVnodeMounted: node => (node.el as HTMLDialogElement).showModal(),
          onCancel(e: Event) { e.preventDefault(); cancel() },
        }, [
          h('div', { class: 'stack' }, [
            h('h2', t.displayKey + ' · ' + choice[1]),
            h('strong', choice[2]),
            h('fieldset', { disabled: busy.value }, [
              projected && selected.value === 'unresolved' && t.publicProgress.results.length > 0 && [
                h('p', '選取要退回的公開成果。未選取時退回整單。'),
                ...t.publicProgress.results.map(r => h('label', { class: 'ds-check' }, [
                  h('input', { type: 'checkbox', checked: returned.value.includes(r.publicId), onChange(e: Event) {
                    returned.value = (e.target as HTMLInputElement).checked ? [...returned.value, r.publicId]
                      : returned.value.filter(k => k !== r.publicId)
                  } }), r.summary.text,
                ])),
              ],
              field(returned.value.length ? '局部退回理由（必填）' : selected.value === 'help' ? '協助說明（選填）' : '驗收說明（選填）', comment.value,
                v => { comment.value = v }, true),
            ]),
            h('div', { class: 'row' }, [
              button('取消', cancel, false, busy.value),
              button(selected.value === 'help' ? '送出人工請求' : '送出驗收', accept, true, busy.value || (!!returned.value.length && !comment.value.trim())),
            ]),
            busy.value && h('p', { role: 'status' }, '送出中…'),
          ]),
        ]),
      ])
    }
  },
})

const result = { class: 'ds-panel stack', tabindex: -1, 'data-result': '' }
const noAccess = '服務尚未開放，或您無權存取。請確認工作區、案件與憑證。'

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
      const actions = { ...shared, ticket: t, etag: p.etag, onReload: (message?: string) => emit('reload', message) }
      return [
        h('section', result, [
          h('h2', t.displayKey + ' · ' + publicStages[progress.stage]), h('small', time(t.updatedAt)),
          progress.approvedSummary && [h('h3', '核准摘要'), text(progress.approvedSummary)],
          !!progress.questions.length && [h('h3', '待回答問題'), ...progress.questions.map(text)],
          !!progress.results.length && [h('h3', '公開成果'), ...progress.results.map(r => text(r.summary))],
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
    const error = ref('')
    const notice = ref('')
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
      error.value = noAccess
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
          error.value = '請檢查輸入內容、附件格式與大小後再試。'
        } else error.value = retry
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
    function reload(message = '') {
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
        busy.value && h('p', { role: 'status' }, '正在確認，請稍候…'),
        r ? h('section', result, [
          h('h2', '已受理 · ' + r.displayKey), h('p', '案件 ID · ' + r.ticketId),
          'ticketToken' in r ? [
            h('p', '請先保存工作區、案件 ID 與限單憑證。離開收據後，憑證不再顯示。'),
            h('code', r.ticketToken),
            h('small', '有效至 ' + time(r.expiresAt)),
            button('追蹤案件', () => track(r.ticketId, r.ticketToken), true),
          ] : p.track ? button('追蹤案件', () => p.track!(r.ticketId), true)
            : h('p', '這是重送收據，請使用首次取得的限單憑證查詢。'),
          button('再報一單', reset),
        ]) : read ? [
          h('div', { class: 'row' }, [button('重新讀取', () => reload(), false, busy.value), button('結束查詢', reset, false, busy.value)]),
          tracking(),
        ] : p.lookup ? h('form', { class: 'ds-panel stack', onSubmit: lookup }, [
          field('案件 ID', number.value, v => { number.value = v }),
          h('label', ['限單憑證', h('input', { type: 'password', name: 'credential', autocomplete: 'off', required: true })]),
          h('button', { class: 'primary', disabled: busy.value || !uuid.test(number.value.trim()) }, '查詢進度'),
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
      h('div', { class: 'row' }, [
        h('img', { src: mark, width: 32, alt: '' }), h('strong', 'Airedale'), h('div', { class: 'grow' }),
        h('a', { href: '#/login' }, '登入'),
      ]),
      h('h1', { tabindex: -1 }, p.lookup ? '限單查詢' : '公開報案'),
      p.space ? [
        h('p', '工作區 · ' + p.space),
        p.product && h('p', '產品 · ' + p.product),
        h(Intake, { space: p.space, product: p.product, lookup: p.lookup }),
      ] : h('form', { class: 'ds-panel stack', onSubmit(e: Event) {
        e.preventDefault()
        if (uuid.test(value.value.trim())) location.hash += '/' + value.value.trim()
      } }, [
        field('工作區 ID', value.value, v => { value.value = v }),
        h('button', { class: 'primary', disabled: !uuid.test(value.value.trim()) }, '繼續'),
      ]),
      h('a', { href: '#/' + (p.lookup ? 'public' : 'lookup') + (p.space ? '/' + p.space : '') },
        p.lookup ? '公開報案' : '限單查詢'),
    ])
  },
})
