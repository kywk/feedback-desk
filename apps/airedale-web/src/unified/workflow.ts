import { computed, defineComponent, h, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch, type PropType, type Ref } from 'vue'
import { ApiError, id, type Schema } from './api.ts'
import { button, select, time } from './controls.ts'
import { viewSwitch } from './layout.ts'
import { failure, post } from './work-data.ts'
import { definition, differences, kinds, parseYaml, yaml, type Definition, type Node } from './workflow-data.ts'
import { addNode, choose, properties } from './workflow-fields.ts'
import { diagram, title } from './workflow-graph.ts'
import type { AdminContext } from './views.ts'

const templates = { manual: '純人工看板', bugfix: '修錯', feature: '功能開發', ai_sdlc: '完整 AI SDLC',
  code_review: '程式審查', research: '研究', maintenance: '維護', blank: '空白' }
const labels = { added: '新增', removed: '刪除', changed: '修改', moved: '移動' }
const modes = ['流程圖', '看板', 'YAML'].map(key => ({ key, label: key }))
type Editor = Schema['WorkflowEditor']
type Comparison = Schema['WorkflowComparison']
const clone = (v: Definition): Definition => definition(JSON.parse(JSON.stringify(v)))
function strong(etag: string) {
  if (!/^"[^"\s]+"$/.test(etag)) throw new ApiError(428)
  return etag
}
export const Workflow = defineComponent({
  props: { ctx: { type: Object as PropType<AdminContext>, required: true } },
  setup({ ctx }) {
    const controller = new AbortController(), signal = AbortSignal.any([ctx.signal, controller.signal])
    const editor = shallowRef<Editor>(), validation = shallowRef<Schema['WorkflowValidation']>()
    const draft = ref({ nodes: [], edges: [] }) as Ref<Definition>
    const mode = ref('流程圖'), tab = ref('basic'), index = ref(0), kind = ref<Node['kind']>('stage')
    const list = ref(true), panel = ref(true), full = ref(false), dirty = ref(false), confirming = ref(false)
    const busy = ref(false), message = ref(''), error = ref(''), template = ref<keyof typeof templates>('manual')
    const source = ref(''), input = ref<HTMLTextAreaElement>(), invalid = ref('')
    const left = ref(''), right = ref(''), a = shallowRef<Comparison>(), b = shallowRef<Comparison>()
    let match = '', comparison = 0
    function resetComparison() {
      comparison++
      a.value = b.value = undefined
    }
    function clear() {
      editor.value = validation.value = undefined
      source.value = invalid.value = message.value = left.value = right.value = match = ''
      resetComparison()
      draft.value = { nodes: [], edges: [] }
      full.value = false
    }
    signal.addEventListener('abort', clear, { once: true })
    onBeforeUnmount(() => controller.abort())
    function changed() {
      validation.value = undefined
      confirming.value = false
      error.value = ''
      dirty.value = true
      message.value = ''
    }
    watch(draft, changed, { deep: true, flush: 'sync' })
    const problem = computed(() => {
      if (invalid.value) return invalid.value
      try { definition(draft.value); return '' } catch (e) { return (e as Error).message }
    })
    function replace(v: Definition, saved = false) {
      draft.value = clone(v)
      source.value = yaml(v)
      invalid.value = ''
      dirty.value = !saved
      index.value = 0
      tab.value = 'basic'
    }
    function editYaml(text: string) {
      source.value = text
      changed()
      try {
        draft.value = parseYaml(text).value
        invalid.value = ''
        index.value = Math.min(index.value, Math.max(draft.value.nodes.length - 1, 0))
      } catch (e) { invalid.value = (e as Error).message }
    }
    function switchMode(v: string) {
      if (invalid.value || (v === 'YAML' && problem.value)) return
      if (v === 'YAML' && mode.value !== v) source.value = yaml(draft.value)
      mode.value = v
    }
    async function run(op: () => Promise<void>) {
      if (busy.value || signal.aborted) return
      busy.value = true
      error.value = message.value = ''
      comparison++
      try {
        if (!ctx.workspaceAdmin || !ctx.workspace.roles.includes('workspace_admin') || ctx.principal.kind !== 'human' ||
          !ctx.allowed.has('workflow')) throw new ApiError(403)
        await op()
      } catch (e) {
        if (signal.aborted) return
        if (!(e instanceof ApiError && [400, 422].includes(e.status) && editor.value)) clear()
        error.value = failure(e)
      } finally { busy.value = false }
    }
    async function load() {
      clear()
      const { data, etag } = await ctx.request<Editor>('/workflow/draft', { signal })
      signal.throwIfAborted()
      if (data.draft.workspaceId !== ctx.workspace.workspaceId) throw new ApiError(403)
      match = strong(etag)
      replace(data.draft.definition, true)
      editor.value = data
      left.value = data.draft.activeVersionId ?? data.versions[0]?.workflowVersionId ?? ''
      mode.value = '流程圖'
    }
    onMounted(() => run(load))
    async function save() {
      const e = editor.value!
      if (!dirty.value || problem.value) return
      const body: Schema['SaveWorkflowDraft'] = { draftRevision: e.draft.draftRevision, definition: clone(draft.value) }
      const { data, etag } = await ctx.request<Schema['SavedWorkflowDraft']>('/workflow/draft',
        { method: 'PUT', body, key: crypto.randomUUID(), match, signal })
      signal.throwIfAborted()
      if (data.receipt.state !== 'recorded' || data.draft.workspaceId !== ctx.workspace.workspaceId ||
        data.draft.workflowId !== e.draft.workflowId || data.draft.draftRevision <= body.draftRevision) throw new ApiError(412)
      match = strong(etag)
      editor.value = { ...e, draft: data.draft }
      replace(data.draft.definition, true)
      resetComparison()
      message.value = '草稿已儲存，請驗證新修訂。'
    }
    async function validate() {
      if (dirty.value || problem.value) return
      const { draftRevision } = editor.value!.draft
      validation.value = undefined
      confirming.value = false
      const result = await post<Schema['WorkflowValidation']>(ctx.request, '/workflow/validation', match, { draftRevision }, 200, signal)
      if (result.draftRevision !== draftRevision || result.receipt.state !== 'recorded') throw new ApiError(412)
      validation.value = result
      message.value = result.valid ? '驗證通過' : '驗證未通過，請依診斷修正。'
    }
    async function publish() {
      const { workflowId, draftRevision } = editor.value!.draft, check = validation.value
      if (!confirming.value || dirty.value || !check?.valid || !check.validationId || check.draftRevision !== draftRevision) return
      const validationId = check.validationId
      validation.value = undefined
      confirming.value = false
      const result = await post<Schema['PublishedWorkflowVersion']>(ctx.request, '/workflow/versions', match,
        { draftRevision, validationId }, 201, signal)
      if (result.workspaceId !== ctx.workspace.workspaceId || result.workflowId !== workflowId ||
          result.draftRevision !== draftRevision || result.validationId !== validationId || result.receipt.state !== 'recorded') throw new ApiError(412)
      await load()
      message.value = '已發布版本 ' + result.version + '，既有工單沿用原版。'
    }
    async function compare() {
      resetComparison()
      const stamp = comparison, current = editor.value!.draft
      async function read(key: string) {
        const { data } = await ctx.request<Editor>('/workflow/draft?compareVersionId=' + id(key), { signal })
        signal.throwIfAborted()
        if (data.draft.workspaceId !== current.workspaceId || data.draft.workflowId !== current.workflowId ||
          data.comparison?.workflowVersionId !== key) throw new ApiError(403)
        if (data.draft.draftRevision !== current.draftRevision) throw new ApiError(412)
        definition(data.comparison.definition)
        return data.comparison
      }
      try {
        const pair = await Promise.all([read(left.value), right.value ? read(right.value) : undefined])
        if (stamp === comparison && !signal.aborted) [a.value, b.value] = pair
      } catch (e) {
        if (signal.aborted) return
        if (stamp !== comparison && !(e instanceof ApiError && [401, 403, 404].includes(e.status))) return
        controller.abort()
        error.value = failure(e)
      }
    }
    function history(e: Editor) {
      const options = e.versions.map(v => ({ value: v.workflowVersionId, label: '版本 ' + v.version + ' · ' + time(v.publishedAt) }))
      const old = a.value, next = b.value?.definition ?? draft.value
      const changes = old && !problem.value && (b.value || dirty.value ? differences(old.definition, next) : old.changes)
      return h('details', [
        h('summary', '版本比較與複製'), h('div', { class: 'stack' }, [
          h('div', { class: 'row' }, [
            select('比較基準', left.value, options, v => { left.value = v; resetComparison() }),
            select('比較目標', right.value, [{ value: '', label: '目前草稿' }, ...options], v => { right.value = v; resetComparison() }),
            button('比較版本', compare, false, !left.value),
            old && button('複製基準版本至草稿', () => replace(old.definition)),
          ]),
          changes && old && [
            h('p', { role: 'status' }, '差異共 ' + changes.length + ' 項'),
            ...changes.map(c => h('code', [labels[c.kind], 'before' in c ? ' 原 ' + c.before : '', 'after' in c ? ' 新 ' + c.after : ''])),
            h('div', { class: 'wf-diff' }, [h('pre', yaml(old.definition)), h('pre', yaml(next))]),
          ],
        ]),
      ])
    }
    function diagnostics() {
      if (!validation.value?.diagnostics.length) return
      const parsed = parseYaml(mode.value === 'YAML' ? source.value : yaml(draft.value))
      return validation.value.diagnostics.map(d => h('div', { class: 'row', role: 'alert' }, [
        d.code + ' · ' + d.message, ...[d.pointer, ...d.relatedPointers ?? []].map(pointer => {
          const { start, end, line, col } = parsed.locate(pointer)
          const at = /^\/nodes\/(\d+)(?:\/|$)/.exec(pointer)
          const node = at && draft.value.nodes[Number(at[1])]
          return [button((pointer || '/') + ' · 第 ' + line + ' 行第 ' + col + ' 欄', () => {
            switchMode('YAML')
            nextTick(() => { input.value?.focus(); input.value?.setSelectionRange(start, end) })
          }), node && node.kind === 'stage' && node.processor.type === 'ai' &&
            button('配置階段 ' + node.nodeId, () => ctx.go('settings', 'agents:' + node.nodeId), false, dirty.value)]
        }),
      ]))
    }
    function graph(d: Definition) {
      const at = index.value, n = d.nodes[at]
      function focus(i: number) { index.value = i; panel.value = true; tab.value = 'basic' }
      function move(i: number) {
        d.nodes.splice(i, 0, ...d.nodes.splice(at, 1))
        index.value = i
      }
      function remove() {
        d.nodes.splice(at, 1)
        d.edges = d.edges.filter(e => e.from !== n.nodeId && e.to !== n.nodeId)
        if (d.entryNodeId === n.nodeId) delete d.entryNodeId
        focus(Math.max(0, at - 1))
      }
      return h('div', { class: 'wf-layout' }, [
        list.value && h('section', { class: 'wf-list stack' }, [
          h('h2', '列表順序'),
          ...d.nodes.map((node, i) => h('button', { type: 'button', 'aria-pressed': at === i, onClick: () => focus(i) }, title(node))),
          n && h('div', { class: 'row' }, [
            button('上移', () => move(at - 1), false, !at), button('下移', () => move(at + 1), false, at === d.nodes.length - 1),
            button('刪除節點與相連路徑', remove),
          ]),
        ]),
        h('section', { class: 'wf-diagram stack' }, [
          h('h2', mode.value), h('div', { class: 'row' }, [
            choose('節點類型', kind.value, kinds, v => { kind.value = v }),
            button('新增節點', () => { addNode(d, kind.value); focus(d.nodes.length - 1) }),
          ]),
          !n ? h('p', { class: 'ds-empty' }, '請新增節點或套用範本。') : diagram(d, at, focus, mode.value === '看板'),
        ]),
        panel.value && n && h('aside', { class: 'wf-properties stack' }, [
          n.kind === 'stage' && n.processor.type === 'ai' && [
            button('配置階段代理與技能', () => ctx.go('settings', 'agents:' + n.nodeId), false, dirty.value || !!problem.value),
            dirty.value && h('small', '請先儲存草稿再配置。'),
          ],
          h('h2', '節點屬性 · ' + title(n)), ...properties(d, n, tab.value, v => { tab.value = v }),
        ]),
      ])
    }
    function download() {
      const url = URL.createObjectURL(new Blob([yaml(draft.value)], { type: 'application/yaml' }))
      const a = document.createElement('a')
      a.href = url
      a.download = 'workflow.yaml'
      a.click()
      setTimeout(() => URL.revokeObjectURL(url), 0)
    }
    function render(e: Editor) {
      const valid = validation.value?.valid && !!validation.value.validationId && !dirty.value
      const active = e.versions.find(v => v.workflowVersionId === e.draft.activeVersionId)
      return [
        h('div', { class: 'ds-toolbar' }, [
          h('strong', '草稿修訂 ' + e.draft.draftRevision + (dirty.value ? ' · 未儲存' : '') + (active ? ' · 生效版本 ' + active.version : ' · 尚未發布')),
          h('div', { class: 'ds-toolbar-end' }, [
            button('儲存草稿', () => run(save), dirty.value, !dirty.value || !!problem.value),
            button('驗證草稿', () => run(validate), !dirty.value && !valid, dirty.value || !!problem.value),
            button('發布版本', () => { confirming.value = true }, !!valid, !valid),
          ]),
        ]),
        confirming.value && h('div', { class: 'notice row' }, [
          '新工單將採用此版。既有工單須另行預覽及移轉。',
          button('確認發布', () => run(publish)), button('取消', () => { confirming.value = false }),
        ]),
        problem.value && h('p', { role: 'alert' }, problem.value), diagnostics(),
        h('div', { class: 'row' }, [
          choose('流程範本', template.value, templates, v => { template.value = v }),
          button('套用範本', () => replace(e.templates[template.value])),
          button('匯出 YAML', download, false, !!problem.value),
          button(full.value ? '退出全螢幕' : '全螢幕編輯', () => { full.value = !full.value }),
        ]),
        !!e.versions.length && history(e),
        h('div', { class: 'row' }, [
          viewSwitch('流程檢視', modes, mode.value, switchMode, !!invalid.value),
          mode.value !== 'YAML' && [
            button(list.value ? '收合列表' : '展開列表', () => { list.value = !list.value }),
            button(panel.value ? '收合屬性' : '展開屬性', () => { panel.value = !panel.value }),
          ],
        ]),
        mode.value === 'YAML' ? [
          h('label', ['匯入 YAML', h('input', { type: 'file', accept: '.yaml,.yml', async onChange(event: Event) {
            const target = event.target as HTMLInputElement, file = target.files?.[0]
            target.value = ''
            if (file) await run(async () => { const text = await file.text(); signal.throwIfAborted(); editYaml(text) })
          } })]),
          h('label', ['流程 YAML', h('textarea', { ref: input, spellcheck: false, value: source.value,
            onInput: (event: Event) => editYaml((event.target as HTMLTextAreaElement).value) })]),
          invalid.value ? button('還原上次有效定義', () => replace(draft.value)) : h('small', '格式正確。儲存後請驗證路徑及版本資格。'),
        ] : graph(draft.value),
      ]
    }
    return () => h('section', { class: ['workflow ds-panel stack', { 'wf-full': full.value }],
      onKeydown: (e: KeyboardEvent) => { if (e.key === 'Escape') full.value = false } }, [
      error.value && h('div', { role: 'alert' }, [error.value, button('重新讀取', ctx.reload)]),
      busy.value && h('p', { role: 'status' }, '處理中…'),
      message.value && h('p', { role: 'status' }, message.value),
      editor.value && h('fieldset', { disabled: busy.value, class: 'stack' }, render(editor.value)),
    ])
  },
})
