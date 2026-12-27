import { defineComponent, h, ref, type PropType } from 'vue'
import { loginPoster } from '@airedale/ui'
import art from '../brand/login-art.png'
import mark from '../brand/mark.svg'
import { button, field, select } from './controls.ts'
import { homeSections, pages, pageFor, partitions, preferredPage, sectionsFor, type Page, type Destination } from './routes.ts'
import { Desk, type DeskMemory } from './desk.ts'
import { Intake, type WorkspaceRequest } from './intake.ts'
import { Sources, SourceProfile } from './sources.ts'
import { Cases } from './cases.ts'
import { Knowledge } from './knowledge.ts'
import { ApiError, externalSources, id, type Schema } from './api.ts'
import { Metrics } from './metrics.ts'
import { Monitor } from './monitor.ts'
import { Workspace } from './workspace.ts'
import { Members } from './members.ts'
import { Integration } from './integration.ts'
import { Providers } from './providers.ts'
import { Identity } from './identity.ts'
import { Policy } from './policy.ts'
import { Retention } from './retention.ts'
import { Vault } from './vault.ts'

export const title = (label: string) => h('h1', { tabindex: -1 }, label)
export function loginView(error: string, submit: (body: Schema['LocalLogin']) => void, oidc: (providerId: string) => void) {
  return h('main', { class: 'login-shell' }, [
    loginPoster('Airedale', '報案、追蹤與團隊協作', art),
    h('section', { class: 'login-card' }, [
      h('img', { src: mark, alt: '', width: 44 }),
      title('登入 Airedale'),
      error && h('p', { class: 'notice', role: 'alert' }, error),
      h('form', { class: 'stack', onSubmit(e: Event) {
        e.preventDefault()
        const form = e.currentTarget as HTMLFormElement
        const data = new FormData(form)
        form.reset()
        submit({ login: String(data.get('login')).trim(), password: String(data.get('password')) })
      } }, [
        h('label', ['帳號', h('input', { name: 'login', autocomplete: 'username', required: true })]),
        h('label', ['密碼', h('input', { name: 'password', type: 'password', autocomplete: 'current-password', required: true })]),
        h('button', { type: 'submit', class: 'primary' }, '登入'),
      ]),
      h('details', [
        h('summary', '使用組織帳號登入（OIDC）'),
        h('form', { class: 'stack', onSubmit(e: Event) {
          e.preventDefault()
          oidc(String(new FormData(e.currentTarget as HTMLFormElement).get('provider')).trim())
        } }, [
          h('label', ['身分提供者 ID', h('input', { name: 'provider', required: true })]),
          h('button', { type: 'submit' }, '前往組織登入'),
        ]),
      ]),
      h('div', { class: 'row' }, [
        h('a', { href: '#/public' }, '公開報案'), h('a', { href: '#/lookup' }, '限單查詢'),
      ]),
    ]),
  ])
}

export type PageContext = Destination & {
  workspace: Schema['Workspace']
  principal: Schema['Principal']
  allowed: Set<Page>
  go: (page: Page, filter?: string, ticketId?: string) => void
  request: WorkspaceRequest
  signal: AbortSignal
  desk: DeskMemory
}

export type SetupContext = {
  principal: Schema['Principal']
  organization?: Schema['Organization']
  orgAdmin: boolean
  signal: AbortSignal
  orgRequest: WorkspaceRequest
  platformRequest: WorkspaceRequest
  refreshDirectory: () => void
  invalidate: () => void
}

export type AdminContext = PageContext & SetupContext & {
  organization: Schema['Organization']
  workspaceAdmin: boolean
  reload: () => void
}

const panels = {
  workspace: Workspace, members: Members, integration: Integration, providers: Providers,
  policy: Policy, retention: Retention, identity: Identity, vault: Vault,
}

export function defaultKey(user: string, space: string) {
  return 'airedale.home.' + user + '.' + space
}

export function content(ctx: AdminContext) {
  const { page, workspace, principal, allowed, go } = ctx
  if (page === 'metrics') return h(Metrics, { ctx })
  if (page === 'tasks' || page === 'runs') return h(Monitor, { ctx })
  if (page === 'settings' || page === 'system') {
    const options = sectionsFor(page, ctx.orgAdmin)
    const current = options.find(key => key === ctx.filter) ?? 'workspace'
    return [
      h('div', { class: 'row', role: 'group', 'aria-label': pages[page] + '分區' },
        options.map(key => h('button', {
          type: 'button', 'aria-pressed': key === current, onClick: () => go(page, key),
        }, partitions[key]))),
      h(panels[current], { ctx, key: current }),
    ]
  }
  if (page === 'sources') return h(Sources, { ctx })
  if (page === 'cases') return h(Cases, { ctx })
  if (page === 'knowledge' || page === 'documents') return h(Knowledge, { ctx, key: page })
  if (page === 'new') return [h(ExternalIntake, { ctx }), h(Intake, { space: workspace.workspaceId, product: workspace.defaultProductId, authorized: ctx.request,
    track: (ticketId: string) => go('reports', undefined, ticketId) })]
  if (page === 'home' || page === 'profile') {
    const key = defaultKey(principal.userId, workspace.workspaceId)
    const preferred = preferredPage(allowed, localStorage.getItem(key))
    return [
      h('div', { class: 'row' }, [
        h('strong', principal.displayName), h('span', workspace.name), h('div', { class: 'grow' }),
        allowed.has('new') && button('我要報案', () => go('new'), true),
      ]),
      page === 'profile' && h(SourceProfile, { ctx }),
      page === 'profile' && h(Identity, { ctx }),
      page === 'home' && homeSections(allowed).map(section =>
        h('section', { class: 'panel stack' }, [
          h('h2', section.title),
          h('div', { class: 'row' }, section.actions
            .map(([label, target, filter]) => button(label, () => go(target, filter)))),
        ])),
      h('label', { class: 'narrow' }, ['預設首頁',
        select('預設首頁', pages[preferred],
          Array.from(allowed, k => pages[k]), label => localStorage.setItem(key, pageFor(label)!)),
      ]),
    ]
  }
  return h(Desk, { ctx })
}

const ExternalIntake = defineComponent({
  props: { ctx: { type: Object as PropType<PageContext>, required: true } },
  setup({ ctx }) {
    const sources = ref<Schema['SourceSummary'][]>([])
    const binding = ref('')
    const external = ref('')
    const revision = ref('')
    const busy = ref(false)
    const message = ref('')
    const { signal, request } = ctx
    async function load() {
      if (busy.value || signal.aborted) return
      busy.value = true
      sources.value = []
      binding.value = external.value = revision.value = message.value = ''
      try {
        sources.value = await externalSources(request, signal)
        if (!sources.value.length) message.value = '沒有可用來源，請先在個人設定綁定外部帳號。'
      } catch {
        message.value = '無法讀取來源，請重新查詢。'
      } finally { busy.value = false }
    }
    async function submit() {
      if (busy.value || signal.aborted || !sources.value.some(s => s.connectionId === binding.value)
        || !external.value.trim() || !revision.value.trim()) return
      busy.value = true
      message.value = ''
      const body: Schema['ExternalReference'] = {
        connectionId: binding.value, externalId: external.value.trim(), sourceRevision: revision.value.trim(),
      }
      try {
        const { data } = await request<Schema['TicketReceipt']>('/tickets', { method: 'POST', body, expected: 202, signal })
        signal.throwIfAborted()
        if (data.state !== 'accepted') throw new ApiError(409)
        ctx.go(ctx.allowed.has('tickets') ? 'tickets' : 'reports', undefined, id(data.ticketId))
      } catch (e) {
        revision.value = ''
        if (e instanceof ApiError && [401, 403, 404].includes(e.status)) {
          sources.value = []
          binding.value = external.value = ''
          message.value = '無法存取原單，請重新查詢來源。'
        } else message.value = e instanceof ApiError && e.status === 412
          ? '原單已變更，請核對最新版本。' : '無法確認受理結果，請先查詢工單清單。'
      } finally { busy.value = false }
    }
    return () => h('details', { class: 'panel narrow' }, [
      h('summary', '引用既有 Jira 或 GitLab 原單'),
      h('p', '請從來源取得原單識別碼與版本。結案和重開由來源系統處理。'),
      button('查詢可用來源', load, false, busy.value),
      message.value && h('p', { role: 'status' }, message.value),
      !!sources.value.length && h('fieldset', { class: 'stack', disabled: busy.value }, [
        select('外部來源', binding.value, [{ value: '', label: '請選擇來源' },
          ...sources.value.map(s => ({ value: s.connectionId, label: s.kind + ' · ' + s.name }))],
          v => { binding.value = v; external.value = revision.value = '' }),
        field('原單識別碼', external.value, v => external.value = v),
        field('來源版本', revision.value, v => revision.value = v),
        button('引用原單', submit, true, !binding.value || !external.value.trim() || !revision.value.trim()),
      ]),
    ])
  },
})
