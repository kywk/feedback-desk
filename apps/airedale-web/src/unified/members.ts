import { defineComponent, h, nextTick, onBeforeUnmount, ref, shallowRef, type PropType } from 'vue'
import type { AdminContext, SetupContext } from './views.ts'
import { ApiError, id, readAll, uuid, type Schema } from './api.ts'
import { button, field } from './controls.ts'
import { viewSwitch } from './layout.ts'
import { MemberEditor, summary, type Account, type Change, type Scope } from './members-editor.ts'
import { AccessMatrix } from './access-matrix.ts'
import { Groups } from './groups.ts'
import { labels } from '../locales/organization.ts'
import './members.css'
import { roles } from '../locales/members-editor.ts'
import { copy, names } from '../locales/members.ts'
import { common } from '../locales/common.ts'
import { note, type Text } from '../locale.ts'

type Lookup = Schema['WorkspaceMembershipReceiptLookup' | 'OrganizationMembershipReceiptLookup']
type Receipt = Schema['WorkspaceMembershipReceipt' | 'OrganizationMembershipReceipt']
export type MembershipMemory = Map<string, Lookup | 'updated' | 'revoked'>

function confirmed(data: Account | Schema['Receipt'], target: string, change?: Change) {
  if (!change) return 'resourceId' in data && data.resourceId === target &&
    data.state === 'recorded' && uuid.test(data.operationId)
  if (!('userId' in data) || data.userId !== target) return false
  if ('roles' in change) return 'roles' in data && data.roles.length === change.roles.length &&
    change.roles.every(r => data.roles.includes(r))
  return 'role' in change && 'role' in data && data.role === change.role && data.state === change.state
}

const path = (scope: Scope) => scope === 'service' ? '/service-accounts' : '/members'

type DirectoryContext = AdminContext | (SetupContext & Pick<AdminContext, 'organization' | 'memberships' | 'reload' | 'setDirty'> & { page: 'choose' })
type Section = 'organization' | 'service' | 'matrix' | 'groups'

export const Members = defineComponent({
  props: { ctx: { type: Object as PropType<DirectoryContext>, required: true } },
  setup(p) {
    const { ctx } = p
    const workspace = ctx.page === 'settings'
    const section = ref<Section>('organization')
    const area = workspace ? ctx.workspace.name + ' · ' + ctx.workspace.workspaceId
      : ctx.organization.name + ' · ' + ctx.organization.organizationId
    const key = workspace ? 'workspace/' + ctx.workspace.workspaceId : 'organization/' + ctx.organization.organizationId
    const memory = ctx.memberships
    const previous = memory.get(key)
    const pending = shallowRef(typeof previous === 'object' ? previous : undefined)
    const directoryPanel = ref<HTMLElement>()
    let trigger = ''
    const send = workspace ? ctx.request : ctx.orgRequest
    const scope = ref<Scope>(workspace ? 'workspace' : 'organization')
    const rows = shallowRef<Account[]>([])
    const detail = shallowRef<{ row: Account; match: string }>()
    const busy = ref(false), creating = ref(false), stale = ref(false)
    const message = note(), lookup = ref(''), query = ref('')
    const lifetime = new AbortController()
    const signal = AbortSignal.any([ctx.signal, lifetime.signal])
    function permitted() {
      if (signal.aborted || ctx.principal.kind !== 'human' || ctx.organization.state !== 'active') return false
      if (ctx.page === 'choose') return ctx.orgAdmin
      if (ctx.principal.organizationId !== ctx.organization.organizationId ||
          ctx.principal.workspaceId !== ctx.workspace.workspaceId ||
          ctx.organization.organizationId !== ctx.workspace.organizationId) return false
      return workspace ? ctx.workspaceAdmin && ctx.workspace.state === 'active' && ctx.workspace.roles.includes('workspace_admin')
        : ctx.page === 'system' && ctx.orgAdmin
    }

    function clear() {
      ctx.setDirty?.(false)
      detail.value = undefined
      creating.value = false
      lookup.value = ''
      message.value = ''
    }
    function reset() {
      clear()
      rows.value = []
      query.value = ''
    }
    signal.addEventListener('abort', reset, { once: true })
    onBeforeUnmount(() => lifetime.abort())

    async function run(task: () => Promise<void>) {
      if (busy.value || !permitted()) return
      busy.value = true
      message.value = ''
      try {
        await task()
      } catch (error) {
        reset()
        if (signal.aborted) return
        stale.value = true
        const status = error instanceof ApiError ? error.status : 0
        if (status === 401 || status === 403) {
          memory.delete(key)
          pending.value = undefined
        }
        if (status === 401) ctx.invalidate()
        const blocker = scope.value === 'organization' && error instanceof ApiError ? error.blockingWorkspaceId : undefined
        message.value = [401, 403, 404].includes(status) ? () => copy.denied
          : status === 409 ? () => blocker ? copy.blocked(blocker) : copy.conflict
          : [412, 428].includes(status) ? () => copy.changed
          : status === 422 ? () => copy.invalid
          : () => copy.uncertain
      } finally {
        busy.value = false
      }
    }
    async function list(notice: Text = '') {
      reset()
      const items = await readAll<Account>(send, path(scope.value), signal)
      rows.value = items
      stale.value = false
      message.value = notice
    }
    function switchTo(next: Section) {
      if (busy.value || !permitted()) return
      section.value = next
      if (next === 'matrix' || next === 'groups') {
        reset()
        scope.value = 'organization'
        return
      }
      void run(async () => {
        scope.value = next
        await list()
      })
    }
    function cancel() {
      clear()
      if (workspace && ctx.memberTarget && !rows.value.length) void run(() => list())
      void nextTick(() => {
        const panel = directoryPanel.value
        if (!panel?.querySelectorAll) return
        const selector = trigger ? '[data-member="' + trigger + '"] button' : 'input'
        const buttons = panel.querySelectorAll<HTMLElement>(selector)
        Array.from(buttons).find(el => el.getClientRects().length)?.focus()
      })
    }
    async function read(userId: string) {
      const { data, etag } = await send<Account>(path(scope.value) + '/' + id(userId), { signal })
      signal.throwIfAborted()
      if (!permitted() || data.userId !== userId) throw new ApiError(403)
      if (workspace && ('roles' in data
        ? !Array.isArray(data.roles) || !data.roles.length || new Set(data.roles).size !== data.roles.length ||
          data.roles.some(role => !Object.hasOwn(roles, role))
        : data.state !== 'eligible')) throw new ApiError(403)
      if (!/^"[^"\s]+"$/.test(etag)) throw new ApiError(428)
      return { data, etag }
    }
    function open(userId: string, fromList = false) {
      void run(() => inspect(userId, fromList))
    }
    async function inspect(userId: string, fromList = false) {
      trigger = fromList ? id(userId) : ''
      clear()
      const { data, etag } = await read(userId)
      if ('kind' in data && data.kind === 'service' && scope.value === 'organization') {
        message.value = () => copy.useServiceList
        return
      }
      detail.value = { row: data, match: etag }
    }
    async function reconcile() {
      const lookup = pending.value
      if (!lookup) return
      reset()
      try {
        // A matching current role set cannot identify who committed the change.
        await read(lookup.target)
        const { data } = await send<Receipt>('/membership-receipt-lookup', { method: 'POST', body: lookup, signal })
        signal.throwIfAborted()
        if (!permitted() || !data || !uuid.test(data.receiptId) || data.status !== 'committed' ||
          data.operation !== lookup.operation || data.target !== lookup.target) return
      } catch (error) {
        if (signal.aborted || (error instanceof ApiError && [401, 403].includes(error.status))) throw error
        return
      }
      memory.delete(key)
      pending.value = undefined
      await list(() => copy.committed)
    }
    function save(change?: Change) {
      const current = detail.value
      if (!current || pending.value) return
      void run(async () => {
        const target = id(current.row.userId)
        const url = path(scope.value) + '/' + target
        const method = change ? 'PUT' : 'DELETE'
        const options = { signal, match: current.match, body: change }
        reset()
        if (scope.value === 'service') {
          const { data } = await send<Account>(url, { ...options, method })
          signal.throwIfAborted()
          if (data.userId !== target) throw new ApiError(403)
          return list(() => copy.updated)
        }
        // Record before dispatch so navigation during a write also requires reconciliation.
        const operation = workspace ? change ? 'putWorkspaceMember' : 'removeWorkspaceMember'
          : change ? 'putOrganizationMember' : 'removeOrganizationMember'
        const receiptQuery: Lookup = { operation, target, idempotencyKey: crypto.randomUUID() }
        memory.set(key, receiptQuery)
        try {
          const checkWorkspaceBlocker = !workspace && (!change || ('state' in change && change.state === 'disabled'))
          const { data } = await send<Account | Schema['Receipt']>(url, {
            ...options, method, key: receiptQuery.idempotencyKey, checkWorkspaceBlocker,
          })
          signal.throwIfAborted()
          if (confirmed(data, target, change)) memory.set(key, change ? 'updated' : 'revoked')
        } catch (error) {
          signal.throwIfAborted()
          if (error instanceof ApiError && [400, 401, 403, 404, 409, 412, 413, 422, 428].includes(error.status)) {
            memory.delete(key)
            throw error
          }
        }
        // Re-enter through verify before reading any member or sidebar data again.
        stale.value = true
        ctx.reload()
      })
    }
    function create(e: Event) {
      e.preventDefault()
      if (!creating.value || workspace || busy.value) return
      const form = e.currentTarget as HTMLFormElement
      const input = new FormData(form)
      const displayName = String(input.get('displayName') ?? '').trim()
      const login = String(input.get('login') ?? '').trim()
      const password = String(input.get('password') ?? '')
      const size = new TextEncoder().encode(password).length
      const service = scope.value === 'service'
      if (!displayName || (!service && (!login || !password.trim() || size < 12 || size > 4096))) {
        message.value = service ? () => copy.nameRequired : () => copy.fieldsRequired
        return
      }
      form.reset()
      void run(async () => {
        creating.value = false
        const body: Schema['LocalUser'] | Schema['ServiceAccountInput'] = service
          ? { displayName } : { displayName, login, password }
        const { data } = await send<Schema['OrganizationMember' | 'ServiceAccount']>(
          service ? '/service-accounts' : '/users', { signal, method: 'POST', body })
        signal.throwIfAborted()
        const created = id(data.userId)
        await list(() => copy.created(data.displayName, created))
      })
    }
    function creation() {
      const local = scope.value === 'organization'
      return h('form', { class: 'ds-panel stack narrow', onSubmit: create }, [
        h('h2', local ? copy.addUser : copy.addService),
        h('label', [copy.displayName, h('input', { name: 'displayName', required: true })]),
        local && h('label', [copy.login, h('input', { name: 'login', autocomplete: 'off', required: true })]),
        local && h('label', [copy.password,
          h('input', { name: 'password', type: 'password', autocomplete: 'new-password', required: true })]),
        h('div', { class: 'row' }, [h('button', { type: 'submit', class: 'primary' }, copy.create), button(common.cancel, clear)]),
      ])
    }
    function directory() {
      const service = scope.value === 'service'
      const visible = rows.value.filter(row =>
        [row.displayName, row.userId, summary(row)].some(v => v.toLowerCase().includes(query.value.trim().toLowerCase())))
      return h('section', { class: 'ds-panel stack', ref: directoryPanel }, [
        h('div', { class: 'row' }, [
          h('h2', { class: 'grow' }, names[scope.value]),
          !workspace && button(service ? copy.addService : copy.addUser, () => { clear(); creating.value = true }, true),
        ]),
        !service && h('div', { class: 'row filters' }, [
          field(copy.lookup, lookup.value, v => { lookup.value = v.trim().toLowerCase() }),
          button(copy.check, () => open(lookup.value), false, !uuid.test(lookup.value)),
        ]),
        field(copy.filter, query.value, v => { query.value = v }),
        !visible.length && h('p', query.value ? copy.noMatch : copy.none(names[scope.value])),
        ...visible.map(row => h('div', { class: 'row members-item', key: row.userId, 'data-member': row.userId }, [
          h('div', { class: 'grow' }, [h('strong', row.displayName), h('small', row.userId)]),
          h('span', summary(row)),
          'kind' in row && row.kind === 'service'
            ? button(copy.toService, () => switchTo('service'))
            : button(copy.manage(row.displayName), () => open(row.userId, true)),
        ])),
      ])
    }
    if (permitted()) void run(async () => {
      if (pending.value) return reconcile()
      memory.delete(key)
      if (workspace && ctx.memberTarget && !previous) return inspect(ctx.memberTarget)
      await list(typeof previous === 'string' ? () => copy[previous] : '')
    })
    return () => {
      if (!permitted()) return h('p', copy.noPermission)
      return h('div', { class: 'stack' }, [
        // Stays mounted while the next list loads, so arrow keys keep their focus.
        !workspace && !pending.value && !stale.value && !detail.value && !creating.value && viewSwitch(copy.type,
          (['organization', 'matrix', 'groups', 'service'] as const).map(key => ({
            key, label: key === 'groups' || key === 'matrix' ? labels[key] : names[key],
          })), section.value, switchTo, busy.value),
        (busy.value || message.value) && h('p', { role: 'status' }, busy.value ? common.working : message.value),
        section.value === 'matrix' && !stale.value && !pending.value && h('div', {
          ref: directoryPanel, hidden: busy.value || !!detail.value,
        }, [h(AccessMatrix, { ctx, manage: (userId: string) => open(userId, true) })]),
        !busy.value && (stale.value ? button(common.reload, () => ctx.reload())
          : pending.value ? h('div', { role: 'alert', class: 'row' }, [
            copy.pending, button(copy.checkReceipt, () => void run(reconcile)),
          ])
          : detail.value ? h(MemberEditor, { area, row: detail.value.row, scope: scope.value,
            self: detail.value.row.userId === ctx.principal.userId, save, close: cancel })
          : creating.value ? creation()
          : section.value === 'matrix' ? null
          : section.value === 'groups' ? h(Groups, { ctx })
          : directory()),
      ])
    }
  },
})
