import { computed, defineComponent, h, onBeforeUnmount, onMounted, ref, shallowRef, type PropType } from 'vue'
import { ApiError, id, uuid, type Schema, type WorkspaceRequest } from './api.ts'
import { button, field, select } from './controls.ts'
import { notifications } from './identity-notifications.ts'
import type { AdminContext as PageContext } from './views.ts'

type Token = Schema['Token']
type Kind = Token['kind']
type Scope = Token['scopes'][number]
const kinds = { api: 'API', cli: 'CLI', inspection: '巡檢', service: '服務' }
const labels = {
  'tickets:read': '讀取工單', 'tickets:write': '寫入工單', mcp: '使用 MCP',
  'inspection:read': '巡檢讀取', 'inspection:reply': '巡檢管理留言', 'inspection:confirm': '巡檢請求確認',
}

export function scopesFor(kind: Kind, roles: Schema['Member']['roles']): Scope[] {
  const developer = roles.includes('developer')
  const reviewer = roles.includes('reviewer')
  if (kind === 'inspection') {
    if (developer) return ['inspection:read', 'inspection:reply', 'inspection:confirm']
    return reviewer ? ['inspection:read', 'inspection:reply'] : []
  }
  const write = developer || roles.includes('reporter')
  if (!write && !reviewer && !roles.includes('viewer')) return []
  const scopes: Scope[] = ['tickets:read']
  if (write) scopes.push('tickets:write')
  if (kind !== 'service') scopes.push('mcp')
  return scopes
}

export const Identity = defineComponent({
  props: { ctx: { type: Object as PropType<PageContext>, required: true } },
  setup({ ctx }) {
    const { workspace, principal } = ctx
    const service = ctx.page === 'settings'
    if (service ? !ctx.workspaceAdmin : ctx.page !== 'profile') return () => null

    const alive = ref(!ctx.signal.aborted)
    const busy = ref(false), message = ref(''), secret = ref('')
    const account = ref(''), member = shallowRef<Schema['Member']>()
    const kind = ref<Kind>(service ? 'service' : 'api')
    const selected = ref<Scope[]>([]), expiry = ref('')
    const rows = shallowRef<Token[]>([]), cursor = ref<string | null>(null)
    const confirm = shallowRef<{ token: Token; match: string }>()
    const choices = computed(() => scopesFor(kind.value, service ? member.value?.roles ?? [] : workspace.roles))
    const personal = (['api', 'cli', 'inspection'] as const).filter(k => scopesFor(k, workspace.roles).length)
    const send: WorkspaceRequest = async <T>(path: string, options?: Parameters<WorkspaceRequest>[1]) => {
      if (!alive.value) throw new ApiError(403)
      const result = await ctx.request<T>(path, options)
      if (!alive.value) throw new ApiError(403)
      return result
    }

    function clearAccess() {
      selected.value = []
      cursor.value = null
      notice.clear()
      secret.value = ''
      rows.value = []
      member.value = confirm.value = undefined
    }
    function stop() {
      alive.value = false
      clearAccess()
    }
    ctx.signal.addEventListener('abort', stop, { once: true })
    onBeforeUnmount(() => {
      stop()
      ctx.signal.removeEventListener('abort', stop)
    })

    async function run(action: () => Promise<string | void>, refresh?: () => Promise<void>) {
      if (!alive.value || busy.value || secret.value) return
      busy.value = true
      message.value = ''
      try {
        message.value = await action() || ''
      } catch (error) {
        confirm.value = undefined
        if (error instanceof ApiError && [409, 412, 428].includes(error.status) && refresh) {
          try {
            await refresh()
            message.value = '版本已變更，請檢查最新資料後再操作。'
          } catch {
            clearAccess()
            message.value = '無法重讀，請重新查詢。'
          }
        } else if (error instanceof ApiError && [401, 403, 404].includes(error.status)) {
          clearAccess()
          message.value = '找不到資料或已無權存取，請確認身分與識別碼。'
        } else {
          message.value = '無法確認結果，請重新查詢後再操作。'
        }
      } finally {
        busy.value = false
      }
    }
    const notice = notifications(send, run)

    function visible(token: Token) {
      return token.workspaceId === workspace.workspaceId && (service
        ? token.kind === 'service' : token.kind !== 'service' && token.userId === principal.userId)
    }

    async function load(next?: string) {
      confirm.value = undefined
      rows.value = []
      cursor.value = null
      const path = '/tokens' + (next ? '?' + new URLSearchParams({ cursor: next }) : '')
      const { data } = await send<Schema['TokenPage']>(path)
      rows.value = data.items.filter(visible)
      cursor.value = data.nextCursor
    }
    onMounted(() => run(() => load()))

    async function checkMember() {
      const userId = id(account.value)
      member.value = undefined
      selected.value = []
      // Only organization admins can read the service directory. The workspace
      // member view provides roles but no kind. Issuance verifies both on the server.
      if (ctx.orgAdmin) {
        const { data } = await ctx.orgRequest<Schema['ServiceAccount']>('/service-accounts/' + userId)
        if (!alive.value || data.userId !== userId || data.state !== 'active') return '服務帳號未啟用。'
      }
      const { data } = await send<Schema['MemberView']>('/members/' + userId)
      if (data.userId !== userId || !('roles' in data)) return '此帳號尚未加入工作區。'
      member.value = data
      if (!choices.value.length) return '此成員沒有可授予的工單權限。'
    }

    const ready = computed(() => selected.value.length > 0 && selected.value.every(s => choices.value.includes(s))
      && Date.parse(expiry.value) > Date.now())
    let pending: { payload: string; key: string } | undefined
    async function issue() {
      if (!ready.value) return
      if (!(Date.parse(expiry.value) > Date.now())) return '請重新選擇未來的到期時間。'
      const userId = service ? member.value?.userId : principal.userId
      if (!userId || (service && (userId !== account.value || userId === principal.userId))) return
      const body = { kind: kind.value, userId, scopes: [...selected.value], expiresAt: new Date(expiry.value).toISOString() }
      const payload = JSON.stringify(body)
      if (pending?.payload !== payload) pending = { payload, key: crypto.randomUUID() }
      const { data } = await send<Schema['IssuedToken']>('/tokens', { method: 'POST', body, key: pending.key })
      const token = data.metadata
      if (!alive.value || !visible(token) || token.kind !== body.kind || token.userId !== userId || !data.accessToken ||
        token.scopes.length !== body.scopes.length || !token.scopes.every(s => body.scopes.includes(s))) throw new Error()
      pending = undefined
      selected.value = []
      expiry.value = ''
      confirm.value = undefined
      notice.clear()
      secret.value = data.accessToken
    }

    async function inspect(row: Token) {
      confirm.value = undefined
      const { data, etag } = await send<Token>('/tokens/' + id(row.tokenId))
      if (!visible(data) || data.tokenId !== row.tokenId || data.userId !== row.userId || data.revokedAt || !etag)
        throw new ApiError(412)
      confirm.value = { token: data, match: etag }
    }

    async function revoke() {
      if (!confirm.value) return
      const { token, match } = confirm.value
      confirm.value = undefined
      await send('/tokens/' + id(token.tokenId), { method: 'DELETE', match })
      await load()
      return '已撤銷 Token。'
    }

    function editor() {
      return [
        service ? [
          field('服務帳號 ID', account.value, v => {
            account.value = v.trim().toLowerCase()
            member.value = undefined
            selected.value = []
          }),
          button('核對工作區成員', () => run(checkMember), false,
            !uuid.test(account.value) || account.value === principal.userId),
          member.value && h('p', '工作區成員 · ' + member.value.displayName + '（頒發時驗證服務帳號身分）'),
        ] : personal.length ? h('label', ['用途', select('用途', kind.value,
          personal.map(value => ({ value, label: kinds[value] })), v => {
            kind.value = v as Kind
            selected.value = []
          })]) : h('p', '目前角色沒有可授予的個人權限。'),
        choices.value.length > 0 && [
          h('fieldset', { class: 'row' }, [
            h('legend', '授予權限'),
            ...choices.value.map(scope => h('label', { key: scope, class: 'row' }, [
              h('input', { type: 'checkbox', checked: selected.value.includes(scope),
                onChange(e: Event) {
                  selected.value = (e.target as HTMLInputElement).checked
                    ? [...selected.value, scope] : selected.value.filter(s => s !== scope)
                } }),
              labels[scope],
            ])),
          ]),
          h('label', ['到期時間（本地時間）', h('input', { type: 'datetime-local', value: expiry.value,
            onInput: (e: Event) => { expiry.value = (e.target as HTMLInputElement).value } })]),
          button('頒發 Token', () => run(issue, load), true, !ready.value),
        ],
      ]
    }

    function item(row: Token) {
      const current = confirm.value?.token.tokenId === row.tokenId ? confirm.value.token : undefined
      const token = current ?? row
      const expired = Date.parse(token.expiresAt) <= Date.now()
      return h('div', { key: token.tokenId, class: 'stack' }, [
        h('strong', kinds[token.kind] + ' · ' + (token.revokedAt ? '已撤銷' : expired ? '已到期' : '使用中')),
        h('span', 'Token ID ' + token.tokenId),
        service && h('span', '服務帳號 ' + token.userId),
        h('span', token.scopes.map(s => labels[s]).join('、') + ' · 到期 ' + new Date(token.expiresAt).toLocaleString('zh-TW')),
        !token.revokedAt && !expired && h('div', { class: 'row' }, current ? [
          button('確認撤銷 Token', () => run(revoke, load)),
          button('取消', () => { confirm.value = undefined }),
        ] : [button('撤銷 Token', () => run(() => inspect(row), load))]),
      ])
    }

    return () => !alive.value ? null : h('div', { class: 'stack narrow' }, [
      h('p', { role: 'status' }, busy.value ? '處理中…' : message.value),
      secret.value ? h('section', { class: 'panel stack' }, [
        h('h2', { tabindex: -1, onVnodeMounted: node => node.el?.focus?.() }, 'Token 只顯示這一次'),
        h('p', '請立即保存到安全位置，關閉後無法再次查看。'),
        h('code', { translate: 'no' }, secret.value),
        button('已保存並關閉', () => { secret.value = ''; run(load) }, true),
      ]) : h('div', { class: 'stack', inert: busy.value }, [
        h('section', { class: 'panel stack' }, [
          h('h2', service ? '服務 Token' : '個人 Token'),
          ...editor(),
          h('div', { class: 'row' }, [
            button('重新查詢 Token', () => run(load)),
            cursor.value && button('下一頁 Token', () => run(() => load(cursor.value!))),
          ]),
          !busy.value && !rows.value.length && h('p', '此頁沒有符合的 Token。'),
          ...rows.value.map(item),
        ]),
        !service && personal.length > 0 && notice.render(),
      ]),
    ])
  },
})
