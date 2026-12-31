import { defineComponent, h, onBeforeUnmount, ref, shallowRef, watch, type PropType, type VNodeChild } from 'vue'
import { ApiError, type Schema } from './api.ts'
import { button, time } from './controls.ts'
import { facts } from './layout.ts'
import { failure, post } from './work-data.ts'
import { checkResources, eligibility, instanceName, list, picker, recorded, reviews,
  type Change, type Resources, type Skill } from './agent-data.ts'
import { sync, useDefinitions, useDirectory, usePolicy, useRegistration, useStage } from './agent-forms.ts'
import { useSkills } from './agent-skills.ts'
import type { AdminContext } from './views.ts'

const path = '/agent-resources'
const sections = ['資源總覽', '階段配置', '代理目錄', '角色與綁定', '技能目錄', '派工政策']
type Impact = Schema['AgentImpact']
type Trial = Schema['AgentTrialReport']
type Draft = Schema['SkillDraft']
function candidates(r: Resources, rows: Schema['StageEligibility'][]) {
  return rows.length ? rows.map(e => h('p', [e.nodeId, instanceName(r, e.instanceId), eligibility(e)].join(' · '))) :
    h('p', '沒有可見候選。')
}
function overview(r: Resources, open: (id: string) => void) {
  return [
    h('p', '草稿修訂 ' + r.draftRevision + ' · ' + r.definitions.length + ' 個定義 · ' + r.instances.length + ' 個實例'),
    ...r.catalogs.filter(c => c.state !== 'ready').map(c => h('p', { role: 'status' },
      [c.adapter.channel, c.key.connectionId, '目錄尚未就緒', sync[c.state]].join(' · '))),
    !r.stages.length && h('p', '目前沒有 AI 階段。'),
    ...r.stages.map(s => {
      const rows = r.eligibility.filter(e => e.nodeId === s.nodeId)
      return h('div', { class: 'ds-group' }, [
        h('h3', s.nodeId + ' · ' + list(s.roles)), h('small', '必要技能 · ' + list(s.skillVersionIds)),
        !rows.some(e => e.eligible) && h('strong', '沒有合格候選，需人工處理'),
        candidates(r, rows), button('配置階段 ' + s.nodeId, () => open(s.nodeId)),
      ])
    }),
  ]
}

function manager(r: Resources, skills: Skill[], initial: string, personal: boolean, userId: string,
  preview: (change: Change) => void, create: (draft: Draft) => void, trial: (input: Schema['BindingTrial']) => void,
  report: { value?: Trial }) {
  if (personal) {
    const own = r.definitions.filter(d => d.scope === 'personal' && d.ownerId === userId)
    const instances = r.instances.filter(i => own.some(d => d.definitionId === i.definitionId))
    const register = useRegistration(r, preview), node = ref(r.stages[0]?.nodeId ?? '')
    const directory = useDirectory({ ...r, definitions: own, instances })
    return () => [
      ...own.map(d => h('p', [d.name, reviews[d.approval], list(d.roles)].join(' · '))),
      !!r.stages.length && picker('流程階段', node.value, r.stages.map(s => s.nodeId), v => { node.value = v }),
      directory(node.value, () => {}), ...register(),
    ]
  }
  const section = ref(initial ? '階段配置' : '資源總覽'), node = ref(initial || r.stages[0]?.nodeId || '')
  const stage = useStage(r, node.value, skills, preview), directory = useDirectory(r, trial)
  const definitions = useDefinitions(r, preview), policy = usePolicy(r, preview), catalog = useSkills(r, skills, preview, create)
  function open(value: string) {
    node.value = value
    stage.open(value)
    section.value = '階段配置'
    report.value = undefined
  }
  return () => [
    picker('資源管理', section.value, sections, v => { section.value = v; report.value = undefined }),
    ['階段配置', '代理目錄'].includes(section.value) && picker('流程階段', node.value, r.stages.map(s => s.nodeId), v => {
      node.value = v
      stage.open(v)
      report.value = undefined
    }),
    section.value === '資源總覽' && overview(r, open),
    section.value === '階段配置' && [
      stage.render(), h('h3', '目前草稿候選'), candidates(r, r.eligibility.filter(e => e.nodeId === node.value)),
      button('查看代理與試跑', () => { section.value = '代理目錄' }),
    ],
    section.value === '代理目錄' && directory(node.value, () => { report.value = undefined }),
    section.value === '角色與綁定' && definitions(),
    section.value === '技能目錄' && catalog(),
    section.value === '派工政策' && policy(),
  ]
}

export const Agents = defineComponent({
  props: { ctx: { type: Object as PropType<AdminContext>, required: true } },
  setup({ ctx }) {
    const personal = ctx.page === 'profile'
    const allowed = () => ctx.principal.kind === 'human' && ctx.workspace.state === 'active' && (personal ? ctx.workspace.roles.includes('developer') :
      ctx.page === 'settings' && ctx.workspaceAdmin && ctx.workspace.roles.includes('workspace_admin'))
    const controller = new AbortController(), signal = AbortSignal.any([controller.signal, ctx.signal])
    const busy = ref(false), error = ref(''), message = ref(''), impact = shallowRef<Impact>(), report = shallowRef<Trial>()
    const render = shallowRef<() => VNodeChild[]>()
    watch(allowed, ok => { if (!ok) controller.abort() }, { flush: 'sync' })
    const proposal = shallowRef<Change>()
    let timer: ReturnType<typeof setTimeout> | undefined
    function cancel() {
      clearTimeout(timer)
      impact.value = proposal.value = undefined
    }
    function clear() {
      cancel()
      render.value = report.value = undefined
      message.value = ''
    }
    signal.addEventListener('abort', clear, { once: true })
    onBeforeUnmount(() => controller.abort())
    async function run(action: () => Promise<void>) {
      if (signal.aborted || busy.value || !allowed()) return
      busy.value = true
      error.value = message.value = ''
      report.value = undefined
      try { await action() }
      catch (e) {
        if (signal.aborted) return
        clear()
        error.value = failure(e)
      } finally { busy.value = false }
    }
    async function load(success = '') {
      clear()
      const { data, etag } = await ctx.request<Resources>(path, { signal })
      signal.throwIfAborted()
      const r = checkResources(data)
      const skills = personal ? undefined : await ctx.request<Schema['SkillCatalog']>('/skills', { signal })
      signal.throwIfAborted()
      const send = <T>(suffix: string, body: unknown) => post<T>(ctx.request, path + suffix, etag, body, 200, signal)
      function preview(change: Change) {
        if (personal !== (change.action === 'register_personal') || impact.value) return
        return run(async () => {
          const result = await send<Impact>('/preview', change)
          recorded(result)
          const remaining = Date.parse(result.expiresAt) - Date.now()
          if (!(remaining > 0)) throw new ApiError(412)
          proposal.value = change
          impact.value = result
          timer = setTimeout(() => { cancel(); error.value = '預覽已過期，請重新預覽。' }, remaining)
        })
      }
      function apply() {
        const p = impact.value
        if (!p) return
        cancel()
        return run(async () => {
          if (!(Date.parse(p.expiresAt) > Date.now())) throw new ApiError(412)
          const result = await send<Schema['AppliedAgentChange']>('/apply',
            { previewId: p.previewId, confirmed: true } satisfies Schema['ConfirmAgentChange'])
          if (p.previewId !== result.previewId) throw new ApiError(412)
          await load('已套用變更 · 收據 ' + recorded(result))
        })
      }
      function trial(input: Schema['BindingTrial']) {
        return run(async () => {
          const result = await send<Trial>('/trials', input)
          if (result.synthetic !== true || result.controlModelCalls !== 0 || result.eligibility.instanceId !== input.instanceId ||
            result.eligibility.nodeId !== input.nodeId) throw new ApiError(403)
          recorded(result)
          report.value = result
        })
      }
      function create(draft: Draft) {
        if (!skills) return
        return run(async () => {
          const result = await post<Schema['CreatedSkillVersion']>(ctx.request, '/skills', skills.etag, draft, 200, signal)
          await load('已建立待審版本 · 收據 ' + recorded(result))
        })
      }
      const form = manager(r, skills?.data.items ?? [], ctx.filter?.split(':')[1] ?? '', personal,
        ctx.principal.userId, preview, create, trial, report)
      render.value = () => {
        const p = impact.value, change = proposal.value
        const before = change?.action === 'bind_stage' ? r.stages.find(s => s.nodeId === change.stage.nodeId) : undefined
        const name = (id?: string) => r.definitions.find(d => d.definitionId === id)?.name ?? id ?? '依角色配對'
        return [
          p && h('div', { class: 'ds-group stack', tabindex: -1, onVnodeMounted: focus }, [
            h('h3', '變更影響預覽'),
            before && change?.action === 'bind_stage' && facts([
              ['草稿修訂', change.draftRevision],
              ['指定代理', name(before.definitionId) + ' → ' + name(change.stage.definitionId)],
              ['技能版本', list(before.skillVersionIds) + ' → ' + list(change.stage.skillVersionIds)],
            ]),
            change?.action === 'bind_stage' && [
              h('h4', '變更前候選'), candidates(r, r.eligibility.filter(e => e.nodeId === change.stage.nodeId)),
            ],
            change && h('details', [h('summary', '核對變更內容'), h('pre', JSON.stringify(change, null, 2))]),
            facts([['受影響階段', list(p.affectedNodes)], ['既有工作', list(p.affectedWorkItemIds)],
              ['可能失去的能力', list(p.lostCapabilities)], ['有效至', time(p.expiresAt)]]),
            h('h4', '變更後候選'), candidates(r, p.candidates),
            h('p', '不改寫既有任務。正式派工仍須逐次驗權。'),
            h('div', { class: 'row' }, [button('取消預覽', cancel), button('確認套用', apply, true)]),
          ]),
          !p && h('fieldset', { class: 'stack', disabled: busy.value }, form()),
        ]
      }
      message.value = success
    }
    const focus = ({ el }: { el: unknown }) => (el as HTMLElement).focus?.()
    const refresh = () => run(() => load())
    if (!personal && allowed()) refresh()
    return () => allowed() && !signal.aborted ? h('section', { class: 'ds-panel stack agent-resources' }, [
      h('div', { class: 'ds-panel-head' }, [h('h2', personal ? '個人代理' : '代理與技能'),
        button(personal && !render.value ? '管理個人代理' : '重新讀取資源', refresh, false, busy.value)]),
      h('small', '僅限合成執行端。試跑不外送、不呼叫模型或正式工具。'),
      error.value && h('p', { role: 'alert', tabindex: -1, onVnodeMounted: focus }, error.value),
      h('p', { role: 'status' }, busy.value ? '處理中…' : message.value),
      render.value?.(),
      report.value && h('p', { role: 'status' }, '試跑結果 · ' + eligibility(report.value.eligibility) + ' · 控制模型呼叫 0'),
    ]) : null
  },
})
