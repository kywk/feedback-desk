import { defineComponent, h, onBeforeUnmount, ref, shallowRef, type VNode, type VNodeChild } from 'vue'
import { AccessError, type Client } from './api.ts'
import { field as renderField, form, select as renderSelect, submissionKey, useTask, value } from './forms.ts'
import type { Policy, Registry, Repository } from './agent-api.ts'
import { uuid as reference } from './control.ts'
import { modes } from './analysis.ts'

type Props = { client: Client, id: string, denied: (status: number) => void }
// Initialize once so adding or removing rows preserves unsaved native form values.
function initial(attrs: Record<string, unknown>) {
  const { value, ...rest } = attrs
  if (value === undefined) return rest
  return { ...rest, onVnodeMounted(node: VNode) { (node.el as HTMLInputElement).value = String(value) } }
}
const field = (label: string, name: string, attrs = {}, multiline = false) =>
  renderField(label, name, initial(attrs), multiline)
const select = (label: string, name: string, choices: string[][], attrs = {}) =>
  renderSelect(label, name, choices, initial(attrs))

const options = (...names: string[]) => names.map(n => [n, n])
const enabled = (name: string, initial = false) => select('狀態', name, [['0', '停用'], ['1', '啟用']], { value: initial ? '1' : '0' })
const number = (label: string, name: string, initial: number, min = 1, max = Number.MAX_SAFE_INTEGER) =>
  field(label, name, { type: 'number', value: initial, min, max })
const group = (...items: VNodeChild[]) => h('div', { class: 'agent-grid' }, items)
const uuid = { pattern: '[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}', placeholder: 'UUIDv7' }
const list = (label: string, name: string, values: string[]) =>
  field(label, name, { required: false, value: values.join('\n'), rows: 2, placeholder: '每行一項' }, true)
const lines = (data: FormData, name: string) => value(data, name).split('\n').map(s => s.trim()).filter(Boolean)
const blank = (): Repository['config'] => ({
  name: '', mode: 'remote', locator: '', baseBranch: 'main', purpose: '', stack: [], dependencies: [], rules: [],
})

export const AgentSettings = defineComponent(({ client, id, denied }: Props) => {
  const api = client.agents(id)
  const { busy, run, message, notice, active } = useTask(denied)
  const registry = shallowRef<Registry>()
  const policy = shallowRef<Awaited<ReturnType<typeof api.policy>>>()
  const repos = shallowRef<Repository[]>()
  const editing = shallowRef<Awaited<ReturnType<typeof api.repository>>>()
  const mode = ref('remote')
  const role = ref('pm')
  const routes = ref<Policy['routes']>([])
  const rules = ref<Repository['config']['rules']>([])
  const tab = ref('')
  const issued = ref('')
  let code = ''
  let expiry: ReturnType<typeof setTimeout>
  let key = submissionKey()
  function forget() {
    clearTimeout(expiry)
    code = ''
    issued.value = ''
  }
  onBeforeUnmount(forget)

  function button(label: string, onClick: () => void) {
    return h('button', { type: 'button', disabled: busy.value, onClick }, label)
  }
  function editor(label: string, submit: (data: FormData) => Promise<unknown>, children: VNodeChild[]) {
    return form(busy.value, data => run(async () => {
      forget()
      await submit(data)
      key = submissionKey()
      if (!active()) return
      message.value = '已儲存，正在更新清單。'
      await load(tab.value)
      message.value = '已儲存。'
    }), [...children, h('div', [h('button', { class: 'primary' }, label)])])
  }
  function edit(current?: typeof editing.value) {
    editing.value = current
    mode.value = current?.item.config.mode ?? 'remote'
    rules.value = current?.item.config.rules ?? []
  }
  async function load(name: string) {
    tab.value = name
    registry.value = policy.value = repos.value = undefined
    edit()
    if (name === '程式庫') repos.value = await api.repositories()
    else if (name) {
      registry.value = await api.registry()
      if (name === '分析政策') {
        policy.value = await api.policy()
        routes.value = policy.value.item.policy.routes
      }
    }
  }
  function open(name: string) {
    forget()
    run(() => load(name))
  }

  function agents(data: Registry) {
    const external = data.definitions.filter(d => data.providers.some(p =>
      p.enabled && p.kind === 'external' && p.id === d.providerId))
    return [
      h('h3', '提供者'), h('p', '使用既有 invoke 授權，不輸入連線金鑰。'),
      editor('登記提供者', f => {
        const input = { grantId: value(f, 'grantId'), protocol: value(f, 'protocol') }
        return api.provider(input, key('provider', input))
      }, [group(field('授權 ID', 'grantId', uuid),
        select('協定', 'protocol', options('responses', 'chat_completions', 'mcp', 'bridge', 'a2a_1.0')))]),
      ...data.providers.map(p => h('small', [p.protocol, p.kind, p.enabled ? '啟用' : '停用', p.id, '授權 ' + p.grantId].join(' · '))),
      h('h3', '角色定義'),
      editor('建立角色定義', f => {
        const input = { role: role.value, providerId: value(f, 'providerId'), instructionRevision: Number(f.get('revision')),
          capabilities: ['text', ...(role.value === 'pm' ? [] : ['read']), ...f.getAll('ability').map(String)] }
        return api.define(input, key('define', input))
      }, [
        group(select('角色', 'role', options('pm', 'rd', 'reviewer', 'qa'), { value: role.value,
          onChange: (e: Event) => { role.value = (e.target as HTMLSelectElement).value } }),
        select('提供者', 'providerId', data.providers.filter(p => p.enabled).map(p => [p.id, p.protocol + ' · ' + p.id]), { required: true }),
        number('同角色指引版本', 'revision', 1, 1, 2147483647)),
        h('p', role.value === 'pm' ? '必要能力 · text' : '必要能力 · text、read'),
        h('div', { class: 'row' }, ['image', 'structured', 'search', 'command', 'test',
          ...(role.value === 'pm' ? ['read'] : role.value === 'rd' ? ['modify', 'commit', 'mr'] : [])]
          .map(a => h('label', { class: 'check', key: a }, [h('input', { type: 'checkbox', name: 'ability', value: a }), a]))),
      ]),
      ...data.definitions.map(d => h('small', [d.role, d.id, '提供者 ' + d.providerId, '指引 v' + d.instructionRevision, d.capabilities.join('、')].join(' · '))),
      h('h3', '外部實例'),
      external.length ? editor('建立實例並發碼', async f => {
        const definition = value(f, 'definition')
        const input = { instanceName: value(f, 'instanceName'), concurrency: Number(f.get('concurrency')) }
        const result = await api.pair(definition, input, key('pair', definition, input))
        if (!active()) return
        issued.value = result.resourceId
        code = result.code
        expiry = setTimeout(forget, 600000)
      }, [group(select('外部角色', 'definition', external.map(d => [d.id, d.role + ' · ' + d.id])),
        field('實例名稱', 'instanceName', { pattern: '[a-zA-Z0-9][a-zA-Z0-9._\\-]{0,62}' }),
        number('並行數', 'concurrency', 1, 1, 2147483647))]) : h('p', '先建立 MCP 或 Bridge 角色才能配對。'),
      ...data.instances.map(i => h('article', { key: i.id }, [
        h('strong', i.instanceName + ' · ' + i.state + ' · v' + i.version),
        h('p', i.id + ' · 並行 ' + i.concurrency + ' · 最近連線 ' + (i.lastSeenAt || '無')),
        h('small', '定義 ' + i.definitionId),
        i.state !== 'revoked' && button('撤銷實例', () => {
          if (confirm('撤銷 ' + i.instanceName + ' 的憑證並要求取消未完成任務？')) run(async () => {
            forget()
            await api.revoke(i)
            if (active()) await load(tab.value)
          })
        }),
      ])),
    ]
  }
  function policyForm(current: NonNullable<typeof policy.value>, data: Registry) {
    const p = current.item.policy
    const limits = [
      ['maxRounds', '追問輪數', 0], ['questionsPerRound', '每輪題數', 1], ['autoScore', '自主門檻', 8, 10],
      ['maxRisk', '風險上限', 0, 4], ['maxAttempts', '嘗試次數', 1], ['minutes', '分鐘', 1],
      ['maxParallel', '並行上限', 1], ['tokenBudget', 'Token 預算', 0],
    ] as const
    const definitions = data.definitions.filter(d => ['pm', 'rd'].includes(d.role))
    return editor('發布分析政策', async f => {
      const input: Policy = {
        enabled: f.get('enabled') === '1', mode: value(f, 'mode'), costLimit: value(f, 'costLimit'),
        maxRounds: Number(f.get('maxRounds')), questionsPerRound: Number(f.get('questionsPerRound')),
        autoScore: Number(f.get('autoScore')), maxRisk: Number(f.get('maxRisk')), minutes: Number(f.get('minutes')),
        maxParallel: Number(f.get('maxParallel')), tokenBudget: Number(f.get('tokenBudget')), maxAttempts: Number(f.get('maxAttempts')),
        routes: routes.value.map((_, i) => {
          const definitionId = value(f, 'definition' + i)
          const role = definitions.find(d => d.id === definitionId)?.role
          if (!role) throw new AccessError(422)
          return { definitionId, role, priority: Number(f.get('priority' + i)), enabled: f.get('enabled' + i) === '1' }
        }),
      }
      if (input.routes.some((r, i, all) => all.slice(0, i).some(x => x.role === r.role &&
        (x.priority === r.priority || x.definitionId === r.definitionId)))) throw new AccessError(422)
      await api.publish(input, current.tag)
    }, [
      h('h3', '分析政策 · v' + current.item.policyRevision),
      group(enabled('enabled', p.enabled), select('模式', 'mode', Object.entries(modes), { value: p.mode }),
        ...limits.map(([key, label, min, max]) => number(label, key, p[key], min, max)),
        field('費用上限', 'costLimit', { value: p.costLimit, pattern: '(0|[1-9][0-9]{0,11})(\\.[0-9]{1,8})?' })),
      h('h3', 'PM 與 RD 路由'), h('p', '同角色優先序不可重複，數字小者優先。發布會替換全部路由。'),
      ...routes.value.map((r, i) => h('article', { key: rowKey(r) }, [group(
        select('角色定義', 'definition' + i, [['', '請選擇'], ...definitions.map(d => [d.id, d.role + ' · ' + d.id])],
          { required: true, value: r.definitionId }),
        number('優先序', 'priority' + i, r.priority, 0), enabled('enabled' + i, r.enabled),
        button('移除路由', () => routes.value.splice(i, 1)))])),
      button('新增路由', () => routes.value.push({ role: '', definitionId: '', enabled: false, priority: routes.value.length })),
    ])
  }

  const keys = new WeakMap<object, string>()
  function rowKey(row: object) {
    if (!keys.has(row)) keys.set(row, crypto.randomUUID())
    return keys.get(row)
  }

  function repositoryForm(rows: Repository[]) {
    const current = editing.value
    const c = current?.item.config ?? blank()
    return [
      ...rows.map(r => h('div', { class: 'row' }, [h('strong', r.config.name + ' · v' + r.ruleVersion),
        h('small', r.repositoryId), button('編輯規則', () => run(async () => edit(await api.repository(r.repositoryId))))])),
      h('h3', current ? '編輯 ' + c.name + ' · v' + current.item.ruleVersion : '新增程式庫'),
      current && button('取消編輯', () => edit()),
      h('div', { key: current?.tag + ':' + current?.item.repositoryId }, [editor(current ? '發布新版規則' : '登記程式庫', f => {
        const config = {
          name: value(f, 'name'), mode: mode.value, locator: value(f, 'locator'), baseBranch: value(f, 'baseBranch'),
          purpose: value(f, 'purpose'), stack: lines(f, 'stack'), dependencies: lines(f, 'dependencies'),
          ...(mode.value === 'remote' && { grantId: value(f, 'grantId') }),
          ...(mode.value === 'external' && { instanceId: value(f, 'instanceId') }),
          rules: rules.value.map((_, i) => ({
            action: value(f, 'action' + i), effect: value(f, 'effect' + i), pathPattern: value(f, 'path' + i),
            riskFloor: Number(f.get('risk' + i)), sources: lines(f, 'sources' + i),
            modules: lines(f, 'modules' + i), keywords: lines(f, 'keywords' + i),
          })),
        }
        return current ? api.replace(current.item.repositoryId, config, current.tag) : api.create(config, key('repo', config))
      }, [
        group(field('名稱', 'name', { value: c.name }),
          select('管理方式', 'mode', [['remote', 'HTTPS／SSH'], ['local', '核准本機目錄'], ['external', '外部實例']],
            { value: mode.value, onChange: (e: Event) => { mode.value = (e.target as HTMLSelectElement).value } }),
          field('位置', 'locator', { value: c.locator, placeholder: '不得包含帳密或查詢參數' }),
          mode.value === 'remote' && field('授權 ID', 'grantId', { ...reference, value: c.grantId }),
          mode.value === 'external' && field('實例 ID', 'instanceId', { ...reference, value: c.instanceId }),
          field('基底分支', 'baseBranch', { value: c.baseBranch }), field('用途', 'purpose', { value: c.purpose })),
        group(list('技術', 'stack', c.stack), list('相依程式庫 ID', 'dependencies', c.dependencies)),
        h('p', '請至少新增一條規則，發布時全量替換。拒絕優先，未明確允許即拒絕。來源、模組、關鍵字留空表示不限。'),
        ...rules.value.map((r, i) => h('article', { key: rowKey(r) }, [
          group(select('動作', 'action' + i, options('read', 'search', 'modify', 'command', 'test', 'commit', 'mr'), { value: r.action }),
            select('效果', 'effect' + i, [['deny', '拒絕'], ['allow', '允許']], { value: r.effect }),
            field('相對路徑', 'path' + i, { value: r.pathPattern, placeholder: 'src/**' }), number('風險下限', 'risk' + i, r.riskFloor, 0, 4)),
          group(list('來源 ID', 'sources' + i, r.sources), list('模組', 'modules' + i, r.modules), list('關鍵字', 'keywords' + i, r.keywords)),
          button('移除規則', () => rules.value.splice(i, 1)),
        ])),
        button('新增規則', () => rules.value.push({ action: 'read', effect: 'deny', pathPattern: '', riskFloor: 0, sources: [], modules: [], keywords: [] })),
      ])]),
    ]
  }

  return () => h('section', { class: 'panel agents' }, [
    h('div', { class: 'segmented-tabs', role: 'tablist', 'aria-label': 'AI 代理與政策分頁' }, [
      ...['Agent 管理', '分析政策', '程式庫'].map(name => h('button', {
        type: 'button',
        role: 'tab',
        disabled: busy.value,
        'aria-selected': tab.value === name,
        class: 'tab-btn' + (tab.value === name ? ' is-active' : ''),
        onClick: () => open(name),
      }, name)),
      tab.value && h('button', { type: 'button', class: 'tab-btn', disabled: busy.value, onClick: () => open('') }, '收合設定'),
    ]),
    notice(),
    issued.value && h('aside', [
      '實例 ' + issued.value + ' · 十分鐘內私下交付操作員。遺失請撤銷後以新名稱重建。',
      code ? button('複製一次性配對碼', () => run(async () => {
        await navigator.clipboard.writeText(code)
        forget()
        message.value = '已複製，交付後請清除剪貼簿。'
      })) : '重送不再發碼。', button('清除', forget),
    ]),
    tab.value === 'Agent 管理' && registry.value && agents(registry.value),
    policy.value && registry.value && policyForm(policy.value, registry.value),
    repos.value && repositoryForm(repos.value),
  ])
}, { props: ['client', 'id', 'denied'] })
