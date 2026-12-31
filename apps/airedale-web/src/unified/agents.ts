import { note, type Text } from '../locale.ts'
import { agentText as t, sections } from '../locales/sdlc-ops.ts'
import { defineComponent, h, onBeforeUnmount, ref, shallowRef, watch, type PropType, type VNodeChild } from 'vue'
import { ApiError, type Schema } from './api.ts'
import { button, time } from './controls.ts'
import { facts } from './layout.ts'
import { failure, post } from './work-data.ts'
import { choice, checkResources, eligibility, instanceName, list, picker, recorded, reviews,
  type Change, type Resources, type Skill } from './agent-data.ts'
import { sync, useDefinitions, useDirectory, usePolicy, useRegistration, useStage } from './agent-forms.ts'
import { useSkills } from './agent-skills.ts'
import type { AdminContext } from './views.ts'

const path = '/agent-resources'
type Impact = Schema['AgentImpact']
type Trial = Schema['AgentTrialReport']
type Draft = Schema['SkillDraft']
function candidates(r: Resources, rows: Schema['StageEligibility'][]) {
  return rows.length ? rows.map(e => h('p', [e.nodeId, instanceName(r, e.instanceId), eligibility(e)].join(' · '))) :
    h('p', t.noCandidates)
}
function overview(r: Resources, open: (id: string) => void) {
  return [
    h('p', t.totals(r.draftRevision, r.definitions.length, r.instances.length)),
    ...r.catalogs.filter(c => c.state !== 'ready').map(c => h('p', { role: 'status' },
      [c.adapter.channel, c.key.connectionId, t.notReady, sync[c.state]].join(' · '))),
    !r.stages.length && h('p', t.noStages),
    ...r.stages.map(s => {
      const rows = r.eligibility.filter(e => e.nodeId === s.nodeId)
      return h('div', { class: 'ds-group' }, [
        h('h3', s.nodeId + ' · ' + list(s.roles)), h('small', t.requiredSkills + ' · ' + list(s.skillVersionIds)),
        !rows.some(e => e.eligible) && h('strong', t.manualRequired),
        candidates(r, rows), button(t.configure(s.nodeId), () => open(s.nodeId)),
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
      !!r.stages.length && picker(t.workflowStage, node.value, r.stages.map(s => s.nodeId), v => { node.value = v }),
      directory(node.value, () => {}), ...register(),
    ]
  }
  const section = ref<keyof typeof sections>(initial ? 'stage' : 'overview'), node = ref(initial || r.stages[0]?.nodeId || '')
  const stage = useStage(r, node.value, skills, preview), directory = useDirectory(r, trial)
  const definitions = useDefinitions(r, preview), policy = usePolicy(r, preview), catalog = useSkills(r, skills, preview, create)
  function open(value: string) {
    node.value = value
    stage.open(value)
    section.value = 'stage'
    report.value = undefined
  }
  return () => [
    choice(t.management, section.value, sections, v => { section.value = v; report.value = undefined }),
    ['stage', 'directory'].includes(section.value) && picker(t.workflowStage, node.value, r.stages.map(s => s.nodeId), v => {
      node.value = v
      stage.open(v)
      report.value = undefined
    }),
    section.value === 'overview' && overview(r, open),
    section.value === 'stage' && [
      stage.render(), h('h3', t.currentCandidates), candidates(r, r.eligibility.filter(e => e.nodeId === node.value)),
      button(t.directoryTrial, () => { section.value = 'directory' }),
    ],
    section.value === 'directory' && directory(node.value, () => { report.value = undefined }),
    section.value === 'bindings' && definitions(),
    section.value === 'skills' && catalog(),
    section.value === 'policy' && policy(),
  ]
}

export const Agents = defineComponent({
  props: { ctx: { type: Object as PropType<AdminContext>, required: true } },
  setup({ ctx }) {
    const personal = ctx.page === 'profile'
    const allowed = () => ctx.principal.kind === 'human' && ctx.workspace.state === 'active' && (personal ? ctx.workspace.roles.includes('developer') :
      ctx.page === 'settings' && ctx.workspaceAdmin && ctx.workspace.roles.includes('workspace_admin'))
    const controller = new AbortController(), signal = AbortSignal.any([controller.signal, ctx.signal])
    const busy = ref(false), error = note(), message = note(), impact = shallowRef<Impact>(), report = shallowRef<Trial>()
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
      error.value = ''
      message.value = ''
      report.value = undefined
      try { await action() }
      catch (e) {
        if (signal.aborted) return
        clear()
        error.value = () => failure(e)
      } finally { busy.value = false }
    }
    async function load(success: Text = '') {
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
          timer = setTimeout(() => { cancel(); error.value = () => t.expired }, remaining)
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
          const receipt = recorded(result)
          await load(() => t.applied(receipt))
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
          const receipt = recorded(result)
          await load(() => t.created(receipt))
        })
      }
      const form = manager(r, skills?.data.items ?? [], ctx.filter?.split(':')[1] ?? '', personal,
        ctx.principal.userId, preview, create, trial, report)
      render.value = () => {
        const p = impact.value, change = proposal.value
        const before = change?.action === 'bind_stage' ? r.stages.find(s => s.nodeId === change.stage.nodeId) : undefined
        const name = (id?: string) => r.definitions.find(d => d.definitionId === id)?.name ?? id ?? t.match
        return [
          p && h('div', { class: 'ds-group stack', tabindex: -1, onVnodeMounted: focus }, [
            h('h3', t.impact),
            before && change?.action === 'bind_stage' && facts([
              [t.revision, change.draftRevision],
              [t.agent, name(before.definitionId) + ' → ' + name(change.stage.definitionId)],
              [t.versions, list(before.skillVersionIds) + ' → ' + list(change.stage.skillVersionIds)],
            ]),
            change?.action === 'bind_stage' && [
              h('h4', t.before), candidates(r, r.eligibility.filter(e => e.nodeId === change.stage.nodeId)),
            ],
            change && h('details', [h('summary', t.reviewChanges), h('pre', JSON.stringify(change, null, 2))]),
            facts([[t.affected, list(p.affectedNodes)], [t.existing, list(p.affectedWorkItemIds)],
              [t.lost, list(p.lostCapabilities)], [t.validUntil, time(p.expiresAt)]]),
            h('h4', t.after), candidates(r, p.candidates),
            h('p', t.unchanged),
            h('div', { class: 'row' }, [button(t.cancelPreview, cancel), button(t.apply, apply, true)]),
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
      h('div', { class: 'ds-panel-head' }, [h('h2', personal ? t.personal : t.agents),
        button(personal && !render.value ? t.manage : t.reload, refresh, false, busy.value)]),
      h('small', t.synthetic),
      error.value && h('p', { role: 'alert', tabindex: -1, onVnodeMounted: focus }, error.value),
      h('p', { role: 'status' }, busy.value ? t.busy : message.value),
      render.value?.(),
      report.value && h('p', { role: 'status' }, t.trialResult(eligibility(report.value.eligibility))),
    ]) : null
  },
})
