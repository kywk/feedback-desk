import { defineComponent, h, ref, type PropType } from 'vue'
import { button, select } from './controls.ts'
import { uuid, type Schema } from './api.ts'
import { modes, type External, type Grant } from './sources-data.ts'

const deployments = {
  jira_cloud: 'Jira Cloud', jira_data_center: 'Jira Data Center',
  gitlab_com: 'GitLab.com', gitlab_self_managed: 'GitLab 自管',
}
export const modeNames = { api: 'API 輪詢', webhook: 'Webhook 通知', hybrid: '混合同步' }
const levels = { read: '唯讀', comment: '允許留言', update: '允許留言與更新指定欄位' }
const triggers = { manual: '手動', automatic: '自動', label: '指定標籤', command: '指定指令' }
const filters = { issueTypes: '工單類型', statuses: '狀態', labels: '標籤', priorities: '優先度', components: '元件' }

function keys<T extends object>(values: T) { return Object.keys(values) as (keyof T & string)[] }
function choice<K extends string>(label: string, labels: Record<K, string>, value: K, change: (v: K) => void,
  options: K[] = keys(labels)) {
  return h('label', [label, select(label, value, options.map(v => ({ label: labels[v], value: v })), v => change(v as K))])
}

export function submit(label: string) {
  return h('button', { type: 'submit', class: 'primary' }, label)
}

export function secret(label: string, required = true) {
  return h('label', [label, h('input', { type: 'password', autocomplete: 'off',
    required, spellcheck: false, autocapitalize: 'none' })])
}

// No v-model, reactive draft, retry cache or native form navigation for proofs.
export function consume(form: HTMLFormElement) {
  const input = form.querySelector<HTMLInputElement>('input[type="password"]')
  if (!input) return ''
  const value = input.value.trim()
  input.value = ''
  return value
}

export const Editor = defineComponent({
  props: {
    grant: { type: Object as PropType<Grant>, required: true },
    current: Object as PropType<External>,
    save: { type: Function as PropType<(body: Schema['SourceInput'] | Schema['SourceUpdate']) => void>, required: true },
    cancel: { type: Function as PropType<() => void>, required: true },
  },
  setup(p) {
    const { grant, current: old } = p
    const allowed = modes(grant)
    const mode = ref(old && allowed.includes(old.mode) ? old.mode : allowed[0])
    const platforms = keys(deployments).filter(k => k.startsWith('jira') || /^\d+$/.test(grant.resourceRef))
    const deployment = ref(old?.native.deployment ?? platforms[0])
    const ingress = ref(old?.native.ingress ?? 'direct')
    const trigger = ref(old?.trigger.kind ?? 'manual')
    const enabled = ref(old?.enabled ? 'yes' : 'no')
    const auto = ref(old ? 'keep' : 'yes')
    const permissions: (keyof typeof levels)[] = ['read']
    if (grant.actions.includes('comment')) {
      permissions.push('comment')
      if (grant.actions.includes('update')) permissions.push('update')
    }
    const previous = old?.permissions.level
    const level = ref(previous && previous !== 'transition' && permissions.includes(previous) ? previous : 'read')
    const warning = ref('')
    function save(e: Event) {
      e.preventDefault()
      const form = e.currentTarget as HTMLFormElement
      const verifier = consume(form)
      const data = new FormData(form)
      const get = (name: string) => String(data.get(name) ?? '').trim()
      const lines = (name: string) => [...new Set(get(name).split('\n').map(v => v.trim()).filter(Boolean))]
      const kind = trigger.value
      if ((kind === 'label' || kind === 'command') && !get('trigger')) return void (warning.value = '請填寫觸發條件。')
      if (level.value === 'update' && !lines('fields').length) return void (warning.value = '請指定可更新欄位。')
      let native: Schema['NativeSource'] | undefined = { deployment: deployment.value }
      if (mode.value !== 'api') {
        if (verifier && uuid.test(verifier)) native = { ...native, ingress: ingress.value, verifySecretRef: verifier }
        else if (!verifier && old?.native.ingress === ingress.value) native = undefined
        else return void (warning.value = '請填寫通知驗證密鑰 ID，請勿輸入密鑰原文。')
      }
      const selected: Schema['SourceFilters'] = {}
      for (const key of keys(filters)) if (lines(key).length) selected[key] = lines(key)
      if (get('query')) selected.query = get('query')
      const config: Schema['SourceUpdate'] = {
        enabled: enabled.value === 'yes', mode: mode.value, filters: selected,
        ...(native && { native }),
        ...(auto.value !== 'keep' && { autoTriage: auto.value === 'yes' }),
        ...(get('interval') && { intervalSeconds: Number(get('interval')) }),
        trigger: kind === 'label' || kind === 'command' ? { kind, value: get('trigger') } : { kind },
        permissions: level.value === 'update' ? { level: 'update', fields: lines('fields') } : { level: level.value },
      }
      p.save(old ? config : { ...config, native: native!, connectionRef: grant.connectionId, projectRef: grant.resourceRef })
    }
    return () => h('form', { class: 'stack narrow sources-form', autocomplete: 'off', onSubmit: save }, [
      old ? h('strong', deployments[deployment.value]) :
        choice('部署平台', deployments, deployment.value, v => deployment.value = v, platforms),
      choice('同步模式', modeNames, mode.value, v => mode.value = v, allowed),
      mode.value !== 'webhook' && h('label', ['輪詢間隔（秒，選填）', h('input', {
        type: 'number', min: 1, name: 'interval', defaultValue: old?.intervalSeconds,
      })]),
      mode.value !== 'api' && choice('通知入口', { direct: '直接接收', receiver: 'DMZ Receiver' }, ingress.value, v => ingress.value = v),
      mode.value !== 'api' && secret(old?.native.ingress === ingress.value ?
        '通知驗證密鑰 ID（留空沿用）' : '通知驗證密鑰 ID（非密鑰原文）', old?.native.ingress !== ingress.value),
      choice('來源權限', levels, level.value, v => level.value = v, permissions),
      level.value === 'update' && h('label', ['可更新欄位（每行一項）', h('textarea', {
        name: 'fields', required: true, defaultValue: old?.permissions.level === 'update' ? old.permissions.fields.join('\n') : '',
      })]),
      choice('觸發方式', triggers, trigger.value, v => trigger.value = v),
      (trigger.value === 'label' || trigger.value === 'command') && h('label', ['觸發條件', h('input', {
        name: 'trigger', required: true, defaultValue: old && 'value' in old.trigger ? old.trigger.value : '',
      })]),
      choice('正式新單自動初判', old ? { keep: '沿用原設定', yes: '開啟', no: '關閉' } : { yes: '開啟', no: '關閉' },
        auto.value, v => auto.value = v),
      h('details', [
        h('summary', '篩選條件（每行一項，留空不限制）'),
        h('div', { class: 'stack' }, [
          ...keys(filters).map(key => h('label', [filters[key], h('textarea', { name: key, defaultValue: old?.filters[key]?.join('\n') })])),
          h('label', ['原生查詢', h('input', { name: 'query', defaultValue: old?.filters.query })]),
        ]),
      ]),
      choice('來源狀態', { no: '停用', yes: '啟用' }, enabled.value, v => enabled.value = v),
      warning.value && h('p', { role: 'alert' }, warning.value),
      h('div', { class: 'row' }, [submit(old ? '儲存設定' : '建立來源'), button('取消', p.cancel)]),
    ])
  },
})
