import { defineComponent, h, onBeforeUnmount, ref, shallowRef, type PropType } from 'vue'
import type { AdminContext } from './views.ts'
import { ApiError, id, uuid, type Schema } from './api.ts'
import { button, field } from './controls.ts'
import { MemberEditor, summary, type Account, type Change, type Scope } from './members-editor.ts'
import './members.css'

const names = { workspace: '工作區成員', organization: '組織成員', service: '服務帳號' }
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
    const message = ref(''), lookup = ref(''), query = ref('')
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
        message.value = [401, 403, 404].includes(status) ? '無權存取或帳號不存在，請重新確認權限。'
          : status === 409 ? '資料衝突，組織與工作區都須保留至少一位有效的真人管理員。'
          : [412, 428].includes(status) ? '成員資料已變更，請重新讀取後再操作。'
          : status === 422 ? '帳號資料不符合要求，請重新確認輸入。'
          : '無法確認結果，請重新讀取名單後再操作。'
      } finally {
        busy.value = false
      }
    }
    async function list(notice = '') {
      reset()
      const items: Account[] = []
      const seen = new Set<string>()
      let cursor = ''
      do {
        const suffix = cursor ? '?' + new URLSearchParams({ cursor }) : ''
        const { data } = await send<Schema['MemberPage' | 'OrganizationMemberPage' | 'ServiceAccountPage']>(
          path(scope.value) + suffix, { signal })
        signal.throwIfAborted()
        items.push(...data.items)
        cursor = data.nextCursor ?? ''
        if (seen.has(cursor)) throw new ApiError(503)
        seen.add(cursor)
      } while (cursor)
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
          message.value = '請從服務帳號名單管理此帳號。'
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
        await list(change ? '已更新成員資料。' : '已撤銷成員資格。')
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
        message.value = service ? '請填寫顯示名稱。' : '請填妥欄位，密碼長度須為 12 至 4096 位元組。'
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
        await list('已建立 ' + data.displayName + '（' + id(data.userId) + '），請另行指派工作區角色。')
      })
    }
    function creation() {
      const local = scope.value === 'organization'
      return h('form', { class: 'panel stack narrow', onSubmit: create }, [
        h('h2', local ? '新增本機使用者' : '新增服務帳號'),
        h('label', ['顯示名稱', h('input', { name: 'displayName', required: true })]),
        local && h('label', ['登入帳號', h('input', { name: 'login', autocomplete: 'off', required: true })]),
        local && h('label', ['密碼（12 至 4096 位元組）',
          h('input', { name: 'password', type: 'password', autocomplete: 'new-password', required: true })]),
        h('div', { class: 'row' }, [h('button', { type: 'submit', class: 'primary' }, '建立帳號'), button('取消', clear)]),
      ])
    }
    function directory() {
      const service = scope.value === 'service'
      const visible = rows.value.filter(row =>
        [row.displayName, row.userId, summary(row)].some(v => v.toLowerCase().includes(query.value.trim().toLowerCase())))
      return h('section', { class: 'panel stack' }, [
        h('div', { class: 'row' }, [
          h('h2', { class: 'grow' }, names[scope.value]),
          !workspace && button(service ? '新增服務帳號' : '新增本機使用者', () => { clear(); creating.value = true }, true),
        ]),
        !service && h('div', { class: 'row filters' }, [
          field('以使用者 ID 查詢或加入', lookup.value, v => { lookup.value = v.trim().toLowerCase() }),
          button('查詢資格', () => open(lookup.value), false, !uuid.test(lookup.value)),
        ]),
        field('篩選名稱、ID、角色或狀態', query.value, v => { query.value = v }),
        !visible.length && h('p', query.value ? '沒有符合條件的成員。' : '目前沒有' + names[scope.value] + '。'),
        ...visible.map(row => h('div', { class: 'row members-item', key: row.userId }, [
          h('div', { class: 'grow' }, [h('strong', row.displayName), h('small', row.userId)]),
          h('span', summary(row)),
          'kind' in row && row.kind === 'service'
            ? button('前往服務帳號', () => switchTo('service'))
            : button('管理 ' + row.displayName, () => open(row.userId)),
        ])),
      ])
    }
    if (permitted()) void run(() => list())
    return () => {
      if (!permitted()) return h('p', '沒有成員管理權限。')
      return h('div', { class: 'stack' }, [
        (busy.value || message.value) && h('p', { role: 'status' }, busy.value ? '處理中…' : message.value),
        !busy.value && (stale.value ? button('重新讀取', () => ctx.reload())
          : detail.value ? h(MemberEditor, { row: detail.value.row, scope: scope.value,
            self: detail.value.row.userId === ctx.principal.userId, save, close: clear })
          : creating.value ? creation()
          : h('div', { class: 'stack' }, [
            !workspace && h('div', { class: 'row' }, (['organization', 'service'] as const).map(s =>
              h('button', { type: 'button', 'aria-pressed': scope.value === s, onClick: () => switchTo(s) }, names[s]))),
            directory(),
          ])),
      ])
    }
  },
})
