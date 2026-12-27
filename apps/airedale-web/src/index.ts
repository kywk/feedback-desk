import { createApp, defineComponent, h, nextTick, onMounted, onUnmounted, ref, shallowRef } from 'vue'
import '@airedale/ui/style.css'
import './unified/style.css'
import { ApiError, directory, id, identity, request, uuid, verify, type Schema } from './unified/api.ts'
import { button, select } from './unified/controls.ts'
import { PublicEntry, type WorkspaceRequest } from './unified/intake.ts'
import { Sidebar, groups } from './unified/navigation.ts'
import { pages, pageFor, permitted, publicRoute, resolve, type Page } from './unified/routes.ts'
import { content, defaultKey, loginView, title, type PageContext } from './unified/views.ts'

const Shell = defineComponent({
  setup() {
    const phase = ref<'login' | 'public' | 'busy' | 'choose' | 'workspace'>('login')
    const error = ref('')
    const entry = ref({ space: '', product: '', lookup: false })
    const orgs = shallowRef<Schema['Organization'][]>([])
    const spaces = shallowRef<Schema['WorkspaceSummary'][]>([])
    const org = ref('')
    const context = shallowRef<PageContext>()
    let desk: PageContext['desk'] = {}
    let session: Schema['Session'] | undefined
    let scope = new AbortController()
    let expiry: number | undefined
    let pending = location.hash
    let checking = false

    function replace(hash: string) {
      history.replaceState(null, '', location.pathname + hash)
    }
    function focus() {
      nextTick(() => {
        const heading = document.querySelector('h1')
        document.title = heading ? heading.textContent + '｜Airedale' : 'Airedale'
        heading?.focus()
      })
    }
    function resetPage() {
      scope.abort()
      scope = new AbortController()
      context.value = undefined
      checking = false
      phase.value = 'busy'
      error.value = ''
      return scope.signal
    }
    function clear(message = '', redirect = true) {
      resetPage()
      clearTimeout(expiry)
      desk = {}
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
        ? '身分或工作區權限無法確認，請重新登入。' : '無法連線或驗證回應，請重新登入。')
    }
    async function transition(run: (signal: AbortSignal) => Promise<void>) {
      const signal = resetPage()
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
      expiry = window.setTimeout(() => clear('工作階段已到期，請重新登入。'), remaining)
    }
    async function choose(signal: AbortSignal, organizationId: string) {
      spaces.value = []
      org.value = organizationId
      if (organizationId) {
        const path = '/organizations/' + id(organizationId) + '/workspaces'
        try {
          const rows = await directory<Schema['WorkspaceSummary']>(signal, path, session!.accessToken)
          signal.throwIfAborted()
          spaces.value = rows.filter(row => row.organizationId === organizationId && uuid.test(row.workspaceId))
        } catch (e) {
          // A platform administrator can list an organization without being a member.
          if (signal.aborted || !(e instanceof ApiError) || ![403, 404].includes(e.status)) throw e
          orgs.value = orgs.value.filter(o => o.organizationId !== organizationId)
          org.value = ''
        }
      }
      replace('#/choose')
      phase.value = 'choose'
    }
    function login(body: Schema['LocalLogin'] | Schema['OidcCallback']) {
      return transition(async signal => {
        const path = 'login' in body ? '/auth/local' : '/auth/oidc/callback'
        const { data } = await request<Schema['Session']>(signal, path, { method: 'POST', body })
        signal.throwIfAborted()
        install(data)
        const rows = await directory<Schema['Organization']>(signal, '/organizations', data.accessToken)
        signal.throwIfAborted()
        orgs.value = rows
        await choose(signal, rows[0]?.organizationId ?? '')
      })
    }
    function oidc(providerId: string) {
      return transition(async signal => {
        const { data } = await request<Schema['OidcChallenge']>(signal, '/auth/oidc/start',
          { method: 'POST', body: { providerId: id(providerId) } })
        const url = new URL(data.authorizationUrl)
        if (url.protocol !== 'https:' || !data.state || url.searchParams.get('state') !== data.state)
          throw new ApiError(403)
        signal.throwIfAborted()
        location.assign(url)
      })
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
    function enter(space: string) {
      if (!spaces.value.some(row => row.workspaceId === space)) return clear()
      transition(async signal => {
        const current = session!
        const { match } = await identity(signal, current)
        const { data } = await request<Schema['Session']>(signal, '/auth/session/workspace', {
          method: 'POST', token: current.accessToken, match, body: { workspaceId: space },
        })
        signal.throwIfAborted()
        install(data)
        await open(signal, space, pending)
        pending = ''
      })
    }
    function go(page: Page, filter?: string, ticketId?: string) {
      const ctx = context.value
      if (!ctx || !ctx.allowed.has(page)) return
      const hash = '#/' + ctx.workspace.workspaceId + '/' + page + (ticketId ? '/' + id(ticketId) : '')
        + (filter ? '?filter=' + encodeURIComponent(filter) : '')
      history.pushState(null, '', hash)
      route()
    }
    function scopedRequest(signal: AbortSignal, space: string, current: Schema['Session']): WorkspaceRequest {
      const root = '/workspaces/' + space
      return async (path, options) => {
        signal.throwIfAborted()
        const base = '/api/v1' + root
        const target = new URL(base + path, location.origin)
        if (!path.startsWith('/') || !target.pathname.startsWith(base + '/')) throw new ApiError(400)
        try {
          return await request(signal, root + path, { ...options, token: current.accessToken })
        } catch (e) {
          if (!signal.aborted && e instanceof ApiError && [401, 403, 404].includes(e.status)) fail(e)
          throw e
        }
      }
    }
    async function open(signal: AbortSignal, space: string, hash: string) {
      const current = session!
      const { principal, workspace } = await verify(signal, current, org.value, space)
      signal.throwIfAborted()
      const allowed = permitted(workspace.roles, principal.platformAdmin)
      let destination = resolve(hash, space, allowed)
      if (!destination) {
        const preferred = localStorage.getItem(defaultKey(current.userId, space)) as Page
        const page = allowed.has(preferred) ? preferred : 'home'
        destination = { page }
        replace('#/' + space + '/' + page)
      } else if (location.hash !== hash) {
        // A deep link survives login and workspace selection. Restore its history entry too.
        replace(hash)
      }
      context.value = { ...destination, desk, workspace, principal, allowed, signal,
        go: (...args) => { if (!signal.aborted) go(...args) },
        request: scopedRequest(signal, space, current) }
      phase.value = 'workspace'
    }
    function route() {
      const hash = location.hash
      const external = publicRoute(hash)
      if (external) {
        clear('', false)
        replace(hash)
        entry.value = external
        phase.value = 'public'
        focus()
      } else if (!session || hash === '#/login') {
        clear()
        if (/^#\/[a-f0-9-]{36}\//i.test(hash)) pending = hash
      } else if (hash === '#/choose' || !context.value) {
        transition(signal => choose(signal, org.value))
      } else {
        const space = context.value.workspace.workspaceId
        transition(signal => open(signal, space, hash))
      }
    }
    async function refresh() {
      const ctx = context.value
      if (!ctx || checking || document.hidden) return
      checking = true
      try {
        const { principal, workspace } = await verify(ctx.signal, session!, org.value, ctx.workspace.workspaceId)
        ctx.signal.throwIfAborted()
        if (principal.platformAdmin !== ctx.principal.platformAdmin ||
            workspace.roles.join() !== ctx.workspace.roles.join()) throw new ApiError(403)
      } catch (e) {
        if (!ctx.signal.aborted) fail(e)
      } finally {
        if (!ctx.signal.aborted) checking = false
      }
    }
    const leave = () => clear('', false)
    const restore = (event: PageTransitionEvent) => {
      if (event.persisted) route()
    }
    const interval = window.setInterval(refresh, 60000)
    onMounted(() => {
      window.addEventListener('hashchange', route)
      window.addEventListener('focus', refresh)
      window.addEventListener('pagehide', leave)
      window.addEventListener('pageshow', restore)
      document.addEventListener('visibilitychange', refresh)
      const params = new URLSearchParams(location.search)
      if (params.has('code') || params.has('state') || params.has('error')) {
        replace('#/login')
        const code = params.get('code'), state = params.get('state')
        if (code && state && !params.has('error')) login({ code, state })
        else clear('組織登入未完成，請重試。')
      } else route()
    })
    onUnmounted(() => {
      scope.abort()
      clearTimeout(expiry)
      clearInterval(interval)
      window.removeEventListener('hashchange', route)
      window.removeEventListener('focus', refresh)
      window.removeEventListener('pagehide', leave)
      window.removeEventListener('pageshow', restore)
      document.removeEventListener('visibilitychange', refresh)
    })

    const organizations = () => orgs.value.map(o => ({ value: o.organizationId, label: o.name }))
    const switchOrg = (value: string) => transition(signal => choose(signal, value))
    return () => {
      if (phase.value === 'login') return loginView(error.value, login, oidc)
      if (phase.value === 'public') return h(PublicEntry, { ...entry.value, key: location.hash })
      if (phase.value === 'busy') return h('main', { role: 'status' }, '正在確認身分與權限…')
      if (phase.value === 'choose') return h('main', { class: 'public stack' }, [
        title('選擇工作區'),
        orgs.value.length ? h('label', ['組織', select('組織', org.value,
          org.value ? organizations() : [{ value: '', label: '請選擇其他組織' }, ...organizations()], switchOrg)]) : h('p', '沒有可用的組織。'),
        spaces.value.length ? h('section', { class: 'panel stack' },
          spaces.value.map(s => button(s.name + ' · ' + s.slug, () => enter(s.workspaceId))))
          : h('p', '沒有可用的工作區，請聯絡管理者。'),
        button('登出', logout),
      ])
      const ctx = context.value!
      const menu = Object.fromEntries(Object.entries(groups(true, true)).map(([group, items]) =>
        [group, items.filter(label => ctx.allowed.has(pageFor(label)!))]))
      return h(Sidebar, {
        page: pages[ctx.page], org: org.value, organizations: organizations(), groups: menu,
        space: ctx.workspace.workspaceId, spaceName: ctx.workspace.name,
        spaces: spaces.value.map(s => ({ value: s.workspaceId, label: s.name })),
        onOrg: switchOrg, onSpace: enter, onLogout: logout, onGo: (label: string) => go(pageFor(label)!),
      }, () => h('main', { class: 'stack' }, [title(pages[ctx.page]), content(ctx)]))
    }
  },
})

createApp(Shell).mount('#app')
