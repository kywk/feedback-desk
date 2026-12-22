import { defineComponent, h, ref, shallowRef } from 'vue'
import type { Client, Schema } from './api.ts'
import { field, form, select, submissionKey, useTask, value } from './forms.ts'
import { confirmation } from './agents/Choices.ts'
import { credentials, isAI, useServices } from './agents/Services.ts'

type Action = Schema['GrantInput']['actions'][number]
const actions: Record<Action, string> = {
  read: '讀取', webhook: '接收 Webhook', sync: '同步', comment: '留言',
  update: '更新', push: '推送', merge_request: '建立合併請求', invoke: '呼叫',
  discover: '探索助手', cancel: '取消任務', create_subproject: '建立子專案',
}

interface Props {
  client: Client
  org: string
  space?: Schema['Workspace']
  denied: (status: number) => void
  created: (id: string) => void
  granted: () => void
}

export const Administration = defineComponent((props: Props) => {
  const { client, org, space } = props
  const dialog = confirmation()
  const task = useTask(props.denied)
  const { run, notice, busy, active, message } = task
  const secrets = shallowRef<Schema['Secret'][]>([])
  const selected = ref('')
  async function reload() {
    connections.value = await client.connections(org, space?.workspaceId ?? '')
  }
  const services = useServices(client, org, task, async () => {
    await reload()
    secrets.value = await client.secrets(org)
  })
  const panel = ref('')
  const templates = shallowRef<Schema['Template'][]>([])
  const connections = shallowRef<Awaited<ReturnType<Client['connections']>>>([])
  const grants = shallowRef<Schema['Grant'][]>([])
  let key = submissionKey()

  function open(name: string) {
    run(async () => {
      panel.value = ''
      if (name === 'create') templates.value = await client.templates(org)
      else if (name === 'services' || name === 'rotate') {
        await reload()
        secrets.value = await client.secrets(org)
      } else if (space) {
        selected.value = ''
        const [available, existing] = await Promise.all([
          client.connections(org, space.workspaceId), client.grants(space.workspaceId),
        ])
        connections.value = available
        grants.value = existing
      }
      panel.value = name
    })
  }

  function create(data: FormData) {
    const input = { name: value(data, 'name'), slug: value(data, 'slug'), templateId: value(data, 'template') || undefined }
    if (!input.name) return message.value = '請輸入工作區名稱。'
    run(async () => {
      const result = await client.create(org, input, key('create', input))
      if (active()) props.created(result.workspaceId)
    })
  }

  function grant(data: FormData) {
    if (!space) return
    const input: Schema['GrantInput'] = {
      connectionId: value(data, 'connection'), resourceRef: value(data, 'resource'),
      mode: value(data, 'mode') as Schema['GrantInput']['mode'],
      actions: data.getAll('action') as Action[],
    }
    if (!input.actions.length || !input.resourceRef) return message.value = '請指定資源並勾選至少一項動作。'
    run(async () => {
      await client.grant(space.workspaceId, input, key('grant', space.workspaceId, input))
      if (!active()) return
      key = submissionKey()
      panel.value = ''
      props.granted()
    })
  }

  const cancel = () => h('button', { type: 'button', onClick: () => { panel.value = ''; message.value = '' } }, '取消')
  function createForm() {
    return form(busy.value, create, [
      h('h2', '建立工作區'),
      h('div', { class: 'source-form-grid' }, [
        field('名稱', 'name'), field('識別碼', 'slug', { pattern: '[a-z0-9]+(-[a-z0-9]+)*', placeholder: '小寫英數，可用連字號分隔' }),
      ]),
      select('套用範本', 'template', [['', '不套用'], ...templates.value.map(t => [t.templateId, t.name + ' · v' + t.version])]),
      h('p', '只複製政策設定。成員、憑證與連線授權需另行設定。'),
      h('div', { class: 'row' }, [h('button', { class: 'primary' }, '建立工作區'), cancel()]),
    ])
  }

  function finishChange() {
    if (!active()) return
    panel.value = ''
    key = submissionKey()
    props.granted()
  }

  function rotateForm() {
    const available = connections.value.filter(c => (isAI(c.kind) || ['jira', 'gitlab'].includes(c.kind)))
    return form(busy.value, data => run(async () => {
      if (await client.rotateConnection(org, value(data, 'connection'), value(data, 'secret'),
        name => dialog.approve('輪替憑證', '輪替「' + name + '」會撤銷所有工作區的相關授權並停用來源，確定繼續？'))) finishChange()
    }), [
      h('h2', '輪替連線憑證'),
      select('組織連線', 'connection', available.map(c => [c.connectionId, c.name + ' · ' + c.kind])),
      credentials(secrets.value),
      h('p', '輪替後須重新授權，並逐一啟用來源。'),
      h('div', { class: 'row' }, [h('button', { class: 'danger' }, '確認輪替'), cancel()]),
    ])
  }

  function grantForm() {
    const kind = connections.value.find(c => c.connectionId === selected.value)?.kind ?? ''
    const ai = isAI(kind)
    const catalog = kind === 'corgi' || kind === 'a2a'
    const allowed = ai ? ['invoke', ...(catalog ? ['read', 'cancel', 'discover'] : []),
      ...(kind === 'corgi' ? ['create_subproject'] : [])] : ['read','webhook','sync','comment','update','push','merge_request']
    const existing = grants.value.map(g => h('div', { class: 'source-form-section', key: g.grantId }, [h('p', [
      connections.value.find(c => c.connectionId === g.connectionId)?.name ?? '未啟用連線',
      g.resourceRef, g.mode, g.actions.map(a => actions[a]).join('、'),
    ].join(' · ')), connections.value.some(c => c.connectionId === g.connectionId && (isAI(c.kind) || ['jira', 'gitlab'].includes(c.kind))) &&
      h('button', { type: 'button', class: 'danger', onClick: () => run(async () => {
        if (space && await client.revokeGrant(space.workspaceId, g.grantId,
          item => dialog.approve('撤銷授權', '撤銷「' + item.resourceRef + '」的 ' + item.actions.map(a => actions[a]).join('、') + ' 授權並停用來源？'))) finishChange()
      }) }, '撤銷授權')]))
    if (!connections.value.length) return h('section', [...existing, h('p', '目前沒有可授權的連線。'), cancel()])
    return form(busy.value, grant, [
      h('h2', '授權給「' + space?.name + '」'),
      ...existing,
      connections.value.some(c => (isAI(c.kind) || ['jira', 'gitlab'].includes(c.kind))) &&
        h('button', { type: 'button', onClick: () => { open('rotate') } }, '輪替連線憑證'),
      select('組織連線', 'connection', [['', '請選擇連線'], ...connections.value.map(c => [c.connectionId, c.name + ' · ' + c.kind])], { required: true, value: selected.value,
        onChange: (e: Event) => { selected.value = (e.target as HTMLSelectElement).value } }),
      field(({ corgi: '母案名稱', llm: '模型名稱', a2a: '助手別名' } as Record<string,string>)[kind] ?? '資源名稱', 'resource', { key: selected.value }),
      ai && h('p', catalog ? '探索可同步目錄。正式派工另需呼叫、讀取及取消任務。建立 Corgi 子專案須另行授權。' : '請授予呼叫權限，供工作區管理員選用。'),
      ai ? h('input', { type: 'hidden', name: 'mode', value: 'api' }) :
      select('模式', 'mode', [['hybrid', '混合'], ['api', 'API'], ['webhook', 'Webhook']]),
      h('fieldset', { key: selected.value, class: 'source-form-section' }, [h('legend', '允許的動作（至少一項）'),
        h('div', { class: 'row' }, Object.entries(actions).filter(([a]) => allowed.includes(a)).map(([value, text]) =>
        h('label', { class: 'check' }, [h('input', { type: 'checkbox', name: 'action', value }), text]))),
      ]),
      h('div', { class: 'row' }, [h('button', { class: 'primary' }, '確認授權'), cancel()]),
    ])
  }

  return () => h('div', { class: 'sources-shell' }, [
    !panel.value && h('div', { class: 'source-form-section' }, [
      h('p', '建立工作區，或管理目前工作區可使用的組織連線。'),
      h('button', { class: 'primary', disabled: busy.value, onClick: () => open('create') }, '＋ 建立工作區'),
      h('button', { disabled: busy.value, onClick: () => open('services') }, '連接 AI 服務'),
      space && h('button', { disabled: busy.value, onClick: () => open('grant') }, '連線授權'),
    ]),
    notice(), dialog.render(),
    panel.value === 'services' && services(connections.value, secrets.value, () => { panel.value = ''; message.value = '' }),
    panel.value === 'create' && createForm(),
    panel.value === 'grant' && grantForm(),
    panel.value === 'rotate' && rotateForm(),
  ])
}, { props: ['client', 'org', 'space', 'denied', 'created', 'granted'] })
