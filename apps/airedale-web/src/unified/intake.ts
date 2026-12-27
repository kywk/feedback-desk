import { defineComponent, h, nextTick, onUnmounted, ref, shallowRef, type PropType } from 'vue'
import { ApiError, id, request, uuid, type Options, type Schema } from './api.ts'
import { button, field, ReportForm, status } from './controls.ts'
import mark from '../brand/mark.svg'

export type WorkspaceRequest = <T>(path: string, options?: Options) => Promise<{ data: T; etag: string }>

export const Intake = defineComponent({
  props: {
    space: { type: String, required: true },
    product: String,
    lookup: Boolean,
    authorized: Function as PropType<WorkspaceRequest>,
  },
  setup(p) {
    const controller = new AbortController()
    const { signal } = controller
    onUnmounted(() => controller.abort())
    const busy = ref(false)
    const error = ref('')
    const number = ref('')
    const receipt = shallowRef<Schema['PublicTicketReceipt']>()
    const ticket = shallowRef<Schema['TicketDetail']>()
    const root = '/workspaces/' + id(p.space)
    let attempt: { payload: string; key: string; grant?: string } | undefined

    async function run(action: () => Promise<void>) {
      if (busy.value) return
      busy.value = true
      error.value = ''
      try {
        await action()
      } catch (e) {
        if (signal.aborted) return
        if (e instanceof ApiError && [401, 403, 404].includes(e.status)) {
          attempt = undefined
          error.value = '服務尚未開放，或您無權存取。請確認工作區、案件與憑證。'
        } else error.value = '未能確認結果，請稍後重試。'
      } finally {
        busy.value = false
        await nextTick()
        if (!signal.aborted) document.querySelector<HTMLElement>('[data-result]')?.focus()
      }
    }
    function send(report: Schema['DirectReport']) {
      const body = p.product ? { ...report, productId: id(p.product) } : report
      return run(async () => {
        const payload = JSON.stringify(body)
        if (attempt?.payload !== payload) attempt = { payload, key: crypto.randomUUID() }
        const options = { method: 'POST', body, expected: 202, key: attempt.key } as const
        if (p.authorized) {
          receipt.value = (await p.authorized<Schema['TicketReceipt']>('/tickets', options)).data
        } else {
          attempt.grant ??= (await request<Schema['ReportingCredential']>(signal, root + '/public/sessions',
            { method: 'POST' })).data.accessToken
          if (!attempt.grant) throw new ApiError(403)
          receipt.value = (await request<Schema['PublicTicketReceipt']>(signal, root + '/public/tickets',
            { ...options, token: attempt.grant })).data
        }
        attempt = undefined
      })
    }
    function lookup(e: Event) {
      e.preventDefault()
      const input = (e.currentTarget as HTMLFormElement).elements.namedItem('credential') as HTMLInputElement
      const token = input.value.trim()
      input.value = ''
      if (!token) return
      run(async () => {
        const ticketId = id(number.value.trim())
        const { data } = await request<Schema['TicketDetail']>(signal, root + '/tickets/' + ticketId, { token })
        if (data.ticketId !== ticketId || data.sourceKind !== 'builtin') throw new ApiError(403)
        ticket.value = data
      })
    }
    return () => {
      const r = receipt.value
      const t = ticket.value
      const result = { class: 'panel stack', tabindex: -1, 'data-result': '' }
      return h('div', { class: 'stack narrow' }, [
        error.value && h('p', { ...result, role: 'alert' }, error.value),
        busy.value && h('p', { role: 'status' }, '正在確認，請稍候…'),
        r ? h('section', result, [
          h('h2', '已受理 · ' + r.displayKey), h('p', '案件 ID · ' + r.ticketId),
          'ticketToken' in r && h('p', '請立即保存限單憑證，離開後不再顯示。\n' + r.ticketToken),
          button('再報一單', () => { receipt.value = undefined }),
        ]) : t ? h('section', result, [
          h('h2', t.displayKey + ' · ' + t.summary), h('strong', status(t)),
          h('p', t.nextStep), h('p', t.original.description),
          button('結束查詢', () => { ticket.value = undefined; number.value = '' }),
        ]) : p.lookup ? h('form', { class: 'panel stack', onSubmit: lookup }, [
          field('案件 ID', number.value, v => { number.value = v }),
          h('label', ['限單憑證', h('input', { type: 'password', name: 'credential', autocomplete: 'off', required: true })]),
          h('button', { class: 'primary', disabled: busy.value || !uuid.test(number.value.trim()) }, '查詢進度'),
        ]) : h(ReportForm, { send, busy: busy.value }),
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
