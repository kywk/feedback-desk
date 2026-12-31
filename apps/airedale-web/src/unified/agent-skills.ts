import { h, ref, shallowRef } from 'vue'
import type { Schema } from './api.ts'
import { button, field } from './controls.ts'
import { facts } from './layout.ts'
import { checks, choice, entries, list, nodeKey, reviews, roleOptions, scopes, values,
  type Preview, type Resources, type Skill } from './agent-data.ts'

type Draft = Schema['SkillDraft']
const labels = { skillKey: '技能代號', name: '技能名稱', purpose: '用途', version: '版本', source: '來源',
  sourceRef: '來源參照', instructions: 'SKILL.md', references: '參考文件', scripts: '腳本', tools: '工具需求',
  capabilities: '能力需求', roles: '角色', stages: '適用階段', expectedInput: '預期輸入', expectedOutput: '預期輸出',
  previousVersionId: '前版識別碼' } satisfies Record<keyof Draft, string>
const evidenceId = /^[a-f0-9]{8}-[a-f0-9]{4}-7[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/i
const sources = { workspace: scopes.workspace, organization: scopes.organization, external: scopes.external }
const textKeys = ['skillKey', 'name', 'purpose', 'version', 'sourceRef', 'expectedInput', 'expectedOutput', 'instructions'] as const
const arrays = ['references', 'scripts', 'tools', 'capabilities'] as const
function summary(s: Skill) {
  return [s.draft.name, s.draft.version, scopes[s.draft.source], reviews[s.review], s.enabled ? '啟用中' : '未啟用'].join(' · ')
}
function usage(s: Skill) {
  return facts([['版本識別碼', s.skillVersionId], ['相容實例', list(s.compatibleInstanceIds)],
    ['使用中的代理定義', list(s.usedByDefinitionIds)], ['使用中的流程版本', list(s.workflowVersionIds)],
    ['來源與安全審查證據', s.reviewEvidenceId ?? '尚無']])
}
export function differences(before: Draft, after: Draft) {
  return (Object.keys(labels) as (keyof Draft)[]).filter(key => key !== 'previousVersionId' &&
    JSON.stringify(before[key]) !== JSON.stringify(after[key])).map(key => h('div', { class: 'ds-group' }, [
    h('strong', labels[key]), h('pre', '原版　' + String(before[key])), h('pre', '新版　' + String(after[key])),
  ]))
}
// Render a safe text preview. References and scripts never become links or executable HTML.
function markdown(text: string) {
  return h('div', { class: 'ds-group' }, text.split(/\r?\n/).map(line =>
    /^#{1,6} /.test(line) ? h('strong', line.replace(/^#+ /, '')) : h('p', line)))
}
export function useSkills(r: Resources, skills: Skill[], preview: Preview, create: (draft: Draft) => void) {
  const selected = shallowRef<Skill>(), evidence = ref(''), reason = ref('')
  const draft = ref<Draft>()
  const lists = ref({ references: '', scripts: '', tools: '', capabilities: '' })
  function edit(base?: Skill) {
    draft.value = base ? { ...structuredClone(base.draft), version: '', previousVersionId: base.skillVersionId } :
      { name: '', skillKey: '', version: '', purpose: '', instructions: '', source: 'workspace', sourceRef: '',
        tools: [], capabilities: [], references: [], scripts: [], roles: [], stages: [], expectedInput: '', expectedOutput: '' }
    for (const k of arrays) lists.value[k] = draft.value[k].join(', ')
  }
  function back() {
    selected.value = draft.value = undefined
    reason.value = evidence.value = ''
  }
  function editor(d: Draft, base?: Skill) {
    const next = { ...d }
    for (const k of arrays) next[k] = values(lists.value[k])
    const valid = d.roles.every(role => r.roles.some(x => x.key === role)) &&
      d.stages.every(node => r.stages.some(x => x.nodeId === node)) && nodeKey.test(d.skillKey) && textKeys.every(k => d[k].trim()) && d.roles.length && d.stages.length &&
      !skills.some(s => s.draft.skillKey === d.skillKey && s.draft.version === d.version.trim())
    return [
      h('h3', base ? '建立新版 · ' + summary(base) : '新增技能'),
      h('p', '每版都需重新審查。只填受控參照，不執行腳本。工具與能力需求不授予權限。'),
      choice('來源', d.source, sources, v => { d.source = v }),
      ...textKeys.map(k => base && k === 'skillKey' ? h('strong', d.skillKey) :
        field(labels[k], d[k], v => { d[k] = v }, k === 'instructions')),
      h('h4', 'SKILL.md 預覽'), markdown(d.instructions),
      ...arrays.map(k => entries(labels[k], lists.value[k], v => { lists.value[k] = v })),
      checks('角色', d.roles, [...roleOptions(r), ...d.roles.filter(key => !r.roles.some(x => x.key === key))
        .map(value => ({ value, label: '失效 · ' + value }))]),
      checks('適用階段', d.stages, [...r.stages.map(x => ({ value: x.nodeId, label: x.nodeId })),
        ...d.stages.filter(node => !r.stages.some(x => x.nodeId === node)).map(value => ({ value, label: '失效 · ' + value }))]),
      base && [h('h4', '升版前使用情形'), usage(base), ...differences(base.draft, next)],
      !valid && h('small', '請填妥技能資料，使用未重複的版本，並選擇有效角色與階段。'),
      button('建立待審版本', () => create({ ...next, version: next.version.trim() }), true, !valid),
    ]
  }
  function review(s: Skill) {
    const d = s.draft, previous = skills.find(x => x.skillVersionId === d.previousVersionId)
    const common = { skillVersionId: s.skillVersionId, reason: reason.value.trim() }
    const pending = s.review === 'pending', approved = s.review === 'approved'
    return [
      h('h3', summary(s)), usage(s),
      facts((Object.keys(labels) as (keyof Draft)[]).filter(k => k !== 'instructions').map(k =>
        [labels[k], Array.isArray(d[k]) ? list(d[k]) : d[k] ?? '無'])),
      h('pre', d.instructions), h('h4', 'SKILL.md 預覽'), markdown(d.instructions),
      d.previousVersionId && [h('h4', '與前版差異'), previous ? differences(previous.draft, d) : '無權查看或找不到前版'],
      button('編輯為新版', () => edit(s)),
      (pending || approved) && field('技能變更理由', reason.value, v => { reason.value = v }),
      pending && [
        field('來源與安全審查證據 ID', evidence.value, v => { evidence.value = v }),
        ...(['approve_skill', 'reject_skill'] as const).map(action =>
          button(action === 'approve_skill' ? '預覽核准技能' : '預覽拒絕技能',
            () => preview({ action, ...common, reviewEvidenceId: evidence.value.trim() }),
            false, !evidenceId.test(evidence.value.trim()) || !common.reason)),
      ],
      approved && !s.enabled && !!s.reviewEvidenceId && button('預覽啟用技能',
        () => preview({ action: 'enable_skill', ...common }), false, !common.reason),
      approved && button('預覽撤銷技能', () => preview({ action: 'revoke_skill', ...common }), false, !common.reason),
    ]
  }
  return () => {
    const s = selected.value
    if (draft.value || s) return [button('返回技能目錄', back), ...(draft.value ? editor(draft.value, s) : review(s!))]
    return [button('新增技能', () => edit()), ...skills.map(item => h('div', { class: 'ds-group' }, [
      button(summary(item), () => { selected.value = item }),
      h('p', item.draft.purpose + ' · ' + list(item.draft.stages)), h('p', item.draft.instructions.slice(0, 160)),
      h('small', '相容實例 · ' + list(item.compatibleInstanceIds)),
    ]))]
  }
}
