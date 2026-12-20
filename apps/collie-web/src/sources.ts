import { defineComponent, h, onMounted, ref, shallowRef } from 'vue'
import type { Client, Schema } from './api.ts'
import { field, form, select, submissionKey, useTask, value } from './forms.ts'

type Update = Schema['SourceUpdate']
type Native = Schema['NativeSource']
type External = Exclude<Schema['Source'], { kind: 'builtin' }>
const filterNames = { issueTypes: '類型', statuses: '狀態', labels: '標籤', priorities: '優先順序', components: '元件' }
type Deployment = Native['deployment'] | 'airedale'
const deployments: [Deployment, string][] = [
  ['airedale', 'Airedale'],
  ['jira_cloud', 'Jira Cloud'], ['jira_data_center', 'Jira Data Center'],
  ['gitlab_com', 'GitLab.com'], ['gitlab_self_managed', 'GitLab Self-Managed'],
]
const levels = { read: '唯讀', comment: '公開留言', update: '指定欄位', transition: '指定轉換與欄位' }
const health = { ready: '正常', disabled: '已停用', unavailable: '無法使用', degraded: '部分異常', unknown: '未知' }

export function sourceTrigger(deployment: Deployment | '', selected: string) {
  return selected || (deployment === 'airedale' ? 'automatic' : 'label')
}

export function sourceUpdate(data: FormData, deployment?: Deployment): Update {
  const get = (key: string) => value(data, key)
  const lines = (key: string) => get(key).split(/\r?\n/).map(v => v.trim()).filter(Boolean)
  const mode = get('mode') as Update['mode']
  const kind = get('trigger') as Update['trigger']['kind']
  const level = get('level') as Update['permissions']['level']
  const fields = lines('fields')
  const filters: Update['filters'] = {}
  for (const key of Object.keys(filterNames) as (keyof typeof filterNames)[]) {
    if (get(key)) filters[key] = lines(key)
  }
  if (get('query')) filters.query = get('query')
  const native: Native | undefined = deployment && deployment !== 'airedale' ? { deployment } : undefined
  if (native && mode !== 'api') {
    native.ingress = get('ingress') as Native['ingress']
    native.verifySecretRef = get('verify')
  }
  return {
    mode, ...(native && { native }), filters, enabled: data.has('enabled'),
    intervalSeconds: mode !== 'webhook' && get('interval') ? Number(get('interval')) : undefined,
    trigger: kind === 'label' || kind === 'command' ? { kind, value: get('value') } : { kind },
    permissions: level === 'transition' ? { level, fields, transitions: lines('transitions') }
      : level === 'update' ? { level, fields } : { level },
  }
}

interface Props { client: Client, id: string, denied: (status: number) => void, close: () => void }
export const SourceSettings = defineComponent((props: Props) => {
  const { client, id } = props
  const { busy, notice, run, message } = useTask(props.denied)
  const rows = shallowRef<External[]>([])
  const grants = shallowRef<Schema['Grant'][]>([])
  const current = shallowRef<Awaited<ReturnType<Client['binding']>>>()
  const editing = ref(false)
  const mode = ref('hybrid'), selectedTrigger = ref(''), level = ref('comment')
  const deployment = ref<Deployment | ''>('')
  let key = submissionKey()
  async function refresh() {
    editing.value = false
    rows.value = (await client.bindings(id)).filter((s): s is External => s.kind !== 'builtin')
  }
  onMounted(() => run(refresh))
  function open(bid?: string) {
    run(async () => {
      current.value = bid ? await client.binding(id, bid) : undefined
      if (!bid) {
        grants.value = (await client.grants(id)).filter(g => g.actions.includes('read') &&
          !rows.value.some(s => s.grantId === g.grantId))
        if (!grants.value.length) { message.value = '請先請組織管理員授權新的來源專案。'; return }
      }
      const item = current.value?.item
      mode.value = item?.mode ?? 'hybrid'
      deployment.value = ''
      selectedTrigger.value = item?.trigger.kind ?? ''
      level.value = item?.permissions.level ?? 'comment'
      key = submissionKey()
      editing.value = true
    })
  }
  function save(data: FormData) {
    run(async () => {
      const old = current.value
      const type = old ? old.item.native?.deployment : deployment.value
      if (type === '') { message.value = '請選擇來源類型。'; return }
      const input = sourceUpdate(data, type)
      if (old) await client.changeSource(id, old.item.connectionId, old.tag, input)
      else {
        const grant = grants.value.find(g => g.grantId === value(data, 'grant'))!
        const body = { ...input, connectionRef: grant.connectionId, projectRef: grant.resourceRef }
        await client.createSource(id, body, key(body))
      }
      await refresh()
    })
  }
  const button = (text: string, onClick: () => void) => h('button', { type: 'button', disabled: busy.value, onClick }, text)
  const choice = (state: typeof mode) => ({ value: state.value, onChange: (e: Event) => { state.value = (e.target as HTMLSelectElement).value } })
  function editor() {
    const old = current.value
    const item = old?.item
    const native = item?.native
    const trigger = sourceTrigger(deployment.value, selectedTrigger.value)
    const p = item?.permissions
    const caps = item?.capabilities
    return form(busy.value, save, [
      h('h3', item ? item.kind + ' · ' + item.projectRef + ' · ' + (native?.deployment ?? '') : '新增來源'),
      !item && select('已授權專案 · 連線 ID · 動作', 'grant', grants.value.map(g =>
        [g.grantId, [g.resourceRef, g.connectionId, g.mode, g.actions.join('、')].join(' · ')])),
      !item && select('來源類型與部署', 'deployment', [['', '請選擇'], ...deployments], {
        required: true, ...choice(deployment),
      }),
      select('同步方式', 'mode', [['hybrid', '混合'], ['api', '僅 API'], ['webhook', '僅 Webhook']], choice(mode)),
      mode.value !== 'webhook' && field('輪詢間隔（秒）', 'interval', { type: 'number', min: 1, defaultValue: item?.intervalSeconds, required: false }),
      (item ? native : deployment.value && deployment.value !== 'airedale') && mode.value !== 'api' && [
        select('通知入口', 'ingress', [['direct', '直接接收'], ['receiver', 'DMZ Receiver']], { value: native?.ingress ?? 'direct' }),
        field('驗證密鑰 ID（輪替時換填新 ID）', 'verify', { defaultValue: native?.verifySecretRef, autocomplete: 'off' }),
        item?.webhookUrl && h('p', '目前通知網址 ' + item.webhookUrl),
      ],
      select('觸發方式', 'trigger', [['label', '標籤'], ['command', '留言指令'], ['manual', '手動'], ['automatic', '自動']], { ...choice(selectedTrigger), value: trigger }),
      ['label', 'command'].includes(trigger) && field(trigger === 'label' ? '觸發標籤' : '完整指令', 'value',
        { key: trigger, defaultValue: item?.trigger.kind === trigger && 'value' in item.trigger ? item.trigger.value : '' }),
      h('h3', '新單篩選（每行一項，留白不限）'),
      field('原生查詢', 'query', { required: false, defaultValue: item?.filters.query }),
      ...Object.entries(filterNames).map(([k, label]) => field(label, k, {
        required: false, rows: 2, defaultValue: item?.filters[k as keyof typeof filterNames]?.join('\n'),
      }, true)),
      native && h('p', '探測上限 · ' + (caps ? [levels[caps.level], ...('fields' in caps ? caps.fields : []),
        ...('transitions' in caps ? caps.transitions : [])].join(' · ') : '尚未確認，禁止回寫')),
      select('回寫權限', 'level', Object.entries(levels), choice(level)),
      ['update', 'transition'].includes(level.value) && field('允許欄位（每行一項）', 'fields',
        { required: level.value === 'update', defaultValue: p && 'fields' in p ? p.fields.join('\n') : '' }, true),
      level.value === 'transition' && field('允許轉換（每行一項）', 'transitions',
        { defaultValue: p && 'transitions' in p ? p.transitions.join('\n') : '' }, true),
      h('label', { class: 'check' }, [h('input', { name: 'enabled', type: 'checkbox', defaultChecked: item?.enabled ?? true }), '啟用來源']),
      h('div', { class: 'row' }, [h('button', { class: 'primary' }, '儲存設定'), button('取消', () => { editing.value = false }),
        old && button('移除綁定', () => {
          if (confirm('確定停止此來源並保留歷史？')) run(async () => {
            await client.changeSource(id, old.item.connectionId, old.tag)
            await refresh()
          })
        })]),
    ])
  }
  return () => h('section', [
    h('div', { class: 'row heading' }, [h('h2', '來源設定'), button('返回工單', props.close)]), notice(),
    editing.value ? editor() : [
      ...rows.value.map(s => h('article', { key: s.connectionId }, [
        h('strong', [s.native?.deployment ?? s.kind, s.projectRef, health[s.health]].join(' · ')),
        h('p', [s.connectionRef, s.mode, s.lastSyncAt ? '最後同步 ' + new Date(s.lastSyncAt).toLocaleString('zh-TW') : '尚未同步'].join(' · ')),
        button('編輯設定', () => open(s.connectionId)),
      ])),
      button('＋ 新增 Airedale、Jira 或 GitLab', () => open()),
    ],
  ])
}, { props: ['client', 'id', 'denied', 'close'] })
