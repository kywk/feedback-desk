import { h, ref, shallowRef } from 'vue'
import { AccessError, type Schema } from '../api.ts'
import type { Registry } from '../agent-api.ts'
import { form, select, submissionKey, useTask, value } from '../forms.ts'
import { field, group, number, type Editor } from './fields.ts'
import { change, confirmation, definitionName, details, jobs, type Grant, type Phase, type API, type Target } from './Choices.ts'
import { Rules } from './Rules.ts'

const types = {
  llm: ['代管模型', 'managed', 'responses'], chat: ['代管模型（對話）', 'managed', 'chat_completions'],
  corgi: ['Corgi', 'corgi', 'a2a_1.0'], a2a: ['外部助手', 'external', 'a2a_1.0'],
  mcp: ['MCP 領件', 'external', 'mcp'], bridge: ['Bridge 領件', 'external', 'bridge'],
} as const
const syncState = { never: '尚未同步', syncing: '同步中', ready: '同步完成', stale: '目錄過期', failed: '同步失敗' }
const bindingState = { pending: '等待綁定', active: '已啟用', disabled: '已停用', reconciling: '等待核對' }

export function useAgentRegistry(ctx: Editor, task: ReturnType<typeof useTask>, denied: (status: number) => void,
  reload: () => Promise<Registry>, pair: (f: FormData) => Promise<void>, revoke: (i: Registry['instances'][number]) => void) {
  const { api, editor, button } = ctx
  const { busy, run, message, active } = task
  const confirm = confirmation()
  const service = shallowRef<Awaited<ReturnType<API['service']>>>()
  const targets = shallowRef<Target[]>([])
  const phase = ref<Phase | ''>('')
  const grantId = ref('')
  const alias = ref('')
  const definition = ref('')
  const sample = ref<Schema['AgentTrial']['sampleId']>('synthetic_basic')
  const trialTask = ref('')
  const history = shallowRef<Schema['AgentEvent'][]>([])
  let trialKey = submissionKey()
  let key = submissionKey()
  function reset() {
    service.value = undefined
    targets.value = []
    alias.value = definition.value = ''
    sample.value = 'synthetic_basic'
  }
  function clear() {
    reset()
    grantId.value = phase.value = trialTask.value = ''
    history.value = []
  }
  async function load(id: string, grant: Grant) {
    reset()
    const current = await api.service(id)
    if (current.item.registration.grantId !== grant.grantId) throw new AccessError(403)
    service.value = current
    if (current.item.binding.state === 'active' && current.item.registration.protocol === 'a2a_1.0' &&
        grant.actions.includes('discover')) targets.value = await api.catalog(id)
  }
  function register(grant: Grant) {
    return form(busy.value, f => run(async () => {
      const [,kind,protocol] = types[value(f, 'type') as keyof typeof types]
      const input = { grantId: grant.grantId, kind, protocol }
      message.value = '新增服務未完成，請向組織管理員確認服務類型及授權。'
      const { resourceId } = await (await api.provider(input, key(input))).json()
      key = submissionKey()
      message.value = '已新增服務，請重新整理。'
      await reload()
      if (active()) await load(resourceId, grant)
      message.value = '已新增服務。'
    }), [
      select('授權的服務類型', 'type', [['', '請選擇'], ...Object.entries(types).filter(([k]) => !grant.kind || k === grant.kind || (grant.kind === 'llm' && k === 'chat')).map(([k,v]) => [k,v[0]])], { required: true }),
      h('button', '新增服務'),
    ])
  }
  function connection(grant: Grant, current: NonNullable<typeof service.value>) {
    const { item: p, tag } = current
    const corgi = p.registration.kind === 'corgi'
    const catalog = p.registration.protocol === 'a2a_1.0'
    const enabled = p.binding.state !== 'disabled'
    const id = p.providerId
    function update(action: 'enable' | 'disable' | 'sync') {
      run(async () => {
        message.value = '服務更新未確認，請重新整理並請管理員核對授權及在途任務。'
        const token = key(id, action, tag, grant.resourceRef)
        if (action === 'sync') await api.sync(id, p.version, tag, token)
        else await api.bind(id, { enabled: action === 'enable', ...(corgi && action === 'enable' &&
          { parentRef: grant.resourceRef, ...(p.binding.parentRef && p.binding.parentRef !== grant.resourceRef && { confirmParentChange: true as const }) }) }, tag, token)
        key = submissionKey()
        await reload()
        if (active()) await load(id, grant)
        message.value = '已重讀服務狀態。'
      })
    }
    return h('article', [
      h('strong', [grant.serviceName, grant.resourceRef].filter(Boolean).join(' · ') + ' · ' + bindingState[p.binding.state]),
      catalog && (!grant.actions.includes('read') || !grant.actions.includes('cancel')) &&
        h('p', '正式派工還需要讀取與取消權限，請聯絡組織管理員。'),
      h('p', grant.actions.includes('invoke') ? '已授予呼叫，遠端派工權限尚未驗證。' : '尚未授予呼叫，請組織管理員確認。'),
      catalog && h('p', syncState[p.sync.state] + ' · 最近成功 ' + (p.sync.lastSuccessAt ?? '尚無紀錄')),
      catalog && !grant.actions.includes('discover') && h('p', '請組織管理員授予探索助手權限。'),
      catalog && ['failed','stale','reconciling','pending'].some(s => s === p.sync.state || s === p.binding.state) &&
        h('p', '暫停使用舊目錄。請管理員確認連線、母案和部署設定，再同步。既有任務請另查歷程。'),
      details('連線細節', h('p', p.registration.protocol + ' · ' + id), corgi && h('p',
        '母案 ' + (p.binding.parentRef ?? grant.resourceRef) + ' · 子案 ' + (p.binding.subprojectRef ?? '尚未建立'))),
      h('div', { class: 'row' }, [
        button(enabled ? '停用綁定' : '啟用綁定', () => confirm.ask(enabled ? '停用綁定' : '啟用綁定',
          enabled ? '將停止新派工，在途工作可能中止。保留歷史、收據及遠端資料。' :
            corgi ? '將在母案「' + grant.resourceRef + '」建立或取回唯一子專案並同步助手。更換母案會使原設定失效。' :
              '將啟用 ' + grant.resourceRef + (catalog ? ' 並同步目錄。' : '。'),
          () => update(enabled ? 'disable' : 'enable'))),
        enabled && catalog && grant.actions.includes('discover') && button('同步助手', () =>
          corgi && !p.binding.subprojectRef ? confirm.ask('同步助手', '將在母案「' + grant.resourceRef + '」建立或取回子專案。', () => update('sync')) : update('sync')),
        button('重新整理服務', () => run(() => load(id, grant))),
      ]),
    ])
  }
  function assistants(data: Registry, grants: Grant[], grant: Grant, p: Schema['AgentProvider']) {
    const catalog = p.registration.protocol === 'a2a_1.0'
    const stage = phase.value
    const role = stage && jobs[stage][0]
    const target = targets.value.find(t => t.alias === alias.value)
    const required = role === 'pm' ? ['text'] : ['text','read']
    const usable = grant.actions.includes('invoke') && (!catalog || (target && p.sync.state === 'ready' &&
      target.state === 'available' && target.mode !== 'disabled' && role && target.roles.includes(role) &&
      required.every(a => target.capabilities.includes(a))))
    const defs = data.definitions.filter(d => usable && d.providerId === p.providerId && d.role === role &&
      (!catalog || target?.definitions.some(x => x.role === role && x.definitionId === d.id)))
    const chosen = defs.find(d => d.id === definition.value)
    const label = (id: string) => {
      const d = data.definitions.find(d => d.id === id)
      return d ? definitionName(d, data, grants, targets.value) : '助手不可用'
    }
    const pull = ['mcp','bridge'].includes(p.registration.protocol)
    const ready = !pull || data.instances.some(i => i.definitionId === chosen?.id && i.state === 'paired')
    function define(f: FormData) {
      run(async () => {
        const input = { role, providerId: p.providerId, instructionRevision: Number(f.get('revision')),
          capabilities: [...required, ...f.getAll('ability').map(String)], ...(target && { targetAlias: target.alias }) }
        message.value = '建立角色未完成，請工作區管理員確認角色指引、能力與呼叫授權。'
        const result = await (await api.define(input, key(input))).json()
        key = submissionKey()
        await reload()
        if (!active()) return
        if (catalog) targets.value = await api.catalog(p.providerId)
        definition.value = result.resourceId
        message.value = '已建立角色，尚未變更派工規則。'
      })
    }
    function trial() {
      if (!chosen) return
      const input = { definitionId: chosen.id, sampleId: sample.value, confirmed: true as const }
      confirm.ask('試跑', '目的地 ' + label(chosen.id) + '。只傳送' +
        (sample.value === 'synthetic_basic' ? '基本' : '深入') + '合成範例，不使用正式工單、不建立合併請求。可能計費，金額未知。', () => run(async () => {
        message.value = '試跑結果待核對。請管理員檢查配對、政策及用量，勿重複送件。'
        const result = await api.trial(input, trialKey(input))
        trialTask.value = result.taskId ?? ''
        history.value = []
        trialKey = submissionKey()
        message.value = '已受理試跑。' + (result.mode === 'consultation' ? '諮詢草稿待人工確認。' : '') + '請至用量查看試跑紀錄。'
      }))
    }
    return [
      select('工作內容', 'phase', [['','請選擇'], ...Object.entries(jobs).map(([k,v]) => [k,v[1]])],
        { value: stage, disabled: busy.value, onChange: change(v => { phase.value = v as Phase; alias.value = definition.value = '' }) }),
      stage && catalog && (targets.value.length ? select('選擇 AI 助手', 'target', [['','請選擇'],
        ...targets.value.map(t => [t.alias, t.name + ' · ' + ({ available:'可用', unavailable:'不可用', stale:'已過期', denied:'遭拒' })[t.state]])],
        { value: alias.value, disabled: busy.value, onChange: change(v => { alias.value = v; definition.value = ''; sample.value = 'synthetic_basic' }) }) :
        h('p', '沒有可用助手。請同步目錄，或略過並使用人工處理。')),
      target && h('article', [h('strong', target.name), h('p', target.description),
        h('p', target.mode === 'consultation' ? '僅限諮詢草稿，待人工確認。' : target.mode === 'execution' ? '正式執行需讀取及取消授權。' : '停用'),
        details('能力明細', h('p', target.capabilities.join('、'))),
        !usable && h('p', '無法用於這項工作，請確認角色、同步狀態與能力。需要 ' + required.join('、'))]),
      stage && usable && h('div', { key: 'assistant:' + stage + ':' + alias.value }, [
        !!defs.length && select('選用角色助手', 'definitionId', [['','請選擇'], ...defs.map(d => [d.id, label(d.id)])],
          { disabled: busy.value, value: definition.value, onChange: change(v => { definition.value = v }) }),
        h('details', { open: !defs.length }, [h('summary', '建立角色助手'), form(busy.value, define, [
          h('p', '必要能力 · ' + required.join('、')),
          details('更多能力與指引', number('指引版本', 'revision', 1, 1, 2147483647),
            h('div', { class: 'row' }, ['image','structured','search','command','test', ...(role === 'pm' ? ['read'] : role === 'rd' ? ['modify','commit','mr'] : [])]
              .filter(a => !target || target.capabilities.includes(a)).map(a => h('label', { class: 'check' },
                [h('input', { type: 'checkbox', name: 'ability', value: a }), a])))),
          h('button', '建立角色定義'),
        ])]),
      ]),
      chosen && pull && editor('建立實例並發碼', pair, [
        h('input', { type: 'hidden', name: 'definition', value: chosen.id }),
        group(field('實例名稱','instanceName',{ pattern: '[a-zA-Z0-9][a-zA-Z0-9._\\-]{0,62}' }), number('並行數','concurrency',1,1,2147483647)),
        !ready && h('p', '請完成配對並重新整理後試跑。'),
      ]),
      chosen && ready && h('article', [
        h('h3', '範例試跑（選用）'), h('p', '目的地 ' + label(chosen.id) + ' · 僅合成資料 · 可能計費，金額未知'),
        select('資料範圍','sample', [['synthetic_basic','基本範例'], ...(target?.mode === 'consultation' ? [] : [['synthetic_deep','深入範例']])],
          { disabled: busy.value, value: sample.value, onChange: change(v => { sample.value = v as typeof sample.value }) }),
        button('試跑範例', trial),
      ]),
      stage && h(Rules, { key: stage, api, phase: stage, chosen, label, denied }),
    ]
  }
  function render(data: Registry, grants: Grant[]) {
    const available = grants.filter(g => g.actions.includes('invoke') || g.actions.includes('discover'))
    const grant = available.find(g => g.grantId === grantId.value)
    const providers = data.providers.filter(p => p.grantId === grantId.value)
    const current = service.value
    return [
      !available.length ? h('p', '沒有可用服務。請組織管理員先連接並授權，或略過使用人工處理。') :
        select('已授權服務', 'grantId', [['','請選擇資源'], ...available.map((g,i) => [g.grantId, (g.serviceName ?? '資源 ' + (i+1)) + ' · ' + g.resourceRef + ' · ' +
          (g.actions.includes('invoke') ? '可呼叫' : '僅探索')])], { disabled: busy.value, value: grantId.value,
          onChange: change(v => {
            reset()
            grantId.value = v
            const list = data.providers.filter(p => p.grantId === v)
            const g = available.find(g => g.grantId === v)
            if (g && list.length === 1) run(() => load(list[0].id, g))
          }) }),
      grant && providers.length > 0 && !current && providers.map((p,i) => button('開啟 ' + p.protocol + ' · ' + (i+1), () => run(() => load(p.id, grant)))),
      grant && !providers.length && register(grant),
      grant && current && connection(grant, current),
      grant && current?.item.binding.state === 'active' && assistants(data, grants, grant, current.item),
      trialTask.value && h('article', [
        h('h3', '最近一次試跑'),
        button('查詢試跑進度', () => run(async () => {
          history.value = await api.events(trialTask.value)
          if (!history.value.length) message.value = '尚無事件，請稍後查詢。'
        })),
        ...history.value.map(e => h('p', [e.occurredAt, e.summary, e.waitReason, e.nextAction].filter(Boolean).join(' · '))),
      ]),
      !!data.instances.length && details('配對實例', ...data.instances.map(i => h('article', { key: i.id }, [
        h('strong', i.instanceName + ' · ' + i.state), h('p', '並行 ' + i.concurrency + ' · 最近連線 ' + (i.lastSeenAt || '無')),
        i.state !== 'revoked' && button('撤銷實例', () => confirm.ask('撤銷實例', i.instanceName + ' 的憑證將失效，並要求取消未完成任務。', () => revoke(i))),
      ]))),
      confirm.render(),
    ]
  }
  return { clear, render }
}
