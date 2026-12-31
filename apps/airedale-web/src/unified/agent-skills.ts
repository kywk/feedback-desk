import { agentText as t, skillFields } from '../locales/sdlc-ops.ts'
import { h, ref, shallowRef } from 'vue'
import type { Schema } from './api.ts'
import { button, field } from './controls.ts'
import { facts } from './layout.ts'
import { checks, choice, entries, list, nodeKey, reviews, roleOptions, scopes, values,
  type Preview, type Resources, type Skill } from './agent-data.ts'

type Draft = Schema['SkillDraft']
const labels = skillFields satisfies Record<keyof Draft, string>
const evidenceId = /^[a-f0-9]{8}-[a-f0-9]{4}-7[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/i
const sources = () => ({ workspace: scopes.workspace, organization: scopes.organization, external: scopes.external })
const textKeys = ['skillKey', 'name', 'purpose', 'version', 'sourceRef', 'expectedInput', 'expectedOutput', 'instructions'] as const
const arrays = ['references', 'scripts', 'tools', 'capabilities'] as const
function summary(s: Skill) {
  return [s.draft.name, s.draft.version, scopes[s.draft.source], reviews[s.review], s.enabled ? t.enabled : t.disabled].join(' · ')
}
function usage(s: Skill) {
  return facts([[t.versionId, s.skillVersionId], [t.compatible, list(s.compatibleInstanceIds)],
    [t.usedDefinitions, list(s.usedByDefinitionIds)], [t.usedVersions, list(s.workflowVersionIds)],
    [t.reviewEvidence, s.reviewEvidenceId ?? t.notYet]])
}
export function differences(before: Draft, after: Draft) {
  return (Object.keys(labels) as (keyof Draft)[]).filter(key => key !== 'previousVersionId' &&
    JSON.stringify(before[key]) !== JSON.stringify(after[key])).map(key => h('div', { class: 'ds-group' }, [
    h('strong', labels[key]), h('pre', t.original(String(before[key]))), h('pre', t.updated(String(after[key]))),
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
      h('h3', base ? t.newVersion + ' · ' + summary(base) : t.addSkill),
      h('p', t.reviewEach),
      choice(t.source, d.source, sources(), v => { d.source = v }),
      ...textKeys.map(k => base && k === 'skillKey' ? h('strong', d.skillKey) :
        field(labels[k], d[k], v => { d[k] = v }, k === 'instructions')),
      h('h4', t.previewFile), markdown(d.instructions),
      ...arrays.map(k => entries(labels[k], lists.value[k], v => { lists.value[k] = v })),
      checks(t.roles, d.roles, [...roleOptions(r), ...d.roles.filter(key => !r.roles.some(x => x.key === key))
        .map(value => ({ value, label: t.invalid + ' · ' + value }))]),
      checks(t.stages, d.stages, [...r.stages.map(x => ({ value: x.nodeId, label: x.nodeId })),
        ...d.stages.filter(node => !r.stages.some(x => x.nodeId === node)).map(value => ({ value, label: t.invalid + ' · ' + value }))]),
      base && [h('h4', t.beforeUpgrade), usage(base), ...differences(base.draft, next)],
      !valid && h('small', t.invalidSkill),
      button(t.createVersion, () => create({ ...next, version: next.version.trim() }), true, !valid),
    ]
  }
  function review(s: Skill) {
    const d = s.draft, previous = skills.find(x => x.skillVersionId === d.previousVersionId)
    const common = { skillVersionId: s.skillVersionId, reason: reason.value.trim() }
    const pending = s.review === 'pending', approved = s.review === 'approved'
    return [
      h('h3', summary(s)), usage(s),
      facts((Object.keys(labels) as (keyof Draft)[]).filter(k => k !== 'instructions').map(k =>
        [labels[k], k === 'source' ? scopes[d.source] : Array.isArray(d[k]) ? list(d[k]) : d[k] ?? t.none])),
      h('pre', d.instructions), h('h4', t.previewFile), markdown(d.instructions),
      d.previousVersionId && [h('h4', t.diff), previous ? differences(previous.draft, d) : t.noPrevious],
      button(t.editVersion, () => edit(s)),
      (pending || approved) && field(t.skillReason, reason.value, v => { reason.value = v }),
      pending && [
        field(t.evidenceId, evidence.value, v => { evidence.value = v }),
        ...(['approve_skill', 'reject_skill'] as const).map(action =>
          button(action === 'approve_skill' ? t.approveSkill : t.rejectSkill,
            () => preview({ action, ...common, reviewEvidenceId: evidence.value.trim() }),
            false, !evidenceId.test(evidence.value.trim()) || !common.reason)),
      ],
      approved && !s.enabled && !!s.reviewEvidenceId && button(t.enableSkill,
        () => preview({ action: 'enable_skill', ...common }), false, !common.reason),
      approved && button(t.revokeSkill, () => preview({ action: 'revoke_skill', ...common }), false, !common.reason),
    ]
  }
  return () => {
    const s = selected.value
    if (draft.value || s) return [button(t.backSkills, back), ...(draft.value ? editor(draft.value, s) : review(s!))]
    return [button(t.addSkill, () => edit()), ...skills.map(item => h('div', { class: 'ds-group' }, [
      button(summary(item), () => { selected.value = item }),
      h('p', item.draft.purpose + ' · ' + list(item.draft.stages)), h('p', item.draft.instructions.slice(0, 160)),
      h('small', t.compatible + ' · ' + list(item.compatibleInstanceIds)),
    ]))]
  }
}
