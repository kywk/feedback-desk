import { defineComponent, h, onBeforeUnmount, ref, shallowRef, watch, type PropType, type VNodeChild } from 'vue'
import { ApiError, id, type Schema, type Options } from './api.ts'
import type { AdminContext } from './views.ts'
import { badge, button, mark, time } from './controls.ts'
import { list } from './sources-data.ts'
import { actions, connectionForm, grantForm, kinds, modes, repositoryForm, repoModes } from './integration-forms.ts'
import './integration.css'
import { checks, copy, reasons, results } from '../locales/integration.ts'
import { text as engineering } from '../locales/delivery.ts'
import { common } from '../locales/common.ts'
import { list as words, note } from '../locale.ts'

type Connection = Schema['Connection']
type Summary = Omit<Connection, 'secretRef' | 'endpoint' | 'instanceKey'>
type Grant = Schema['Grant']
type Repo = Schema['AnalysisRepository']
type Editor = {
  title: () => string
  submit: () => string
  render: () => VNodeChild[]
  body?: () => unknown
  org?: boolean
  path: string
  options: Options
}
const connections = '/connections', grants = '/connection-grants', repositories = '/repositories'
const health = {
  healthy: mark('check', () => copy.healthy, 'success'), unknown: mark('question', () => copy.unknown), failed: mark('alert', () => copy.failed, 'danger'),
}
function status(c: Summary) {
  return h('div', [
    h('p', [badge(c.enabled ? health[c.health] : mark('pause', common.disabled)), c.failureReason && ' · ' + reasons[c.failureReason],
      c.checkedAt && ' · ' + copy.checkedAt(time(c.checkedAt)), c.lastSuccessAt && ' · ' + copy.succeededAt(time(c.lastSuccessAt))]),
    c.checks && h('details', [h('summary', copy.abilities),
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
    const busy = ref(false), message = note(), error = note()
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
        error.value = [409, 412, 428].includes(code) ? () => copy.changed :
          [401, 403, 404].includes(code) ? () => copy.denied :
          [400, 422].includes(code) ? () => copy.invalid : () => copy.uncertain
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
          editor.value = { title: () => c ? copy.editConnection : copy.addConnection, submit: () => copy.saveConnection, org: true, path,
            options: detail ? { method: 'PUT', match: requireMatch(detail.etag) } : { method: 'POST' },
            ...connectionForm(space, secrets, c) }
        } else {
          if (!c?.enabled || !detail) throw new ApiError(409)
          editor.value = action === 'probe'
            ? { title: () => copy.probeTitle(c.name), submit: () => copy.confirmProbe, org: true, path: path + '/probe',
              options: { method: 'POST', match: requireMatch(detail.etag) },
              render: () => [status(c), h('p', copy.probeHint(c.endpoint))] }
            : { title: () => copy.grantTitle(ctx.workspace.name, c.name), submit: () => copy.confirmGrant,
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
        editor.value = { title: () => copy.revokeTitle(ctx.workspace.name), submit: () => copy.confirmRevoke,
          path, options: { method: 'DELETE', match: requireMatch(etag) },
          render: () => [grantSummary(g), h('p', copy.revokeHint)] }
      })
    }
    function repository(rid?: string) {
      void run(async (ctx, signal) => {
        const path = rid ? repositories + '/' + id(rid) : repositories
        const detail = rid ? await ctx.request<Repo>(path, { signal }) : undefined
        signal.throwIfAborted()
        if (rid && detail?.data.repositoryId !== rid) throw new ApiError(403)
        editor.value = { title: () => rid ? copy.editRepository : copy.addRepository, submit: () => copy.saveRepository, path,
          options: detail ? { method: 'PUT', match: requireMatch(detail.etag) } : { method: 'POST', expected: 201 },
          ...repositoryForm(data.value!.access, data.value!.repos, detail?.data) }
      })
    }
    function save(edit: Editor) {
      void run(async (ctx, signal, space) => {
        if (editor.value !== edit) return
        const body = edit.body?.()
        if (edit.body && !body) {
          error.value = edit.path.startsWith(repositories) ? () => copy.repositoryInvalid :
            edit.path === grants ? () => copy.grantInvalid : () => copy.connectionInvalid
          return
        }
        const send = edit.org ? ctx.orgRequest : ctx.request
        await send(edit.path, { ...edit.options, body, signal })
        signal.throwIfAborted()
        clear()
        await load(ctx, signal, space)
        signal.throwIfAborted()
        message.value = () => copy.done
      })
    }
    function grantSummary(g: Grant) {
      const name = data.value?.links.find(c => c.connectionId === g.connectionId)?.name ?? g.serviceName
      return h('div', [h('strong', g.resourceRef + ' · ' + (name ?? copy.connectionTail(g.connectionId.slice(-8)))),
        h('p', [modes[g.mode], ' · ', words(g.actions.map(a => actions[a])), ' · ', copy.grantTail(g.grantId.slice(-8))]),
        h('p', g.revokedAt ? copy.revokedAt(time(g.revokedAt)) : copy.notRevoked)])
    }
    function overview() {
      const { links, access, repos } = data.value!
      const org = p.ctx.page === 'system'
      return [
        org && h('section', { class: 'ds-panel stack' }, [
          h('div', { class: 'row' }, [h('h2', copy.connections), button(copy.addConnection, () => connection('edit'), true)]),
          !links.length && h('p', copy.noConnection),
          ...links.map(c => h('article', { key: c.connectionId }, [
            h('strong', c.name + ' · ' + kinds[c.kind] + (c.privateWorkspaceId ? copy.dedicated : copy.shared)),
            status(c), h('div', { class: 'row' }, [
              button(copy.editConnection, () => connection('edit', c.connectionId)),
              button(copy.probe, () => connection('probe', c.connectionId), false, !c.enabled),
              button(copy.grant, () => connection('grant', c.connectionId), false, !c.enabled),
            ]),
          ])),
        ]),
        h('section', { class: 'ds-panel stack' }, [
          h('h2', copy.grants(p.ctx.workspace.name)),
          !access.length && h('p', copy.noGrant),
          ...access.map(g => h('article', { key: g.grantId }, [grantSummary(g),
            org && !g.revokedAt && button(copy.revoke, () => revoke(g.grantId))])),
        ]),
        !org && h('section', { class: 'ds-panel stack' }, [
          h('div', { class: 'row' }, [h('h2', copy.repositories), button(copy.addRepository, () => repository(), true)]),
          !repos.length && h('p', copy.noRepository),
          ...repos.map(r => h('article', { key: r.repositoryId }, [
            h('strong', r.config.name + ' · ' + repoModes[r.config.mode]),
            h('p', copy.base(r.config.baseBranch, r.ruleVersion)),
            h('p', engineering.repositoryId + ' · ' + r.repositoryId),
            h('p', engineering.policy + ' · ' + (r.config.engineering ?
              words(r.config.engineering.environments.map(e => engineering[e.tier] + ' · ' + engineering[e.gate])) : common.disabled)),
            r.config.mode === 'remote' && !access.some(g => g.grantId === r.config.grantId && !g.revokedAt) &&
              h('p', { class: 'notice' }, copy.grantLost),
            h('p', r.config.purpose), button(copy.editRepository, () => repository(r.repositoryId)),
          ])),
        ]),
      ]
    }
    return () => {
      const edit = editor.value
      return h('div', { class: 'integration stack' }, [
        h('div', { role: 'status' }, busy.value ? common.working : message.value),
        error.value && h('p', { role: 'alert', class: 'notice' }, error.value),
        edit ? h('form', { class: 'ds-panel stack narrow', inert: busy.value, autocomplete: 'off',
          onSubmit(e: Event) { e.preventDefault(); save(edit) } }, [
          h('h2', { tabindex: -1, onVnodeMounted: v => v.el?.focus?.() }, edit.title()), ...edit.render(),
          h('div', { class: 'row' }, [h('button', { type: 'submit', class: 'primary' }, edit.submit()),
            button(common.cancel, () => { editor.value = undefined; error.value = '' })]),
        ]) : h('div', { class: 'stack', inert: busy.value }, [
          button(common.reload, () => run(load)), ...(data.value ? overview() : []),
        ]),
      ])
    }
  },
})
