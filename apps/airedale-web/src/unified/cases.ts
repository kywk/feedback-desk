import { defineComponent, h, onBeforeUnmount, onMounted, ref, shallowRef, watch, type PropType } from 'vue'
import type { operations } from '@airedale/airedale-client/unified'
import { ApiError, id, type Schema } from './api.ts'
import { badge, button, field, mark, status, ticketState } from './controls.ts'
import { readTicket } from './desk-data.ts'
import type { PageContext } from './views.ts'

type CasePage = operations['listCases']['responses'][200]['content']['application/json']
type Group = CasePage['items'][number]
type Create = operations['createCase']['requestBody']['content']['application/json']
type Receipt = operations['createCase']['responses'][202]['content']['application/json']
type TicketPage = operations['listTickets']['responses'][200]['content']['application/json']
type Ticket = import('./desk-data.ts').Row
type Resolution = Schema['ResolutionResolution']
const context = { type: Object as PropType<PageContext>, required: true } as const
const guidance = '只顯示你有權讀取的原單。人工確認根因相同後可共用修復，對話、驗收與結案仍由各原單獨立處理。'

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
  const busy = ref(false), error = ref('')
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
        error.value = '無法存取案例，已清除內容。'
        denied?.()
      } else {
        error.value = [409, 412, 428].includes(code)
          ? '原單或關聯已變更，請重新讀取後再確認。'
          : '無法確認案例狀態，請重新讀取並核對結果。'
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
      h('strong', '案例 ' + group.caseId),
      ...group.ticketIds.map(tid => tid === current ? h('span', '本單 · ' + tid)
        : h('div', { class: 'row', key: tid }, [
          button('核對原單 ' + tid, () => inspect(tid)),
          labels.value[tid] && button('開啟 ' + labels.value[tid], () => ctx.go('tickets', undefined, tid)),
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
    const reason = ref(''), notice = ref('')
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
        notice.value = '已受理建立案例，請核對關聯原單。'
      })
    }
    function picker(data: TicketPage) {
      const available = data.items.filter((t): t is Schema['TicketSummary'] => !('publicProgress' in t)).filter(t => active(t) && !selected.value.some(s => s.ticketId === t.ticketId))
      return h('section', { class: 'ds-panel stack narrow' }, [
        h('h2', '選擇至少兩張處理中的原單'),
        ...available.map(t => button('加入 ' + t.displayKey + ' · ' + t.summary, () => selected.value.push(t))),
        !available.length && h('p', '本頁沒有其他可加入的原單。'),
        data.nextCursor && button('下一頁原單', () => choose(data.nextCursor ?? '')),
        button('回原單第一頁', () => choose()),
        h('strong', '待確認原單 · ' + selected.value.length),
        ...selected.value.map(t => h('div', { class: 'row', key: t.ticketId }, [
          h('span', t.displayKey + ' · ' + t.summary), badge(ticketState(t)),
          button('移除 ' + t.displayKey, () => { selected.value = selected.value.filter(s => s.ticketId !== t.ticketId) }),
        ])),
        field('相同根因的判斷依據（請勿貼入受限對話）', reason.value, v => { reason.value = v }, true),
        h('div', { class: 'row' }, [
          button('確認同一根因並建立案例', create, true, selected.value.length < 2 || !reason.value.trim()),
          button('取消', () => load()),
        ]),
      ])
    }
    return () => h('section', { class: 'stack', 'aria-busy': busy.value }, [
      h('p', guidance),
      busy.value && h('p', { role: 'status' }, '正在核對案例…'),
      error.value && h('p', { role: 'alert' }, error.value),
      notice.value && h('p', { role: 'status' }, notice.value),
      h('div', { class: 'stack', inert: busy.value }, [
        candidates.value ? picker(candidates.value) : h('div', { class: 'row' }, [
          page.value && button('建立問題案例', () => choose(), true),
          button('重新讀取', () => load()),
        ]),
        page.value?.items.length === 0 && h('p', '目前沒有可讀取的問題案例。'),
        ...(page.value?.items ?? []).map(group => h('details', { class: 'ds-panel', key: group.caseId }, [
          h('summary', [badge(mark('check', '已確認', 'success')), ' ' + group.ticketIds.length + ' 張可讀原單 · ' + group.caseId]),
          links(group),
        ])),
        page.value?.nextCursor && button('下一頁案例', () => load(page.value?.nextCursor)),
      ]),
    ])
  },
})

const deliveryState = {
  pushing: mark('play', '推送中', 'info'), pushed: mark('check', '已推送', 'success'), creating: mark('play', '建立合併請求中', 'info'),
  open: mark('clock', '待合併'), stopped: mark('stop', '已停止'),
}

function repairs(resolution: Resolution) {
  return h('details', [
    h('summary', '本單與共用修復交付 · ' + resolution.deliveries.length),
    h('p', '僅供核對修復內容。請回各原單驗證，不沿用其他單的驗收結果。'),
    ...resolution.deliveries.map(d => h('article', { key: d.planId + d.repositoryId }, [
      h('div', { class: 'row' }, [badge(deliveryState[d.state]), h('strong', d.branch)]),
      h('p', '方案 ' + d.planId),
      h('p', '程式庫 ' + d.repositoryId),
      h('code', d.headCommit),
      d.mrRef && h('p', '合併請求 ' + d.mrRef),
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
        !items.length && h('p', '本頁沒有其他可選案例。'),
        ...items.map(group => h('details', { key: group.caseId }, [
          h('summary', '核對案例 ' + group.caseId),
          links(group),
          !reviewed(group) && h('p', '請先逐張核對可讀原單，再確認是否為相同根因。'),
          button('確認同一根因並加入本單', () => change({ action: 'confirm', caseId: group.caseId }), true, !reviewed(group)),
        ])),
        page.nextCursor && button('下一頁案例', () => browse(page.nextCursor)),
        button('收起候選案例', () => { choices.value = undefined }),
      ])
    }
    function content(data: Resolution) {
      const writable = active(ticket)
      return h('div', { class: 'stack', inert: busy.value }, [
        !data.cases.length && h('p', '本單尚無已確認的關聯。'),
        ...data.cases.map(group => h('div', { class: 'stack', key: group.caseId }, [
          links(group, ticket.ticketId),
          writable && h('details', [
            h('summary', '解除本單關聯'),
            h('p', '解除後本單不再透過此案例共用修復，其他原單維持原狀。'),
            button('確認解除本單關聯', () => change({ action: 'release', caseId: group.caseId })),
          ]),
        ])),
        repairs(data),
        writable ? h('div', { class: 'stack narrow' }, [
          choices.value ? candidates(choices.value) : button('選擇既有案例', () => browse()),
          h('details', [
            h('summary', '以本單建立案例'),
            field('案例標題', title.value, v => { title.value = v }),
            button('確認以本單建立', () => change({ action: 'create', title: title.value.trim() }), true, !title.value.trim()),
          ]),
        ]) : h('p', '本單已停止或結案，僅供查閱。'),
        button('重新核對關聯', read),
      ])
    }
    return () => h('section', { class: 'ds-panel stack', 'aria-busy': busy.value }, [
      h('h2', '問題案例'),
      h('p', guidance),
      busy.value && h('p', { role: 'status' }, '正在核對關聯…'),
      error.value && h('p', { role: 'alert' }, error.value),
      error.value && button('重新讀取原單', () => emit('changed')),
      current.value && content(current.value),
    ])
  },
})
