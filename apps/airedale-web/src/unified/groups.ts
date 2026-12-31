import { defineComponent, h, nextTick, onBeforeUnmount, ref, shallowRef, type PropType } from 'vue'
import { list, note, numbers } from '../locale.ts'
import { common } from '../locales/common.ts'
import { copy } from '../locales/members.ts'
import { copy as editor } from '../locales/members-editor.ts'
import { labels } from '../locales/organization.ts'
import { ApiError, id, readAll, uuid, type Schema } from './api.ts'
import { button, field } from './controls.ts'
import { facts } from './layout.ts'
import type { SetupContext } from './views.ts'

type Group = Schema['OrganizationGroup']
type Lookup = Schema['OrganizationGroupReceiptLookup']
type Draft = { original?: Group; match?: string; name: string; users: Set<string> }
const count = numbers()

export const Groups = defineComponent({
  props: { ctx: { type: Object as PropType<SetupContext>, required: true } },
  setup({ ctx }) {
    const { orgRequest: send, groupReceipts: memory } = ctx
    const org = ctx.organization!.organizationId
    const lifetime = new AbortController()
    const signal = AbortSignal.any([ctx.signal, lifetime.signal])
    onBeforeUnmount(() => lifetime.abort())
    const panel = ref<HTMLElement>()
    const pending = shallowRef(memory.get(org))
    const busy = ref(false), message = note()
    const rows = shallowRef<Schema['OrganizationGroupPage']>()
    const history = ref<string[]>([]), search = ref(''), filter = ref('')
    const draft = ref<Draft>(), people = shallowRef(new Map<string, string>())
    const review = ref<'save' | 'delete'>()
    let applied = ''

    function clear() {
      rows.value = draft.value = review.value = undefined
      people.value = new Map()
      filter.value = ''
    }
    async function run(task: () => Promise<void>) {
      if (signal.aborted || busy.value) return
      busy.value = true
      message.value = ''
      clear()
      try {
        await task()
      } catch (error) {
        clear()
        const status = error instanceof ApiError ? error.status : 0
        message.value = [401, 403, 404].includes(status) ? () => copy.denied
          : status === 409 ? () => labels.conflict : [412, 428].includes(status) ? () => labels.changed
          : [400, 422].includes(status) ? () => labels.invalid : () => labels.failed
      } finally { busy.value = false }
    }
    async function load(cursors: string[] = []) {
      const params = new URLSearchParams({ limit: '25' })
      if (applied) params.set('search', applied)
      if (cursors.length) params.set('cursor', cursors.at(-1)!)
      const { data } = await send<Schema['OrganizationGroupPage']>('/groups?' + params, { signal })
      signal.throwIfAborted()
      if (data.nextCursor && cursors.includes(data.nextCursor)) throw new ApiError(503)
      history.value = cursors
      rows.value = data
    }
    async function read(target: string) {
      const { data, etag } = await send<Group>('/groups/' + id(target), { signal })
      signal.throwIfAborted()
      if (data.groupId !== target || new Set(data.userIds.map(id)).size !== data.userIds.length) throw new ApiError(503)
      if (!/^"[^"\s]+"$/.test(etag)) throw new ApiError(428)
      return { original: data, match: etag }
    }
    function edit(target?: string) {
      void run(async () => {
        const current = target ? await read(target) : undefined
        const members = await readAll<Schema['OrganizationMember']>(send, '/members', signal)
        signal.throwIfAborted()
        people.value = new Map(members.filter(m => m.kind === 'human' && m.state === 'active')
          .map(m => [id(m.userId), m.displayName]))
        draft.value = { ...current, name: current?.original.name ?? '', users: new Set(current?.original.userIds) }
      })
    }
    function confirmed(q: Lookup, data: Schema['OrganizationGroupReceipt']) {
      return data?.status === 'committed' && uuid.test(data.receiptId) && data.operation === q.operation &&
        (q.operation === 'createOrganizationGroup' ? uuid.test(data.target) : data.target === q.target)
    }
    function forget() {
      pending.value = undefined
      memory.delete(org)
    }
    async function reconcile() {
      const q = pending.value!
      if (q.operation === 'createOrganizationGroup') await send('/groups', { signal })
      else {
        try { await read(q.target) } catch (error) {
          if (!(error instanceof ApiError && error.status === 404)) throw error
        }
      }
      signal.throwIfAborted()
      const { data } = await send<Schema['OrganizationGroupReceipt']>('/group-receipt-lookup', { signal, method: 'POST', body: q })
      signal.throwIfAborted()
      if (!confirmed(q, data)) return
      forget()
      await load()
      message.value = () => copy.committed
    }
    function save(d: Draft, remove: boolean) {
      if (draft.value !== d || pending.value || review.value !== (remove ? 'delete' : 'save')) return
      const target = d.original?.groupId
      const idempotencyKey = crypto.randomUUID()
      const q: Lookup = target ? { operation: remove ? 'deleteOrganizationGroup' : 'replaceOrganizationGroup', target, idempotencyKey }
        : { operation: 'createOrganizationGroup', target: 'groups', idempotencyKey }
      const body = remove ? undefined : { name: d.name.trim(), userIds: [...d.users] }
      void run(async () => {
        pending.value = q
        memory.set(org, q)
        let committed = false
        try {
          const { data } = await send<Schema['OrganizationGroupReceipt']>(target ? '/groups/' + id(target) : '/groups', {
            signal, method: remove ? 'DELETE' : target ? 'PUT' : 'POST', match: d.match, key: idempotencyKey, body,
          })
          signal.throwIfAborted()
          committed = confirmed(q, data)
        } catch (error) {
          signal.throwIfAborted()
          if (error instanceof ApiError && [400, 401, 403, 404, 409, 412, 413, 422, 428].includes(error.status)) {
            forget()
            throw error
          }
        }
        applied = search.value = ''
        if (!committed) return reconcile()
        forget()
        await load()
        message.value = () => labels.updated
      })
    }
    function cancel() {
      const target = draft.value?.original?.groupId
      void run(async () => {
        await load(history.value)
      }).then(() => nextTick(() => {
        const selector = target ? '[data-group="' + target + '"] button' : '.filters input'
        panel.value?.querySelector?.<HTMLElement>(selector)?.focus()
      }))
    }
    function form(d: Draft) {
      const before = new Set(d.original?.userIds)
      const remove = review.value === 'delete'
      const added = remove ? [] : [...d.users].filter(u => !before.has(u))
      const removed = [...before].filter(u => remove || !d.users.has(u))
      const name = d.name.trim()
      const unchanged = d.original?.name === name && !added.length && !removed.length
      const identify = (u: string) => people.value.has(u) ? people.value.get(u) + ' · ' + u : u
      const query = filter.value.trim().toLowerCase()
      return h('section', { class: 'stack members-editor', onKeydown(e: KeyboardEvent) {
        if (e.key === 'Escape') cancel()
      } }, [
        h('h3', { key: review.value ?? 'edit', tabindex: -1, onVnodeMounted: v => v.el?.focus?.() },
          remove ? labels.remove : d.original?.name ?? labels.create),
        d.original && h('small', d.original.groupId),
        review.value ? [
          facts([[labels.name, remove ? d.original!.name : name], [labels.added, list(added.map(identify)) || common.none],
            [labels.removed, list(removed.map(identify)) || common.none]]),
          h('div', { class: 'row' }, [
            button(remove ? editor.confirm(labels.remove) : common.confirm, () => save(d, remove), true),
            button(editor.back, () => { review.value = undefined }), button(common.cancel, cancel),
          ]),
        ] : [
          field(labels.name, d.name, v => { d.name = v }),
          field(labels.search, filter.value, v => { filter.value = v }),
          h('fieldset', { class: 'members-roles group-roster' }, [
            h('legend', labels.roster + ' · ' + count(d.users.size)),
            ...Array.from(new Set([...before, ...people.value.keys()])).filter(u => identify(u).toLowerCase().includes(query))
              .map(u => h('label', { key: u, class: 'row' }, [
                h('input', { type: 'checkbox', checked: d.users.has(u),
                  disabled: !d.users.has(u) && (!people.value.has(u) || d.users.size >= 1000),
                  onChange: () => d.users.has(u) ? d.users.delete(u) : d.users.add(u) }), identify(u),
              ])),
          ]),
          h('div', { class: 'row' }, [
            button(labels.preview, () => { review.value = 'save' }, true, !name || [...name].length > 128 || unchanged),
            d.original && button(labels.remove, () => { review.value = 'delete' }), button(common.cancel, cancel),
          ]),
        ],
      ])
    }
    void run(pending.value ? reconcile : () => load())
    return () => signal.aborted ? null : h('section', { ref: panel, class: 'ds-panel stack members-editor' }, [
      h('h2', labels.groups + ' · ' + ctx.organization!.name), h('p', labels.hint),
      message.value && h('p', { role: 'status' }, message.value),
      busy.value ? h('p', { role: 'status' }, common.working)
        : pending.value ? h('div', { role: 'alert' }, [copy.pending, button(copy.checkReceipt, () => void run(reconcile))])
        : draft.value ? form(draft.value)
        : !rows.value ? button(common.reload, () => void run(() => load())) : [
          h('div', { class: 'row filters' }, [
            field(labels.name, search.value, v => { search.value = v }),
            button(common.search, () => { applied = search.value.trim(); void run(() => load()) }),
            button(labels.create, () => edit(), true),
          ]),
          !rows.value.items.length && h('p', labels.noGroups),
          ...rows.value.items.map(g => h('div', { class: 'members-item row', key: g.groupId, 'data-group': g.groupId }, [
            h('strong', { class: 'grow' }, g.name + ' · ' + count(g.memberCount)), button(copy.manage(g.name), () => edit(g.groupId)),
          ])),
          h('div', { class: 'row' }, [
            history.value.length > 0 && button(common.previousPage, () => void run(() => load(history.value.slice(0, -1)))),
            rows.value.nextCursor && button(common.nextPage, () => {
              const cursor = rows.value!.nextCursor!
              void run(() => load([...history.value, cursor]))
            }),
          ]),
        ],
    ])
  },
})
