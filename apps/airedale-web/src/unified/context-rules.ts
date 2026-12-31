import { h, reactive, ref, shallowRef, watch } from 'vue'
import { ApiError, id, type Schema } from './api.ts'
import { checkResources, instanceName, nodeKey, type Resources } from './agent-data.ts'
import { button, field, select, time } from './controls.ts'
import { categories, checked, compare, editor, keys, list, markdown, source, sources, type Session, type Source } from './context-shared.ts'
import { facts } from './layout.ts'
import { post, readCard } from './work-data.ts'
import type { AdminContext } from './views.ts'

type Scope = Schema['RuleScope']
type Version = Schema['RuleVersion']
type Preview = Schema['RulePreview']
const layers = { organization: '組織', workspace: '工作區', stage: '流程階段', role: '代理角色', work_item: '工作項目' }
const states = { pending: '待審', active: '有效', rejected: '已拒絕', revoked: '已撤銷' }
const conflicts = { mandatory_conflict: '強制規範衝突', repository_conflict: '程式庫衝突', revoked: '已撤銷',
  missing_source: '來源不可用', required_overflow: '必要內容超量' }
const actions = { inspect: '試算有效規範', create: '建立待審版本', import: '匯入待審版本', approve: '核准', reject: '拒絕', revoke: '撤銷', budget: '調整預算' }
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
  const docs = [...data.versions.map(v => ({ name: layers[v.scope.layer] + ' · ' + v.versionId, text: v.markdown })),
    ...data.repositoryRules.map(r => ({ name: source(r.source), text: r.markdown }))]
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
  const check = (a: keyof typeof actions) => button(actions[a] + (a === 'inspect' ? '' : '預覽'), () => run(() => inspect(a)))
  function result(p: Preview) {
    return h('section', { class: 'stack', 'aria-live': 'polite' }, [
      h('h3', actions[action.value] + ' · ' + time(p.expiresAt) + ' 到期'),
      facts([['有效規範版本', list(p.ruleVersionIds)], ['程式庫來源', list(p.repositoryRules.map(source))],
        ['影響節點', list(p.affectedNodes)], ['影響項目', list(p.affectedWorkItemIds)], ['收據', p.receipt.receiptId]]),
      p.effectiveMarkdown && markdown(p.effectiveMarkdown),
      ...p.conflicts.map(c => h('p', conflicts[c.code] + ' · ' + list(c.sources?.map(source)))),
      (!p.applicable || p.conflicts.length > 0) && h('strong', { role: 'alert' }, '無法套用，請人工處理。'),
      expired.value && h('p', { role: 'alert' }, '預覽已過期，請重新預覽。'),
      !expired.value && applicable(p, action.value) && button('確認' + actions[action.value], () => run(async () => {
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
        h('h3', '程式庫與目錄 AGENTS.md'),
        ...data.repositoryRules.map(x => h('details', [h('summary', source(x.source)), h('pre', x.markdown),
          button('帶入來源與原文', () => { draft.markdown = x.markdown; draft.imported = true; draft.sources = [{ ...x.source }] }, false, !editable())])),
      ]),
      h('div', { class: 'stack', key: v?.versionId ?? draft.layer }, [
        h('div', { class: 'row' }, [h('h2', layers[draft.layer] + '規範'), button(full.value ? '離開全螢幕' : '全螢幕編輯', () => { full.value = !full.value })]),
        v && facts([['版本', v.versionId], ['前版', v.previousVersionId || '無'], ['建立', time(v.createdAt)],
          ['狀態', states[v.state] + (v.mandatory ? ' · 強制' : ' · 補充')], ['範圍', target(v.scope) || layers[v.scope.layer]],
          ['來源', list(v.sources?.map(source))], ['審查者', v.reviewerId || '無'], ['理由', v.reason || '無']]),
        editable() ? [
          !v && !['workspace', 'organization'].includes(draft.layer) && field(layers[draft.layer] + ' ID', draft.key, x => { draft.key = x.trim() }),
          h('label', [h('input', { type: 'checkbox', checked: draft.mandatory, onChange: () => { draft.mandatory = !draft.mandatory } }), '強制規範']),
          ...editor(draft.markdown, x => { draft.markdown = x }, signal, x => {
            draft.markdown = x
            draft.imported = true
            draft.sources = []
          }),
          draft.imported && h('small', '匯入須附來源與版本，核准後才生效。'),
          v && draft.markdown !== v.markdown && compare(v.markdown, draft.markdown),
          sources(draft.sources),
          h('div', { class: 'row' }, [!draft.imported && check('create'), check('import')]),
          v && draft.markdown !== v.markdown && h('p', '編輯後須先建立待審版本。審查只適用已儲存的原文。'),
          v && !draft.imported && draft.markdown === v.markdown && draft.mandatory === v.mandatory &&
            JSON.stringify(draft.sources) === JSON.stringify(v.sources ?? []) && ['active', 'pending'].includes(v.state) && [field('審查理由', draft.reason, x => { draft.reason = x }),
            v.state === 'active' ? check('revoke') : h('div', { class: 'row' }, [check('approve'), check('reject')])],
        ] : [h('p', '此層唯讀。'), h('pre', draft.markdown)],
        select('比較版本', other.value, [{ value: '', label: '選擇比較版本或程式庫來源' },
          ...docs.map((d, i) => ({ label: d.name, value: String(i) }))], x => { other.value = x }),
        other.value && compare(docs[+other.value].text, draft.markdown),
        h('h3', '合成與衝突檢查'),
        h('div', { class: 'row' }, [
          field('流程節點', draft.node, x => { draft.node = x.trim() }),
          field('代理實例 ID', draft.instance, x => { draft.instance = x.trim() }),
          !r && (workspaceAdmin || ctx.workspace.roles.includes('developer')) && button('載入節點與代理', () => run(async () => {
            resources.value = checkResources((await read<Resources>('/agent-resources')).data)
          })),
          r && select('選擇節點', draft.node, ['', ...r.stages.map(x => x.nodeId)], x => { draft.node = x }),
          r && select('選擇代理', draft.instance, ['', ...r.instances.map(x => ({ value: x.instanceId, label: instanceName(r, x.instanceId) }))], x => { draft.instance = x }),
          check('inspect'),
        ]),
        h('h3', '節點 Token 預算'),
        ...data.budgets.map(x => h('details', [h('summary', x.nodeId + ' · ' + x.limit),
          ...keys.map(k => h('p', categories[k] + ' · ' + x.allocation[k])),
          workspaceAdmin && button('編輯預算', () => { draft.budget = structuredClone(x) })])),
        workspaceAdmin && [h('div', { class: 'row' }, [
          field('預算節點', b.nodeId, x => { b.nodeId = x.trim() }), field('Token 上限', String(b.limit), x => { b.limit = Number(x) }),
          ...keys.map(k => field(categories[k], String(b.allocation[k]), x => { b.allocation[k] = Number(x) })),
        ]), h('p', '配額合計 ' + keys.reduce((sum, k) => sum + b.allocation[k], 0) + ' / ' + b.limit),
        validBudget(b) ? check('budget') : h('small', '請填妥節點，六類非負整數配額合計須等於正整數上限。')],
        preview.value && result(preview.value),
      ]),
    ])
  }
}
