import { defineComponent, h, onBeforeUnmount, ref, shallowRef, watch, type PropType, type VNodeChild } from 'vue'
import { ApiError, uuid, type Schema, type WorkspaceRequest } from './api.ts'
import type { AdminContext, SetupContext } from './views.ts'
import { creation, FieldError, names, reporting, reportingFields, stateFields, update, value } from './workspace-fields.ts'
import { preview, templateFields, templateInput } from './workspace-template.ts'
import './workspace.css'

type Context = AdminContext | SetupContext
type Template = Schema['Template']
type Space = Schema['Workspace']
type Organization = Schema['Organization']
const gaps = {
  credentials: '憑證', grants: '授權', members: '成員', sources: '來源',
  repositories: '程式庫', agents: 'Agent', verification: '驗證',
}

async function templates(request: WorkspaceRequest, signal: AbortSignal) {
  const items: Template[] = []
  const seen = new Set<string>()
  let cursor = ''
  do {
    signal.throwIfAborted()
    const query = cursor ? '?' + new URLSearchParams({ cursor }) : ''
    const page = await request<Schema['TemplatePage']>('/templates' + query, { signal })
    items.push(...page.data.items)
    cursor = page.data.nextCursor ?? ''
    if (seen.has(cursor)) throw new ApiError(502)
    seen.add(cursor)
  } while (cursor)
  return items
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
    const message = ref('')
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
        message.value = error.message
        return
      }
      const status = error instanceof ApiError ? error.status : 0
      if ([401, 403, 404].includes(status)) {
        clear()
        message.value = '已無法存取，請重新選擇工作區。'
      } else if ([400, 422].includes(status) && ready.value) {
        message.value = '請檢查代號、產品 ID、天數與範本設定。'
      } else {
        message.value = ready.value ? '無法確認寫入結果，請先重新讀取。' : '無法讀取設定，請重試。'
        clear()
      }
    }

    async function load(notice = '') {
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
        await load('已建立範本「' + result.data.name + '」第 ' + result.data.version + ' 版。')
      } else {
        clear()
        ctx.refreshDirectory()
      }
    }

    function form(title: string, fields: VNodeChild[], action: (data: FormData) => Promise<void>) {
      const version = revision.value
      const node = h('form', { key: title + version, class: 'panel stack', async onSubmit(e: Event) {
        e.preventDefault()
        if (signal.aborted || busy.value || !ready.value || version !== revision.value) return
        busy.value = true
        message.value = ''
        try {
          await action(new FormData(e.currentTarget as HTMLFormElement))
        } catch (error) {
          if (error instanceof ApiError && [409, 412, 428].includes(error.status)) {
            retry = undefined
            await load('代號或版本衝突，已重讀設定。請確認後再送出。')
          } else failure(error)
        } finally {
          busy.value = false
        }
      } }, [
        h('h2', title), ...fields, h('button', { class: 'primary', type: 'submit', disabled: busy.value }, title),
      ])
      if (page && title === '修改工作區') return node
      return h('details', { key: title + version, class: 'ws-action' }, [
        h('summary', title), node,
      ])
    }

    function createSpace() {
      const chosen = available.value.find(t => t.templateId === selected.value)
      return form('建立工作區', [
        ...names('工作區'),
        h('label', ['套用組織範本', h('select', { name: 'templateId', value: selected.value,
          onChange(e: Event) { selected.value = (e.target as HTMLSelectElement).value },
        }, [
          h('option', { value: '' }, '不套用範本'),
          ...available.value.map(t => h('option', { value: t.templateId }, t.name + ' · 第 ' + t.version + ' 版')),
        ])]),
        chosen && preview(chosen.defaults),
        h('p', '建立後無法更換範本。成員、憑證、來源與授權需另行設定。'),
        ...reportingFields(),
      ], data => {
        const templateId = value(data, 'templateId')
        if (templateId && templateId !== chosen?.templateId) throw new FieldError('請重新選取範本。')
        const body: Schema['WorkspaceInput'] = { ...creation(data), ...reporting(data), ...(templateId && { templateId }) }
        return save(ctx.orgRequest, '/workspaces', body)
      })
    }

    function current(w: Space) {
      return [
        h('section', { class: 'panel stack' }, [
          h('h2', w.name), h('p', '待確認項目　' + (w.missing.map(k => gaps[k]).join('、') || '無')),
          h('p', '自動初判' + (w.autoTriage ? '已開啟' : '已停用') + '，預設產品　' + (w.defaultProductId || '未設定')),
          w.publicReporting && w.defaultProductId && uuid.test(w.defaultProductId)
            ? h('a', { href: '#/public/' + w.workspaceId + '/' + w.defaultProductId, target: '_blank', rel: 'noopener noreferrer' },
              '開啟公開報案入口（新分頁）')
            : h('p', w.publicReporting ? '公開報案尚缺預設產品。' : '公開報案已關閉。'),
          w.defaults && h('details', [h('summary', '已套用範本'), preview(w.defaults)]),
          h('p', '公告功能尚未開放，目前無法讀取或發布公告。'),
          !manage && h('p', '報案與工作區設定由組織管理員修改。'),
        ]),
        manage && page && form('修改工作區', [
          ...names('工作區', w), ...reportingFields(w), stateFields('工作區', w),
        ], data => save(page.request, '', { ...update(data, w), ...reporting(data, w) } satisfies Schema['UpdateWorkspace'], spaceTag)),
        publish && page && form('建立範本', templateFields(), data => save(page.request, '/templates', templateInput(data))),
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
        busy.value && h('p', { role: 'status' }, '正在處理設定…'),
        !busy.value && !ready.value && h('button', { type: 'button', onClick: () => ctx.refreshDirectory() }, '重新讀取組織與工作區'),
        ready.value && h('div', { class: 'stack', inert: busy.value, key: revision.value }, [
          space.value && current(space.value),
          system && manage && createSpace(),
          organization && form('修改組織', [...names('組織', organization), stateFields('組織', organization)],
            data => save(ctx.orgRequest, '', update(data, organization), orgTag)),
          platform && form('建立組織', names('組織'), data => save(ctx.platformRequest, '/organizations', creation(data))),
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
