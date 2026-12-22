import { defineComponent, h, onMounted, ref, shallowRef } from 'vue'
import type { Client, Schema } from './api.ts'
import { field, form, select, submissionKey, useTask, value } from './forms.ts'
import { icon } from './icons.ts'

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
const deploymentLabel: Record<string, string> = Object.fromEntries(deployments)
const levels = { read: '唯讀', comment: '公開留言', update: '指定欄位', transition: '指定轉換與欄位' }
const modeLabels: Record<string, string> = { hybrid: '混合（API + Webhook）', api: '僅 API 輪詢', webhook: '僅 Webhook' }
const triggerLabels: Record<string, string> = { label: '標籤觸發', command: '留言指令', manual: '手動觸發', automatic: '自動觸發' }
const ingressLabels: Record<string, string> = { direct: '直接接收', receiver: 'DMZ Receiver' }
const health = { ready: '正常', disabled: '已停用', unavailable: '無法使用', degraded: '部分異常', unknown: '未知' }
const healthTone = (hState: string) => hState === 'ready' ? 'ok' : hState === 'degraded' ? 'warn' : hState === 'disabled' ? 'neutral' : 'danger'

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

  const button = (text: string, onClick: () => void, cls = '') =>
    h('button', { type: 'button', class: cls, disabled: busy.value, onClick }, text)
  const choice = (state: typeof mode) => ({
    value: state.value,
    onChange: (e: Event) => { state.value = (e.target as HTMLSelectElement).value },
  })

  function editor() {
    const old = current.value
    const item = old?.item
    const native = item?.native
    const trigger = sourceTrigger(deployment.value, selectedTrigger.value)
    const p = item?.permissions
    const caps = item?.capabilities
    const title = item
      ? (deploymentLabel[native?.deployment ?? item.kind] ?? item.kind) + ' · ' + item.projectRef
      : '新增來源連線'

    return h('section', { class: 'panel source-editor' }, [
      h('div', { class: 'panel-head' }, [
        h('div', [
          h('h3', title),
          h('small', item ? '連線參照 ' + (item.connectionRef ?? item.connectionId) : '僅顯示組織管理員已授權且尚未綁定之來源專案'),
        ]),
        button('返回來源清單', () => { editing.value = false }),
      ]),
      form(busy.value, save, [
        h('div', { class: 'source-form-section' }, [
          h('h4', '連線與同步方式'),
          h('div', { class: 'source-form-grid' }, [
            !item && select('已授權專案 · 連線 ID · 動作', 'grant', grants.value.map(g =>
              [g.grantId, [g.resourceRef, g.connectionId, g.mode, g.actions.join('、')].join(' · ')])),
            !item && select('來源類型與部署', 'deployment', [['', '請選擇'], ...deployments], {
              required: true, ...choice(deployment),
            }),
            select('同步方式', 'mode', [['hybrid', '混合'], ['api', '僅 API'], ['webhook', '僅 Webhook']], choice(mode)),
            mode.value !== 'webhook' && field('輪詢間隔（秒）', 'interval', { type: 'number', min: 1, defaultValue: item?.intervalSeconds, required: false }),
          ]),
          (item ? native : deployment.value && deployment.value !== 'airedale') && mode.value !== 'api' && h('div', { class: 'source-form-grid' }, [
            select('通知入口', 'ingress', [['direct', '直接接收'], ['receiver', 'DMZ Receiver']], { value: native?.ingress ?? 'direct' }),
            field('驗證密鑰 ID（輪替時換填新 ID）', 'verify', { defaultValue: native?.verifySecretRef, autocomplete: 'off' }),
          ]),
          item?.webhookUrl && h('p', { class: 'move-note' }, '目前通知網址：' + item.webhookUrl),
        ]),

        h('div', { class: 'source-form-section' }, [
          h('h4', '觸發條件與新單篩選（每行一項，留白不限）'),
          h('div', { class: 'source-form-grid' }, [
            select('觸發方式', 'trigger', [['label', '標籤'], ['command', '留言指令'], ['manual', '手動'], ['automatic', '自動']], { ...choice(selectedTrigger), value: trigger }),
            ['label', 'command'].includes(trigger) && field(trigger === 'label' ? '觸發標籤' : '完整指令', 'value',
              { key: trigger, defaultValue: item?.trigger.kind === trigger && 'value' in item.trigger ? item.trigger.value : '' }),
            field('原生查詢', 'query', { required: false, defaultValue: item?.filters.query }),
          ]),
          h('div', { class: 'source-form-grid' }, Object.entries(filterNames).map(([k, label]) =>
            field(label, k, {
              required: false, rows: 2, defaultValue: item?.filters[k as keyof typeof filterNames]?.join('\n'),
            }, true),
          )),
        ]),

        h('div', { class: 'source-form-section' }, [
          h('h4', '回寫權限與啟用狀態'),
          native && h('p', { class: 'move-note' }, '探測上限：' + (caps
            ? [levels[caps.level], ...('fields' in caps ? caps.fields : []),
                ...('transitions' in caps ? caps.transitions : [])].join(' · ')
            : '尚未確認，禁止回寫')),
          h('div', { class: 'source-form-grid' }, [
            select('回寫權限', 'level', Object.entries(levels), choice(level)),
            ['update', 'transition'].includes(level.value) && field('允許欄位（每行一項）', 'fields',
              { required: level.value === 'update', defaultValue: p && 'fields' in p ? p.fields.join('\n') : '' }, true),
            level.value === 'transition' && field('允許轉換（每行一項）', 'transitions',
              { defaultValue: p && 'transitions' in p ? p.transitions.join('\n') : '' }, true),
          ]),
          h('label', { class: 'check' }, [
            h('input', { name: 'enabled', type: 'checkbox', defaultChecked: item?.enabled ?? true }),
            '啟用此來源連線',
          ]),
        ]),

        h('div', { class: 'row between' }, [
          h('div', { class: 'row compact' }, [
            h('button', { class: 'primary' }, '儲存設定'),
            button('取消', () => { editing.value = false }),
          ]),
          old && button('移除綁定', () => {
            if (confirm('確定停止此來源並保留歷史？')) run(async () => {
              await client.changeSource(id, old.item.connectionId, old.tag)
              await refresh()
            })
          }, 'danger'),
        ]),
      ]),
    ])
  }

  function formatTrigger(t: External['trigger']) {
    const base = triggerLabels[t.kind] ?? t.kind
    return 'value' in t && t.value ? base + '（' + t.value + '）' : base
  }

  return () => h('div', { class: 'sources-shell' }, [
    h('div', { class: 'view-toolbar' }, [
      h('div', [
        h('h2', '來源連線設定'),
        h('p', { class: 'toolbar-sub' }, '管理 Airedale、Jira 與 GitLab 的同步模式、觸發條件、DMZ 通知入口與回寫權限邊界。'),
      ]),
      h('div', { class: 'row compact' }, [
        button('返回工單', props.close),
        !editing.value && h('button', {
          type: 'button',
          class: 'primary',
          disabled: busy.value,
          onClick: () => open(),
        }, [icon('plus', 15), h('span', '新增來源')]),
      ]),
    ]),
    notice(),

    editing.value ? editor() : rows.value.length
      ? h('div', { class: 'source-grid' }, rows.value.map(s => {
          const typeName = deploymentLabel[s.native?.deployment ?? s.kind] ?? s.kind
          return h('article', { class: 'panel source-card', key: s.connectionId }, [
            h('div', { class: 'panel-head' }, [
              h('div', { class: 'row compact' }, [
                h('span', { class: 'source-tag source-' + s.kind }, typeName),
                h('h3', s.projectRef),
              ]),
              h('div', { class: 'row compact' }, [
                h('span', { class: 'badge badge-' + healthTone(s.health) }, health[s.health]),
                h('span', { class: 'badge ' + (s.enabled ? 'badge-accent' : 'badge-neutral') }, s.enabled ? '啟用中' : '已停用'),
              ]),
            ]),

            h('dl', { class: 'source-specs' }, [
              h('dt', '同步方式'),
              h('dd', (modeLabels[s.mode] ?? s.mode) + (s.intervalSeconds ? ' · 每 ' + s.intervalSeconds + ' 秒' : '')),
              h('dt', '觸發條件'),
              h('dd', formatTrigger(s.trigger)),
              h('dt', '回寫權限'),
              h('dd', levels[s.permissions.level] ?? s.permissions.level),
              s.native?.ingress && h('dt', '通知入口'),
              s.native?.ingress && h('dd', ingressLabels[s.native.ingress] ?? s.native.ingress),
              h('dt', '最後同步'),
              h('dd', s.lastSyncAt ? new Date(s.lastSyncAt).toLocaleString('zh-TW', { dateStyle: 'short', timeStyle: 'short' }) : '尚未同步'),
            ]),

            h('div', { class: 'source-card-foot' }, [
              h('code', s.connectionRef ?? s.connectionId),
              button('編輯設定', () => open(s.connectionId)),
            ]),
          ])
        }))
      : h('section', { class: 'panel empty-state' }, [
          icon('sources', 24),
          h('p', busy.value ? '正在載入來源連線…' : '目前尚未綁定外部工單來源。'),
          !busy.value && h('small', '點擊右上「新增來源」將組織已授權的 Airedale、Jira 或 GitLab 專案接入此工作區。'),
        ]),
  ])
}, { props: ['client', 'id', 'denied', 'close'] })
