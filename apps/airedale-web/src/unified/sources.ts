import { defineComponent, h, onBeforeUnmount, ref, shallowRef, watch, type PropType } from 'vue'
import { ApiError, id, type Schema, type Options } from './api.ts'
import type { PageContext } from './views.ts'
import { badge, button, mark, time } from './controls.ts'
import { bound, eligible, importable, list, modes, ownAccount, range, sourceView,
  type Account, type External, type Grant, type Source } from './sources-data.ts'
import { consume, Editor, modeNames, secret, submit } from './sources-editor.ts'
import './sources.css'
import { copy, kinds } from '../locales/sources.ts'
import { common } from '../locales/common.ts'
import { type Text, note } from '../locale.ts'

const health = {
  ready: mark('check', () => copy.ready, 'success'), degraded: mark('alert', () => copy.degraded, 'warning'),
  unavailable: mark('alert', () => common.unavailable, 'danger'), disabled: mark('pause', () => common.disabled), unknown: mark('question', () => copy.unknown),
}
const grantName = (g: Grant) => g.resourceRef + ' · ' + g.connectionId
const accountName = (a: Account) => copy.account(a.externalUserId, a.accountId.slice(-8))
const props = { ctx: { type: Object as PropType<PageContext>, required: true } } as const
type Action = 'edit' | 'remove' | 'import'
type Detail = { source: External; match: string; action: Action }

function page(profile: boolean) {
  return defineComponent({
    name: profile ? 'SourceProfile' : 'Sources',
    props,
    setup(p) {
      const busy = ref(false), ready = ref(false), message = note(), error = note()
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
          error.value = [401, 403, 404].includes(code) ? () => copy.accessChanged :
            [409, 412, 428].includes(code) ? () => copy.conflict :
            [400, 422].includes(code) ? (profile ? () => copy.checkIdentity : () => copy.checkSource) :
              () => copy.uncertain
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

      function write(path: string, options: Options, success: Text) {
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
          error.value = () => copy.needProof
          return
        }
        try {
          const body: Schema['ExternalVerification'] = { connectionId: id(connectionId), externalUserId, proof }
          form.reset()
          write('/external-accounts', { method: 'POST', body }, () => copy.linked)
        } catch { error.value = () => copy.needConnection }
      }
      function identities() {
        if (removal.value) {
          const { account, match } = removal.value
          return h('div', { class: 'stack' }, [
            h('strong', copy.unlinkTitle(accountName(account))),
            h('p', copy.unlinkHint),
            h('div', { class: 'row' }, [button(copy.confirmUnlink, () =>
              write('/external-accounts/' + id(account.accountId), { method: 'DELETE', match }, () => copy.unlinked)), button(common.cancel, cancel)]),
          ])
        }
        return h('div', { class: 'stack' }, [
          !accounts.value.length && h('p', copy.noIdentity),
          ...accounts.value.map(a => h('div', { class: 'sources-line', key: a.accountId }, [
            h('div', [h('strong', accountName(a)), h('small', copy.verifiedAt(time(a.verifiedAt)))]),
            button(copy.unlink, () => unbind(a)),
          ])),
          admin() && !grants.value.length ? h('p', copy.noGrant) :
            h('form', { class: 'stack narrow', autocomplete: 'off', onSubmit: bind }, [
              h('label', [copy.connectionId, admin() ? h('select', { name: 'connection', required: true }, [
                h('option', { value: '' }, copy.chooseConnection),
                ...grants.value.map(g => h('option', { value: g.connectionId }, grantName(g))),
              ]) : h('input', { name: 'connection', required: true, placeholder: copy.askAdmin })]),
              h('label', [copy.externalUser, h('input', { name: 'actor', required: true })]),
              secret(copy.proof),
              h('div', [submit(copy.link)]),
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
            save: body => write(path, { method: 'PUT', body, match }, () => copy.updated) }),
          action === 'remove' && h('div', { class: 'row' }, [
            h('span', copy.removeHint),
            button(copy.confirmRemove, () => write(path, { method: 'DELETE', match }, () => copy.removed)), button(common.cancel, cancel),
          ]),
          action === 'import' && h('form', { class: 'stack narrow', onSubmit(e: Event) {
            e.preventDefault()
            const data = new FormData(e.currentTarget as HTMLFormElement)
            try {
              const body = range(String(data.get('from')), String(data.get('until')))
              write(path + '/imports', { method: 'POST', match, body }, () => copy.importQueued)
            } catch { error.value = () => copy.needRange }
          } }, [
            h('p', copy.importHint),
            h('label', [copy.from, h('input', { type: 'datetime-local', name: 'from', required: true })]),
            h('label', [copy.until, h('input', { type: 'datetime-local', name: 'until', required: true })]),
            h('div', { class: 'row' }, [submit(copy.confirmImport), button(common.cancel, cancel)]),
          ]),
        ])
      }
      function management() {
        if (detail.value) return manage(detail.value)
        if (selected.value) return h('div', { class: 'stack' }, [
          h('strong', grantName(selected.value)),
          h(Editor, { grant: selected.value, cancel,
            save: body => write('/sources', { method: 'POST', body }, () => copy.created) }),
        ])
        const choices = grants.value.filter(g => modes(g).length && !sources.value.some(s =>
          s.kind !== 'builtin' && s.connectionRef === g.connectionId && s.projectRef === g.resourceRef))
        return h('div', { class: 'stack' }, [
          !sources.value.length && h('p', copy.noSources),
          ...sources.value.map(s => {
            const grant = s.kind !== 'builtin' && bound(s, grants.value)
            return h('article', { class: 'sources-line', key: s.connectionId }, [
              h('div', [
                h('strong', kinds[s.kind] + (s.kind === 'builtin' ? '' : ' · ' + s.projectRef)),
                h('small', [badge(health[s.health]), s.kind !== 'builtin' && ' · ' + modeNames[s.mode],
                  s.lastSyncAt && copy.syncedAt(time(s.lastSyncAt))]),
                s.kind !== 'builtin' && h('small', copy.connection(s.connectionRef)),
                s.kind !== 'builtin' && !grant && h('small', copy.missingGrant),
              ]),
              s.kind !== 'builtin' && h('div', { class: 'row' }, [
                grant && modes(grant).length > 0 && button(copy.edit, () => open(s, 'edit')),
                grant && importable(s, grant) && button(copy.importHistory, () => open(s, 'import')),
                button(copy.remove, () => open(s, 'remove')),
              ]),
            ])
          }),
          h('h2', copy.add),
          choices.length ? h('label', [copy.project, h('select', {
            title: copy.project, onChange: (e: Event) => selected.value = choices.find(g => g.grantId === (e.target as HTMLSelectElement).value),
          }, [h('option', { value: '' }, copy.chooseGrant), ...choices.map(g => h('option', { value: g.grantId }, grantName(g)))])]) :
            h('p', copy.noChoices),
        ])
      }
      return () => h('section', { class: 'ds-panel stack' }, [
        h('div', { class: 'sources-line' }, [h('h2', profile ? copy.identities : copy.states),
          button(common.reload, () => run(load), false, busy.value || signal.aborted)]),
        !profile && h('p', copy.hint),
        h('div', { role: 'status' }, busy.value ? common.working : message.value),
        error.value && h('div', { role: 'alert', class: 'notice' }, error.value),
        ready.value && h('div', { inert: busy.value }, [profile ? identities() : management()]),
      ])
    },
  })
}

export const Sources = page(false)
export const SourceProfile = page(true)
