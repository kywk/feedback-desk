import { defineComponent, h, onBeforeUnmount, ref, shallowRef, type VNodeChild } from 'vue'
import type { Client } from './api.ts'
import { form, submissionKey, useTask, value } from './forms.ts'
import type { Policy, Registry, Repository } from './agent-api.ts'
import { useAgentRegistry } from './agents/AgentRegistry.ts'
import { policyForm } from './agents/PolicyForm.ts'
import { useRepositoryForm } from './agents/RepositoryForm.ts'

type Props = { client: Client, id: string, denied: (status: number) => void }

export const AgentSettings = defineComponent(({ client, id, denied }: Props) => {
  const api = client.agents(id)
  const { busy, run, message, notice, active } = useTask(denied)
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
  const agents = useAgentRegistry(context, async f => {
    const definition = value(f, 'definition')
    const input = { instanceName: value(f, 'instanceName'), concurrency: Number(f.get('concurrency')) }
    const result = await api.pair(definition, input, key('pair', definition, input))
    if (!active()) return
    issued.value = result.resourceId
    code = result.code
    expiry = setTimeout(forget, 600000)
  }, instance => {
    if (!confirm('撤銷 ' + instance.instanceName + ' 的憑證並要求取消未完成任務？')) return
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
    policy.value && registry.value && policyForm(context, policy.value, registry.value, routes),
    repos.value && repositoryForm(repos.value),
  ])
}, { props: ['client', 'id', 'denied'] })
