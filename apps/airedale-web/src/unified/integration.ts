import { defineComponent, h, onBeforeUnmount, ref, shallowRef, watch, type PropType, type VNodeChild } from 'vue'
import { ApiError, id, type Schema, type Options } from './api.ts'
import type { AdminContext } from './views.ts'
import { badge, button, mark, time } from './controls.ts'
import { list } from './sources-data.ts'
import { actions, connectionForm, grantForm, kinds, modes, repositoryForm, repoModes } from './integration-forms.ts'
import './integration.css'

type Connection = Schema['Connection']
type Summary = Omit<Connection, 'secretRef' | 'endpoint' | 'instanceKey'>
type Grant = Schema['Grant']
type Repo = Schema['AnalysisRepository']
type Editor = {
  title: string
  submit: string
  render: () => VNodeChild[]
  body?: () => unknown
  org?: boolean
  path: string
  options: Options
}
const connections = '/connections', grants = '/connection-grants', repositories = '/repositories'
const health = {
  healthy: mark('check', '正常', 'success'), unknown: mark('question', '尚未確認'), failed: mark('alert', '探測失敗', 'danger'),
}
const reasons = { timeout: '逾時', unauthorized: '驗證失敗', unavailable: '服務無法使用', denied: '拒絕存取' }
const checks = { transport: '傳輸', identity: '身分', discover: '探索', invoke: '呼叫', read: '讀取',
  cancel: '取消', createSubproject: '建立子專案' }
const results = { allowed: '允許', denied: '拒絕', unknown: '未知', unavailable: '無法使用' }
function status(c: Summary) {
  return h('div', [
    h('p', [badge(c.enabled ? health[c.health] : mark('pause', '已停用')), c.failureReason && ' · ' + reasons[c.failureReason],
      c.checkedAt && ' · 最近探測 ' + time(c.checkedAt), c.lastSuccessAt && ' · 最近成功 ' + time(c.lastSuccessAt)]),
    c.checks && h('details', [h('summary', '能力檢查'),
      ...(Object.keys(checks) as (keyof typeof checks)[]).map(key => h('p', checks[key] + ' · ' + results[c.checks![key]]))]),
  ])
}
function checkGrant(g: Grant, space: string) {
  if (g.workspaceId !== space) throw new ApiError(403)
  id(g.grantId)
  id(g.connectionId)
  return g
}
function requireMatch(value: string) {
  if (!/^"[^"\s]+"$/.test(value)) throw new ApiError(428)
  return value
}
function scope(ctx: AdminContext) {
  const { workspace: w, organization: o, principal: p } = ctx
  if (p.kind !== 'human' || o.state !== 'active' || w.state !== 'active' || o.organizationId !== w.organizationId ||
      p.organizationId !== o.organizationId || p.workspaceId !== w.workspaceId ||
      !(ctx.page === 'system' ? ctx.orgAdmin : ctx.page === 'settings' && ctx.workspaceAdmin && w.roles.includes('workspace_admin')))
    throw new ApiError(403)
  return id(w.workspaceId)
}

export const Integration = defineComponent({
  props: { ctx: { type: Object as PropType<AdminContext>, required: true } },
  setup(p) {
    const busy = ref(false), message = ref(''), error = ref('')
    const data = shallowRef<{ links: Summary[]; access: Grant[]; repos: Repo[] }>()
    const editor = shallowRef<Editor>()
    let controller: AbortController
    function clear() {
      editor.value = data.value = undefined
      message.value = error.value = ''
    }
    async function run(task: (ctx: AdminContext, signal: AbortSignal, space: string) => Promise<void>) {
      if (busy.value || controller.signal.aborted) return
      const ctx = p.ctx, signal = controller.signal
      busy.value = true
      message.value = error.value = ''
      try {
        await task(ctx, signal, scope(ctx))
      } catch (e) {
        if (signal.aborted) return
        const code = e instanceof ApiError ? e.status : 0
        if (![400, 422].includes(code)) clear()
        error.value = [409, 412, 428].includes(code) ? '版本已過期或操作衝突，請重新讀取。' :
          [401, 403, 404].includes(code) ? '權限或可用資源已變更，請重新讀取。' :
          [400, 422].includes(code) ? '請核對設定、授權及規則內容。' : '無法確認結果，請重新讀取後再操作。'
      } finally {
        if (!signal.aborted) busy.value = false
      }
    }
    async function load(ctx: AdminContext, signal: AbortSignal, space: string) {
      const access = await list<Grant>(ctx.request, grants, signal, g => checkGrant(g, space))
      const links = ctx.page === 'system' ? await list<Connection, Summary>(ctx.orgRequest, connections, signal, c => {
        const { connectionId, name, kind, enabled, privateWorkspaceId, health, checkedAt, lastSuccessAt, failureReason, checks } = c
        return { connectionId: id(connectionId), name, kind, enabled, privateWorkspaceId, health, checkedAt,
          lastSuccessAt, failureReason, checks }
      }) : []
      const repos = ctx.page === 'settings' ? (await ctx.request<Repo[]>(repositories, { signal })).data : []
      signal.throwIfAborted()
      repos.forEach(r => id(r.repositoryId))
      data.value = { links: links.filter(c => !c.privateWorkspaceId || c.privateWorkspaceId === space), access, repos }
    }
    watch(() => [p.ctx.signal, p.ctx.page, p.ctx.workspace.workspaceId, p.ctx.organization.organizationId,
      p.ctx.orgAdmin, p.ctx.workspaceAdmin, p.ctx.principal.userId, p.ctx.workspace.state, p.ctx.organization.state,
      p.ctx.workspace.roles.join(), p.ctx.principal.workspaceId, p.ctx.principal.organizationId, p.ctx.principal.kind], () => {
      controller?.abort()
      clear()
      busy.value = false
      controller = new AbortController()
      const local = controller
      local.signal.addEventListener('abort', clear, { once: true })
      if (p.ctx.signal.aborted) return local.abort()
      p.ctx.signal.addEventListener('abort', () => local.abort(), { once: true, signal: local.signal })
      void run(load)
    }, { immediate: true })
    onBeforeUnmount(() => controller.abort())

    function connection(action: 'edit' | 'probe' | 'grant', cid?: string) {
      void run(async (ctx, signal, space) => {
        const path = cid ? connections + '/' + id(cid) : connections
        const detail = cid ? await ctx.orgRequest<Connection>(path, { signal }) : undefined
        signal.throwIfAborted()
        const c = detail?.data
        if (cid && (c?.connectionId !== cid || (c.privateWorkspaceId && c.privateWorkspaceId !== space))) throw new ApiError(403)
        if (action === 'edit') {
          const secrets = await list<Schema['Secret']>(ctx.orgRequest, '/secrets', signal, s => {
            id(s.secretId)
            return s
          })
          signal.throwIfAborted()
          editor.value = { title: c ? '維護連線' : '新增連線', submit: '儲存連線', org: true, path,
            options: detail ? { method: 'PUT', match: requireMatch(detail.etag) } : { method: 'POST' },
            ...connectionForm(space, secrets, c) }
        } else {
          if (!c?.enabled || !detail) throw new ApiError(409)
          editor.value = action === 'probe'
            ? { title: '探測連線 · ' + c.name, submit: '確認探測', org: true, path: path + '/probe',
              options: { method: 'POST', match: requireMatch(detail.etag) },
              render: () => [status(c), h('p', '將使用保管庫憑證連往已核准端點 ' + c.endpoint)] }
            : { title: '授權「' + ctx.workspace.name + '」使用 ' + c.name, submit: '確認授權',
              path: grants, options: { method: 'POST' }, ...grantForm(c) }
        }
      })
    }
    function revoke(gid: string) {
      void run(async (ctx, signal, space) => {
        const path = grants + '/' + id(gid)
        const { data: g, etag } = await ctx.request<Grant>(path, { signal })
        signal.throwIfAborted()
        if (checkGrant(g, space).grantId !== gid || g.revokedAt) throw new ApiError(409)
        editor.value = { title: '撤銷「' + ctx.workspace.name + '」的授權', submit: '確認撤銷',
          path, options: { method: 'DELETE', match: requireMatch(etag) },
          render: () => [grantSummary(g), h('p', '依賴此授權的來源、程式庫或服務將失去存取權。')] }
      })
    }
    function repository(rid?: string) {
      void run(async (ctx, signal) => {
        const path = rid ? repositories + '/' + id(rid) : repositories
        const detail = rid ? await ctx.request<Repo>(path, { signal }) : undefined
        signal.throwIfAborted()
        if (rid && detail?.data.repositoryId !== rid) throw new ApiError(403)
        editor.value = { title: rid ? '編輯基底與規則' : '新增程式庫', submit: '儲存程式庫', path,
          options: detail ? { method: 'PUT', match: requireMatch(detail.etag) } : { method: 'POST', expected: 201 },
          ...repositoryForm(data.value!.access, data.value!.repos, detail?.data) }
      })
    }
    function save(edit: Editor) {
      void run(async (ctx, signal, space) => {
        if (editor.value !== edit) return
        const body = edit.body?.()
        if (edit.body && !body) {
          error.value = edit.path.startsWith(repositories) ? '請確認名稱、用途、位置、基底分支、存取授權及每條規則的路徑。' :
            edit.path === grants ? '請填寫資源識別並選擇至少一項操作。' : '請確認名稱、HTTPS 端點及保管庫憑證。'
          return
        }
        const send = edit.org ? ctx.orgRequest : ctx.request
        await send(edit.path, { ...edit.options, body, signal })
        signal.throwIfAborted()
        clear()
        await load(ctx, signal, space)
        signal.throwIfAborted()
        message.value = '操作完成，已更新清單。'
      })
    }
    function grantSummary(g: Grant) {
      const name = data.value?.links.find(c => c.connectionId === g.connectionId)?.name ?? g.serviceName
      return h('div', [h('strong', g.resourceRef + ' · ' + (name ?? '連線末八碼 ' + g.connectionId.slice(-8))),
        h('p', [modes[g.mode], ' · ', g.actions.map(a => actions[a]).join('、'), ' · 授權末八碼 ', g.grantId.slice(-8)]),
        h('p', g.revokedAt ? '已撤銷 · ' + time(g.revokedAt) : '未撤銷 · 使用時重新驗證')])
    }
    function overview() {
      const { links, access, repos } = data.value!
      const org = p.ctx.page === 'system'
      return [
        org && h('section', { class: 'ds-panel stack' }, [
          h('div', { class: 'row' }, [h('h2', '組織連線'), button('新增連線', () => connection('edit'), true)]),
          !links.length && h('p', '尚無共用或本工作區專用連線。'),
          ...links.map(c => h('article', { key: c.connectionId }, [
            h('strong', c.name + ' · ' + kinds[c.kind] + (c.privateWorkspaceId ? ' · 本區專用' : ' · 組織共用')),
            status(c), h('div', { class: 'row' }, [
              button('維護連線', () => connection('edit', c.connectionId)),
              button('探測', () => connection('probe', c.connectionId), false, !c.enabled),
              button('授權工作區', () => connection('grant', c.connectionId), false, !c.enabled),
            ]),
          ])),
        ]),
        h('section', { class: 'ds-panel stack' }, [
          h('h2', '工作區授權 · ' + p.ctx.workspace.name),
          !access.length && h('p', '尚無授權，請由組織管理員設定。'),
          ...access.map(g => h('article', { key: g.grantId }, [grantSummary(g),
            org && !g.revokedAt && button('撤銷授權', () => revoke(g.grantId))])),
        ]),
        !org && h('section', { class: 'ds-panel stack' }, [
          h('div', { class: 'row' }, [h('h2', '程式庫與基底'), button('新增程式庫', () => repository(), true)]),
          !repos.length && h('p', '尚未設定程式庫。'),
          ...repos.map(r => h('article', { key: r.repositoryId }, [
            h('strong', r.config.name + ' · ' + repoModes[r.config.mode]),
            h('p', '基底分支 ' + r.config.baseBranch + ' · 規則版本 ' + r.ruleVersion),
            r.config.mode === 'remote' && !access.some(g => g.grantId === r.config.grantId && !g.revokedAt) &&
              h('p', { class: 'notice' }, '原授權已撤銷或無法取得，請更新授權或停用存取。'),
            h('p', r.config.purpose), button('編輯基底與規則', () => repository(r.repositoryId)),
          ])),
        ]),
      ]
    }
    return () => {
      const edit = editor.value
      return h('div', { class: 'integration stack' }, [
        h('div', { role: 'status' }, busy.value ? '處理中…' : message.value),
        error.value && h('p', { role: 'alert', class: 'notice' }, error.value),
        edit ? h('form', { class: 'ds-panel stack narrow', inert: busy.value, autocomplete: 'off',
          onSubmit(e: Event) { e.preventDefault(); save(edit) } }, [
          h('h2', { tabindex: -1, onVnodeMounted: v => v.el?.focus?.() }, edit.title), ...edit.render(),
          h('div', { class: 'row' }, [h('button', { type: 'submit', class: 'primary' }, edit.submit),
            button('取消', () => { editor.value = undefined; error.value = '' })]),
        ]) : h('div', { class: 'stack', inert: busy.value }, [
          button('重新讀取', () => run(load)), ...(data.value ? overview() : []),
        ]),
      ])
    }
  },
})
