import { defineComponent, h, nextTick, onMounted, onUnmounted, ref, shallowRef, type PropType } from 'vue'
import { ApiError, type Schema } from './api.ts'
import { Thread } from './thread.ts'
import { Acceptance } from './intake.ts'
import { Album } from './album.ts'
import { Analysis } from './analysis.ts'
import { button, nextStep, publishedSummary, ticketProgress, timeline } from './controls.ts'
import { markRead, readDetail } from './desk-data.ts'
import type { PageContext } from './views.ts'

export const sources = { builtin: '內建', jira: 'Jira', gitlab: 'GitLab' }
export const time = (at: string) => new Date(at).toLocaleString('zh-TW')
export const unread = () => h('span', { role: 'img', 'aria-label': '未讀', class: 'unread' }, '● ')

export const Detail = defineComponent({
  props: {
    ctx: { type: Object as PropType<PageContext>, required: true },
    ticketId: { type: String, required: true },
    mode: { type: String as PropType<'詳情' | '面板' | '單頁'>, required: true },
  },
  emits: ['back', 'switch', 'read', 'changed'],
  setup(p, { emit }) {
    const controller = new AbortController()
    const signal = AbortSignal.any([controller.signal, p.ctx.signal])
    const result = shallowRef<Awaited<ReturnType<typeof readDetail>>>()
    const error = ref('')
    const loading = ref(false)
    const editing = ref(false)
    const narrow = matchMedia('(width < 68rem)')
    const collapsed = ref(narrow.matches)
    const resize = () => { collapsed.value = narrow.matches }
    const team = p.ctx.page !== 'reports' && p.ctx.workspace.roles.some(role =>
      role === 'developer' || role === 'reviewer' || role === 'viewer')
    const notice = ref('')
    const heading = ref<HTMLElement>()
    const clear = () => { result.value = undefined; notice.value = ''; editing.value = false }
    signal.addEventListener('abort', clear, { once: true })
    function denied() {
      clear()
      error.value = '無法存取此工單，已清除內容。'
    }

    async function load(message = '') {
      if (loading.value || signal.aborted) return
      loading.value = true
      error.value = ''
      clear()
      try {
        let data = await readDetail(p.ctx, p.ticketId, signal)
        signal.throwIfAborted()
        const { ticket, etag } = data
        if (ticket.unread) {
          // Show the conversation before marking it read. The read position
          // changes the ticket ETag, so delay editors until the fresh read.
          result.value = data
          await nextTick()
          signal.throwIfAborted()
          await markRead(p.ctx, ticket, etag)
          signal.throwIfAborted()
          emit('read', ticket)
          data = await readDetail(p.ctx, p.ticketId, signal)
          signal.throwIfAborted()
        }
        result.value = data
        notice.value = message
      } catch (e) {
        clear()
        if (!signal.aborted) error.value = e instanceof ApiError && e.status === 412
          ? '案件已更新，請重新讀取。' : '無法讀取工單與對話，請重新讀取。'
      } finally {
        loading.value = false
        if (message) nextTick(() => heading.value?.focus())
      }
    }

    function reload(message = '已重新讀取案件，請確認最新狀態。') {
      emit('changed')
      load(message)
    }

    onMounted(() => {
      narrow.addEventListener('change', resize)
      load()
    })
    onUnmounted(() => {
      controller.abort()
      narrow.removeEventListener('change', resize)
    })

    function body(t: Schema['TicketDetail']) {
      const shared = { request: p.ctx.request, ticket: t, etag: result.value!.etag,
        signal, onReload: reload, onDenied: denied }
      const developer = p.ctx.workspace.roles.includes('developer')
      const original = t.original
      return [
        h('header', { class: 'stack detail-head' }, [
          h('h2', { ref: heading, tabindex: -1 }, [t.unread && unread(), t.displayKey + ' · ' + t.summary]),
          ...ticketProgress(t),
        ]),
        nextStep(t),
        h('div', { class: 'split' }, [
          h('div', { class: 'stack', inert: editing.value }, [
            h('section', { class: 'panel stack' }, [
              h('h2', '報案原文'), h('strong', original.summary), h('p', original.description),
              original.steps && h('p', '重現步驟 · ' + original.steps),
              original.expectedResult && h('p', '預期結果 · ' + original.expectedResult),
              original.impact && h('p', '影響範圍 · ' + original.impact),
              !loading.value && t.attachmentCount !== 0 && h(Album, { ctx: p.ctx, ticketId: t.ticketId, onDenied: denied }),
            ]),
            publishedSummary(t),
            t.currentReport && h('section', { class: 'panel stack' }, [
              h('h2', '最新報案內容'), h('strong', t.currentReport.summary), h('p', t.currentReport.description),
            ]),
            h(Thread, { ...shared, key: loading.value ? 'pending' : shared.etag,
              developer, messages: result.value!.messages, team, pending: loading.value }),
            !loading.value && p.ctx.page === 'reports' && h(Acceptance, shared),
          ]),
          h('details', { class: 'panel progress', open: !collapsed.value && p.mode !== '面板' }, [
            h('summary', '處理進度與責任'),
            h('div', { class: 'stack' }, [
              h('div', '負責人 · ' + (t.assigneeId || '尚未指派')),
              h('div', '來源 · ' + sources[t.sourceKind] + (t.source ? ' · ' + t.source.externalId : '')),
              team && !loading.value && h(Analysis, { ...shared, key: shared.etag, developer,
                onEditing: (value: boolean) => { editing.value = value } }),
              ...timeline(t),
            ]),
          ]),
        ]),
      ]
    }
    return () => {
      const single = p.mode === '單頁'
      return h(single ? 'section' : 'dialog', {
        onVnodeMounted: single ? undefined : node => (node.el as HTMLDialogElement).showModal(),
        class: ['ticket-detail', { floating: p.mode === '面板' }],
        'aria-label': '工單' + p.mode,
        onCancel(e: Event) { e.preventDefault(); if (!editing.value) emit('back') },
      }, [
        h('div', { class: 'stack' }, [
          h('div', { class: 'row' }, [
            button('返回清單', () => emit('back'), false, editing.value),
            ...['詳情', '面板', '單頁'].map(m => h('button', {
              disabled: editing.value, 'aria-pressed': m === p.mode, onClick: () => emit('switch', m),
            }, m)),
            button('重新讀取', () => { if (!editing.value) load() }, false, loading.value || editing.value),
          ]),
          loading.value && !result.value && h('p', { role: 'status' }, '讀取工單中…'),
          error.value && h('p', { role: 'alert', class: 'notice' }, error.value),
          notice.value && h('p', { role: 'status' }, notice.value),
          result.value && body(result.value.ticket),
        ]),
      ])
    }
  },
})
