import { defineComponent, h, onBeforeUnmount, ref, shallowRef, watch, type PropType, type VNodeChild } from 'vue'
import { ApiError, readAll, uuid, type Schema, type WorkspaceRequest } from './api.ts'
import type { AdminContext, SetupContext } from './views.ts'
import { creation, FieldError, names, reporting, reportingFields, stateFields, update, value } from './workspace-fields.ts'
import { preview, templateFields, templateInput } from './workspace-template.ts'
import './workspace.css'
import { copy, gaps } from '../locales/workspace.ts'
import { common } from '../locales/common.ts'
import { list, type Text, note } from '../locale.ts'

type Context = AdminContext | SetupContext
type Template = Schema['Template']
type Space = Schema['Workspace']
type Organization = Schema['Organization']

function templates(request: WorkspaceRequest, signal: AbortSignal) {
  return readAll<Template>(request, '/templates', signal)
}

const Editor = defineComponent({
  props: { ctx: { type: Object as PropType<Context>, required: true } },
  setup(props) {
    const ctx = props.ctx
    const page = 'workspace' in ctx ? ctx : undefined
    const system = !page || page.page === 'system'
    const platform = system && ctx.principal.platformAdmin
    const manage = ctx.orgAdmin && ctx.organization?.state === 'active'
    const publish = page?.page === 'settings' && page.workspaceAdmin
    const lifetime = new AbortController()
    const signal = AbortSignal.any([ctx.signal, lifetime.signal])
    onBeforeUnmount(() => lifetime.abort())
    const org = shallowRef<Organization>()
    const space = shallowRef<Space>()
    const available = shallowRef<Template[]>([])
    const selected = ref('')
    const busy = ref(false)
    const ready = ref(false)
    const message = note()
    const revision = ref(0)
    let orgTag = '', spaceTag = ''
    let retry: { payload: string; key: string } | undefined

    function clear() {
      ready.value = false
      org.value = space.value = undefined
      available.value = []
      selected.value = orgTag = spaceTag = ''
      revision.value++
    }
    signal.addEventListener('abort', clear, { once: true })

    function failure(error: unknown) {
      if (signal.aborted) return
      if (error instanceof FieldError) {
        message.value = error.text
        return
      }
      const status = error instanceof ApiError ? error.status : 0
      if ([401, 403, 404].includes(status)) {
        clear()
        message.value = () => copy.denied
      } else if ([400, 422].includes(status) && ready.value) {
        message.value = () => copy.invalid
      } else {
        message.value = ready.value ? () => copy.uncertain : () => copy.failed
        clear()
      }
    }

    async function load(notice: Text = '') {
      if (signal.aborted) return
      clear()
      busy.value = true
      message.value = notice
      try {
        if (platform && ctx.organization) {
          const result = await ctx.orgRequest<Organization>('', { signal })
          signal.throwIfAborted()
          if (result.data.organizationId !== ctx.organization.organizationId || !result.etag) throw new ApiError(403)
          org.value = result.data
          orgTag = result.etag
        }
        if (page && (manage || publish)) {
          const result = await page.request<Space>('', { signal })
          signal.throwIfAborted()
          const w = result.data
          if (w.organizationId !== page.organization.organizationId || w.workspaceId !== page.workspace.workspaceId ||
              w.state !== 'active' || !result.etag || !w.roles.length ||
              (publish && !w.roles.includes('workspace_admin'))) throw new ApiError(403)
          space.value = w
          spaceTag = result.etag
        }
        if (system && manage) {
          const items = await templates(ctx.orgRequest, signal)
          signal.throwIfAborted()
          available.value = items
        }
        ready.value = true
      } catch (error) {
        failure(error)
      } finally {
        busy.value = false
      }
    }

    async function save(request: WorkspaceRequest, path: string, body: object, match?: string) {
      const payload = JSON.stringify([path, body, match])
      if (retry?.payload !== payload) retry = { payload, key: crypto.randomUUID() }
      const result = await request<Template | Space | Organization>(path, {
        signal, key: retry.key, method: match ? 'PUT' : 'POST', body, match,
      })
      signal.throwIfAborted()
      retry = undefined
      if ('templateId' in result.data && !('workspaceId' in result.data)) {
        const { name, version } = result.data
        await load(() => copy.published(name, version))
      } else {
        clear()
        ctx.refreshDirectory()
      }
    }

    // The id keeps a form and its input in place when the language changes its title.
    function form(id: string, title: string, fields: VNodeChild[], action: (data: FormData) => Promise<void>) {
      const version = revision.value
      const node = h('form', { key: id + version, class: 'ds-panel stack', async onSubmit(e: Event) {
        e.preventDefault()
        if (signal.aborted || busy.value || !ready.value || version !== revision.value) return
        busy.value = true
        message.value = ''
        try {
          await action(new FormData(e.currentTarget as HTMLFormElement))
        } catch (error) {
          if (error instanceof ApiError && [409, 412, 428].includes(error.status)) {
            retry = undefined
            await load(() => copy.conflict)
          } else failure(error)
        } finally {
          busy.value = false
        }
      } }, [
        h('h2', title), ...fields, h('button', { class: 'primary', type: 'submit', disabled: busy.value }, title),
      ])
      if (page && id === 'edit-workspace') return node
      return h('details', { key: id + version, class: 'ws-action' }, [
        h('summary', title), node,
      ])
    }

    function createSpace() {
      const chosen = available.value.find(t => t.templateId === selected.value)
      return form('create-workspace', copy.createWorkspace, [
        ...names('workspace'),
        h('label', [copy.applyTemplate, h('select', { name: 'templateId', value: selected.value,
          onChange(e: Event) { selected.value = (e.target as HTMLSelectElement).value },
        }, [
          h('option', { value: '' }, copy.noTemplate),
          ...available.value.map(t => h('option', { value: t.templateId }, copy.template(t.name, t.version))),
        ])]),
        chosen && preview(chosen.defaults),
        h('p', copy.templateHint),
        ...reportingFields(),
      ], data => {
        const templateId = value(data, 'templateId')
        if (templateId && templateId !== chosen?.templateId) throw new FieldError(() => copy.chooseTemplate)
        const body: Schema['WorkspaceInput'] = { ...creation(data), ...reporting(data), ...(templateId && { templateId }) }
        return save(ctx.orgRequest, '/workspaces', body)
      })
    }

    function current(w: Space) {
      return [
        h('section', { class: 'ds-panel stack' }, [
          h('h2', w.name), h('p', copy.missing(list(w.missing.map(k => gaps[k])) || common.none)),
          h('p', copy.triage(w.autoTriage, w.defaultProductId || copy.notSet)),
          w.publicReporting && w.defaultProductId && uuid.test(w.defaultProductId)
            ? h('a', { href: '#/public/' + w.workspaceId + '/' + w.defaultProductId, target: '_blank', rel: 'noopener noreferrer' },
              copy.openPublic)
            : h('p', w.publicReporting ? copy.needProduct : copy.publicOff),
          w.defaults && h('details', [h('summary', copy.applied), preview(w.defaults)]),
          h('p', copy.announcements),
          !manage && h('p', copy.orgOnly),
        ]),
        manage && page && form('edit-workspace', copy.editWorkspace, [
          ...names('workspace', w), ...reportingFields(w), stateFields('workspace', w),
        ], data => save(page.request, '', { ...update(data, w), ...reporting(data, w) } satisfies Schema['UpdateWorkspace'], spaceTag)),
        publish && page && form('create-template', copy.createTemplate, templateFields(), data => save(page.request, '/templates', templateInput(data))),
      ]
    }

    const permitted = ctx.principal.kind === 'human' && (platform || (system && manage) || publish) &&
      (!page || (page.workspace.organizationId === page.organization.organizationId &&
        page.principal.workspaceId === page.workspace.workspaceId && page.principal.organizationId === page.organization.organizationId))
    if (permitted) void load()
    return () => {
      if (!permitted || signal.aborted) return null
      const organization = org.value
      return h('div', { class: 'workspace-admin narrow stack', 'aria-busy': busy.value }, [
        message.value && h('p', { class: 'notice', role: 'alert' }, message.value),
        busy.value && h('p', { role: 'status' }, copy.processing),
        !busy.value && !ready.value && h('button', { type: 'button', onClick: () => ctx.refreshDirectory() }, copy.reloadAll),
        ready.value && h('div', { class: 'stack', inert: busy.value, key: revision.value }, [
          space.value && current(space.value),
          system && manage && createSpace(),
          organization && form('edit-organization', copy.editOrganization, [...names('organization', organization), stateFields('organization', organization)],
            data => save(ctx.orgRequest, '', update(data, organization), orgTag)),
          platform && form('create-organization', copy.createOrganization, names('organization'), data => save(ctx.platformRequest, '/organizations', creation(data))),
        ]),
      ])
    }
  },
})

function editor(props: { readonly ctx: Context }) {
  const generation = ref(0)
  watch(() => props.ctx.signal, () => generation.value++)
  return () => {
    const ctx = props.ctx
    const key = [generation.value, ctx.principal.userId, ctx.principal.kind, ctx.principal.platformAdmin,
      ctx.organization?.organizationId, ctx.organization?.state, ctx.orgAdmin,
      'workspace' in ctx && [ctx.page, ctx.workspace.workspaceId, ctx.workspaceAdmin]].join('/')
    return h(Editor, { ctx, key })
  }
}
export const Workspace = defineComponent({
  props: { ctx: { type: Object as PropType<AdminContext>, required: true } },
  setup: props => editor(props),
})
export const WorkspaceSetup = defineComponent({
  props: { ctx: { type: Object as PropType<SetupContext>, required: true } },
  setup: props => editor(props),
})
