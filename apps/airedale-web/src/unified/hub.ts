import { node } from '../locales/node-health.ts'
import { queueLabel, type NodeTarget } from './node-health.ts'
import { icon } from './icons.ts'
import { computed, h, nextTick, ref, shallowRef, type VNodeChild } from 'vue'
import { list, note, numbers } from '../locale.ts'
import { hub as copy } from '../locales/hub.ts'
import { common } from '../locales/common.ts'
import { roles } from '../locales/members-editor.ts'
import { copy as work } from '../locales/sdlc-work.ts'
import { ApiError, id, readAll, uuid, type Schema, type WorkspaceRequest } from './api.ts'
import { button, select, time } from './controls.ts'
import { state } from './work-content.ts'
import './hub.css'

type Overview = Schema['WorkspaceOverview']
type Item = Schema['OverviewItem']
type Space = Schema['WorkspaceSummary'] & { roles?: Schema['Workspace']['roles'] }
type Favorite = Schema['WorkspaceFavorites']
type Receipt = Schema['FavoritesReceipt']
export type HubMemory = { kind?: string; focus?: string; depth?: number; key?: string }
const number = numbers()
const identity = (item: Item) => [item.workspaceId, item.workItemId, item.visitId].join('/')
const receipt = { operation: 'replaceFavorites', target: 'me/favorites' } as const
function committed(r: Receipt) {
  return r && uuid.test(r.receiptId) && r.operation === receipt.operation && r.target === receipt.target && r.status === 'committed'
}

export function createHub(signal: AbortSignal, send: WorkspaceRequest, current: Schema['Workspace'],
  memory: HubMemory, page: string, readSpace: WorkspaceRequest,
  enter: (space: string, item?: Item, node?: NodeTarget) => void, update: (rows: Space[]) => void) {
  const overview = page === 'overview'
  const result = shallowRef<Overview>()
  const spaces = shallowRef(new Map<string, Space>())
  const favorites = shallowRef<string[]>([])
  const kind = ref(overview ? memory.kind ?? '' : '')
  const search = ref(''), saved = ref(false), loading = ref(false), writing = ref(false)
  const message = note(), error = note()
  const uncertain = ref(!!memory.key)
  let match = '', depth = 1
  let cycle = new AbortController()
  const seen = new Set<string>()
  const ordered = computed(() => {
    const counts = new Map(result.value?.workspaces.map(w => [w.workspaceId, w.pendingCount]))
    const rank = new Map(favorites.value.map((key, i) => [key, i]))
    return [...spaces.value.values()].map(s => ({ ...s, count: counts.get(s.workspaceId), rank: rank.get(s.workspaceId) }))
      .sort((a, b) => (a.rank ?? Infinity) - (b.rank ?? Infinity) ||
        a.name.localeCompare(b.name, 'zh-TW') || a.workspaceId.localeCompare(b.workspaceId))
  })
  const rail = computed(() => {
    const rows = ordered.value.filter(s => s.rank !== undefined || s.count)
    const active = ordered.value.find(s => s.workspaceId === current.workspaceId)
    if (active && !rows.includes(active)) rows.push(active)
    return { rows, total: result.value?.total }
  })
  function clear() {
    result.value = undefined
    spaces.value = new Map()
    favorites.value = []
    match = ''
    seen.clear()
    depth = 1
  }
  signal.addEventListener('abort', clear, { once: true })
  function fail(e: unknown) {
    clear()
    const denied = e instanceof ApiError && [403, 404].includes(e.status)
    if (denied) update([current])
    error.value = denied ? () => copy.denied : () => copy.failed
  }
  async function read(cursor = '') {
    const params = new URLSearchParams({ limit: overview ? '50' : '1' })
    if (overview) params.set('include', 'alerts')
    if (kind.value) params.set('kind', kind.value)
    if (cursor) params.set('cursor', cursor)
    return (await send<Overview>('/me/overview?' + params, { signal: cycle.signal })).data
  }
  function accept(data: Overview, directory: Map<string, Space>) {
    const counts = new Map(data.workspaces.map(w => [id(w.workspaceId), w.pendingCount]))
    if (data.organizationId !== current.organizationId || counts.size !== data.workspaces.length ||
      !counts.has(current.workspaceId) || data.total !== data.workspaces.reduce((n, w) => n + (w.pendingCount ?? 0), 0) ||
      data.workspaces.some(w => !directory.has(w.workspaceId)) ||
      data.alerts?.some(a => !counts.has(a.workspaceId) || !uuid.test(a.workflowVersionId) ||
        !['offline', 'partial_offline'].includes(a.status)) ||
      data.items.some(i => !counts.get(i.workspaceId) || !uuid.test(i.ticketId) || !uuid.test(i.visitId) ||
        !uuid.test(i.workItemId) || (kind.value && i.responsibility.kind !== kind.value) ||
        (i.responsibility.target === 'decision' && !uuid.test(i.responsibility.decisionId)))) throw new ApiError(403)
    const previous = result.value
    const items = new Map(previous?.items.map(i => [identity(i), i]))
    const before = items.size
    for (const item of data.items) items.set(identity(item), item)
    if (previous && (previous.total !== data.total || previous.filteredTotal !== data.filteredTotal ||
        previous.workspaces.length !== counts.size || previous.workspaces.some(w =>
          !counts.has(w.workspaceId) || counts.get(w.workspaceId) !== w.pendingCount) ||
        data.nextCursor && seen.has(data.nextCursor))) {
      message.value = () => copy.changed
      throw new ApiError(412)
    }
    if (before + data.items.length !== items.size || !data.nextCursor && data.filteredTotal !== items.size)
      message.value = () => copy.changed
    if (data.nextCursor) seen.add(data.nextCursor)
    result.value = { ...data, items: overview ? [...items.values()] : [] }
  }
  // U1 readWorkspace is independent of the selected workspace. Never switch
  // credentials or fetch cases to fill in the directory's missing role labels.
  async function resolveRoles(joined: Map<string, Space>, active: AbortSignal) {
    const missing = [...joined.values()].filter(s => s.workspaceId !== current.workspaceId && !s.roles?.length)
    async function worker() {
      for (let row = missing.pop(); row; row = missing.pop()) {
        active.throwIfAborted()
        const { data } = await readSpace<Schema['Workspace']>('/' + id(row.workspaceId), { signal: active })
        if (data.organizationId !== current.organizationId || data.workspaceId !== row.workspaceId ||
          data.state !== 'active' || !data.roles.length) throw new ApiError(403)
        joined.set(row.workspaceId, { ...row, roles: data.roles })
      }
    }
    await Promise.all(Array.from({ length: Math.min(4, missing.length) }, worker))
  }
  async function load(more = false, retry = true) {
    if (signal.aborted || writing.value) return
    cycle.abort()
    const controller = new AbortController()
    cycle = controller
    const active = AbortSignal.any([signal, controller.signal])
    if (!more) clear()
    error.value = ''
    loading.value = true
    try {
      if (more) {
        const data = await read(result.value!.nextCursor)
        active.throwIfAborted()
        accept(data, spaces.value)
        depth++
      } else {
        const [data, fav, rows] = await Promise.all([read(), send<Favorite>('/me/favorites', { signal: active }),
          readAll<Space>(send, '/workspaces', active)])
        active.throwIfAborted()
        const directory = new Map(rows.filter(s => s.state === 'active' && s.organizationId === current.organizationId &&
          uuid.test(s.workspaceId)).map(s => [s.workspaceId, s]))
        accept(data, directory)
        const joined = new Map(data.workspaces.map(w => [w.workspaceId, directory.get(w.workspaceId)!]))
        if (fav.data.workspaceIds.some(key => !joined.has(key))) throw new ApiError(403)
        if (page === 'spaces') await resolveRoles(joined, active)
        active.throwIfAborted()
        spaces.value = joined
        favorites.value = [...new Set(fav.data.workspaceIds)]
        match = /^"[^"\s]+"$/.test(fav.etag) ? fav.etag : ''
        if (!match) error.value = () => copy.failed
        update([...joined.keys()].map(key => directory.get(key)!))
        while (overview && memory.focus && depth < (memory.depth ?? 1) && result.value?.nextCursor &&
            !result.value.items.some(i => identity(i) === memory.focus)) {
          const page = await read(result.value.nextCursor)
          active.throwIfAborted()
          accept(page, joined)
          depth++
        }
        if (overview && memory.focus) {
          const anchor = memory.focus
          memory.focus = undefined
          await nextTick()
          if (!active.aborted) document.getElementById(anchor)?.focus()
        }
      }
    } catch (e) {
      if (active.aborted) return
      if (retry && e instanceof ApiError && (e.status === 412 || e.status === 400 && (more || depth > 1 || memory.focus))) {
        memory.focus = undefined
        message.value = () => copy.changed
        return load(false, false)
      }
      fail(e)
      controller.abort()
    } finally {
      if (cycle === controller) loading.value = false
    }
  }
  async function change(workspaceIds?: string[]) {
    if (signal.aborted || writing.value || loading.value || (workspaceIds && (memory.key || !match))) return
    writing.value = true
    message.value = ''
    try {
      if (workspaceIds) {
        memory.key = crypto.randomUUID()
        try {
          const { data } = await send<Receipt>('/me/favorites', { method: 'PUT', body: { workspaceIds }, match, key: memory.key })
          if (committed(data)) memory.key = undefined
        } catch (e) {
          if (signal.aborted) return
          if (e instanceof ApiError && [403, 404].includes(e.status)) throw e
          if (e instanceof ApiError && [400, 409, 412, 422, 428, 429].includes(e.status)) {
            memory.key = undefined
            message.value = () => copy.conflict
          }
        }
      }
      signal.throwIfAborted()
      if (memory.key) {
        await send<Favorite>('/me/favorites')
        signal.throwIfAborted()
        const { data } = await send<Receipt>('/me/favorites/receipt-lookup', {
          method: 'POST', body: { ...receipt, idempotencyKey: memory.key },
        })
        if (!signal.aborted && committed(data)) memory.key = undefined
      }
      if (!memory.key && !message.value) message.value = () => copy.committed
    } catch (e) {
      if (!signal.aborted) fail(e)
    } finally {
      if (!signal.aborted) {
        writing.value = false
        uncertain.value = !!memory.key
        void load()
      }
    }
  }
  const link = (label: string, click: () => void, key?: string) =>
    h('button', { class: 'hub-link', id: key, onClick: click }, label)
  function table(headers: string[], rows: { key: string; cells: VNodeChild[] }[], reset?: () => void) {
    if (!rows.length) return h('div', { class: 'ds-empty' }, [copy.empty, reset && button(copy.clear, reset)])
    return h('div', { class: ['ds-panel', 'hub-table', { directory: !overview }] }, [
      h('div', { class: 'hub-row hub-head' }, headers.map(label => h('strong', label))),
      ...rows.map(({ key, cells }) => h('div', { class: 'hub-row', key },
        cells.map((cell, i) => h('div', [i > 0 && h('small', headers[i]), cell])))),
    ])
  }
  function filter(value: string) {
    memory.kind = kind.value = value
    memory.focus = undefined
    message.value = ''
    void load()
  }
  function alerts(rows: Overview['alerts']) {
    if (rows === undefined) return
    return h('section', { class: 'ds-panel stack' }, [
      h('h2', node.alerts),
      rows === null ? h('p', { role: 'status' }, node.missing) : !rows.length ? h('p', node.none) :
        rows.map(({ workspaceId, workflowVersionId, nodeId, status, queued }) => {
          const key = [workspaceId, workflowVersionId, nodeId].join('/')
          return h('div', { class: 'row', key }, [
            icon('alert'), h('strong', spaces.value.get(workspaceId)!.name + ' · ' + nodeId),
            h('small', { title: workflowVersionId }, work.workflowVersion(workflowVersionId.slice(-8))),
            node[status], queueLabel(queued), link(node.trace, () => {
              memory.focus = key
              memory.depth = 1
              enter(workspaceId, undefined, { workspaceId, workflowVersionId, nodeId })
            }, key),
          ])
        }),
    ])
  }
  function tasks(data: Overview) {
    return [
      h('div', { class: 'ds-toolbar' }, [
        h('h2', work.requires_me + ' · ' + number(data.filteredTotal)),
        h('div', { class: 'ds-toolbar-end' }, [select(copy.kind, kind.value, [{ value: '', label: work.all },
          ...Object.entries(work.duty).map(([value, label]) => ({ value, label }))], filter)]),
      ]),
      table([copy.ticket, common.workspace, copy.node, common.state, copy.next, copy.wait], data.items.map(item => {
        const key = identity(item), r = item.responsibility
        const minutes = r.waitingSince && Math.floor((Date.parse(data.asOf) - Date.parse(r.waitingSince)) / 60000)
        return { key, cells: [
          [h('small', item.displayKey + ' · ' + item.priority), link(item.title, () => {
            memory.focus = key
            memory.depth = depth
            enter(item.workspaceId, item)
          }, key)],
          link(spaces.value.get(item.workspaceId)!.name, () => enter(item.workspaceId)), item.nodeName,
          [state(item), h('small', work.duty[r.kind])], item.nextStep,
          typeof minutes === 'number' && minutes >= 0 ? work.waitDuration(minutes) : work.unknownWait,
        ] }
      }), kind.value ? () => filter('') : undefined),
      data.nextCursor && button(copy.more, () => load(true), false, loading.value),
      alerts(data.alerts),
    ]
  }
  function directory() {
    const query = search.value.trim().toLowerCase()
    const rows = ordered.value.filter(s => (!saved.value || s.rank !== undefined) &&
      [s.name, s.slug].some(text => text.toLowerCase().includes(query)))
    return [
      h('div', { class: 'ds-toolbar' }, [
        h('div', { class: 'ds-switch' }, [work.all, copy.saved].map((label, i) =>
          h('button', { class: 'ds-option', 'aria-pressed': saved.value === !!i, onClick: () => { saved.value = !!i } }, label))),
        h('div', { class: 'ds-toolbar-end' }, [h('input', { type: 'search', placeholder: copy.search,
          'aria-label': copy.search, value: search.value, onInput: (e: Event) => { search.value = (e.target as HTMLInputElement).value } })]),
      ]),
      table([common.workspace, copy.role, work.requires_me, copy.add], rows.map(s => {
        const key = s.workspaceId, index = s.rank, ids = favorites.value
        const assigned = key === current.workspaceId ? current.roles : s.roles
        const disabled = writing.value || uncertain.value || !match
        return { key, cells: [
          [link(s.name, () => enter(key)), h('small', s.slug)],
          assigned?.length ? list(assigned.map(role => roles[role])) : copy.verify,
          s.count === undefined ? common.unavailable : number(s.count),
          h('div', { class: 'row' }, [
            button(index === undefined ? copy.add : copy.remove, () =>
              change(index === undefined ? [...ids, key] : ids.filter(v => v !== key)), false, disabled),
            index !== undefined && index > 0 && button(copy.up, () => {
              const moved = ids.slice()
              moved.splice(index, 1)
              moved.splice(index - 1, 0, key)
              void change(moved)
            }, false, disabled),
          ]),
        ] }
      }), query || saved.value ? () => { search.value = ''; saved.value = false } : undefined),
    ]
  }
  function render() {
    const data = result.value
    return [
      h('div', { class: 'row' }, [
        data && h('small', copy.updated + ' · ' + time(data.asOf)),
        button(common.reload, () => { message.value = ''; void load() }, false, writing.value || loading.value),
      ]),
      uncertain.value && h('div', { role: 'alert' }, [copy.pending, button(copy.check, () => change(), false, writing.value || loading.value)]),
      message.value && h('p', { role: 'status' }, message.value),
      error.value && h('p', { role: 'alert' }, error.value),
      (loading.value || writing.value) && h('p', { role: 'status' }, loading.value ? common.reading : common.working),
      data && (overview ? tasks(data) : directory()),
    ]
  }
  void load()
  return { rail, render, refresh: () => load() }
}
