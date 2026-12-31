import { defineComponent, h, onBeforeUnmount, onMounted, ref, shallowRef, watch, type PropType } from 'vue'
import type { operations } from '@airedale/airedale-client/unified'
import { ApiError, id, type Schema } from './api.ts'
import { badge, button, field, mark, status, ticketState } from './controls.ts'
import { readTicket } from './desk-data.ts'
import type { PageContext } from './views.ts'
import { copy } from '../locales/cases.ts'
import { common } from '../locales/common.ts'
import { note } from '../locale.ts'

type CasePage = operations['listCases']['responses'][200]['content']['application/json']
type Group = CasePage['items'][number]
type Create = operations['createCase']['requestBody']['content']['application/json']
type Receipt = operations['createCase']['responses'][202]['content']['application/json']
type TicketPage = operations['listTickets']['responses'][200]['content']['application/json']
type Ticket = import('./desk-data.ts').Row
type Resolution = Schema['ResolutionResolution']
const context = { type: Object as PropType<PageContext>, required: true } as const
function active(t: Ticket) {
  return t.control === 'active' && t.progress !== 'completed' &&
    (t.sourceState === 'open' || t.sourceState === 'reopened') &&
    !['cancelled', 'resolved', 'closed'].includes(t.status ?? '')
}

function groups(items: Group[], owner?: string) {
  for (const item of items) {
    id(item.caseId)
    if (!item.ticketIds.length || (owner && !item.ticketIds.includes(owner))) throw new ApiError(403)
    item.ticketIds.forEach(id)
  }
}

function useAccess(props: { ctx: PageContext; ticket?: Schema['TicketDetail'] }, reset: () => void, denied?: () => void) {
  const { ctx } = props
  const labels = ref<Record<string, string>>({})
  function clear() {
    labels.value = {}
    reset()
  }
  const controller = new AbortController()
  const signal = AbortSignal.any([ctx.signal, controller.signal])
  const busy = ref(false), error = note()
  signal.addEventListener('abort', clear, { once: true })
  onBeforeUnmount(() => controller.abort())
  watch(() => [props.ctx.signal, props.ctx.workspace.workspaceId, props.ctx.principal.userId,
    props.ctx.workspace.roles.includes('developer'), props.ctx.page, props.ticket] as const,
    (now, before) => {
      if (now.some((v, i) => v !== before[i])) controller.abort()
    }, { flush: 'sync' })

  async function run(task: () => Promise<void>) {
    if (busy.value || signal.aborted) return
    busy.value = true
    error.value = ''
    try {
      if (!ctx.workspace.roles.includes('developer') || ctx.page === 'reports') throw new ApiError(403)
      await task()
    } catch (e) {
      if (signal.aborted) return
      clear()
      const code = e instanceof ApiError ? e.status : 0
      if ([401, 403, 404].includes(code)) {
        error.value = () => copy.denied
        denied?.()
      } else {
        error.value = [409, 412, 428].includes(code)
          ? () => copy.changed
          : () => copy.uncertain
      }
    } finally {
      busy.value = false
    }
  }

  async function list(cursor = '') {
    const query = new URLSearchParams({ limit: '20' })
    if (cursor) query.set('cursor', cursor)
    const { data } = await ctx.request<CasePage>('/cases?' + query, { signal })
    signal.throwIfAborted()
    groups(data.items)
    labels.value = {}
    return data
  }
  function links(group: Group, current?: string) {
    function inspect(tid: string) {
      return run(async () => {
        const { ticket } = await readTicket(ctx, tid, signal)
        signal.throwIfAborted()
        labels.value[tid] = ticket.displayKey + ' · ' + ticket.summary + ' · ' + status(ticket)
      })
    }
    return h('div', { class: 'stack' }, [
      h('strong', copy.case(group.caseId)),
      ...group.ticketIds.map(tid => tid === current ? h('span', copy.thisTicket(tid))
        : h('div', { class: 'row', key: tid }, [
          button(copy.inspect(tid), () => inspect(tid)),
          labels.value[tid] && button(copy.open(labels.value[tid]), () => ctx.go('tickets', undefined, tid)),
        ])),
    ])
  }
  const reviewed = (group: Group) => group.ticketIds.every(tid => !!labels.value[tid])
  return { signal, busy, error, run, list, links, clear, reviewed }
}

export const Cases = defineComponent({
  props: { ctx: context },
  setup(props) {
    const { ctx } = props
    const page = shallowRef<CasePage>()
    const candidates = shallowRef<TicketPage>()
    const selected = ref<Ticket[]>([])
    const reason = ref(''), notice = note()
    function reset() {
      page.value = candidates.value = undefined
      selected.value = []
      reason.value = notice.value = ''
    }
    const { signal, busy, error, run, list, links, clear } = useAccess(props, reset)
    function load(cursor = '') {
      return run(async () => {
        clear()
        const data = await list(cursor)
        signal.throwIfAborted()
        page.value = data
      })
    }
    onMounted(() => load())

    function choose(cursor = '') {
      return run(async () => {
        const query = new URLSearchParams({ limit: '20' })
        if (cursor) query.set('cursor', cursor)
        const { data } = await ctx.request<TicketPage>('/tickets?' + query, { signal })
        signal.throwIfAborted()
        data.items.forEach(t => id(t.ticketId))
        candidates.value = data
        page.value = undefined
        notice.value = ''
      })
    }
    function create() {
      const body: Create = { ticketIds: selected.value.map(t => t.ticketId), reason: reason.value.trim() }
      if (!candidates.value || !body.reason || body.ticketIds.length < 2 || new Set(body.ticketIds).size !== body.ticketIds.length) return
      return run(async () => {
        const { data } = await ctx.request<Receipt>('/cases', {
          method: 'POST', expected: 202, key: crypto.randomUUID(), body, signal,
        })
        signal.throwIfAborted()
        id(data.resourceId)
        clear()
        const refreshed = await list()
        signal.throwIfAborted()
        page.value = refreshed
        notice.value = () => copy.created
      })
    }
    function picker(data: TicketPage) {
      const available = data.items.filter((t): t is Schema['TicketSummary'] => !('publicProgress' in t)).filter(t => active(t) && !selected.value.some(s => s.ticketId === t.ticketId))
      return h('section', { class: 'ds-panel stack narrow' }, [
        h('h2', copy.chooseTwo),
        ...available.map(t => button(copy.add(t.displayKey, t.summary), () => selected.value.push(t))),
        !available.length && h('p', copy.noneOnPage),
        data.nextCursor && button(copy.nextTickets, () => choose(data.nextCursor ?? '')),
        button(copy.firstPage, () => choose()),
        h('strong', copy.pending(selected.value.length)),
        ...selected.value.map(t => h('div', { class: 'row', key: t.ticketId }, [
          h('span', t.displayKey + ' · ' + t.summary), badge(ticketState(t)),
          button(copy.remove(t.displayKey), () => { selected.value = selected.value.filter(s => s.ticketId !== t.ticketId) }),
        ])),
        field(copy.reason, reason.value, v => { reason.value = v }, true),
        h('div', { class: 'row' }, [
          button(copy.create, create, true, selected.value.length < 2 || !reason.value.trim()),
          button(common.cancel, () => load()),
        ]),
      ])
    }
    return () => h('section', { class: 'stack', 'aria-busy': busy.value }, [
      h('p', copy.guidance),
      busy.value && h('p', { role: 'status' }, copy.checking),
      error.value && h('p', { role: 'alert' }, error.value),
      notice.value && h('p', { role: 'status' }, notice.value),
      h('div', { class: 'stack', inert: busy.value }, [
        candidates.value ? picker(candidates.value) : h('div', { class: 'row' }, [
          page.value && button(copy.newCase, () => choose(), true),
          button(common.reload, () => load()),
        ]),
        page.value?.items.length === 0 && h('p', copy.empty),
        ...(page.value?.items ?? []).map(group => h('details', { class: 'ds-panel', key: group.caseId }, [
          h('summary', [badge(mark('check', copy.confirmed, 'success')), copy.readable(group.ticketIds.length, group.caseId)]),
          links(group),
        ])),
        page.value?.nextCursor && button(copy.nextCases, () => load(page.value?.nextCursor)),
      ]),
    ])
  },
})

const deliveryState = {
  pushing: mark('play', () => copy.pushing, 'info'), pushed: mark('check', () => copy.pushed, 'success'), creating: mark('play', () => copy.creating, 'info'),
  open: mark('clock', () => copy.waitingMerge), stopped: mark('stop', () => copy.stopped),
}

function repairs(resolution: Resolution) {
  return h('details', [
    h('summary', copy.deliveries(resolution.deliveries.length)),
    h('p', copy.deliveryHint),
    ...resolution.deliveries.map(d => h('article', { key: d.planId + d.repositoryId }, [
      h('div', { class: 'row' }, [badge(deliveryState[d.state]), h('strong', d.branch)]),
      h('p', copy.plan(d.planId)),
      h('p', copy.repository(d.repositoryId)),
      h('code', d.headCommit),
      d.mrRef && h('p', copy.mergeRequest(d.mrRef)),
    ])),
  ])
}

export const CaseLinks = defineComponent({
  props: { ctx: context, ticket: { type: Object as PropType<Schema['TicketDetail']>, required: true } },
  emits: ['changed', 'denied'],
  setup(props, { emit }) {
    const { ctx, ticket } = props
    const path = '/tickets/' + id(ticket.ticketId)
    const current = shallowRef<Resolution>()
    const choices = shallowRef<CasePage>()
    const title = ref('')
    let match = ''
    function reset() {
      current.value = choices.value = undefined
      title.value = match = ''
    }
    const { signal, busy, error, run, list, links, clear, reviewed } = useAccess(props, reset, () => emit('denied'))
    function read() {
      return run(async () => {
        clear()
        const { data, etag } = await ctx.request<Resolution>(path + '/resolution', { signal })
        signal.throwIfAborted()
        if (data.ticketId !== ticket.ticketId) throw new ApiError(403)
        if (!etag || data.inputRevision !== ticket.inputRevision) throw new ApiError(412)
        groups(data.cases, ticket.ticketId)
        current.value = data
        match = etag
      })
    }
    onMounted(read)
    function browse(cursor = '') {
      return run(async () => {
        const page = await list(cursor)
        signal.throwIfAborted()
        choices.value = page
      })
    }
    function change(body: Schema['ResolutionLink']) {
      if (!current.value || !active(ticket) || !match || props.ticket !== ticket) return
      if (body.action === 'create' && !body.title.trim()) return
      if (body.action === 'release' && !current.value.cases.some(g => g.caseId === body.caseId)) return
      if (body.action === 'confirm' && !choices.value?.items.some(g =>
        g.caseId === body.caseId && reviewed(g) && !g.ticketIds.includes(ticket.ticketId))) return
      return run(async () => {
        const { data } = await ctx.request<Schema['AnalysisReceipt']>(path + '/case-links', {
          method: 'POST', expected: 202, key: crypto.randomUUID(), body, match, signal,
        })
        signal.throwIfAborted()
        if (data.resourceId !== ticket.ticketId) throw new ApiError(403)
        clear()
        emit('changed')
      })
    }
    function candidates(page: CasePage) {
      const items = page.items.filter(g => !g.ticketIds.includes(ticket.ticketId))
      return h('div', { class: 'stack' }, [
        !items.length && h('p', copy.noCandidates),
        ...items.map(group => h('details', { key: group.caseId }, [
          h('summary', copy.inspectCase(group.caseId)),
          links(group),
          !reviewed(group) && h('p', copy.checkEach),
          button(copy.join, () => change({ action: 'confirm', caseId: group.caseId }), true, !reviewed(group)),
        ])),
        page.nextCursor && button(copy.nextCases, () => browse(page.nextCursor)),
        button(copy.hideCandidates, () => { choices.value = undefined }),
      ])
    }
    function content(data: Resolution) {
      const writable = active(ticket)
      return h('div', { class: 'stack', inert: busy.value }, [
        !data.cases.length && h('p', copy.noLinks),
        ...data.cases.map(group => h('div', { class: 'stack', key: group.caseId }, [
          links(group, ticket.ticketId),
          writable && h('details', [
            h('summary', copy.release),
            h('p', copy.releaseHint),
            button(copy.confirmRelease, () => change({ action: 'release', caseId: group.caseId })),
          ]),
        ])),
        repairs(data),
        writable ? h('div', { class: 'stack narrow' }, [
          choices.value ? candidates(choices.value) : button(copy.chooseExisting, () => browse()),
          h('details', [
            h('summary', copy.fromTicket),
            field(copy.title, title.value, v => { title.value = v }),
            button(copy.confirmCreate, () => change({ action: 'create', title: title.value.trim() }), true, !title.value.trim()),
          ]),
        ]) : h('p', copy.readOnly),
        button(copy.recheck, read),
      ])
    }
    return () => h('section', { class: 'ds-panel stack', 'aria-busy': busy.value }, [
      h('h2', copy.heading),
      h('p', copy.guidance),
      busy.value && h('p', { role: 'status' }, copy.checkingLinks),
      error.value && h('p', { role: 'alert' }, error.value),
      error.value && button(copy.reloadTicket, () => emit('changed')),
      current.value && content(current.value),
    ])
  },
})
