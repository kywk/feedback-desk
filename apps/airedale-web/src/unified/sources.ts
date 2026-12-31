import { defineComponent, h, onBeforeUnmount, ref, shallowRef, watch, type PropType } from 'vue'
import { ApiError, id, type Schema, type Options } from './api.ts'
import type { PageContext } from './views.ts'
import { badge, button, mark, time } from './controls.ts'
import { bound, eligible, importable, list, modes, ownAccount, range, sourceView,
  type Account, type External, type Grant, type Source } from './sources-data.ts'
import { consume, Editor, modeNames, secret, submit } from './sources-editor.ts'
import './sources.css'

const health = {
  ready: mark('check', '正常', 'success'), degraded: mark('alert', '同步異常', 'warning'),
  unavailable: mark('alert', '無法使用', 'danger'), disabled: mark('pause', '已停用'), unknown: mark('question', '尚未確認'),
}
const kinds = { builtin: '內建來源', jira: 'Jira', gitlab: 'GitLab' }
const grantName = (g: Grant) => g.resourceRef + ' · ' + g.connectionId
const accountName = (a: Account) => a.externalUserId + '（綁定編號末八碼 ' + a.accountId.slice(-8) + '）'
const props = { ctx: { type: Object as PropType<PageContext>, required: true } } as const
type Action = 'edit' | 'remove' | 'import'
type Detail = { source: External; match: string; action: Action }

function page(profile: boolean) {
  return defineComponent({
    name: profile ? 'SourceProfile' : 'Sources',
    props,
    setup(p) {
      const busy = ref(false), ready = ref(false), message = ref(''), error = ref('')
      const sources = shallowRef<Source[]>([]), accounts = shallowRef<Account[]>([]), grants = shallowRef<Grant[]>([])
      const detail = shallowRef<Detail>(), removal = shallowRef<{ account: Account; match: string }>()
      const selected = shallowRef<Grant>()
      const admin = () => p.ctx.workspace.roles.includes('workspace_admin')
      let controller: AbortController
      let signal: AbortSignal
      function cancel() {
        error.value = ''
        detail.value = undefined
        selected.value = undefined
        removal.value = undefined
      }
      function clear() {
        cancel()
        ready.value = false
        sources.value = []
        accounts.value = []
        grants.value = []
      }
      async function run(task: (ctx: PageContext, scope: AbortSignal) => Promise<void>) {
        if (busy.value || signal.aborted) return
        const scope = signal
        busy.value = true
        message.value = error.value = ''
        try {
          if ((!profile && !admin()) || p.ctx.principal.kind !== 'human' || p.ctx.workspace.state !== 'active')
            throw new ApiError(403)
          await task(p.ctx, scope)
        } catch (e) {
          if (scope.aborted) return
          const code = e instanceof ApiError ? e.status : 0
          if (!ready.value || ![400, 422].includes(code)) clear()
          error.value = [401, 403, 404].includes(code) ? '權限或資料已變更，請重新讀取。' :
            [409, 412, 428].includes(code) ? '版本已過期或操作衝突，請重新讀取。' :
            [400, 422].includes(code) ? (profile ? '請確認連線、帳號並取得新的身分證明。' : '請確認來源設定與時間範圍。') :
              '目前無法確認結果，請重新讀取後再操作。'
        } finally {
          if (!scope.aborted) busy.value = false
        }
      }
      async function load(ctx: PageContext, scope: AbortSignal) {
        clear()
        const { request, workspace, principal } = ctx
        const allowed = admin() ? await list<Grant>(request, '/connection-grants', scope, g => g) : []
        scope.throwIfAborted()
        if (profile) {
          const rows = await list<Account>(request, '/external-accounts', scope, a => ownAccount(a, principal.userId))
          scope.throwIfAborted()
          accounts.value = rows
        } else {
          const rows = await list<Schema['Source'], Source>(request, '/sources', scope, sourceView)
          scope.throwIfAborted()
          sources.value = rows
        }
        grants.value = allowed.filter(g => eligible(g, workspace.workspaceId))
        ready.value = true
      }
      watch(() => [p.ctx.signal, p.ctx.workspace.workspaceId, p.ctx.principal.userId, admin(), p.ctx.workspace.state], () => {
        controller?.abort()
        controller = new AbortController()
        signal = AbortSignal.any([p.ctx.signal, controller.signal])
        signal.addEventListener('abort', clear, { once: true })
        busy.value = false
        void run(load)
      }, { immediate: true, flush: 'sync' })
      onBeforeUnmount(() => controller.abort())

      function write(path: string, options: Options, success: string) {
        if (!ready.value) return
        void run(async (ctx, scope) => {
          await ctx.request(path, { ...options, signal: scope, key: crypto.randomUUID() })
          scope.throwIfAborted()
          message.value = success
          await load(ctx, scope)
        })
      }
      function open(row: External, action: Action) {
        void run(async (ctx, scope) => {
          const { data, etag } = await ctx.request<Schema['Source']>('/sources/' + id(row.connectionId), { signal: scope })
          scope.throwIfAborted()
          const s = sourceView(data)
          if (s.kind === 'builtin' || s.connectionId !== row.connectionId || s.connectionRef !== row.connectionRef ||
              s.grantId !== row.grantId || s.projectRef !== row.projectRef || !etag) throw new ApiError(412)
          if (action === 'import' && !importable(s, bound(s, grants.value))) throw new ApiError(403)
          detail.value = { source: s, action, match: etag }
        })
      }
      function unbind(row: Account) {
        void run(async (ctx, scope) => {
          const { data, etag } = await ctx.request<Account>('/external-accounts/' + id(row.accountId), { signal: scope })
          scope.throwIfAborted()
          const a = ownAccount(data, ctx.principal.userId)
          if (!etag || a.accountId !== row.accountId || a.externalUserId !== row.externalUserId ||
              a.instanceKey !== row.instanceKey) throw new ApiError(412)
          removal.value = { account: a, match: etag }
        })
      }
      function bind(e: Event) {
        e.preventDefault()
        const form = e.currentTarget as HTMLFormElement
        const proof = consume(form)
        const data = new FormData(form)
        const connectionId = String(data.get('connection') ?? '').trim()
        const externalUserId = String(data.get('actor') ?? '').trim()
        if (!proof || !externalUserId || (admin() && !grants.value.some(g => g.connectionId === connectionId))) {
          error.value = '請確認連線與帳號，重新輸入身分證明。'
          return
        }
        try {
          const body: Schema['ExternalVerification'] = { connectionId: id(connectionId), externalUserId, proof }
          form.reset()
          write('/external-accounts', { method: 'POST', body }, '已綁定來源身分。')
        } catch { error.value = '請輸入有效的組織連線 ID，重新輸入身分證明。' }
      }
      function identities() {
        if (removal.value) {
          const { account, match } = removal.value
          return h('div', { class: 'stack' }, [
            h('strong', '解除 ' + accountName(account) + ' 的綁定？'),
            h('p', '解除後將無法再以此身分存取來源。'),
            h('div', { class: 'row' }, [button('確認解除', () =>
              write('/external-accounts/' + id(account.accountId), { method: 'DELETE', match }, '已解除綁定。')), button('取消', cancel)]),
          ])
        }
        return h('div', { class: 'stack' }, [
          !accounts.value.length && h('p', '尚未綁定來源身分。'),
          ...accounts.value.map(a => h('div', { class: 'sources-line', key: a.accountId }, [
            h('div', [h('strong', accountName(a)), h('small', '驗證時間 ' + time(a.verifiedAt))]),
            button('解除綁定', () => unbind(a)),
          ])),
          admin() && !grants.value.length ? h('p', '目前沒有可讀取的專案授權。') :
            h('form', { class: 'stack narrow', autocomplete: 'off', onSubmit: bind }, [
              h('label', ['組織連線 ID', admin() ? h('select', { name: 'connection', required: true }, [
                h('option', { value: '' }, '選擇已授權連線'),
                ...grants.value.map(g => h('option', { value: g.connectionId }, grantName(g))),
              ]) : h('input', { name: 'connection', required: true, placeholder: '請向管理員取得連線 ID' })]),
              h('label', ['外部使用者 ID', h('input', { name: 'actor', required: true })]),
              secret('身分證明（五分鐘內有效，請勿輸入密碼或 API 金鑰）'),
              h('div', [submit('綁定來源身分')]),
            ]),
        ])
      }
      function manage(d: Detail) {
        const { source: s, action, match } = d
        const path = '/sources/' + id(s.connectionId)
        const grant = bound(s, grants.value)
        return h('div', { class: 'stack' }, [
          h('strong', kinds[s.kind] + ' · ' + s.projectRef),
          action === 'edit' && grant && h(Editor, { grant, current: s, cancel,
            save: body => write(path, { method: 'PUT', body, match }, '已更新來源。') }),
          action === 'remove' && h('div', { class: 'row' }, [
            h('span', '移除後停止同步，外部原單仍會保留。'),
            button('確認移除', () => write(path, { method: 'DELETE', match }, '已移除來源。')), button('取消', cancel),
          ]),
          action === 'import' && h('form', { class: 'stack narrow', onSubmit(e: Event) {
            e.preventDefault()
            const data = new FormData(e.currentTarget as HTMLFormElement)
            try {
              const body = range(String(data.get('from')), String(data.get('until')))
              write(path + '/imports', { method: 'POST', match, body }, '已排入歷史匯入。')
            } catch { error.value = '結束時間須晚於開始時間。' }
          } }, [
            h('p', '依本機時間匯入歷史工單，不觸發自動初判。'),
            h('label', ['開始（含）', h('input', { type: 'datetime-local', name: 'from', required: true })]),
            h('label', ['結束（不含）', h('input', { type: 'datetime-local', name: 'until', required: true })]),
            h('div', { class: 'row' }, [submit('確認匯入'), button('取消', cancel)]),
          ]),
        ])
      }
      function management() {
        if (detail.value) return manage(detail.value)
        if (selected.value) return h('div', { class: 'stack' }, [
          h('strong', grantName(selected.value)),
          h(Editor, { grant: selected.value, cancel,
            save: body => write('/sources', { method: 'POST', body }, '已建立來源。') }),
        ])
        const choices = grants.value.filter(g => modes(g).length && !sources.value.some(s =>
          s.kind !== 'builtin' && s.connectionRef === g.connectionId && s.projectRef === g.resourceRef))
        return h('div', { class: 'stack' }, [
          !sources.value.length && h('p', '尚無來源。'),
          ...sources.value.map(s => {
            const grant = s.kind !== 'builtin' && bound(s, grants.value)
            return h('article', { class: 'sources-line', key: s.connectionId }, [
              h('div', [
                h('strong', kinds[s.kind] + (s.kind === 'builtin' ? '' : ' · ' + s.projectRef)),
                h('small', [badge(health[s.health]), s.kind !== 'builtin' && ' · ' + modeNames[s.mode],
                  s.lastSyncAt && ' · 上次同步 ' + time(s.lastSyncAt)]),
                s.kind !== 'builtin' && h('small', '組織連線 ' + s.connectionRef),
                s.kind !== 'builtin' && !grant && h('small', '缺少有效專案授權，請洽組織管理員。'),
              ]),
              s.kind !== 'builtin' && h('div', { class: 'row' }, [
                grant && modes(grant).length > 0 && button('編輯設定', () => open(s, 'edit')),
                grant && importable(s, grant) && button('歷史匯入', () => open(s, 'import')),
                button('移除來源', () => open(s, 'remove')),
              ]),
            ])
          }),
          h('h2', '新增來源'),
          choices.length ? h('label', ['專案與組織連線', h('select', {
            title: '專案與組織連線', onChange: (e: Event) => selected.value = choices.find(g => g.grantId === (e.target as HTMLSelectElement).value),
          }, [h('option', { value: '' }, '選擇工作區授權'), ...choices.map(g => h('option', { value: g.grantId }, grantName(g)))])]) :
            h('p', '沒有其他可用的專案授權，請洽組織管理員。'),
        ])
      }
      return () => h('section', { class: 'ds-panel stack' }, [
        h('div', { class: 'sources-line' }, [h('h2', profile ? '來源身分' : '來源狀態'),
          button('重新讀取', () => run(load), false, busy.value || signal.aborted)]),
        !profile && h('p', 'Jira 與 GitLab 管理原單與正式結案。'),
        h('div', { role: 'status' }, busy.value ? '處理中…' : message.value),
        error.value && h('div', { role: 'alert', class: 'notice' }, error.value),
        ready.value && h('div', { inert: busy.value }, [profile ? identities() : management()]),
      ])
    },
  })
}

export const Sources = page(false)
export const SourceProfile = page(true)
