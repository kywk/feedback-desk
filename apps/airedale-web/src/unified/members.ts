import { defineComponent, h, onBeforeUnmount, ref, shallowRef, type PropType } from 'vue'
import type { AdminContext } from './views.ts'
import { ApiError, id, readAll, uuid, type Schema } from './api.ts'
import { button, field } from './controls.ts'
import { viewSwitch } from './layout.ts'
import { MemberEditor, summary, type Account, type Change, type Scope } from './members-editor.ts'
import './members.css'
import { copy, names } from '../locales/members.ts'
import { common } from '../locales/common.ts'
import { note, type Text } from '../locale.ts'

const path = (scope: Scope) => scope === 'service' ? '/service-accounts' : '/members'

export const Members = defineComponent({
  props: { ctx: { type: Object as PropType<AdminContext>, required: true } },
  setup(p) {
    const { ctx } = p
    const workspace = ctx.page === 'settings'
    const send = workspace ? ctx.request : ctx.orgRequest
    const scope = ref<Scope>(workspace ? 'workspace' : 'organization')
    const rows = shallowRef<Account[]>([])
    const detail = shallowRef<{ row: Account; match: string }>()
    const busy = ref(false), creating = ref(false), stale = ref(false)
    const message = note(), lookup = ref(''), query = ref('')
    const lifetime = new AbortController()
    const signal = AbortSignal.any([ctx.signal, lifetime.signal])
    const permitted = () => !signal.aborted && ctx.principal.kind === 'human' &&
      ctx.organization.state === 'active' && ctx.organization.organizationId === ctx.workspace.organizationId &&
      (workspace ? ctx.workspaceAdmin && ctx.workspace.state === 'active' && ctx.workspace.roles.includes('workspace_admin')
        : ctx.page === 'system' && ctx.orgAdmin)

    function clear() {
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
        if (status === 401) ctx.invalidate()
        message.value = [401, 403, 404].includes(status) ? () => copy.denied
          : status === 409 ? () => copy.conflict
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
    function switchTo(next: Scope) {
      void run(async () => {
        scope.value = next
        await list()
      })
    }
    function open(userId: string) {
      void run(async () => {
        clear()
        const { data, etag } = await send<Account>(path(scope.value) + '/' + id(userId), { signal })
        signal.throwIfAborted()
        if (data.userId !== userId) throw new ApiError(403)
        if (!/^"[^"\s]+"$/.test(etag)) throw new ApiError(428)
        if ('kind' in data && data.kind === 'service' && scope.value === 'organization') {
          message.value = () => copy.useServiceList
          return
        }
        detail.value = { row: data, match: etag }
      })
    }
    function save(change?: Change) {
      const current = detail.value
      if (!current) return
      void run(async () => {
        const user = current.row.userId
        const target = path(scope.value) + '/' + id(user)
        const { data } = await send<Account | Schema['Receipt']>(target, {
          signal, method: change ? 'PUT' : 'DELETE', match: current.match, body: change,
        })
        signal.throwIfAborted()
        if (change ? !('userId' in data && data.userId === user)
          : !('resourceId' in data && data.resourceId === user && data.state === 'recorded')) throw new ApiError(403)
        if (user === ctx.principal.userId) {
          reset()
          stale.value = true
          ctx.reload()
          return
        }
        await list(change ? () => copy.updated : () => copy.revoked)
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
      return h('section', { class: 'ds-panel stack' }, [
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
        ...visible.map(row => h('div', { class: 'row members-item', key: row.userId }, [
          h('div', { class: 'grow' }, [h('strong', row.displayName), h('small', row.userId)]),
          h('span', summary(row)),
          'kind' in row && row.kind === 'service'
            ? button(copy.toService, () => switchTo('service'))
            : button(copy.manage(row.displayName), () => open(row.userId)),
        ])),
      ])
    }
    if (permitted()) void run(() => list())
    return () => {
      if (!permitted()) return h('p', copy.noPermission)
      return h('div', { class: 'stack' }, [
        // Stays mounted while the next list loads, so arrow keys keep their focus.
        !workspace && !stale.value && !detail.value && !creating.value && viewSwitch(copy.type,
          (['organization', 'service'] as const).map(key => ({ key, label: names[key] })), scope.value as 'organization' | 'service', switchTo),
        (busy.value || message.value) && h('p', { role: 'status' }, busy.value ? common.working : message.value),
        !busy.value && (stale.value ? button(common.reload, () => ctx.reload())
          : detail.value ? h(MemberEditor, { row: detail.value.row, scope: scope.value,
            self: detail.value.row.userId === ctx.principal.userId, save, close: clear })
          : creating.value ? creation()
          : workspace ? directory() : directory()),
      ])
    }
  },
})
