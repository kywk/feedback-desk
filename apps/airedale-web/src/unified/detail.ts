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
import { capabilities, copy } from '../locales/detail.ts'
import { modes } from '../locales/desk.ts'
import { common } from '../locales/common.ts'
import { list, note, type Text } from '../locale.ts'


type Section = 'case' | 'analysis' | 'links'
const sections: Tab<Section>[] = [
  { key: 'case', get label() { return copy.case }, icon: 'chat' },
  { key: 'analysis', get label() { return copy.analysis }, icon: 'spark' },
  { key: 'links', get label() { return copy.links }, icon: 'link' },
]

export const Detail = defineComponent({
  props: {
    ctx: { type: Object as PropType<PageContext>, required: true },
    ticketId: { type: String, required: true },
    mode: { type: String as PropType<keyof typeof modes>, required: true },
  },
  emits: ['back', 'switch', 'read', 'changed', 'denied', 'locked'],
  setup(p, { emit }) {
    const controller = new AbortController()
    const lifetime = AbortSignal.any([controller.signal, p.ctx.signal])
    let cycle = new AbortController()
    const analysis = shallowRef<Schema['AnalysisAnalysis']>()
    const workbench = shallowRef<Schema['Workbench']>()
    const result = shallowRef<Awaited<ReturnType<typeof readDetail>>>()
    const error = note()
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
    const notice = note()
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
      error.value = () => copy.denied
    }

    async function load(message: Text = '') {
      if (loading.value || lifetime.aborted) return
      loading.value = true
      error.value = ''
      clear()
      cycle = new AbortController()
      const signal = cycle.signal
      reconciliation = useBoard(p.ctx, async () => {
        emit('changed')
        const { notice } = reconciliation
        await load(() => notice.value)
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
          ? () => copy.changed : () => copy.failed
      } finally {
        loading.value = false
        if (message) nextTick(() => heading.value?.focus())
      }
    }

    function reload(message: Text = () => copy.reloaded) {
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
        signal, onReload: (message?: Text) => { if (!signal.aborted) reload(message) },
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
        .map(item => item.key === 'analysis' && warning ? { ...item, alert: copy.highRisk } : item)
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
        available.length > 0 && tabList('case', copy.content, available, current, key => { section.value = key }, true),
        pane('case', [
          team && !loading.value && t.workItems && t.delivery && h('div', { inert: locked('delivery') }, [
            h(Delivery, { ...base, ctx: p.ctx, onEditing: editor('delivery') }),
          ]),
          workbench.value && h('div', { class: 'stack' }, [
            h('p', copy.abilities(list(workbench.value.capabilities.map(c => capabilities[c])) || copy.noAbilities)),
            h('div', { inert: locked('review') }, [h(Review, { ...tools, onEditing: editor('review') })]),
            h('div', { inert: locked('human') }, [h(Human, { ...tools, onEditing: editor('human') })]),
          ]),
          h('div', { class: 'ds-detail' }, [
            h('div', { class: 'stack', inert: !!editing.value }, [
              h('section', { class: 'ds-panel stack' }, [
                h('h2', external ? copy.original(sources[t.sourceKind]) : copy.originalReport),
                external && h('p', copy.sourceVersion(t.sourceRevision)),
                external && !loading.value && canReconcile(p.ctx, t) && reconciliation.card(t, false).control,
                external && !loading.value && reconciliation.externalTakeover(t),
                reconciliation.drawer(),
                h('strong', original.summary), h('p', original.description),
                original.steps && h('p', copy.steps(original.steps)),
                original.expectedResult && h('p', copy.expected(original.expectedResult)),
                original.impact && h('p', copy.impact(original.impact)),
                !loading.value && t.attachmentCount !== 0 && h(Album, { ctx: p.ctx, ticketId: t.ticketId, onDenied: shared.onDenied }),
              ]),
              publishedSummary(t),
              t.currentReport && h('section', { class: 'ds-panel stack' }, [
                h('h2', copy.current), h('strong', t.currentReport.summary), h('p', t.currentReport.description),
              ]),
              h(Thread, { ...shared, key: loading.value ? 'pending' : shared.etag,
                developer, comments: p.ctx.desk?.comments, messages: result.value!.messages, team, pending: loading.value }),
              !loading.value && (p.ctx.page === 'reports' || t.allowedActions.some(a => a === 'resolved' || a === 'unresolved' || a === 'help')) && h(Acceptance, shared),
            ]),
            h('details', { class: 'ds-panel progress', open: !collapsed.value && p.mode !== 'panel' }, [
              h('summary', copy.progress),
              facts([
                [copy.assignee, t.assigneeId || copy.unassigned],
                [common.source, sources[t.sourceKind] + (t.source ? ' · ' + t.source.externalId : '')],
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
      const single = p.mode === 'page'
      return h(single ? 'section' : 'dialog', {
        onVnodeMounted: single ? undefined : node => (node.el as HTMLDialogElement).showModal(),
        class: ['ticket-detail', { floating: p.mode === 'panel' }],
        'aria-label': copy.ticketView(modes[p.mode]),
        onCancel(e: Event) { e.preventDefault(); if (!editing.value) emit('back') },
      }, [
        h('div', { class: 'stack' }, [
          h('div', { class: 'ds-toolbar' }, [
            button(copy.backToList, () => emit('back'), false, !!editing.value),
            h('div', { class: 'ds-toolbar-end' }, [
              viewSwitch(copy.view, (['split', 'panel', 'page'] as const).map(key => ({ key, label: modes[key] })), p.mode,
                mode => emit('switch', mode), !!editing.value),
              iconButton('refresh', common.reload, () => { if (!editing.value) load() }, loading.value || !!editing.value),
            ]),
          ]),
          loading.value && !result.value && h('p', { role: 'status' }, copy.loading),
          error.value && h('p', { role: 'alert', class: 'notice' }, error.value),
          notice.value && h('p', { role: 'status' }, notice.value),
          result.value && body(result.value.ticket),
        ]),
      ])
    }
  },
})
