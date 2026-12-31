import { computed, defineComponent, h, onBeforeUnmount, onMounted, ref, shallowRef, type PropType } from 'vue'
import { ApiError, id, uuid, type Schema, type WorkspaceRequest } from './api.ts'
import { button, field, select, time } from './controls.ts'
import { notifications } from './identity-notifications.ts'
import type { AdminContext as PageContext } from './views.ts'
import { copy, kinds, labels } from '../locales/identity.ts'
import { common } from '../locales/common.ts'
import { list, note, type Text } from '../locale.ts'

type Token = Schema['Token']
type Kind = Token['kind']
type Scope = Token['scopes'][number]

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
    const busy = ref(false), message = note(), secret = ref('')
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

    async function run(action: () => Promise<Text | void>, refresh?: () => Promise<void>) {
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
            message.value = () => copy.changed
          } catch {
            clearAccess()
            message.value = () => copy.rereadFailed
          }
        } else if (error instanceof ApiError && [401, 403, 404].includes(error.status)) {
          clearAccess()
          message.value = () => copy.notFound
        } else {
          message.value = () => copy.uncertain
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
        if (!alive.value || data.userId !== userId || data.state !== 'active') return () => copy.inactive
      }
      const { data } = await send<Schema['MemberView']>('/members/' + userId)
      if (data.userId !== userId || !('roles' in data)) return () => copy.notMember
      member.value = data
      if (!choices.value.length) return () => copy.noScope
    }

    const ready = computed(() => selected.value.length > 0 && selected.value.every(s => choices.value.includes(s))
      && Date.parse(expiry.value) > Date.now())
    let pending: { payload: string; key: string } | undefined
    async function issue() {
      if (!ready.value) return
      if (!(Date.parse(expiry.value) > Date.now())) return () => copy.pastExpiry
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
      return () => copy.tokenRevoked
    }

    function editor() {
      return [
        service ? [
          field(copy.accountId, account.value, v => {
            account.value = v.trim().toLowerCase()
            member.value = undefined
            selected.value = []
          }),
          button(copy.checkMember, () => run(checkMember), false,
            !uuid.test(account.value) || account.value === principal.userId),
          member.value && h('p', copy.memberName(member.value.displayName)),
        ] : personal.length ? h('label', [copy.purpose, select(copy.purpose, kind.value,
          personal.map(value => ({ value, label: kinds[value] })), v => {
            kind.value = v as Kind
            selected.value = []
          })]) : h('p', copy.noPersonal),
        choices.value.length > 0 && [
          h('fieldset', { class: 'row' }, [
            h('legend', copy.scopes),
            ...choices.value.map(scope => h('label', { key: scope, class: 'row' }, [
              h('input', { type: 'checkbox', checked: selected.value.includes(scope),
                onChange(e: Event) {
                  selected.value = (e.target as HTMLInputElement).checked
                    ? [...selected.value, scope] : selected.value.filter(s => s !== scope)
                } }),
              labels[scope],
            ])),
          ]),
          h('label', [copy.expiry, h('input', { type: 'datetime-local', value: expiry.value,
            onInput: (e: Event) => { expiry.value = (e.target as HTMLInputElement).value } })]),
          button(copy.issue, () => run(issue, load), true, !ready.value),
        ],
      ]
    }

    function item(row: Token) {
      const current = confirm.value?.token.tokenId === row.tokenId ? confirm.value.token : undefined
      const token = current ?? row
      const expired = Date.parse(token.expiresAt) <= Date.now()
      return h('div', { key: token.tokenId, class: 'stack' }, [
        h('strong', kinds[token.kind] + ' · ' + (token.revokedAt ? common.revoked : expired ? copy.expired : copy.active)),
        h('span', 'Token ID ' + token.tokenId),
        service && h('span', copy.account(token.userId)),
        h('span', list(token.scopes.map(s => labels[s])) + ' · ' + copy.expiresAt(time(token.expiresAt))),
        !token.revokedAt && !expired && h('div', { class: 'row' }, current ? [
          button(copy.confirmRevoke, () => run(revoke, load)),
          button(common.cancel, () => { confirm.value = undefined }),
        ] : [button(copy.revoke, () => run(() => inspect(row), load))]),
      ])
    }

    return () => !alive.value ? null : h('div', { class: 'stack narrow' }, [
      h('p', { role: 'status' }, busy.value ? common.working : message.value),
      secret.value ? h('section', { class: 'ds-panel stack' }, [
        h('h2', { tabindex: -1, onVnodeMounted: node => node.el?.focus?.() }, copy.onlyOnce),
        h('p', copy.saveNow),
        h('code', { translate: 'no' }, secret.value),
        button(copy.saved, () => { secret.value = ''; run(load) }, true),
      ]) : h('div', { class: 'stack', inert: busy.value }, [
        h('section', { class: 'ds-panel stack' }, [
          h('h2', service ? copy.serviceTokens : copy.personalTokens),
          ...editor(),
          h('div', { class: 'row' }, [
            button(copy.refresh, () => run(load)),
            cursor.value && button(copy.nextTokens, () => run(() => load(cursor.value!))),
          ]),
          !busy.value && !rows.value.length && h('p', copy.empty),
          ...rows.value.map(item),
        ]),
        !service && personal.length > 0 && notice.render(),
      ]),
    ])
  },
})
