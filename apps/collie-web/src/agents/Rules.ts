import { defineComponent, h, onMounted, ref, shallowRef } from 'vue'
import { AccessError, type Schema } from '../api.ts'
import type { Repository } from '../agent-api.ts'
import { form, select, submissionKey, useTask } from '../forms.ts'
import { change, confirmation, details, jobs, type API, type Phase, type Definition } from './Choices.ts'

type Candidate = Schema['AgentCandidate']
type Props = {
  api: API, phase: Phase, chosen?: Definition, label: (id: string) => string,
  denied: (status: number) => void
}

export const Rules = defineComponent((props: Props) => {
  const { api, phase, denied } = props
  const [role, title] = jobs[phase]
  const { run, busy, notice, message, active } = useTask(denied)
  const confirm = confirmation()
  const rows = ref<Candidate[]>([])
  const repos = shallowRef<Repository[]>([])
  const current = shallowRef<Schema['AgentRuleView']>()
  const draft = shallowRef<Awaited<ReturnType<API['rules']>>>()
  let key = submissionKey()
  async function load() {
    const [next, live] = await Promise.all([api.rules(role, phase, 'draft'), api.rules(role, phase, 'active')])
    if (next.tag !== live.tag) throw new AccessError(412)
    if (!active()) return
    current.value = live.item
    draft.value = next
    rows.value = structuredClone(next.item.candidates)
  }
  onMounted(() => run(load))
  function add(d: Definition) {
    rows.value.push({
      definitionId: d.id, priority: 1 + Math.max(0, ...rows.value.map(r => r.priority)),
      capabilities: [...d.capabilities], tools: [], fallback: false, dataLevel: 'basic',
      tokenLimit: 0, costLimit: 0, currency: 'USD', ticketTypes: [], repositoryIds: [],
    })
  }
  function save() {
    run(async () => {
      const match = draft.value!.tag
      if (new Set(rows.value.map(c => c.priority)).size !== rows.value.length) {
        message.value = '順位不可重複，請調整後再儲存。'
        return
      }
      const input = { role, phase, candidates: rows.value }
      message.value = '儲存草稿未完成，生效規則不變。'
      await api.save(input, match, key('save', input, match))
      key = submissionKey()
      message.value = '草稿已儲存，請重讀規則。'
      await load()
      message.value = '草稿已儲存，尚未啟用。'
    })
  }
  function activate() {
    const { item, tag } = draft.value!
    const input = { role, phase, version: item.version }
    confirm.ask('啟用規則', title + ' 將改用 ' + item.candidates.map(c => props.label(c.definitionId)).join('、') +
      '。在途任務可能因版本變更中止，請先查核工作區任務。', () => run(async () => {
      message.value = '啟用未確認，請工作區管理員核對權限、能力與工具，重讀生效規則。'
      await api.activate(input, tag, key('activate', input, tag))
      key = submissionKey()
      message.value = '已啟用，請重讀規則。'
      await load()
      message.value = '已啟用。'
    }))
  }
  function row(c: Candidate, index: number) {
    function numeric(label: string, name: 'priority' | 'tokenLimit' | 'costLimit') {
      return h('label', [label, h('input', { type: 'number', min: 0, max: name === 'priority' ? 2147483647 : Number.MAX_SAFE_INTEGER,
        required: true, value: c[name], onInput: change(v => { c[name] = v === '' ? NaN : Number(v) }) })])
    }
    function list(label: string, name: 'ticketTypes' | 'tools' | 'capabilities') {
      return h('label', [label, h('input', { placeholder: '多項用逗號分隔', value: c[name].join(', '),
        onChange: change(v => { c[name] = v.split(/[,，]/).map(v => v.trim()).filter(Boolean) }) })])
    }
    return h('article', { key: c.definitionId }, [
      h('div', { class: 'row' }, [h('strong', props.label(c.definitionId)),
        h('button', { type: 'button', onClick: () => rows.value.splice(index, 1) }, '移除候選')]),
      h('p', '順位 ' + c.priority + ' · 工具 ' + (c.tools.join('、') || '無') + ' · ' + (c.fallback ? '允許備援' : '備援關閉')),
      (!c.tokenLimit || !c.costLimit) && h('p', '預算為零時，只能執行不超過上限的工作。請依服務額度設定預算。'),
      phase === 'repair' && c.dataLevel !== 'development' && h('p', '修復工作需要開發層級，請確認外送授權後再調整。'),
      select('可讀資料', 'level', [['basic','基本'],['deep','深入'],['development','開發']],
        { value: c.dataLevel, onChange: change(v => { c.dataLevel = v as Candidate['dataLevel'] }) }),
      details('順位、條件與預算', h('div', { class: 'agent-grid' }, [
        numeric('順位（小者優先）', 'priority'), list('工單類型', 'ticketTypes'), list('必要能力', 'capabilities'),
        list('授權工具', 'tools'), numeric('Token 上限', 'tokenLimit'), numeric('費用上限（億分之一幣別單位）', 'costLimit'),
        h('label', ['幣別', h('input', { required: true, pattern: '[A-Z]{3}', value: c.currency, onInput: change(v => { c.currency = v }) })]),
        h('label', { class: 'check' }, [h('input', { type: 'checkbox', checked: c.fallback, onChange: () => { c.fallback = !c.fallback } }), '允許備援']),
      ]), h('p', '程式庫條件 ' + (c.repositoryIds.length ? '已限 ' + c.repositoryIds.length + ' 個' : '不限')),
      h('button', { type: 'button', onClick: () => run(async () => { repos.value = await api.repositories()
        if (!repos.value.length) message.value = '尚無程式庫。' }) }, '選擇程式庫'),
      ...repos.value.map(r => h('label', { class: 'check' }, [h('input', { type: 'checkbox', checked: c.repositoryIds.includes(r.repositoryId),
        onChange: () => { c.repositoryIds = c.repositoryIds.includes(r.repositoryId)
          ? c.repositoryIds.filter(id => id !== r.repositoryId) : [...c.repositoryIds, r.repositoryId] } }), r.config.name]))),
    ])
  }
  return () => {
    const chosen = props.chosen
    const dirty = JSON.stringify(rows.value) !== JSON.stringify(draft.value?.item.candidates)
    return h('section', [
      h('h3', title + ' · 派工規則'),
      notice(),
      h('button', { disabled: busy.value, onClick: () => draft.value && dirty
        ? confirm.ask('重讀規則', '將捨棄尚未儲存的修改。', () => run(load)) : run(load) }, '重讀規則'),
      current.value && details('目前生效 · ' + current.value.candidates.length + ' 位助手',
        ...current.value.candidates.map(c => h('p', c.priority + ' · ' + props.label(c.definitionId) + ' · ' + c.dataLevel))),
      draft.value && form(busy.value, save, [
        h('p', '草稿不影響派工。請確認預算、資料層級及工具後再啟用。'),
        ...rows.value.map(row),
        chosen && h('button', { type: 'button', disabled: rows.value.some(r => r.definitionId === chosen.id),
          onClick: () => add(chosen) }, '加入所選助手'),
        h('div', { class: 'row' }, [h('button', { disabled: !dirty }, '儲存草稿'),
          h('button', { class: 'primary', type: 'button', disabled: dirty || !rows.value.length ||
            draft.value.item.version === current.value?.version, onClick: activate }, '啟用規則')]),
      ]),
      confirm.render(),
    ])
  }
}, { props: ['api','phase','chosen','label','denied'] })
