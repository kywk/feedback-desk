import { defineComponent, h, nextTick, onMounted, onBeforeUnmount, ref, shallowRef, type PropType, type VNodeChild } from 'vue'
import { ApiError, type Schema } from './api.ts'
import { CaseLinks } from './cases.ts'
import { KnowledgeLinks } from './knowledge.ts'
import { canReconcile, useBoard } from './board.ts'
import { Thread } from './thread.ts'
import { Delivery } from './work-delivery.ts'
import { Acceptance, PublicProgress } from './intake.ts'
import { Album } from './album.ts'
import { Human } from './human.ts'
import { Review } from './review.ts'
import { Repair } from './repair.ts'
import { Analysis } from './analysis.ts'
import { riskWarning } from './analysis-evidence.ts'
import { button, nextStep, publishedSummary, ticketProgress, timeline } from './controls.ts'
import { facts, iconButton, tabList, viewSwitch, type Tab } from './layout.ts'
import { sources, unread } from './ticket-view.ts'
import { markRead, readDetail, readWorkbench, restrictActions } from './desk-data.ts'
import type { PageContext } from './views.ts'

const capabilities = {
  report: '報案', sync: '同步', comment: '留言', assign: '指派', takeover: '接手', analyze: '分析',
  investigate: '調查', repair: '修復', test: '測試', push: '推送', merge_request: '提出合併請求', manage_sources: '管理來源',
}

type Section = 'case' | 'analysis' | 'links'
const sections: Tab<Section>[] = [
  { key: 'case', label: '案件與對話', icon: 'chat' },
  { key: 'analysis', label: 'AI 分析與修復', icon: 'spark' },
  { key: 'links', label: '關聯與知識', icon: 'link' },
]

export const Detail = defineComponent({
  props: {
    ctx: { type: Object as PropType<PageContext>, required: true },
    ticketId: { type: String, required: true },
    mode: { type: String as PropType<'詳情' | '面板' | '單頁'>, required: true },
  },
  emits: ['back', 'switch', 'read', 'changed', 'denied', 'locked'],
  setup(p, { emit }) {
    const controller = new AbortController()
    const lifetime = AbortSignal.any([controller.signal, p.ctx.signal])
    let cycle = new AbortController()
    const analysis = shallowRef<Schema['AnalysisAnalysis']>()
    const workbench = shallowRef<Schema['Workbench']>()
    const result = shallowRef<Awaited<ReturnType<typeof readDetail>>>()
    const error = ref('')
    const loading = ref(false)
    const section = ref<Section>('case')
    const editing = ref('')
    function edit(name: string, active: boolean) {
      if (!active && editing.value !== name) return
      editing.value = active ? name : ''
      emit('locked', active)
    }
    const narrow = matchMedia('(max-width: 960px)')
    const collapsed = ref(narrow.matches)
    const resize = () => { collapsed.value = narrow.matches }
    const team = p.ctx.page !== 'reports' && p.ctx.workspace.roles.some(role =>
      role === 'developer' || role === 'reviewer' || role === 'viewer')
    const operator = team && p.ctx.workspace.roles.some(role => role === 'developer' || role === 'reviewer')
    const notice = ref('')
    const heading = ref<HTMLElement>()
    function clear() {
      cycle.abort()
      result.value = workbench.value = analysis.value = undefined
      notice.value = ''
      edit(editing.value, false)
    }
    lifetime.addEventListener('abort', clear, { once: true })
    function denied() {
      clear()
      emit('denied')
      error.value = '無法存取此工單或權限已變更，已清除內容。'
    }

    async function load(message = '') {
      if (loading.value || lifetime.aborted) return
      loading.value = true
      error.value = ''
      clear()
      cycle = new AbortController()
      const signal = cycle.signal
      reconciliation = useBoard(p.ctx, async () => {
        emit('changed')
        await load(reconciliation.notice.value)
      }, denied, signal)
      // Capabilities do not depend on the conversation, so read both at once.
      let ability: ReturnType<typeof readWorkbench> | undefined
      const known = (ticket: Schema['TicketDetail']) => {
        if (!operator || ticket.sourceKind !== 'builtin') return
        ability = readWorkbench(p.ctx, signal)
        ability.catch(() => {})
      }
      try {
        let data = await readDetail(p.ctx, p.ticketId, signal, known)
        signal.throwIfAborted()
        const { ticket, etag } = data
        if (!('publicProgress' in ticket) && ticket.unread) {
          // Show the conversation before marking it read. The read position
          // changes the ticket ETag, so delay editors until the fresh read.
          result.value = data
          await nextTick()
          signal.throwIfAborted()
          await markRead(p.ctx, ticket, etag, signal)
          signal.throwIfAborted()
          emit('read', ticket)
          data = await readDetail(p.ctx, p.ticketId, signal)
          signal.throwIfAborted()
        }
        if (ability && !('publicProgress' in data.ticket)) {
          const current = await ability
          signal.throwIfAborted()
          workbench.value = current
          data.ticket = restrictActions(data.ticket, current)
        }
        result.value = data
        notice.value = message
      } catch (e) {
        if (signal.aborted) return
        if (e instanceof ApiError && [401, 403, 404].includes(e.status)) return denied()
        clear()
        error.value = e instanceof ApiError && e.status === 412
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
    onBeforeUnmount(() => {
      controller.abort()
      narrow.removeEventListener('change', resize)
    })

    let reconciliation: ReturnType<typeof useBoard>

    function body(t: Schema['TicketDetail'] | Schema['PublicTicket']) {
      const signal = cycle.signal
      if ('publicProgress' in t) return h(PublicProgress, { ticket: t, request: p.ctx.request,
        etag: result.value!.etag, messages: result.value!.messages, signal, onDenied: denied, onReload: reload })
      const base = { ticket: t, etag: result.value!.etag,
        signal, onReload: (message?: string) => { if (!signal.aborted) reload(message) },
        onDenied: () => { if (!signal.aborted) denied() } }
      const shared = { ...base, request: p.ctx.request }
      const tools = { ...base, ctx: p.ctx, workbench: workbench.value! }
      const locked = (name: string) => !!editing.value && editing.value !== name
      const editor = (name: string) => (active: boolean) => { if (!signal.aborted) edit(name, active) }
      const developer = p.ctx.workspace.roles.includes('developer')
      const original = t.original
      const external = t.sourceKind !== 'builtin'
      const links = { ctx: p.ctx, ticket: t, onDenied: base.onDenied, onChanged: () => base.onReload() }
      const manual = t.workflowVersionId && workbench.value?.aiConfigured === false && !t.tasks.length && !t.review
      const analyzed = team && !manual && !loading.value && (!external || (t.progress === 'manual' && t.control === 'active'
        && ['open', 'reopened'].includes(t.sourceState)))
      // External tickets show the triage risk as text and carry no approval warning.
      const warning = analyzed && !external ? riskWarning(analysis.value) : undefined
      const available = !team ? [] : sections.filter(({ key }) => key !== 'analysis' || loading.value || analyzed)
        .map(item => item.key === 'analysis' && warning ? { ...item, alert: '高風險' } : item)
      const current = available.some(({ key }) => key === section.value) ? section.value : 'case'
      // Every section stays mounted, so switching never discards an editor.
      const pane = (key: Section, children: VNodeChild[]) => h('div', {
        key, id: 'case-panel-' + key, class: 'stack', hidden: current !== key,
        ...(available.length ? { role: 'tabpanel', 'aria-labelledby': 'case-tab-' + key } : {}),
      }, children)
      return [
        h('header', { class: 'stack detail-head' }, [
          h('h2', { ref: heading, tabindex: -1 }, [t.unread && unread(), t.displayKey + ' · ' + t.summary]),
          ...ticketProgress(t),
        ]),
        nextStep(t, warning),
        available.length > 0 && tabList('case', '案件內容', available, current, key => { section.value = key }, true),
        pane('case', [
          team && !loading.value && t.workItems && t.delivery && h('div', { inert: locked('delivery') }, [
            h(Delivery, { ...base, ctx: p.ctx, onEditing: editor('delivery') }),
          ]),
          workbench.value && h('div', { class: 'stack' }, [
            h('p', '可用能力 · ' + (workbench.value.capabilities.map(c => capabilities[c]).join('、') || '目前無可用操作')),
            h('div', { inert: locked('review') }, [h(Review, { ...tools, onEditing: editor('review') })]),
            h('div', { inert: locked('human') }, [h(Human, { ...tools, onEditing: editor('human') })]),
          ]),
          h('div', { class: 'ds-detail' }, [
            h('div', { class: 'stack', inert: !!editing.value }, [
              h('section', { class: 'ds-panel stack' }, [
                h('h2', external ? sources[t.sourceKind] + ' 原單' : '報案原文'),
                external && h('p', '來源版本 ' + t.sourceRevision + ' · 結案與重開請至來源系統操作。'),
                external && !loading.value && canReconcile(p.ctx, t) && reconciliation.card(t, false).control,
                external && !loading.value && reconciliation.externalTakeover(t),
                reconciliation.drawer(),
                h('strong', original.summary), h('p', original.description),
                original.steps && h('p', '重現步驟 · ' + original.steps),
                original.expectedResult && h('p', '預期結果 · ' + original.expectedResult),
                original.impact && h('p', '影響範圍 · ' + original.impact),
                !loading.value && t.attachmentCount !== 0 && h(Album, { ctx: p.ctx, ticketId: t.ticketId, onDenied: shared.onDenied }),
              ]),
              publishedSummary(t),
              t.currentReport && h('section', { class: 'ds-panel stack' }, [
                h('h2', '最新報案內容'), h('strong', t.currentReport.summary), h('p', t.currentReport.description),
              ]),
              h(Thread, { ...shared, key: loading.value ? 'pending' : shared.etag,
                developer, comments: p.ctx.desk?.comments, messages: result.value!.messages, team, pending: loading.value }),
              !loading.value && (p.ctx.page === 'reports' || t.allowedActions.some(a => a === 'resolved' || a === 'unresolved' || a === 'help')) && h(Acceptance, shared),
            ]),
            h('details', { class: 'ds-panel progress', open: !collapsed.value && p.mode !== '面板' }, [
              h('summary', '處理進度與責任'),
              facts([
                ['負責人', t.assigneeId || '尚未指派'],
                ['來源', sources[t.sourceKind] + (t.source ? ' · ' + t.source.externalId : '')],
              ]),
              ...timeline(t),
            ]),
          ]),
        ]),
        analyzed && pane('analysis', [
          h('div', { class: 'ds-panel stack' }, [
            h('div', { inert: locked('analysis') }, [
              h(Analysis, { ...shared, key: shared.etag, developer, onEditing: editor('analysis'),
                onLoaded: (data?: Schema['AnalysisAnalysis']) => { if (!signal.aborted) analysis.value = data } }),
            ]),
            developer && analysis.value && workbench.value && h('div', { inert: locked('repair') }, [
              h(Repair, { ...tools, analysis: analysis.value, onEditing: editor('repair') }),
            ]),
          ]),
        ]),
        team && !loading.value && pane('links', [
          h('div', { class: 'stack', inert: !!editing.value }, [
            developer && h(CaseLinks, links), h(KnowledgeLinks, links),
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
          h('div', { class: 'ds-toolbar' }, [
            button('返回清單', () => emit('back'), false, !!editing.value),
            h('div', { class: 'ds-toolbar-end' }, [
              viewSwitch('檢視方式', (['詳情', '面板', '單頁'] as const).map(key => ({ key, label: key })), p.mode,
                mode => emit('switch', mode), !!editing.value),
              iconButton('refresh', '重新讀取', () => { if (!editing.value) load() }, loading.value || !!editing.value),
            ]),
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
