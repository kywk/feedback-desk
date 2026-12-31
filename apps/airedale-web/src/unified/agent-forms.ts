import { policyError, policyFields } from './run-policy.ts'
import { h, reactive, ref } from 'vue'
import type { Schema } from './api.ts'
import { button, field, time } from './controls.ts'
import { facts } from './layout.ts'
import { binding, checks, choice, eligibility, entries, instanceName, list, nodeKey, numberField, picker, reviews,
  roleOptions, scopes, validNumber, values, type Preview, type Resources, type Skill, type Stage } from './agent-data.ts'

const modes = { manual: '人工指定', push: '主動派工', pull: '自主認領', hybrid: '混合' }
const levels = { L0: 'L0 僅執行自身工作', L1: 'L1 提案待核准', L2: 'L2 依規則委派', L3: 'L3 動態調整相依' }
const strategies = { default: '延續性、優先序、負載', priority: '優先序', load: '負載', capability: '能力', cost: '成本', continuity: '延續性' }
const states = { online: '在線', offline: '離線', unknown: '連線不明', revoked: '已撤銷' }
export const sync = { never: '尚未同步', syncing: '同步中', ready: '已同步', stale: '已過期', failed: '同步失敗', timeout: '同步逾時' }
const copy = <T>(v: T): T => JSON.parse(JSON.stringify(v))

export function useStage(r: Resources, initial: string, skills: Skill[], preview: Preview) {
  const stage = ref<Stage>()
  const approved = r.definitions.filter(d => d.approval === 'approved')
  const active = skills.filter(s => s.review === 'approved' && s.enabled)
  function open(node: string) {
    const found = r.stages.find(s => s.nodeId === node)
    stage.value = found && copy(found)
  }
  open(initial)
  function render() {
    const s = stage.value
    if (!s) return h('p', '目前草稿沒有這個 AI 階段，請回工作流程確認。')
    const missing = s.skillVersionIds.filter(k => !active.some(a => a.skillVersionId === k))
    const removed = s.roles.filter(key => !r.roles.some(role => role.key === key))
    const invalid = !!policyError(s.runPolicy) || !s.roles.length || !!removed.length || !!missing.length ||
      (!!s.definitionId && !approved.some(d => d.definitionId === s.definitionId)) ||
      !validNumber(s.timeoutSeconds, 1) || !validNumber(s.maxRetries) || !validNumber(s.maxDepth)
    return h('div', { class: 'stack' }, [
      h('h3', '階段配置 · ' + s.nodeId),
      h('p', '只更新流程草稿，保留人工替代與例外節點。套用後須重新驗證並發布。'),
      checks('必要角色', s.roles, [...roleOptions(r), ...removed.map(value => ({ value, label: '失效 · ' + value }))]),
      checks('必要技能版本', s.skillVersionIds, [
        ...active.map(a => ({ value: a.skillVersionId, label: a.draft.name + ' · ' + a.draft.version + ' · ' + a.skillVersionId })),
        ...missing.map(value => ({ value, label: '無法使用 · ' + value })),
      ]),
      picker('指定代理', s.definitionId ?? '', [{ value: '', label: '依角色配對' },
        ...approved.map(d => ({ value: d.definitionId, label: d.name + ' · ' + d.definitionId }))],
      v => { if (v) s.definitionId = v; else delete s.definitionId }),
      choice('派工模式', s.mode, modes, v => { s.mode = v }),
      h('label', { class: 'row' }, [h('input', { type: 'checkbox', checked: s.autoReassign,
        onChange: () => { s.autoReassign = !s.autoReassign } }), '允許自動轉派至合格備援']),
      numberField('逾時秒數', s.timeoutSeconds, v => { s.timeoutSeconds = v }, 1),
      numberField('重試上限', s.maxRetries, v => { s.maxRetries = v }),
      choice('拆分權限', s.delegation, levels, v => { s.delegation = v; if (v === 'L0') s.maxDepth = 0 }),
      s.delegation !== 'L0' && numberField('最大拆分深度', s.maxDepth, v => { s.maxDepth = v }),
      policyFields(s, r.policy, true),
      invalid && h('p', '請確認已選有效角色、代理與技能版本，並檢查數值。'),
      button('預覽階段變更', () => preview({ action: 'bind_stage', stage: copy(s), draftRevision: r.draftRevision }), true, invalid),
    ])
  }
  return { open, render }
}

export function usePolicy(r: Resources, preview: Preview) {
  const { organizationConcurrency, organizationCostMicros, ...initial } = r.policy
  const p = reactive(copy(initial))
  const fields = { workspaceConcurrency: '工作區並行上限', workspaceTokens: '工作區 Token 上限',
    workspaceCostMicros: '工作區費用上限（微單位）', itemSeconds: '單卡累計秒數', itemCostMicros: '單卡費用上限（微單位）' }
  const keys = Object.keys(fields) as (keyof typeof fields)[]
  const min = (k: string) => k === 'workspaceConcurrency' || k === 'itemSeconds' ? 1 : 0
  return () => [
    facts([['組織並行上限', organizationConcurrency], ['組織費用上限（微單位）', organizationCostMicros]]),
    choice('排序策略', p.strategy, strategies, v => { p.strategy = v }),
    ...keys.map(k => numberField(fields[k], p[k], v => { p[k] = v }, min(k))),
    policyFields(p, p),
    button('預覽政策變更', () => preview({ action: 'set_policy', policy: copy(p) }), true, !!policyError(p.runPolicy) || keys.some(k => !validNumber(p[k], min(k)))),
  ]
}

export function useRegistration(r: Resources, preview: Preview) {
  const name = ref(''), roles = ref<string[]>([]), catalog = ref('')
  return () => [
    h('p', '僅可登記本人代理。工作區核准後，仍受本人與工作區的共同權限限制。'),
    field('個人代理名稱', name.value, v => { name.value = v }),
    checks('申請角色', roles.value, roleOptions(r)),
    connection(r, catalog.value, v => { catalog.value = v }),
    button('預覽個人登記', () => preview({ action: 'register_personal', name: name.value.trim(),
      roles: [...roles.value], key: r.catalogs[Number(catalog.value)].key }), true,
    !name.value.trim() || !roles.value.length || !catalog.value),
  ]
}
function connection(r: Resources, value: string, set: (v: string) => void) {
  return picker('連線與綁定版本', value, [{ value: '', label: '選擇已授權連線' },
    ...r.catalogs.map((c, i) => ({ value: String(i), label: [c.adapter.channel, binding(c.key), sync[c.state]].join(' · ') }))], set)
}
export function useDefinitions(r: Resources, preview: Preview) {
  const role = reactive({ key: '', name: '', tools: '', capabilities: '' })
  const editing = ref('')
  const reason = ref(''), catalog = ref(''), capacity = ref(1), priority = ref(0)
  const definition = ref('')
  return () => {
    const d = r.definitions.find(x => x.definitionId === definition.value)
    const reasonText = reason.value.trim()
    return [
      h('h3', '工作區角色'),
      picker('編輯角色', editing.value, [{ value: '', label: '新增角色' }, ...roleOptions(r)], key => {
        editing.value = key
        const item = r.roles.find(x => x.key === key)
        Object.assign(role, { key, name: item?.name ?? '', tools: item?.tools.join(', ') ?? '', capabilities: item?.capabilities.join(', ') ?? '' })
      }),
      editing.value ? h('p', '角色代號 · ' + editing.value) : field('角色代號', role.key, v => { role.key = v }),
      !editing.value && r.roles.some(x => x.key === role.key) && h('p', '代號已存在，請從編輯角色選擇。'),
      field('角色名稱', role.name, v => { role.name = v }),
      entries('必要能力', role.capabilities, v => { role.capabilities = v }), entries('必要工具', role.tools, v => { role.tools = v }),
      button('預覽角色變更', () => preview({ action: 'save_role', role: { key: role.key, name: role.name.trim(),
        tools: values(role.tools), capabilities: values(role.capabilities) } }), false,
      !nodeKey.test(role.key) || !role.name.trim() || !editing.value && r.roles.some(x => x.key === role.key)),
      h('h3', '代理定義與工作區核准'),
      picker('代理定義', definition.value, [{ value: '', label: '選擇代理' }, ...r.definitions.map(x => ({
        value: x.definitionId, label: [x.name, scopes[x.scope], reviews[x.approval], x.definitionId].join(' · '),
      }))], v => { definition.value = v; reason.value = catalog.value = ''; capacity.value = 1; priority.value = 0 }),
      d && facts([['角色', list(d.roles)], ['歸屬', d.ownerId ?? scopes[d.scope]]]),
      d && (d.approval === 'pending' || d.approval === 'approved') && [
        field('審核或撤銷理由', reason.value, v => { reason.value = v }),
        ...(['approve_agent', 'reject_agent', 'revoke_agent'] as const).map((action, i) =>
          (i === 2) === (d.approval === 'approved') && button(['預覽核准代理', '預覽拒絕代理', '預覽撤銷代理'][i],
            () => preview({ action, definitionId: d.definitionId, reason: reasonText }), false, !reasonText)),
      ],
      d && d.scope !== 'personal' && d.approval === 'approved' && [
        connection(r, catalog.value, v => { catalog.value = v }),
        numberField('實例容量', capacity.value, v => { capacity.value = v }, 1),
        numberField('優先序', priority.value, v => { priority.value = v }),
        button('預覽代理綁定', () => preview({ action: 'bind_agent', definitionId: d.definitionId,
          key: r.catalogs[Number(catalog.value)].key, capacity: capacity.value, priority: priority.value }), false,
        !catalog.value || !validNumber(capacity.value, 1) || !validNumber(priority.value)),
      ],
    ]
  }
}

export function useDirectory(r: Resources, trial?: (input: Schema['BindingTrial']) => void) {
  const current = ref(r.instances[0]?.instanceId), sample = ref<Schema['BindingTrial']['sampleId']>('synthetic_basic')
  return (nodeId: string, reset: () => void) => {
    const i = r.instances.find(x => x.instanceId === current.value)
    const d = r.definitions.find(x => x.definitionId === i?.definitionId)
    const c = r.catalogs.find(x => i && binding(x.key) === binding(i.key))
    const result = (id: string) => eligibility(r.eligibility.find(e => e.nodeId === nodeId && e.instanceId === id))
    if (!i) return h('p', { class: 'ds-empty' }, '目前沒有可見實例。')
    return h('div', { class: 'agent-directory' }, [
      h('div', { class: 'stack' }, r.instances.map(x => h('button', { type: 'button', 'aria-pressed': i === x,
        onClick: () => { current.value = x.instanceId; reset() } },
      [instanceName(r, x.instanceId), h('small', states[x.status] + ' · ' + result(x.instanceId))]))),
      h('div', { class: 'stack' }, [
        h('h3', d?.name ?? i.instanceId),
        facts([['角色', list(d?.roles ?? [])], ['歸屬', d ? scopes[d.scope] + ' ' + (d.ownerId ?? '') : '未知'],
          ['連線', states[i.status]], ['派工資格', result(i.instanceId)], ['已預留／容量', i.reserved + ' / ' + i.capacity],
          ['優先序', i.priority], ['能力', list(i.capabilities)], ['工具', list(i.tools)], ['已安裝版本', list(i.installedSkillVersionIds)],
          ['綁定', binding(i.key)], ['通道', c && c.adapter.channel + ' · ' + c.adapter.handshake],
          ['同步狀態', c ? sync[c.state] : '未知'], ['上次同步', c?.lastSuccessAt && time(c.lastSuccessAt)],
          ['有效至', c?.validUntil && time(c.validUntil)], ['轉接器能力', c && list([
            c.adapter.dynamicSkills && '動態技能', c.adapter.query && '查詢', c.adapter.cancel && '取消',
            c.adapter.subscribe && '訂閱', c.adapter.heartbeat && '心跳'].filter((v): v is string => !!v))]]),
        trial && nodeId && [
          choice('試跑樣本', sample.value, { synthetic_basic: '基本樣本', synthetic_deep: '深層樣本' }, v => { sample.value = v; reset() }),
          button('合成試跑', () => trial({ synthetic: true, sampleId: sample.value, nodeId, instanceId: i.instanceId })),
        ],
      ]),
    ])
  }
}
