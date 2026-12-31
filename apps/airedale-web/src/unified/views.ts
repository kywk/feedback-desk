import type { NodeTarget } from './node-health.ts'
import { defineAsyncComponent, defineComponent, h, ref, type PropType } from 'vue'
import { button, field, select } from './controls.ts'
import { defaultKey, homeSections, pages, partitions, landing, sectionsFor, type Page, type Partition, type Destination } from './routes.ts'
import type { Icon } from './icons.ts'
import { tabLinks } from './layout.ts'
import './context.css'
import './agents.css'
import './workflow.css'
import { WorkBoard } from './work-board.ts'
import { Desk, type DeskMemory } from './desk.ts'
import { Intake, type WorkspaceRequest } from './intake.ts'
import { Sources, SourceProfile } from './sources.ts'
import { Cases } from './cases.ts'
import { Knowledge } from './knowledge.ts'
import { ApiError, externalSources, id, type Schema } from './api.ts'
import { Monitor } from './monitor.ts'
import { Workspace } from './workspace.ts'
import { Members, type MembershipMemory } from './members.ts'
import { Integration } from './integration.ts'
import { Providers } from './providers.ts'
import { Identity } from './identity.ts'
import { Policy } from './policy.ts'
import { Retention } from './retention.ts'
import { Vault } from './vault.ts'
import { copy } from '../locales/views.ts'
import { note } from '../locale.ts'
import { notices } from '../locales/operations.ts'
import { states } from './loading.ts'

const ContextCenter = defineAsyncComponent({ ...states, loader: () => import('./context.ts').then(m => m.ContextCenter) })
const Workflow = defineAsyncComponent({ ...states, loader: () => import('./workflow.ts').then(m => m.Workflow) })
const Agents = defineAsyncComponent({ ...states, loader: () => import('./agents.ts').then(m => m.Agents) })
const Metrics = defineAsyncComponent({ ...states, loader: () => import('./metrics.ts').then(m => m.Metrics) })
const Notifications = defineAsyncComponent({ ...states, loader: () => import('./notifications.ts').then(m => m.Notifications) })

export { createHub } from './hub.ts'

export type PageContext = Destination & {
  workspace: Schema['Workspace']
  principal: Schema['Principal']
  allowed: Set<Page>
  go: (page: Page, filter?: string, ticketId?: string) => void
  request: WorkspaceRequest
  signal: AbortSignal
  desk: DeskMemory
  setDirty?: (value: boolean) => void
  nodeTarget?: NodeTarget
  traceNode?: (node: NodeTarget) => void
  origin?: { ticketId: string; visitId: string; decisionId?: string; back: () => void }
}

export type SetupContext = {
  groupReceipts: Map<string, Schema['OrganizationGroupReceiptLookup']>
  editInWorkspace: (space: string, userId: string) => void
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
  memberTarget?: string
  memberships: MembershipMemory
  workspaceAdmin: boolean
  reload: () => void
}

const panels = {
  agents: Agents, workspace: Workspace, members: Members, integration: Integration, providers: Providers,
  policy: Policy, retention: Retention, identity: Identity, vault: Vault,
}

const partitionIcons: Record<Partition, Icon> = {
  agents: 'spark', workspace: 'settings', members: 'person', integration: 'link', providers: 'spark',
  policy: 'review', retention: 'clock', identity: 'key', vault: 'lock',
}

export function content(ctx: AdminContext) {
  const { page, workspace, principal, allowed, go } = ctx
  if (page === 'board') return allowed.has('board') && allowed.has('tickets') ? h(WorkBoard, { ctx }) : null
  if (page === 'context') return allowed.has('context') ? h(ContextCenter, { ctx }) : null
  if (page === 'workflow') return allowed.has('workflow') && ctx.workspaceAdmin ? h(Workflow, { ctx }) : null
  if (page === 'metrics') return allowed.has('metrics') ? h(Metrics, { ctx }) : null
  if (page === 'tasks' || page === 'runs') return h(Monitor, { ctx })
  if (page === 'settings' || page === 'system') {
    const options = sectionsFor(page, ctx.orgAdmin)
    const current = options.find(key => key === ctx.filter) ?? options[0]
    return [
      tabLinks(copy.partitions(pages[page]), options.map(key => ({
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
    const notifications = allowed.has('profile') && !!workspace.roles?.length
    const preferred = landing(allowed, localStorage.getItem(key))
    return [
      h('div', { class: 'row' }, [
        h('strong', principal.displayName), h('span', workspace.name), h('div', { class: 'grow' }),
        page === 'home' && notifications && button(notices.inbox, () => go('profile')),
        allowed.has('new') && button(pages.new, () => go('new'), true),
      ]),
      page === 'profile' && notifications && h(Notifications, { ctx }),
      page === 'profile' && !!workspace.roles?.includes('developer') && h(Agents, { ctx }),
      page === 'profile' && h(SourceProfile, { ctx }),
      page === 'profile' && h(Identity, { ctx }),
      page === 'home' && homeSections(allowed).map(section =>
        h('section', { class: 'ds-panel stack' }, [
          h('h2', section.title),
          h('div', { class: 'row' }, section.actions
            .map(([label, target, filter]) => button(label, () => go(target, filter)))),
        ])),
      h('label', { class: 'narrow' }, [copy.defaultHome,
        select(copy.defaultHome, preferred,
          Array.from(allowed, value => ({ value, label: pages[value] })), page => localStorage.setItem(key, page)),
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
    const message = note()
    const { signal, request } = ctx
    async function load() {
      if (busy.value || signal.aborted) return
      busy.value = true
      sources.value = []
      binding.value = external.value = revision.value = ''
      message.value = ''
      try {
        sources.value = await externalSources(request, signal)
        if (!sources.value.length) message.value = () => copy.noSources
      } catch {
        message.value = () => copy.sourcesFailed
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
          message.value = () => copy.denied
        } else message.value = e instanceof ApiError && e.status === 412
          ? () => copy.changed : () => copy.uncertain
      } finally { busy.value = false }
    }
    return () => h('details', { class: 'ds-panel narrow' }, [
      h('summary', copy.heading),
      h('p', copy.hint),
      button(copy.findSources, load, false, busy.value),
      message.value && h('p', { role: 'status' }, message.value),
      !!sources.value.length && h('fieldset', { class: 'stack', disabled: busy.value }, [
        select(copy.source, binding.value, [{ value: '', label: copy.chooseSource },
          ...sources.value.map(s => ({ value: s.connectionId, label: s.kind + ' · ' + s.name }))],
          v => { binding.value = v; external.value = revision.value = '' }),
        field(copy.externalId, external.value, v => external.value = v),
        field(copy.revision, revision.value, v => revision.value = v),
        button(copy.submit, submit, true, !binding.value || !external.value.trim() || !revision.value.trim()),
      ]),
    ])
  },
})
