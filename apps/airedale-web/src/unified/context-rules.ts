import { numbers } from '../locale.ts'
import { copy, layers, ruleStates as states, conflicts, ruleActions as actions } from '../locales/sdlc-ctx.ts'
import { h, reactive, ref, shallowRef, watch } from 'vue'
import { ApiError, id, type Schema } from './api.ts'
import { checkResources, instanceName, nodeKey, type Resources } from './agent-data.ts'
import { button, field, select, time } from './controls.ts'
import { categories, checked, compare, editor, keys, list, markdown, source, sources, type Session, type Source } from './context-shared.ts'
import { facts } from './layout.ts'
import { post, readCard } from './work-data.ts'
import type { AdminContext } from './views.ts'

const number = numbers()
type Scope = Schema['RuleScope']
type Version = Schema['RuleVersion']
type Preview = Schema['RulePreview']
const target = (s: Scope) => s.layer === 'stage' ? s.nodeId : s.layer === 'role' ? s.role : s.layer === 'work_item' ? s.workItemId : ''
export function applicable(p: Preview, action: string) {
  return action !== 'inspect' && p.applicable && !p.conflicts.length && Date.parse(p.expiresAt) > Date.now()
}
export function validBudget(b: Schema['ContextBudget']) {
  return nodeKey.test(b.nodeId) && b.limit > 0 && Number.isSafeInteger(b.limit) &&
    keys.every(k => Number.isSafeInteger(b.allocation[k]) && b.allocation[k] >= 0) &&
    keys.reduce((n, k) => n + b.allocation[k], 0) === b.limit
}
const emptyBudget = () => ({ nodeId: '', limit: 0, allocation: { rules: 0, roleSkills: 0, task: 0, memory: 0, artifacts: 0, reserve: 0 } })

export async function rules({ ctx, signal, read, run, write }: Session) {
  const { orgAdmin } = ctx as AdminContext
  const workspaceAdmin = (ctx as AdminContext).workspaceAdmin && ctx.workspace.roles.includes('workspace_admin')
  const { data, etag } = await read<Schema['RuleCatalog']>('/rules')
  const resources = shallowRef<Resources>(), full = ref(false), preview = shallowRef<Preview>()
  const selected = shallowRef<Version>(), other = ref(''), action = ref<keyof typeof actions>('inspect')
  const fresh = () => ({ layer: 'workspace' as Scope['layer'], key: '', markdown: '', imported: false, mandatory: false,
    node: '', instance: '', reason: '', sources: [] as Source[], budget: emptyBudget() })
  const draft = reactive(fresh())
  const docs = [...data.versions.map(v => ({ name: () => layers[v.scope.layer] + ' · ' + v.versionId, text: v.markdown })),
    ...data.repositoryRules.map(r => ({ name: () => source(r.source), text: r.markdown }))]
  const editable = () => draft.layer === 'organization' ? orgAdmin :
    draft.layer === 'work_item' ? ctx.workspace.roles.includes('developer') : workspaceAdmin
  function open(layer: Scope['layer'], v?: Version) {
    selected.value = v
    other.value = ''
    Object.assign(draft, fresh(), { layer, key: v ? target(v.scope) : '', node: v?.scope.layer === 'stage' ? v.scope.nodeId : '', markdown: v?.markdown ?? '',
      mandatory: v?.mandatory ?? false, sources: structuredClone(v?.sources ?? []) })
    preview.value = undefined
  }
  const expired = ref(false)
  let timer: ReturnType<typeof setTimeout> | undefined
  signal.addEventListener('abort', () => clearTimeout(timer), { once: true })
  const stop = watch(draft, () => { preview.value = undefined }, { flush: 'sync' })
  signal.addEventListener('abort', stop, { once: true })
  async function inspect(a: keyof typeof actions) {
    preview.value = undefined
    action.value = a
    const { layer, key, node, instance, mandatory, reason, budget } = draft
    const body: Schema['PreviewRuleChange'] = { change: { action: 'inspect' } }
    if (a !== 'budget' && (node || instance)) {
      if (!nodeKey.test(node)) throw new ApiError(400)
      body.nodeId = node
      if (instance) body.instanceId = id(instance)
    }
    if (layer === 'stage' && key && !body.nodeId && a !== 'budget') body.nodeId = key
    const snapshot = JSON.stringify(draft)
    const v = selected.value
    if (a === 'budget') {
      if (!workspaceAdmin || !validBudget(budget)) throw new ApiError(400)
      body.change = { action: a, budget }
      body.nodeId = budget.nodeId
    } else if (a !== 'inspect') {
      if (!editable()) throw new ApiError(403)
      if (layer === 'work_item') {
        const { item } = await readCard(ctx, key, signal)
        if (item.state === 'completed' || item.assignee !== ctx.principal.userId) throw new ApiError(403)
        body.expected = { ticket: item.ticket, current: item.current }
      }
      if (a === 'create' || a === 'import') {
        if (a === 'create' && draft.imported || !draft.markdown.trim() || draft.markdown.length > 65536 ||
          (layer === 'role' || layer === 'stage') && !nodeKey.test(key)) throw new ApiError(400)
        const scope: Scope = layer === 'stage' ? { layer, nodeId: key } : layer === 'role' ? { layer, role: key } :
          layer === 'work_item' ? { layer, workItemId: key } : { layer }
        const base = { scope, mandatory, markdown: draft.markdown, ...(v && { previousVersionId: v.versionId }) }
        body.change = a === 'import' ? { ...base, action: a, sources: checked(draft.sources) } :
          { ...base, action: a, ...(draft.sources.length && { sources: checked(draft.sources) }) }
      } else {
        if (!v || !reason.trim()) throw new ApiError(400)
        body.change = { action: a, versionId: v.versionId, reason }
      }
    }
    if (snapshot !== JSON.stringify(draft)) throw new ApiError(412)
    const result = await post<Preview>(ctx.request, '/rules/preview', etag, body, 200, signal)
    if (snapshot !== JSON.stringify(draft) || signal.aborted) return
    clearTimeout(timer)
    expired.value = false
    preview.value = result
    timer = setTimeout(() => { expired.value = true }, Math.max(0, Date.parse(result.expiresAt) - Date.now()))
  }
  const check = (a: keyof typeof actions) => button(a === 'inspect' ? actions[a] : copy.preview(actions[a]), () => run(() => inspect(a)))
  function result(p: Preview) {
    return h('section', { class: 'stack', 'aria-live': 'polite' }, [
      h('h3', copy.expires(actions[action.value], time(p.expiresAt))),
      facts([[copy.effective, list(p.ruleVersionIds)], [copy.repositorySources, list(p.repositoryRules.map(source))],
        [copy.affectedNodes, list(p.affectedNodes)], [copy.affectedItems, list(p.affectedWorkItemIds)], [copy.receiptId, p.receipt.receiptId]]),
      p.effectiveMarkdown && markdown(p.effectiveMarkdown),
      ...p.conflicts.map(c => h('p', conflicts[c.code] + ' · ' + list(c.sources?.map(source)))),
      (!p.applicable || p.conflicts.length > 0) && h('strong', { role: 'alert' }, copy.cannotApply),
      expired.value && h('p', { role: 'alert' }, copy.expired),
      !expired.value && applicable(p, action.value) && button(copy.confirm(actions[action.value]), () => run(async () => {
        if (preview.value !== p || !applicable(p, action.value)) throw new ApiError(412)
        preview.value = undefined
        await write('/rules/apply', etag, { previewId: p.previewId, confirmed: true } satisfies Schema['ApplyRuleChange'])
      }), true),
    ])
  }
  return () => {
    const v = selected.value, b = draft.budget, r = resources.value
    return h('div', { class: ['context-rules', { 'context-full': full.value }], onKeydown(e: KeyboardEvent) {
      if (e.key === 'Escape' && full.value) { e.stopPropagation(); full.value = false }
    } }, [
      h('aside', { class: 'stack' }, [
        ...(Object.keys(layers) as Scope['layer'][]).map(layer => h('div', { class: 'stack' }, [
          button(layers[layer], () => open(layer)),
          ...data.versions.filter(x => x.scope.layer === layer).map(x =>
            button([states[x.state], target(x.scope), x.versionId].filter(Boolean).join(' · '), () => open(layer, x))),
        ])),
        h('h3', copy.agentsFiles),
        ...data.repositoryRules.map(x => h('details', [h('summary', source(x.source)), h('pre', x.markdown),
          button(copy.useSource, () => { draft.markdown = x.markdown; draft.imported = true; draft.sources = [{ ...x.source }] }, false, !editable())])),
      ]),
      h('div', { class: 'stack', key: v?.versionId ?? draft.layer }, [
        h('div', { class: 'row' }, [h('h2', copy.layerRules(layers[draft.layer])), button(full.value ? copy.exitFull : copy.editFull, () => { full.value = !full.value })]),
        v && facts([[copy.version, v.versionId], [copy.previous, v.previousVersionId || copy.none], [copy.created, time(v.createdAt)],
          [copy.status, states[v.state] + (v.mandatory ? copy.mandatorySuffix : copy.additionalSuffix)], [copy.scope, target(v.scope) || layers[v.scope.layer]],
          [copy.source, list(v.sources?.map(source))], [copy.reviewer, v.reviewerId || copy.none], [copy.reason, v.reason || copy.none]]),
        editable() ? [
          !v && !['workspace', 'organization'].includes(draft.layer) && field(layers[draft.layer] + ' ID', draft.key, x => { draft.key = x.trim() }),
          h('label', [h('input', { type: 'checkbox', checked: draft.mandatory, onChange: () => { draft.mandatory = !draft.mandatory } }), copy.mandatory]),
          ...editor(draft.markdown, x => { draft.markdown = x }, signal, x => {
            draft.markdown = x
            draft.imported = true
            draft.sources = []
          }),
          draft.imported && h('small', copy.importHint),
          v && draft.markdown !== v.markdown && compare(v.markdown, draft.markdown),
          sources(draft.sources),
          h('div', { class: 'row' }, [!draft.imported && check('create'), check('import')]),
          v && draft.markdown !== v.markdown && h('p', copy.editHint),
          v && !draft.imported && draft.markdown === v.markdown && draft.mandatory === v.mandatory &&
            JSON.stringify(draft.sources) === JSON.stringify(v.sources ?? []) && ['active', 'pending'].includes(v.state) && [field(copy.reviewReason, draft.reason, x => { draft.reason = x }),
            v.state === 'active' ? check('revoke') : h('div', { class: 'row' }, [check('approve'), check('reject')])],
        ] : [h('p', copy.readOnly), h('pre', draft.markdown)],
        select(copy.compare, other.value, [{ value: '', label: copy.chooseComparison },
          ...docs.map((d, i) => ({ label: d.name(), value: String(i) }))], x => { other.value = x }),
        other.value && compare(docs[+other.value].text, draft.markdown),
        h('h3', copy.composition),
        h('div', { class: 'row' }, [
          field(copy.workflowNode, draft.node, x => { draft.node = x.trim() }),
          field(copy.instance, draft.instance, x => { draft.instance = x.trim() }),
          !r && (workspaceAdmin || ctx.workspace.roles.includes('developer')) && button(copy.loadAgents, () => run(async () => {
            resources.value = checkResources((await read<Resources>('/agent-resources')).data)
          })),
          r && select(copy.chooseNode, draft.node, ['', ...r.stages.map(x => x.nodeId)], x => { draft.node = x }),
          r && select(copy.chooseAgent, draft.instance, ['', ...r.instances.map(x => ({ value: x.instanceId, label: instanceName(r, x.instanceId) }))], x => { draft.instance = x }),
          check('inspect'),
        ]),
        h('h3', copy.nodeBudget),
        ...data.budgets.map(x => h('details', [h('summary', x.nodeId + ' · ' + number(x.limit)),
          ...keys.map(k => h('p', categories[k] + ' · ' + number(x.allocation[k]))),
          workspaceAdmin && button(copy.editBudget, () => { draft.budget = structuredClone(x) })])),
        workspaceAdmin && [h('div', { class: 'row' }, [
          field(copy.budgetNode, b.nodeId, x => { b.nodeId = x.trim() }), field(copy.tokenLimit, String(b.limit), x => { b.limit = Number(x) }),
          ...keys.map(k => field(categories[k], String(b.allocation[k]), x => { b.allocation[k] = Number(x) })),
        ]), h('p', copy.total(keys.reduce((sum, k) => sum + b.allocation[k], 0), b.limit)),
        validBudget(b) ? check('budget') : h('small', copy.budgetHint)],
        preview.value && result(preview.value),
      ]),
    ])
  }
}
