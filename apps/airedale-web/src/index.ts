import { createApp, defineAsyncComponent, defineComponent, h, nextTick, onErrorCaptured, onMounted, onUnmounted, ref, shallowRef, watch } from 'vue'
import '@airedale/ui/style.css'
import './unified/style.css'
import { ApiError, directory, id, identity, organizationAdmin, request, scopedRequest, uuid, verify, type Schema } from './unified/api.ts'
import { button, select } from './unified/controls.ts'
import type { WorkspaceRequest } from './unified/intake.ts'
import { loginView, oidcChallenge, title } from './unified/login.ts'
import { Sidebar } from './unified/navigation.ts'
import { DisplayButton } from './unified/preferences.ts'
import { defaultKey, desktopRoute, pages, permitted, landing, publicRoute, resolve, taskMenu, type Page } from './unified/routes.ts'
import type { AdminContext, SetupContext } from './unified/views.ts'
import type { NodeTarget } from './unified/node-health.ts'
import type { createHub, HubMemory } from './unified/hub.ts'
import { hub as labels } from './locales/hub.ts'
import { copy } from './locales/shell.ts'
import { common } from './locales/common.ts'
import { locale, note, type Text } from './locale.ts'
import { states, failure } from './unified/loading.ts'

// Shared components apply after the page styles and stay out of the login path.
const styled = async <T>(page: Promise<T>) => {
  const [module] = await Promise.all([page, page.then(() => import('@airedale/ui/dogstack.css'))])
  return module
}
const loadPages = () => styled(import('./unified/views.ts'))
const loadEntry = () => styled(import('./unified/intake.ts'))
const PageContent = defineAsyncComponent({ ...states, loader: () => loadPages().then(m => m.PageContent) })
const PublicEntry = defineAsyncComponent({ ...states, loader: () => loadEntry().then(m => m.PublicEntry) })
const OrganizationMembers = defineAsyncComponent({ ...states, loader: () => styled(import('./unified/members.ts')).then(m => m.Members) })
const WorkspaceSetup = defineAsyncComponent({ ...states, loader: () => styled(import('./unified/workspace.ts')).then(m => m.WorkspaceSetup) })

// A page that cannot render, such as on an unexpected response, is replaced by
// an alert while navigation keeps working. Only setup and render errors (Vue
// codes 0 and 1) leave a page unusable; failed event handlers keep their input.
const Guard = defineComponent({
  setup(_, { slots }) {
    const broken = ref(false)
    onErrorCaptured((e, _instance, info) => {
      if (!/(setup|render) function|#runtime-[01]$/.test(info)) return
      console.error(e)
      broken.value = true
      return false
    })
    return () => broken.value ? failure(copy.broken) : slots.default!()
  },
})

type Frame = Pick<AdminContext, 'page' | 'workspace' | 'allowed' | 'orgAdmin'> & { platformAdmin: boolean }

const Shell = defineComponent({
  setup() {
    const phase = ref<'login' | 'public' | 'busy' | 'choose' | 'workspace'>('login')
    const error = note()
    const entry = ref({ space: '', product: '', lookup: false })
    const orgs = shallowRef<Schema['Organization'][]>([])
    const spaces = shallowRef<Schema['WorkspaceSummary'][]>([])
    const org = ref('')
    const context = shallowRef<AdminContext>()
    const setup = shallowRef<SetupContext>()
    // Navigation of the current workspace. It holds no case data and stays
    // mounted while a page change is verified again.
    const frame = shallowRef<Frame>()
    const signing = ref(false)
    let account = ''
    let desk: AdminContext['desk'] = {}
    let session: Schema['Session'] | undefined
    let scope = new AbortController()
    let expiry: number | undefined
    let pending = location.hash
    let checking = 0
    const hub = shallowRef<ReturnType<typeof createHub>>()
    let memory: HubMemory = {}
    const memberships: AdminContext['memberships'] = new Map()
    const groupReceipts: SetupContext['groupReceipts'] = new Map()
    const showMembers = ref(false)
    let dirty = false
    type Choice = {
      space: string
      initial: boolean
      member?: string
      node?: NodeTarget
      item?: { ticketId: string; workItemId: string; visitId: string; decisionId?: string }
    }
    const switching = shallowRef<Choice>()
    function canLeave() {
      return !dirty || window.confirm(labels.discard)
    }
    function edited(event: Event) {
      if ((event.target as Element).closest('.access-panel')) return
      if (frame.value && !['overview', 'spaces'].includes(frame.value.page) &&
          (event.target as Element).matches('input,textarea,select,[contenteditable]')) dirty = true
    }

    function replace(hash: string) {
      history.replaceState(null, '', location.pathname + hash)
    }
    function rename() {
      const heading = document.querySelector('h1')
      document.title = heading ? copy.tab(heading.textContent) : 'Airedale'
      return heading
    }
    const focus = () => nextTick(() => rename()?.focus())
    watch(locale, () => nextTick(rename))
    function resetPage(hold?: 'frame' | 'login') {
      scope.abort()
      switching.value = undefined
      hub.value = undefined
      dirty = false
      scope = new AbortController()
      context.value = undefined
      setup.value = undefined
      showMembers.value = false
      checking = 0
      if (hold !== 'frame') {
        desk = {}
        frame.value = undefined
      }
      signing.value = hold === 'login'
      if (!hold) phase.value = 'busy'
      error.value = ''
      return scope.signal
    }
    function clear(message: Text = '', redirect = true) {
      resetPage()
      clearTimeout(expiry)
      if (session) account = ''
      memory = {}
      memberships.clear()
      groupReceipts.clear()
      session = undefined
      orgs.value = []
      spaces.value = []
      org.value = ''
      pending = ''
      error.value = message
      phase.value = 'login'
      if (redirect) replace('#/login')
      focus()
    }
    function fail(e: unknown) {
      clear(e instanceof ApiError && [401, 403, 404, 412].includes(e.status)
        ? () => copy.unconfirmed : () => copy.unreachable)
    }
    async function transition(run: (signal: AbortSignal) => Promise<void>, hold?: 'frame' | 'login') {
      const signal = resetPage(hold)
      try {
        await run(signal)
        if (!signal.aborted) focus()
      } catch (e) {
        if (!signal.aborted) fail(e)
      }
    }
    function install(next: Schema['Session']) {
      const remaining = Date.parse(next.expiresAt) - Date.now()
      if (!(remaining > 0) || !next.accessToken || !next.userId || (session && next.userId !== session.userId))
        throw new ApiError(401)
      desk = {}
      session = next
      clearTimeout(expiry)
      expiry = window.setTimeout(() => clear(() => copy.expired), remaining)
    }
    function denied(e: ApiError) {
      if (e.status === 401) fail(e)
      else void refresh(true)
    }
    function access(signal: AbortSignal, principal: Schema['Principal'], orgAdmin: boolean): SetupContext {
      const organization = orgs.value.find(o => o.organizationId === org.value)
      const sendOrg = organization && scopedRequest(signal, session!, '/organizations/' + id(organization.organizationId), denied)
      const blocked: WorkspaceRequest = async () => { throw new ApiError(403) }
      return {
        principal, organization, orgAdmin, signal, groupReceipts,
        editInWorkspace: (space, userId) => {
          if (!signal.aborted && orgAdmin) enter(id(space), undefined, undefined, id(userId))
        },
        orgRequest: (path, options) => sendOrg && (orgAdmin || (principal.platformAdmin && path === ''))
          ? sendOrg(path, options) : blocked(path, options),
        platformRequest: principal.platformAdmin ? scopedRequest(signal, session!, '', denied) : blocked,
        refreshDirectory: () => { if (!signal.aborted) transition(loadDirectory) },
        invalidate: () => { if (!signal.aborted) fail(new ApiError(401)) },
      }
    }
    async function loadDirectory(signal: AbortSignal) {
      const rows = await directory<Schema['Organization']>(signal, '/organizations', session!.accessToken)
      signal.throwIfAborted()
      orgs.value = rows
      await choose(signal, rows.find(o => o.organizationId === org.value)?.organizationId ?? rows[0]?.organizationId ?? '')
    }
    async function choose(signal: AbortSignal, organizationId: string) {
      const [{ principal }, orgAdmin, listed] = await Promise.all([
        identity(signal, session!),
        organizationAdmin(signal, session!, organizationId),
        organizationId ? directory<Schema['WorkspaceSummary']>(signal, '/organizations/' + id(organizationId) + '/workspaces',
          session!.accessToken).then(rows => ({ rows, failure: undefined }), (failure: unknown) => ({ rows: [], failure })) : undefined,
      ])
      signal.throwIfAborted()
      if (org.value !== organizationId) {
        memory = {}
        memberships.clear()
        groupReceipts.clear()
      }
      org.value = organizationId
      spaces.value = listed?.rows.filter(row => row.organizationId === organizationId && uuid.test(row.workspaceId)) ?? []
      if (listed?.failure) {
        // A platform administrator can list an organization without being a member.
        const e = listed.failure
        if (!(e instanceof ApiError) || ![403, 404].includes(e.status)) throw e
        if (!principal.platformAdmin) {
          orgs.value = orgs.value.filter(o => o.organizationId !== organizationId)
          org.value = ''
        }
      }
      setup.value = access(signal, principal, orgAdmin && !!org.value)
      replace('#/choose')
      phase.value = 'choose'
    }
    function login(body: Schema['LocalLogin'] | Schema['OidcCallback']) {
      return transition(async signal => {
        const path = 'login' in body ? '/auth/local' : '/auth/oidc/callback'
        if ('login' in body) account = body.login
        try {
          const { data } = await request<Schema['Session']>(signal, path, { method: 'POST', body })
          signal.throwIfAborted()
          install(data)
        } catch (e) {
          if (signal.aborted || !('login' in body) || !(e instanceof ApiError) || e.status !== 401) throw e
          // Keep the requested page for the next attempt.
          const link = pending
          clear(() => copy.wrongPassword)
          pending = link
          return
        }
        await loadDirectory(signal)
      }, 'login')
    }
    function oidc(providerId: string) {
      return transition(async signal => {
        const { url } = await oidcChallenge(signal, providerId)
        signal.throwIfAborted()
        location.assign(url)
      }, 'login')
    }
    function logout() {
      const current = session!
      clear()
      transition(async signal => {
        const { match } = await identity(signal, current)
        await request(signal, '/auth/session', { method: 'DELETE', token: current.accessToken, match })
        if (!signal.aborted) clear()
      })
    }
    function workspaceTransition(run: (signal: AbortSignal) => Promise<void>, hold?: 'frame') {
      transition(async signal => {
        try {
          await run(signal)
        } catch (e) {
          if (signal.aborted || !(e instanceof ApiError) || ![403, 404].includes(e.status)) throw e
          pending = ''
          await transition(async next => {
            await loadDirectory(next)
            if (!next.aborted) error.value = () => copy.accessChanged
          })
        }
      }, hold)
    }
    // A sent exchange owns the credential until its response arrives. Later choices
    // replace only the destination, never the in-flight request.
    function enter(space: string, item?: Schema['OverviewItem'], node?: NodeTarget, member?: string) {
      if (!spaces.value.some(row => row.workspaceId === space) || !canLeave()) return
      const choice: Choice = { space, node, member, initial: phase.value === 'choose', item: item && {
        ticketId: item.ticketId, workItemId: item.workItemId, visitId: item.visitId,
        decisionId: item.responsibility.target === 'decision' ? id(item.responsibility.decisionId) : undefined,
      } }
      if (switching.value) {
        switching.value = choice
        return
      }
      workspaceTransition(async signal => {
        switching.value = choice
        const link = pending
        pending = ''
        let exchanged: string | undefined
        while (switching.value) {
          const target: Choice = switching.value
          const current = session!
          const { match, principal } = await identity(signal, current)
          signal.throwIfAborted()
          if (exchanged && (principal.workspaceId !== exchanged || principal.organizationId !== org.value))
            throw new ApiError(403)
          if (target !== switching.value) continue
          try {
            const { data } = await request<Schema['Session']>(signal, '/auth/session/workspace', {
              method: 'POST', token: current.accessToken, match, body: { workspaceId: target.space },
            })
            signal.throwIfAborted()
            install(data)
            exchanged = target.space
          } catch (e) {
            if (e instanceof ApiError && e.status === 412) {
              await identity(signal, current)
              throw new ApiError(403)
            }
            if (target !== switching.value && e instanceof ApiError && [403, 404].includes(e.status)) continue
            throw e
          }
          if (target !== switching.value) continue
          const hash = target.member ? '#/' + target.space + '/settings?filter=members'
            : target.initial ? link : target.node ? '#/' + target.space + '/tasks' : '#/' + target.space + '/board' +
            (target.item ? '/' + id(target.item.workItemId) : '')
          try {
            await open(signal, target.space, hash, target)
          } catch (e) {
            if (target !== switching.value && e instanceof ApiError && [403, 404].includes(e.status)) continue
            throw e
          }
          signal.throwIfAborted()
          if (target === switching.value) switching.value = undefined
        }
      })
    }
    function navigate(page: Page) {
      if (canLeave()) go(page)
    }
    function go(page: Page, filter?: string, ticketId?: string) {
      const at = frame.value
      if (!at || !at.allowed.has(page)) return
      const hash = '#/' + at.workspace.workspaceId + '/' + page + (ticketId ? '/' + id(ticketId) : '')
        + (filter ? '?filter=' + encodeURIComponent(filter) : '')
      history.pushState(null, '', hash)
      route()
    }
    async function open(signal: AbortSignal, space: string, hash: string, target?: Choice, node = target?.node) {
      const current = session!
      const { principal, workspace, orgAdmin } = await verify(signal, current, org.value, space)
      signal.throwIfAborted()
      if (target && target !== switching.value) return
      if (target?.member && (!orgAdmin || !workspace.roles.includes('workspace_admin'))) throw new ApiError(403)
      const previous = frame.value
      if (previous && (previous.orgAdmin !== orgAdmin || previous.platformAdmin !== principal.platformAdmin ||
          previous.workspace.roles.join() !== workspace.roles.join()))
        throw new ApiError(403)
      const common = access(signal, principal, orgAdmin)
      if (!common.organization) throw new ApiError(403)
      const allowed = permitted(workspace.roles, principal.platformAdmin, orgAdmin)
      let destination = resolve(hash, space, allowed, orgAdmin)
      if (!destination) {
        const preferred = localStorage.getItem(defaultKey(current.userId, space))
        const page = target?.item || node ? 'overview' : target && !target.initial ? 'home' : landing(allowed, preferred)
        const fallback = '#/' + space + '/' + page
        destination = resolve(fallback, space, allowed, orgAdmin)!
        replace(fallback)
      } else if (target?.item || target?.node) {
        // Browser Back re-enters the overview under the verified credential.
        replace('#/' + space + '/overview')
        history.pushState(null, '', hash)
      } else if (location.hash !== hash) {
        // A deep link survives login and workspace selection. Restore its history entry too.
        replace(hash)
      }
      const item = target?.item
      const origin = item && destination.page === 'board' ? {
        ticketId: item.ticketId, visitId: item.visitId,
        decisionId: item.decisionId,
        back: () => {
          if (signal.aborted) return
          replace('#/' + space + '/overview')
          route()
        },
      } : undefined
      context.value = { ...destination, origin, ...common, organization: common.organization, desk, workspace, allowed,
        nodeTarget: destination.page === 'tasks' ? node : undefined,
        traceNode: target => {
          if (signal.aborted || !allowed.has('tasks') || target.workspaceId !== space) return
          history.pushState(null, '', '#/' + space + '/tasks')
          route(target)
        },
        memberships, memberTarget: target?.member,
        workspaceAdmin: workspace.roles.includes('workspace_admin'),
        reload: () => { if (!signal.aborted) route() },
        go: (...args) => { if (!signal.aborted) go(...args) },
        // Members re-enter through verify before refreshing the hub, including after self-demotion.
        request: scopedRequest(signal, current, '/workspaces/' + id(space), denied,
          destination.page === 'settings' && destination.filter === 'members' ? undefined : () => void hub.value?.refresh()),
        setDirty: value => { if (!signal.aborted) dirty = value },
      }
      frame.value = { page: destination.page, workspace, allowed, orgAdmin, platformAdmin: principal.platformAdmin }
      phase.value = 'workspace'
      const page = destination.page
      const send = scopedRequest(signal, current, '/organizations/' + id(org.value), denied)
      void loadPages().then(({ createHub }) => {
        if (signal.aborted) return
        hub.value = createHub(signal, send, workspace, memory, page,
          scopedRequest(signal, current, '/workspaces', denied), enter,
          rows => { if (!signal.aborted) spaces.value = rows })
      }).catch(() => { if (!signal.aborted) error.value = () => copy.loadFailed })
    }
    function hashChanged(event: HashChangeEvent) {
      if ((location.hash === '#/choose' || context.value?.origin && location.hash.endsWith('/overview')) &&
          !canLeave()) return replace(new URL(event.oldURL).hash)
      route()
    }
    function route(node?: NodeTarget) {
      const hash = location.hash
      const external = publicRoute(hash)
      if (switching.value && !external && hash !== '#/login') return
      if (external) {
        clear('', false)
        replace(hash)
        entry.value = external
        phase.value = 'public'
        focus()
      } else if (!session || hash === '#/login') {
        clear()
        if (/^#\/[a-f0-9-]{36}\//i.test(hash)) pending = hash
      } else if (hash === '#/choose' || !frame.value) {
        transition(signal => choose(signal, org.value))
      } else {
        const at = frame.value
        const space = at.workspace.workspaceId
        workspaceTransition(signal => open(signal, space, hash, undefined, node), 'frame')
        frame.value = { ...at, page: resolve(hash, space, at.allowed, at.orgAdmin)?.page ?? at.page }
      }
    }
    async function refresh(force = false) {
      const active = context.value
      const ctx = active ?? setup.value
      if (!ctx || (!force && (checking || document.hidden))) return
      checking++
      try {
        const { principal, workspace, orgAdmin } = active
          ? await verify(ctx.signal, session!, org.value, active.workspace.workspaceId)
          : await Promise.all([identity(ctx.signal, session!), organizationAdmin(ctx.signal, session!, org.value)])
            .then(([current, orgAdmin]) => ({ ...current, workspace: undefined, orgAdmin }))
        ctx.signal.throwIfAborted()
        if (principal.platformAdmin !== ctx.principal.platformAdmin || orgAdmin !== ctx.orgAdmin)
          throw new ApiError(403)
        if (active && workspace?.roles.join() !== active.workspace.roles.join())
          throw new ApiError(403)
        if (!force) void hub.value?.refresh()
      } catch (e) {
        if (ctx.signal.aborted) return
        if (e instanceof ApiError && [403, 404].includes(e.status)) transition(loadDirectory)
        else fail(e)
      } finally {
        if (!ctx.signal.aborted) checking--
      }
    }
    const onFocus = () => refresh()
    const leave = () => clear('', false)
    const restore = (event: PageTransitionEvent) => {
      if (event.persisted) route()
    }
    const interval = window.setInterval(refresh, 60000)
    onMounted(() => {
      window.addEventListener('hashchange', hashChanged)
      window.addEventListener('focus', onFocus)
      window.addEventListener('pagehide', leave)
      window.addEventListener('pageshow', restore)
      document.addEventListener('visibilitychange', onFocus)
      const params = new URLSearchParams(location.search)
      if (params.has('code') || params.has('state') || params.has('error')) {
        replace('#/login')
        const code = params.get('code'), state = params.get('state')
        if (code && state && !params.has('error')) login({ code, state })
        else clear(() => copy.oidcFailed)
      } else route()
      // Fetch the workspace pages while the user signs in.
      void (phase.value === 'public' ? loadEntry() : loadPages()).catch(() => {})
    })
    onUnmounted(() => {
      scope.abort()
      clearTimeout(expiry)
      clearInterval(interval)
      window.removeEventListener('hashchange', hashChanged)
      window.removeEventListener('focus', onFocus)
      window.removeEventListener('pagehide', leave)
      window.removeEventListener('pageshow', restore)
      document.removeEventListener('visibilitychange', onFocus)
    })

    const organizations = () => orgs.value.map(o => ({ value: o.organizationId, label: o.name }))
    const switchOrg = (value: string) => { if (canLeave()) transition(signal => choose(signal, value)) }
    return () => {
      if (phase.value === 'login') return loginView({ error: error.value, account, busy: signing.value }, login, oidc)
      if (phase.value === 'public') return h(Guard, { key: location.hash }, () => h(PublicEntry, entry.value))
      if (phase.value === 'busy') return h('main', { class: 'public stack' }, [
        h('p', { role: 'status' }, copy.checking),
        switching.value && select(common.workspace, switching.value.space,
          spaces.value.map(s => ({ value: s.workspaceId, label: s.name })), v => enter(v)),
      ])
      if (phase.value === 'choose') return h('main', { class: 'public stack' }, [
        h(DisplayButton),
        title(copy.choose),
        error.value && h('p', { role: 'alert', class: 'notice' }, error.value),
        orgs.value.length ? h('label', [common.organization, select(common.organization, org.value,
          org.value ? organizations() : [{ value: '', label: copy.otherOrganization }, ...organizations()], switchOrg)]) : h('p', copy.noOrganization),
        spaces.value.length ? h('section', { class: 'ds-panel stack choices' },
          spaces.value.map(s => button(s.name + ' · ' + s.slug, () => enter(s.workspaceId))))
          : h('p', setup.value?.orgAdmin ? copy.createBelow : copy.noWorkspace),
        setup.value?.orgAdmin && setup.value.organization && [
          button(copy.people, () => { showMembers.value = !showMembers.value }),
          showMembers.value && h(Guard, () => h(OrganizationMembers, { ctx: {
            ...setup.value!, organization: setup.value!.organization!, page: 'choose', memberships,
            reload: () => {
              if (setup.value?.signal.aborted !== false) return
              transition(async signal => {
                await loadDirectory(signal)
                if (!signal.aborted) showMembers.value = true
              })
            },
          } })),
        ],
        setup.value && (setup.value.orgAdmin || setup.value.principal.platformAdmin) &&
          h(Guard, () => h(WorkspaceSetup, { ctx: setup.value! })),
        button(copy.signOut, logout),
      ])
      const at = frame.value!
      const ctx = context.value
      const hubPage = at.page === 'overview' || at.page === 'spaces'
      return h(Sidebar, {
        organizationName: orgs.value.find(o => o.organizationId === org.value)?.name,
        summary: hub.value?.rail.value,
        page: at.page, pageTitle: pages[at.page], org: org.value, organizations: organizations(), groups: taskMenu(at.allowed),
        space: at.workspace.workspaceId, spaceName: at.workspace.name,
        spaces: spaces.value.map(s => ({ value: s.workspaceId, label: s.name })),
        canChoose: at.allowed.has('system'),
        onOrg: switchOrg, onChoose: () => { if (canLeave()) transition(loadDirectory) }, onSpace: enter, onLogout: logout, onGo: navigate,
      }, () => h('main', { class: 'stack', onInputCapture: edited, key: ctx ? 'page' : 'pending', 'aria-busy': !ctx }, [title(pages[at.page]),
        ctx && !hubPage ? h(Guard, () => h(PageContent, { ctx })) :
          hub.value && hubPage ? h(Guard, () => hub.value?.render()) :
          error.value ? failure(error.value) : h('p', { role: 'status', class: 'pending' }, copy.loading)]))
    }
  },
})

async function mount() {
  const params = new URLSearchParams(location.search)
  if (desktopRoute(location.pathname) || params.has('state')) {
    const { Desktop, resumeDesktop } = await styled(import('./unified/desktop.ts'))
    const resume = await resumeDesktop(params)
    if (resume || desktopRoute(location.pathname)) {
      createApp(Desktop, { resume }).mount('#app')
      return
    }
  }
  createApp(Shell).mount('#app')
}
void mount().catch(() => createApp(() => failure(copy.loadFailed)).mount('#app'))
