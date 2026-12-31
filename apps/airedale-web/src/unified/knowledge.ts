import { defineComponent, h, onBeforeUnmount, reactive, ref, shallowRef, type PropType } from 'vue'
import type { operations } from '@airedale/airedale-client/unified'
import { ApiError, id, uuid, type Schema } from './api.ts'
import { button, field } from './controls.ts'
import type { PageContext } from './views.ts'
import './knowledge.css'

type Results = operations['searchKnowledge']['responses'][200]['content']['application/json']
type Entry = Results['items'][number]
type Proposal = operations['proposeKnowledge']['requestBody']['content']['application/json']
type Review = operations['reviewKnowledge']['requestBody']['content']['application/json']
type Ticket = Schema['TicketDetail']
const context = { type: Object as PropType<PageContext>, required: true } as const
// The knowledge contract has no category field. Keep the marker visible to other clients.
const documentPrefix = '【文件與規格】'
const ticketUuid = /^[a-f0-9]{8}-[a-f0-9]{4}-7[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/i
const states = { candidate: '待人工審查', confirmed: '已確認', rejected: '已拒絕' }

function valid(entry: Entry) {
  return uuid.test(entry.knowledgeId) && !!entry.revision && Object.hasOwn(states, entry.state) &&
    Array.isArray(entry.sourceRefs) && entry.sourceRefs.length > 0 && entry.sourceRefs.every(v => uuid.test(v))
}

function panel(ctx: PageContext, ticket: Ticket | undefined, denied: () => void, changed: () => void) {
  const documents = ctx.page === 'documents'
  const human = ctx.principal.kind === 'human'
  const reviewer = human && ctx.workspace.roles.includes('reviewer') && !ticket
  const developer = human && ctx.workspace.roles.includes('developer')
  const keyword = ref(''), lookup = ref(''), notice = ref(''), busy = ref(false)
  const rows = shallowRef<Entry[]>([]), next = ref('')
  const selected = shallowRef<{ entry: Entry; match: string }>()
  const draft = reactive({ title: '', body: '', refs: '' })
  const editing = ref(false), reason = ref(''), revisionBody = ref('')
  let cycle = new AbortController()
  let pending: { payload: string; key: string } | undefined

  function clearResult() {
    rows.value = []
    next.value = ''
    selected.value = undefined
    editing.value = false
    reason.value = revisionBody.value = ''
  }
  function clearDraft() {
    draft.title = draft.body = draft.refs = ''
    pending = undefined
  }
  function invalidate() {
    cycle.abort()
    busy.value = false
    clearResult()
    clearDraft()
    keyword.value = lookup.value = ''
    notice.value = '請重新查詢以核對閱讀權限。'
  }
  function visibility() {
    if (!document.hidden) return
    // Hide server content, but keep a manually entered proposal and its retry key.
    cycle.abort()
    busy.value = false
    clearResult()
    notice.value = '請重新查詢以核對閱讀權限。'
  }
  ctx.signal.addEventListener('abort', invalidate, { once: true })
  if (typeof document !== 'undefined') document.addEventListener('visibilitychange', visibility)
  onBeforeUnmount(() => {
    ctx.signal.removeEventListener('abort', invalidate)
    if (typeof document !== 'undefined') document.removeEventListener('visibilitychange', visibility)
    invalidate()
  })

  async function run(work: (signal: AbortSignal) => Promise<void>) {
    if (busy.value || ctx.signal.aborted || ctx.workspace.state !== 'active') return
    cycle = new AbortController()
    const signal = AbortSignal.any([cycle.signal, ctx.signal])
    busy.value = true
    notice.value = ''
    try {
      await work(signal)
    } catch (error) {
      if (signal.aborted) return
      const status = error instanceof ApiError ? error.status : 0
      if ([401, 403, 404].includes(status)) {
        invalidate()
        notice.value = '無法讀取知識或來源工單，已隱藏引用。'
      } else if ([409, 412, 428].includes(status)) {
        clearResult()
        pending = undefined
        notice.value = '版本已失效，請重新讀取後再操作。'
      } else {
        notice.value = '操作未完成，請核對輸入後重試。'
      }
    } finally {
      if (!signal.aborted) busy.value = false
    }
  }

  // Recheck the host ticket independently. A denied knowledge entry alone must
  // never remove access to an unrelated ticket in the workbench.
  async function checkTicket(signal: AbortSignal) {
    if (!ticket) return
    try {
      const { data } = await ctx.request<Ticket>('/tickets/' + id(ticket.ticketId), { signal })
      signal.throwIfAborted()
      if (data.ticketId !== ticket.ticketId || data.sourceState === 'deleted') throw new ApiError(403)
      if (data.inputRevision !== ticket.inputRevision || data.sourceRevision !== ticket.sourceRevision) {
        changed()
        throw new ApiError(412)
      }
    } catch (error) {
      if (!signal.aborted && error instanceof ApiError && [401, 403, 404].includes(error.status)) denied()
      throw error
    }
  }
  function belongs(entry: Entry) {
    return ticket ? entry.sourceRefs.includes(ticket.ticketId) : entry.title.startsWith(documentPrefix) === documents
  }
  function search(cursor = '') {
    return run(async signal => {
      clearResult()
      await checkTicket(signal)
      const query = new URLSearchParams({ limit: '25' })
      const term = keyword.value.trim() || (documents ? documentPrefix : '')
      if (term) query.set('keyword', term)
      if (cursor) query.set('cursor', cursor)
      const { data } = await ctx.request<Results>('/knowledge?' + query, { signal })
      signal.throwIfAborted()
      rows.value = data.items.filter(item => valid(item) && item.state === 'confirmed' && belongs(item))
      next.value = data.nextCursor && data.nextCursor !== cursor ? data.nextCursor : ''
      if (!rows.value.length) notice.value = next.value ? '本頁沒有符合的知識，請查看下一頁。' : '查無可讀的已確認版本。'
    })
  }
  function read(knowledgeId: string, expected?: string) {
    return run(async signal => {
      clearResult()
      await checkTicket(signal)
      const { data, etag } = await ctx.request<Entry>('/knowledge/' + id(knowledgeId), { signal })
      signal.throwIfAborted()
      if (!valid(data) || data.knowledgeId !== knowledgeId || !belongs(data) ||
          (data.state !== 'confirmed' && (!reviewer || expected))) throw new ApiError(404)
      if (expected && data.revision !== expected) throw new ApiError(412)
      const match = /^"[^"\s]+"$/.test(etag) ? etag : ''
      selected.value = { entry: data, match }
      if (reviewer && !match) notice.value = '缺少版本憑證，請重新讀取。'
    })
  }
  async function write(path: string, body: Proposal | Review, signal: AbortSignal, match?: string) {
    const payload = JSON.stringify([path, match, body])
    if (pending?.payload !== payload) pending = { payload, key: crypto.randomUUID() }
    const { data } = await ctx.request<Entry>(path, {
      signal, method: 'POST', expected: 202, match, body, key: pending.key,
    })
    signal.throwIfAborted()
    if (!valid(data) || (match && data.knowledgeId !== selected.value?.entry.knowledgeId)) throw new ApiError(403)
    pending = undefined
    clearResult()
    lookup.value = data.knowledgeId
    notice.value = states[data.state] + ' · 版本 ' + data.revision + ' · 知識 ID ' + data.knowledgeId
  }
  function sources() {
    return ticket ? [ticket.ticketId] : [...new Set(draft.refs.trim().toLowerCase().split(/[\s,，]+/))]
  }
  function propose() {
    return run(async signal => {
      const sourceRefs = sources()
      const title = draft.title.trim()
      if (!title || !draft.body.trim() || !sourceRefs.every(v => ticketUuid.test(v)) || title.startsWith(documentPrefix))
        throw new ApiError(400)
      await checkTicket(signal)
      await write('/knowledge', { title: (documents ? documentPrefix : '') + title, body: draft.body, sourceRefs }, signal)
      signal.throwIfAborted()
      clearDraft()
    })
  }
  function review(action: Review['action']) {
    const current = selected.value
    if (!reviewer || !current?.match || !reason.value.trim() || current.entry.state === 'rejected' ||
        (action === 'edit' ? !editing.value || !revisionBody.value.trim() :
          editing.value || current.entry.state !== 'candidate')) return
    const body: Review = { action, reason: reason.value.trim() }
    if (action === 'edit') body.body = revisionBody.value
    return run(signal => write('/knowledge/' + id(current.entry.knowledgeId) + '/reviews', body, signal, current.match))
  }

  function detail({ entry, match }: { entry: Entry; match: string }) {
    return h('article', { class: 'ds-panel stack' }, [
      h('h3', entry.title),
      h('p', states[entry.state] + ' · 版本 ' + entry.revision + ' · ' + entry.knowledgeId),
      h('p', { class: 'knowledge-body' }, entry.body),
      h('div', { class: 'row' }, ['來源工單', ...entry.sourceRefs.map(ref =>
        button(ref, () => { invalidate(); ctx.go('tickets', undefined, ref) }))]),
      button('重新讀取', () => read(entry.knowledgeId)),
      reviewer && match && entry.state !== 'rejected' && h('div', { class: 'stack narrow' }, [
        editing.value && field('修訂內容', revisionBody.value, v => revisionBody.value = v, true),
        field('審查理由', reason.value, v => reason.value = v, true),
        h('div', { class: 'row' }, [
          editing.value ? button('送出修訂，重新待審', () => review('edit'), true,
            !reason.value.trim() || !revisionBody.value.trim() || revisionBody.value === entry.body)
            : button('編修', () => { revisionBody.value = entry.body; editing.value = true }),
          editing.value && button('取消編修', () => { revisionBody.value = ''; editing.value = false }),
          !editing.value && entry.state === 'candidate' && button('確認入庫', () => review('confirm'), true, !reason.value.trim()),
          !editing.value && entry.state === 'candidate' && button('拒絕', () => review('reject'), false, !reason.value.trim()),
        ]),
      ]),
    ])
  }
  return () => h('section', { class: 'knowledge stack', 'aria-busy': busy.value }, [
    ticket && h('h2', '工單知識引用'),
    (busy.value || notice.value) && h('p', { role: 'status' }, busy.value ? '核對權限與版本中…' : notice.value),
    h('div', { class: 'stack', inert: busy.value || ctx.signal.aborted || ctx.workspace.state !== 'active' }, [
      h('form', { class: 'row filters', onSubmit(e: Event) { e.preventDefault(); search() } }, [
        field('搜尋最新已確認版本', keyword.value, v => { keyword.value = v; clearResult() }),
        h('button', { class: 'primary', type: 'submit' }, ticket ? '查詢本單引用' : '搜尋'),
      ]),
      reviewer && h('div', { class: 'row filters' }, [
        field('知識 ID（含待審版本）', lookup.value, v => { lookup.value = v.trim().toLowerCase(); clearResult() }),
        button('讀取版本', () => read(lookup.value), false, !uuid.test(lookup.value)),
      ]),
      ...rows.value.map(item => button(item.title + ' · 版本 ' + item.revision, () => read(item.knowledgeId, item.revision))),
      next.value && button('下一頁', () => search(next.value)),
      selected.value && detail(selected.value),
      developer && h('details', { class: 'ds-panel narrow' }, [
        h('summary', documents ? '提出文件與規格' : '提出問題知識'),
        h('div', { class: 'stack' }, [
          h('p', '僅填入獲准分享的內容。逾期結案不代表已驗證，提案須人工確認後才入庫。'),
          documents && h('p', '標題會自動加上「【文件與規格】」。'),
          field('標題', draft.title, v => draft.title = v),
          field('提案內容', draft.body, v => draft.body = v, true),
          ticket ? h('p', '來源工單 ' + ticket.displayKey) :
            field('來源工單 UUIDv7（多筆以逗號或換行分隔）', draft.refs, v => draft.refs = v, true),
          button('送交人工審查', propose, true, !draft.title.trim() || !draft.body.trim() ||
            draft.title.trim().startsWith(documentPrefix) || !sources().every(v => ticketUuid.test(v))),
        ]),
      ]),
    ]),
  ])
}

const KnowledgePanel = defineComponent({
  props: { ctx: context, ticket: Object as PropType<Ticket> },
  emits: ['denied', 'changed'],
  setup(p, { emit }) {
    return panel(p.ctx, p.ticket, () => emit('denied'), () => emit('changed'))
  },
})

export const Knowledge = defineComponent({
  props: { ctx: context },
  setup(p) {
    return () => h(KnowledgePanel, { ctx: p.ctx, key: scope(p.ctx) })
  },
})
export const KnowledgeLinks = defineComponent({
  props: { ctx: context, ticket: { type: Object as PropType<Ticket>, required: true } },
  emits: ['denied', 'changed'],
  setup(p, { emit }) {
    return () => h(KnowledgePanel, {
      ctx: p.ctx, ticket: p.ticket, onDenied: () => emit('denied'), onChanged: () => emit('changed'),
      key: JSON.stringify([scope(p.ctx), p.ticket.ticketId, p.ticket.inputRevision, p.ticket.sourceRevision]),
    })
  },
})

function scope(ctx: PageContext) {
  return JSON.stringify([ctx.workspace.workspaceId, ctx.principal.userId, ctx.principal.kind, ctx.workspace.roles, ctx.workspace.state, ctx.page])
}
