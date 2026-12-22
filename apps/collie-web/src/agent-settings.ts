import { defineComponent, h, onBeforeUnmount, ref, shallowRef, type VNodeChild } from 'vue'
import type { Client, Schema } from './api.ts'
import { form, submissionKey, useTask, value } from './forms.ts'
import type { Policy, Registry, Repository } from './agent-api.ts'
import { definitionName, type Grant } from './agents/Choices.ts'
import { useAgentRegistry } from './agents/AgentRegistry.ts'
import { policyForm } from './agents/PolicyForm.ts'
import { useRepositoryForm } from './agents/RepositoryForm.ts'

type Props = { client: Client, id: string, denied: (status: number) => void }

export const AgentSettings = defineComponent(({ client, id, denied }: Props) => {
  const api = client.agents(id)
  const task = useTask(denied)
  const { busy, run, message, notice, active } = task
  const sources = shallowRef<Schema['SourceSummary'][]>([])
  const grants = shallowRef<Grant[]>([])
  const skipped = ref(false)
  async function reload() {
    const [data, permissions] = await Promise.all([api.registry(), client.grants(id)])
    const names = await client.serviceNames(id)
    registry.value = data
    grants.value = permissions.map(g => {
      const c = names.find(c => c.connectionId === g.connectionId)
      return { ...g, serviceName: g.serviceName ?? c?.name, kind: g.serviceKind ?? c?.kind }
    })
    return data
  }
  const registry = shallowRef<Registry>()
  const policy = shallowRef<Awaited<ReturnType<typeof api.policy>>>()
  const repos = shallowRef<Repository[]>()
  const routes = ref<Policy['routes']>([])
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

  const keys = new WeakMap<object, string>()
  function rowKey(row: object) {
    if (!keys.has(row)) keys.set(row, crypto.randomUUID())
    return keys.get(row)
  }

  const context = { api, editor, button, rowKey, key: (...parts: unknown[]) => key(...parts) }
  const { edit, repositoryForm } = useRepositoryForm(context, run)
  const agents = useAgentRegistry(context, task, denied, reload, async f => {
    const definition = value(f, 'definition')
    const input = { instanceName: value(f, 'instanceName'), concurrency: Number(f.get('concurrency')) }
    const result = await api.pair(definition, input, key('pair', definition, input))
    if (!active()) return
    issued.value = result.resourceId
    code = result.code
    expiry = setTimeout(forget, 600000)
  }, instance => {
    run(async () => {
      forget()
      await api.revoke(instance)
      if (active()) await load(tab.value)
    })
  })

  async function load(name: string) {
    tab.value = name
    registry.value = policy.value = repos.value = undefined
    edit()
    agents.clear()
    if (name === '程式庫') {
      await reload()
      sources.value = await client.sources(id)
      repos.value = await api.repositories()
    }
    else if (name) {
      await reload()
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
    !tab.value && !skipped.value && h('div', [
      h('h3', '首次設定 AI 助手'),
      h('p', '選擇已授權服務、工作內容與助手，再視需要試跑。儲存草稿後，啟用規則才會變更派工。也可以從上方直接編輯。'),
      h('div', { class: 'row' }, [button('開始設定', () => open('Agent 管理')),
        button('略過，使用人工處理', () => { skipped.value = true })]),
    ]),
    tab.value === 'Agent 管理' && h('div', { class: 'row' }, [
      button('重新載入設定', () => open(tab.value)),
      button('略過引導', () => { skipped.value = true; open('') }),
    ]),
    !tab.value && skipped.value && h('p', '已略過，原設定不變，可繼續人工處理。'),
    notice(),
    issued.value && h('aside', [
      '實例 ' + issued.value + ' · 十分鐘內私下交付操作員。遺失請撤銷後以新名稱重建。',
      code ? button('複製一次性配對碼', () => run(async () => {
        await navigator.clipboard.writeText(code)
        forget()
        message.value = '已複製，交付後請清除剪貼簿。'
      })) : '重送不再發碼。', button('清除', forget),
    ]),
    tab.value === 'Agent 管理' && registry.value && agents.render(registry.value, grants.value),
    policy.value && registry.value && policyForm(context, policy.value, registry.value, routes, d => definitionName(d, registry.value!, grants.value)),
    repos.value && repositoryForm(repos.value, grants.value, registry.value?.instances ?? [], sources.value),
  ])
}, { props: ['client', 'id', 'denied'] })
