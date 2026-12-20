import { shallowReactive } from 'vue'
import { AccessError, sessionApi, type Schema } from './api.ts'

export function createAccess() {
  const view = shallowReactive({
    busy: false,
    message: '',
    user: undefined as Schema['Principal'] | undefined,
    organizations: [] as Schema['Organization'][],
    org: '',
    workspaces: [] as Schema['WorkspaceSummary'][],
    workspace: undefined as Schema['Workspace'] | undefined,
  })
  let api: ReturnType<typeof sessionApi> | undefined
  let timer: ReturnType<typeof setTimeout> | undefined
  let generation = 0

  function clearSelection() {
    view.org = ''
    view.workspaces = []
    view.workspace = undefined
  }

  function reset(message: string) {
    generation++
    clearTimeout(timer)
    api = undefined
    clearSelection()
    view.user = undefined
    view.organizations = []
    view.busy = false
    view.message = message
  }

  async function run(task: () => Promise<void>) {
    if (view.busy) return
    const current = generation
    view.busy = true
    view.message = ''
    try {
      await task()
    } catch (error) {
      if (current !== generation) return
      const status = error instanceof AccessError ? error.status : 0
      if (!view.user) {
        reset('登入失敗，請確認帳號或重新發起單一登入。')
      } else if (status === 401) {
        reset('登入已失效，請重新登入。')
      } else {
        clearSelection()
        view.organizations = []
        view.message = status === 403 || status === 404
          ? '存取權已變更，請重新整理權限。'
          : '無法確認權限，請稍後重新整理。'
      }
    } finally {
      if (current === generation) view.busy = false
    }
  }

  async function reload(restore = false) {
    const client = api
    if (!client) return
    const org = view.org
    const id = view.workspace?.workspaceId
    clearSelection()
    view.organizations = []
    view.user = undefined
    const user = await client.me()
    if (api !== client) return
    view.user = user
    const organizations = await client.organizations()
    if (api !== client) return
    view.organizations = organizations
    if (!restore || !org) return
    if (!organizations.some(item => item.organizationId === org)) throw new AccessError(403)
    const items = await client.workspaces(org)
    if (api !== client) return
    view.org = org
    view.workspaces = items
    if (!id) return
    if (!items.some(item => item.workspaceId === id)) throw new AccessError(403)
    const workspace = await client.workspace(org, id)
    if (api === client) view.workspace = workspace
  }

  function login(exchange: () => Promise<Schema['Session']>) {
    return run(async () => {
      const session = await exchange()
      const expiry = Date.parse(session.expiresAt)
      if (!session.accessToken || !(expiry > Date.now())) throw new AccessError(401)
      api = sessionApi(session)
      function expire() {
        const remaining = expiry - Date.now()
        if (remaining <= 0) reset('登入已過期，請重新登入。')
        else timer = setTimeout(expire, Math.min(remaining, 2147483647))
      }
      expire()
      await reload()
    })
  }

  function selectOrg(org: string) {
    return run(async () => {
      clearSelection()
      const client = api
      if (!client || !view.organizations.some(item => item.organizationId === org)) return
      view.org = org
      const items = await client.workspaces(org)
      if (api === client) view.workspaces = items
    })
  }

  function selectWorkspace(id: string) {
    return run(async () => {
      view.workspace = undefined
      const client = api
      if (!client || !view.workspaces.some(item => item.workspaceId === id)) return
      const workspace = await client.workspace(view.org, id)
      if (api === client) view.workspace = workspace
    })
  }

  function logout() {
    return run(async () => {
      const client = api
      clearSelection()
      view.organizations = []
      view.user = undefined
      try {
        await client?.logout()
        reset('已登出。')
      } catch (error) {
        reset(error instanceof AccessError && error.status === 401
          ? '登入已失效。' : '已清除本頁登入資訊，無法確認伺服器已撤銷登入。')
      }
    })
  }

  function denied(client: typeof api, org: string, workspace: typeof view.workspace, status: number) {
    if (!client || api !== client || view.org !== org || view.workspace !== workspace) return
    if (status === 401) reset('登入已失效，請重新登入。')
    else {
      clearSelection()
      view.message = '存取權已變更，請重新整理權限。'
    }
  }

  return { client: () => api, denied, view, login, selectOrg, selectWorkspace, logout, refresh: () => run(() => reload(true)), run }
}
