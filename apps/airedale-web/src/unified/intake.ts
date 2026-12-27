import { defineComponent, h, nextTick, onUnmounted, ref, shallowRef, type PropType } from 'vue'
import { acceptanceSender, ApiError, id, publicDetail, reportSender, ticketRequest, uuid, type Schema, type WorkspaceRequest } from './api.ts'
import { button, field, ReportForm, status, taskLabels } from './controls.ts'
import { Thread } from './thread.ts'
import { Album } from './album.ts'
import { uploadFiles } from './upload.ts'
import { UploadPicker } from './upload-picker.ts'
import mark from '../brand/mark.svg'

export type { WorkspaceRequest } from './api.ts'

type Outcome = Schema['AcceptanceInput']['outcome']
const choices: [Outcome, string, string][] = [
  ['resolved', '確認解決', '送出後會結案。'],
  ['unresolved', '尚未解決', '團隊會沿用原單繼續處理。'],
  ['help', '需要協助', '暫停自動處理，交由真人協助。'],
]
const denied = (e: unknown) => e instanceof ApiError && [401, 403, 404].includes(e.status)
const retry = '未能確認結果，請稍後以相同內容重試。'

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
    const comment = ref('')
    const busy = ref(false)
    const error = ref('')
    async function accept() {
      if (!selected.value || busy.value || signal.aborted) return
      busy.value = true
      error.value = ''
      try {
        await submit({ outcome: selected.value, comment: comment.value.trim() || undefined })
        if (!signal.aborted) emit('reload', '驗收回覆已受理。')
      } catch (e) {
        if (signal.aborted) return
        if (denied(e)) emit('denied')
        else if (e instanceof ApiError && [409, 412, 428].includes(e.status)) emit('reload', '案件已更新，請確認最新內容後再操作。')
        else {
          error.value = retry
          busy.value = false
        }
      }
    }
    return () => {
      const t = p.ticket
      if (t.sourceKind !== 'builtin') return null
      const actions = choices.filter(([value]) => t.allowedActions.includes(value))
      if (!actions.length && !t.closureReason) return null
      return h('section', { class: 'panel stack' }, [
        h('h2', '報案驗收'),
        t.closureReason && h('strong', { expired: '逾期結案，尚未確認解決', confirmed: '已確認解決',
          manual: '人工結案', source: '來源已結案' }[t.closureReason]),
        actions.length > 0 && h('div', { class: 'row' }, actions.map(([value, label]) =>
          h('button', { type: 'button', disabled: busy.value, 'aria-pressed': selected.value === value,
            onClick: () => { selected.value = value } }, label))),
        selected.value && h('div', { class: 'stack', inert: busy.value }, [
          h('strong', choices.find(([value]) => value === selected.value)![2]),
          field('驗收說明（選填）', comment.value, v => { comment.value = v }, true),
          button('送出驗收', accept, true, busy.value),
        ]),
        busy.value && h('p', { role: 'status' }, '正在送出驗收…'),
        error.value && h('p', { role: 'alert' }, error.value),
      ])
    }
  },
})

const origins = { human: '人工回覆', ai_generated: 'AI 產生', ai_confirmed: 'AI 草擬・人工確認', ai_assisted: 'AI 輔助編輯' }
const result = { class: 'panel stack', tabindex: -1, 'data-result': '' }
const noAccess = '服務尚未開放，或您無權存取。請確認工作區、案件與憑證。'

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
          h('div', { class: 'row' }, [
            h('strong', status(t)), ...t.tasks.map(a => h('span', { class: 'tag' },
              a.state === 'running' && !(a.executionConfirmed && a.startedAt) ? '◇ 待確認執行' : taskLabels[a.state])),
          ]),
          h('div', '等待對象 · ' + { reporter: '報案人', team: '處理團隊', reviewer: '審查人', worker: 'AI Worker', none: '無' }[t.waitingFor]),
          h('strong', '下一步 · ' + t.nextStep),
          h('details', [h('summary', '處理時間軸'), ...t.timeline.map(item =>
            h('article', [h('small', new Date(item.at).toLocaleString('zh-TW') + ' · ' + origins[item.origin]), h('p', item.text)]))]),
        ]),
        h('section', { class: 'panel stack' }, [
          h('h2', '報案原文'), h('strong', t.original.summary), h('p', t.original.description),
          t.original.steps && h('p', '重現步驟 · ' + t.original.steps),
          t.original.expectedResult && h('p', '預期結果 · ' + t.original.expectedResult),
          t.original.impact && h('p', '影響範圍 · ' + t.original.impact),
          t.attachmentCount !== 0 && h(Album, { ...shared, ticketId: t.ticketId }),
        ]),
        t.publishedSummary && h('section', { class: 'panel stack' }, [
          h('h2', '已發布摘要'), h('small', origins[t.publishedSummary.origin]), h('p', t.publishedSummary.text),
        ]),
        h(Thread, { ...actions, messages, team: false }),
        h(Acceptance, actions),
      ]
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
            h('small', '有效至 ' + new Date(r.expiresAt).toLocaleString('zh-TW')),
            button('追蹤案件', () => track(r.ticketId, r.ticketToken), true),
          ] : p.track ? button('追蹤案件', () => p.track!(r.ticketId), true)
            : h('p', '這是重送收據，請使用首次取得的限單憑證查詢。'),
          button('再報一單', reset),
        ]) : read ? [
          h('div', { class: 'row' }, [button('重新讀取', () => reload(), false, busy.value), button('結束查詢', reset, false, busy.value)]),
          tracking(),
        ] : p.lookup ? h('form', { class: 'panel stack', onSubmit: lookup }, [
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
      ] : h('form', { class: 'panel stack', onSubmit(e: Event) {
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
