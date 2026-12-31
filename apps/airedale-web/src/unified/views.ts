import { defineComponent, h, ref, type PropType } from 'vue'
import { button, field, select } from './controls.ts'
import { defaultKey, homeSections, pages, pageFor, partitions, preferredPage, sectionsFor, type Page, type Partition, type Destination } from './routes.ts'
import type { Icon } from './icons.ts'
import { tabLinks } from './layout.ts'
import { ContextCenter } from './context.ts'
import './context.css'
import { Agents } from './agents.ts'
import './agents.css'
import { Workflow } from './workflow.ts'
import './workflow.css'
import { WorkBoard } from './work-board.ts'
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
  agents: Agents, workspace: Workspace, members: Members, integration: Integration, providers: Providers,
  policy: Policy, retention: Retention, identity: Identity, vault: Vault,
}

const partitionIcons: Record<Partition, Icon> = {
  agents: 'spark', workspace: '工作區設定', members: 'person', integration: 'link', providers: 'spark',
  policy: 'review', retention: 'clock', identity: 'key', vault: 'lock',
}

export function content(ctx: AdminContext) {
  const { page, workspace, principal, allowed, go } = ctx
  if (page === 'board') return allowed.has('board') && allowed.has('tickets') ? h(WorkBoard, { ctx }) : null
  if (page === 'context') return allowed.has('context') ? h(ContextCenter, { ctx }) : null
  if (page === 'workflow') return allowed.has('workflow') && ctx.workspaceAdmin ? h(Workflow, { ctx }) : null
  if (page === 'metrics') return h(Metrics, { ctx })
  if (page === 'tasks' || page === 'runs') return h(Monitor, { ctx })
  if (page === 'settings' || page === 'system') {
    const options = sectionsFor(page, ctx.orgAdmin)
    const current = options.find(key => key === ctx.filter) ?? options[0]
    return [
      tabLinks(pages[page] + '分區', options.map(key => ({
        key, label: partitions[key], icon: partitionIcons[key],
        href: '#/' + workspace.workspaceId + '/' + page + '?filter=' + key,
      })), current),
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
      page === 'profile' && !!workspace.roles?.includes('developer') && h(Agents, { ctx }),
      page === 'profile' && h(SourceProfile, { ctx }),
      page === 'profile' && h(Identity, { ctx }),
      page === 'home' && homeSections(allowed).map(section =>
        h('section', { class: 'ds-panel stack' }, [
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

export const PageContent = defineComponent({
  props: { ctx: { type: Object as PropType<AdminContext>, required: true } },
  setup: p => () => content(p.ctx),
})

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
    return () => h('details', { class: 'ds-panel narrow' }, [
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
